package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// chromeH is the number of rows the header, rule and footer take.
const chromeH = chrome.Height

// The logo: "pulse" drawn two rows tall with half blocks.
var pulseLogo = chrome.Logo{Rows: [2][]string{
	{"█▀█", "█ █", "█  ", "█▀▀", "█▀▀"},
	{"█▀▀", "█▄█", "█▄▄", "▄▄█", "██▄"},
}}

// View renders the whole screen.
func (m Model) View() string {
	bw, bodyH := chrome.BodySize(m.w, m.h)
	var body string
	switch {
	case m.w < chrome.MinWidth || m.h < chrome.MinHeight:
		// chrome.Screen asks for a bigger terminal.
	case m.snap == nil:
		body = chrome.Loading(pulseLogo, "reading kernel counters…", bw, bodyH)
	case m.showHelp:
		body = m.viewHelp(bw, bodyH)
	case m.detailPID != 0:
		body = m.viewDetail(bw, bodyH)
	default:
		switch m.tab {
		case tabOverview:
			body = m.viewOverview(bw, bodyH)
		case tabProcesses:
			body = m.viewProcesses(bw, bodyH)
		case tabSystem:
			body = m.viewSystem(bw, bodyH)
		case tabLearn:
			body = m.viewLearn(bw, bodyH)
		case tabMemory:
			body = m.viewMemory(bw, bodyH)
		case tabEnergy:
			body = m.viewEnergy(bw, bodyH)
		case tabDisk:
			body = m.viewDisk(bw, bodyH)
		case tabNetwork:
			body = m.viewNetwork(bw, bodyH)
		}
	}
	return chrome.Screen{Header: m.header(), Body: body, Footer: m.viewFooter()}.Render(m.w, m.h)
}

// -------------------------------------------------------------- header ---

var pulseTabs = func() []chrome.Tab {
	tabs := make([]chrome.Tab, len(tabNames))
	for i := range tabNames {
		tabs[i] = chrome.Tab{Name: tabNames[i], Short: tabShort[i]}
	}
	return tabs
}()

// tabAt maps a mouse x position on the tab row to a tab.
func (m Model) tabAt(x int) (tab, bool) {
	i, ok := m.header().TabAt(x, m.w)
	return tab(i), ok
}

func (m Model) activeTab() int {
	if m.showHelp || m.detailPID != 0 {
		return -1
	}
	return int(m.tab)
}

// header is the logo, the tabs and, on the right, the host, uptime and
// sampling state, least important first.
func (m Model) header() chrome.Header {
	state := style.FG(style.C.Green).Render("●") + style.S.Muted.Render(" live "+shortDur(m.interval))
	if m.replay {
		state = style.FG(style.C.Purple).Render("▶") + style.S.Muted.Render(fmt.Sprintf(" replay ×%g", m.speed))
		if m.snap != nil {
			state += style.S.Muted.Render("  ") + style.S.Subtle.Render(m.snap.Time.Format("Jan 02 15:04:05"))
		}
	}
	if m.paused {
		state = style.FG(style.C.Yellow).Render("❚❚") + style.FG(style.C.Yellow).Render(" paused")
		if m.ended {
			state = style.FG(style.C.Yellow).Render("■") + style.FG(style.C.Yellow).Render(" ended")
		}
		if m.replay && m.snap != nil {
			state += style.S.Muted.Render("  ") + style.S.Subtle.Render(m.snap.Time.Format("Jan 02 15:04:05"))
		}
	}
	items := []string{style.S.Subtle.Render(strings.TrimSuffix(m.info.Hostname, ".local"))}
	if m.snap != nil {
		items = append(items, style.S.Muted.Render("up ")+style.S.Subtle.Render(format.Uptime(m.snap.Uptime)))
	}
	items = append(items, state)
	return chrome.Header{Logo: pulseLogo, Tabs: pulseTabs, Active: m.activeTab(), Status: items}
}

// loadText colours a load average relative to the number of CPUs: a load
// equal to the core count means every core has, on average, one runnable
// thread.
func loadText(v float64, ncpu int) string {
	frac := v / float64(max(ncpu, 1))
	c := style.C.Subtle
	if frac >= 1 {
		c = style.C.Red
	} else if frac >= 0.7 {
		c = style.C.Yellow
	}
	return style.FG(c).Render(fmt.Sprintf("%.2f", v))
}

func shortDur(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%gs", d.Seconds())
}

// -------------------------------------------------------------- footer ---

