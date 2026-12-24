package metricstest

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Demo is a deterministic, realistic-looking metrics.Source used to render
// the README screenshots. Every name and number in it is invented: it shows
// what pulse looks like without exposing anyone's real machine.
//
// Each call to CPUTicks advances the simulation by one second, so pair it
// with metrics.NewSamplerWithClock and a clock that also advances 1 s/sample.
type Demo struct {
	Start time.Time
	step  int

	info  metrics.SystemInfo
	ticks []metrics.CPUTicks
	procs []demoProc
	vm    metrics.VMStats
	net   metrics.NetIfRaw
	disk  metrics.DiskRaw

	energy [4]uint64  // CPU, GPU, ANE, DRAM, nJ
	busy   []float64  // each core's load in the latest step
	clk    [][]uint64 // cumulative residency per core and step
}

type demoProc struct {
	raw          metrics.ProcRaw
	path         string
	args         []string
	cpu, amp     float64 // percent of one core: base and wave amplitude
	period       float64 // seconds
	phase        float64
	ipc          float64
	readBps      float64
	writeBps     float64
	sysShare     float64
	wattsPerCore float64
}

// NewDemo builds the demo machine.
func NewDemo() *Demo {
	start := time.Date(2026, 12, 10, 14, 32, 0, 0, time.Local)
	d := &Demo{Start: start}
	perf := []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}
	eff := []int{0, 1, 2, 3}
	cpuCluster := make([]int, 14)
	for _, c := range eff {
		cpuCluster[c] = 1
	}
	d.info = metrics.SystemInfo{
		OS: "darwin", KernelName: "Darwin",
		Caps:     metrics.Capabilities{ProcCounters: true, ProcEnergy: true, ProcSyscalls: true, ProcNetwork: true},
		Hostname: "macbook-pro.local", OSName: "macOS", OSVersion: "15.3", OSBuild: "24D60",
		KernelRelease: "24.3.0", Model: "Mac16,7", Chip: "Apple M4 Pro", Arch: "arm64",
		MemTotal: 24 << 30, PageSize: 16384, CacheLine: 128,
		LogicalCPUs: 14, PhysicalCPUs: 14,
		Clusters: []metrics.Cluster{
			{Name: "Performance", Short: "P", CPUs: perf, L1I: 192 << 10, L1D: 128 << 10, L2: 16 << 20, CPUsPerL2: 5},
			{Name: "Efficiency", Short: "E", CPUs: eff, L1I: 128 << 10, L1D: 64 << 10, L2: 4 << 20, CPUsPerL2: 4},
		},
		CPUCluster: cpuCluster,
		Registers:  metrics.RegistersOf("arm64", false, false),
		BootTime:   start.Add(-(3*24 + 7) * time.Hour),
	}
	d.info.SetCaches([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, []int{0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2}, nil)
	d.ticks = make([]metrics.CPUTicks, 14)
	d.busy = make([]float64, 14)
	d.clk = make([][]uint64, 14)
	d.procs = demoProcesses(start)
	d.vm = metrics.VMStats{PageSize: 16384, Total: 24 << 30, SwapTotal: 2 << 30, SwapUsed: 380 << 20,
		PressureAvailable: 61, PressureState: 1}
	d.net = metrics.NetIfRaw{Name: "en0", Up: true, RxBytes: 41 << 30, TxBytes: 6 << 30}
	d.disk = metrics.DiskRaw{BytesRead: 2 << 40, BytesWritten: 1 << 40}
	return d
}

var _ metrics.Source = (*Demo)(nil)

func wave(t, period, phase float64) float64 { return math.Sin(2*math.Pi*t/period + phase) }

// burst is mostly ~0 with occasional smooth peaks up to 1.
func burst(t, period, phase float64) float64 { return math.Pow(math.Max(0, wave(t, period, phase)), 8) }

func (d *Demo) t() float64 { return float64(d.step) }

func (d *Demo) SystemInfo() (metrics.SystemInfo, error) { return d.info, nil }

