package metrics_test

import (
	"math"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestInspectThreadRates(t *testing.T) {
	f := metricstest.New()
	now := time.Unix(1000, 0)
	s, err := metrics.NewSamplerWithClock(f, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Inspect(42)
	if err != nil || first == nil {
		t.Fatalf("%v %v", first, err)
	}
	for _, th := range first.Threads {
		if th.CPU != 0 {
			t.Errorf("first read: thread %d at %.1f%%, want no rate yet", th.ID, th.CPU)
		}
	}
	now = now.Add(time.Second)
	in, _ := s.Inspect(42)
	// The fake's main thread runs 100 ms per read, worker 50 ms, the third none.
	if len(in.Threads) != 3 || in.Threads[0].ID != 101 || in.Threads[1].ID != 102 {
		t.Fatalf("threads not busiest first: %+v", in.Threads)
	}
	if got := in.Threads[0].CPU; math.Abs(got-10) > 1e-9 {
		t.Errorf("main thread %.2f%%, want 10%%", got)
	}
	if got := in.Threads[1].CPU; math.Abs(got-5) > 1e-9 {
		t.Errorf("worker %.2f%%, want 5%%", got)
	}
	if sh := in.Threads[0].Share; len(sh) != 2 || sh[0] != 0.75 {
		t.Errorf("share %v, want [0.75 0.25]", sh)
	}
	if ipc := in.Threads[0].IPC; ipc != 7000.0/4000 {
		t.Errorf("IPC %v", ipc)
	}
	if in.ClusterShare == nil || math.Abs(in.ClusterShare[0]-0.75) > 1e-9 {
		t.Errorf("process share %v", in.ClusterShare)
	}

	// A different process starts over: no rate on its first read.
	now = now.Add(time.Second)
	if other, _ := s.Inspect(43); other.Threads[0].CPU != 0 {
		t.Errorf("rate carried over to another process: %v", other.Threads[0].CPU)
	}

	m := in.Map
	if m == nil || m.Resident != 2<<20+40<<20+64<<10 || m.Regions[0].Kind != metrics.RegionHeap {
		t.Fatalf("map %+v", m)
	}
	if m.Kinds[0].Kind != metrics.RegionProgram || m.Kinds[len(m.Kinds)-1].Kind != metrics.RegionGuard {
		t.Errorf("kinds not in display order: %+v", m.Kinds)
	}
	if in.FileKinds[metrics.FileTCP] != 2 || len(in.Files) != 4 {
		t.Errorf("files %v", in.FileKinds)
	}

	denied, _ := s.Inspect(1)
	if denied.ThreadsErr == "" || denied.Map != nil || denied.Files != nil {
		t.Errorf("another user's process: %+v", denied)
	}
}
