package metrics_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func benchSampler(b *testing.B, procs int, churn bool) {
	f := metricstest.New()
	f.Procs, f.Churn = procs, churn
	now := time.Unix(1_700_000_000, 0)
	s, err := metrics.NewSamplerWithClock(f, func() time.Time { return now })
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		now = now.Add(time.Second)
		if _, err := s.Sample(); err != nil {
			b.Fatal(err)
		}
	}
}

// The sampler's own cost, excluding the kernel reads (the fake source is
// nearly free): diffing counters and building the snapshot.
func BenchmarkSample800(b *testing.B)       { benchSampler(b, 800, false) }
func BenchmarkSample5000(b *testing.B)      { benchSampler(b, 5000, false) }
func BenchmarkSample5000Churn(b *testing.B) { benchSampler(b, 5000, true) }

// TestSoakNoGrowth samples thousands of times with processes constantly
// starting and exiting, and checks that the sampler's memory stays flat:
// per-process state must be dropped when a process goes away.
func TestSoakNoGrowth(t *testing.T) {
	if testing.Short() {
		t.Skip("soak test")
	}
	f := metricstest.New()
	f.Procs, f.Churn = 2000, true
	now := time.Unix(1_700_000_000, 0)
	s, err := metrics.NewSamplerWithClock(f, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	var snap *metrics.Snapshot
	run := func(n int) {
		for range n {
			now = now.Add(time.Second)
			if snap, err = s.Sample(); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(200)
	base := heap()
	run(3000)
	after := heap()
	runtime.KeepAlive(snap)
	// Allow 25% for allocator noise; a leak of even one small struct per
	// exited process would add ~400 entries per sample, 1.2M in total.
	if after > base+base/4 {
		t.Fatalf("heap grew from %d to %d KiB over 3000 samples", base>>10, after>>10)
	}
	t.Logf("heap %d KiB → %d KiB", base>>10, after>>10)
}
