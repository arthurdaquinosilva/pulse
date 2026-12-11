package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/format"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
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
	topH = max(cardChrome+4, min(18, bodyH*45/100))
	tableH = bodyH - topH - gapY
	if tableH < cardChrome+3 {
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
	info := sSubtle.Render(fmt.Sprint(t.Processes)) + sMuted.Render(" processes")
	return stackV(top, m.renderTable(title, info, ids, w, tableH, "", false))
}

// sideBySide lays two cards out in a row, or stacks the first alone on a
// narrow terminal.
func sideBySide(w int, left, right func(w int) string) string {
	if w < 100 {
		return left(w)
	}
	ws := split(w, 0.5, 0.5)
	return row(left(ws[0]), right(ws[1]))
}

// kvRow is a muted label followed by a value.
func kvRow(label string, labelW int, value string) string {
	return sMuted.Render(fit(label, labelW)) + value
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
			{cFaint, "Free", s.Free, "unused"},
		}
	}
	return []memRow{
		{colMemApp, lb.app, s.App, "owned by processes"},
		{colMemWired, lb.wired, s.Wired, "pinned by the kernel"},
		{colMemCompressed, lb.compressed, s.Compressed, "compressed pages"},
		{colMemCached, lb.cached, s.Cached, "file cache, reclaimable"},
		{cFaint, "Free", s.Free, "unused"},
	}
}

func pressureColor(p metrics.PressureLevel) lipgloss.Color {
	switch p {
	case metrics.PressureWarning:
		return cYellow
	case metrics.PressureCritical:
		return cRed
	}
	return cGreen
}

func (m Model) viewMemory(w, h int) string {
	topH, _ := m.resourceLayout(w, h)
	top := sideBySide(w,
		func(w int) string { return m.memBreakdownCard(w, topH) },
		func(w int) string { return m.memPressureCard(w, topH) })
	return m.resourceView(top, "Processes by memory", memoryColumns, w, h)
}

func (m Model) memBreakdownCard(w, h int) string {
	s := m.snap.Memory
	inner := cardInner(w)
	tot := float64(max(s.Total, 1))
	head := sBig.Render(format.Bytes(s.Used)) + sMuted.Render("  of "+format.Bytes(s.Total)+" in use")
	pct := sSubtle.Render(format.Percent(float64(s.Used) / tot * 100))

	rows := m.memRows()
	segs := make([]segment, 0, 4)
	for _, r := range rows[:4] {
		segs = append(segs, segment{float64(r.value) / tot, r.color})
	}
	body := []string{spread(head, pct, inner), "", stackedBar(segs, inner), ""}
	for _, r := range rows {
		line := dot(r.color) + " " + sMuted.Render(fit(r.name, 12)) + sText.Render(fitLeft(format.Bytes(r.value), 10)) +
			"   " + sMuted.Render(r.note)
		body = append(body, line)
	}
	return panel("Memory", "", body, w, h, false)
}

