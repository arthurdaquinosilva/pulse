package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/format"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func clusterColor(i int) lipgloss.Color { return clusterColors[i%len(clusterColors)] }

func (m Model) viewOverview(w, h int) string {
	l := m.overviewLayout(w, h)

	cpu := m.cpuPanel(l, l.cpuW, l.cpuH)
	var top string
	switch {
	case l.stacked && l.memH > 0:
		top = stackV(cpu, m.memPanel(l.memW, l.memH))
	case l.stacked:
		top = cpu
	default:
		top = row(cpu, m.memPanel(l.memW, l.memH))
	}
	parts := []string{top}
	if l.ioH > 0 {
		ws := split(w, 0.5, 0.5)
		parts = append(parts, row(m.netPanel(ws[0], l.ioH, l.ioGraph), m.diskPanel(ws[1], l.ioH, l.ioGraph)))
	}
	if l.tableH > 0 {
		t := m.snap.Tasks
		info := sSubtle.Render(fmt.Sprint(t.Processes)) + sMuted.Render(" processes") +
			sFaint.Render("  ·  ") + fg(cGreen).Render(fmt.Sprint(t.Running)) + sMuted.Render(" running")
		parts = append(parts, m.renderTable("Top processes", info, compactColumns, w, l.tableH, "", true))
	}
	return stackV(parts...)
}

// windowLabel describes how much wall time n samples cover.
func (m Model) windowLabel(n int) string {
	d := time.Duration(n) * m.interval
	return "last " + format.Uptime(d)
}

// ----------------------------------------------------------------- CPU ---

func (m Model) cpuPanel(l ovLayout, w, h int) string {
	s := m.snap.CPU
	inner := cardInner(w)
	total := s.Total

	head := fg(severity(total.Busy())).Bold(true).Render(format.Percent(total.Busy()*100)) + "   " +
		dot(colUser) + sMuted.Render(" user ") + sSubtle.Render(format.Percent(total.User*100)) + "   " +
		dot(colSystem) + sMuted.Render(" system ") + sSubtle.Render(format.Percent(total.System*100))
	if total.Nice > 0.001 {
		head += "   " + dot(colNice) + sMuted.Render(" nice ") + sSubtle.Render(format.Percent(total.Nice*100))
	}
	ld := m.snap.Load
	n := m.info.LogicalCPUs
	load := sMuted.Render("load  ") + loadText(ld[0], n) + "  " + loadText(ld[1], n) + "  " + loadText(ld[2], n)
	if g := m.snap.GPU; g != nil {
		gpu := sMuted.Render("gpu ") + fg(severity(g.Util)).Render(format.Percent(g.Util*100)) + sFaint.Render("  ·  ")
		if width(head)+width(gpu)+width(load)+2 <= inner {
			load = gpu + load
		}
	}
	body := []string{spread(head, load, inner), ""}
	body = append(body, graph(m.cpuHist.last(inner), inner, l.graphH, heat)...)
	body = append(body, "")

	gutter := m.clusterGutter()
	nameW := gutter - 9
	per := m.coresPerRow(w)
	for ci, c := range m.info.Clusters {
		avg := 0.0
		if ci < len(s.Clusters) {
			avg = s.Clusters[ci].Busy()
		}
		for r := 0; r == 0 || r*per < len(c.CPUs); r++ {
			if ci > 0 || r > 0 {
				body = append(body, "") // keep strips from touching
			}
			var line strings.Builder
			if r == 0 {
				line.WriteString(fg(clusterColor(ci)).Render(fit(c.Name, nameW)) + "  " +
					sSubtle.Render(fitLeft(format.Percent(avg*100), 4)) + "   ")
			} else {
				line.WriteString(strings.Repeat(" ", gutter))
			}
			for k := 0; k < per; k++ {
				i := r*per + k
				if i >= len(c.CPUs) {
					break
				}
				if k > 0 {
					line.WriteString(strings.Repeat(" ", coreGapW))
				}
				busy := 0.0
				if cpu := c.CPUs[i]; cpu < len(s.Cores) {
					busy = s.Cores[cpu].Busy()
				}
				line.WriteString(coreCell(busy))
			}
			body = append(body, line.String())
		}
	}

	info := sMuted.Render(fmt.Sprintf("%d cores", m.info.LogicalCPUs))
	if l := m.limits(); l != nil {
		info = cpuLimitText(l, m.info.LogicalCPUs)
	}
	info += sFaint.Render("  ·  ") + sMuted.Render(m.windowLabel(inner))
	return panel("CPU", info, body, w, h, false)
}

