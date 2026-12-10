// Package metrics turns raw, cumulative kernel counters into the rates and
// percentages a human wants to see.
//
// The split is deliberate: a Source only *reads* counters (ticks, bytes,
// page counts — all monotonically increasing since boot), while the Sampler
// remembers the previous reading and computes deltas over wall-clock time.
// This is exactly how top(1), htop and Activity Monitor work internally: the
// kernel never tells you "CPU is 40% busy", it tells you "this CPU has spent
// N ticks idle since boot" and you diff two readings.
package metrics

import "time"

// Source reads raw counters from the operating system.
type Source interface {
	SystemInfo() (SystemInfo, error)
	CPUTicks() ([]CPUTicks, error)
	VM() (VMStats, error)
	LoadAvg() ([3]float64, error)
	Processes() ([]ProcRaw, error)
	// ProcessDetail returns the executable path and argv of a process.
	// Either may be empty when the kernel refuses to disclose them.
	ProcessDetail(pid int) (path string, args []string)
	Network() ([]NetIfRaw, error)
	Disk() (DiskRaw, error)
	Filesystems() ([]FSUsage, error)
}

// CPUTicks are cumulative scheduler ticks for one logical CPU, as counted by
// the kernel's clock interrupt: each tick is attributed to the state the CPU
// was in when it fired.
type CPUTicks struct {
	User, System, Idle, Nice uint64
}

// Total returns the sum of all states.
func (t CPUTicks) Total() uint64 { return t.User + t.System + t.Idle + t.Nice }

// VMStats mirrors the kernel's virtual-memory accounting. Page counts must be
// multiplied by PageSize to obtain bytes.
type VMStats struct {
	PageSize uint64
	Total    uint64 // physical RAM, bytes

	Free, Active, Inactive, Speculative, Wired uint64
	Compressor, Purgeable, External, Internal  uint64
	Throttled, Compressed                      uint64

	Faults, COWFaults, Pageins, Pageouts uint64
	Swapins, Swapouts                    uint64
	Compressions, Decompressions         uint64

	SwapTotal, SwapUsed uint64

	PressureAvailable int // percent of memory the kernel considers available, -1 if unknown
	PressureState     int // 1 normal, 2 warning, 4 critical, 0 unknown
}

// ProcRaw is one process as read from the kernel.
type ProcRaw struct {
	PID, PPID      int
	UID            uint32
	Status         uint32 // macOS p_stat code (1 idle … 5 zombie); ignored when State is set
	State          byte   // one-letter state if the OS reports it directly (Linux)
	Nice, Priority int
	Name           string
	User           string // owner name if the source knows it; otherwise resolved from UID
	Start          time.Time

	HasTask   bool // Mach task info was readable
	HasRusage bool // proc_pid_rusage was readable

	Threads, RunningThreads int

	UserNS, SystemNS      uint64
	RSS, VSize, Footprint uint64
	Faults, Pageins, CSW  uint64
	Syscalls              uint64
	DiskRead, DiskWritten uint64
	Instructions, Cycles  uint64
	EnergyNJ              uint64
}

// NetIfRaw holds cumulative counters for one network interface.
type NetIfRaw struct {
	Name                 string
	Up, Loopback         bool
	Virtual              bool // software interface (bridge, veth, …) not backed by hardware
	RxBytes, TxBytes     uint64
	RxPackets, TxPackets uint64
	RxErrors, TxErrors   uint64
}

// DiskRaw holds cumulative block-storage counters summed over all drives.
type DiskRaw struct {
	BytesRead, BytesWritten uint64
	Reads, Writes           uint64
	ReadTimeNS, WriteTimeNS uint64
}

// FSUsage describes the capacity of one mounted filesystem.
type FSUsage struct {
	Mount, Device, Type string
	Total, Used, Avail  uint64
}

// Cluster is a group of identical CPU cores sharing an L2 cache — on Apple
// Silicon, e.g. the efficiency cluster and the performance cluster.
type Cluster struct {
	Name      string // "Performance", "Efficiency", ...
	Short     string // one-letter tag for compact layouts
	CPUs      []int  // logical CPU indices belonging to this cluster
	L1I, L1D  uint64 // per-core L1 instruction / data cache, bytes
	L2        uint64 // L2 cache, bytes
	CPUsPerL2 int    // how many cores share one L2
	L3        uint64 // last-level cache, bytes (0 if none or not reported)
}

// SystemInfo is static information gathered once at startup.
type SystemInfo struct {
	OS            string // runtime.GOOS: "darwin", "linux"
	KernelName    string // "Darwin", "Linux"
	Hostname      string
	OSName        string
	OSVersion     string
	OSBuild       string
	KernelRelease string
	Model         string
	Chip          string
	Arch          string

	MemTotal  uint64
	PageSize  uint64
	CacheLine uint64

	LogicalCPUs  int
	PhysicalCPUs int
	Clusters     []Cluster // ordered fastest first
	CPUCluster   []int     // cluster index for each logical CPU

	BootTime time.Time
	IsRoot   bool

	Caps Capabilities
}

// Capabilities records which optional metrics the Source can provide, so the
// UI can hide columns that would otherwise always read zero.
type Capabilities struct {
	ProcCounters bool // per-process instructions & cycles (IPC)
	ProcEnergy   bool // per-process energy (power)
	ProcSyscalls bool // per-process system call counts
}
