package metrics_test

import (
	"math"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

// gaugeSource adds a whole-system power gauge on top of the fake's counters,
// like the SMC reading on a Mac.
type gaugeSource struct{ *metricstest.Fake }

func (g gaugeSource) Power() (metrics.PowerRaw, bool) {
	p, _ := g.Fake.Power()
	for i := range p.Domains {
		p.Domains[i].Part = true
	}
	p.Domains = append([]metrics.PowerDomainRaw{{Name: "System", Watts: 12.5, Gauge: true}}, p.Domains...)
	return p, true
}

func sampleTwice(t *testing.T, src metrics.Source) *metrics.Snapshot {
	t.Helper()
	now := time.Unix(1_700_000_000, 0)
	s, err := metrics.NewSamplerWithClock(src, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	snap, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestPowerFromCounters(t *testing.T) {
	f := metricstest.New()
	f.PowerDomains = []string{"CPU", "GPU"} // 1 J and 2 J per read
	p := sampleTwice(t, f).Power
	if p == nil {
		t.Fatal("no power section")
	}
	// One read per sample, two seconds apart: 0.5 W and 1 W.
	cpu, _ := p.Watts("CPU")
	gpu, _ := p.Watts("GPU")
	if cpu != 0.5 || gpu != 1 || p.Total != 1.5 {
		t.Fatalf("cpu %v gpu %v total %v", cpu, gpu, p.Total)
	}
}

func TestPowerGaugeIsTotal(t *testing.T) {
	f := metricstest.New()
	f.PowerDomains = []string{"GPU"}
	p := sampleTwice(t, gaugeSource{f}).Power
	if sys, ok := p.Watts("System"); !ok || sys != 12.5 {
		t.Fatalf("system gauge: %v %v", sys, ok)
	}
	if math.Abs(p.Total-12.5) > 1e-9 {
		t.Fatalf("parts must not add to the total: %v", p.Total)
	}
}

func TestGPUAndAbsentSections(t *testing.T) {
	f := metricstest.New()
	snap := sampleTwice(t, f)
	if snap.Power != nil || snap.GPU != nil || snap.Limits != nil {
		t.Fatalf("unavailable sections must be nil: %+v %+v %+v", snap.Power, snap.GPU, snap.Limits)
	}
	f.GPUName = "Test GPU"
	if g := sampleTwice(t, f).GPU; g == nil || g.Util != 0.4 || g.Name != "Test GPU" {
		t.Fatalf("gpu: %+v", g)
	}
}
