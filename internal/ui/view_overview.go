package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

func clusterColor(i int) lipgloss.Color { return clusterColors[i%len(clusterColors)] }

func (m Model) viewOverview(w, h int) string {
	l := m.overviewLayout(w, h)

	cpu := m.cpuPanel(l, l.cpuW, l.cpuH)
	var top string
	switch {
	case l.stacked && l.memH > 0:
		top = layout.Stack(cpu, m.memPanel(l.memW, l.memH))
	case l.stacked:
		top = cpu
	default:
		top = layout.Row(cpu, m.memPanel(l.memW, l.memH))
	}
	parts := []string{top}
	if l.insH > 0 {
		parts = append([]string{m.insightCard(w, l.insH)}, parts...)
	}
	if l.ioH > 0 {
		ws := layout.Split(w, 0.5, 0.5)
		parts = append(parts, layout.Row(m.netPanel(ws[0], l.ioH, l.ioGraph), m.diskPanel(ws[1], l.ioH, l.ioGraph)))
	}
	if l.tableH > 0 {
		t := m.snap.Tasks
		info := style.S.Subtle.Render(fmt.Sprint(t.Processes)) + style.S.Muted.Render(" processes") +
			style.S.Faint.Render("  ·  ") + style.FG(style.C.Green).Render(fmt.Sprint(t.Running)) + style.S.Muted.Render(" running")
		parts = append(parts, m.renderTable("Top processes", info, compactColumns, w, l.tableH, "", true))
	}
	return layout.Stack(parts...)
}

// windowLabel describes how much wall time n samples cover.
func (m Model) windowLabel(n int) string {
	d := time.Duration(n) * m.interval
	return "last " + format.Uptime(d)
}

// ----------------------------------------------------------------- CPU ---

func (m Model) cpuPanel(l ovLayout, w, h int) string {
	s := m.snap.CPU
	inner := widget.CardInner(w)
	total := s.Total

	head := style.FG(style.Severity(total.Busy())).Bold(true).Render(format.Percent(total.Busy()*100)) + "   " +
		style.Dot(colUser) + style.S.Muted.Render(" user ") + style.S.Subtle.Render(format.Percent(total.User*100)) + "   " +
		style.Dot(colSystem) + style.S.Muted.Render(" system ") + style.S.Subtle.Render(format.Percent(total.System*100))
	if total.Nice > 0.001 {
		head += "   " + style.Dot(colNice) + style.S.Muted.Render(" nice ") + style.S.Subtle.Render(format.Percent(total.Nice*100))
	}
	ld := m.snap.Load
	n := m.info.LogicalCPUs
	load := style.S.Muted.Render("load  ") + loadText(ld[0], n) + "  " + loadText(ld[1], n) + "  " + loadText(ld[2], n)
	if g := m.snap.GPU; g != nil {
		gpu := style.S.Muted.Render("gpu ") + style.FG(style.Severity(g.Util)).Render(format.Percent(g.Util*100)) + style.S.Faint.Render("  ·  ")
		if layout.Width(head)+layout.Width(gpu)+layout.Width(load)+2 <= inner {
			load = gpu + load
		}
	}
	body := []string{layout.Spread(head, load, inner), ""}
	body = append(body, widget.Graph(m.cpuHist.Last(inner), inner, l.graphH, widget.Heat)...)
	body = append(body, "")

	gutter := m.clusterGutter()
	clocks := m.hasClocks() && len(m.snap.Clocks.Clusters) == len(m.info.Clusters)
	nameW := gutter - 9
	if m.hasClocks() {
		nameW -= clockW + 3
	}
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
				line.WriteString(style.FG(clusterColor(ci)).Render(layout.Fit(c.Name, nameW)) + "  " +
					style.S.Subtle.Render(layout.FitLeft(format.Percent(avg*100), 4)) + "   ")
				if clocks {
					line.WriteString(m.clusterClock(ci) + "   ")
				} else if m.hasClocks() {
					line.WriteString(strings.Repeat(" ", clockW+3))
				}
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

	info := style.S.Muted.Render(fmt.Sprintf("%d cores", m.info.LogicalCPUs))
	if l := m.limits(); l != nil {
		info = cpuLimitText(l, m.info.LogicalCPUs)
	}
	info += style.S.Faint.Render("  ·  ") + style.S.Muted.Render(m.windowLabel(inner))
	return widget.Card("CPU", info, body, w, h, false)
}

