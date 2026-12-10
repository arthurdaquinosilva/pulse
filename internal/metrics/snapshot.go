package metrics

import "time"

// Snapshot is everything the UI needs for one frame. All rates are per
// second, all percentages are 0–100 unless stated otherwise.
type Snapshot struct {
	Time     time.Time     `json:"time"`
	Interval time.Duration `json:"interval_ns"`
	Uptime   time.Duration `json:"uptime_ns"`
	Load     [3]float64    `json:"load_avg"`

	CPU     CPUSnapshot     `json:"cpu"`
	Memory  MemorySnapshot  `json:"memory"`
	Network NetworkSnapshot `json:"network"`
	Disk    DiskSnapshot    `json:"disk"`

	Processes []Process   `json:"processes"`
	Tasks     TaskSummary `json:"tasks"`
}

// CPULoad splits utilisation into the states the scheduler accounts for.
// Values are fractions in [0, 1] and sum to 1.
type CPULoad struct {
	User   float64 `json:"user"`
	System float64 `json:"system"`
	Nice   float64 `json:"nice"`
	Idle   float64 `json:"idle"`
}

// Busy is the fraction of time the CPU was doing anything but idling.
func (l CPULoad) Busy() float64 { return clamp01(1 - l.Idle) }

// CPUSnapshot holds per-core, per-cluster and total utilisation.
type CPUSnapshot struct {
	Total    CPULoad   `json:"total"`
	Cores    []CPULoad `json:"cores"`
	Clusters []CPULoad `json:"clusters"` // aligned with SystemInfo.Clusters
}

// MemorySnapshot uses the same categories as Activity Monitor.
type MemorySnapshot struct {
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"` // App + Wired + Compressed

	App        uint64 `json:"app"`        // anonymous memory owned by processes
	Wired      uint64 `json:"wired"`      // pinned; can never be paged out
	Compressed uint64 `json:"compressed"` // RAM occupied by the compressor
	// CompressedOriginal is how much data the compressor holds, measured
	// before compression. Its ratio to Compressed is the compression ratio.
	CompressedOriginal uint64 `json:"compressed_original"`
	Cached             uint64 `json:"cached"` // file-backed + purgeable; reclaimable
	Free               uint64 `json:"free"`

	SwapTotal uint64 `json:"swap_total"`
	SwapUsed  uint64 `json:"swap_used"`

	PressureAvailable int           `json:"pressure_available"`
	Pressure          PressureLevel `json:"pressure"`
	PageSize          uint64        `json:"page_size"`

	FaultsPS         float64 `json:"faults_ps"`
	PageinsPS        float64 `json:"pageins_ps"`
	PageoutsPS       float64 `json:"pageouts_ps"`
	SwapinsPS        float64 `json:"swapins_ps"`
	SwapoutsPS       float64 `json:"swapouts_ps"`
	CompressionsPS   float64 `json:"compressions_ps"`
	DecompressionsPS float64 `json:"decompressions_ps"`
}

// UsedFraction returns Used/Total in [0, 1].
func (m MemorySnapshot) UsedFraction() float64 { return ratio(m.Used, m.Total) }

// PressureLevel is the kernel's own judgement of memory scarcity.
type PressureLevel int

const (
	PressureUnknown PressureLevel = iota
	PressureNormal
	PressureWarning
	PressureCritical
)

func (p PressureLevel) String() string {
	switch p {
	case PressureNormal:
		return "Normal"
	case PressureWarning:
		return "Warning"
	case PressureCritical:
		return "Critical"
	}
	return "Unknown"
}

// MarshalText makes the level readable in JSON output.
func (p PressureLevel) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// NetworkSnapshot aggregates all non-loopback interfaces.
type NetworkSnapshot struct {
	RxBps      float64        `json:"rx_bytes_ps"`
	TxBps      float64        `json:"tx_bytes_ps"`
	RxPps      float64        `json:"rx_packets_ps"`
	TxPps      float64        `json:"tx_packets_ps"`
	RxTotal    uint64         `json:"rx_total"`
	TxTotal    uint64         `json:"tx_total"`
	Interfaces []NetInterface `json:"interfaces"` // busiest first
}