func (m Model) viewFooter() string {
	var hints []string
	switch {
	case m.confirm != nil:
		return chrome.Question(fmt.Sprintf("Send %s to %s (PID %d)?", sigName(m.confirm.sig), m.confirm.name, m.confirm.pid), m.w)
	case m.filtering:
		return layout.Fit("  "+m.filterIn.View(), m.w-30) +
			layout.FitLeft(chrome.Hint("enter", "apply")+"   "+chrome.Hint("esc", "clear")+"  ", 30)
	case m.showHelp:
		hints = []string{chrome.Hint("esc", "close")}
	case m.detailPID != 0:
		hints = []string{chrome.Hint("esc", "back"), chrome.Hint("x", "terminate"), chrome.Hint("X", "kill"), chrome.Hint("space", "pause")}
	case m.tab == tabLearn:
		hints = []string{chrome.Hint("↑↓", "scroll"), chrome.Hint("tab", "next view"), chrome.Hint("?", "help"), chrome.Hint("q", "quit")}
	case m.tab == tabSystem || m.tab == tabNetwork:
		hints = []string{chrome.Hint("tab", "next view"), chrome.Hint("space", "pause"), chrome.Hint("?", "help"), chrome.Hint("q", "quit")}
	case m.replay:
		hints = []string{chrome.Hint("space", "pause"), chrome.Hint("+/-", "speed"), chrome.Hint("↑↓", "select"), chrome.Hint("enter", "details"),
			chrome.Hint("/", "filter"), chrome.Hint("?", "all keys"), chrome.Hint("q", "quit")}
	default:
		hints = []string{chrome.Hint("↑↓", "select"), chrome.Hint("enter", "details"), chrome.Hint("/", "filter"),
			chrome.Hint("t", "tree"), chrome.Hint("x", "kill"), chrome.Hint("?", "all keys"), chrome.Hint("q", "quit")}
	}
	right := ""
	if m.status != "" && time.Now().Before(m.statusUntil) {
		c := style.C.Green
		if m.statusErr {
			c = style.C.Red
		}
		right = style.FG(c).Render(m.status)
	} else if m.table.filter != "" && m.tableVisible() {
		right = style.S.Muted.Render("filter ") + style.FG(style.C.Yellow).Render(m.table.filter)
	}
	return chrome.Footer(hints, right, m.w)
}

// -------------------------------------------------------------- layout ---

// ovLayout holds the computed geometry of the Overview tab. It is used both
// for rendering and for mouse hit-testing, so the two always agree.
type ovLayout struct {
	stacked      bool
	cpuW, memW   int
	cpuH, memH   int
	topH         int
	graphH       int
	coreRows     int
	ioH, ioGraph int
	tableH       int
}

// Core strips: every core is a two-cell column whose height is its load.
const (
	coreCellW = 2
	coreGapW  = 1
)

func (m Model) clusterGutter() int {
	n := 0
	for _, c := range m.info.Clusters {
		n = max(n, layout.Width(c.Name))
	}
	return n + 2 + 4 + 3 // name, gap, "100%", gap
}

// coresPerRow is how many core cells fit beside the cluster gutter.
func (m Model) coresPerRow(cpuW int) int {
	avail := widget.CardInner(cpuW) - m.clusterGutter()
	return max(1, (avail+coreGapW)/(coreCellW+coreGapW))
}

// coreRowCount is how many rows the core strips take, including the blank
// row between consecutive strips: each core's slot fills its whole cell, so
// without a gap the strips of adjacent rows would run into each other.
func (m Model) coreRowCount(cpuW int) int {
	per, rows := m.coresPerRow(cpuW), 0
	for _, c := range m.info.Clusters {
		rows += max(1, (len(c.CPUs)+per-1)/per)
	}
	return max(0, 2*rows-1)
}

const (
	memMiniBody    = 3  // headline, gap, bar
	memCompactBody = 7  // + gap, 3 legend rows
	memFullBody    = 12 // + gap, swap, compressor, paging, graph ≥1
)