// coreCell draws one core as a small column whose height is its load.
func coreCell(busy float64) string {
	slot := tileStyle()
	level := int(math.Round(clampF(busy, 0, 1) * 8))
	if level < 1 {
		return slot.Render(strings.Repeat(" ", coreCellW))
	}
	return slot.Foreground(severity(busy)).Render(strings.Repeat(string(vblocks[level]), coreCellW))
}

// -------------------------------------------------------------- Memory ---

func (m Model) memPanel(w, h int) string {
	s := m.snap.Memory
	inner := cardInner(w)
	tot := float64(max(s.Total, 1))

	pc := cGreen
	switch s.Pressure {
	case metrics.PressureWarning:
		pc = cYellow
	case metrics.PressureCritical:
		pc = cRed
	}
	avail := ""
	if s.PressureAvailable >= 0 {
		avail = sSubtle.Render(fmt.Sprintf("%d%%", s.PressureAvailable)) + sMuted.Render(" available")
	}
	if l := m.limits(); l != nil && l.MemLimit > 0 {
		avail = memLimitText(l)
	}
	head := sBig.Render(format.Bytes(s.Used)) + sMuted.Render("  of "+format.Bytes(s.Total))

	segs := []segment{
		{float64(s.App) / tot, colMemApp},
		{float64(s.Wired) / tot, colMemWired},
		{float64(s.Compressed) / tot, colMemCompressed},
		{float64(s.Cached) / tot, colMemCached},
	}
	half := (inner + 1) / 2
	item := func(c lipgloss.Color, name string, v uint64, w int) string {
		return fit(dot(c)+" "+sMuted.Render(fit(name, 11))+sSubtle.Render(format.Bytes(v)), w)
	}
	lb := m.memLabels()
	body := []string{
		spread(head, avail, inner),
		"",
		stackedBar(segs, inner),
		"",
		item(colMemApp, lb.app, s.App, half) + item(colMemWired, lb.wired, s.Wired, inner-half),
		item(colMemCompressed, lb.compressed, s.Compressed, half) + item(colMemCached, lb.cached, s.Cached, inner-half),
		item(cFaint, "Free", s.Free, half) + dot(pc) + " " + sMuted.Render(fit("Pressure", 11)) + fg(pc).Render(s.Pressure.String()),
	}

	if cardBody(h)-len(body) >= 5 {
		label := func(t string) string { return sMuted.Render(fit(t, 13)) }
		swap := sSubtle.Render(format.Bytes(s.SwapUsed)) + sMuted.Render("  of "+format.Bytes(s.SwapTotal))
		if s.SwapTotal == 0 {
			swap = sMuted.Render("none configured")
		}
		comp := sMuted.Render("empty")
		if m.info.OS == "linux" {
			comp = sMuted.Render("off or empty")
		}
		if s.Compressed > 0 {
			comp = sSubtle.Render(format.Bytes(s.CompressedOriginal)) + sMuted.Render(" → ") +
				sSubtle.Render(format.Bytes(s.Compressed)) +
				fg(colMemCompressed).Render(fmt.Sprintf("   %.1f×", float64(s.CompressedOriginal)/float64(s.Compressed)))
		}
		paging := sSubtle.Render(format.Count(s.FaultsPS)) + sMuted.Render(" faults/s") +
			sFaint.Render("  ·  ") + pagingColor(s.PageoutsPS).Render(format.Count(s.PageoutsPS)) + sMuted.Render(" page-outs/s")
		body = append(body, "",
			label("Swap")+swap,
			label(lb.compressor)+comp,
			label("Paging")+paging,
		)
	}
	if g := cardBody(h) - len(body) - 1; g >= 2 {
		body = append(body, "")
		body = append(body, graph(m.memHist.last(inner), inner, g, solid(colMemApp))...)
	}
	return panel("Memory", "", body, w, h, false)
}

// limits returns the cgroup caps pulse runs under, or nil on an unconfined
// system.
func (m Model) limits() *metrics.LimitsSnapshot {
	if m.snap == nil {
		return nil
	}
	return m.snap.Limits
}

// cpuLimitText summarises a container's CPU caps: what it may use, what it
// uses, and how often the kernel paused it for exceeding its quota.
func cpuLimitText(l *metrics.LimitsSnapshot, ncpu int) string {
	var parts []string
	if l.CPULimit > 0 {
		f := l.CPUUsed / l.CPULimit
		parts = append(parts, sMuted.Render("using ")+fg(severity(f)).Render(coresText(l.CPUUsed))+
			sMuted.Render(" of "+coresText(l.CPULimit)+" CPUs"))
	}
	if l.AllowedCPUs > 0 && l.AllowedCPUs < ncpu {
		parts = append(parts, sMuted.Render(fmt.Sprintf("%d of %d cores", l.AllowedCPUs, ncpu)))
	}
	if l.ThrottledPct >= 1 {
		parts = append(parts, fg(cOrange).Render(fmt.Sprintf("throttled %.0f%%", l.ThrottledPct)))
	}
	if len(parts) == 0 {
		return sMuted.Render(fmt.Sprintf("%d cores", ncpu))
	}
	return strings.Join(parts, sFaint.Render("  ·  "))
}

