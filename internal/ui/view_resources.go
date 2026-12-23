package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The resource tabs (Memory, Energy, Disk) follow Activity Monitor's idea:
// one resource per tab, with cards that explain it on top and every process
// ranked by it below. Network has no per-process table: neither macOS (only
// through private APIs) nor Linux (only through eBPF) attributes traffic to
// processes cheaply, so it shows interfaces instead.

func isResourceTab(t tab) bool { return t == tabMemory || t == tabEnergy || t == tabDisk }

var (
	memoryColumns = []colID{colPID, colOwner, colMem, colMemBar, colMemPct, colRSS, colFaults, colThreads, colCommand}
	energyColumns = []colID{colPID, colOwner, colPower, colPowerBar, colCPU, colIPC, colThreads, colTime, colCommand}
	diskColumns   = []colID{colPID, colOwner, colDiskRead, colDiskWrite, colDiskBar, colDiskReadTotal, colDiskWriteTotal, colCommand}
)

// resourceLayout splits the body of a resource tab into the cards on top
// and the process table below.
func (m Model) resourceLayout(w, bodyH int) (topH, tableH int) {
	topH, tableH = m.resourceLayoutBase(bodyH)
	if mid := m.midH(bodyH); mid > 0 {
		tableH -= mid + layout.GapY
	}
	return topH, tableH
}

// midH is the height of the row between a resource tab's top cards and its
// table, 0 when the tab has none or there is no room.
func (m Model) midH(bodyH int) int {
	switch m.tab {
	case tabMemory:
		return m.cacheCardH(bodyH)
	case tabEnergy:
		return m.energyMidH(bodyH)
	}
	return 0
}

// resourceLayoutBase is the split without a second row of cards.
func (m Model) resourceLayoutBase(bodyH int) (topH, tableH int) {
	topH = max(widget.CardChrome+4, min(18, bodyH*45/100))
	tableH = bodyH - topH - layout.GapY
	if tableH < widget.CardChrome+3 {
		return bodyH, 0
	}
	return topH, tableH
}

// resourceView stacks the top cards and the tab's process table.
func (m Model) resourceView(top string, title string, ids []colID, w, h int) string {
	_, tableH := m.resourceLayout(w, h)
	if tableH == 0 {
		return top
	}
	t := m.snap.Tasks
	info := style.S.Subtle.Render(fmt.Sprint(t.Processes)) + style.S.Muted.Render(" processes")
	return layout.Stack(top, m.renderTable(title, info, ids, w, tableH, "", false))
}

// sideBySide lays two cards out in a row, or stacks the first alone on a
// narrow terminal.
func sideBySide(w int, left, right func(w int) string) string {
	if w < 100 {
		return left(w)
	}
	ws := layout.Split(w, 0.5, 0.5)
	return layout.Row(left(ws[0]), right(ws[1]))
}

// kvRow is a muted label followed by a value.
func kvRow(label string, labelW int, value string) string {
	return style.S.Muted.Render(layout.Fit(label, labelW)) + value
}

// -------------------------------------------------------------- Memory ---

type memRow struct {
	color lipgloss.Color
	name  string
	value uint64
	note  string
}

func (m Model) memRows() []memRow {
	s := m.snap.Memory
	lb := m.memLabels()
	if m.info.OS == "linux" {
		return []memRow{
			{colMemApp, lb.app, s.App, "owned by processes"},
			{colMemWired, lb.wired, s.Wired, "slabs, page tables, stacks"},
			{colMemCompressed, lb.compressed, s.Compressed, "compressed swap in RAM"},
			{colMemCached, lb.cached, s.Cached, "page cache, reclaimable"},
			{style.C.Faint, "Free", s.Free, "unused"},
		}
	}
	return []memRow{
		{colMemApp, lb.app, s.App, "owned by processes"},
		{colMemWired, lb.wired, s.Wired, "pinned by the kernel"},
		{colMemCompressed, lb.compressed, s.Compressed, "compressed pages"},
		{colMemCached, lb.cached, s.Cached, "file cache, reclaimable"},
		{style.C.Faint, "Free", s.Free, "unused"},
	}
}

func pressureColor(p metrics.PressureLevel) lipgloss.Color {
	switch p {
	case metrics.PressureWarning:
		return style.C.Yellow
	case metrics.PressureCritical:
		return style.C.Red
	}
	return style.C.Green
}

