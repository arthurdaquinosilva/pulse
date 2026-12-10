package linux

import (
	"reflect"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func TestParseStat(t *testing.T) {
	in := `cpu  100 20 300 4000 50 6 7 8 0 0
cpu0 10 2 30 400 5 1 1 2 9 0
cpu1 11 0 31 401 6 0 0 0 0 0
cpu3 1 1 1 1 1 1 1 1 0 0
intr 12345
btime 1700000000
`
	ticks, btime := parseStat(strings.NewReader(in))
	if btime != 1700000000 {
		t.Fatalf("btime = %d", btime)
	}
	if len(ticks) != 4 {
		t.Fatalf("got %d CPUs, want 4 (cpu2 offline keeps its slot)", len(ticks))
	}
	// system = system + irq + softirq + steal; idle = idle + iowait
	want := metrics.CPUTicks{User: 10, Nice: 2, System: 30 + 1 + 1 + 2, Idle: 400 + 5}
	if ticks[0] != want {
		t.Fatalf("cpu0 = %+v, want %+v", ticks[0], want)
	}
	if ticks[2] != (metrics.CPUTicks{}) {
		t.Fatalf("offline cpu2 should be zero, got %+v", ticks[2])
	}
}

func TestParseProcStat(t *testing.T) {
	// A comm with spaces and a ')' inside must not confuse field parsing.
	in := "4242 (my (odd) app) S 1 4242 4242 0 -1 4194560 1500 0 7 0 250 50 0 0 20 0 9 0 12345 104857600 2560 18446744073709551615"
	ps, ok := parseProcStat(in)
	if !ok {
		t.Fatal("parse failed")
	}
	if ps.comm != "my (odd) app" || ps.state != 'S' || ps.ppid != 1 {
		t.Fatalf("got %+v", ps)
	}
	if ps.minflt != 1500 || ps.majflt != 7 || ps.utime != 250 || ps.stime != 50 {
		t.Fatalf("counters wrong: %+v", ps)
	}
	if ps.priority != 20 || ps.nice != 0 || ps.threads != 9 || ps.starttime != 12345 {
		t.Fatalf("sched fields wrong: %+v", ps)
	}
	if ps.vsize != 104857600 || ps.rss != 2560 {
		t.Fatalf("memory fields wrong: %+v", ps)
	}
	if _, ok := parseProcStat("garbage"); ok {
		t.Fatal("garbage should not parse")
	}
}

func TestParseProcStatus(t *testing.T) {
	in := "Name:\tbash\nUid:\t1000\t1001\t1001\t1001\nRssAnon:\t    2048 kB\nVmSwap:\t     512 kB\nvoluntary_ctxt_switches:\t10\nnonvoluntary_ctxt_switches:\t5\n"
	st := parseProcStatus(in)
	if st.uid != 1001 || st.rssAnon != 2048*1024 || st.vmSwap != 512*1024 || st.ctxt != 15 {
		t.Fatalf("got %+v", st)
	}
}

func TestVMFromLinux(t *testing.T) {
	const kb = 1024
	mi := parseMeminfo(strings.NewReader(`MemTotal:       16000000 kB
MemFree:         2000000 kB
MemAvailable:    8000000 kB
Buffers:          500000 kB
Cached:          4000000 kB
SwapTotal:       2000000 kB
SwapFree:        1500000 kB
AnonPages:       6000000 kB
SReclaimable:     500000 kB
Zswap:            100000 kB
Zswapped:         300000 kB
`))
	vs := map[string]uint64{"pgfault": 10, "pgmajfault": 3, "pswpout": 2}
	m := metrics.MemoryFromVM(vmFromLinux(mi, vs, 7.5, true))

	check := func(name string, got, wantKB uint64) {
		if got != wantKB*kb {
			t.Errorf("%s = %d kB, want %d kB", name, got/kb, wantKB)
		}
	}
	check("App", m.App, 6000000)
	check("Cached", m.Cached, 5000000)
	check("Compressed", m.Compressed, 100000)
	check("CompressedOriginal", m.CompressedOriginal, 300000)
	check("Wired(kernel)", m.Wired, 16000000-2000000-6000000-5000000-100000)
	check("Free", m.Free, 2000000)
	check("SwapUsed", m.SwapUsed, 500000)
	if m.PressureAvailable != 50 {
		t.Errorf("available = %d%%, want 50", m.PressureAvailable)
	}
	if m.Pressure != metrics.PressureWarning {
		t.Errorf("PSI 7.5%% should be Warning, got %v", m.Pressure)
	}
}

func TestParsePSI(t *testing.T) {
	v, ok := parsePSI("some avg10=1.25 avg60=0.50 avg300=0.10 total=123\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n")
	if !ok || v != 1.25 {
		t.Fatalf("got %v %v", v, ok)
	}
	if _, ok := parsePSI(""); ok {
		t.Fatal("empty PSI should be !ok")
	}
}

func TestParseNetDev(t *testing.T) {
	in := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:  1000      10    0    0    0     0          0         0     1000      10    0    0    0     0       0          0
  eth0: 123456789 1000    1    0    0     0          0         0 98765    500    2    0    0     0       0          0
`
	ifs := parseNetDev(strings.NewReader(in))
	if len(ifs) != 2 {
		t.Fatalf("got %d interfaces", len(ifs))
	}
	if !ifs[0].Loopback || ifs[1].Name != "eth0" || ifs[1].RxBytes != 123456789 || ifs[1].TxBytes != 98765 || ifs[1].TxErrors != 2 {
		t.Fatalf("got %+v", ifs)
	}
}

func TestParseDiskstats(t *testing.T) {
	in := `   8       0 sda 100 0 2000 50 10 0 400 20 0 60 70
   8       1 sda1 90 0 1800 45 9 0 380 19 0 55 64
 259       0 nvme0n1 200 0 4000 100 20 0 800 40 0 120 140
 259       1 nvme0n1p1 1 0 8 1 1 0 8 1 0 1 2
   7       0 loop0 5 0 10 1 0 0 0 0 0 1 1
 253       0 dm-0 99 0 1999 49 9 0 399 19 0 59 69
`
	d := parseDiskstats(strings.NewReader(in))
	if d.Reads != 300 || d.Writes != 30 {
		t.Fatalf("ops: %+v (partitions/loop/dm must be excluded)", d)
	}
	if d.BytesRead != 6000*512 || d.BytesWritten != 1200*512 {
		t.Fatalf("bytes: %+v", d)
	}
	if d.ReadTimeNS != 150*1e6 {
		t.Fatalf("time: %+v", d)
	}
}

func TestParseCPUList(t *testing.T) {
	if got := parseCPUList("0-3,8,10-11\n"); !reflect.DeepEqual(got, []int{0, 1, 2, 3, 8, 10, 11}) {
		t.Fatalf("got %v", got)
	}
	if got := parseCPUList(""); got != nil {
		t.Fatalf("got %v", got)
	}
}

func TestParseCacheSize(t *testing.T) {
	cases := map[string]uint64{"32K": 32 << 10, "1024K": 1 << 20, "8M": 8 << 20, "512": 512}
	for in, want := range cases {
		if got := parseCacheSize(in); got != want {
			t.Errorf("%s → %d, want %d", in, got, want)
		}
	}
}

func TestCPUModel(t *testing.T) {
	if got := cpuModel("processor\t: 0\nmodel name\t: Intel(R) Core(TM) i7-12700H   CPU\n"); got != "Intel(R) Core(TM) i7-12700H CPU" {
		t.Errorf("x86: %q", got)
	}
	if got := cpuModel("processor\t: 0\nCPU implementer\t: 0x41\nCPU part\t: 0xd0b\n"); got != "ARM Cortex-A76" {
		t.Errorf("arm: %q", got)
	}
	if got := cpuModel("CPU implementer\t: 0x61\nCPU part\t: 0x000\n"); got != "Apple CPU" {
		t.Errorf("virtualised apple: %q", got)
	}
}

func TestGroupByValue(t *testing.T) {
	g := groupByValue(map[int]uint64{0: 1024, 1: 1024, 2: 446, 3: 446, 4: 446, 5: 446})
	if len(g) != 2 || g[0].name != "Performance" || !reflect.DeepEqual(g[0].cpus, []int{0, 1}) ||
		g[1].name != "Efficiency" || len(g[1].cpus) != 4 {
		t.Fatalf("got %+v", g)
	}
	if groupByValue(map[int]uint64{0: 1, 1: 1}) != nil {
		t.Fatal("homogeneous CPUs should give nil")
	}
}

func TestOSRelease(t *testing.T) {
	n, v := parseOSRelease("NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\n")
	if n != "Ubuntu" || v != "24.04" {
		t.Fatalf("got %q %q", n, v)
	}
}

func TestUnescape(t *testing.T) {
	if got := unescape(`/media/My\040Disk`); got != "/media/My Disk" {
		t.Fatalf("got %q", got)
	}
}