// coresText formats a number of CPUs' worth of time: "1.5", "0.25", "12".
func coresText(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// memLimitText shows a container's working set against its memory limit.
func memLimitText(l *metrics.LimitsSnapshot) string {
	f := l.MemFraction()
	return fg(severity(f)).Render(format.Percent(f*100)) + sMuted.Render(" of "+format.Bytes(l.MemLimit)+" limit")
}

// Sustained page-outs mean the kernel is writing dirty pages to disk to
// free RAM — the first sign of real memory pressure.
func pagingColor(v float64) lipgloss.Style {
	switch {
	case v >= 1000:
		return fg(cRed)
	case v >= 50:
		return fg(cYellow)
	}
	return sSubtle
}

// ------------------------------------------------------------- Network ---

// ioRow is the headline of one direction of an I/O card.
func ioRow(icon string, c lipgloss.Color, name string, rate float64, right string, inner int) string {
	left := fg(c).Render(icon) + " " + sMuted.Render(fit(name, 10)) + sBig.Render(format.Rate(rate))
	return spread(left, right, inner)
}

func (m Model) netPanel(w, h, g int) string {
	n := m.snap.Network
	inner := cardInner(w)
	rx, _ := normalize(m.rxHist.last(inner), 16<<10)
	tx, _ := normalize(m.txHist.last(inner), 16<<10)
	rxPeak, txPeak := peak(m.rxHist.last(inner)), peak(m.txHist.last(inner))
	right := func(pk float64, total uint64) string {
		return sMuted.Render("peak ") + sSubtle.Render(format.Rate(pk)) + sFaint.Render("  ·  ") +
			sMuted.Render("total ") + sSubtle.Render(format.Bytes(total))
	}

	body := []string{ioRow("↓", colRx, "Download", n.RxBps, right(rxPeak, n.RxTotal), inner)}
	body = append(body, graph(rx, inner, g, solid(colRx))...)
	body = append(body, "", ioRow("↑", colTx, "Upload", n.TxBps, right(txPeak, n.TxTotal), inner))
	body = append(body, graph(tx, inner, g, solid(colTx))...)

	info := ""
	if len(n.Interfaces) > 0 {
		info = sMuted.Render(n.Interfaces[0].Name)
		if len(n.Interfaces) > 1 {
			info += sMuted.Render(fmt.Sprintf(" +%d", len(n.Interfaces)-1))
		}
	}
	return panel("Network", info, body, w, h, false)
}

// ---------------------------------------------------------------- Disk ---

func (m Model) diskPanel(w, h, g int) string {
	d := m.snap.Disk
	inner := cardInner(w)
	rd, _ := normalize(m.readHist.last(inner), 1<<20)
	wr, _ := normalize(m.wrHist.last(inner), 1<<20)
	right := func(ops, lat float64) string {
		r := sSubtle.Render(format.Count(ops)) + sMuted.Render(" IOPS")
		if ops > 0 {
			r += sFaint.Render("  ·  ") + sSubtle.Render(fmt.Sprintf("%.2f ms", lat))
		}
		return r
	}

	body := []string{ioRow("↓", colRead, "Read", d.ReadBps, right(d.ReadOps, d.ReadLatency), inner)}
	body = append(body, graph(rd, inner, g, solid(colRead))...)
	body = append(body, "", ioRow("↑", colWrite, "Write", d.WriteBps, right(d.WriteOps, d.WriteLatency), inner))
	body = append(body, graph(wr, inner, g, solid(colWrite))...)

	info := ""
	for _, v := range d.Volumes {
		if v.Mount == "/" && v.Total > 0 {
			f := float64(v.Used) / float64(v.Total)
			info = sMuted.Render("/  ") + fg(severity(f)).Render(format.Percent(f*100)) +
				sMuted.Render(" of "+format.Bytes(v.Total))
		}
	}
	return panel("Disk", info, body, w, h, false)
}

func peak(values []float64) float64 {
	p := 0.0
	for _, v := range values {
		p = max(p, v)
	}
	return p
}

type memLabels struct{ app, wired, compressed, cached, compressor string }

// memLabels names the memory categories the way each OS's own tools do.
func (m Model) memLabels() memLabels {
	if m.info.OS == "linux" {
		return memLabels{"Apps", "Kernel", "zswap", "Cache", "zswap"}
	}
	return memLabels{"App", "Wired", "Compressed", "Cached", "Compressor"}
}