func (m Model) viewMemory(w, h int) string {
	topH, _ := m.resourceLayout(w, h)
	top := sideBySide(w,
		func(w int) string { return m.memBreakdownCard(w, topH) },
		func(w int) string { return m.memPressureCard(w, topH) })
	if mid := m.cacheCardH(h); mid > 0 {
		top = layout.Stack(top, m.cacheCard(w, mid))
	}
	return m.resourceView(top, "Processes by memory", memoryColumns, w, h)
}

func (m Model) memBreakdownCard(w, h int) string {
	s := m.snap.Memory
	inner := widget.CardInner(w)
	tot := float64(max(s.Total, 1))
	head := style.S.Big.Render(format.Bytes(s.Used)) + style.S.Muted.Render("  of "+format.Bytes(s.Total)+" in use")
	pct := style.S.Subtle.Render(format.Percent(float64(s.Used) / tot * 100))

	rows := m.memRows()
	segs := make([]widget.Segment, 0, 4)
	for _, r := range rows[:4] {
		segs = append(segs, widget.Segment{Frac: float64(r.value) / tot, Color: r.color})
	}
	body := []string{layout.Spread(head, pct, inner), "", widget.StackedBar(segs, inner), ""}
	for _, r := range rows {
		line := style.Dot(r.color) + " " + style.S.Muted.Render(layout.Fit(r.name, 12)) + style.S.Text.Render(layout.FitLeft(format.Bytes(r.value), 10)) +
			"   " + style.S.Muted.Render(r.note)
		body = append(body, line)
	}
	return widget.Card("Memory", "", body, w, h, false)
}

func (m Model) memPressureCard(w, h int) string {
	s := m.snap.Memory
	inner := widget.CardInner(w)
	pc := pressureColor(s.Pressure)
	head := style.Dot(pc) + " " + style.S.Big.Render(s.Pressure.String())
	right := ""
	if s.PressureAvailable >= 0 {
		right = style.S.Subtle.Render(fmt.Sprintf("%d%%", s.PressureAvailable)) + style.S.Muted.Render(" available")
	}

	const lw = 13
	swap := style.S.Muted.Render("none configured")
	if s.SwapTotal > 0 {
		f := float64(s.SwapUsed) / float64(s.SwapTotal)
		txt := style.S.Subtle.Render(format.Bytes(s.SwapUsed)) + style.S.Muted.Render(" of "+format.Bytes(s.SwapTotal))
		swap = widget.Bar(f, max(6, min(20, inner-lw-layout.Width(txt)-2)), style.Severity(f)) + "  " + txt
	}
	lb := m.memLabels()
	comp := style.S.Muted.Render("empty")
	if s.Compressed > 0 {
		comp = style.S.Subtle.Render(format.Bytes(s.CompressedOriginal)) + style.S.Muted.Render(" → ") +
			style.S.Subtle.Render(format.Bytes(s.Compressed)) +
			style.FG(colMemCompressed).Render(fmt.Sprintf("   %.1f×", float64(s.CompressedOriginal)/float64(s.Compressed)))
	}
	rate := func(v float64, unit string) string {
		return style.S.Subtle.Render(format.Count(v)) + style.S.Muted.Render(unit)
	}
	sep := style.S.Faint.Render("  ·  ")
	stats := []string{
		kvRow("Swap", lw, swap),
		kvRow(lb.compressor, lw, comp),
		kvRow("Paging", lw, rate(s.FaultsPS, " faults/s")+sep+rate(s.PageinsPS, " in/s")+sep+
			pagingColor(s.PageoutsPS).Render(format.Count(s.PageoutsPS))+style.S.Muted.Render(" out/s")),
	}
	if l := m.limits(); l != nil && l.MemLimit > 0 {
		f := l.MemFraction()
		txt := style.S.Subtle.Render(format.Bytes(l.MemUsed)) + style.S.Muted.Render(" of "+format.Bytes(l.MemLimit))
		stats = append([]string{kvRow("Limit", lw, widget.Bar(f, max(6, min(20, inner-lw-layout.Width(txt)-2)), style.Severity(f))+"  "+txt)}, stats...)
	}
	if m.info.OS == "darwin" {
		stats = append(stats, kvRow("Compression", lw, rate(s.CompressionsPS, " compressed/s")+sep+rate(s.DecompressionsPS, " decompressed/s")))
	} else {
		stats = append(stats, kvRow("Swapping", lw, rate(s.SwapinsPS, " in/s")+sep+rate(s.SwapoutsPS, " out/s")))
	}

	body := []string{layout.Spread(head, right, inner), ""}
	if g := widget.CardBody(h) - len(body) - 1 - len(stats); g >= 1 {
		body = append(body, widget.Graph(m.pressHist.Last(inner), inner, g, widget.Solid(pc))...)
		body = append(body, "")
	}
	body = append(body, stats...)
	return widget.Card("Pressure", style.S.Muted.Render(m.windowLabel(inner)), body, w, h, false)
}

