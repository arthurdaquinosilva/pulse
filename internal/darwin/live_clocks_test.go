//go:build darwin

package darwin

import (
	"os"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// PULSE_REAL=1 go test ./internal/darwin -run TestLiveClocks -v
func TestLiveClocks(t *testing.T) {
	if os.Getenv("PULSE_REAL") == "" {
		t.Skip("set PULSE_REAL=1 to read this Mac's clocks and sensors")
	}
	s, err := metrics.NewSampler(New())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	snap, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Clocks == nil {
		t.Fatal("no clocks")
	}
	for i, c := range snap.Clocks.CPUs {
		t.Logf("cpu %2d %6.0f / %4.0f MHz", i, c.MHz, c.MaxMHz)
	}
	for _, c := range snap.Clocks.Clusters {
		t.Logf("%-12s %6.0f MHz (%4.0f–%4.0f), %d steps", c.Name, c.MHz, c.MinMHz, c.MaxMHz, len(c.Steps))
		if c.MaxMHz == 0 {
			t.Errorf("%s: no frequency table", c.Name)
		}
	}
	th := snap.Thermal
	if th == nil {
		t.Fatal("no thermal")
	}
	t.Logf("pressure %q, %d sensors, fans %+v", th.Pressure, len(th.Sensors), th.Fans)
	for _, g := range th.Groups {
		t.Logf("%-8s max %5.1f mean %5.1f (%d)", g.Name, g.Max, g.Mean, g.Sensors)
	}
}
