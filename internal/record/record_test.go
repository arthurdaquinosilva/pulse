package record

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func sampler(t *testing.T) *metrics.Sampler {
	t.Helper()
	f := metricstest.NewContainer()
	f.PowerDomains, f.GPUName = []string{"Package"}, "GPU"
	now := time.Unix(1_700_000_000, 0)
	s, err := metrics.NewSamplerWithClock(f, func() time.Time { now = now.Add(time.Second); return now })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rec.pulse")
	s := sampler(t)
	w, err := Create(path, "vtest", s.Info())
	if err != nil {
		t.Fatal(err)
	}
	var want []*metrics.Snapshot
	for range 5 {
		snap, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, snap)
		if err := w.Write(snap); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if h := r.Header(); h.Pulse != "vtest" || !reflect.DeepEqual(h.System.Clusters, s.Info().Clusters) {
		t.Fatalf("header: %+v", h)
	}
	for i, ws := range want {
		got, err := r.Sample()
		if err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
		if !got.Time.Equal(ws.Time) {
			t.Fatalf("snapshot %d: time %v, want %v", i, got.Time, ws.Time)
		}
		got.Time = ws.Time // monotonic clock readings do not survive JSON
		for j := range got.Processes {
			got.Processes[j].Start = ws.Processes[j].Start
		}
		if !reflect.DeepEqual(got, ws) {
			t.Fatalf("snapshot %d differs after a round trip", i)
		}
	}
	if _, err := r.Sample(); err != io.EOF {
		t.Fatalf("after the last snapshot: %v, want EOF", err)
	}
}

// A recording whose writer was killed still plays back.
func TestTruncatedRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rec.pulse")
	s := sampler(t)
	w, err := Create(path, "vtest", s.Info())
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		snap, _ := s.Sample()
		if err := w.Write(snap); err != nil {
			t.Fatal(err)
		}
	}
	// No Close: the gzip trailer is missing, as if pulse were killed.
	w.f.Close()
	// Also chop off part of the last flushed block.
	fi, _ := os.Stat(path)
	if err := os.Truncate(path, fi.Size()-200); err != nil {
		t.Fatal(err)
	}

	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	n := 0
	for {
		_, err := r.Sample()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("after %d snapshots: %v", n, err)
		}
		n++
	}
	if n < 2 {
		t.Fatalf("only %d of 3 snapshots recovered", n)
	}
}

func TestOpenRejectsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.txt")
	os.WriteFile(plain, []byte("hello"), 0o644)
	if _, err := Open(plain); err == nil {
		t.Fatal("plain text accepted")
	}
	if _, err := Open(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file accepted")
	}
}

// Idle processes are stored as "same as before" markers, metadata only the
// first time; both must come back intact, and a recycled PID must not
// inherit its predecessor's command line.
func TestUnchangedProcessesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rec.pulse")
	start := time.Unix(1_700_000_000, 0).UTC()
	idle := metrics.Process{PID: 7, Name: "idle", Command: "/bin/idle --flag", User: "root", Start: start, State: 'S', Memory: 4096}
	busy := metrics.Process{PID: 8, Name: "busy", Command: "busy", User: "me", Start: start, State: 'R'}
	snaps := []*metrics.Snapshot{
		{Time: start, Processes: []metrics.Process{idle, busy}},
		{Time: start.Add(time.Second), Processes: []metrics.Process{idle, busy}},
		{Time: start.Add(2 * time.Second), Processes: []metrics.Process{idle, busy}},
	}
	snaps[1].Processes[1].CPU = 50
	// PID 8 exits and its number is reused by a different program.
	snaps[2].Processes[1] = metrics.Process{PID: 8, Name: "new", Command: "new --x", User: "me", Start: start.Add(2 * time.Second), State: 'R'}

	w, err := Create(path, "vtest", metrics.SystemInfo{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snaps {
		if err := w.Write(s); err != nil {
			t.Fatal(err)
		}
	}
	if snaps[1].Processes[0].Command != "/bin/idle --flag" {
		t.Fatal("Write modified its argument")
	}
	w.Close()

	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i, want := range snaps {
		got, err := r.Sample()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Processes, want.Processes) {
			t.Fatalf("snapshot %d:\n got %+v\nwant %+v", i, got.Processes, want.Processes)
		}
	}
}