// coreCell draws one core as a small column whose height is its load.
func coreCell(busy float64) string {
	slot := style.Tile()
	level := int(math.Round(widget.Clamp(busy, 0, 1) * 8))
	if level < 1 {
		return slot.Render(strings.Repeat(" ", coreCellW))
	}
	return slot.Foreground(style.Severity(busy)).Render(strings.Repeat(string(widget.Block(level)), coreCellW))
}

// -------------------------------------------------------------- Memory ---

func (m Model) memPanel(w, h int) string {
	s := m.snap.Memory
	inner := widget.CardInner(w)
	tot := float64(max(s.Total, 1))

	pc := style.C.Green
	switch s.Pressure {
	case metrics.PressureWarning:
		pc = style.C.Yellow
	case metrics.PressureCritical:
		pc = style.C.Red
	}
	avail := ""
	if s.PressureAvailable >= 0 {
		avail = style.S.Subtle.Render(fmt.Sprintf("%d%%", s.PressureAvailable)) + style.S.Muted.Render(" available")
	}
	if l := m.limits(); l != nil && l.MemLimit > 0 {
		avail = memLimitText(l)
	}
	head := style.S.Big.Render(format.Bytes(s.Used)) + style.S.Muted.Render("  of "+format.Bytes(s.Total))

	segs := []widget.Segment{
		{Frac: float64(s.App) / tot, Color: colMemApp},
		{Frac: float64(s.Wired) / tot, Color: colMemWired},
		{Frac: float64(s.Compressed) / tot, Color: colMemCompressed},
		{Frac: float64(s.Cached) / tot, Color: colMemCached},
	}
	half := (inner + 1) / 2
	item := func(c lipgloss.Color, name string, v uint64, w int) string {
		return layout.Fit(style.Dot(c)+" "+style.S.Muted.Render(layout.Fit(name, 11))+style.S.Subtle.Render(format.Bytes(v)), w)
	}
	lb := m.memLabels()
	body := []string{
		layout.Spread(head, avail, inner),
		"",
		widget.StackedBar(segs, inner),
		"",
		item(colMemApp, lb.app, s.App, half) + item(colMemWired, lb.wired, s.Wired, inner-half),
		item(colMemCompressed, lb.compressed, s.Compressed, half) + item(colMemCached, lb.cached, s.Cached, inner-half),
		item(style.C.Faint, "Free", s.Free, half) + style.Dot(pc) + " " + style.S.Muted.Render(layout.Fit("Pressure", 11)) + style.FG(pc).Render(s.Pressure.String()),
	}

	if widget.CardBody(h)-len(body) >= 5 {
		label := func(t string) string { return style.S.Muted.Render(layout.Fit(t, 13)) }
		swap := style.S.Subtle.Render(format.Bytes(s.SwapUsed)) + style.S.Muted.Render("  of "+format.Bytes(s.SwapTotal))
		if s.SwapTotal == 0 {
			swap = style.S.Muted.Render("none configured")
		}
		comp := style.S.Muted.Render("empty")
		if m.info.OS == "linux" {
			comp = style.S.Muted.Render("off or empty")
		}
		if s.Compressed > 0 {
			comp = style.S.Subtle.Render(format.Bytes(s.CompressedOriginal)) + style.S.Muted.Render(" → ") +
				style.S.Subtle.Render(format.Bytes(s.Compressed)) +
				style.FG(colMemCompressed).Render(fmt.Sprintf("   %.1f×", float64(s.CompressedOriginal)/float64(s.Compressed)))
		}
		paging := style.S.Subtle.Render(format.Count(s.FaultsPS)) + style.S.Muted.Render(" faults/s") +
			style.S.Faint.Render("  ·  ") + pagingColor(s.PageoutsPS).Render(format.Count(s.PageoutsPS)) + style.S.Muted.Render(" page-outs/s")
		body = append(body, "",
			label("Swap")+swap,
			label(lb.compressor)+comp,
			label("Paging")+paging,
		)
	}
	if g := widget.CardBody(h) - len(body) - 1; g >= 2 {
		body = append(body, "")
		body = append(body, widget.Graph(m.memHist.Last(inner), inner, g, widget.Solid(colMemApp))...)
	}
	return widget.Card("Memory", "", body, w, h, false)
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
		parts = append(parts, style.S.Muted.Render("using ")+style.FG(style.Severity(f)).Render(coresText(l.CPUUsed))+
			style.S.Muted.Render(" of "+coresText(l.CPULimit)+" CPUs"))
	}
	if l.AllowedCPUs > 0 && l.AllowedCPUs < ncpu {
		parts = append(parts, style.S.Muted.Render(fmt.Sprintf("%d of %d cores", l.AllowedCPUs, ncpu)))
	}
	if l.ThrottledPct >= 1 {
		parts = append(parts, style.FG(style.C.Orange).Render(fmt.Sprintf("throttled %.0f%%", l.ThrottledPct)))
	}
	if len(parts) == 0 {
		return style.S.Muted.Render(fmt.Sprintf("%d cores", ncpu))
	}
	return strings.Join(parts, style.S.Faint.Render("  ·  "))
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
	return style.FG(style.Severity(f)).Render(format.Percent(f*100)) + style.S.Muted.Render(" of "+format.Bytes(l.MemLimit)+" limit")
}

