package linux

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

var _ metrics.Explainer = (*Source)(nil)

// Explain implements metrics.Explainer: it looks at the files a missing
// metric would come from and says what is wrong with them.
func (s *Source) Explain(topic string) (why, fix string) {
	switch topic {
	case "pressure":
		if !s.exists("proc", "pressure", "memory") {
			return "/proc/pressure/memory is missing: the kernel was built without PSI (CONFIG_PSI) or booted with psi=0",
				"boot with psi=1 on the kernel command line"
		}
		return "/proc/pressure/memory could not be parsed", ""
	case "restricted":
		return "no disk I/O or executable path (protected like ptrace)", "run with sudo to see them in full"
	case "process-network":
		return "Linux attributes traffic to processes only through eBPF", ""
	case "power":
		return s.explainRAPL()
	case "gpu":
		return s.explainGPU(), ""
	case "clocks":
		if !s.exists(s.cpuDir(0, "cpufreq")...) {
			return "no cpufreq for the CPUs: virtual machines and some kernels do not expose clock speeds", ""
		}
		return "cpufreq is present but publishes no current speed", ""
	case "clock-steps":
		return "cpufreq has no stats/time_in_state (kernel built without CONFIG_CPU_FREQ_STAT): only the current speed is known", ""
	case "thermal":
		return "no hwmon temperatures, thermal zones, fans or throttle counters (common in virtual machines and containers)", ""
	case "limits":
		cg := strings.TrimSpace(s.read("proc", "self", "cgroup"))
		if cg == "" {
			return "no /proc/self/cgroup", ""
		}
		return "pulse's cgroup sets no memory or CPU limit, and every CPU is allowed", ""
	}
	return "", ""
}

func (s *Source) explainRAPL() (string, string) {
	base := path.Join("sys", "class", "powercap")
	entries, err := os.ReadDir(s.path(base))
	if err != nil {
		return "no /sys/class/powercap: this CPU or VM exposes no RAPL energy counters", ""
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "intel-rapl:") {
			continue
		}
		_, err := os.ReadFile(s.path(base, n, "energy_uj"))
		switch {
		case err == nil:
			return "RAPL counters are readable but returned no domains", ""
		case errors.Is(err, fs.ErrPermission):
			return "RAPL counters are readable only by root (since CVE-2020-8694)", "run with sudo to see CPU package power"
		}
	}
	return "no RAPL zones in /sys/class/powercap: an ARM CPU, or a VM that hides them", ""
}

func (s *Source) explainGPU() string {
	base := path.Join("sys", "class", "drm")
	entries, err := os.ReadDir(s.path(base))
	if err != nil {
		return "no /sys/class/drm: no GPU driver loaded"
	}
	var found []string
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "card") || strings.Contains(n, "-") {
			continue
		}
		drv := "unknown driver"
		if target, err := os.Readlink(s.path(base, n, "device", "driver")); err == nil {
			drv = filepath.Base(target)
		}
		found = append(found, n+" ("+drv+")")
	}
	if len(found) == 0 {
		return "no GPU in /sys/class/drm"
	}
	sort.Strings(found)
	return "found " + strings.Join(found, ", ") + "; pulse reads GPU load only from the amdgpu driver"
}
