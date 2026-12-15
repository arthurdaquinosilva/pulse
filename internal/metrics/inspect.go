package metrics

import (
	"sort"
	"sync"
	"time"
)

// Inspector is implemented by sources that can look inside one process: its
// threads, its memory map and its open files. It is read only for the
// process whose details are on screen, not for every process every sample.
type Inspector interface {
	InspectProcess(pid int) (InspectRaw, error)
}

// InspectRaw is what a source reads about one process. Each part is nil
// when it could not be read, with the reason in its Err field.
type InspectRaw struct {
	Threads    []ThreadRaw
	ThreadsErr string
	Regions    []Region
	RegionsErr string
	Files      []OpenFile
	FilesErr   string
}

// ThreadRaw is one thread's cumulative counters.
type ThreadRaw struct {
	ID       uint64
	Name     string
	State    ProcState
	Priority int
	User     time.Duration // CPU time in user mode
	System   time.Duration // CPU time in the kernel
	// ByCluster splits the thread's CPU time and counters by core type,
	// fastest first, where the kernel keeps them per core type (macOS).
	ByCluster []ClusterCounters
	LastCPU   int // the logical CPU it last ran on; -1 when unknown (macOS)
}

// ClusterCounters are a thread's counters on one type of core.
type ClusterCounters struct {
	Time         time.Duration
	Cycles       uint64
	Instructions uint64
	EnergyNJ     uint64
}

// Region kinds, the same on every platform.
const (
	RegionProgram = "Program"      // the executable's own code and data
	RegionLibrary = "Libraries"    // shared libraries (on macOS, the dyld shared cache)
	RegionHeap    = "Heap"         // malloc
	RegionStack   = "Stacks"       // one per thread
	RegionFile    = "Mapped files" // other files mapped into memory
	RegionGraphic = "Graphics"     // IOKit, IOSurface, Core Graphics, GPU buffers
	RegionShared  = "Shared"       // shared memory not backed by a file
	RegionGuard   = "Reserved"     // address space set aside, never touched: guard pages, future growth
	RegionOther   = "Other"        // anonymous memory of other kinds
)

// RegionKinds lists the kinds in the order pulse shows them.
var RegionKinds = []string{RegionProgram, RegionLibrary, RegionHeap, RegionStack, RegionFile, RegionGraphic, RegionShared, RegionOther, RegionGuard}

// Region is one mapping in a process's address space.
type Region struct {
	Start    uint64
	Size     uint64 // virtual size, bytes
	Resident uint64 // bytes in RAM
	Swapped  uint64 // bytes swapped or compressed out (macOS)
	Kind     string
	Path     string // the mapped file, if any
	Prot     string // "r-x", "rw-", ...
}

// File kinds.
const (
	FileRegular = "file"
	FileDir     = "dir"
	FileDevice  = "device"
	FilePipe    = "pipe"
	FileEvent   = "events" // kqueue, epoll, eventfd, inotify, timerfd
	FileShared  = "shm"    // shared memory
	FileTCP     = "tcp"
	FileUDP     = "udp"
	FileUnix    = "unix"
	FileSocket  = "socket" // another family
	FileOther   = "other"
)

// OpenFile is one file descriptor.
type OpenFile struct {
	FD     int    `json:"fd"`
	Kind   string `json:"kind"`
	Path   string `json:"path,omitempty"`   // files, directories, devices, unix sockets
	Local  string `json:"local,omitempty"`  // sockets: address:port
	Remote string `json:"remote,omitempty"` // sockets: address:port, if connected
	State  string `json:"state,omitempty"`  // TCP: "listen", "established", ...
}

// Inspection is what pulse shows about one process: rates computed between
// two reads, the memory map summarised.
type Inspection struct {
	PID     int
	Time    time.Time
	Threads []Thread
	// ClusterShare is the whole process's CPU time by core type since it
	// started, fastest first; nil when the kernel does not say.
	ClusterShare []float64
	ThreadsErr   string
	Map          *MemoryMap
	RegionsErr   string
	Files        []OpenFile
	FileKinds    map[string]int
	FilesErr     string
}

// Thread is one thread as shown.
type Thread struct {
	ID       uint64
	Name     string
	State    ProcState
	Priority int
	CPU      float64       // percent of one core over the last interval
	CPUTime  time.Duration // since the thread started
	// Share is the thread's CPU time by core type, fastest first, since it
	// started; nil when unknown.
	Share   []float64
	IPC     float64 // instructions per cycle, lifetime; 0 when unknown
	LastCPU int     // -1 when unknown
}

