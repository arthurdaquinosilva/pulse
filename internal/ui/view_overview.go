package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/format"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

var clusterColors = []lipgloss.Color{cPurple, cBlue, cTeal, cYellow, cPink}

func clusterColor(i int) lipgloss.Color { return clusterColors[i%len(clusterColors)] }

func (m Model) viewOverview(w, h int) string {
	l := m.overviewLayout(w, h)

	cpu := m.cpuPanel(l, l.cpuW, l.cpuH)
	mem := m.memPanel(l.memW, l.memH)
	var top string
	if l.stacked {
		top = cpu
		if l.memH > 0 {
			top += "\n" + mem
		}
	} else {
		top = hjoin("", cpu, mem)
	}
	parts := []string{top}
	if l.ioH > 0 {
		nw := w / 2
		parts = append(parts, hjoin("", m.netPanel(nw, l.ioH, l.ioGraph), m.diskPanel(w-nw, l.ioH, l.ioGraph)))
	}
	if l.tableH > 0 {
		parts = append(parts, m.renderTable("Top processes", compactColumns, w, l.tableH, ""))
	}
	return strings.Join(parts, "\n")
}

// windowLabel describes how much wall time n samples cover.
func (m Model) windowLabel(n int) string {
	d := time.Duration(n) * m.interval
	return "last " + format.Uptime(d)
}

// ----------------------------------------------------------------- CPU ---

func (m Model) cpuPanel(l ovLayout, w, h int) string {
	s := m.snap.CPU
	inner := w - 4
	total := s.Total

	legend := fg(colUser).Render("■") + sMuted.Render(" user ") + sText.Render(format.Percent(total.User*100)) + "   " +
		fg(colSystem).Render("■") + sMuted.Render(" system ") + sText.Render(format.Percent(total.System*100))
	if total.Nice > 0.001 {
		legend += "   " + fg(colNice).Render("■") + sMuted.Render(" nice ") + sText.Render(format.Percent(total.Nice*100))
	}
	body := []string{spread(legend, sFaint.Render(m.windowLabel(inner)), inner)}
	body = append(body, graph(m.cpuHist.last(inner), inner, l.graphH, heat)...)

	cellW := (inner - l.gutter - (l.coreCols-1)*2) / l.coreCols
	barW := max(3, cellW-8)
	nameW := l.gutter - 6
	for ci, c := range m.info.Clusters {
		for r := 0; r*l.coreCols < len(c.CPUs); r++ {
			var line strings.Builder
			if r == 0 {
				avg := 0.0
				if ci < len(s.Clusters) {
					avg = s.Clusters[ci].Busy()
				}
				line.WriteString(fg(clusterColor(ci)).Bold(true).Render(fit(c.Name, nameW)) + " " +
					fg(severity(avg)).Render(fitLeft(format.Percent(avg*100), 4)) + " ")
			} else {
				line.WriteString(strings.Repeat(" ", l.gutter))
			}
			for k := 0; k < l.coreCols; k++ {
				i := r*l.coreCols + k
				if i >= len(c.CPUs) {
					break
				}
				if k > 0 {
					line.WriteString("  ")
				}
				cpu := c.CPUs[i]
				var load metrics.CPULoad
				if cpu < len(s.Cores) {
					load = s.Cores[cpu]
				}
				line.WriteString(sMuted.Render(fitLeft(fmt.Sprint(cpu), 2)) + " " +
					stackedBar([]segment{{load.User, colUser}, {load.System, colSystem}, {load.Nice, colNice}}, barW) + " " +
					fg(severity(load.Busy())).Render(fitLeft(format.Percent(load.Busy()*100), 4)))
			}
			body = append(body, line.String())
		}
	}

	info := fg(severity(total.Busy())).Bold(true).Render(format.Percent(total.Busy()*100)) +
		sMuted.Render(fmt.Sprintf(" · %d cores", m.info.LogicalCPUs))
	return panel("CPU", info, body, w, h, false)
}

// -------------------------------------------------------------- Memory ---