// -------------------------------------------------------------- Energy ---

func (m Model) viewEnergy(w, h int) string {
	topH, _ := m.resourceLayout(w, h)
	hw := m.snap.Power != nil
	var top string
	switch {
	case m.info.Caps.ProcEnergy:
		top = sideBySide(w,
			func(w int) string { return m.powerCard(w, topH) },
			func(w int) string { return m.powerShareCard(w, topH) })
	case hw:
		top = sideBySide(w,
			func(w int) string { return m.powerCard(w, topH) },
			func(w int) string { return m.noEnergyCard(w, topH) })
	default:
		top = m.noEnergyCard(w, topH)
	}
	if mid := m.energyMidH(h); mid > 0 {
		top = layout.Stack(top, m.energyMid(w, mid))
	}
	title := "Processes by power"
	if !m.info.Caps.ProcEnergy {
		title = "Processes by CPU time"
	}
	return m.resourceView(top, title, energyColumns, w, h)
}

// domainColor gives each hardware power domain a stable colour.
func domainColor(name string) lipgloss.Color {
	switch {
	case name == "CPU" || name == "Cores" || strings.HasPrefix(name, "Package"):
		return style.C.Blue
	case name == "GPU" || name == "Graphics":
		return style.C.Purple
	case name == "ANE":
		return style.C.Teal
	case name == "DRAM":
		return style.C.Yellow
	}
	return style.C.Muted
}

// powerCard shows total power over time. With hardware meters (SMC, IOReport
// or RAPL) the headline is what the machine draws; otherwise it is the sum
// of what the kernel bills to processes.
func (m Model) powerCard(w, h int) string {
	inner := widget.CardInner(w)
	hist := m.powerHist.Last(inner)
	now := m.powerHist.Latest()
	avg, pk := 0.0, 0.0
	for _, v := range hist {
		avg += v
		pk = max(pk, v)
	}
	if len(hist) > 0 {
		avg /= float64(len(hist))
	}
	pw := m.snap.Power
	scope := "across all processes"
	if pw != nil {
		scope = "whole package"
		if _, ok := pw.Watts("System"); ok {
			scope = "whole machine"
		} else if _, ok := pw.Watts("Platform"); ok {
			scope = "whole platform"
		}
	}
	head := style.S.Big.Render(fmt.Sprintf("%.2f W", now)) + style.S.Muted.Render("  "+scope)
	right := style.S.Muted.Render("avg ") + style.S.Subtle.Render(fmt.Sprintf("%.2f W", avg)) + style.S.Faint.Render("  ·  ") +
		style.S.Muted.Render("peak ") + style.S.Subtle.Render(fmt.Sprintf("%.2f W", pk))

	var foot []string
	if pw != nil {
		var parts []string
		for _, d := range pw.Domains {
			if d.Name == "System" || d.Name == "Platform" {
				continue
			}
			parts = append(parts, style.Dot(domainColor(d.Name))+" "+style.S.Muted.Render(d.Name+" ")+style.S.Subtle.Render(fmt.Sprintf("%.2f W", d.Watts)))
		}
		if g := m.snap.GPU; g != nil {
			parts = append(parts, style.S.Muted.Render("GPU busy ")+style.S.Subtle.Render(format.Percent(g.Util*100)))
		}
		if len(parts) > 0 {
			foot = append(foot, strings.Join(parts, "   "))
		}
	}
	foot = append(foot, kvRow("Energy used", 13, style.S.Subtle.Render(energyText(m.energyJ))+style.S.Muted.Render(" since pulse started")))
	switch {
	case pw != nil && m.info.Caps.ProcEnergy:
		foot = append(foot, kvRow("Processes", 13, style.S.Subtle.Render(fmt.Sprintf("%.2f W", m.procWatts))+
			style.S.Muted.Render(" billed to processes by the kernel")))
	case pw == nil:
		foot = append(foot, style.S.Muted.Render("Estimated by the kernel from CPU and GPU activity."))
	}
	if pw != nil {
		foot = append(foot, style.S.Muted.Render(powerSourceNote(m.info.OS, pw)))
	}

	body := []string{layout.Spread(head, right, inner), ""}
	if g := widget.CardBody(h) - len(body) - 1 - len(foot); g >= 1 {
		norm, _ := widget.Normalize(hist, 1)
		body = append(body, widget.Graph(norm, inner, g, widget.Solid(style.C.Yellow))...)
		body = append(body, "")
	}
	body = append(body, foot...)
	return widget.Card("Power", style.S.Muted.Render(m.windowLabel(inner)), body, w, h, false)
}