func (d *Demo) CPUTicks() ([]metrics.CPUTicks, error) {
	d.step++
	t := d.t()
	build := 0.5 + 0.5*math.Max(0, wave(t, 140, -0.6)) // a compile job ramps up and down
	// Compile units start and finish every few seconds, so load comes in
	// bursts on top of the slow ramp.
	bursts := 0.22*burst(t, 19, 0.3) + 0.14*burst(t, 11, 2.1) + 0.08*wave(t, 7, 0)
	for i := range d.ticks {
		var busy float64
		if i < 4 { // efficiency: steady background work
			busy = 0.34 + 0.12*wave(t, 23, float64(i)) + 0.18*burst(t, 37, float64(i))
		} else { // performance: the build fans out across cores
			busy = build*(0.55+0.25*wave(t, 11, float64(i)*0.7)) + 0.06 + bursts
			if i >= 11 {
				busy *= 0.35
			}
		}
		busy = clamp(busy, 0.01, 0.99)
		d.busy[i] = busy
		const n = 1000.0
		d.ticks[i].User += uint64(n * busy * 0.74)
		d.ticks[i].System += uint64(n * busy * 0.26)
		d.ticks[i].Idle += uint64(n * (1 - busy))
	}
	out := make([]metrics.CPUTicks, len(d.ticks))
	copy(out, d.ticks)
	return out, nil
}

func (d *Demo) VM() (metrics.VMStats, error) {
	t := d.t()
	const page = 16384
	gib := func(g float64) uint64 { return uint64(g * (1 << 30) / page) }
	v := d.vm
	v.PressureAvailable = int(58 + 6*wave(t, 90, 0.5) + 3*wave(t, 23, 1))
	v.Internal = gib(10.4 + 0.6*wave(t, 90, 0) + 0.4*wave(t, 31, 1))
	v.Purgeable = gib(0.3)
	v.Wired = gib(3.1)
	v.Compressor = gib(1.7)
	v.Compressed = gib(4.9)
	v.External = gib(5.6 - 0.3*wave(t, 90, 0))
	d.vm.Faults += uint64(38000 + 9000*wave(t, 13, 0))
	d.vm.Pageins += uint64(140 + 120*burst(t, 37, 0))
	d.vm.Compressions += uint64(600 + 300*wave(t, 17, 2))
	d.vm.Decompressions += uint64(900 + 400*wave(t, 19, 1))
	v.Faults, v.Pageins = d.vm.Faults, d.vm.Pageins
	v.Compressions, v.Decompressions = d.vm.Compressions, d.vm.Decompressions
	return v, nil
}

func (d *Demo) LoadAvg() ([3]float64, error) {
	t := d.t()
	return [3]float64{6.42 + 0.8*wave(t, 60, 0), 5.87, 4.93}, nil
}

func (d *Demo) Processes() ([]metrics.ProcRaw, error) {
	t := d.t()
	out := make([]metrics.ProcRaw, len(d.procs))
	for i := range d.procs {
		p := &d.procs[i]
		pct := math.Max(0, p.cpu+p.amp*wave(t, p.period, p.phase))
		if p.raw.HasTask {
			ns := pct / 100 * 1e9
			p.raw.UserNS += uint64(ns * (1 - p.sysShare))
			p.raw.SystemNS += uint64(ns * p.sysShare)
			p.raw.RunningThreads = 0
			if pct > 20 {
				p.raw.RunningThreads = 1 + int(pct/100)
			}
			p.raw.CSW += uint64(50 + pct*90)
			p.raw.Syscalls += uint64(80 + pct*300)
			p.raw.Faults += uint64(pct * 12)
		}
		if p.raw.HasRusage {
			cycles := pct / 100 * 3.9e9
			p.raw.Cycles += uint64(cycles)
			p.raw.Instructions += uint64(cycles * (p.ipc + 0.15*wave(t, 7, p.phase)))
			p.raw.EnergyNJ += uint64(pct / 100 * p.wattsPerCore * 1e9)
			p.raw.DiskRead += uint64(p.readBps * (0.6 + 0.4*wave(t, 9, p.phase)))
			p.raw.DiskWritten += uint64(p.writeBps * (0.6 + 0.4*wave(t, 13, p.phase)))
		}
		if share, ok := demoTraffic[p.raw.PID]; ok {
			rx, tx := d.netRates()
			p.raw.NetRx += uint64(rx * share)
			p.raw.NetTx += uint64(tx * share)
		}
		out[i] = p.raw
	}
	return out, nil
}