// Sustained page-outs mean the kernel is writing dirty pages to disk to
// free RAM — the first sign of real memory pressure.
func pagingColor(v float64) lipgloss.Style {
	switch {
	case v >= 1000:
		return style.FG(style.C.Red)
	case v >= 50:
		return style.FG(style.C.Yellow)
	}
	return style.S.Subtle
}

// ------------------------------------------------------------- Network ---

// ioRow is the headline of one direction of an I/O card.
func ioRow(icon string, c lipgloss.Color, name string, rate float64, right string, inner int) string {
	left := style.FG(c).Render(icon) + " " + style.S.Muted.Render(layout.Fit(name, 10)) + style.S.Big.Render(format.Rate(rate))
	return layout.Spread(left, right, inner)
}

func (m Model) netPanel(w, h, g int) string {
	n := m.snap.Network
	inner := widget.CardInner(w)
	rx, _ := widget.Normalize(m.rxHist.Last(inner), 16<<10)
	tx, _ := widget.Normalize(m.txHist.Last(inner), 16<<10)
	rxPeak, txPeak := peak(m.rxHist.Last(inner)), peak(m.txHist.Last(inner))
	right := func(pk float64, total uint64) string {
		return style.S.Muted.Render("peak ") + style.S.Subtle.Render(format.Rate(pk)) + style.S.Faint.Render("  ·  ") +
			style.S.Muted.Render("total ") + style.S.Subtle.Render(format.Bytes(total))
	}

	var body []string
	if g == ioStrip {
		body = []string{ioStripLine(
			ioHalf{"↓", colRx, "Download", n.RxBps, m.rxHist, 16 << 10},
			ioHalf{"↑", colTx, "Upload", n.TxBps, m.txHist, 16 << 10}, inner)}
	} else {
		body = []string{ioRow("↓", colRx, "Download", n.RxBps, right(rxPeak, n.RxTotal), inner)}
		body = append(body, widget.Graph(rx, inner, g, widget.Solid(colRx))...)
		body = append(body, "", ioRow("↑", colTx, "Upload", n.TxBps, right(txPeak, n.TxTotal), inner))
		body = append(body, widget.Graph(tx, inner, g, widget.Solid(colTx))...)
	}

	info := ""
	if len(n.Interfaces) > 0 {
		info = style.S.Muted.Render(n.Interfaces[0].Name)
		if len(n.Interfaces) > 1 {
			info += style.S.Muted.Render(fmt.Sprintf(" +%d", len(n.Interfaces)-1))
		}
	}
	return widget.Card("Network", info, body, w, h, false)
}

