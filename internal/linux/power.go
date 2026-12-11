package linux

import (
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// RAPL (Running Average Power Limit) is the energy-metering interface of
// Intel CPUs since Sandy Bridge and AMD CPUs since Zen. The kernel publishes
// it through the powercap framework:
//
//	/sys/class/powercap/intel-rapl:0/        a top-level zone: "package-0", "psys", "dram"
//	/sys/class/powercap/intel-rapl:0:0/      a sub-zone of it: "core", "uncore", "dram"
//	    name                 the domain
//	    energy_uj            cumulative energy in microjoules
//	    max_energy_range_uj  where energy_uj wraps back to zero
//
// Since 2020 (the "PLATYPUS" side channel, CVE-2020-8694) energy_uj is
// readable only by root on most distributions, so without sudo there is
// usually nothing to show.

type raplZone struct {
	dir   string
	name  string // display name
	part  bool   // included in another zone's energy
	max   uint64 // wrap point, µJ
	last  uint64 // last raw reading, µJ
	total uint64 // accumulated, µJ, never wraps
	seen  bool
}

// raplZones discovers the zones once; readings then go through raplRead.
func (s *Source) raplZones() []*raplZone {
	base := path.Join("sys", "class", "powercap")
	entries, err := os.ReadDir(s.path(base))
	if err != nil {
		return nil
	}
	var top, sub []*raplZone
	packages := 0
	hasPsys := false
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "intel-rapl:") {
			continue // also skips the "intel-rapl" control directory itself
		}
		dir := path.Join(base, n)
		raw := s.readTrim(dir, "name")
		if raw == "" {
			continue
		}
		z := &raplZone{dir: dir, max: atou(s.readTrim(dir, "max_energy_range_uj"))}
		isSub := strings.Count(n, ":") == 2
		switch {
		case strings.HasPrefix(raw, "package-"):
			z.name = "Package"
			packages++
		case raw == "psys":
			z.name, hasPsys = "Platform", true
		case raw == "dram":
			z.name = "DRAM" // DRAM energy is metered apart from the package
		case raw == "core":
			z.name, z.part = "Cores", true
		case raw == "uncore":
			z.name, z.part = "Graphics", true // the integrated GPU
		default:
			z.name, z.part = raw, isSub
		}
		if isSub {
			sub = append(sub, z)
		} else {
			top = append(top, z)
		}
	}
	// psys covers the whole SoC, packages included.
	for _, z := range top {
		if hasPsys && z.name == "Package" {
			z.part = true
		}
	}
	zones := append(top, sub...)
	if packages > 1 {
		i := 0
		for _, z := range zones {
			if z.name == "Package" {
				z.name = "Package " + strconv.Itoa(i)
				i++
			}
		}
	}
	sort.SliceStable(zones, func(i, j int) bool { return !zones[i].part && zones[j].part })
	return zones
}

// Power implements metrics.PowerReader.
func (s *Source) Power() (metrics.PowerRaw, bool) {
	if !s.raplProbed {
		s.rapl = s.raplZones()
		s.raplProbed = true
	}
	var out metrics.PowerRaw
	for _, z := range s.rapl {
		v, err := strconv.ParseUint(s.readTrim(z.dir, "energy_uj"), 10, 64)
		if err != nil {
			continue // usually EACCES: not root
		}
		if z.seen {
			if v >= z.last {
				z.total += v - z.last
			} else if z.max > z.last {
				z.total += z.max - z.last + v // the counter wrapped
			}
		}
		z.last, z.seen = v, true
		out.Domains = append(out.Domains, metrics.PowerDomainRaw{Name: z.name, NJ: z.total * 1000, Part: z.part})
	}
	return out, len(out.Domains) > 0
}

// GPU implements metrics.GPUReader for AMD GPUs, whose amdgpu driver
// publishes a busy percentage in sysfs. Intel's i915 and NVIDIA's driver do
// not have an equivalent file (they need perf events or NVML).
func (s *Source) GPU() (metrics.GPURaw, bool) {
	base := path.Join("sys", "class", "drm")
	entries, err := os.ReadDir(s.path(base))
	if err != nil {
		return metrics.GPURaw{}, false
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "card") || strings.Contains(n, "-") {
			continue // connectors look like card0-DP-1
		}
		dev := path.Join(base, n, "device")
		busy := s.readTrim(dev, "gpu_busy_percent")
		if busy == "" {
			continue
		}
		g := metrics.GPURaw{Name: s.readTrim(dev, "product_name"), Util: float64(atou(busy)) / 100}
		if g.Name == "" {
			g.Name = "AMD GPU"
		}
		g.MemUsed = atou(s.readTrim(dev, "mem_info_vram_used"))
		return g, true
	}
	return metrics.GPURaw{}, false
}