func (d *Demo) ProcessDetail(pid int) (string, []string) {
	for _, p := range d.procs {
		if p.raw.PID == pid {
			return p.path, p.args
		}
	}
	return "", nil
}

// demoTraffic splits the demo's traffic between processes, by PID.
var demoTraffic = map[int]float64{1897: 0.46, 2210: 0.21, 377: 0.14, 4410: 0.08, 2290: 0.05, 1903: 0.03, 1820: 0.02}

// netRates is the demo's traffic this second, in bytes received and sent.
func (d *Demo) netRates() (rx, tx float64) {
	t := d.t()
	return 180e3 + 90e3*wave(t, 7, 0) + 22e6*burst(t, 45, 1.2), 45e3 + 20e3*wave(t, 5, 1) + 2.4e6*burst(t, 45, 1.6)
}

func (d *Demo) Network() ([]metrics.NetIfRaw, error) {
	t := d.t()
	rx, tx := d.netRates()
	d.net.RxBytes += uint64(rx)
	d.net.TxBytes += uint64(tx)
	d.net.RxPackets += 400
	d.net.TxPackets += 220
	lo := metrics.NetIfRaw{Name: "lo0", Up: true, Loopback: true, RxBytes: uint64(t) * 1e6, TxBytes: uint64(t) * 1e6}
	return []metrics.NetIfRaw{lo, d.net}, nil
}

func (d *Demo) Disk() (metrics.DiskRaw, error) {
	t := d.t()
	rd := 24e6 + 10e6*wave(t, 9, 0) + 380e6*burst(t, 37, 0.4)
	wr := 9e6 + 5e6*wave(t, 13, 1) + 60e6*burst(t, 29, 2)
	d.disk.BytesRead += uint64(rd)
	d.disk.BytesWritten += uint64(wr)
	d.disk.Reads += uint64(rd / 65536)
	d.disk.Writes += uint64(wr / 32768)
	d.disk.ReadTimeNS += uint64(rd / 65536 * 180e3)
	d.disk.WriteTimeNS += uint64(wr / 32768 * 90e3)
	return d.disk, nil
}

func (d *Demo) Filesystems() ([]metrics.FSUsage, error) {
	const total = 994662584320
	return []metrics.FSUsage{{Mount: "/", Device: "/dev/disk3s1s1", Type: "apfs", Total: total, Used: 612 << 30, Avail: total - 612<<30}}, nil
}

// Power implements metrics.PowerReader like a Mac with an SMC: a whole-
// machine gauge, with the chip's domains as parts of it.
func (d *Demo) Power() (metrics.PowerRaw, bool) {
	t := d.t()
	build := 0.5 + 0.5*math.Max(0, wave(t, 140, -0.6))
	cpu := 3.2 + 9*build + 1.5*burst(t, 19, 0.3)
	gpu := 1.1 + 0.6*wave(t, 47, 1) + 2.4*burst(t, 61, 2)
	ane := 0.02 + 0.9*burst(t, 83, 0.5)
	dram := 0.6 + 0.25*build
	for i, w := range []float64{cpu, gpu, ane, dram} {
		d.energy[i] += uint64(w * 1e9) // one second per step
	}
	system := cpu + gpu + ane + dram + 4.3 // SSD, fans, I/O, regulators
	return metrics.PowerRaw{Domains: []metrics.PowerDomainRaw{
		{Name: "System", Watts: system, Gauge: true},
		{Name: "CPU", NJ: d.energy[0], Part: true},
		{Name: "GPU", NJ: d.energy[1], Part: true},
		{Name: "ANE", NJ: d.energy[2], Part: true},
		{Name: "DRAM", NJ: d.energy[3], Part: true},
	}}, true
}

