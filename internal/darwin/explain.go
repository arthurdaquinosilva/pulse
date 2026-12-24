//go:build darwin

package darwin

import (
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

var _ metrics.Explainer = (*Source)(nil)

// Explain implements metrics.Explainer.
func (s *Source) Explain(topic string) (why, fix string) {
	switch topic {
	case "restricted":
		return "only name, PID and owner (macOS hides other users' task details)", "run with sudo to see them in full"
	case "power":
		return "neither the SMC (key PSTR) nor IOReport's Energy Model returned a reading", ""
	case "power-domains": // asked only when no CPU domain was found
		return "IOReport publishes no CPU or Neural Engine energy on this Mac", ""
	case "process-network":
		return "the NetworkStatistics framework did not answer", ""
	case "gpu":
		return "no IOAccelerator publishes PerformanceStatistics", ""
	case "clocks":
		return "IOReport has no CPU Core Performance States, or no frequency table matched them (voltage-states*-sram in the power manager)", ""
	case "thermal":
		return "neither the SMC nor the thermal pressure notification answered", ""
	}
	return "", ""
}