// MemoryMap summarises a process's regions by kind.
type MemoryMap struct {
	Kinds    []RegionKind
	Regions  []Region // largest resident first
	Virtual  uint64
	Resident uint64
}

// RegionKind is the total of one kind of region.
type RegionKind struct {
	Kind     string
	Count    int
	Virtual  uint64
	Resident uint64
}

// inspectState keeps the previous read of the inspected process, to turn
// thread CPU time into a rate.
type inspectState struct {
	mu   sync.Mutex
	pid  int
	at   time.Time
	prev map[uint64]time.Duration
}

// Inspect reads the inside of one process. Thread CPU is measured since the
// previous Inspect of the same process; the first read of a process shows
// none. It is safe to call while Sample runs.
func (s *Sampler) Inspect(pid int) (*Inspection, error) {
	in, ok := s.src.(Inspector)
	if !ok {
		return nil, nil
	}
	raw, err := in.InspectProcess(pid)
	if err != nil {
		return nil, err
	}
	now := s.now()
	st := &s.inspect
	st.mu.Lock()
	defer st.mu.Unlock()
	var dt time.Duration
	if st.pid == pid && st.prev != nil {
		dt = now.Sub(st.at)
	}
	out := &Inspection{PID: pid, Time: now, ThreadsErr: raw.ThreadsErr, RegionsErr: raw.RegionsErr, FilesErr: raw.FilesErr}
	prev := st.prev
	st.pid, st.at, st.prev = pid, now, make(map[uint64]time.Duration, len(raw.Threads))

	var byCluster []time.Duration
	for _, t := range raw.Threads {
		total := t.User + t.System
		st.prev[t.ID] = total
		th := Thread{ID: t.ID, Name: t.Name, State: t.State, Priority: t.Priority, CPUTime: total, LastCPU: t.LastCPU}
		if p, ok := prev[t.ID]; ok && dt > 0 && total >= p {
			th.CPU = 100 * float64(total-p) / float64(dt)
		}
		if len(t.ByCluster) > 0 {
			var sum time.Duration
			var cyc, ins uint64
			for i, c := range t.ByCluster {
				sum += c.Time
				cyc += c.Cycles
				ins += c.Instructions
				if i >= len(byCluster) {
					byCluster = append(byCluster, 0)
				}
				byCluster[i] += c.Time
			}
			if sum > 0 {
				th.Share = make([]float64, len(t.ByCluster))
				for i, c := range t.ByCluster {
					th.Share[i] = float64(c.Time) / float64(sum)
				}
			}
			if cyc > 0 {
				th.IPC = float64(ins) / float64(cyc)
			}
		}
		out.Threads = append(out.Threads, th)
	}
	sort.SliceStable(out.Threads, func(i, j int) bool {
		a, b := out.Threads[i], out.Threads[j]
		if a.CPU != b.CPU {
			return a.CPU > b.CPU
		}
		return a.CPUTime > b.CPUTime
	})
	var all time.Duration
	for _, t := range byCluster {
		all += t
	}
	if all > 0 {
		out.ClusterShare = make([]float64, len(byCluster))
		for i, t := range byCluster {
			out.ClusterShare[i] = float64(t) / float64(all)
		}
	}
	if raw.Regions != nil {
		out.Map = summariseRegions(raw.Regions)
	}
	if raw.Files != nil {
		out.Files = raw.Files
		out.FileKinds = map[string]int{}
		for _, f := range raw.Files {
			out.FileKinds[f.Kind]++
		}
	}
	return out, nil
}

func summariseRegions(regions []Region) *MemoryMap {
	m := &MemoryMap{Regions: append([]Region(nil), regions...)}
	idx := map[string]int{}
	for _, k := range RegionKinds {
		idx[k] = len(m.Kinds)
		m.Kinds = append(m.Kinds, RegionKind{Kind: k})
	}
	for _, r := range regions {
		i, ok := idx[r.Kind]
		if !ok {
			i = idx[RegionOther]
		}
		k := &m.Kinds[i]
		k.Count++
		k.Virtual += r.Size
		k.Resident += r.Resident
		m.Virtual += r.Size
		m.Resident += r.Resident
	}
	kinds := m.Kinds[:0]
	for _, k := range m.Kinds {
		if k.Count > 0 {
			kinds = append(kinds, k)
		}
	}
	m.Kinds = kinds
	sort.SliceStable(m.Regions, func(i, j int) bool {
		if m.Regions[i].Resident != m.Regions[j].Resident {
			return m.Regions[i].Resident > m.Regions[j].Resident
		}
		return m.Regions[i].Size > m.Regions[j].Size
	})
	return m
}
