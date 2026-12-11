package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/format"
)

func (m Model) viewSystem(w, h int) string {
	leftW := max(44, w*40/100)
	if w < 100 {
		leftW = w
	}
	rightW := w - leftW - gapX

	topoW := rightW
	if w < 100 {
		topoW = w
	}
	machine := m.machineLines(cardInner(leftW))
	hier := m.hierarchyLines(cardInner(w))
	hierH := len(hier) + cardChrome

	// Give spare vertical space to the per-cluster history graphs.
	graphH := 1
	if w >= 100 && len(m.info.Clusters) > 0 {
		base := len(m.topologyLines(cardInner(topoW), 1))
		spare := h - hierH - gapY - cardChrome - base
		graphH = max(1, min(4, 1+spare/len(m.info.Clusters)))
	}
	topo := m.topologyLines(cardInner(topoW), graphH)
	var top string
	var topH int
	if w < 100 {
		mh, th := len(machine)+cardChrome, len(topo)+cardChrome
		top = stackV(panel("Machine", "", machine, w, mh, false), panel("CPU topology", "", topo, w, th, false))
		topH = mh + gapY + th
	} else {
		topH = max(len(machine), len(topo)) + cardChrome
		if topH+gapY+hierH > h {
			topH = max(8, h-gapY-hierH)
		}
		top = row(panel("Machine", "", machine, leftW, topH, false),
			panel("CPU topology", sMuted.Render("live load per core"), topo, rightW, topH, false))
	}
	if rem := h - topH - gapY; rem >= cardChrome+3 {
		top = stackV(top, panel("Memory hierarchy", sMuted.Render("typical latencies · not measured"), hier, w, min(hierH, rem), false))
	}
	return top
}

