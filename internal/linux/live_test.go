package linux

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestLiveLimits checks cgroup detection against a real container. It runs
// only when told what to expect, e.g. by `make test-linux`:
//
//	docker run --memory 512m --cpus 1.5 --cpuset-cpus 0 -e PULSE_EXPECT_LIMITS=mem=536870912,cpu=1.5,cpus=1 ...
func TestLiveLimits(t *testing.T) {
	spec := os.Getenv("PULSE_EXPECT_LIMITS")
	if spec == "" || runtime.GOOS != "linux" {
		t.Skip("set PULSE_EXPECT_LIMITS inside a container with known limits")
	}
	s := New()
	if _, err := s.SystemInfo(); err != nil {
		t.Fatal(err)
	}
	l, ok := s.Limits()
	if !ok {
		t.Fatalf("no limits detected; /proc/self/cgroup:\n%s", s.read("proc", "self", "cgroup"))
	}
	t.Logf("detected %+v", l)
	for _, kv := range strings.Split(spec, ",") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "mem":
			if want, _ := strconv.ParseUint(v, 10, 64); l.MemLimit != want {
				t.Errorf("memory limit %d, want %d", l.MemLimit, want)
			}
		case "cpu":
			if want, _ := strconv.ParseFloat(v, 64); l.CPUQuota != want {
				t.Errorf("CPU quota %v, want %v", l.CPUQuota, want)
			}
		case "cpus":
			if want, _ := strconv.Atoi(v); l.AllowedCPUs != want && !(want == s.ncpu && l.AllowedCPUs == 0) {
				t.Errorf("allowed CPUs %d, want %d", l.AllowedCPUs, want)
			}
		}
	}
	if !l.HasMemUsage || l.MemUsage == 0 {
		t.Error("no memory usage for the cgroup")
	}
}
