package metrics_test

import (
	"math"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestClocksFromResidency(t *testing.T) {
	f := metricstest.New()
	f.StepsMHz = []float64{1000, 2000, 4000}
	c := sampleTwice(t, f).Clocks
	if c == nil || len(c.CPUs) != 12 || len(c.Clusters) != 3 {
		t.Fatalf("clocks: %+v", c)
	}
	// 1 tick at 1000 MHz and 3 at 4000: an average of 3250 MHz.
	if c.CPUs[0].MHz != 3250 || c.CPUs[0].MaxMHz != 4000 {
		t.Fatalf("cpu 0: %+v", c.CPUs[0])
	}
	e := c.Clusters[2]
	if e.Name != "Efficiency" || e.MHz != 3250 || e.MinMHz != 1000 || len(e.Steps) != 3 {
		t.Fatalf("efficiency cluster: %+v", e)
	}
	if e.Steps[0].Share != 0.25 || e.Steps[1].Share != 0 || e.Steps[2].Share != 0.75 {
		t.Fatalf("steps: %+v", e.Steps)
	}
	if math.Abs(e.Fraction()-3250.0/4000) > 1e-9 {
		t.Fatalf("fraction %v", e.Fraction())
	}
}

// A core that never ran in the interval has no speed, not a stale one.
func TestClocksIdleCore(t *testing.T) {
	f := metricstest.New()
	f.StepsMHz = []float64{1000, 2000}
	s := &idleClocks{f}
	c := sampleTwice(t, s).Clocks
	if c.CPUs[0].MHz != 0 || c.CPUs[1].MHz != 1750 {
		t.Fatalf("cpu 0 %v, cpu 1 %v", c.CPUs[0].MHz, c.CPUs[1].MHz)
	}
}

type idleClocks struct{ *metricstest.Fake }

func (s *idleClocks) Clocks() (metrics.ClocksRaw, bool) {
	c, ok := s.Fake.Clocks()
	c.CPUs[0].Ticks = []uint64{5, 5} // frozen
	return c, ok
}

// Sources with only the current speed (Linux scaling_cur_freq) pass it on.
func TestClocksGauge(t *testing.T) {
	f := metricstest.New()
	c := sampleTwice(t, gaugeClocks{f}).Clocks
	if c.CPUs[3].MHz != 2400 || c.Clusters[2].MHz != 2400 || c.Clusters[2].MaxMHz != 3600 || c.Clusters[2].Steps != nil {
		t.Fatalf("gauge: %+v %+v", c.CPUs[3], c.Clusters[2])
	}
}

type gaugeClocks struct{ *metricstest.Fake }

func (g gaugeClocks) Clocks() (metrics.ClocksRaw, bool) {
	var c metrics.ClocksRaw
	for range 12 {
		c.CPUs = append(c.CPUs, metrics.CPUClockRaw{MHz: 2400, MaxMHz: 3600})
	}
	return c, true
}

func TestThermalGroups(t *testing.T) {
	f := metricstest.New()
	f.ThermalPressure = metrics.PressureModerate
	f.Sensors = []metrics.Sensor{
		{Name: "b", Group: metrics.GroupBoard, Celsius: 40},
		{Name: "g", Group: metrics.GroupGPU, Celsius: 60},
		{Name: "p1", Group: metrics.GroupCPU, Celsius: 70},
		{Name: "p2", Group: metrics.GroupCPU, Celsius: 90},
	}
	th := sampleTwice(t, f).Thermal
	if th == nil || th.Pressure != "moderate" || len(th.Fans) != 1 {
		t.Fatalf("thermal: %+v", th)
	}
	if len(th.Groups) != 3 || th.Groups[0].Name != "CPU" || th.Groups[1].Name != "GPU" || th.Groups[2].Name != "Board" {
		t.Fatalf("groups out of order: %+v", th.Groups)
	}
	if cpu := th.Groups[0]; cpu.Max != 90 || cpu.Mean != 80 || cpu.Sensors != 2 {
		t.Fatalf("cpu group: %+v", cpu)
	}
	if h, ok := th.Hottest(); !ok || h.Name != "CPU" {
		t.Fatalf("hottest: %+v", h)
	}
	if fr := th.Fans[0].Fraction(); fr != 0.25 {
		t.Fatalf("fan fraction %v", fr)
	}
}