// powerSourceNote says which meter the power figures come from.
func powerSourceNote(goos string, pw *metrics.PowerSnapshot) string {
	if goos == "darwin" {
		if _, ok := pw.Watts("System"); ok {
			return "Measured by the SMC at the power supply; parts from IOReport."
		}
		return "Measured by the chip's energy counters (IOReport)."
	}
	return "Measured by the CPU's RAPL energy counters."
}

// energyText shows joules in the most readable unit.
func energyText(j float64) string {
	switch {
	case j >= 3600:
		return fmt.Sprintf("%.2f Wh", j/3600)
	case j >= 1:
		return fmt.Sprintf("%.0f J", j)
	}
	return fmt.Sprintf("%.2f J", j)
}

func (m Model) powerShareCard(w, h int) string {
	inner := widget.CardInner(w)
	procs := make([]*metrics.Process, 0, len(m.snap.Processes))
	total := 0.0
	for i := range m.snap.Processes {
		p := &m.snap.Processes[i]
		if p.PowerW > 0 {
			procs = append(procs, p)
			total += p.PowerW
		}
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].PowerW > procs[j].PowerW })

	body := []string{style.S.Big.Render("Where the power goes"), ""}
	if total <= 0 {
		body = append(body, style.S.Muted.Render("No energy measured yet."))
		return widget.Card("Top consumers", "", body, w, h, false)
	}
	n := min(len(procs), len(shareColors), max(1, widget.CardBody(h)-5))
	segs := make([]widget.Segment, 0, n)
	rest := total
	for i := 0; i < n; i++ {
		segs = append(segs, widget.Segment{Frac: procs[i].PowerW / total, Color: shareColors[i]})
		rest -= procs[i].PowerW
	}
	body = append(body, widget.StackedBar(segs, inner), "")
	for i := 0; i < n; i++ {
		p := procs[i]
		name, _ := commandParts(p)
		body = append(body, style.Dot(shareColors[i])+" "+style.S.Text.Render(layout.Fit(name, max(10, inner-22)))+
			style.S.Subtle.Render(layout.FitLeft(fmt.Sprintf("%.2f W", p.PowerW), 9))+
			style.S.Muted.Render(layout.FitLeft(format.Percent(p.PowerW/total*100), 8)))
	}
	if rest > 0.005 {
		body = append(body, style.Dot(style.C.Faint)+" "+style.S.Muted.Render(layout.Fit(fmt.Sprintf("%d others", len(procs)-n), max(10, inner-22)))+
			style.S.Subtle.Render(layout.FitLeft(fmt.Sprintf("%.2f W", rest), 9))+
			style.S.Muted.Render(layout.FitLeft(format.Percent(rest/total*100), 8)))
	}
	return widget.Card("Top consumers", "", body, w, h, false)
}

func (m Model) noEnergyCard(w, h int) string {
	inner := widget.CardInner(w)
	text := []string{
		"Linux does not attribute energy to individual processes, so there is no per-process power column here.",
		"CPU time is the main driver of a process's energy use, so the table below ranks processes by it.",
	}
	if m.snap.Power == nil {
		text = append(text, "Whole-package power comes from the CPU's RAPL counters (/sys/class/powercap). "+
			"Most distributions let only root read them since CVE-2020-8694: run pulse with sudo to see it.")
	}
	body := []string{style.S.Big.Render("Energy is not reported per process on Linux"), ""}
	for i, t := range text {
		if i > 0 {
			body = append(body, "")
		}
		for _, l := range format.Wrap(t, min(inner, 100)) {
			body = append(body, style.S.Subtle.Render(l))
		}
	}
	return widget.Card("Energy", "", body, w, h, false)
}

