package metrics

import (
	"fmt"
	"time"
)

// Snapshot is everything the UI needs for one frame.
//
// Its JSON form is pulse's public output format, documented in docs/json.md.
// Field names follow one convention, checked by a test: byte quantities end
// in _bytes, per-second rates in _ps, durations in _ns or _ms, fractions
// (0–1) in _ratio and percentages (0–100) in _percent. Renaming a field is a
// breaking change: bump SchemaVersion.
type Snapshot struct {
	Time     time.Time     `json:"time"`
	Interval time.Duration `json:"interval_ns"`
	Uptime   time.Duration `json:"uptime_ns"`
	Load     [3]float64    `json:"load_avg"`

	CPU     CPUSnapshot     `json:"cpu"`
	Memory  MemorySnapshot  `json:"memory"`
	Network NetworkSnapshot `json:"network"`
	Disk    DiskSnapshot    `json:"disk"`

	// Optional sections, nil when the platform cannot provide them.
	Limits *LimitsSnapshot `json:"limits,omitempty"`
	Power  *PowerSnapshot  `json:"power,omitempty"`
	GPU    *GPUSnapshot    `json:"gpu,omitempty"`
	// Clocks is each CPU's average speed; Thermal is temperatures, fans
	// and thermal pressure.
	Clocks  *ClocksSnapshot  `json:"clocks,omitempty"`
	Thermal *ThermalSnapshot `json:"thermal,omitempty"`

	Processes []Process   `json:"processes"`
	Tasks     TaskSummary `json:"tasks"`
}

// LimitsSnapshot describes the caps on pulse's own cgroup and how close the
// cgroup is to them.
type LimitsSnapshot struct {
	Source string `json:"source"`
	Path   string `json:"path,omitempty"`

	MemLimit uint64 `json:"memory_limit_bytes,omitempty"`
	// MemUsed is the cgroup's working set: its charge minus inactive file
	// cache, the number the OOM killer effectively compares to the limit
	// (and what docker stats and kubectl top report).
	MemUsed  uint64 `json:"memory_used_bytes"`
	MemUsage uint64 `json:"memory_charged_bytes"`

	CPULimit     float64 `json:"cpu_limit_cores,omitempty"`
	CPUUsed      float64 `json:"cpu_used_cores"`
	ThrottledPct float64 `json:"throttled_percent"` // of enforcement periods this interval
	AllowedCPUs  int     `json:"allowed_cpus,omitempty"`
}

// MemFraction is MemUsed/MemLimit, or 0 without a limit.
func (l *LimitsSnapshot) MemFraction() float64 { return ratio(l.MemUsed, l.MemLimit) }

// PowerSnapshot is power drawn by hardware domains over the last interval.
type PowerSnapshot struct {
	Total   float64       `json:"total_watts"`
	Domains []PowerDomain `json:"domains"`
}

// PowerDomain is one hardware domain's average power.
type PowerDomain struct {
	Name  string  `json:"name"`
	Watts float64 `json:"watts"`
	Part  bool    `json:"part_of_another"`
}

// Watts returns the named domain's power and whether it exists.
func (p *PowerSnapshot) Watts(name string) (float64, bool) {
	for _, d := range p.Domains {
		if d.Name == name {
			return d.Watts, true
		}
	}
	return 0, false
}

// GPUSnapshot is the GPU's current state.
type GPUSnapshot struct {
	Name    string  `json:"name"`
	Util    float64 `json:"utilization_ratio"` // 0–1
	MemUsed uint64  `json:"memory_used_bytes,omitempty"`
}

