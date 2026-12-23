package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

func (m Model) viewSystem(w, h int) string {
	leftW := max(44, w*40/100)
	if w < 100 {
		leftW = w
	}
	rightW := w - leftW - layout.GapX

	topoW := rightW
	if w < 100 {
		topoW = w
	}
	machine := m.machineLines(widget.CardInner(leftW))
	hier := m.hierarchyLines(widget.CardInner(w))
	hierH := len(hier) + widget.CardChrome

	// Give spare vertical space to the per-cluster history graphs.
	graphH := 1
	if w >= 100 && len(m.info.Clusters) > 0 {
		base := len(m.topologyLines(widget.CardInner(topoW), 1))
		spare := h - hierH - layout.GapY - widget.CardChrome - base
		graphH = max(1, min(4, 1+spare/len(m.info.Clusters)))
	}
	topo := m.topologyLines(widget.CardInner(topoW), graphH)
	var top string
	var topH int
	if w < 100 {
		mh, th := len(machine)+widget.CardChrome, len(topo)+widget.CardChrome
		top = layout.Stack(widget.Card("Machine", "", machine, w, mh, false), widget.Card("CPU topology", "", topo, w, th, false))
		topH = mh + layout.GapY + th
	} else {
		topH = max(len(machine), len(topo)) + widget.CardChrome
		if topH+layout.GapY+hierH > h {
			topH = max(8, h-layout.GapY-hierH)
		}
		top = layout.Row(widget.Card("Machine", "", machine, leftW, topH, false),
			widget.Card("CPU topology", style.S.Muted.Render("live load per core"), topo, rightW, topH, false))
	}
	if rem := h - topH - layout.GapY; rem >= widget.CardChrome+3 {
		top = layout.Stack(top, widget.Card("Memory hierarchy", style.S.Muted.Render("typical latencies · not measured"), hier, w, min(hierH, rem), false))
	}
	return top
}

func (m Model) machineLines(inner int) []string {
	i := m.info
	kv := func(k, v string) string { return style.S.Muted.Render(layout.Fit(k, 12)) + v }
	linux := i.OS == "linux"

	var cores []string
	for ci, c := range i.Clusters {
		if len(i.Clusters) == 1 {
			break
		}
		cores = append(cores, style.FG(clusterColor(ci)).Render(fmt.Sprintf("%d %s", len(c.CPUs), c.Name)))
	}
	coreTxt := style.S.Text.Render(fmt.Sprint(i.LogicalCPUs))
	if len(cores) > 0 {
		coreTxt += style.S.Muted.Render(" = ") + strings.Join(cores, style.S.Muted.Render(" + "))
	}
	if i.PhysicalCPUs > 0 && i.PhysicalCPUs < i.LogicalCPUs {
		coreTxt += style.S.Muted.Render(fmt.Sprintf(" logical · %d physical (SMT %d×)", i.PhysicalCPUs, i.LogicalCPUs/i.PhysicalCPUs))
	}

	priv := style.S.Text.Render("user") + style.S.Muted.Render(" · some processes hidden")
	if linux {
		priv = style.S.Text.Render("user") + style.S.Muted.Render(" · other users' I/O hidden")
	}
	if i.IsRoot {
		priv = style.FG(style.C.Orange).Render("root") + style.S.Muted.Render(" · full visibility")
	}

	memNote := ""
	if i.OS == "darwin" {
		memNote = " unified (shared by CPU & GPU)"
	}
	pageNote := " (standard x86 / ARM page)"
	if i.PageSize > 4096 {
		pageNote = fmt.Sprintf(" (%d× the classic 4 KiB page)", i.PageSize/4096)
	}
	kernelNote := " · XNU (Mach + BSD)"
	if linux {
		kernelNote = " · monolithic, modular"
	}
	osTxt := style.S.Text.Render(strings.TrimSpace(i.OSName + " " + i.OSVersion))
	if i.OSBuild != "" {
		osTxt += style.S.Muted.Render(" (" + i.OSBuild + ")")
	}
	uptime := ""
	if m.snap != nil {
		uptime = format.Uptime(m.snap.Uptime)
	}

	var lines []string
	if i.Model != "" {
		lines = append(lines, kv("Model", style.S.Text.Render(i.Model)))
	}
	lines = append(lines,
		kv("CPU", style.S.Bold.Render(i.Chip)),
		kv("ISA", style.S.Text.Render(i.Arch)+style.S.Muted.Render(isaNote(i.Arch))),
		kv("Cores", coreTxt),
		kv("Memory", style.S.Text.Render(format.Bytes(i.MemTotal))+style.S.Muted.Render(memNote)),
		kv("Page size", style.S.Text.Render(format.Bytes(i.PageSize))+style.S.Muted.Render(pageNote)),
	)
	if m.snap != nil && m.snap.GPU != nil {
		g := m.snap.GPU
		txt := style.S.Text.Render(g.Name) + style.S.Muted.Render(" · ") + style.S.Subtle.Render(format.Percent(g.Util*100)) + style.S.Muted.Render(" busy")
		if g.MemUsed > 0 {
			txt += style.S.Muted.Render(" · " + format.Bytes(g.MemUsed) + " in use")
		}
		lines = append(lines, kv("GPU", txt))
	}
	if i.CacheLine > 0 {
		lines = append(lines, kv("Cache line", style.S.Text.Render(fmt.Sprintf("%d B", i.CacheLine))+style.S.Muted.Render(" unit of transfer, cache ↔ RAM")))
	}
	lines = append(lines, "",
		kv("OS", osTxt),
		kv("Kernel", style.S.Text.Render(i.KernelName+" "+i.KernelRelease)+style.S.Muted.Render(kernelNote)),
		kv("Hostname", style.S.Text.Render(i.Hostname)),
		kv("Booted", style.S.Text.Render(i.BootTime.Format("Mon 02 Jan 15:04"))+style.S.Muted.Render(" · up "+uptime)),
		kv("Privileges", priv),
	)
	if l := m.limits(); l != nil {
		lines = append(lines, "", kv("Confined", style.S.Text.Render(l.Source)+style.S.Muted.Render(" "+l.Path)))
		var caps []string
		if l.CPULimit > 0 {
			caps = append(caps, style.S.Text.Render(coresText(l.CPULimit)+" CPUs"))
		}
		if l.AllowedCPUs > 0 {
			caps = append(caps, style.S.Text.Render(fmt.Sprintf("%d of %d cores", l.AllowedCPUs, i.LogicalCPUs)))
		}
		if l.MemLimit > 0 {
			caps = append(caps, style.S.Text.Render(format.Bytes(l.MemLimit)))
		}
		lines = append(lines, kv("Limits", strings.Join(caps, style.S.Muted.Render(" · "))))
	}
	for k := range lines {
		lines[k] = layout.Fit(lines[k], inner)
	}
	return lines
}