func (m Model) overviewLayout(w, bodyH int) ovLayout {
	l := ovLayout{stacked: w < 110}
	if l.stacked {
		l.cpuW, l.memW = w, w
	} else {
		ws := layout.Split(w, 0.58, 0.42)
		l.cpuW, l.memW = ws[0], ws[1]
	}
	l.coreRows = m.coreRowCount(l.cpuW)

	// Configurations from roomiest to tightest; the first one that leaves
	// the process table at least minRows rows wins. mem only applies to the
	// stacked layout (narrow terminals), where Memory gets its own row.
	tiers := []struct{ graph, io, mem, minRows int }{
		{6, 2, memCompactBody, 12}, {5, 2, memCompactBody, 9}, {5, 1, memCompactBody, 6},
		{4, 1, memCompactBody, 5}, {3, 1, memCompactBody, 5}, {3, 0, memCompactBody, 5},
		{2, 0, memCompactBody, 4}, {2, 0, memMiniBody, 4}, {1, 0, memMiniBody, 3},
		{1, 0, 0, 3}, {1, 0, 0, 0},
	}
	for _, t := range tiers {
		l.graphH, l.ioGraph = t.graph, t.io
		l.cpuH = widget.CardChrome + 4 + t.graph + l.coreRows
		if l.stacked {
			l.memH, l.topH = 0, l.cpuH
			if t.mem > 0 {
				l.memH = widget.CardChrome + t.mem
				l.topH += layout.GapY + l.memH
			}
		} else {
			l.topH = max(l.cpuH, widget.CardChrome+memCompactBody)
			l.cpuH, l.memH = l.topH, l.topH
		}
		l.ioH = 0
		if t.io > 0 {
			l.ioH = widget.CardChrome + 3 + 2*t.io
		}
		l.tableH = bodyH - l.topH - layout.GapY
		if l.ioH > 0 {
			l.tableH -= l.ioH + layout.GapY
		}
		if l.tableH-widget.CardChrome-1 >= t.minRows {
			break
		}
	}
	if l.tableH < widget.CardChrome+3 {
		l.tableH = 0
	}
	// A tall narrow terminal can have rows to spare: give them to Memory's
	// details (swap, compressor, paging) before the table.
	if l.stacked && l.memH > 0 && l.tableH-widget.CardChrome-1 > 16 {
		extra := min(memFullBody+widget.CardChrome-l.memH, l.tableH-widget.CardChrome-1-16)
		l.memH += extra
		l.topH += extra
		l.tableH -= extra
	}
	return l
}

// tableHead is how many body rows sit above the first table row.
func tableHead(toolbar bool) int {
	if toolbar {
		return 3 // toolbar, gap, column header
	}
	return 1
}

// tableGeometry returns the screen row of the first table row and how many
// rows are visible.
func (m Model) tableGeometry() (top, rows int) {
	bodyH := m.h - chromeH
	if m.tab == tabProcesses {
		head := tableHead(true)
		return chrome.Top + 2 + head, max(0, widget.CardBody(bodyH)-head)
	}
	if isResourceTab(m.tab) {
		topH, tableH := m.resourceLayout(m.w-2, bodyH)
		head := tableHead(false)
		return chrome.Top + topH + layout.GapY + 2 + head, max(0, widget.CardBody(tableH)-head)
	}
	l := m.overviewLayout(m.w-2, bodyH)
	cardTop := chrome.Top + l.topH + layout.GapY
	if l.ioH > 0 {
		cardTop += l.ioH + layout.GapY
	}
	head := tableHead(false)
	return cardTop + 2 + head, max(0, widget.CardBody(l.tableH)-head)
}

func (m Model) tableRows() int {
	_, rows := m.tableGeometry()
	return rows
}

// renderTable draws a process table into a card of w×h. compact shows only
// the process name in the command column.
func (m Model) renderTable(title, info string, ids []colID, w, h int, toolbar string, compact bool) string {
	inner := widget.CardInner(w)
	cols := fitColumns(m.supportedColumns(ids), inner)
	t := m.table
	head := tableHead(toolbar != "")
	rows := max(0, widget.CardBody(h)-head)
	t.scroll(rows)

	body := make([]string, 0, h)
	if toolbar != "" {
		body = append(body, toolbar, "")
	}
	body = append(body, renderTableHeader(cols, &t))
	sc := scaleOf(t.rows)
	for i := 0; i < rows; i++ {
		idx := t.offset + i
		if idx >= len(t.rows) {
			break
		}
		body = append(body, renderRow(t.rows[idx], cols, idx == t.cursor, inner, compact, sc))
	}
	if len(t.rows) == 0 {
		msg := "no processes"
		if t.filter != "" {
			msg = fmt.Sprintf("no processes match %q", t.filter)
		}
		body = append(body, "", style.S.Muted.Render(msg))
	}

	if len(t.rows) > rows && rows > 0 {
		pos := style.S.Muted.Render(fmt.Sprintf("%d–%d of %d", t.offset+1, min(t.offset+rows, len(t.rows)), len(t.rows)))
		if info != "" {
			info += style.S.Faint.Render("  ·  ")
		}
		info += pos
	}
	return widget.Card(title, info, body, w, h, false)
}

// supportedColumns drops columns whose data this OS cannot provide, rather
// than showing a column of zeros.
func (m Model) supportedColumns(ids []colID) []colID {
	caps := m.info.Caps
	out := make([]colID, 0, len(ids))
	for _, id := range ids {
		if (id == colIPC && !caps.ProcCounters) || ((id == colPower || id == colPowerBar) && !caps.ProcEnergy) {
			continue
		}
		out = append(out, id)
	}
	return out
}
