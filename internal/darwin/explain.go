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
	case "gpu":
		return "no IOAccelerator publishes PerformanceStatistics", ""
	}
	return "", ""
}
