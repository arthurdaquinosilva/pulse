// Package insight turns a snapshot into a few plain sentences about what
// the machine is doing and whether anything needs attention: the
// "What's happening" card. It has no UI code; the sentences are plain text.
//
// Each rule looks at one thing a person would check by hand (memory
// pressure, a busy CPU, heat, a full disk...) and says what it sees, who is
// responsible, and links the Learn topic that explains it. Rules are
// conservative: they speak up only past thresholds where a careful human
// would, and they name the measurement they rely on.
package insight

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Level is how much an insight matters.
type Level int

const (
	Calm  Level = iota // nothing to report: the summary line
	Info               // worth knowing, nothing wrong
	Warn               // something is limiting the machine
	Alert              // act soon
)

// Insight is one observation.
type Insight struct {
	Level Level
	Key   string // the rule that made it, stable across samples
	Text  string
	Topic Topic // the Learn topic that explains it, or ""
}

// Topic names a Learn topic. The UI maps each to a topic's title, and a
// test checks every one exists.
type Topic string

const (
	TopicMemoryPressure Topic = "memory-pressure"
	TopicSwap           Topic = "swap"
	TopicCPU            Topic = "cpu"
	TopicClusters       Topic = "clusters"
	TopicClocks         Topic = "clocks"
	TopicThermal        Topic = "thermal"
	TopicDisk           Topic = "disk-space"
	TopicLimits         Topic = "limits"
	TopicLoad           Topic = "load"
	TopicGPU            Topic = "gpu"
)

// Topics lists every topic an insight can link.
var Topics = []Topic{TopicMemoryPressure, TopicSwap, TopicCPU, TopicClusters, TopicClocks, TopicThermal,
	TopicDisk, TopicLimits, TopicLoad, TopicGPU}

// Analyze returns what is true of this one snapshot, most important first,
// or a single Calm summary when nothing needs saying.
func Analyze(info metrics.SystemInfo, s *metrics.Snapshot) []Insight {
	if s == nil {
		return nil
	}
	a := analysis{info: info, s: s}
	a.memory()
	a.cpu()
	a.clusters()
	a.thermal()
	a.disk()
	a.limits()
	a.gpu()
	sort.SliceStable(a.out, func(i, j int) bool { return a.out[i].Level > a.out[j].Level })
	if len(a.out) == 0 {
		return []Insight{a.calm()}
	}
	return a.out
}

type analysis struct {
	info metrics.SystemInfo
	s    *metrics.Snapshot
	out  []Insight
}

func (a *analysis) add(l Level, key string, t Topic, format string, args ...any) {
	a.out = append(a.out, Insight{Level: l, Key: key, Topic: t, Text: fmt.Sprintf(format, args...)})
}

// top returns the process using the most of something.
func (a *analysis) top(by func(metrics.Process) float64) (metrics.Process, bool) {
	var best metrics.Process
	found := false
	for _, p := range a.s.Processes {
		if by(p) > 0 && (!found || by(p) > by(best)) {
			best, found = p, true
		}
	}
	return best, found
}

func (a *analysis) busy() float64 { return 1 - a.s.CPU.Total.Idle }

func (a *analysis) memory() {
	m := a.s.Memory
	swapBps := (m.SwapinsPS + m.SwapoutsPS) * float64(m.PageSize)
	largest := ""
	if p, ok := a.top(func(p metrics.Process) float64 { return float64(p.Memory) }); ok {
		largest = fmt.Sprintf(" The largest process is %s, at %s.", Name(p), bytes(p.Memory))
	}
	if m.Pressure >= metrics.PressureWarning {
		l := Warn
		if m.Pressure == metrics.PressureCritical {
			l = Alert
		}
		detail := ""
		if m.Compressed > 0 {
			detail = fmt.Sprintf(" %s of RAM holds compressed pages", bytes(m.Compressed))
			if swapBps >= 1<<20 {
				detail += fmt.Sprintf(" and %s is moving to and from swap", rate(swapBps))
			}
			detail += "."
		}
		a.add(l, "memory-pressure", TopicMemoryPressure, "Memory is tight: the kernel reports %s pressure.%s%s",
			strings.ToLower(m.Pressure.String()), detail, largest)
		return
	}
	if swapBps >= 1<<20 {
		a.add(Warn, "swap", TopicSwap, "Swapping %s: memory pages are being written to the SSD and read back, which is far slower than RAM.%s",
			rate(swapBps), largest)
	}
}

