package linux

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// fixture builds a fake root with just enough of /proc and /sys.
func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, content := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func baseFiles() map[string]string {
	return map[string]string{
		"proc/stat":                 "cpu 0 0 0 0\ncpu0 1 0 1 10\ncpu1 1 0 1 10\ncpu2 1 0 1 10\ncpu3 1 0 1 10\nbtime 1700000000\n",
		"proc/meminfo":              "MemTotal: 8000000 kB\nMemFree: 1000000 kB\n",
		"proc/loadavg":              "0.50 0.40 0.30 1/200 999\n",
		"proc/sys/kernel/hostname":  "box\n",
		"proc/sys/kernel/osrelease": "6.8.0-test\n",
		"etc/os-release":            "NAME=\"Debian GNU/Linux\"\nVERSION_ID=\"12\"\n",
		"proc/cpuinfo":              "model name\t: Test CPU 9000\n",
	}
}

func TestSystemInfoHybridIntel(t *testing.T) {
	f := baseFiles()
	f["sys/devices/cpu_core/cpus"] = "0-1\n"
	f["sys/devices/cpu_atom/cpus"] = "2-3\n"
	f["sys/devices/system/cpu/cpu0/cache/index0/level"] = "1"
	f["sys/devices/system/cpu/cpu0/cache/index0/type"] = "Data"
	f["sys/devices/system/cpu/cpu0/cache/index0/size"] = "48K"
	f["sys/devices/system/cpu/cpu0/cache/index0/coherency_line_size"] = "64"
	f["sys/devices/system/cpu/cpu0/cache/index2/level"] = "2"
	f["sys/devices/system/cpu/cpu0/cache/index2/type"] = "Unified"
	f["sys/devices/system/cpu/cpu0/cache/index2/size"] = "1280K"
	f["sys/devices/system/cpu/cpu0/cache/index2/shared_cpu_list"] = "0"
	f["sys/devices/system/cpu/cpu0/cache/index3/level"] = "3"
	f["sys/devices/system/cpu/cpu0/cache/index3/type"] = "Unified"
	f["sys/devices/system/cpu/cpu0/cache/index3/size"] = "24M"
	// index1 missing on purpose: a gap must not end the enumeration
	s := NewAt(fixture(t, f))
	info, err := s.SystemInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.OS != "linux" || info.Hostname != "box" || info.OSName != "Debian GNU/Linux" || info.KernelRelease != "6.8.0-test" {
		t.Fatalf("identity: %+v", info)
	}
	if info.LogicalCPUs != 4 || info.Chip != "Test CPU 9000" || info.MemTotal != 8000000*1024 {
		t.Fatalf("hw: %+v", info)
	}
	if !info.BootTime.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("boot: %v", info.BootTime)
	}
	if len(info.Clusters) != 2 || info.Clusters[0].Name != "Performance" || !reflect.DeepEqual(info.Clusters[1].CPUs, []int{2, 3}) {
		t.Fatalf("clusters: %+v", info.Clusters)
	}
	if !reflect.DeepEqual(info.CPUCluster, []int{0, 0, 1, 1}) {
		t.Fatalf("cpuCluster: %v", info.CPUCluster)
	}
	if c := info.Clusters[0]; c.L1D != 48<<10 || c.L2 != 1280<<10 || c.L3 != 24<<20 || c.CPUsPerL2 != 1 {
		t.Fatalf("caches: %+v", c)
	}
	if info.CacheLine != 64 {
		t.Fatalf("cache line: %d", info.CacheLine)
	}
}

func TestSystemInfoHomogeneous(t *testing.T) {
	s := NewAt(fixture(t, baseFiles()))
	info, _ := s.SystemInfo()
	if len(info.Clusters) != 1 || len(info.Clusters[0].CPUs) != 4 {
		t.Fatalf("clusters: %+v", info.Clusters)
	}
}