// ---------------------------------------------------------------- Disk ---

func (m Model) viewDisk(w, h int) string {
	topH, _ := m.resourceLayout(w, h)
	top := sideBySide(w,
		func(w int) string { return m.diskThroughputCard(w, topH) },
		func(w int) string { return m.diskOpsCard(w, topH) })
	return m.resourceView(top, "Processes by disk activity", diskColumns, w, h)
}

func (m Model) diskThroughputCard(w, h int) string {
	d := m.snap.Disk
	inner := widget.CardInner(w)
	g := max(1, (widget.CardBody(h)-3)/2)
	rd, _ := widget.Normalize(m.readHist.Last(inner), 1<<20)
	wr, _ := widget.Normalize(m.wrHist.Last(inner), 1<<20)
	total := func(t uint64) string {
		return style.S.Muted.Render("since boot ") + style.S.Subtle.Render(format.Bytes(t))
	}
	body := []string{ioRow("↓", colRead, "Read", d.ReadBps, total(d.ReadTotal), inner)}
	body = append(body, widget.Graph(rd, inner, g, widget.Solid(colRead))...)
	body = append(body, "", ioRow("↑", colWrite, "Write", d.WriteBps, total(d.WriteTotal), inner))
	body = append(body, widget.Graph(wr, inner, g, widget.Solid(colWrite))...)
	return widget.Card("Throughput", style.S.Muted.Render(m.windowLabel(inner)), body, w, h, false)
}

func (m Model) diskOpsCard(w, h int) string {
	d := m.snap.Disk
	inner := widget.CardInner(w)
	op := func(icon string, c lipgloss.Color, name string, ops, lat, bps float64) string {
		s := style.FG(c).Render(icon) + " " + style.S.Muted.Render(layout.Fit(name, 8)) +
			style.S.Text.Render(layout.FitLeft(format.Count(ops), 6)) + style.S.Muted.Render(" IOPS")
		if ops > 0 {
			s += style.S.Faint.Render("  ·  ") + style.S.Subtle.Render(fmt.Sprintf("%.2f ms", lat)) +
				style.S.Faint.Render("  ·  ") + style.S.Subtle.Render(format.Bytes(uint64(bps/ops))) + style.S.Muted.Render("/op")
		}
		return s
	}
	body := []string{
		op("↓", colRead, "Read", d.ReadOps, d.ReadLatency, d.ReadBps),
		op("↑", colWrite, "Write", d.WriteOps, d.WriteLatency, d.WriteBps),
		"",
		style.S.Title.Render("Volumes"),
	}
	vols := append([]metrics.FSUsage(nil), d.Volumes...)
	sort.SliceStable(vols, func(i, j int) bool { return vols[i].Total > vols[j].Total })
	mountW := 14
	for _, v := range vols {
		if v.Total == 0 {
			continue
		}
		f := float64(v.Used) / float64(v.Total)
		txt := style.S.Subtle.Render(format.Percent(f*100)) + style.S.Muted.Render("  "+format.Bytes(v.Used)+" of "+format.Bytes(v.Total))
		barW := max(6, min(24, inner-mountW-layout.Width(txt)-4))
		body = append(body, style.S.Text.Render(layout.Fit(v.Mount, mountW))+widget.Bar(f, barW, style.Severity(f))+"  "+txt)
	}
	if len(vols) == 0 {
		body = append(body, style.S.Muted.Render("no volumes reported"))
	}
	return widget.Card("Operations", "", body, w, h, false)
}

// ------------------------------------------------------------- Network ---

func (m Model) viewNetwork(w, h int) string {
	n := m.snap.Network
	ifH := min(widget.CardChrome+3+len(n.Interfaces)+2, max(widget.CardChrome+4, h/2))
	topH := h - layout.GapY - ifH
	if topH < widget.CardChrome+5 {
		topH, ifH = h, 0
	}
	top := sideBySide(w,
		func(w int) string { return m.netThroughputCard(w, topH) },
		func(w int) string { return m.netPacketsCard(w, topH) })
	if ifH == 0 {
		return top
	}
	return layout.Stack(top, m.interfacesCard(w, ifH))
}

