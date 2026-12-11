package platform

import (
	"syscall"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// BenchmarkLiveSample measures one full sample of the running system: every
// kernel read plus the sampler's math. It also reports pulse's estimated CPU
// overhead at the default 1 s refresh, from the CPU time (user + system) the
// samples consumed. Run with `make overhead`.
func BenchmarkLiveSample(b *testing.B) {
	src, err := NewSource()
	if err != nil {
		b.Skip(err)
	}
	s, err := metrics.NewSampler(src)
	if err != nil {
		b.Fatal(err)
	}
	cpu := func() time.Duration {
		var ru syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	procs := 0
	start := cpu()
	b.ResetTimer()
	for b.Loop() {
		snap, err := s.Sample()
		if err != nil {
			b.Fatal(err)
		}
		procs = len(snap.Processes)
	}
	b.StopTimer()
	perSample := (cpu() - start) / time.Duration(b.N)
	b.ReportMetric(float64(procs), "procs")
	b.ReportMetric(float64(perSample.Microseconds())/1e4, "%cpu@1s")
}
