package metrics

import (
	"math"
	"testing"
	"time"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLoadFromTicks(t *testing.T) {
	prev := CPUTicks{User: 100, System: 50, Idle: 800, Nice: 50}
	cur := CPUTicks{User: 160, System: 70, Idle: 900, Nice: 70} // +60 +20 +100 +20 = 200
	l := LoadFromTicks(cur, prev)
	if !approx(l.User, 0.30) || !approx(l.System, 0.10) || !approx(l.Idle, 0.50) || !approx(l.Nice, 0.10) {
		t.Fatalf("unexpected load %+v", l)
	}
	if !approx(l.Busy(), 0.50) {
		t.Fatalf("busy = %v, want 0.5", l.Busy())
	}
}

func TestLoadFromTicksNoDelta(t *testing.T) {
	c := CPUTicks{User: 5, Idle: 5}
	if l := LoadFromTicks(c, c); l.Idle != 1 || l.Busy() != 0 {
		t.Fatalf("zero delta should read as idle, got %+v", l)
	}
}

func TestLoadFromTicksCounterReset(t *testing.T) {
	// A counter going backwards (e.g. CPU hot-unplug) must not underflow.
	l := LoadFromTicks(CPUTicks{User: 1, Idle: 1}, CPUTicks{User: 100, Idle: 0})
	if l.User != 0 || l.Idle != 1 {
		t.Fatalf("reset counter mishandled: %+v", l)
	}
}

func TestMemoryFromVM(t *testing.T) {
	const ps = 16384
	m := MemoryFromVM(VMStats{
		PageSize: ps, Total: 1000 * ps,
		Internal: 300, Purgeable: 20, Wired: 100, Compressor: 50, External: 200,
		Compressed: 150, PressureState: 2,
	})
	check := func(name string, got, wantPages uint64) {
		if got != wantPages*ps {
			t.Errorf("%s = %d pages, want %d", name, got/ps, wantPages)
		}
	}
	check("App", m.App, 280)
	check("Wired", m.Wired, 100)
	check("Compressed", m.Compressed, 50)
	check("Cached", m.Cached, 220)
	check("Used", m.Used, 430)
	check("Free", m.Free, 350)
	check("CompressedOriginal", m.CompressedOriginal, 150)
	if m.Pressure != PressureWarning {
		t.Errorf("pressure = %v, want Warning", m.Pressure)
	}
}

type stubSource struct {
	procs []ProcRaw
	ticks []CPUTicks
}

func (s *stubSource) SystemInfo() (SystemInfo, error) {
	return SystemInfo{LogicalCPUs: 1, Clusters: []Cluster{{Name: "CPU", CPUs: []int{0}}}, CPUCluster: []int{0}}, nil
}
func (s *stubSource) CPUTicks() ([]CPUTicks, error)        { return s.ticks, nil }
func (s *stubSource) VM() (VMStats, error)                 { return VMStats{PageSize: 1, Total: 1000}, nil }
func (s *stubSource) LoadAvg() ([3]float64, error)         { return [3]float64{}, nil }
func (s *stubSource) Processes() ([]ProcRaw, error)        { return s.procs, nil }
func (s *stubSource) ProcessDetail(int) (string, []string) { return "", nil }
func (s *stubSource) Network() ([]NetIfRaw, error)         { return nil, nil }
func (s *stubSource) Disk() (DiskRaw, error)               { return DiskRaw{}, nil }
func (s *stubSource) Filesystems() ([]FSUsage, error)      { return nil, nil }

func TestProcessCPUAndPIDReuse(t *testing.T) {
	t0 := time.Unix(1000, 0)
	start := time.Unix(500, 0)
	src := &stubSource{
		ticks: []CPUTicks{{Idle: 1}},
		procs: []ProcRaw{{PID: 42, Name: "a", Start: start, HasTask: true, UserNS: 1e9, SystemNS: 0,
			Instructions: 0, Cycles: 0}},
	}
	s, err := NewSampler(src)
	if err != nil {
		t.Fatal(err)
	}
	s.prevTime = t0
	s.now = func() time.Time { return t0.Add(2 * time.Second) }

	// 1.5 s of user + 0.5 s of system time over 2 s wall = 100% (one core).
	src.procs[0].UserNS += 1.5e9
	src.procs[0].SystemNS += 0.5e9
	src.procs[0].Instructions, src.procs[0].Cycles = 6e9, 2e9
	snap, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	p := snap.Processes[0]
	if !approx(p.CPU, 100) || !approx(p.UserCPU, 75) || !approx(p.SysCPU, 25) {
		t.Fatalf("cpu = %v (user %v sys %v), want 100 (75/25)", p.CPU, p.UserCPU, p.SysCPU)
	}
	if !approx(p.IPC, 3) {
		t.Fatalf("ipc = %v, want 3", p.IPC)
	}

	// Same PID, different start time: a new process. It must not inherit
	// the old counters (which would produce a bogus CPU spike).
	s.prevTime = t0.Add(2 * time.Second)
	s.now = func() time.Time { return t0.Add(3 * time.Second) }
	src.procs[0] = ProcRaw{PID: 42, Name: "b", Start: start.Add(time.Hour), HasTask: true, UserNS: 50e9}
	snap, _ = s.Sample()
	if got := snap.Processes[0].CPU; got != 0 {
		t.Fatalf("recycled PID inherited counters: cpu = %v", got)
	}
}

func TestStateLetter(t *testing.T) {
	cases := []struct {
		r    ProcRaw
		want byte
	}{
		{ProcRaw{Status: 2, HasTask: true, RunningThreads: 1}, 'R'},
		{ProcRaw{Status: 2, HasTask: true}, 'S'},
		{ProcRaw{Status: 5}, 'Z'},
		{ProcRaw{Status: 4, HasTask: true}, 'T'},
		{ProcRaw{Status: 2}, '?'},
	}
	for _, c := range cases {
		if got := stateLetter(c.r); got != c.want {
			t.Errorf("stateLetter(%+v) = %c, want %c", c.r, got, c.want)
		}
	}
}

func TestDescribe(t *testing.T) {
	m := describe("Google Chrome He", "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Helper (Renderer)",
		[]string{"Google Chrome Helper (Renderer)", "--type=renderer", "  "})
	if m.name != "Google Chrome Helper (Renderer)" {
		t.Errorf("name = %q", m.name)
	}
	if m.command != "Google Chrome Helper (Renderer) --type=renderer" {
		t.Errorf("command = %q", m.command)
	}
	if m := describe("kernel_task", "", nil); m.name != "kernel_task" || m.command != "kernel_task" {
		t.Errorf("bare process: %+v", m)
	}
}