// CPULoad splits utilisation into the states the scheduler accounts for.
// Values are fractions in [0, 1] and sum to 1.
type CPULoad struct {
	User   float64 `json:"user_ratio"`
	System float64 `json:"system_ratio"`
	Nice   float64 `json:"nice_ratio"`
	Idle   float64 `json:"idle_ratio"`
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
	Total uint64 `json:"total_bytes"`
	Used  uint64 `json:"used_bytes"` // App + Wired + Compressed

	App        uint64 `json:"app_bytes"`        // anonymous memory owned by processes
	Wired      uint64 `json:"wired_bytes"`      // pinned; can never be paged out
	Compressed uint64 `json:"compressed_bytes"` // RAM occupied by the compressor
	// CompressedOriginal is how much data the compressor holds, measured
	// before compression. Its ratio to Compressed is the compression ratio.
	CompressedOriginal uint64 `json:"compressed_original_bytes"`
	Cached             uint64 `json:"cached_bytes"` // file-backed + purgeable; reclaimable
	Free               uint64 `json:"free_bytes"`

	SwapTotal uint64 `json:"swap_total_bytes"`
	SwapUsed  uint64 `json:"swap_used_bytes"`

	PressureAvailable int           `json:"pressure_available_percent"`
	Pressure          PressureLevel `json:"pressure"`
	PageSize          uint64        `json:"page_size_bytes"`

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

// UnmarshalText reads a level written by MarshalText.
func (p *PressureLevel) UnmarshalText(b []byte) error {
	for l := PressureUnknown; l <= PressureCritical; l++ {
		if l.String() == string(b) {
			*p = l
			return nil
		}
	}
	return fmt.Errorf("unknown memory pressure level %q", b)
}

// NetworkSnapshot aggregates all non-loopback interfaces.
type NetworkSnapshot struct {
	RxBps      float64        `json:"rx_bytes_ps"`
	TxBps      float64        `json:"tx_bytes_ps"`
	RxPps      float64        `json:"rx_packets_ps"`
	TxPps      float64        `json:"tx_packets_ps"`
	RxTotal    uint64         `json:"rx_total_bytes"`
	TxTotal    uint64         `json:"tx_total_bytes"`
	Interfaces []NetInterface `json:"interfaces"` // busiest first
}

// NetInterface is the per-interface view.
type NetInterface struct {
	Name    string  `json:"name"`
	RxBps   float64 `json:"rx_bytes_ps"`
	TxBps   float64 `json:"tx_bytes_ps"`
	RxTotal uint64  `json:"rx_total_bytes"`
	TxTotal uint64  `json:"tx_total_bytes"`
}

// DiskSnapshot aggregates block-device I/O and filesystem capacity.
type DiskSnapshot struct {
	ReadBps      float64   `json:"read_bytes_ps"`
	WriteBps     float64   `json:"write_bytes_ps"`
	ReadOps      float64   `json:"read_ops_ps"`
	WriteOps     float64   `json:"write_ops_ps"`
	ReadLatency  float64   `json:"read_latency_ms"`  // average per op in the interval
	WriteLatency float64   `json:"write_latency_ms"` // average per op in the interval
	ReadTotal    uint64    `json:"read_total_bytes"`
	WriteTotal   uint64    `json:"write_total_bytes"`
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

	State    ProcState `json:"state"`
	Nice     int       `json:"nice"`
	Priority int       `json:"priority"`

	CPU     float64       `json:"cpu_percent"` // 100 = one full core
	UserCPU float64       `json:"cpu_user_percent"`
	SysCPU  float64       `json:"cpu_system_percent"`
	CPUTime time.Duration `json:"cpu_time_ns"`

	Memory uint64  `json:"memory_bytes"` // physical footprint (falls back to RSS)
	RSS    uint64  `json:"rss_bytes"`
	VSize  uint64  `json:"virtual_bytes"`
	MemPct float64 `json:"memory_percent"`

	Threads int `json:"threads"`
	Running int `json:"running_threads"`

	DiskReadBps  float64 `json:"disk_read_bytes_ps"`
	DiskWriteBps float64 `json:"disk_write_bytes_ps"`
	NetRxBps     float64 `json:"net_rx_bytes_ps"`
	NetTxBps     float64 `json:"net_tx_bytes_ps"`
	DiskRead     uint64  `json:"disk_read_total_bytes"`
	DiskWritten  uint64  `json:"disk_write_total_bytes"`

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

	Start time.Time `json:"start_time"`

	// Restricted is true when the kernel refused task-level details
	// (another user's process and we are not root).
	Restricted bool `json:"restricted"`
	HasRusage  bool `json:"has_rusage"`
}

// ProcState is the one-letter scheduler state: R running, S sleeping,
// D uninterruptible disk sleep, T stopped, Z zombie, I idle, ? unknown.
type ProcState byte

// MarshalText writes the state as its letter rather than a number.
func (s ProcState) MarshalText() ([]byte, error) {
	if s == 0 {
		return []byte("?"), nil
	}
	return []byte{byte(s)}, nil
}

// UnmarshalText reads a state letter.
func (s *ProcState) UnmarshalText(b []byte) error {
	if len(b) != 1 {
		return fmt.Errorf("process state %q is not one letter", b)
	}
	*s = ProcState(b[0])
	return nil
}

// StateName returns a human description of the process state letter.
func (p Process) StateName() string { return StateName(byte(p.State)) }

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

// SchemaVersion is the version of pulse's JSON output (Document, and the
// snapshots inside recordings). It changes only when a field is renamed,
// removed or changes meaning; new fields can appear at any time, so readers
// should ignore fields they don't know.
const SchemaVersion = 1

// Document is one JSON object written by `pulse --json`, and one line of
// `pulse --json --stream`: every line stands alone, system info included.
type Document struct {
	Schema   int         `json:"schema"`
	Pulse    string      `json:"pulse"` // the pulse version that wrote it
	System   *SystemInfo `json:"system"`
	Snapshot *Snapshot   `json:"snapshot"`
}