func TestProcesses(t *testing.T) {
	f := baseFiles()
	f["proc/1/stat"] = "1 (systemd) S 0 1 1 0 -1 4194560 100 0 2 0 300 200 0 0 20 0 1 0 50 1000000 100 0"
	f["proc/1/status"] = "Uid:\t0\t0\t0\t0\nRssAnon:\t100 kB\nVmSwap:\t0 kB\nvoluntary_ctxt_switches:\t3\nnonvoluntary_ctxt_switches:\t4\n"
	f["proc/1/cmdline"] = "/sbin/init\x00splash\x00"
	f["proc/2/stat"] = "2 (kthreadd) S 0 0 0 0 -1 2129984 0 0 0 0 0 1 0 0 20 0 1 0 2 0 0 0"
	f["proc/2/status"] = "Uid:\t0\t0\t0\t0\n"
	f["proc/77/stat"] = "77 (worker) D 1 77 77 0 -1 4194560 10 0 0 0 5 5 0 0 20 5 3 0 400 2000000 50 0"
	f["proc/77/status"] = "Uid:\t1000\t1000\t1000\t1000\n"
	f["proc/77/io"] = "rchar: 1\nread_bytes: 4096\nwrite_bytes: 8192\n"
	f["proc/self/stat"] = "ignored"

	s := NewAt(fixture(t, f))
	if _, err := s.SystemInfo(); err != nil {
		t.Fatal(err)
	}
	procs, err := s.Processes()
	if err != nil {
		t.Fatal(err)
	}
	byPID := map[int]int{}
	for i, p := range procs {
		byPID[p.PID] = i
	}
	if len(procs) != 3 {
		t.Fatalf("got %d processes, want 3", len(procs))
	}
	p1 := procs[byPID[1]]
	if p1.Name != "systemd" || p1.UserNS != 300*1e7 || p1.SystemNS != 200*1e7 || p1.CSW != 7 || p1.HasRusage {
		t.Fatalf("pid 1: %+v", p1)
	}
	if !p1.Start.Equal(time.Unix(1700000000, 0).Add(500 * time.Millisecond)) {
		t.Fatalf("start: %v", p1.Start)
	}
	if p2 := procs[byPID[2]]; p2.Name != "[kthreadd]" {
		t.Fatalf("kernel thread name: %q", p2.Name)
	}
	p77 := procs[byPID[77]]
	if p77.State != 'D' || p77.Nice != 5 || p77.UID != 1000 || !p77.HasRusage || p77.DiskRead != 4096 || p77.DiskWritten != 8192 {
		t.Fatalf("pid 77: %+v", p77)
	}
	if _, args := s.ProcessDetail(1); !reflect.DeepEqual(args, []string{"/sbin/init", "splash"}) {
		t.Fatalf("args: %q", args)
	}
}

func TestNetworkVirtualDetection(t *testing.T) {
	f := baseFiles()
	f["proc/net/dev"] = "h1\nh2\n  eth0: 100 1 0 0 0 0 0 0 200 2 0 0 0 0 0 0\ndocker0: 50 1 0 0 0 0 0 0 60 1 0 0 0 0 0 0\n    lo: 9 1 0 0 0 0 0 0 9 1 0 0 0 0 0 0\n"
	f["sys/class/net/eth0/flags"] = "0x1003\n"
	f["sys/class/net/eth0/device/vendor"] = "0x8086"
	f["sys/class/net/docker0/flags"] = "0x1003\n"
	f["sys/class/net/lo/flags"] = "0x9\n"
	s := NewAt(fixture(t, f))
	ifs, err := s.Network()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][3]bool{}
	for _, i := range ifs {
		got[i.Name] = [3]bool{i.Up, i.Loopback, i.Virtual}
	}
	want := map[string][3]bool{"eth0": {true, false, false}, "docker0": {true, false, true}, "lo": {true, true, true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A hybrid chip: two P threads on one core (SMT), two E cores sharing an L2,
// and one L3 under everything, which must be counted once.
func TestCacheCounts(t *testing.T) {
	f := baseFiles()
	f["sys/devices/cpu_core/cpus"] = "0-1\n"
	f["sys/devices/cpu_atom/cpus"] = "2-3\n"
	l1 := []string{"0-1", "0-1", "2", "3"}
	l2 := []string{"0-1", "0-1", "2-3", "2-3"}
	for cpu := 0; cpu < 4; cpu++ {
		for i, c := range [][4]string{
			{"1", "Data", "48K", l1[cpu]}, {"1", "Instruction", "32K", l1[cpu]},
			{"2", "Unified", "2M", l2[cpu]}, {"3", "Unified", "24M", "0-3"},
		} {
			dir := fmt.Sprintf("sys/devices/system/cpu/cpu%d/cache/index%d/", cpu, i)
			f[dir+"level"], f[dir+"type"], f[dir+"size"], f[dir+"shared_cpu_list"] = c[0], c[1], c[2], c[3]
		}
	}
	info, err := NewAt(fixture(t, f)).SystemInfo()
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][3]int{{1, 1, 1}, {2, 1, 0}} {
		c := info.Clusters[i]
		if got := [3]int{c.L1Count, c.L2Count, c.L3Count}; got != want {
			t.Errorf("%s: L1/L2/L3 counts %v, want %v", c.Name, got, want)
		}
	}
}

func TestCPUFlags(t *testing.T) {
	f := cpuFlags("processor\t: 0\nvmx flags\t: ept\nflags\t\t: fpu sse2 avx avx2\n")
	if !f["avx"] || f["avx512f"] || f["ept"] {
		t.Fatalf("flags: %v", f)
	}
}
