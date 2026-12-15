//go:build darwin

package darwin

import (
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// The test process can always look inside itself, without root.
func TestInspectSelf(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	raw, err := New().InspectProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if raw.ThreadsErr != "" || len(raw.Threads) == 0 {
		t.Fatalf("threads: %q %+v", raw.ThreadsErr, raw.Threads)
	}
	var onCores int
	for _, th := range raw.Threads {
		if len(th.ByCluster) > 0 {
			onCores++
		}
	}
	if onCores == 0 {
		t.Log("the kernel gave no per-core-type counters (older macOS?)")
	}
	kinds := map[string]int{}
	for _, r := range raw.Regions {
		kinds[r.Kind]++
	}
	if raw.RegionsErr != "" || kinds[metrics.RegionProgram] == 0 || kinds[metrics.RegionStack] == 0 || kinds[metrics.RegionLibrary] == 0 {
		t.Errorf("regions: %q, by kind %v", raw.RegionsErr, kinds)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	found := false
	for _, f := range raw.Files {
		found = found || (f.Kind == metrics.FileTCP && f.State == "listen" && strings.HasSuffix(f.Local, ":"+strconv.Itoa(port)))
	}
	if raw.FilesErr != "" || !found {
		t.Errorf("files: %q, no listening socket on port %d among %+v", raw.FilesErr, port, raw.Files)
	}
}
