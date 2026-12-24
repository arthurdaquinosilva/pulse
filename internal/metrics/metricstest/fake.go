// Package metricstest provides a deterministic metrics.Source for tests.
package metricstest

import (
	"fmt"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Fake is a metrics.Source whose counters advance by a fixed amount on every
// read, so rates are predictable.
type Fake struct {
	Info  metrics.SystemInfo
	Procs int
	step  uint64

	// Optional sections; zero values mean "not available".
	Churn        bool               // replace a fifth of the processes on every read
	Container    *metrics.LimitsRaw // advanced by 0.5 CPU-seconds per read
	PowerDomains []string           // each draws 1 W more than the last
	GPUName      string             // reports 40% utilisation
	// Clocks enables per-CPU residency counters: each read, every CPU spends
	// 3 ticks at the top of its steps (StepsMHz) and 1 at the bottom.
	StepsMHz []float64
	// Thermal enables a thermal reading: these sensors, one fan, and
	// ThermalPressure.
	Sensors         []metrics.Sensor
	ThermalPressure string
	Throttles       bool // adds a throttle counter that grows by 2 per read

	inspects int
}

// New returns a Fake with 12 cores of three types.
func New() *Fake {
	cpuCluster := []int{2, 2, 2, 2, 2, 2, 0, 0, 1, 1, 1, 1}
	f := &Fake{
		Procs: 300,
		Info: metrics.SystemInfo{
			OS: "darwin", KernelName: "Darwin",
			Caps:     metrics.Capabilities{ProcCounters: true, ProcEnergy: true, ProcSyscalls: true, ProcNetwork: true},
			Hostname: "test-host.local", OSName: "macOS", OSVersion: "99.0", OSBuild: "T1",
			KernelRelease: "99.0.0", Model: "Mac0,0", Chip: "Test Chip", Arch: "arm64",
			MemTotal: 16 << 30, PageSize: 16384, CacheLine: 128,
			LogicalCPUs: 12, PhysicalCPUs: 12,
			Clusters: []metrics.Cluster{
				{Name: "Super", Short: "S", CPUs: []int{6, 7}, L1I: 192 << 10, L1D: 128 << 10, L2: 20 << 20, CPUsPerL2: 2},
				{Name: "Performance", Short: "P", CPUs: []int{8, 9, 10, 11}, L1I: 128 << 10, L1D: 64 << 10, L2: 20 << 20, CPUsPerL2: 4},
				{Name: "Efficiency", Short: "E", CPUs: []int{0, 1, 2, 3, 4, 5}, L1I: 160 << 10, L1D: 96 << 10, L2: 8 << 20, CPUsPerL2: 6},
			},
			CPUCluster: cpuCluster,
			Registers:  metrics.RegistersOf("arm64", false, false),
			BootTime:   time.Now().Add(-50 * time.Hour),
		},
	}
	// The Super and Performance cores share one L2, as on an M6.
	f.Info.SetCaches([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}, []int{0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1}, nil)
	return f
}

// NewContainer returns a Linux Fake confined by a cgroup: 1.5 CPUs,
// 2 GiB of memory and two allowed cores.
func NewContainer() *Fake {
	f := NewLinux()
	f.Container = &metrics.LimitsRaw{
		Source: "cgroup v2", Path: "/", MemLimit: 2 << 30, MemUsage: 1800 << 20, MemReclaimable: 200 << 20,
		HasMemUsage: true, CPUQuota: 1.5, HasCPUUsage: true, AllowedCPUs: 2,
	}
	return f
}

// NewLinux returns a Fake that looks like an 8-thread x86 Linux box with
// SMT, an L3 cache and no per-process counters or energy.
func NewLinux() *Fake {
	f := New()
	cpus := []int{0, 1, 2, 3, 4, 5, 6, 7}
	f.Info.OS, f.Info.KernelName = "linux", "Linux"
	f.Info.OSName, f.Info.OSVersion, f.Info.OSBuild = "Ubuntu", "24.04", ""
	f.Info.Chip, f.Info.Arch, f.Info.Model = "Intel(R) Core(TM) i7-1165G7", "x86_64", "LENOVO 20XW"
	f.Info.Caps = metrics.Capabilities{}
	f.Info.PageSize, f.Info.CacheLine = 4096, 64
	f.Info.LogicalCPUs, f.Info.PhysicalCPUs = 8, 4
	f.Info.Clusters = []metrics.Cluster{{Name: "CPU", Short: "C", CPUs: cpus, L1I: 32 << 10, L1D: 48 << 10, L2: 1280 << 10, CPUsPerL2: 2, L3: 12 << 20}}
	f.Info.Registers = metrics.RegistersOf(f.Info.Arch, true, true)
	f.Info.CPUCluster = make([]int, 8)
	smt := []int{0, 1, 2, 3, 0, 1, 2, 3} // CPU n and n+4 are one core
	f.Info.SetCaches(smt, smt, make([]int, 8))
	return f
}

var _ metrics.Source = (*Fake)(nil)

func (f *Fake) SystemInfo() (metrics.SystemInfo, error) { return f.Info, nil }

func (f *Fake) CPUTicks() ([]metrics.CPUTicks, error) {
	f.step++
	out := make([]metrics.CPUTicks, f.Info.LogicalCPUs)
	for i := range out {
		busy := uint64(i * 8) // core i is i*8% busy
		out[i] = metrics.CPUTicks{
			User:   f.step * busy * 2 / 3,
			System: f.step * busy / 3,
			Idle:   f.step * (100 - busy),
		}
	}
	return out, nil
}

func (f *Fake) VM() (metrics.VMStats, error) {
	return metrics.VMStats{
		PageSize: 16384, Total: 16 << 30,
		Internal: 400_000, Purgeable: 10_000, Wired: 100_000, Compressor: 150_000,
		External: 200_000, Compressed: 400_000,
		Faults: f.step * 1000, Pageins: f.step * 10, Pageouts: f.step,
		SwapTotal: 2 << 30, SwapUsed: 256 << 20,
		PressureAvailable: 55, PressureState: 1,
	}, nil
}

func (f *Fake) LoadAvg() ([3]float64, error) { return [3]float64{3.2, 2.1, 1.5}, nil }

func (f *Fake) Processes() ([]metrics.ProcRaw, error) {
	out := make([]metrics.ProcRaw, f.Procs)
	start := time.Unix(1_700_000_000, 0)
	for i := range out {
		pid := i + 1
		ppid := 1
		if i > 10 {
			ppid = (i % 10) + 2
		}
		pstart := start
		if f.Churn && i%5 == 4 {
			// Short-lived processes: a fresh PID and start time every read,
			// as on a build machine spawning compilers.
			pid = 1_000_000 + int(f.step)*f.Procs + i
			pstart = start.Add(time.Duration(f.step) * time.Second)
		}
		out[i] = metrics.ProcRaw{
			PID: pid, PPID: ppid, UID: 501, Status: 2,
			Name: fmt.Sprintf("proc-%03d", pid), Start: pstart,
			HasTask: i%7 != 0, HasRusage: i%7 != 0,
			Threads: 1 + i%9, RunningThreads: i % 2,
			UserNS:   f.step * uint64(i) * 1_000_000,
			SystemNS: f.step * uint64(i) * 500_000,
			RSS:      uint64(i) << 20, VSize: 400 << 30, Footprint: uint64(i) << 21,
			Instructions: f.step * uint64(i+1) * 3_000_000, Cycles: f.step * uint64(i+1) * 2_000_000,
			EnergyNJ: f.step * uint64(i) * 10_000_000,
			DiskRead: f.step * uint64(i) << 12,
		}
		if f.Info.Caps.ProcNetwork && i%10 == 3 {
			out[i].NetRx, out[i].NetTx = f.step*uint64(i)<<12, f.step*uint64(i)<<10
		}
	}
	return out, nil
}

func (f *Fake) ProcessDetail(pid int) (string, []string) {
	return fmt.Sprintf("/usr/bin/proc-%03d", pid), []string{fmt.Sprintf("/usr/bin/proc-%03d", pid), "--flag", "value"}
}

func (f *Fake) Network() ([]metrics.NetIfRaw, error) {
	return []metrics.NetIfRaw{
		{Name: "lo0", Up: true, Loopback: true, RxBytes: f.step * 1e6, TxBytes: f.step * 1e6},
		{Name: "en0", Up: true, RxBytes: f.step * 2e6, TxBytes: f.step * 5e5, RxPackets: f.step * 1000, TxPackets: f.step * 400},
	}, nil
}

func (f *Fake) Disk() (metrics.DiskRaw, error) {
	return metrics.DiskRaw{
		BytesRead: f.step * 10e6, BytesWritten: f.step * 2e6,
		Reads: f.step * 100, Writes: f.step * 20,
		ReadTimeNS: f.step * 100 * 1e6, WriteTimeNS: f.step * 20 * 2e6,
	}, nil
}

func (f *Fake) Filesystems() ([]metrics.FSUsage, error) {
	return []metrics.FSUsage{{Mount: "/", Device: "/dev/disk3s1", Type: "apfs", Total: 500 << 30, Used: 300 << 30, Avail: 200 << 30}}, nil
}

// Limits implements metrics.LimitsReader.
func (f *Fake) Limits() (metrics.LimitsRaw, bool) {
	if f.Container == nil {
		return metrics.LimitsRaw{}, false
	}
	l := *f.Container
	l.CPUUsageNS = f.step * 500_000_000
	l.Periods, l.Throttled = f.step*10, f.step*3
	return l, true
}

// Power implements metrics.PowerReader.
func (f *Fake) Power() (metrics.PowerRaw, bool) {
	if len(f.PowerDomains) == 0 {
		return metrics.PowerRaw{}, false
	}
	var p metrics.PowerRaw
	for i, name := range f.PowerDomains {
		p.Domains = append(p.Domains, metrics.PowerDomainRaw{Name: name, NJ: f.step * uint64(i+1) * 1e9})
	}
	return p, true
}

// GPU implements metrics.GPUReader.
func (f *Fake) GPU() (metrics.GPURaw, bool) {
	if f.GPUName == "" {
		return metrics.GPURaw{}, false
	}
	return metrics.GPURaw{Name: f.GPUName, Util: 0.4, MemUsed: 3 << 30}, true
}

// Clocks implements metrics.ClocksReader.
func (f *Fake) Clocks() (metrics.ClocksRaw, bool) {
	if len(f.StepsMHz) == 0 {
		return metrics.ClocksRaw{}, false
	}
	var c metrics.ClocksRaw
	for range f.Info.LogicalCPUs {
		t := make([]uint64, len(f.StepsMHz))
		t[0], t[len(t)-1] = f.step, 3*f.step
		c.CPUs = append(c.CPUs, metrics.CPUClockRaw{StepsMHz: f.StepsMHz, Ticks: t})
	}
	return c, true
}

// Thermal implements metrics.ThermalReader.
func (f *Fake) Thermal() (metrics.ThermalRaw, bool) {
	if f.Sensors == nil {
		return metrics.ThermalRaw{}, false
	}
	return metrics.ThermalRaw{Pressure: f.ThermalPressure, Sensors: f.Sensors,
		Throttles: 2 * f.step, HasThrottles: f.Throttles,
		Fans: []metrics.Fan{{Name: "Fan", RPM: 2000, MinRPM: 1000, MaxRPM: 5000}}}, true
}

// InspectProcess implements metrics.Inspector. Each call, thread 1 runs
// 100 ms and thread 2 runs 50 ms, split 3:1 between the first two clusters;
// thread 3 sleeps. PID 1 belongs to another user: nothing can be read.
func (f *Fake) InspectProcess(pid int) (metrics.InspectRaw, error) {
	if pid == 1 {
		const why = "another user's process"
		return metrics.InspectRaw{ThreadsErr: why, RegionsErr: why, FilesErr: why}, nil
	}
	f.inspects++
	n := time.Duration(f.inspects)
	split := func(d time.Duration) []metrics.ClusterCounters {
		return []metrics.ClusterCounters{{Time: d * 3 / 4, Cycles: 3000, Instructions: 6000}, {Time: d / 4, Cycles: 1000, Instructions: 1000}}
	}
	return metrics.InspectRaw{
		Threads: []metrics.ThreadRaw{
			{ID: 101, Name: "main", State: 'R', Priority: 31, User: n * 80 * time.Millisecond, System: n * 20 * time.Millisecond, ByCluster: split(n * 100 * time.Millisecond), LastCPU: -1},
			{ID: 102, Name: "worker", State: 'R', Priority: 31, User: n * 50 * time.Millisecond, ByCluster: split(n * 50 * time.Millisecond), LastCPU: -1},
			{ID: 103, Name: "", State: 'S', Priority: 4, User: time.Millisecond, LastCPU: -1},
		},
		Regions: []metrics.Region{
			{Start: 0x100000000, Size: 4 << 20, Resident: 2 << 20, Kind: metrics.RegionProgram, Path: "/usr/bin/fake", Prot: "r-x"},
			{Start: 0x200000000, Size: 64 << 20, Resident: 40 << 20, Kind: metrics.RegionHeap, Prot: "rw-"},
			{Start: 0x300000000, Size: 8 << 20, Resident: 64 << 10, Kind: metrics.RegionStack, Prot: "rw-"},
			{Start: 0x400000000, Size: 1 << 30, Kind: metrics.RegionGuard, Prot: "---"},
		},
		Files: []metrics.OpenFile{
			{FD: 0, Kind: metrics.FileDevice, Path: "/dev/null"},
			{FD: 3, Kind: metrics.FileRegular, Path: "/var/log/fake.log"},
			{FD: 4, Kind: metrics.FileTCP, Local: "127.0.0.1:8080", State: "listen"},
			{FD: 5, Kind: metrics.FileTCP, Local: "127.0.0.1:8080", Remote: "127.0.0.1:51000", State: "established"},
		},
	}, nil
}
