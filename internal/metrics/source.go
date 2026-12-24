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
	NetRx, NetTx          uint64 // bytes, loopback excluded; since pulse started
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
	Mount  string `json:"mount"`
	Device string `json:"device"`
	Type   string `json:"type"`
	Total  uint64 `json:"total_bytes"`
	Used   uint64 `json:"used_bytes"`
	Avail  uint64 `json:"available_bytes"`
}

// Cluster is a group of identical CPU cores sharing an L2 cache — on Apple
// Silicon, e.g. the efficiency cluster and the performance cluster.
type Cluster struct {
	Name      string `json:"name"`        // "Performance", "Efficiency", ...
	Short     string `json:"short"`       // one-letter tag for compact layouts
	CPUs      []int  `json:"cpus"`        // logical CPU indices belonging to this cluster
	L1I       uint64 `json:"l1i_bytes"`   // per-core L1 instruction cache
	L1D       uint64 `json:"l1d_bytes"`   // per-core L1 data cache
	L2        uint64 `json:"l2_bytes"`    // L2 cache
	CPUsPerL2 int    `json:"cpus_per_l2"` // how many cores share one L2
	L3        uint64 `json:"l3_bytes"`    // last-level cache (0 if none or not reported)

	// How many of each cache these cores have, so count × size summed over
	// the clusters is the whole machine's. A cache shared by several clusters
	// is counted in the first. 0 means unknown.
	L1Count int `json:"l1_count"` // of L1I and of L1D: one per physical core
	L2Count int `json:"l2_count"`
	L3Count int `json:"l3_count"`
}

// SystemInfo is static information gathered once at startup.
type SystemInfo struct {
	OS            string `json:"os"`          // runtime.GOOS: "darwin", "linux"
	KernelName    string `json:"kernel_name"` // "Darwin", "Linux"
	Hostname      string `json:"hostname"`
	OSName        string `json:"os_name"`
	OSVersion     string `json:"os_version"`
	OSBuild       string `json:"os_build"`
	KernelRelease string `json:"kernel_release"`
	Model         string `json:"model"`
	Chip          string `json:"chip"`
	Arch          string `json:"arch"`

	MemTotal  uint64 `json:"memory_total_bytes"`
	PageSize  uint64 `json:"page_size_bytes"`
	CacheLine uint64 `json:"cache_line_bytes"`

	LogicalCPUs  int       `json:"logical_cpus"`
	PhysicalCPUs int       `json:"physical_cpus"`
	Clusters     []Cluster `json:"clusters"`    // ordered fastest first
	CPUCluster   []int     `json:"cpu_cluster"` // cluster index for each logical CPU
	// Which cache of each level a logical CPU uses: equal numbers mean the
	// same cache, -1 none. Null if the platform does not say. See SetCaches.
	CPUL1 []int `json:"cpu_l1"`
	CPUL2 []int `json:"cpu_l2"`
	CPUL3 []int `json:"cpu_l3"`

	Registers Registers `json:"registers"` // of one hardware thread

	BootTime time.Time `json:"boot_time"`
	IsRoot   bool      `json:"is_root"`

	Caps Capabilities `json:"capabilities"`
}

// Capabilities records which optional metrics the Source can provide, so the
// UI can hide columns that would otherwise always read zero.
type Capabilities struct {
	ProcCounters bool `json:"process_counters"` // per-process instructions & cycles (IPC)
	ProcEnergy   bool `json:"process_energy"`   // per-process energy (power)
	ProcSyscalls bool `json:"process_syscalls"` // per-process system call counts
	ProcNetwork  bool `json:"process_network"`  // per-process network traffic
}

// ------------------------------------------------------ optional readers --
//
// Not every system can report everything. Rather than widen Source with
// methods most implementations would stub out, these optional interfaces
// are discovered with a type assertion: a Source implements the ones its
// platform supports, and each call may still report false when the data is
// unavailable right now (no cgroup limit, no permission, no GPU).

// LimitsReader reports resource limits imposed on pulse's own environment,
// such as a container's cgroup caps.
type LimitsReader interface {
	Limits() (LimitsRaw, bool)
}

// LimitsRaw holds caps and cumulative usage of the cgroup pulse runs in.
// Zero limits mean "none".
type LimitsRaw struct {
	Source string // "cgroup v2", "cgroup v1", "affinity"
	Path   string // the cgroup, e.g. "/system.slice/docker-1a2b.scope"

	MemLimit       uint64 // bytes
	MemUsage       uint64 // bytes charged to the cgroup, page cache included
	MemReclaimable uint64 // inactive file cache the kernel can drop first
	HasMemUsage    bool

	CPUQuota    float64 // cores' worth of CPU time per period
	CPUUsageNS  uint64  // cumulative CPU time of the whole cgroup
	HasCPUUsage bool
	Periods     uint64 // CFS enforcement periods elapsed
	Throttled   uint64 // periods in which the cgroup hit its quota

	AllowedCPUs int // CPUs in the scheduler affinity mask; 0 if unknown
}

// PowerReader reports cumulative energy counters for hardware domains
// (CPU, GPU, DRAM...), as opposed to energy billed to processes.
type PowerReader interface {
	Power() (PowerRaw, bool)
}

// PowerRaw is a set of hardware power domains.
type PowerRaw struct {
	Domains []PowerDomainRaw
}

// PowerDomainRaw is one hardware domain. Most report a cumulative energy
// counter (NJ), which the Sampler turns into average watts over the
// interval; a few sensors only report instantaneous power (Gauge, Watts).
type PowerDomainRaw struct {
	Name  string  // "CPU", "GPU", "ANE", "DRAM", "Package", "System", ...
	NJ    uint64  // nanojoules since an arbitrary origin, monotonic
	Watts float64 // instantaneous power, when Gauge is set
	Gauge bool
	// Part marks a domain already included in another one (e.g. RAPL's
	// "Cores" inside "Package", or GPU inside the SMC's system total):
	// it is shown but not added to the total.
	Part bool
}

// GPUReader reports instantaneous GPU utilisation.
type GPUReader interface {
	GPU() (GPURaw, bool)
}

// GPURaw is one GPU's state. The driver averages utilisation over its own
// window, so it is a gauge rather than a counter.
type GPURaw struct {
	Name    string
	Util    float64 // busy fraction, 0–1
	MemUsed uint64  // bytes of memory the GPU has in use; 0 if unknown
}

// Explainer is implemented by Sources that can say why an optional metric
// is missing or incomplete on this machine, for `pulse doctor` and the
// debug log. Topics: "power", "power-domains", "gpu", "clocks",
// "clock-steps", "thermal", "pressure", "limits",
// "restricted". It returns empty strings when it has nothing to add; fix,
// when set, is something the user can do about it.
type Explainer interface {
	Explain(topic string) (why, fix string)
}
