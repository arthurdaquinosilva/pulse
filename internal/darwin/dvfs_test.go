package darwin

import (
	"slices"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Tables as published on an M-series chip with macOS 27: kHz for the CPU
// clusters, Hz for the GPU, plus non-frequency tables of the same length.
var m6Tables = []FreqTable{
	{ID: 1, Freq: []uint32{972000, 1152000, 1584000, 1980000, 2304000, 2640000, 2940000}},
	{ID: 5, Freq: []uint32{1440000, 1728000, 2040000, 2340000, 2640000, 2940000, 3216000, 3468000, 3696000, 3924000,
		4092000, 4272000, 4416000, 4476000, 4512000, 4536000, 4584000, 4644000, 4692000, 4788000}},
	{ID: 9, Freq: []uint32{0, 502000000, 669000000, 834000000, 1002000000, 1090000000, 1178000000, 1266000000,
		1354000000, 1442000000, 1530000000, 1620000000, 1680000000, 1735000000}},
	{ID: 0, Freq: []uint32{1, 1, 1, 1, 1, 1, 1}},
}

func TestPickTable(t *testing.T) {
	e := PickTable('E', 7, m6Tables)
	if len(e) != 7 || e[0] != 972 || e[6] != 2940 {
		t.Fatalf("E table: %v", e)
	}
	for _, k := range []byte{'P', 'M'} {
		p := PickTable(k, 20, m6Tables)
		if len(p) != 20 || p[0] != 1440 || p[19] != 4788 {
			t.Fatalf("%c table: %v", k, p)
		}
	}
	if PickTable('P', 6, m6Tables) != nil {
		t.Fatal("a table with the wrong number of steps was used")
	}
	// Older chips publish Hz, and the id may not match: the one table of
	// the right length is used.
	m1 := []FreqTable{{ID: 3, Freq: []uint32{600000000, 972000000, 1332000000, 1704000000, 2064000000}}}
	if got := PickTable('E', 5, m1); !slices.Equal(got, []float64{600, 972, 1332, 1704, 2064}) {
		t.Fatalf("Hz table: %v", got)
	}
}

func TestTableMHzRejectsNonFrequencies(t *testing.T) {
	for _, raw := range [][]uint32{{1, 1, 1}, {67423, 56888, 41373}, {2000000, 1000000}, nil} {
		if got := TableMHz(raw); got != nil {
			t.Errorf("TableMHz(%v) = %v", raw, got)
		}
	}
}

func TestAssignCores(t *testing.T) {
	// IOReport lists E0-5 then P0-1 and M2-5; the device tree agrees.
	kinds := []byte("EEEEEEPPMMMM")
	if got := AssignCores(kinds, []byte("EEEEEEPPMMMM")); !slices.Equal(got, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}) {
		t.Fatalf("in order: %v", got)
	}
	// CPUs numbered differently: each letter's cores still land on that
	// letter's CPUs, in order.
	if got := AssignCores([]byte("EEPP"), []byte("PPEE")); !slices.Equal(got, []int{2, 3, 0, 1}) {
		t.Fatalf("reordered: %v", got)
	}
	if got := AssignCores([]byte("EX"), []byte("EE")); got[1] != -1 {
		t.Fatalf("unknown letter placed: %v", got)
	}
	if got := AssignCores([]byte("PE"), nil); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("no device tree: %v", got)
	}
}

func TestSensorGroups(t *testing.T) {
	for key, want := range map[string]string{"Tp05": "CPU", "Te0c": "CPU", "TC0P": "CPU", "Tg1a": "GPU", "TH0a": "SSD", "TB0T": "Battery", "TPD0": "", "Ta0P": ""} {
		if got := sensorGroup(key); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	if pressureName(2) != "heavy" || pressureName(9) != "" || pressureName(-1) != "" {
		t.Fatal("pressure names")
	}
}

// Every prefix the probe is asked to read must map to a group, or its
// sensors would be read from the SMC every sample and then thrown away.
func TestSensorPrefixesHaveGroups(t *testing.T) {
	if len(sensorPrefixes)%2 != 0 {
		t.Fatalf("sensorPrefixes %q is not a list of two-letter prefixes", sensorPrefixes)
	}
	for i := 0; i < len(sensorPrefixes); i += 2 {
		key := sensorPrefixes[i:i+2] + "0a"
		if sensorGroup(key) == "" {
			t.Errorf("prefix %q has no sensor group", sensorPrefixes[i:i+2])
		}
	}
	if got := clean("Tp\x1b[2J0a\x00"); got != "Tp[2J0a" {
		t.Errorf("clean kept control characters: %q", got)
	}
}

func TestRegionKind(t *testing.T) {
	exe := "/Applications/Demo.app/Contents/MacOS/Demo"
	for _, c := range []struct {
		tag         uint32
		share, prot int
		path, want  string
	}{
		{0, 2, 5, exe, metrics.RegionProgram},
		{0, 1, 5, "/System/Library/Frameworks/AppKit.framework/Versions/C/AppKit", metrics.RegionLibrary},
		{0, 1, 5, "/usr/lib/libz.1.dylib", metrics.RegionLibrary},
		{0, 1, 1, "/Users/me/Library/Caches/index.db", metrics.RegionFile},
		{2, 2, 3, "", metrics.RegionHeap},
		{11, 2, 3, "", metrics.RegionHeap},
		{30, 2, 3, "", metrics.RegionStack},
		{31, 3, 0, "", metrics.RegionGuard},
		{0, 3, 3, "", metrics.RegionGuard}, // empty: reserved, nothing mapped
		{32, 1, 5, "", metrics.RegionLibrary},
		{35, 1, 3, "", metrics.RegionLibrary},
		{88, 4, 3, "", metrics.RegionGraphic},
		{0, 4, 3, "", metrics.RegionShared},
		{240, 2, 3, "", metrics.RegionOther},
	} {
		if got := regionKind(c.tag, c.share, c.prot, c.path, exe); got != c.want {
			t.Errorf("tag %d share %d prot %d %q: %s, want %s", c.tag, c.share, c.prot, c.path, got, c.want)
		}
	}
	if protText(5) != "r-x" || protText(3) != "rw-" || protText(0) != "---" {
		t.Error("protText")
	}
}

func TestSocketText(t *testing.T) {
	for _, c := range []struct {
		addr string
		port int
		want string
	}{
		{"127.0.0.1", 5432, "127.0.0.1:5432"}, {"0.0.0.0", 53, "*:53"}, {"::", 0, ""}, {"fe80::1", 443, "[fe80::1]:443"}, {"", 0, ""},
	} {
		if got := hostPort(c.addr, c.port); got != c.want {
			t.Errorf("%q %d: %q, want %q", c.addr, c.port, got, c.want)
		}
	}
	if tcpState(1) != "listen" || tcpState(4) != "established" || tcpState(99) != "" {
		t.Error("tcpState")
	}
	if fileKind(5) != metrics.FileTCP || fileKind(9) != metrics.FileEvent || fileKind(42) != metrics.FileOther {
		t.Error("fileKind")
	}
	if threadState(1) != 'R' || threadState(3) != 'S' || threadState(9) != 0 {
		t.Error("threadState")
	}
}