func (m Model) machineLines(inner int) []string {
	i := m.info
	row := func(k, v string) string { return sMuted.Render(fit(k, 12)) + v }
	linux := i.OS == "linux"

	var cores []string
	for ci, c := range i.Clusters {
		if len(i.Clusters) == 1 {
			break
		}
		cores = append(cores, fg(clusterColor(ci)).Render(fmt.Sprintf("%d %s", len(c.CPUs), c.Name)))
	}
	coreTxt := sText.Render(fmt.Sprint(i.LogicalCPUs))
	if len(cores) > 0 {
		coreTxt += sMuted.Render(" = ") + strings.Join(cores, sMuted.Render(" + "))
	}
	if i.PhysicalCPUs > 0 && i.PhysicalCPUs < i.LogicalCPUs {
		coreTxt += sMuted.Render(fmt.Sprintf(" logical · %d physical (SMT %d×)", i.PhysicalCPUs, i.LogicalCPUs/i.PhysicalCPUs))
	}

	priv := sText.Render("user") + sMuted.Render(" · some processes hidden")
	if linux {
		priv = sText.Render("user") + sMuted.Render(" · other users' I/O hidden")
	}
	if i.IsRoot {
		priv = fg(cOrange).Render("root") + sMuted.Render(" · full visibility")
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
	osTxt := sText.Render(strings.TrimSpace(i.OSName + " " + i.OSVersion))
	if i.OSBuild != "" {
		osTxt += sMuted.Render(" (" + i.OSBuild + ")")
	}
	uptime := ""
	if m.snap != nil {
		uptime = format.Uptime(m.snap.Uptime)
	}

	var lines []string
	if i.Model != "" {
		lines = append(lines, row("Model", sText.Render(i.Model)))
	}
	lines = append(lines,
		row("CPU", sBold.Render(i.Chip)),
		row("ISA", sText.Render(i.Arch)+sMuted.Render(isaNote(i.Arch))),
		row("Cores", coreTxt),
		row("Memory", sText.Render(format.Bytes(i.MemTotal))+sMuted.Render(memNote)),
		row("Page size", sText.Render(format.Bytes(i.PageSize))+sMuted.Render(pageNote)),
	)
	if m.snap != nil && m.snap.GPU != nil {
		g := m.snap.GPU
		txt := sText.Render(g.Name) + sMuted.Render(" · ") + sSubtle.Render(format.Percent(g.Util*100)) + sMuted.Render(" busy")
		if g.MemUsed > 0 {
			txt += sMuted.Render(" · " + format.Bytes(g.MemUsed) + " in use")
		}
		lines = append(lines, row("GPU", txt))
	}
	if i.CacheLine > 0 {
		lines = append(lines, row("Cache line", sText.Render(fmt.Sprintf("%d B", i.CacheLine))+sMuted.Render(" unit of transfer, cache ↔ RAM")))
	}
	lines = append(lines, "",
		row("OS", osTxt),
		row("Kernel", sText.Render(i.KernelName+" "+i.KernelRelease)+sMuted.Render(kernelNote)),
		row("Hostname", sText.Render(i.Hostname)),
		row("Booted", sText.Render(i.BootTime.Format("Mon 02 Jan 15:04"))+sMuted.Render(" · up "+uptime)),
		row("Privileges", priv),
	)
	if l := m.limits(); l != nil {
		lines = append(lines, "", row("Confined", sText.Render(l.Source)+sMuted.Render(" "+l.Path)))
		var caps []string
		if l.CPULimit > 0 {
			caps = append(caps, sText.Render(coresText(l.CPULimit)+" CPUs"))
		}
		if l.AllowedCPUs > 0 {
			caps = append(caps, sText.Render(fmt.Sprintf("%d of %d cores", l.AllowedCPUs, i.LogicalCPUs)))
		}
		if l.MemLimit > 0 {
			caps = append(caps, sText.Render(format.Bytes(l.MemLimit)))
		}
		lines = append(lines, row("Limits", strings.Join(caps, sMuted.Render(" · "))))
	}
	for k := range lines {
		lines[k] = fit(lines[k], inner)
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
	tile := tileStyle()
	pc := severity(busy)
	if busy < 0.05 {
		pc = cMuted
	}
	return tile.Foreground(cMuted).Render(fmt.Sprintf(" %2d ", cpu)) +
		tile.Foreground(pc).Render(fmt.Sprintf("%3.0f%% ", busy*100))
}

func (m Model) topologyLines(inner, graphH int) []string {
	var lines []string
	for ci, c := range m.info.Clusters {
		avg := 0.0
		if m.snap != nil && ci < len(m.snap.CPU.Clusters) {
			avg = m.snap.CPU.Clusters[ci].Busy()
		}
		head := fg(clusterColor(ci)).Render("● ") + sBold.Render(c.Name) +
			sMuted.Render(fmt.Sprintf("   %d cores   ", len(c.CPUs))) + sSubtle.Render(format.Percent(avg*100))
		lines = append(lines, head)

		var caches []string
		if c.L1D > 0 {
			caches = append(caches, sMuted.Render("L1i ")+sText.Render(format.Bytes(c.L1I))+
				sMuted.Render(" + L1d ")+sText.Render(format.Bytes(c.L1D))+sMuted.Render(" per core"))
		}
		if c.L2 > 0 {
			l2 := sMuted.Render("L2 ") + sText.Render(format.Bytes(c.L2))
			if c.CPUsPerL2 > 1 {
				l2 += sMuted.Render(fmt.Sprintf(" shared by %d", c.CPUsPerL2))
			}
			caches = append(caches, l2)
		}
		if c.L3 > 0 {
			caches = append(caches, sMuted.Render("L3 ")+sText.Render(format.Bytes(c.L3)))
		}
		if len(caches) > 0 {
			lines = append(lines, "  "+strings.Join(caches, sFaint.Render("  ·  ")))
		} else {
			lines = append(lines, "  "+sFaint.Render("cache sizes not reported (common in VMs)"))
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
			if rw+width(chip)+2 > inner {
				lines = append(lines, row.String())
				row.Reset()
				row.WriteString("  ")
				rw = 2
			}
			row.WriteString(chip + "  ")
			rw += width(chip) + 2
		}
		lines = append(lines, row.String(), "")

		if ci < len(m.clusterHist) {
			for _, g := range graph(m.clusterHist[ci].last(inner-2), inner-2, graphH, solid(clusterColor(ci))) {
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
}

func (m Model) hierarchyLines(inner int) []string {
	var l1, l2, l3 uint64
	for _, c := range m.info.Clusters {
		l1 = max(l1, c.L1D)
		l2 = max(l2, c.L2)
		l3 = max(l3, c.L3)
	}
	sz := func(b uint64) string {
		if b == 0 {
			return "?"
		}
		return format.Bytes(b)
	}
	dram, dramNote := "DRAM", "DIMMs or soldered DDR"
	if m.info.OS == "darwin" {
		dram, dramNote = "DRAM (unified)", "on-package LPDDR"
	}
	levels := []memLevel{
		{"Registers", "~1 KiB", 0.3, "inside the core; operands of every instruction"},
		{"L1 data cache", sz(l1), 1, "per core"},
		{"L2 cache", sz(l2), 5, "per core or shared by a cluster"},
	}
	if l3 > 0 {
		levels = append(levels, memLevel{"L3 cache", sz(l3), 15, "last level, shared by all cores"})
	}
	levels = append(levels,
		memLevel{dram, format.Bytes(m.info.MemTotal), 100, dramNote},
		memLevel{"SSD (NVMe)", "", 50_000, "where swapped & paged-out memory goes"},
	)

	const nameW, sizeW, latW, humanW = 16, 10, 9, 13
	barW := max(10, inner-nameW-sizeW-latW-humanW-4-34)
	lo, hi := math.Log10(0.2), math.Log10(1e5) // 0.2 ns … 100 µs
	header := sMuted.Render(fit("LEVEL", nameW)+fitLeft("SIZE", sizeW)+fitLeft("LATENCY", latW)+"  "+
		fit("", barW)+"  "+fitLeft("IF 1 CYCLE=1s", humanW)) + "  " + sMuted.Render("NOTE")
	palette := []lipgloss.Color{cGreen, cTeal, cBlue, cYellow, cOrange}
	if l3 > 0 {
		palette = []lipgloss.Color{cGreen, cTeal, cBlue, cPurple, cYellow, cOrange}
	}
	lines := []string{header, ""}
	for i, lv := range levels {
		ns := lv.latencyNS
		frac := (math.Log10(ns) - lo) / (hi - lo)
		c := palette[i]
		lines = append(lines,
			sText.Render(fit(lv.name, nameW))+sSubtle.Render(fitLeft(lv.size, sizeW))+
				fg(c).Render(fitLeft(latencyText(ns), latW))+"  "+bar(frac, barW, c)+"  "+
				sSubtle.Render(fitLeft(humanScale(ns/0.3), humanW))+"  "+sMuted.Render(lv.note))
	}
	lines = append(lines, "", sFaint.Render(
		"Bar length is logarithmic: each step right is ×10 slower. A cache miss to DRAM costs ~100 cycles — why access patterns matter."))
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