func (m Model) memPressureCard(w, h int) string {
	s := m.snap.Memory
	inner := cardInner(w)
	pc := pressureColor(s.Pressure)
	head := dot(pc) + " " + sBig.Render(s.Pressure.String())
	right := ""
	if s.PressureAvailable >= 0 {
		right = sSubtle.Render(fmt.Sprintf("%d%%", s.PressureAvailable)) + sMuted.Render(" available")
	}

	const lw = 13
	swap := sMuted.Render("none configured")
	if s.SwapTotal > 0 {
		f := float64(s.SwapUsed) / float64(s.SwapTotal)
		txt := sSubtle.Render(format.Bytes(s.SwapUsed)) + sMuted.Render(" of "+format.Bytes(s.SwapTotal))
		swap = bar(f, max(6, min(20, inner-lw-width(txt)-2)), severity(f)) + "  " + txt
	}
	lb := m.memLabels()
	comp := sMuted.Render("empty")
	if s.Compressed > 0 {
		comp = sSubtle.Render(format.Bytes(s.CompressedOriginal)) + sMuted.Render(" → ") +
			sSubtle.Render(format.Bytes(s.Compressed)) +
			fg(colMemCompressed).Render(fmt.Sprintf("   %.1f×", float64(s.CompressedOriginal)/float64(s.Compressed)))
	}
	rate := func(v float64, unit string) string {
		return sSubtle.Render(format.Count(v)) + sMuted.Render(unit)
	}
	sep := sFaint.Render("  ·  ")
	stats := []string{
		kvRow("Swap", lw, swap),
		kvRow(lb.compressor, lw, comp),
		kvRow("Paging", lw, rate(s.FaultsPS, " faults/s")+sep+rate(s.PageinsPS, " in/s")+sep+
			pagingColor(s.PageoutsPS).Render(format.Count(s.PageoutsPS))+sMuted.Render(" out/s")),
	}
	if l := m.limits(); l != nil && l.MemLimit > 0 {
		f := l.MemFraction()
		txt := sSubtle.Render(format.Bytes(l.MemUsed)) + sMuted.Render(" of "+format.Bytes(l.MemLimit))
		stats = append([]string{kvRow("Limit", lw, bar(f, max(6, min(20, inner-lw-width(txt)-2)), severity(f))+"  "+txt)}, stats...)
	}
	if m.info.OS == "darwin" {
		stats = append(stats, kvRow("Compression", lw, rate(s.CompressionsPS, " compressed/s")+sep+rate(s.DecompressionsPS, " decompressed/s")))
	} else {
		stats = append(stats, kvRow("Swapping", lw, rate(s.SwapinsPS, " in/s")+sep+rate(s.SwapoutsPS, " out/s")))
	}

	body := []string{spread(head, right, inner), ""}
	if g := cardBody(h) - len(body) - 1 - len(stats); g >= 1 {
		body = append(body, graph(m.pressHist.last(inner), inner, g, solid(pc))...)
		body = append(body, "")
	}
	body = append(body, stats...)
	return panel("Pressure", sMuted.Render(m.windowLabel(inner)), body, w, h, false)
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
		return cBlue
	case name == "GPU" || name == "Graphics":
		return cPurple
	case name == "ANE":
		return cTeal
	case name == "DRAM":
		return cYellow
	}
	return cMuted
}

// powerCard shows total power over time. With hardware meters (SMC, IOReport
// or RAPL) the headline is what the machine draws; otherwise it is the sum
// of what the kernel bills to processes.
func (m Model) powerCard(w, h int) string {
	inner := cardInner(w)
	hist := m.powerHist.last(inner)
	now := m.powerHist.latest()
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
	head := sBig.Render(fmt.Sprintf("%.2f W", now)) + sMuted.Render("  "+scope)
	right := sMuted.Render("avg ") + sSubtle.Render(fmt.Sprintf("%.2f W", avg)) + sFaint.Render("  ·  ") +
		sMuted.Render("peak ") + sSubtle.Render(fmt.Sprintf("%.2f W", pk))

	var foot []string
	if pw != nil {
		var parts []string
		for _, d := range pw.Domains {
			if d.Name == "System" || d.Name == "Platform" {
				continue
			}
			parts = append(parts, dot(domainColor(d.Name))+" "+sMuted.Render(d.Name+" ")+sSubtle.Render(fmt.Sprintf("%.2f W", d.Watts)))
		}
		if g := m.snap.GPU; g != nil {
			parts = append(parts, sMuted.Render("GPU busy ")+sSubtle.Render(format.Percent(g.Util*100)))
		}
		if len(parts) > 0 {
			foot = append(foot, strings.Join(parts, "   "))
		}
	}
	foot = append(foot, kvRow("Energy used", 13, sSubtle.Render(energyText(m.energyJ))+sMuted.Render(" since pulse started")))
	switch {
	case pw != nil && m.info.Caps.ProcEnergy:
		foot = append(foot, kvRow("Processes", 13, sSubtle.Render(fmt.Sprintf("%.2f W", m.procWatts))+
			sMuted.Render(" billed to processes by the kernel")))
	case pw == nil:
		foot = append(foot, sMuted.Render("Estimated by the kernel from CPU and GPU activity."))
	}
	if pw != nil {
		foot = append(foot, sMuted.Render(powerSourceNote(m.info.OS, pw)))
	}

	body := []string{spread(head, right, inner), ""}
	if g := cardBody(h) - len(body) - 1 - len(foot); g >= 1 {
		norm, _ := normalize(hist, 1)
		body = append(body, graph(norm, inner, g, solid(cYellow))...)
		body = append(body, "")
	}
	body = append(body, foot...)
	return panel("Power", sMuted.Render(m.windowLabel(inner)), body, w, h, false)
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
	inner := cardInner(w)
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

	body := []string{sBig.Render("Where the power goes"), ""}
	if total <= 0 {
		body = append(body, sMuted.Render("No energy measured yet."))
		return panel("Top consumers", "", body, w, h, false)
	}
	n := min(len(procs), len(shareColors), max(1, cardBody(h)-5))
	segs := make([]segment, 0, n)
	rest := total
	for i := 0; i < n; i++ {
		segs = append(segs, segment{procs[i].PowerW / total, shareColors[i]})
		rest -= procs[i].PowerW
	}
	body = append(body, stackedBar(segs, inner), "")
	for i := 0; i < n; i++ {
		p := procs[i]
		name, _ := commandParts(p)
		body = append(body, dot(shareColors[i])+" "+sText.Render(fit(name, max(10, inner-22)))+
			sSubtle.Render(fitLeft(fmt.Sprintf("%.2f W", p.PowerW), 9))+
			sMuted.Render(fitLeft(format.Percent(p.PowerW/total*100), 8)))
	}
	if rest > 0.005 {
		body = append(body, dot(cFaint)+" "+sMuted.Render(fit(fmt.Sprintf("%d others", len(procs)-n), max(10, inner-22)))+
			sSubtle.Render(fitLeft(fmt.Sprintf("%.2f W", rest), 9))+
			sMuted.Render(fitLeft(format.Percent(rest/total*100), 8)))
	}
	return panel("Top consumers", "", body, w, h, false)
}