// GPU implements metrics.GPUReader.
func (d *Demo) GPU() (metrics.GPURaw, bool) {
	t := d.t()
	return metrics.GPURaw{Name: "Apple M4 Pro", Util: clamp(0.18+0.1*wave(t, 47, 1)+0.45*burst(t, 61, 2), 0, 1), MemUsed: 2100 << 20}, true
}

// The demo chip's frequency ladders, MHz (invented, M4-like).
var (
	demoEffSteps  = []float64{1020, 1260, 1452, 1668, 1860, 2016, 2196, 2400, 2592}
	demoPerfSteps = []float64{1260, 1704, 2112, 2496, 2808, 3108, 3384, 3636, 3864, 4056, 4248, 4416, 4512}
)

// Clocks implements metrics.ClocksReader: each core climbs its ladder with
// its load, spending most of its running time at one step and some at the
// next.
func (d *Demo) Clocks() (metrics.ClocksRaw, bool) {
	out := metrics.ClocksRaw{CPUs: make([]metrics.CPUClockRaw, len(d.busy))}
	for i, busy := range d.busy {
		steps := demoPerfSteps
		if i < 4 {
			steps = demoEffSteps
		}
		if d.clk[i] == nil {
			d.clk[i] = make([]uint64, len(steps))
		}
		top := float64(len(steps) - 1)
		pos := clamp(0.15+busy*1.1, 0, 1) * top
		k := int(pos)
		run := uint64(1000 * busy)
		frac := pos - float64(k)
		d.clk[i][k] += uint64(float64(run) * (1 - frac))
		if k+1 < len(steps) {
			d.clk[i][k+1] += uint64(float64(run) * frac)
		}
		out.CPUs[i] = metrics.CPUClockRaw{StepsMHz: steps, Ticks: append([]uint64(nil), d.clk[i]...), MaxMHz: steps[len(steps)-1]}
	}
	return out, true
}