func isaNote(arch string) string {
	switch arch {
	case "arm64", "aarch64":
		return " (64-bit ARM)"
	case "x86_64", "amd64":
		return " (64-bit x86)"
	case "riscv64":
		return " (64-bit RISC-V)"
	}
	return ""
}

// coreChip renders one core as a coloured tile whose background reflects
// its current load.
func coreChip(cpu int, busy float64) string {
	tile := style.Tile()
	pc := style.Severity(busy)
	if busy < 0.05 {
		pc = style.C.Muted
	}
	return tile.Foreground(style.C.Muted).Render(fmt.Sprintf(" %2d ", cpu)) +
		tile.Foreground(pc).Render(fmt.Sprintf("%3.0f%% ", busy*100))
}

func (m Model) topologyLines(inner, graphH int) []string {
	var lines []string
	for ci, c := range m.info.Clusters {
		avg := 0.0
		if m.snap != nil && ci < len(m.snap.CPU.Clusters) {
			avg = m.snap.CPU.Clusters[ci].Busy()
		}
		head := style.FG(clusterColor(ci)).Render("● ") + style.S.Bold.Render(c.Name) +
			style.S.Muted.Render(fmt.Sprintf("   %d cores   ", len(c.CPUs))) + style.S.Subtle.Render(format.Percent(avg*100))
		lines = append(lines, head)

		var caches []string
		if c.L1D > 0 {
			caches = append(caches, style.S.Muted.Render("L1i ")+style.S.Text.Render(format.Bytes(c.L1I))+
				style.S.Muted.Render(" + L1d ")+style.S.Text.Render(format.Bytes(c.L1D))+style.S.Muted.Render(" per core"))
		}
		if c.L2 > 0 {
			l2 := style.S.Muted.Render("L2 ") + style.S.Text.Render(format.Bytes(c.L2))
			if c.CPUsPerL2 > 1 {
				l2 += style.S.Muted.Render(fmt.Sprintf(" shared by %d", c.CPUsPerL2))
			}
			caches = append(caches, l2)
		}
		if c.L3 > 0 {
			caches = append(caches, style.S.Muted.Render("L3 ")+style.S.Text.Render(format.Bytes(c.L3)))
		}
		if len(caches) > 0 {
			lines = append(lines, "  "+strings.Join(caches, style.S.Faint.Render("  ·  ")))
		} else {
			lines = append(lines, "  "+style.S.Faint.Render("cache sizes not reported (common in VMs)"))
		}

		// Core tiles, wrapped to the panel width.
		var row strings.Builder
		row.WriteString("  ")
		rw := 2
		for _, cpu := range c.CPUs {
			busy := 0.0
			if m.snap != nil && cpu < len(m.snap.CPU.Cores) {
				busy = m.snap.CPU.Cores[cpu].Busy()
			}
			chip := coreChip(cpu, busy)
			if rw+layout.Width(chip)+2 > inner {
				lines = append(lines, row.String())
				row.Reset()
				row.WriteString("  ")
				rw = 2
			}
			row.WriteString(chip + "  ")
			rw += layout.Width(chip) + 2
		}
		lines = append(lines, row.String(), "")

		if ci < len(m.clusterHist) {
			for _, g := range widget.Graph(m.clusterHist[ci].Last(inner-2), inner-2, graphH, widget.Solid(clusterColor(ci))) {
				lines = append(lines, "  "+g)
			}
		}
		lines = append(lines, "")
	}
	if len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

type memLevel struct {
	name      string
	size      string
	latencyNS float64
	note      string
	color     lipgloss.Color
}

func (m Model) hierarchyLines(inner int) []string {
	dram, dramNote := "DRAM", "DIMMs or soldered DDR"
	if m.info.OS == "darwin" {
		dram, dramNote = "DRAM (unified)", "on-package LPDDR"
	}
	levels := append(m.onChipLevels(),
		memLevel{dram, format.Bytes(m.info.MemTotal), 100, style.S.Muted.Render(dramNote), style.C.Yellow},
		memLevel{"SSD (NVMe)", "", 50_000, style.S.Muted.Render("where swapped & paged-out memory goes"), style.C.Orange},
	)

	const nameW, sizeW, latW, minBar = 16, 10, 9, 10
	noteW := 0
	for _, lv := range levels {
		noteW = max(noteW, layout.Width(lv.note))
	}
	// What each level is made of matters most: on a narrow terminal the
	// human scale gives way first, then the bar.
	humanW := 15
	barW := inner - nameW - sizeW - latW - humanW - 4 - noteW
	if barW < minBar {
		barW, humanW = barW+humanW, 0
	}
	if barW < minBar {
		barW = 0
	}
	row := func(name, size, lat, bar, human, note string) string {
		s := name + size + lat
		if barW > 0 {
			s += "  " + bar
		}
		if humanW > 0 {
			s += human
		}
		return s + "  " + note
	}
	mu := style.S.Muted
	lo, hi := math.Log10(0.2), math.Log10(1e5) // 0.2 ns … 100 µs
	lines := []string{row(mu.Render(layout.Fit("LEVEL", nameW)), mu.Render(layout.FitLeft("TOTAL", sizeW)),
		mu.Render(layout.FitLeft("LATENCY", latW)), layout.Fit("", barW), mu.Render(layout.FitLeft("IF 1 CYCLE=1s", humanW)), mu.Render("MADE OF")), ""}
	for _, lv := range levels {
		ns := lv.latencyNS
		bar := ""
		if barW > 0 {
			bar = widget.Bar((math.Log10(ns)-lo)/(hi-lo), barW, lv.color)
		}
		lines = append(lines, row(
			style.S.Text.Render(layout.Fit(lv.name, nameW)),
			style.S.Subtle.Render(layout.FitLeft(lv.size, sizeW)),
			style.FG(lv.color).Render(layout.FitLeft(latencyText(ns), latW)),
			bar, style.S.Subtle.Render(layout.FitLeft(humanScale(ns/0.3), humanW)), lv.note))
	}
	if barW > 0 {
		lines = append(lines, "", style.S.Faint.Render(
			"Bar length is logarithmic: each step right is ×10 slower. A cache miss to DRAM costs ~100 cycles — why access patterns matter."))
	}
	return lines
}

func latencyText(ns float64) string {
	switch {
	case ns < 1:
		return fmt.Sprintf("%.1f ns", ns)
	case ns < 1000:
		return fmt.Sprintf("%.0f ns", ns)
	}
	return fmt.Sprintf("%.0f µs", ns/1000)
}

// humanScale expresses n "cycles" as if each took one second.
func humanScale(sec float64) string {
	switch {
	case sec < 90:
		return fmt.Sprintf("%.0f s", sec)
	case sec < 3600*1.5:
		return fmt.Sprintf("%.0f min", sec/60)
	case sec < 86400*1.5:
		return fmt.Sprintf("%.0f hours", sec/3600)
	}
	return fmt.Sprintf("%.1f days", sec/86400)
}