func (a *analysis) cpu() {
	busy := a.busy()
	p, ok := a.top(func(p metrics.Process) float64 { return p.CPU })
	who := ""
	if ok && p.CPU >= 50 {
		who = " " + capFirst(fmt.Sprintf("%s is using %s.", Name(p), cores(p.CPU)))
	}
	switch {
	case busy >= 0.85:
		a.add(Warn, "cpu-busy", TopicCPU, "The CPU is %s busy.%s", pct(busy*100), who)
	case ok && p.CPU >= 150:
		a.add(Info, "cpu-top", TopicCPU, "%s", capFirst(fmt.Sprintf("%s is using %s; the CPU as a whole is %s busy.", Name(p), cores(p.CPU), pct(busy*100))))
	}
	if a.info.OS == "linux" {
		n := float64(a.info.LogicalCPUs)
		if l := a.s.Load[0]; n > 0 && l >= 2*n {
			a.add(Warn, "load", TopicLoad, "The load average is %.1f on %d CPUs: about %.0f tasks are waiting for a CPU or for the disk.", l, a.info.LogicalCPUs, l-n)
		}
	}
}

// clusters notices work stuck on slow cores, and cores held below speed.
func (a *analysis) clusters() {
	cl := a.info.Clusters
	loads := a.s.CPU.Clusters
	if len(cl) < 2 || len(loads) != len(cl) {
		return
	}
	eff, fastBusy := -1, 0.0
	for i, c := range cl {
		if strings.EqualFold(c.Name, "Efficiency") {
			eff = i
		} else {
			fastBusy = max(fastBusy, 1-loads[i].Idle)
		}
	}
	if eff >= 0 && 1-loads[eff].Idle >= 0.8 && fastBusy < 0.3 {
		a.add(Info, "efficiency-full", TopicClusters, "The efficiency cores are %s busy while the faster cores are mostly idle: the scheduler keeps background work (low QoS) on efficiency cores to save power, so it runs slower.",
			pct((1-loads[eff].Idle)*100))
	}
	if c := a.s.Clocks; c != nil && len(c.Clusters) == len(cl) {
		for i, cc := range c.Clusters {
			if len(cc.Steps) == 0 || cc.MHz == 0 || 1-loads[i].Idle < 0.6 || cc.Fraction() >= 0.6 {
				continue
			}
			a.add(Info, "clock-held-"+cc.Name, TopicClocks, "The %s cores are %s busy but averaging %.0f of %.0f MHz: the system is holding their clock down, to save power or shed heat.",
				strings.ToLower(cc.Name), pct((1-loads[i].Idle)*100), cc.MHz, cc.MaxMHz)
		}
	}
}

func (a *analysis) thermal() {
	t := a.s.Thermal
	if t == nil {
		return
	}
	cpu, hasCPU := t.Group(metrics.GroupCPU)
	fan := ""
	if len(t.Fans) > 0 {
		f := t.Fans[0]
		fan = fmt.Sprintf(", fan at %.0f rpm", f.RPM)
		if fr := f.Fraction(); fr >= 0 {
			fan = fmt.Sprintf(", fan at %.0f rpm (%s of its range)", f.RPM, pct(fr*100))
		}
	}
	heat := ""
	if hasCPU {
		heat = fmt.Sprintf(" CPU sensors peak at %.0f °C%s.", cpu.Max, fan)
	}
	switch t.Pressure {
	case metrics.PressureModerate:
		a.add(Warn, "thermal-pressure", TopicThermal, "Thermal pressure is moderate: the system has started limiting performance to stay cool.%s", heat)
	case metrics.PressureHeavy, metrics.PressureTrapping, metrics.PressureSleeping:
		a.add(Alert, "thermal-pressure", TopicThermal, "Thermal pressure is %s: the system is slowing the chip hard to cool it down.%s", t.Pressure, heat)
		if p, ok := a.findProc("kernel_task"); ok && a.info.OS == "darwin" && p.CPU >= 100 {
			a.add(Info, "kernel-task", TopicThermal, "kernel_task is using %s: when a Mac runs hot, macOS keeps cores busy on purpose so apps cannot use them, which is how it shows up.", cores(p.CPU))
		}
	default:
		if t.ThrottlesPerS != nil && *t.ThrottlesPerS > 0 {
			a.add(Warn, "throttling", TopicThermal, "The CPU throttled itself %.1f times a second for heat.%s", *t.ThrottlesPerS, heat)
		} else if hasCPU && cpu.Max >= 95 {
			verdict := "the kernel reports no throttling"
			if t.Pressure == metrics.PressureNominal {
				verdict = "the system reports no thermal pressure, so it is not slowing down yet"
			}
			a.add(Info, "hot", TopicThermal, "The CPU is running hot (%.0f °C at its hottest sensor%s), but %s.", cpu.Max, fan, verdict)
		}
	}
}