// Thermal implements metrics.ThermalReader like a MacBook Pro: core
// temperatures follow the build, the GPU its bursts, two fans spin up.
func (d *Demo) Thermal() (metrics.ThermalRaw, bool) {
	t := d.t()
	build := 0.5 + 0.5*math.Max(0, wave(t, 140, -0.6))
	cpu := 52 + 34*build + 4*burst(t, 19, 0.3)
	gpu := 44 + 6*wave(t, 47, 1) + 9*burst(t, 61, 2)
	var sensors []metrics.Sensor
	for k, name := range []string{"Tp01", "Tp05", "Tp09", "Tp0D", "Tp0H", "Tp0L"} {
		sensors = append(sensors, metrics.Sensor{Name: name, Group: metrics.GroupCPU, Celsius: cpu - float64(k)*1.7})
	}
	for k, name := range []string{"Te05", "Te0L"} {
		sensors = append(sensors, metrics.Sensor{Name: name, Group: metrics.GroupCPU, Celsius: cpu - 14 - float64(k)})
	}
	for k, name := range []string{"Tg0f", "Tg0j"} {
		sensors = append(sensors, metrics.Sensor{Name: name, Group: metrics.GroupGPU, Celsius: gpu - float64(k)})
	}
	sensors = append(sensors,
		metrics.Sensor{Name: "TH0x", Group: metrics.GroupSSD, Celsius: 38 + 3*build},
		metrics.Sensor{Name: "TB0T", Group: metrics.GroupBattery, Celsius: 31 + 2*build})
	rpm := 1200 + 3100*math.Max(0, build-0.55)/0.45
	return metrics.ThermalRaw{
		Pressure: metrics.PressureNominal,
		Sensors:  sensors,
		Fans: []metrics.Fan{
			{Name: "Fan", RPM: rpm, MinRPM: 1200, MaxRPM: 5800},
			{Name: "Fan 2", RPM: rpm * 1.04, MinRPM: 1200, MaxRPM: 6000},
		},
	}, true
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// ------------------------------------------------------------ processes --

func demoProcesses(start time.Time) []demoProc {
	type spec struct {
		pid, ppid     int
		user          string
		name, path    string
		args          []string
		cpu, amp, per float64
		memMiB        float64
		threads       int
		ipc           float64
		readK, writeK float64
		restricted    bool
	}
	app := func(n string) string { return "/Applications/" + n + ".app/Contents/MacOS/" + n }
	specs := []spec{
		{0, 0, "root", "kernel_task", "", nil, 0, 0, 1, 0, 0, 0, 0, 0, true},
		{1, 0, "root", "launchd", "/sbin/launchd", nil, 0, 0, 1, 0, 0, 0, 0, 0, true},
		{412, 1, "_windowserver", "WindowServer", "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer", []string{"WindowServer", "-daemon"}, 0, 0, 1, 0, 0, 0, 0, 0, true},
		{8121, 8040, "dev", "swift-frontend", "/Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/bin/swift-frontend",
			[]string{"swift-frontend", "-frontend", "-c", "-primary-file", "Sources/Renderer/Pipeline.swift", "-target", "arm64-apple-macos15.0", "-O"}, 212, 70, 31, 1180, 14, 2.34, 900, 400, false},
		{8126, 8040, "dev", "swift-frontend", "/Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/bin/swift-frontend",
			[]string{"swift-frontend", "-frontend", "-c", "-primary-file", "Sources/Core/Scheduler.swift", "-target", "arm64-apple-macos15.0", "-O"}, 148, 60, 23, 860, 12, 2.18, 700, 300, false},
		{8133, 8040, "dev", "clang", "/Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/bin/clang",
			[]string{"clang", "-cc1", "-triple", "arm64-apple-macosx15.0.0", "-O2", "-c", "vendor/zstd/lib/compress/zstd_lazy.c"}, 96, 4, 9, 240, 1, 1.92, 300, 120, false},
		{8040, 3310, "dev", "swift-build", "/Applications/Xcode.app/Contents/Developer/usr/bin/swift-build", []string{"swift-build", "-c", "release", "--jobs", "10"}, 3.1, 2, 13, 190, 9, 1.21, 0, 50, false},
		{2207, 1, "dev", "com.apple.Virtualization.VirtualMachine", "/System/Library/Frameworks/Virtualization.framework/Versions/A/XPCServices/com.apple.Virtualization.VirtualMachine.xpc/Contents/MacOS/com.apple.Virtualization.VirtualMachine",
			nil, 21, 6, 17, 4120, 24, 1.43, 400, 900, false},
		{3301, 1, "dev", "Xcode", app("Xcode"), nil, 7.4, 3, 19, 2240, 46, 1.58, 60, 40, false},
		{3310, 3301, "dev", "zsh", "/bin/zsh", []string{"-zsh"}, 0.1, 0.1, 5, 6, 1, 0.92, 0, 0, false},
		{1820, 1, "dev", "Safari", "/Applications/Safari.app/Contents/MacOS/Safari", nil, 5.2, 2.5, 21, 680, 23, 1.27, 30, 20, false},
		{1897, 1, "dev", "com.apple.WebKit.WebContent", "/System/Library/Frameworks/WebKit.framework/Versions/A/XPCServices/com.apple.WebKit.WebContent.xpc/Contents/MacOS/com.apple.WebKit.WebContent", nil, 11.6, 6, 7, 920, 18, 1.12, 10, 5, false},
		{1903, 1, "dev", "com.apple.WebKit.WebContent", "/System/Library/Frameworks/WebKit.framework/Versions/A/XPCServices/com.apple.WebKit.WebContent.xpc/Contents/MacOS/com.apple.WebKit.WebContent", nil, 2.3, 1.5, 11, 410, 14, 0.98, 4, 2, false},
		{4410, 3310, "dev", "node", "/opt/homebrew/Cellar/node/23.4.0/bin/node", []string{"node", "--watch", "server/index.js"}, 13.8, 7, 9, 380, 11, 1.05, 80, 30, false},
		{4512, 1, "dev", "postgres", "/opt/homebrew/opt/postgresql@17/bin/postgres", []string{"postgres:", "walwriter"}, 1.4, 1.2, 15, 118, 1, 0.71, 20, 2600, false},
		{4513, 1, "dev", "postgres", "/opt/homebrew/opt/postgresql@17/bin/postgres", []string{"postgres:", "checkpointer"}, 0.4, 0.3, 21, 64, 1, 0.66, 0, 900, false},
		{5120, 3310, "dev", "go", "/opt/homebrew/Cellar/go/1.26.0/libexec/bin/go", []string{"go", "test", "-race", "./..."}, 34, 26, 27, 520, 19, 1.74, 1200, 600, false},
		{2210, 1, "dev", "Spotify", app("Spotify"), nil, 2.9, 1, 8, 430, 41, 1.33, 40, 5, false},
		{2290, 1, "dev", "Slack Helper (Renderer)", "/Applications/Slack.app/Contents/Frameworks/Slack Helper (Renderer).app/Contents/MacOS/Slack Helper (Renderer)", nil, 2.2, 1.6, 12, 510, 19, 1.02, 3, 2, false},
		{1544, 1, "dev", "iTerm2", "/Applications/iTerm.app/Contents/MacOS/iTerm2", nil, 3.6, 1.4, 6, 290, 12, 1.41, 0, 0, false},
		{9001, 3310, "dev", "pulse", "/usr/local/bin/pulse", []string{"pulse"}, 1.1, 0.3, 4, 31, 9, 1.88, 0, 0, false},
		{611, 1, "dev", "mdworker_shared", "/System/Library/Frameworks/CoreServices.framework/Frameworks/Metadata.framework/Versions/A/Support/mdworker_shared", []string{"mdworker_shared", "-s", "mdworker", "-c", "MDSImporterWorker"}, 4.8, 4, 37, 42, 4, 0.83, 16000, 200, false},
		{390, 1, "root", "mds_stores", "/System/Library/Frameworks/CoreServices.framework/Frameworks/Metadata.framework/Versions/A/Support/mds_stores", nil, 0, 0, 1, 0, 0, 0, 0, 0, true},
		{377, 1, "root", "backupd", "/System/Library/CoreServices/backupd.bundle/Contents/Resources/backupd", nil, 0, 0, 1, 0, 0, 0, 0, 0, true},
		{1210, 1, "dev", "Finder", "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder", nil, 0.3, 0.2, 11, 96, 9, 1.1, 0, 0, false},
		{1215, 1, "dev", "Dock", "/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock", nil, 0.2, 0.1, 13, 74, 6, 1.0, 0, 0, false},
	}
	daemons := []string{"cfprefsd", "distnoted", "trustd", "secd", "bird", "cloudd", "nsurlsessiond", "apsd",
		"sharingd", "rapportd", "usernoted", "UserEventAgent", "lsd", "ControlCenter", "SystemUIServer",
		"NotificationCenter", "coreservicesd", "logd", "configd", "powerd", "airportd", "bluetoothd",
		"locationd", "syspolicyd", "tccd", "runningboardd", "symptomsd", "nehelper", "diskarbitrationd",
		"fseventsd", "opendirectoryd", "notifyd", "mDNSResponder", "thermalmonitord", "watchdogd",
		"coreduetd", "contextstored", "photoanalysisd", "suggestd", "knowledge-agent", "akd", "accountsd",
		"imagent", "callservicesd", "corespotlightd", "sandboxd", "amfid", "securityd", "CoreLocationAgent",
		"AirPlayXPCHelper", "coreaudiod", "audioaccessoryd", "WiFiAgent", "remindd", "chronod", "duetexpertd"}
	pid := 300
	for i := 0; len(specs) < 420; i++ {
		name := daemons[i%len(daemons)]
		user, restricted := "dev", false
		if i%2 == 0 {
			user, restricted = "root", true
		}
		pid += 3 + i%7
		cpu := 0.02 + float64(i%9)*0.015
		specs = append(specs, spec{pid, 1, user, name, "/usr/libexec/" + name, nil,
			cpu, cpu * 0.6, 7 + float64(i%13), 4 + float64(i%17)*3.5, 2 + i%6, 0.9 + float64(i%5)*0.12, 0, 0, restricted})
	}

	uids := map[string]uint32{"root": 0, "dev": 501, "_windowserver": 88}
	out := make([]demoProc, len(specs))
	for i, s := range specs {
		args := s.args
		if len(args) > 0 && s.path != "" {
			args = append([]string{s.path}, args[1:]...)
			if s.name == "postgres" || s.name == "zsh" {
				args = s.args // processes that rewrite their argv
			}
		}
		raw := metrics.ProcRaw{
			PID: s.pid, PPID: s.ppid, UID: uids[s.user], User: s.user, Status: 2,
			Name:      truncate(s.name, 32),
			Start:     start.Add(-time.Duration(30+i*97%7200) * time.Minute),
			HasTask:   !s.restricted,
			HasRusage: !s.restricted,
			Threads:   s.threads,
			Priority:  31,
		}
		if !s.restricted {
			mem := uint64(s.memMiB * (1 << 20))
			raw.Footprint, raw.RSS, raw.VSize = mem, mem*11/10, 420<<30
			// Some accumulated history so TIME+ and totals look lived-in.
			hist := float64(30+i%400) * 60 * (s.cpu + 0.5) / 100 * 1e9
			raw.UserNS, raw.SystemNS = uint64(hist*0.8), uint64(hist*0.2)
			raw.Cycles = uint64(hist * 3.9)
			raw.Instructions = uint64(float64(raw.Cycles) * s.ipc)
		}
		out[i] = demoProc{
			raw: raw, path: s.path, args: args,
			cpu: s.cpu, amp: s.amp, period: s.per, phase: float64(i) * 0.9,
			ipc: s.ipc, readBps: s.readK * 1024, writeBps: s.writeK * 1024,
			sysShare: 0.22, wattsPerCore: 1.9,
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// InspectProcess implements metrics.Inspector with a plausible inside for
// any demo process: threads that share its CPU time (the first ones mostly
// on the performance cores, the rest on the efficiency cores), a memory
// map the size of its footprint, and a few open files and sockets.
func (d *Demo) InspectProcess(pid int) (metrics.InspectRaw, error) {
	var p *demoProc
	for i := range d.procs {
		if d.procs[i].raw.PID == pid {
			p = &d.procs[i]
		}
	}
	if p == nil {
		return metrics.InspectRaw{}, fmt.Errorf("no process %d", pid)
	}
	if !p.raw.HasTask {
		const why = "another user's process: run pulse with sudo to see inside it"
		return metrics.InspectRaw{ThreadsErr: why, RegionsErr: why, FilesErr: why}, nil
	}
	var out metrics.InspectRaw
	names := []string{"main", "com.apple.root.user-initiated-qos", "com.apple.root.default-qos", "llvm-worker-0", "llvm-worker-1",
		"llvm-worker-2", "com.apple.NSEventThread", "", "com.apple.root.utility-qos", "", "", "com.apple.root.background-qos"}
	n := min(max(p.raw.Threads, 1), 24)
	total := float64(p.raw.UserNS + p.raw.SystemNS)
	weight, sum := make([]float64, n), 0.0
	for i := range weight {
		weight[i] = math.Pow(0.55, float64(i))
		sum += weight[i]
	}
	for i := 0; i < n; i++ {
		ns := total * weight[i] / sum
		pShare := math.Max(0.05, 0.92-0.12*float64(i)) // later threads drift to the efficiency cores
		state := metrics.ProcState('S')
		if i < p.raw.RunningThreads {
			state = 'R'
		}
		name := ""
		if i < len(names) {
			name = names[i]
		}
		cyc := ns / 1e9 * 3.9e9
		out.Threads = append(out.Threads, metrics.ThreadRaw{
			ID: uint64(pid*1000 + i), Name: name, State: state, Priority: 31 - min(i, 27),
			User: time.Duration(ns * (1 - p.sysShare)), System: time.Duration(ns * p.sysShare), LastCPU: -1,
			ByCluster: []metrics.ClusterCounters{
				{Time: time.Duration(ns * pShare), Cycles: uint64(cyc * pShare), Instructions: uint64(cyc * pShare * p.ipc)},
				{Time: time.Duration(ns * (1 - pShare)), Cycles: uint64(cyc * (1 - pShare) * 0.4), Instructions: uint64(cyc * (1 - pShare) * 0.4 * p.ipc * 0.8)},
			},
		})
	}

	fp := float64(p.raw.Footprint)
	addr := uint64(0x100000000)
	region := func(kind, path, prot string, size, resident float64) {
		r := metrics.Region{Start: addr, Size: uint64(size), Resident: uint64(math.Min(resident, size)), Kind: kind, Path: path, Prot: prot}
		out.Regions = append(out.Regions, r)
		addr += (r.Size + 0xffff) &^ 0xffff
	}
	region(metrics.RegionProgram, p.path, "r-x", 24<<20, 0.03*fp)
	region(metrics.RegionProgram, p.path, "rw-", 2<<20, 0.004*fp)
	for i, lib := range []string{"/usr/lib/dyld", "/System/Library/dyld/dyld_shared_cache_arm64e", "/usr/lib/libobjc.A.dylib"} {
		region(metrics.RegionLibrary, lib, "r-x", float64(int(64<<20)>>i), 0.05*fp/float64(i+1))
	}
	for i := 0; i < 6; i++ {
		region(metrics.RegionHeap, "", "rw-", 0.12*fp*float64(6-i)/3, 0.1*fp*float64(6-i)/3)
	}
	for i := 0; i < n; i++ {
		region(metrics.RegionStack, "", "rw-", 512<<10, float64(int(64<<10)>>min(i, 3)))
		region(metrics.RegionGuard, "", "---", 16<<10, 0)
	}
	region(metrics.RegionFile, "/Users/dev/Library/Developer/Xcode/DerivedData/ModuleCache/Foundation.pcm", "r--", 0.06*fp, 0.05*fp)
	region(metrics.RegionGraphic, "", "rw-", 32<<20, 0.01*fp)
	region(metrics.RegionShared, "", "rw-", 4<<20, 1<<20)
	region(metrics.RegionOther, "", "rw-", 0.05*fp, 0.03*fp)
	region(metrics.RegionGuard, "", "---", 64<<30, 0)

	out.Files = []metrics.OpenFile{
		{FD: 0, Kind: metrics.FileDevice, Path: "/dev/null"},
		{FD: 1, Kind: metrics.FilePipe},
		{FD: 2, Kind: metrics.FilePipe},
		{FD: 3, Kind: metrics.FileEvent},
		{FD: 4, Kind: metrics.FileUnix, Path: "/private/var/run/mDNSResponder"},
		{FD: 5, Kind: metrics.FileDir, Path: "/Users/dev/src/renderer"},
		{FD: 6, Kind: metrics.FileRegular, Path: "/Users/dev/src/renderer/" + sourceFile(p.args)},
		{FD: 7, Kind: metrics.FileRegular, Path: "/Users/dev/Library/Developer/Xcode/DerivedData/Renderer/Build/Intermediates.noindex/Pipeline.o"},
		{FD: 8, Kind: metrics.FileTCP, Local: "192.168.1.24:52114", Remote: "17.253.144.10:443", State: "established"},
		{FD: 9, Kind: metrics.FileTCP, Local: "127.0.0.1:7878", State: "listen"},
		{FD: 10, Kind: metrics.FileUDP, Local: "*:5353"},
	}
	return out, nil
}

// sourceFile is the last argument that names a file, for the demo's open
// files.
func sourceFile(args []string) string {
	for i := len(args) - 1; i > 0; i-- {
		for _, ext := range []string{".swift", ".c", ".m", ".cpp", ".go"} {
			if strings.HasSuffix(args[i], ext) {
				return args[i]
			}
		}
	}
	return "notes.txt"
}