func (m Model) memPanel(w, h int) string {
	s := m.snap.Memory
	inner := w - 4
	tot := float64(max(s.Total, 1))

	segs := []segment{
		{float64(s.App) / tot, colMemApp},
		{float64(s.Wired) / tot, colMemWired},
		{float64(s.Compressed) / tot, colMemCompressed},
		{float64(s.Cached) / tot, colMemCached},
	}
	half := inner / 2
	item := func(c lipgloss.Color, name string, v uint64, w int) string {
		return fit(fg(c).Render("■")+" "+sMuted.Render(name)+" "+sText.Render(format.Bytes(v)), w)
	}

	pc := cGreen
	switch s.Pressure {
	case metrics.PressureWarning:
		pc = cYellow
	case metrics.PressureCritical:
		pc = cRed
	}
	pressure := sMuted.Render("pressure ") + fg(pc).Render("● "+s.Pressure.String())
	if s.PressureAvailable >= 0 {
		pressure += sMuted.Render(fmt.Sprintf(" %d%% avail", s.PressureAvailable))
	}

	label := func(t string) string { return sMuted.Render(fit(t, 11)) }
	swapFrac := 0.0
	if s.SwapTotal > 0 {
		swapFrac = float64(s.SwapUsed) / float64(s.SwapTotal)
	}
	swapTxt := " " + sText.Render(format.Bytes(s.SwapUsed)) + sMuted.Render(" / "+format.Bytes(s.SwapTotal))
	swapBarW := max(4, inner-11-width(swapTxt))
	swapLine := label("Swap") + bar(swapFrac, swapBarW, severity(swapFrac)) + swapTxt
	if s.SwapTotal == 0 {
		swapLine = label("Swap") + sMuted.Render("none configured")
	}

	comp := sMuted.Render("empty")
	if m.info.OS == "linux" {
		comp = sMuted.Render("off or empty")
	}
	if s.Compressed > 0 {
		comp = sText.Render(format.Bytes(s.CompressedOriginal)) + sMuted.Render(" → ") +
			sText.Render(format.Bytes(s.Compressed)) +
			fg(colMemCompressed).Render(fmt.Sprintf("  %.1f×", float64(s.CompressedOriginal)/float64(s.Compressed)))
	}
	paging := sMuted.Render("faults ") + sText.Render(format.Count(s.FaultsPS)+"/s") +
		sMuted.Render(" · in ") + sText.Render(format.Count(s.PageinsPS)+"/s") +
		sMuted.Render(" · out ") + pagingColor(s.PageoutsPS).Render(format.Count(s.PageoutsPS)+"/s")

	lb := m.memLabels()
	body := []string{
		stackedBar(segs, inner),
		item(colMemApp, lb.app, s.App, half) + item(colMemWired, lb.wired, s.Wired, inner-half),
		item(colMemCompressed, lb.compressed, s.Compressed, half) + item(colMemCached, lb.cached, s.Cached, inner-half),
		fit(fg(cFaint).Render("■")+" "+sMuted.Render("Free")+" "+sText.Render(format.Bytes(s.Free)), half) + pressure,
		swapLine,
		label(lb.compressor) + comp,
		label("Paging") + paging,
	}
	if g := h - 2 - len(body); g >= 2 {
		body = append(body, graph(m.memHist.last(inner), inner, g, solid(colMemApp))...)
	}
	info := sText.Render(format.Bytes(s.Used)) + sMuted.Render(" / "+format.Bytes(s.Total))
	return panel("Memory", info, body, w, h, false)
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
	return sText
}

// ------------------------------------------------------------- Network ---

func (m Model) netPanel(w, h, g int) string {
	n := m.snap.Network
	inner := w - 4
	rx, _ := normalize(m.rxHist.last(inner), 16<<10)
	tx, _ := normalize(m.txHist.last(inner), 16<<10)
	rxPeak, txPeak := peak(m.rxHist.last(inner)), peak(m.txHist.last(inner))

	row := func(icon string, c lipgloss.Color, name string, v, peak float64, total uint64) string {
		left := fg(c).Bold(true).Render(icon) + " " + sMuted.Render(fit(name, 9)) + fg(c).Bold(true).Render(fitLeft(format.Rate(v), 12))
		right := sMuted.Render("peak ") + sSubtle.Render(format.Rate(peak)) + sMuted.Render(" · total ") + sSubtle.Render(format.Bytes(total))
		return spread(left, right, inner)
	}
	body := []string{row("↓", colRx, "Download", n.RxBps, rxPeak, n.RxTotal)}
	body = append(body, graph(rx, inner, g, solid(colRx))...)
	body = append(body, row("↑", colTx, "Upload", n.TxBps, txPeak, n.TxTotal))
	body = append(body, graph(tx, inner, g, solid(colTx))...)

	info := ""
	if len(n.Interfaces) > 0 {
		info = sSubtle.Render(n.Interfaces[0].Name)
		if len(n.Interfaces) > 1 {
			info += sMuted.Render(fmt.Sprintf(" +%d", len(n.Interfaces)-1))
		}
	}
	return panel("Network", info, body, w, h, false)
}

// ---------------------------------------------------------------- Disk ---

func (m Model) diskPanel(w, h, g int) string {
	d := m.snap.Disk
	inner := w - 4
	rd, _ := normalize(m.readHist.last(inner), 1<<20)
	wr, _ := normalize(m.wrHist.last(inner), 1<<20)

	row := func(icon string, c lipgloss.Color, name string, v, ops, lat float64) string {
		left := fg(c).Bold(true).Render(icon) + " " + sMuted.Render(fit(name, 9)) + fg(c).Bold(true).Render(fitLeft(format.Rate(v), 12))
		right := sSubtle.Render(format.Count(ops)) + sMuted.Render(" IOPS")
		if ops > 0 {
			right += sMuted.Render(" · ") + sSubtle.Render(fmt.Sprintf("%.2f ms", lat)) + sMuted.Render(" avg")
		}
		return spread(left, right, inner)
	}
	body := []string{row("R", colRead, "Read", d.ReadBps, d.ReadOps, d.ReadLatency)}
	body = append(body, graph(rd, inner, g, solid(colRead))...)
	body = append(body, row("W", colWrite, "Write", d.WriteBps, d.WriteOps, d.WriteLatency))
	body = append(body, graph(wr, inner, g, solid(colWrite))...)

	info := ""
	for _, v := range d.Volumes {
		if v.Mount == "/" && v.Total > 0 {
			f := float64(v.Used) / float64(v.Total)
			info = sMuted.Render("/ ") + fg(severity(f)).Render(format.Percent(f*100)) +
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
