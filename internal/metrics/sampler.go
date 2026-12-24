package metrics

import (
	"fmt"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// procKey identifies a process across samples. PIDs are recycled by the
// kernel, so the start time is part of the identity: a new process that
// happens to reuse a PID must not inherit its predecessor's counters.
type procKey struct {
	pid   int
	start int64
}

type procMeta struct {
	name, command, path string
}

// Sampler converts successive raw readings into a Snapshot. It is not safe
// for concurrent use; call Sample from one goroutine at a time.
type Sampler struct {
	src  Source
	info SystemInfo
	now  func() time.Time

	primed   bool
	prevTime time.Time
	prevCPU  []CPUTicks
	prevVM   VMStats
	prevNet  map[string]NetIfRaw
	prevDisk DiskRaw
	prevProc map[procKey]ProcRaw

	meta  map[procKey]procMeta
	users map[uint32]string

	limits      LimitsReader // optional readers, nil when not implemented
	power       PowerReader
	gpu         GPUReader
	clocks      ClocksReader
	thermal     ThermalReader
	prevLimits  LimitsRaw
	prevClocks  ClocksRaw
	prevThermal ThermalRaw
	hasLimits   bool
	prevEnergy  map[string]uint64
	inspect     inspectState // the process whose details are open
}

// NewSampler reads static system information and takes a baseline reading,
// so that the first call to Sample already yields meaningful rates.
func NewSampler(src Source) (*Sampler, error) {
	return NewSamplerWithClock(src, time.Now)
}

// NewSamplerWithClock is NewSampler with an injectable clock, used by tests
// and by the screenshot generator to simulate time passing.
func NewSamplerWithClock(src Source, now func() time.Time) (*Sampler, error) {
	info, err := src.SystemInfo()
	if err != nil {
		return nil, fmt.Errorf("reading system info: %w", err)
	}
	s := &Sampler{
		src:      src,
		info:     info,
		now:      now,
		prevNet:  map[string]NetIfRaw{},
		prevProc: map[procKey]ProcRaw{},
		meta:     map[procKey]procMeta{},
		users:    map[uint32]string{},

		prevEnergy: map[string]uint64{},
	}
	s.limits, _ = src.(LimitsReader)
	s.power, _ = src.(PowerReader)
	s.gpu, _ = src.(GPUReader)
	s.clocks, _ = src.(ClocksReader)
	s.thermal, _ = src.(ThermalReader)
	if _, err := s.Sample(); err != nil {
		return nil, err
	}
	return s, nil
}

// Info returns static system information.
func (s *Sampler) Info() SystemInfo { return s.info }

// Sample reads all counters and returns rates relative to the previous call.
func (s *Sampler) Sample() (*Snapshot, error) {
	now := s.now()
	dt := now.Sub(s.prevTime).Seconds()
	if !s.primed || dt <= 0 {
		dt = 0
	}

	snap := &Snapshot{Time: now}
	if s.primed {
		snap.Interval = now.Sub(s.prevTime)
	}
	if !s.info.BootTime.IsZero() {
		snap.Uptime = now.Sub(s.info.BootTime)
	}
	if load, err := s.src.LoadAvg(); err == nil {
		snap.Load = load
	}

	ticks, err := s.src.CPUTicks()
	if err != nil {
		return nil, fmt.Errorf("reading CPU ticks: %w", err)
	}
	snap.CPU = s.cpu(ticks)

	vm, err := s.src.VM()
	if err != nil {
		return nil, fmt.Errorf("reading VM statistics: %w", err)
	}
	snap.Memory = s.memory(vm, dt)

	if ifs, err := s.src.Network(); err == nil {
		snap.Network = s.network(ifs, dt)
	}
	if d, err := s.src.Disk(); err == nil {
		snap.Disk = s.disk(d, dt)
	}
	if vols, err := s.src.Filesystems(); err == nil {
		snap.Disk.Volumes = vols
	}

	s.optional(snap, dt)

	procs, err := s.src.Processes()
	if err != nil {
		return nil, fmt.Errorf("reading processes: %w", err)
	}
	snap.Processes, snap.Tasks = s.processes(procs, dt, vm.Total)

	s.prevTime = now
	s.primed = true
	return snap, nil
}

// ---------------------------------------------------------------- CPU ----

func (s *Sampler) cpu(ticks []CPUTicks) CPUSnapshot {
	out := CPUSnapshot{Cores: make([]CPULoad, len(ticks))}
	var curSum, prevSum CPUTicks
	clusterCur := make([]CPUTicks, len(s.info.Clusters))
	clusterPrev := make([]CPUTicks, len(s.info.Clusters))

	for i, cur := range ticks {
		prev := cur // no history yet → zero delta → reported idle
		if i < len(s.prevCPU) {
			prev = s.prevCPU[i]
		}
		out.Cores[i] = LoadFromTicks(cur, prev)
		curSum = addTicks(curSum, cur)
		prevSum = addTicks(prevSum, prev)
		if i < len(s.info.CPUCluster) {
			c := s.info.CPUCluster[i]
			if c >= 0 && c < len(clusterCur) {
				clusterCur[c] = addTicks(clusterCur[c], cur)
				clusterPrev[c] = addTicks(clusterPrev[c], prev)
			}
		}
	}
	out.Total = LoadFromTicks(curSum, prevSum)
	out.Clusters = make([]CPULoad, len(clusterCur))
	for i := range clusterCur {
		out.Clusters[i] = LoadFromTicks(clusterCur[i], clusterPrev[i])
	}
	s.prevCPU = append(s.prevCPU[:0], ticks...)
	return out
}

// LoadFromTicks converts two cumulative tick readings into fractions of time
// spent in each state during the interval between them.
func LoadFromTicks(cur, prev CPUTicks) CPULoad {
	u := delta(cur.User, prev.User)
	sy := delta(cur.System, prev.System)
	id := delta(cur.Idle, prev.Idle)
	n := delta(cur.Nice, prev.Nice)
	total := float64(u + sy + id + n)
	if total == 0 {
		return CPULoad{Idle: 1}
	}
	return CPULoad{
		User:   float64(u) / total,
		System: float64(sy) / total,
		Nice:   float64(n) / total,
		Idle:   float64(id) / total,
	}
}

func addTicks(a, b CPUTicks) CPUTicks {
	return CPUTicks{a.User + b.User, a.System + b.System, a.Idle + b.Idle, a.Nice + b.Nice}
}

// ------------------------------------------------------------- Memory ----

func (s *Sampler) memory(vm VMStats, dt float64) MemorySnapshot {
	m := MemoryFromVM(vm)
	if s.primed && dt > 0 {
		p := s.prevVM
		m.FaultsPS = rate(vm.Faults, p.Faults, dt)
		m.PageinsPS = rate(vm.Pageins, p.Pageins, dt)
		m.PageoutsPS = rate(vm.Pageouts, p.Pageouts, dt)
		m.SwapinsPS = rate(vm.Swapins, p.Swapins, dt)
		m.SwapoutsPS = rate(vm.Swapouts, p.Swapouts, dt)
		m.CompressionsPS = rate(vm.Compressions, p.Compressions, dt)
		m.DecompressionsPS = rate(vm.Decompressions, p.Decompressions, dt)
	}
	s.prevVM = vm
	return m
}

// MemoryFromVM derives Activity Monitor's memory categories from raw page
// counts:
//
//	App        = internal (anonymous) pages − purgeable pages
//	Wired      = wired pages
//	Compressed = pages occupied by the compressor
//	Cached     = external (file-backed) pages + purgeable pages
//	Used       = App + Wired + Compressed
func MemoryFromVM(vm VMStats) MemorySnapshot {
	ps := vm.PageSize
	app := sub(vm.Internal, vm.Purgeable) * ps
	wired := vm.Wired * ps
	compressed := vm.Compressor * ps
	cached := (vm.External + vm.Purgeable) * ps
	used := app + wired + compressed

	m := MemorySnapshot{
		Total:              vm.Total,
		Used:               used,
		App:                app,
		Wired:              wired,
		Compressed:         compressed,
		CompressedOriginal: vm.Compressed * ps,
		Cached:             cached,
		Free:               sub(vm.Total, used+cached),
		SwapTotal:          vm.SwapTotal,
		SwapUsed:           vm.SwapUsed,
		PressureAvailable:  vm.PressureAvailable,
		PageSize:           ps,
	}
	switch vm.PressureState {
	case 1:
		m.Pressure = PressureNormal
	case 2:
		m.Pressure = PressureWarning
	case 4:
		m.Pressure = PressureCritical
	}
	return m
}

// ------------------------------------------------------------ Network ----

func (s *Sampler) network(ifs []NetIfRaw, dt float64) NetworkSnapshot {
	var out NetworkSnapshot
	next := make(map[string]NetIfRaw, len(ifs))
	// Software interfaces (bridges, veth pairs) carry traffic that is also
	// counted on a physical NIC; summing both would double-count. Only fall
	// back to them when there is no hardware interface at all (containers).
	hasPhysical := false
	for _, cur := range ifs {
		if cur.Up && !cur.Loopback && !cur.Virtual {
			hasPhysical = true
		}
	}
	for _, cur := range ifs {
		next[cur.Name] = cur
		if cur.Loopback || !cur.Up || (hasPhysical && cur.Virtual) {
			continue
		}
		out.RxTotal += cur.RxBytes
		out.TxTotal += cur.TxBytes
		if cur.RxBytes == 0 && cur.TxBytes == 0 {
			continue
		}
		ni := NetInterface{Name: cur.Name, RxTotal: cur.RxBytes, TxTotal: cur.TxBytes}
		if prev, ok := s.prevNet[cur.Name]; ok && dt > 0 {
			ni.RxBps = rate(cur.RxBytes, prev.RxBytes, dt)
			ni.TxBps = rate(cur.TxBytes, prev.TxBytes, dt)
			out.RxPps += rate(cur.RxPackets, prev.RxPackets, dt)
			out.TxPps += rate(cur.TxPackets, prev.TxPackets, dt)
		}
		out.RxBps += ni.RxBps
		out.TxBps += ni.TxBps
		out.Interfaces = append(out.Interfaces, ni)
	}
	sort.SliceStable(out.Interfaces, func(i, j int) bool {
		a, b := out.Interfaces[i], out.Interfaces[j]
		if ra, rb := a.RxBps+a.TxBps, b.RxBps+b.TxBps; ra != rb {
			return ra > rb
		}
		return a.RxTotal+a.TxTotal > b.RxTotal+b.TxTotal
	})
	s.prevNet = next
	return out
}

// --------------------------------------------------------------- Disk ----

func (s *Sampler) disk(d DiskRaw, dt float64) DiskSnapshot {
	out := DiskSnapshot{ReadTotal: d.BytesRead, WriteTotal: d.BytesWritten}
	if s.primed && dt > 0 {
		p := s.prevDisk
		out.ReadBps = rate(d.BytesRead, p.BytesRead, dt)
		out.WriteBps = rate(d.BytesWritten, p.BytesWritten, dt)
		out.ReadOps = rate(d.Reads, p.Reads, dt)
		out.WriteOps = rate(d.Writes, p.Writes, dt)
		if n := delta(d.Reads, p.Reads); n > 0 {
			out.ReadLatency = float64(delta(d.ReadTimeNS, p.ReadTimeNS)) / float64(n) / 1e6
		}
		if n := delta(d.Writes, p.Writes); n > 0 {
			out.WriteLatency = float64(delta(d.WriteTimeNS, p.WriteTimeNS)) / float64(n) / 1e6
		}
	}
	s.prevDisk = d
	return out
}

// ----------------------------------------------------------- Optional ----

func (s *Sampler) optional(snap *Snapshot, dt float64) {
	if s.limits != nil {
		if l, ok := s.limits.Limits(); ok {
			snap.Limits = s.limitsSnap(l, dt)
		} else {
			s.hasLimits = false
		}
	}
	if s.power != nil {
		if p, ok := s.power.Power(); ok {
			snap.Power = s.powerSnap(p, dt)
		}
	}
	if s.gpu != nil {
		if g, ok := s.gpu.GPU(); ok {
			snap.GPU = &GPUSnapshot{Name: g.Name, Util: clamp01(g.Util), MemUsed: g.MemUsed}
		}
	}
	if s.clocks != nil {
		if c, ok := s.clocks.Clocks(); ok {
			snap.Clocks = s.clocksSnap(c)
		}
	}
	if s.thermal != nil {
		if t, ok := s.thermal.Thermal(); ok {
			snap.Thermal = s.thermalSnap(t, dt)
		}
	}
}

func (s *Sampler) limitsSnap(l LimitsRaw, dt float64) *LimitsSnapshot {
	out := &LimitsSnapshot{
		Source: l.Source, Path: l.Path,
		MemLimit: l.MemLimit, MemUsage: l.MemUsage, MemUsed: sub(l.MemUsage, l.MemReclaimable),
		CPULimit: l.CPUQuota, AllowedCPUs: l.AllowedCPUs,
	}
	if p := s.prevLimits; s.hasLimits && dt > 0 {
		if l.HasCPUUsage && p.HasCPUUsage {
			out.CPUUsed = float64(delta(l.CPUUsageNS, p.CPUUsageNS)) / (dt * 1e9)
		}
		if n := delta(l.Periods, p.Periods); n > 0 {
			out.ThrottledPct = float64(delta(l.Throttled, p.Throttled)) / float64(n) * 100
		}
	}
	s.prevLimits, s.hasLimits = l, true
	return out
}

func (s *Sampler) powerSnap(p PowerRaw, dt float64) *PowerSnapshot {
	out := &PowerSnapshot{Domains: make([]PowerDomain, 0, len(p.Domains))}
	next := make(map[string]uint64, len(p.Domains))
	for _, d := range p.Domains {
		w := d.Watts
		if !d.Gauge {
			next[d.Name] = d.NJ
			w = 0
			if prev, ok := s.prevEnergy[d.Name]; ok {
				w = rate(d.NJ, prev, dt) / 1e9
			}
		}
		out.Domains = append(out.Domains, PowerDomain{Name: d.Name, Watts: w, Part: d.Part})
		if !d.Part {
			out.Total += w
		}
	}
	s.prevEnergy = next
	return out
}

// ---------------------------------------------------------- Processes ----

func (s *Sampler) processes(raw []ProcRaw, dt float64, memTotal uint64) ([]Process, TaskSummary) {
	out := make([]Process, 0, len(raw))
	next := make(map[procKey]ProcRaw, len(raw))
	nextMeta := make(map[procKey]procMeta, len(raw))
	var sum TaskSummary

	for _, r := range raw {
		key := procKey{r.PID, r.Start.UnixNano()}
		next[key] = r

		meta, ok := s.meta[key]
		if !ok {
			path, args := s.src.ProcessDetail(r.PID)
			meta = describe(r.Name, path, args)
		}
		nextMeta[key] = meta

		p := Process{
			PID:          r.PID,
			PPID:         r.PPID,
			UID:          r.UID,
			User:         s.userName(r.UID, r.User),
			Name:         meta.name,
			Command:      meta.command,
			Path:         meta.path,
			State:        ProcState(stateLetter(r)),
			Nice:         r.Nice,
			Priority:     r.Priority,
			CPUTime:      time.Duration(r.UserNS + r.SystemNS),
			RSS:          r.RSS,
			VSize:        r.VSize,
			Memory:       r.Footprint,
			Threads:      r.Threads,
			Running:      r.RunningThreads,
			DiskRead:     r.DiskRead,
			DiskWritten:  r.DiskWritten,
			Instructions: r.Instructions,
			Cycles:       r.Cycles,
			Faults:       r.Faults,
			Pageins:      r.Pageins,
			CSW:          r.CSW,
			Syscalls:     r.Syscalls,
			Start:        r.Start,
			Restricted:   !r.HasTask,
			HasRusage:    r.HasRusage,
		}
		if p.Memory == 0 {
			p.Memory = r.RSS
		}
		if memTotal > 0 {
			p.MemPct = float64(p.Memory) / float64(memTotal) * 100
		}
		if r.Cycles > 0 {
			p.LifetimeIPC = float64(r.Instructions) / float64(r.Cycles)
		}

		if prev, ok := s.prevProc[key]; ok && dt > 0 {
			ns := dt * 1e9
			p.UserCPU = float64(delta(r.UserNS, prev.UserNS)) / ns * 100
			p.SysCPU = float64(delta(r.SystemNS, prev.SystemNS)) / ns * 100
			p.CPU = p.UserCPU + p.SysCPU
			p.DiskReadBps = rate(r.DiskRead, prev.DiskRead, dt)
			p.DiskWriteBps = rate(r.DiskWritten, prev.DiskWritten, dt)
			p.NetRxBps = rate(r.NetRx, prev.NetRx, dt)
			p.NetTxBps = rate(r.NetTx, prev.NetTx, dt)
			p.FaultsPS = rate(r.Faults, prev.Faults, dt)
			p.CSWPS = rate(r.CSW, prev.CSW, dt)
			p.SyscallsPS = rate(r.Syscalls, prev.Syscalls, dt)
			p.PowerW = rate(r.EnergyNJ, prev.EnergyNJ, dt) / 1e9
			// IPC is only meaningful when the process actually ran for a
			// while; below ~1M cycles the ratio is mostly noise.
			if dc := delta(r.Cycles, prev.Cycles); dc > 1_000_000 {
				p.IPC = float64(delta(r.Instructions, prev.Instructions)) / float64(dc)
			}
		}

		sum.Processes++
		sum.Threads += r.Threads
		if p.State == 'R' {
			sum.Running++
		}
		if p.Restricted {
			sum.Restricted++
		}
		out = append(out, p)
	}
	s.prevProc = next
	s.meta = nextMeta
	return out, sum
}

// describe picks the most informative display name and command line.
func describe(name, path string, args []string) procMeta {
	m := procMeta{name: name, path: path, command: name}
	if path != "" {
		if base := filepath.Base(path); len(base) >= len(name) {
			m.name = base
		}
		m.command = path
	}
	if len(args) > 0 {
		m.command = strings.TrimSpace(strings.Join(args, " "))
		// Kernels truncate process names (15 chars on Linux, 32 on macOS).
		// When the executable path is hidden, argv[0] often has the full one.
		if path == "" && name != "" {
			if base := filepath.Base(args[0]); len(base) > len(name) && strings.HasPrefix(base, name) {
				m.name = base
			}
		}
	}
	if m.name == "" {
		m.name = "?"
	}
	if m.command == "" {
		m.command = m.name
	}
	return m
}

func stateLetter(r ProcRaw) byte {
	if r.State != 0 {
		return r.State
	}
	switch r.Status {
	case 1:
		return 'I'
	case 4:
		return 'T'
	case 5:
		return 'Z'
	}
	if !r.HasTask {
		return '?'
	}
	if r.RunningThreads > 0 {
		return 'R'
	}
	return 'S'
}

func (s *Sampler) userName(uid uint32, known string) string {
	if known != "" {
		return known
	}
	if n, ok := s.users[uid]; ok {
		return n
	}
	n := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(n); err == nil {
		n = u.Username
	}
	s.users[uid] = n
	return n
}

// -------------------------------------------------------------- helpers --

// delta returns cur−prev, or 0 if the counter went backwards (reset/wrap).
func delta(cur, prev uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}

func sub(a, b uint64) uint64 { return delta(a, b) }

func rate(cur, prev uint64, dt float64) float64 {
	if dt <= 0 {
		return 0
	}
	return float64(delta(cur, prev)) / dt
}