func (a *analysis) findProc(name string) (metrics.Process, bool) {
	for _, p := range a.s.Processes {
		if p.Name == name {
			return p, true
		}
	}
	return metrics.Process{}, false
}

func (a *analysis) disk() {
	for _, v := range a.s.Disk.Volumes {
		if v.Total < 1<<30 || v.Used+v.Avail == 0 {
			continue
		}
		used := float64(v.Used) / float64(v.Used+v.Avail)
		switch {
		case used >= 0.97:
			a.add(Alert, "disk-"+v.Mount, TopicDisk, "%s is %s full, with %s left: programs fail when they cannot write.", Clean(v.Mount), pct(used*100), bytes(v.Avail))
		case used >= 0.9:
			a.add(Warn, "disk-"+v.Mount, TopicDisk, "%s is %s full, with %s left.", Clean(v.Mount), pct(used*100), bytes(v.Avail))
		}
	}
}

func (a *analysis) limits() {
	l := a.s.Limits
	if l == nil {
		return
	}
	if l.MemLimit > 0 {
		if r := float64(l.MemUsed) / float64(l.MemLimit); r >= 0.9 {
			a.add(Warn, "limit-memory", TopicLimits, "This container uses %s of its %s memory limit: at 100%% the kernel's OOM killer ends a process.",
				pct(r*100), bytes(l.MemLimit))
		}
	}
	if l.CPULimit > 0 && l.ThrottledPct >= 25 {
		a.add(Warn, "limit-cpu", TopicLimits, "This container hit its CPU quota in %s of scheduling periods: it is held to %.1f cores.",
			pct(l.ThrottledPct), l.CPULimit)
	}
}

func (a *analysis) gpu() {
	if g := a.s.GPU; g != nil && g.Util >= 0.8 {
		a.add(Info, "gpu-busy", TopicGPU, "The GPU is %s busy.", pct(g.Util*100))
	}
}

// calm sums up a quiet machine in one line.
func (a *analysis) calm() Insight {
	parts := []string{"CPU " + pct(a.busy()*100) + " busy"}
	if p := a.s.Memory.Pressure; p != metrics.PressureUnknown {
		parts = append(parts, "memory pressure "+strings.ToLower(p.String()))
	}
	if t := a.s.Thermal; t != nil {
		if g, ok := t.Group(metrics.GroupCPU); ok {
			parts = append(parts, fmt.Sprintf("CPU at %.0f °C", g.Max))
		}
	}
	return Insight{Level: Calm, Key: "calm", Text: "All calm: " + strings.Join(parts, ", ") + "."}
}

func cores(cpu float64) string {
	if cpu < 100 {
		return pct(cpu) + " of a core"
	}
	return fmt.Sprintf("%.1f cores", cpu/100)
}

// Name is how a process is named in a sentence: its name, with a short
// explanation for system processes whose names say little.
func Name(p metrics.Process) string {
	n := Clean(p.Name)
	switch {
	case strings.Contains(n, "Virtualization.VirtualMachine"):
		return "a virtual machine (Apple's Virtualization framework: Docker Desktop, colima or UTM)"
	case strings.HasPrefix(n, "qemu-system"):
		return "a virtual machine (" + n + ")"
	case n == "WindowServer":
		return "WindowServer (it draws the screen)"
	case n == "mds_stores" || n == "mds" || n == "mdworker" || n == "mdworker_shared":
		return "Spotlight indexing (" + n + ")"
	case n == "backupd":
		return "Time Machine (backupd)"
	case n == "kswapd0":
		return "kswapd0 (the kernel reclaiming memory)"
	}
	return n
}

// capFirst capitalises a sentence that starts with one of Name's
// descriptions ("a virtual machine ..."). Process names keep their case:
// "swift-frontend" is the program's name, not a word.
func capFirst(s string) string {
	if strings.HasPrefix(s, "a ") {
		return "A " + s[2:]
	}
	return s
}

// Clean removes control characters from text that came from the system.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}

// Numbers in sentences are rounder than in tables.

func pct(p float64) string { return fmt.Sprintf("%.0f%%", p) }

func bytes(b uint64) string { return bytesF(float64(b)) }

func rate(bps float64) string { return bytesF(bps) + "/s" }

func bytesF(b float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for b >= 1024 && i < len(units)-1 {
		b /= 1024
		i++
	}
	if i == 0 || math.Round(b*10)/10 >= 10 {
		return fmt.Sprintf("%.0f %s", b, units[i])
	}
	return fmt.Sprintf("%.1f %s", b, units[i])
}
