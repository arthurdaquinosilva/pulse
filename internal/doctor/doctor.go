// Package doctor checks which of pulse's data sources work on this machine,
// and explains the ones that don't. It backs `pulse doctor`, whose output is
// meant to be pasted into bug reports.
package doctor

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
)

// Status grades one check.
type Status int

const (
	OK          Status = iota // working
	Partial                   // working, with something missing
	Unavailable               // not available on this machine
	NotRelevant               // does not apply (e.g. not in a container)
)

func (s Status) symbol() string {
	return [...]string{"✓", "!", "✗", "–"}[s]
}

// Check is one line of the report.
type Check struct {
	Area   string
	Status Status
	Detail string
	Fix    string
}

// Report is the outcome of Run.
type Report struct {
	Version string
	Info    metrics.SystemInfo
	Checks  []Check
	Sample  time.Duration // time one sample took
	Procs   int
}

// Run takes two samples, gap apart, from src and grades what they contain.
func Run(src metrics.Source, version string, gap time.Duration) (*Report, error) {
	s, err := metrics.NewSampler(src)
	if err != nil {
		return nil, err
	}
	time.Sleep(gap)
	start := time.Now()
	snap, err := s.Sample()
	if err != nil {
		return nil, fmt.Errorf("sampling failed: %w", err)
	}
	r := &Report{Version: version, Info: s.Info(), Sample: time.Since(start), Procs: len(snap.Processes)}
	ex, _ := src.(metrics.Explainer)
	explain := func(topic string) (string, string) {
		if ex == nil {
			return "", ""
		}
		return ex.Explain(topic)
	}
	r.Checks = checks(r.Info, snap, explain)
	return r, nil
}

