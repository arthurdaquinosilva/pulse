package insight

import (
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func mac() metrics.SystemInfo {
	return metrics.SystemInfo{OS: "darwin", LogicalCPUs: 12, Clusters: []metrics.Cluster{
		{Name: "Performance", CPUs: []int{6, 7, 8, 9, 10, 11}},
		{Name: "Efficiency", CPUs: []int{0, 1, 2, 3, 4, 5}},
	}}
}

// quiet is an idle Mac with normal memory pressure.
func quiet() *metrics.Snapshot {
	return &metrics.Snapshot{
		CPU: metrics.CPUSnapshot{Total: metrics.CPULoad{Idle: 0.9},
			Clusters: []metrics.CPULoad{{Idle: 0.95}, {Idle: 0.8}}},
		Memory: metrics.MemorySnapshot{Pressure: metrics.PressureNormal, PageSize: 16384},
		Processes: []metrics.Process{
			{PID: 1, Name: "Safari", CPU: 12, Memory: 2 << 30},
			{PID: 2, Name: "Xcode", CPU: 3, Memory: 4 << 30},
		},
	}
}

func keys(in []Insight) string {
	var k []string
	for _, i := range in {
		k = append(k, i.Key)
	}
	return strings.Join(k, ",")
}

func TestCalm(t *testing.T) {
	got := Analyze(mac(), quiet())
	if len(got) != 1 || got[0].Level != Calm || got[0].Text != "All calm: CPU 10% busy, memory pressure normal." {
		t.Fatalf("%+v", got)
	}
}

func TestMemoryPressure(t *testing.T) {
	s := quiet()
	s.Memory.Pressure = metrics.PressureWarning
	s.Memory.Compressed = 9 << 30
	s.Memory.SwapoutsPS = 256 // pages: 4 MiB/s
	got := Analyze(mac(), s)
	if keys(got) != "memory-pressure" || got[0].Level != Warn || got[0].Topic != TopicMemoryPressure {
		t.Fatalf("%+v", got)
	}
	for _, want := range []string{"warning pressure", "9.0 GiB of RAM holds compressed pages", "4.0 MiB/s is moving to and from swap", "The largest process is Xcode, at 4.0 GiB."} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("%q lacks %q", got[0].Text, want)
		}
	}
	s.Memory.Pressure = metrics.PressureCritical
	if got := Analyze(mac(), s); got[0].Level != Alert {
		t.Fatalf("critical: %+v", got[0])
	}
	// Swapping without pressure is its own insight.
	s.Memory.Pressure = metrics.PressureNormal
	if got := Analyze(mac(), s); keys(got) != "swap" {
		t.Fatalf("swap: %+v", got)
	}
}

func TestBusyCPUNamesTheCulprit(t *testing.T) {
	s := quiet()
	s.CPU.Total.Idle = 0.08
	s.Processes = append(s.Processes, metrics.Process{PID: 9, Name: "com.apple.Virtualization.VirtualMachine", CPU: 881.8})
	got := Analyze(mac(), s)
	if keys(got) != "cpu-busy" {
		t.Fatalf("%+v", got)
	}
	if want := "The CPU is 92% busy. A virtual machine (Apple's Virtualization framework: Docker Desktop, colima or UTM) is using 8.8 cores."; got[0].Text != want {
		t.Fatalf("got  %q\nwant %q", got[0].Text, want)
	}
	// A process's own name keeps its case at the start of a sentence.
	if got := capFirst("swift-frontend is using 2.8 cores."); got != "swift-frontend is using 2.8 cores." {
		t.Errorf("capFirst changed a process name: %q", got)
	}
	// One process on a few cores of an otherwise quiet machine is Info.
	s.CPU.Total.Idle = 0.6
	if got := Analyze(mac(), s); keys(got) != "cpu-top" || got[0].Level != Info || !strings.HasPrefix(got[0].Text, "A virtual machine") {
		t.Fatalf("%+v", got)
	}
}

func TestEfficiencyCoresFull(t *testing.T) {
	s := quiet()
	s.CPU.Clusters = []metrics.CPULoad{{Idle: 0.9}, {Idle: 0.1}}
	if got := Analyze(mac(), s); keys(got) != "efficiency-full" {
		t.Fatalf("%+v", got)
	}
}

func TestClockHeldDown(t *testing.T) {
	s := quiet()
	s.CPU.Clusters = []metrics.CPULoad{{Idle: 0.2}, {Idle: 0.8}}
	steps := []metrics.ClockStep{{MHz: 1440, Share: 1}, {MHz: 4788}}
	s.Clocks = &metrics.ClocksSnapshot{Clusters: []metrics.ClusterClock{
		{Name: "Performance", MHz: 1440, MaxMHz: 4788, Steps: steps},
		{Name: "Efficiency", MHz: 972, MaxMHz: 2940, Steps: steps}, // slow but idle: fine
	}}
	got := Analyze(mac(), s)
	if keys(got) != "clock-held-Performance" || !strings.Contains(got[0].Text, "averaging 1440 of 4788 MHz") {
		t.Fatalf("%+v", got)
	}
}