func (m Model) netThroughputCard(w, h int) string {
	n := m.snap.Network
	inner := widget.CardInner(w)
	g := max(1, (widget.CardBody(h)-3)/2)
	rx, _ := widget.Normalize(m.rxHist.Last(inner), 16<<10)
	tx, _ := widget.Normalize(m.txHist.Last(inner), 16<<10)
	pk := func(r *widget.Ring) string {
		return style.S.Muted.Render("peak ") + style.S.Subtle.Render(format.Rate(peak(r.Last(inner))))
	}
	body := []string{ioRow("↓", colRx, "Download", n.RxBps, pk(m.rxHist), inner)}
	body = append(body, widget.Graph(rx, inner, g, widget.Solid(colRx))...)
	body = append(body, "", ioRow("↑", colTx, "Upload", n.TxBps, pk(m.txHist), inner))
	body = append(body, widget.Graph(tx, inner, g, widget.Solid(colTx))...)
	return widget.Card("Throughput", style.S.Muted.Render(m.windowLabel(inner)), body, w, h, false)
}

func (m Model) netPacketsCard(w, h int) string {
	n := m.snap.Network
	const lw = 13
	avg := func(bps, pps float64) string {
		if pps <= 0 {
			return style.S.Faint.Render("·")
		}
		return style.S.Subtle.Render(format.Bytes(uint64(bps / pps)))
	}
	body := []string{
		style.S.Title.Render("Packets"),
		"",
		kvRow("Received", lw, style.S.Text.Render(format.Count(n.RxPps)+"/s")+style.S.Muted.Render("   avg ")+avg(n.RxBps, n.RxPps)+style.S.Muted.Render(" each")),
		kvRow("Sent", lw, style.S.Text.Render(format.Count(n.TxPps)+"/s")+style.S.Muted.Render("   avg ")+avg(n.TxBps, n.TxPps)+style.S.Muted.Render(" each")),
		"",
		style.S.Title.Render("Since boot"),
		"",
		kvRow("Received", lw, style.S.Text.Render(format.Bytes(n.RxTotal))),
		kvRow("Sent", lw, style.S.Text.Render(format.Bytes(n.TxTotal))),
		"",
		style.S.Muted.Render("Ethernet frames carry up to 1500 B;"),
		style.S.Muted.Render("small averages mean chatty traffic."),
	}
	return widget.Card("Traffic", "", body, w, h, false)
}

func (m Model) interfacesCard(w, h int) string {
	n := m.snap.Network
	inner := widget.CardInner(w)
	const nameW, rateW, totW = 12, 12, 11
	barW := max(6, min(30, inner-nameW-2*rateW-2*totW-8))
	header := style.S.Muted.Render(layout.Fit("INTERFACE", nameW) + layout.FitLeft("↓ RATE", rateW) + layout.FitLeft("↑ RATE", rateW) + "  " +
		layout.Fit("", barW) + "  " + layout.FitLeft("RECEIVED", totW) + layout.FitLeft("SENT", totW))
	busiest := 0.0
	for _, i := range n.Interfaces {
		busiest = max(busiest, i.RxBps+i.TxBps)
	}
	body := []string{header}
	for _, i := range n.Interfaces {
		var b string
		if busiest > 0 {
			b = widget.StackedBar([]widget.Segment{{Frac: i.RxBps / busiest, Color: colRx}, {Frac: i.TxBps / busiest, Color: colTx}}, barW)
		} else {
			b = style.S.Faint.Render(strings.Repeat(style.BarFull, barW))
		}
		body = append(body, style.S.Text.Render(layout.Fit(i.Name, nameW))+
			style.S.Subtle.Render(layout.FitLeft(format.Rate(i.RxBps), rateW))+style.S.Subtle.Render(layout.FitLeft(format.Rate(i.TxBps), rateW))+"  "+
			b+"  "+style.S.Muted.Render(layout.FitLeft(format.Bytes(i.RxTotal), totW))+style.S.Muted.Render(layout.FitLeft(format.Bytes(i.TxTotal), totW)))
	}
	if len(n.Interfaces) == 0 {
		body = append(body, style.S.Muted.Render("no active interfaces"))
	}
	body = append(body, "", style.S.Muted.Render("Per-process traffic isn't shown: macOS exposes it only through private APIs, Linux only through eBPF."))
	return widget.Card("Interfaces", style.S.Muted.Render("busiest first"), body, w, h, false)
}