// ---------------------------------------------------------------- Disk ---

func (m Model) diskPanel(w, h, g int) string {
	d := m.snap.Disk
	inner := widget.CardInner(w)
	rd, _ := widget.Normalize(m.readHist.Last(inner), 1<<20)
	wr, _ := widget.Normalize(m.wrHist.Last(inner), 1<<20)
	right := func(ops, lat float64) string {
		r := style.S.Subtle.Render(format.Count(ops)) + style.S.Muted.Render(" IOPS")
		if ops > 0 {
			r += style.S.Faint.Render("  ·  ") + style.S.Subtle.Render(fmt.Sprintf("%.2f ms", lat))
		}
		return r
	}

	var body []string
	if g == ioStrip {
		body = []string{ioStripLine(
			ioHalf{"↓", colRead, "Read", d.ReadBps, m.readHist, 1 << 20},
			ioHalf{"↑", colWrite, "Write", d.WriteBps, m.wrHist, 1 << 20}, inner)}
	} else {
		body = []string{ioRow("↓", colRead, "Read", d.ReadBps, right(d.ReadOps, d.ReadLatency), inner)}
		body = append(body, widget.Graph(rd, inner, g, widget.Solid(colRead))...)
		body = append(body, "", ioRow("↑", colWrite, "Write", d.WriteBps, right(d.WriteOps, d.WriteLatency), inner))
		body = append(body, widget.Graph(wr, inner, g, widget.Solid(colWrite))...)
	}

	info := ""
	for _, v := range d.Volumes {
		if v.Mount == "/" && v.Total > 0 {
			info = rootUsage(v, inner-len("Disk")-4)
		}
	}
	return widget.Card("Disk", info, body, w, h, false)
}

// rootUsage is the Disk card's corner: how full the root volume is,
// "/  76%  173 GiB used of 228 GiB", or without the amount used when that
// is wider than room.
func rootUsage(v metrics.FSUsage, room int) string {
	f := float64(v.Used) / float64(v.Total)
	head := style.S.Muted.Render("/  ") + style.FG(style.Severity(f)).Render(format.Percent(f*100))
	full := head + style.S.Muted.Render("  ") + style.S.Subtle.Render(format.Bytes(v.Used)) +
		style.S.Muted.Render(" used of "+format.Bytes(v.Total))
	if layout.Width(full) <= room {
		return full
	}
	return head + style.S.Muted.Render(" of "+format.Bytes(v.Total))
}

// ioHalf is one direction of an I/O strip.
type ioHalf struct {
	icon  string
	color lipgloss.Color
	name  string
	rate  float64
	hist  *widget.Ring
	floor float64 // the rate a full graph row stands for, at least
}

// ioStripLine fits both directions on one line: icon, name, rate, then a
// one-row graph of the recent past filling the rest of each half.
func ioStripLine(a, b ioHalf, inner int) string {
	gap := 3
	half := func(x ioHalf, w int) string {
		label := style.FG(x.color).Render(x.icon) + " " + style.S.Muted.Render(x.name+" ") + style.S.Text.Bold(true).Render(format.Rate(x.rate))
		gw := w - layout.Width(label) - 2
		if gw < 4 {
			return layout.Fit(label, w)
		}
		vals, _ := widget.Normalize(x.hist.Last(gw), x.floor)
		return label + "  " + widget.Graph(vals, gw, 1, widget.Solid(x.color))[0]
	}
	lw := (inner - gap) / 2
	return half(a, lw) + strings.Repeat(" ", gap) + half(b, inner-gap-lw)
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
