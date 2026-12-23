package darwin

import (
	"reflect"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func names(t *testing.T, ncpu int, levels []PerfLevel, types string) ([]string, [][]int) {
	t.Helper()
	var tb []byte
	if types != "" {
		tb = []byte(types)
	}
	clusters, cpuCluster := BuildTopology(ncpu, levels, tb)
	var ns []string
	var cpus [][]int
	for _, c := range clusters {
		ns = append(ns, c.Name)
		cpus = append(cpus, c.CPUs)
	}
	for cpu, ci := range cpuCluster {
		found := false
		for _, x := range clusters[ci].CPUs {
			found = found || x == cpu
		}
		if !found {
			t.Fatalf("cpu %d mapped to cluster %d which does not list it", cpu, ci)
		}
	}
	return ns, cpus
}

func TestTopologyThreeLevels(t *testing.T) {
	// An M-series layout with three core classes; the device tree lists
	// efficiency cores first, then 'P' (2 cores) and 'M' (4 cores).
	levels := []PerfLevel{{Name: "Super", LogicalCPUs: 2}, {Name: "Performance", LogicalCPUs: 4}, {Name: "Efficiency", LogicalCPUs: 6}}
	ns, cpus := names(t, 12, levels, "EEEEEEPPMMMM")
	if !reflect.DeepEqual(ns, []string{"Super", "Performance", "Efficiency"}) {
		t.Fatalf("names = %v", ns)
	}
	want := [][]int{{6, 7}, {8, 9, 10, 11}, {0, 1, 2, 3, 4, 5}}
	if !reflect.DeepEqual(cpus, want) {
		t.Fatalf("cpus = %v, want %v", cpus, want)
	}
}

func TestTopologyEqualCounts(t *testing.T) {
	// M1: 4 E + 4 P — counts are ambiguous, the 'E' rule must decide.
	levels := []PerfLevel{{Name: "Performance", LogicalCPUs: 4}, {Name: "Efficiency", LogicalCPUs: 4}}
	_, cpus := names(t, 8, levels, "EEEEPPPP")
	if !reflect.DeepEqual(cpus, [][]int{{4, 5, 6, 7}, {0, 1, 2, 3}}) {
		t.Fatalf("cpus = %v", cpus)
	}
}

func TestTopologyNoDeviceTree(t *testing.T) {
	levels := []PerfLevel{{Name: "Performance", LogicalCPUs: 8}, {Name: "Efficiency", LogicalCPUs: 2}}
	_, cpus := names(t, 10, levels, "")
	if !reflect.DeepEqual(cpus, [][]int{{2, 3, 4, 5, 6, 7, 8, 9}, {0, 1}}) {
		t.Fatalf("cpus = %v", cpus)
	}
}

func TestTopologyIntel(t *testing.T) {
	ns, cpus := names(t, 4, nil, "")
	if !reflect.DeepEqual(ns, []string{"CPU"}) || len(cpus[0]) != 4 {
		t.Fatalf("got %v %v", ns, cpus)
	}
}

func TestParseProcArgs(t *testing.T) {
	raw := []byte{3, 0, 0, 0}
	raw = append(raw, "/bin/ls\x00\x00\x00\x00ls\x00-la\x00/tmp\x00PATH=/bin\x00"...)
	got := ParseProcArgs(raw)
	if !reflect.DeepEqual(got, []string{"ls", "-la", "/tmp"}) {
		t.Fatalf("got %q", got)
	}
	if ParseProcArgs([]byte{1, 0}) != nil {
		t.Fatal("short buffer should yield nil")
	}
	if ParseProcArgs([]byte{0xff, 0xff, 0xff, 0x7f, 'x', 0}) != nil {
		t.Fatal("absurd argc should yield nil")
	}
}

func TestCacheIDs(t *testing.T) {
	m6 := []PerfLevel{
		{Name: "Super", LogicalCPUs: 2, PhysicalCPUs: 2, CPUsPerL2: 2, SharesL2: 1 << 1},
		{Name: "Performance", LogicalCPUs: 4, PhysicalCPUs: 4, CPUsPerL2: 4, SharesL2: 1 << 0},
		{Name: "Efficiency", LogicalCPUs: 6, PhysicalCPUs: 6, CPUsPerL2: 6},
	}
	m4pro := []PerfLevel{
		{Name: "Performance", LogicalCPUs: 10, PhysicalCPUs: 10, CPUsPerL2: 5},
		{Name: "Efficiency", LogicalCPUs: 4, PhysicalCPUs: 4, CPUsPerL2: 4},
	}
	intel := []PerfLevel{{Name: "Standard", LogicalCPUs: 8, PhysicalCPUs: 4, CPUsPerL2: 2}}
	for _, c := range []struct {
		name     string
		levels   []PerfLevel
		types    string
		physical []int
		l1, l2   []int // counts per cluster
		perL2    int   // CPUs on the first cluster's L2
	}{
		{"m6 device tree", m6, "EEEEEEPPMMMM", []int{0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1}, []int{2, 4, 6}, []int{1, 0, 1}, 6},
		{"m6 sysctl only", m6, "EEEEEEPPMMMM", nil, []int{2, 4, 6}, []int{1, 0, 1}, 6},
		{"m4 pro device tree", m4pro, "EEEEPPPPPPPPPP", []int{0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2}, []int{10, 4}, []int{2, 1}, 5},
		{"m4 pro, implausible tree", m4pro, "EEEEPPPPPPPPPP", make([]int, 14), []int{10, 4}, []int{2, 1}, 5},
		{"intel smt", intel, "", nil, []int{4}, []int{4}, 2},
	} {
		ncpu := 0
		for _, l := range c.levels {
			ncpu += l.LogicalCPUs
		}
		var info metrics.SystemInfo
		info.Clusters, info.CPUCluster = BuildTopology(ncpu, c.levels, []byte(c.types))
		l1, l2 := CacheIDs(info.Clusters, info.CPUCluster, c.levels, c.physical)
		info.SetCaches(l1, l2, nil)
		for i, cl := range info.Clusters {
			if cl.L1Count != c.l1[i] || cl.L2Count != c.l2[i] {
				t.Errorf("%s: %s has %d L1 and %d L2, want %d and %d", c.name, cl.Name, cl.L1Count, cl.L2Count, c.l1[i], c.l2[i])
			}
		}
		if got := info.Clusters[0].CPUsPerL2; got != c.perL2 {
			t.Errorf("%s: %d CPUs per L2, want %d", c.name, got, c.perL2)
		}
	}
}
