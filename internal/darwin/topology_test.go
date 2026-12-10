package darwin

import (
	"reflect"
	"testing"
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