func checks(info metrics.SystemInfo, snap *metrics.Snapshot, explain func(string) (string, string)) []Check {
	var out []Check
	add := func(area string, st Status, detail, fix string) {
		out = append(out, Check{area, st, detail, fix})
	}
	linux := info.OS == "linux"

	// CPU
	var names []string
	for _, c := range info.Clusters {
		names = append(names, c.Name)
	}
	cpu := fmt.Sprintf("%d logical CPUs", info.LogicalCPUs)
	if len(names) > 1 {
		cpu += fmt.Sprintf(" in %d core types (%s)", len(names), strings.Join(names, ", "))
	}
	if len(snap.CPU.Cores) == info.LogicalCPUs && info.LogicalCPUs > 0 {
		add("CPU", OK, cpu, "")
	} else {
		add("CPU", Partial, fmt.Sprintf("%s, but per-core load for %d", cpu, len(snap.CPU.Cores)), "")
	}

	// Memory
	m := snap.Memory
	if m.Total == 0 {
		add("Memory", Unavailable, "no memory statistics", "")
	} else {
		add("Memory", OK, fmt.Sprintf("%s, %s used", format.Bytes(m.Total), format.Bytes(m.Used)), "")
	}
	if m.Pressure == metrics.PressureUnknown {
		why, fix := explain("pressure")
		add("Memory pressure", Unavailable, or(why, "the kernel reports no memory pressure"), fix)
	} else {
		add("Memory pressure", OK, m.Pressure.String(), "")
	}

	// Processes
	t := snap.Tasks
	detail := fmt.Sprintf("%d processes, %d threads", t.Processes, t.Threads)
	switch {
	case t.Processes == 0:
		add("Processes", Unavailable, "no processes listed", "")
	case t.Restricted > 0 && !info.IsRoot:
		why, fix := explain("restricted")
		add("Processes", Partial, fmt.Sprintf("%s; %d belong to other users and show %s",
			detail, t.Restricted, or(why, "limited details")), or(fix, "run with sudo to see them in full"))
	default:
		add("Processes", OK, detail, "")
	}
	var perProc []string
	if info.Caps.ProcCounters {
		perProc = append(perProc, "IPC")
	}
	if info.Caps.ProcEnergy {
		perProc = append(perProc, "power")
	}
	if info.Caps.ProcSyscalls {
		perProc = append(perProc, "system calls")
	}
	if len(perProc) > 0 {
		add("Per-process counters", OK, strings.Join(perProc, ", "), "")
	} else {
		add("Per-process counters", Unavailable, "pulse does not read IPC or power per process on "+info.KernelName+" yet", "")
	}

	// Network and disk
	var ifs []string
	for _, i := range snap.Network.Interfaces {
		ifs = append(ifs, i.Name)
	}
	if len(ifs) == 0 {
		add("Network", Unavailable, "no physical network interface is up", "")
	} else {
		add("Network", OK, fmt.Sprintf("%s: %s", plural(len(ifs), "interface"), strings.Join(ifs, ", ")), "")
	}
	if info.Caps.ProcNetwork {
		add("Traffic per process", OK, "bytes in and out, loopback excluded", "")
	} else {
		why, fix := explain("process-network")
		add("Traffic per process", Unavailable, or(why, "not reported by this system"), fix)
	}
	d := snap.Disk
	switch {
	case len(d.Volumes) == 0 && d.ReadTotal == 0 && d.WriteTotal == 0:
		add("Disk", Unavailable, "no disks or volumes found", "")
	case d.ReadTotal == 0 && d.WriteTotal == 0:
		add("Disk", Partial, plural(len(d.Volumes), "volume")+", but no disk I/O counters (common in containers)", "")
	default:
		add("Disk", OK, "I/O counters and "+plural(len(d.Volumes), "volume"), "")
	}

	// Power
	if p := snap.Power; p == nil {
		why, fix := explain("power")
		add("Power", Unavailable, or(why, "no hardware power readings"), fix)
	} else {
		var doms []string
		hasCPU := false
		for _, dom := range p.Domains {
			doms = append(doms, dom.Name)
			hasCPU = hasCPU || dom.Name == "CPU" || strings.HasPrefix(dom.Name, "Package")
		}
		sort.Strings(doms)
		detail := fmt.Sprintf("%.1f W; domains: %s", p.Total, strings.Join(doms, ", "))
		if why, fix := explain("power-domains"); !hasCPU && why != "" {
			add("Power", Partial, detail+"; "+why, fix)
		} else {
			add("Power", OK, detail, "")
		}
	}

	// GPU
	if g := snap.GPU; g == nil {
		why, fix := explain("gpu")
		add("GPU", Unavailable, or(why, "no GPU statistics"), fix)
	} else {
		add("GPU", OK, fmt.Sprintf("%s, %.0f%% busy", g.Name, g.Util*100), "")
	}

	// Clocks
	if c := snap.Clocks; c == nil {
		why, fix := explain("clocks")
		add("Clock speeds", Unavailable, or(why, "no clock speed readings"), fix)
	} else {
		var parts []string
		steps := false
		for _, cl := range c.Clusters {
			if cl.MaxMHz > 0 {
				parts = append(parts, fmt.Sprintf("%s up to %.0f MHz", cl.Name, cl.MaxMHz))
			}
			steps = steps || len(cl.Steps) > 0
		}
		detail := strings.Join(parts, ", ")
		if detail == "" {
			detail = "current speeds only"
		}
		if why, fix := explain("clock-steps"); !steps && why != "" {
			add("Clock speeds", Partial, detail+"; "+why, fix)
		} else {
			add("Clock speeds", OK, detail, "")
		}
	}

	// Heat
	if t := snap.Thermal; t == nil {
		why, fix := explain("thermal")
		add("Heat", Unavailable, or(why, "no temperature, fan or thermal pressure readings"), fix)
	} else {
		var parts []string
		if t.Pressure != "" {
			parts = append(parts, "pressure "+t.Pressure)
		}
		for _, g := range t.Groups {
			parts = append(parts, fmt.Sprintf("%s %.0f °C (%s)", g.Name, g.Max, plural(g.Sensors, "sensor")))
		}
		if len(t.Fans) > 0 {
			parts = append(parts, plural(len(t.Fans), "fan"))
		}
		add("Heat", OK, strings.Join(parts, ", "), "")
	}

	// Containers
	if linux {
		if l := snap.Limits; l == nil {
			why, _ := explain("limits")
			add("Container limits", NotRelevant, or(why, "no cgroup limits apply to pulse"), "")
		} else {
			var caps []string
			if l.MemLimit > 0 {
				caps = append(caps, format.Bytes(l.MemLimit))
			}
			if l.CPULimit > 0 {
				caps = append(caps, fmt.Sprintf("%.4g CPUs", l.CPULimit))
			}
			if l.AllowedCPUs > 0 {
				caps = append(caps, fmt.Sprintf("%d allowed CPUs", l.AllowedCPUs))
			}
			add("Container limits", OK, fmt.Sprintf("%s %s: %s", l.Source, l.Path, strings.Join(caps, ", ")), "")
		}
	}
	return out
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Print writes the report for a terminal or a bug report.
func (r *Report) Print(w io.Writer) {
	i := r.Info
	who := "not root"
	if i.IsRoot {
		who = "root"
	}
	hw := strings.Trim(strings.Join([]string{i.Model, i.Chip}, ", "), ", ")
	fmt.Fprintf(w, "pulse %s on %s %s, kernel %s, %s (%s), %s\n\n", r.Version, i.OSName, i.OSVersion, i.KernelRelease, i.Arch, hw, who)
	width := 0
	for _, c := range r.Checks {
		width = max(width, len(c.Area))
	}
	for _, c := range r.Checks {
		fmt.Fprintf(w, "  %s %-*s  %s\n", c.Status.symbol(), width, c.Area, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(w, "    %-*s  → %s\n", width, "", c.Fix)
		}
	}
	fmt.Fprintf(w, "\nOne sample of %d processes took %s.\n", r.Procs, r.Sample.Round(10*time.Microsecond))
	fmt.Fprintf(w, "✓ working  ! partial  ✗ unavailable  – does not apply\n")
}