func (m Model) noEnergyCard(w, h int) string {
	inner := cardInner(w)
	text := []string{
		"Linux does not attribute energy to individual processes, so there is no per-process power column here.",
		"CPU time is the main driver of a process's energy use, so the table below ranks processes by it.",
	}
	if m.snap.Power == nil {
		text = append(text, "Whole-package power comes from the CPU's RAPL counters (/sys/class/powercap). "+
			"Most distributions let only root read them since CVE-2020-8694: run pulse with sudo to see it.")
	}
	body := []string{sBig.Render("Energy is not reported per process on Linux"), ""}
	for i, t := range text {
		if i > 0 {
			body = append(body, "")
		}
		for _, l := range format.Wrap(t, min(inner, 100)) {
			body = append(body, sSubtle.Render(l))
		}
	}
	return panel("Energy", "", body, w, h, false)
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
	inner := cardInner(w)
	g := max(1, (cardBody(h)-3)/2)
	rd, _ := normalize(m.readHist.last(inner), 1<<20)
	wr, _ := normalize(m.wrHist.last(inner), 1<<20)
	total := func(t uint64) string {
		return sMuted.Render("since boot ") + sSubtle.Render(format.Bytes(t))
	}
	body := []string{ioRow("↓", colRead, "Read", d.ReadBps, total(d.ReadTotal), inner)}
	body = append(body, graph(rd, inner, g, solid(colRead))...)
	body = append(body, "", ioRow("↑", colWrite, "Write", d.WriteBps, total(d.WriteTotal), inner))
	body = append(body, graph(wr, inner, g, solid(colWrite))...)
	return panel("Throughput", sMuted.Render(m.windowLabel(inner)), body, w, h, false)
}

func (m Model) diskOpsCard(w, h int) string {
	d := m.snap.Disk
	inner := cardInner(w)
	op := func(icon string, c lipgloss.Color, name string, ops, lat, bps float64) string {
		s := fg(c).Render(icon) + " " + sMuted.Render(fit(name, 8)) +
			sText.Render(fitLeft(format.Count(ops), 6)) + sMuted.Render(" IOPS")
		if ops > 0 {
			s += sFaint.Render("  ·  ") + sSubtle.Render(fmt.Sprintf("%.2f ms", lat)) +
				sFaint.Render("  ·  ") + sSubtle.Render(format.Bytes(uint64(bps/ops))) + sMuted.Render("/op")
		}
		return s
	}
	body := []string{
		op("↓", colRead, "Read", d.ReadOps, d.ReadLatency, d.ReadBps),
		op("↑", colWrite, "Write", d.WriteOps, d.WriteLatency, d.WriteBps),
		"",
		sTitle.Render("Volumes"),
	}
	vols := append([]metrics.FSUsage(nil), d.Volumes...)
	sort.SliceStable(vols, func(i, j int) bool { return vols[i].Total > vols[j].Total })
	mountW := 14
	for _, v := range vols {
		if v.Total == 0 {
			continue
		}
		f := float64(v.Used) / float64(v.Total)
		txt := sSubtle.Render(format.Percent(f*100)) + sMuted.Render("  "+format.Bytes(v.Used)+" of "+format.Bytes(v.Total))
		barW := max(6, min(24, inner-mountW-width(txt)-4))
		body = append(body, sText.Render(fit(v.Mount, mountW))+bar(f, barW, severity(f))+"  "+txt)
	}
	if len(vols) == 0 {
		body = append(body, sMuted.Render("no volumes reported"))
	}
	return panel("Operations", "", body, w, h, false)
}