func TestThermal(t *testing.T) {
	s := quiet()
	s.Thermal = &metrics.ThermalSnapshot{Pressure: metrics.PressureNominal,
		Groups: []metrics.SensorGroup{{Name: "CPU", Max: 103, Sensors: 3}},
		Fans:   []metrics.Fan{{RPM: 2547, MinRPM: 1000, MaxRPM: 4900}}}
	got := Analyze(mac(), s)
	if keys(got) != "hot" || got[0].Level != Info {
		t.Fatalf("%+v", got)
	}
	if want := "The CPU is running hot (103 °C at its hottest sensor, fan at 2547 rpm (40% of its range)), but the system reports no thermal pressure, so it is not slowing down yet."; got[0].Text != want {
		t.Fatalf("got  %q\nwant %q", got[0].Text, want)
	}
	s.Thermal.Pressure = metrics.PressureHeavy
	s.Processes = append(s.Processes, metrics.Process{Name: "kernel_task", CPU: 240})
	got = Analyze(mac(), s)
	if keys(got) != "thermal-pressure,cpu-top,kernel-task" || got[0].Level != Alert {
		t.Fatalf("%s %+v", keys(got), got)
	}
}

func TestLinuxThrottlingAndLoad(t *testing.T) {
	info := metrics.SystemInfo{OS: "linux", LogicalCPUs: 4}
	s := quiet()
	s.Memory.Pressure = metrics.PressureUnknown
	s.Load = [3]float64{9.5, 6, 3}
	two := 2.0
	s.Thermal = &metrics.ThermalSnapshot{ThrottlesPerS: &two}
	got := Analyze(info, s)
	if keys(got) != "load,throttling" {
		t.Fatalf("%s", keys(got))
	}
	if !strings.Contains(got[0].Text, "load average is 9.5 on 4 CPUs: about 6 tasks") {
		t.Fatalf("%q", got[0].Text)
	}
}

func TestDiskAndContainer(t *testing.T) {
	s := quiet()
	s.Disk.Volumes = []metrics.FSUsage{
		{Mount: "/", Total: 500 << 30, Used: 470 << 30, Avail: 30 << 30},
		{Mount: "/Volumes/USB\x1b[2J", Total: 64 << 30, Used: 63 << 30, Avail: 1 << 29},
		{Mount: "/boot", Total: 512 << 20, Used: 510 << 20, Avail: 2 << 20}, // too small to matter
	}
	s.Limits = &metrics.LimitsSnapshot{MemLimit: 512 << 20, MemUsed: 480 << 20, CPULimit: 1.5, ThrottledPct: 40}
	got := Analyze(mac(), s)
	if keys(got) != "disk-/Volumes/USB\x1b[2J,disk-/,limit-memory,limit-cpu" {
		t.Fatalf("%q", keys(got))
	}
	if strings.Contains(got[0].Text, "\x1b") {
		t.Fatalf("control characters reached the text: %q", got[0].Text)
	}
}

// Every Learn link must point somewhere: the UI checks its own map against
// Topics, and every rule's topic must be listed there.
func TestTopicsListed(t *testing.T) {
	listed := map[Topic]bool{}
	for _, tp := range Topics {
		listed[tp] = true
	}
	for _, tp := range []Topic{TopicMemoryPressure, TopicSwap, TopicCPU, TopicClusters, TopicClocks, TopicThermal, TopicDisk, TopicLimits, TopicLoad, TopicGPU} {
		if !listed[tp] {
			t.Errorf("%s not in Topics", tp)
		}
	}
}

func TestDiagnoserSmoothing(t *testing.T) {
	d := NewDiagnoser(mac())
	busy := quiet()
	busy.CPU.Total.Idle = 0.05
	calm := quiet()
	step := func(s *metrics.Snapshot) string { return keys(d.Update(s)) }
	if got := step(busy); got != "calm" {
		t.Fatalf("one busy sample shown: %s", got)
	}
	if got := step(busy); got != "cpu-busy" {
		t.Fatalf("two busy samples hidden: %s", got)
	}
	if got := step(calm); got != "cpu-busy" {
		t.Fatalf("a single dip dropped it: %s", got)
	}
	if got := step(calm); got != "calm" {
		t.Fatalf("it lingered: %s", got)
	}
	// Alerts show at once.
	crit := quiet()
	crit.Memory.Pressure = metrics.PressureCritical
	if got := step(crit); got != "memory-pressure" {
		t.Fatalf("alert delayed: %s", got)
	}
}
