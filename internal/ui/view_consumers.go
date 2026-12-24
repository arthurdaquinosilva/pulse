package ui

import (
	"fmt"
	"sort"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Top consumers: which processes a resource goes to. The Energy and Network
// tabs each have a card for theirs, and v on the Overview shows CPU, memory,
// disk and network side by side.

// consumer is a resource that processes share.
type consumer struct {
	title string // the card's title
	head  string // the card's first line
	idle  string // shown when nothing uses it
	least float64
	value func(p *metrics.Process) float64
	text  func(v float64) string
	// partial marks a resource whose use by other users' processes the
	// kernel hides from an ordinary user.
	partial bool
}

var (
	powerConsumer = consumer{
		title: "Top consumers", head: "Where the power goes", idle: "No energy measured yet.", least: 0.005,
		value: func(p *metrics.Process) float64 { return p.PowerW },
		text:  func(v float64) string { return fmt.Sprintf("%.2f W", v) },
	}
	cpuConsumer = consumer{
		title: "CPU", head: "Where the CPU goes", idle: "Every process is idle.", least: 0.005, partial: true,
		value: func(p *metrics.Process) float64 { return p.CPU / 100 },
		text:  func(v float64) string { return fmt.Sprintf("%.2f cores", v) },
	}
	memConsumer = consumer{
		title: "Memory", head: "Where the memory goes", idle: "No memory readings.", least: 1, partial: true,
		value: func(p *metrics.Process) float64 { return float64(p.Memory) },
		text:  func(v float64) string { return format.Bytes(uint64(v)) },
	}
	diskConsumer = consumer{
		title: "Disk", head: "Where the disk I/O goes", idle: "No process is reading or writing.", least: 1, partial: true,
		value: func(p *metrics.Process) float64 { return p.DiskReadBps + p.DiskWriteBps },
		text:  format.Rate,
	}
	netConsumer = consumer{
		title: "Network", head: "Where the traffic goes", idle: "No process is using the network.", least: 1,
		value: func(p *metrics.Process) float64 { return p.NetRxBps + p.NetTxBps },
		text:  format.Rate,
	}
)

// consumerCard ranks the processes by their use of c: a bar split between
// the largest, then a row each, then everything else in one.
func (m Model) consumerCard(c consumer, w, h int) string {
	inner, room := widget.CardInner(w), widget.CardBody(h)
	type use struct {
		p *metrics.Process
		v float64
	}
	var uses []use
	total := 0.0
	for i := range m.snap.Processes {
		p := &m.snap.Processes[i]
		if v := c.value(p); v > 0 {
			uses = append(uses, use{p, v})
			total += v
		}
	}
	sort.SliceStable(uses, func(i, j int) bool { return uses[i].v > uses[j].v })

	info := ""
	if n := m.snap.Tasks.Restricted; c.partial && n > 0 {
		info = style.S.Muted.Render(fmt.Sprintf("%d hidden without sudo", n))
	}
	if total < c.least {
		return widget.Card(c.title, info, []string{style.S.Big.Render(c.head), "", style.S.Muted.Render(c.idle)}, w, h, false)
	}

	// On a short card the headline gives way first, then the bar.
	var body []string
	withHead, withBar := room >= 7, room >= 5
	if withHead {
		body = append(body, layout.Spread(style.S.Big.Render(c.head), style.S.Subtle.Render(c.text(total)), inner), "")
	}
	if withBar {
		body = append(body, "", "") // the bar, once the segments are known
	}
	const maxRows = 10
	n := min(len(uses), maxRows, max(1, room-len(body)-1))
	color := func(i int) lipgloss.Color { // past the palette, rows share a grey
		if i < len(shareColors) {
			return shareColors[i]
		}
		return style.C.Muted
	}

	const valueW, shareW = 13, 8
	nameW, share := inner-2-valueW-shareW, true
	if nameW < 12 {
		nameW, share = inner-2-valueW, false
	}
	row := func(dot, name string, v float64) string {
		s := dot + " " + name + style.S.Subtle.Render(layout.FitLeft(c.text(v), valueW))
		if share {
			s += style.S.Muted.Render(layout.FitLeft(format.Percent(v/total*100), shareW))
		}
		return s
	}
	segs := make([]widget.Segment, 0, n)
	rest := total
	barAt := len(body) - 2
	for i, u := range uses[:n] {
		segs = append(segs, widget.Segment{Frac: u.v / total, Color: color(i)})
		rest -= u.v
		name, _ := commandParts(u.p)
		body = append(body, row(style.Dot(color(i)), style.S.Text.Render(layout.Fit(name, nameW)), u.v))
	}
	if withBar {
		body[barAt] = widget.StackedBar(segs, inner)
	}
	if others := len(uses) - n; others > 0 && rest >= c.least {
		label := fmt.Sprintf("%d others", others)
		if others == 1 {
			label = "1 other"
		}
		body = append(body, row(style.Dot(style.C.Faint), style.S.Muted.Render(layout.Fit(label, nameW)), rest))
	}
	return widget.Card(c.title, info, body, w, h, false)
}

// ----------------------------------------------- the Overview's v view ---

func (m Model) consumersVisible() bool { return m.consumers && m.tab == tabOverview }

func (m Model) viewConsumers(w, h int) string {
	ws := layout.Split(w, 0.5, 0.5)
	topH := (h - layout.GapY + 1) / 2
	botH := h - layout.GapY - topH
	network := m.consumerCard(netConsumer, ws[1], botH)
	if !m.info.Caps.ProcNetwork {
		network = m.noProcNetworkCard(ws[1], botH)
	}
	return layout.Stack(
		layout.Row(m.consumerCard(cpuConsumer, ws[0], topH), m.consumerCard(memConsumer, ws[1], topH)),
		layout.Row(m.consumerCard(diskConsumer, ws[0], botH), network))
}

// noProcNetwork says why there is no traffic per process.
func (m Model) noProcNetwork() string {
	if m.info.OS == "linux" {
		return "Traffic per process isn't shown: Linux attributes it only through eBPF, which needs root."
	}
	return "Traffic per process isn't shown: macOS did not report it here."
}

func (m Model) noProcNetworkCard(w, h int) string {
	var body []string
	for _, l := range format.Wrap(m.noProcNetwork(), widget.CardInner(w)) {
		body = append(body, style.S.Muted.Render(l))
	}
	return widget.Card(netConsumer.title, "", body, w, h, false)
}