// ------------------------------------------------------------- Network ---

func (m Model) viewNetwork(w, h int) string {
	n := m.snap.Network
	ifH := min(cardChrome+3+len(n.Interfaces)+2, max(cardChrome+4, h/2))
	topH := h - gapY - ifH
	if topH < cardChrome+5 {
		topH, ifH = h, 0
	}
	top := sideBySide(w,
		func(w int) string { return m.netThroughputCard(w, topH) },
		func(w int) string { return m.netPacketsCard(w, topH) })
	if ifH == 0 {
		return top
	}
	return stackV(top, m.interfacesCard(w, ifH))
}

func (m Model) netThroughputCard(w, h int) string {
	n := m.snap.Network
	inner := cardInner(w)
	g := max(1, (cardBody(h)-3)/2)
	rx, _ := normalize(m.rxHist.last(inner), 16<<10)
	tx, _ := normalize(m.txHist.last(inner), 16<<10)
	pk := func(r *ring) string {
		return sMuted.Render("peak ") + sSubtle.Render(format.Rate(peak(r.last(inner))))
	}
	body := []string{ioRow("↓", colRx, "Download", n.RxBps, pk(m.rxHist), inner)}
	body = append(body, graph(rx, inner, g, solid(colRx))...)
	body = append(body, "", ioRow("↑", colTx, "Upload", n.TxBps, pk(m.txHist), inner))
	body = append(body, graph(tx, inner, g, solid(colTx))...)
	return panel("Throughput", sMuted.Render(m.windowLabel(inner)), body, w, h, false)
}

func (m Model) netPacketsCard(w, h int) string {
	n := m.snap.Network
	const lw = 13
	avg := func(bps, pps float64) string {
		if pps <= 0 {
			return sFaint.Render("·")
		}
		return sSubtle.Render(format.Bytes(uint64(bps / pps)))
	}
	body := []string{
		sTitle.Render("Packets"),
		"",
		kvRow("Received", lw, sText.Render(format.Count(n.RxPps)+"/s")+sMuted.Render("   avg ")+avg(n.RxBps, n.RxPps)+sMuted.Render(" each")),
		kvRow("Sent", lw, sText.Render(format.Count(n.TxPps)+"/s")+sMuted.Render("   avg ")+avg(n.TxBps, n.TxPps)+sMuted.Render(" each")),
		"",
		sTitle.Render("Since boot"),
		"",
		kvRow("Received", lw, sText.Render(format.Bytes(n.RxTotal))),
		kvRow("Sent", lw, sText.Render(format.Bytes(n.TxTotal))),
		"",
		sMuted.Render("Ethernet frames carry up to 1500 B;"),
		sMuted.Render("small averages mean chatty traffic."),
	}
	return panel("Traffic", "", body, w, h, false)
}

func (m Model) interfacesCard(w, h int) string {
	n := m.snap.Network
	inner := cardInner(w)
	const nameW, rateW, totW = 12, 12, 11
	barW := max(6, min(30, inner-nameW-2*rateW-2*totW-8))
	header := sMuted.Render(fit("INTERFACE", nameW) + fitLeft("↓ RATE", rateW) + fitLeft("↑ RATE", rateW) + "  " +
		fit("", barW) + "  " + fitLeft("RECEIVED", totW) + fitLeft("SENT", totW))
	busiest := 0.0
	for _, i := range n.Interfaces {
		busiest = max(busiest, i.RxBps+i.TxBps)
	}
	body := []string{header}
	for _, i := range n.Interfaces {
		var b string
		if busiest > 0 {
			b = stackedBar([]segment{{i.RxBps / busiest, colRx}, {i.TxBps / busiest, colTx}}, barW)
		} else {
			b = sFaint.Render(strings.Repeat(barFull, barW))
		}
		body = append(body, sText.Render(fit(i.Name, nameW))+
			sSubtle.Render(fitLeft(format.Rate(i.RxBps), rateW))+sSubtle.Render(fitLeft(format.Rate(i.TxBps), rateW))+"  "+
			b+"  "+sMuted.Render(fitLeft(format.Bytes(i.RxTotal), totW))+sMuted.Render(fitLeft(format.Bytes(i.TxTotal), totW)))
	}
	if len(n.Interfaces) == 0 {
		body = append(body, sMuted.Render("no active interfaces"))
	}
	body = append(body, "", sMuted.Render("Per-process traffic isn't shown: macOS exposes it only through private APIs, Linux only through eBPF."))
	return panel("Interfaces", sMuted.Render("busiest first"), body, w, h, false)
}
