//go:build linux

package linux

import (
	"os"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// The test process can always look inside itself.
func TestInspectSelf(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "open")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := New().InspectProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if raw.ThreadsErr != "" || len(raw.Threads) == 0 || raw.Threads[0].LastCPU < 0 {
		t.Errorf("threads: %q %+v", raw.ThreadsErr, raw.Threads)
	}
	kinds := map[string]uint64{}
	for _, r := range raw.Regions {
		kinds[r.Kind] += r.Resident
	}
	if raw.RegionsErr != "" || kinds[metrics.RegionProgram] == 0 || kinds[metrics.RegionStack] == 0 {
		t.Errorf("regions: %q, resident by kind %v", raw.RegionsErr, kinds)
	}
	found := false
	for _, of := range raw.Files {
		found = found || (of.Kind == metrics.FileRegular && of.Path == f.Name())
	}
	if raw.FilesErr != "" || !found {
		t.Errorf("files: %q, %s not among %+v", raw.FilesErr, f.Name(), raw.Files)
	}
}