// NetInterface is the per-interface view.
type NetInterface struct {
	Name    string  `json:"name"`
	RxBps   float64 `json:"rx_bytes_ps"`
	TxBps   float64 `json:"tx_bytes_ps"`
	RxTotal uint64  `json:"rx_total"`
	TxTotal uint64  `json:"tx_total"`
}

// DiskSnapshot aggregates block-device I/O and filesystem capacity.
type DiskSnapshot struct {
	ReadBps      float64   `json:"read_bytes_ps"`
	WriteBps     float64   `json:"write_bytes_ps"`
	ReadOps      float64   `json:"read_ops_ps"`
	WriteOps     float64   `json:"write_ops_ps"`
	ReadLatency  float64   `json:"read_latency_ms"`  // average per op in the interval
	WriteLatency float64   `json:"write_latency_ms"` // average per op in the interval
	ReadTotal    uint64    `json:"read_total"`
	WriteTotal   uint64    `json:"write_total"`
	Volumes      []FSUsage `json:"volumes"`
}

// Process is one row of the process table.
type Process struct {
	PID     int    `json:"pid"`
	PPID    int    `json:"ppid"`
	UID     uint32 `json:"uid"`
	User    string `json:"user"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Path    string `json:"path,omitempty"`

	State    byte `json:"-"`
	Nice     int  `json:"nice"`
	Priority int  `json:"priority"`

	CPU     float64       `json:"cpu_percent"` // 100 = one full core
	UserCPU float64       `json:"user_percent"`
	SysCPU  float64       `json:"sys_percent"`
	CPUTime time.Duration `json:"cpu_time_ns"`

	Memory uint64  `json:"memory"` // physical footprint (falls back to RSS)
	RSS    uint64  `json:"rss"`
	VSize  uint64  `json:"vsize"`
	MemPct float64 `json:"mem_percent"`

	Threads int `json:"threads"`
	Running int `json:"running_threads"`

	DiskReadBps  float64 `json:"disk_read_ps"`
	DiskWriteBps float64 `json:"disk_write_ps"`
	DiskRead     uint64  `json:"disk_read_total"`
	DiskWritten  uint64  `json:"disk_written_total"`

	IPC          float64 `json:"ipc"`          // this interval; 0 when unknown
	LifetimeIPC  float64 `json:"lifetime_ipc"` // since process start
	Instructions uint64  `json:"instructions"`
	Cycles       uint64  `json:"cycles"`
	PowerW       float64 `json:"power_watts"`

	FaultsPS   float64 `json:"faults_ps"`
	CSWPS      float64 `json:"ctx_switches_ps"`
	SyscallsPS float64 `json:"syscalls_ps"`
	Faults     uint64  `json:"faults"`
	Pageins    uint64  `json:"pageins"`
	CSW        uint64  `json:"ctx_switches"`
	Syscalls   uint64  `json:"syscalls"`

	Start time.Time `json:"start"`

	// Restricted is true when the kernel refused task-level details
	// (another user's process and we are not root).
	Restricted bool `json:"restricted"`
	HasRusage  bool `json:"-"`
}

// StateName returns a human description of the process state letter.
func (p Process) StateName() string { return StateName(p.State) }

// StateName maps the one-letter process state to words.
func StateName(s byte) string {
	switch s {
	case 'R':
		return "Running"
	case 'S':
		return "Sleeping"
	case 'T':
		return "Stopped"
	case 'Z':
		return "Zombie"
	case 'D':
		return "Disk sleep (uninterruptible)"
	case 'I':
		return "Idle"
	}
	return "Unknown (restricted)"
}

// TaskSummary counts processes and threads.
type TaskSummary struct {
	Processes  int `json:"processes"`
	Threads    int `json:"threads"`
	Running    int `json:"running"`
	Restricted int `json:"restricted"`
}

func clamp01(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}

func ratio(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return clamp01(float64(a) / float64(b))
}
