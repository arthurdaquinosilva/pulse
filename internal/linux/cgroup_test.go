package linux

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func TestParseCPUMax(t *testing.T) {
	for in, want := range map[string]float64{
		"max 100000":    0,
		"200000 100000": 2,
		"50000 100000":  0.5,
		"150000":        1.5,
		"":              0,
		"-1 100000":     0,
		"x y":           0,
	} {
		if got := parseCPUMax(in); got != want {
			t.Errorf("parseCPUMax(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseLimit(t *testing.T) {
	for in, want := range map[string]uint64{
		"max":                 0,
		"9223372036854771712": 0, // v1 "unlimited"
		"2147483648\n":        2 << 30,
		"":                    0,
	} {
		if got := parseLimit(in); got != want {
			t.Errorf("parseLimit(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestAncestors(t *testing.T) {
	got := ancestors("/a/b/c")
	want := []string{"/a/b/c", "/a/b", "/a", "/"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if a := ancestors(""); len(a) != 1 || a[0] != "/" {
		t.Fatalf("root: %v", a)
	}
}

// A container with its own cgroup namespace: /proc/self/cgroup says "/",
// and /sys/fs/cgroup is the container's cgroup.
func TestLimitsV2Namespaced(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "0::/\n"
	f["sys/fs/cgroup/memory.max"] = "2147483648\n"
	f["sys/fs/cgroup/memory.current"] = "1610612736\n"
	f["sys/fs/cgroup/memory.stat"] = "anon 1000\nfile 500\ninactive_file 536870912\n"
	f["sys/fs/cgroup/cpu.max"] = "150000 100000\n"
	f["sys/fs/cgroup/cpu.stat"] = "usage_usec 5000000\nnr_periods 100\nnr_throttled 7\n"
	s := NewAt(fixture(t, f))
	if _, err := s.SystemInfo(); err != nil {
		t.Fatal(err)
	}
	l, ok := s.Limits()
	if !ok {
		t.Fatal("limits not detected")
	}
	if l.Source != "cgroup v2" || l.MemLimit != 2<<30 || l.MemUsage != 1536<<20 || l.MemReclaimable != 512<<20 {
		t.Fatalf("memory: %+v", l)
	}
	if l.CPUQuota != 1.5 || l.CPUUsageNS != 5e9 || l.Periods != 100 || l.Throttled != 7 {
		t.Fatalf("cpu: %+v", l)
	}
}

// On a host (or a container sharing the host's cgroup namespace) the path is
// deep, and the tightest limit can sit on any ancestor.
func TestLimitsV2TightestAncestor(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "0::/kubepods/pod1/ctr\n"
	f["sys/fs/cgroup/cgroup.controllers"] = "cpu memory"
	f["sys/fs/cgroup/kubepods/memory.max"] = "8589934592\n"
	f["sys/fs/cgroup/kubepods/pod1/memory.max"] = "1073741824\n"
	f["sys/fs/cgroup/kubepods/pod1/memory.current"] = "268435456\n"
	f["sys/fs/cgroup/kubepods/pod1/ctr/memory.max"] = "max\n"
	f["sys/fs/cgroup/kubepods/pod1/ctr/memory.current"] = "1\n"
	f["sys/fs/cgroup/kubepods/pod1/ctr/cpu.max"] = "max 100000\n"
	s := NewAt(fixture(t, f))
	l, ok := s.Limits()
	if !ok {
		t.Fatal("limits not detected")
	}
	if l.MemLimit != 1<<30 || l.MemUsage != 256<<20 || l.CPUQuota != 0 || l.Path != "/kubepods/pod1/ctr" {
		t.Fatalf("got %+v", l)
	}
}

// No limit anywhere: an ordinary desktop session.
func TestLimitsV2None(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "0::/user.slice/user-1000.slice/session-2.scope\n"
	f["sys/fs/cgroup/user.slice/user-1000.slice/session-2.scope/memory.max"] = "max\n"
	f["sys/fs/cgroup/user.slice/user-1000.slice/session-2.scope/cpu.max"] = "max 100000\n"
	s := NewAt(fixture(t, f))
	if l, ok := s.Limits(); ok {
		t.Fatalf("unexpected limits: %+v", l)
	}
}

// cgroup v1 inside a container without a cgroup namespace: the host-side
// path from /proc/self/cgroup does not exist under the container's mounts.
func TestLimitsV1(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "12:memory:/docker/abc\n4:cpu,cpuacct:/docker/abc\n1:name=systemd:/docker/abc\n"
	f["sys/fs/cgroup/memory/memory.limit_in_bytes"] = "536870912\n"
	f["sys/fs/cgroup/memory/memory.usage_in_bytes"] = "268435456\n"
	f["sys/fs/cgroup/memory/memory.stat"] = "cache 1\ntotal_inactive_file 67108864\n"
	f["sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us"] = "200000\n"
	f["sys/fs/cgroup/cpu,cpuacct/cpu.cfs_period_us"] = "100000\n"
	f["sys/fs/cgroup/cpu,cpuacct/cpu.stat"] = "nr_periods 10\nnr_throttled 1\nthrottled_time 5\n"
	f["sys/fs/cgroup/cpu,cpuacct/cpuacct.usage"] = "123000000\n"
	s := NewAt(fixture(t, f))
	l, ok := s.Limits()
	if !ok {
		t.Fatal("limits not detected")
	}
	if l.Source != "cgroup v1" || l.MemLimit != 512<<20 || l.MemUsage != 256<<20 || l.MemReclaimable != 64<<20 {
		t.Fatalf("memory: %+v", l)
	}
	if l.CPUQuota != 2 || l.CPUUsageNS != 123e6 || l.Periods != 10 || l.Throttled != 1 {
		t.Fatalf("cpu: %+v", l)
	}
}

func TestLimitsAffinity(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "0::/\n"
	s := NewAt(fixture(t, f))
	s.affinity = func() int { return 2 }
	if _, err := s.SystemInfo(); err != nil {
		t.Fatal(err)
	}
	l, ok := s.Limits()
	if !ok || l.AllowedCPUs != 2 || l.Source != "affinity" {
		t.Fatalf("got %+v, %v", l, ok)
	}
}

// The sampler turns cumulative cgroup counters into cores used, throttling
// and a working set.
func TestLimitsThroughSampler(t *testing.T) {
	f := baseFiles()
	f["proc/self/cgroup"] = "0::/\n"
	f["sys/fs/cgroup/memory.max"] = "1073741824\n"
	f["sys/fs/cgroup/memory.current"] = "805306368\n"
	f["sys/fs/cgroup/memory.stat"] = "inactive_file 268435456\n"
	f["sys/fs/cgroup/cpu.max"] = "100000 100000\n"
	f["sys/fs/cgroup/cpu.stat"] = "usage_usec 1000000\nnr_periods 10\nnr_throttled 0\n"
	root := fixture(t, f)
	s := NewAt(root)
	now := time.Unix(1700000100, 0)
	smp, err := metrics.NewSamplerWithClock(s, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "sys/fs/cgroup/cpu.stat", "usage_usec 1500000\nnr_periods 20\nnr_throttled 4\n")
	now = now.Add(time.Second)
	snap, err := smp.Sample()
	if err != nil {
		t.Fatal(err)
	}
	l := snap.Limits
	if l == nil {
		t.Fatal("no limits in snapshot")
	}
	if l.MemUsed != 512<<20 || l.MemFraction() != 0.5 || l.CPULimit != 1 {
		t.Fatalf("memory/limit: %+v", l)
	}
	if l.CPUUsed < 0.499 || l.CPUUsed > 0.501 || l.ThrottledPct != 40 {
		t.Fatalf("cpu: used %v cores, throttled %v%%", l.CPUUsed, l.ThrottledPct)
	}
}

func writeFile(t *testing.T, root, p, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, p), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
