package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/format"
)

const (
	minWidth  = 70
	minHeight = 20
	// Chrome: a blank row of breathing room, two header rows (logo with
	// status, then tabs), the rule that underlines the active tab, a blank
	// row, then the body, then the footer.
	chromeTop = 5
	chromeH   = chromeTop + 1
)

// View renders the whole screen.
func (m Model) View() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	if m.w < minWidth || m.h < minHeight {
		msg := fmt.Sprintf("Terminal too small: %d×%d\nneed at least %d×%d", m.w, m.h, minWidth, minHeight)
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, sMuted.Render(msg))
	}

	bodyH := m.h - chromeH
	bw := m.w - 2 // one column of margin on each side
	var body string
	switch {
	case m.snap == nil:
		body = lipgloss.Place(bw, bodyH, lipgloss.Center, lipgloss.Center,
			logo()+"\n\n"+sMuted.Render("reading kernel counters…"))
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

	// Normalise the body to exactly bodyH lines so the footer never jumps.
	lines := strings.Split(body, "\n")
	if len(lines) > bodyH {
		lines = lines[:bodyH]
	}
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	for i, l := range lines {
		lines[i] = " " + fit(l, bw) + " "
	}
	return "\n" + m.viewHeader() + "\n" + m.viewRule() + "\n\n" + strings.Join(lines, "\n") + "\n" + m.viewFooter()
}

// -------------------------------------------------------------- header ---

// The logo: "pulse" drawn two rows tall with half blocks, each letter a
// shade between the accent blue and purple.
var logoRows = [2][]string{
	{"█▀█", "█ █", "█  ", "█▀▀", "█▀▀"},
	{"█▀▀", "█▄█", "█▄▄", "▄▄█", "██▄"},
}

// logoW is the logo's width in cells: five letters with one-cell gaps.
var logoW = width(strings.Join(logoRows[0], " "))

func logoLine(row int) string {
	var b strings.Builder
	for i, letter := range logoRows[row] {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(lipgloss.NewStyle().Foreground(logoShades[i%len(logoShades)]).Render(letter))
	}
	return b.String()
}

func logo() string { return logoLine(0) + "\n" + logoLine(1) }

// tabStart is the column where the first tab label begins.
var tabStart = 1 + logoW + 3

// tabSpan is one tab's label and where it sits on the header row.
type tabSpan struct {
	label string
	x     int
}

// tabLayout places the tab labels for a terminal w cells wide, falling back
// to short labels and tighter gaps when the full names do not fit. Header,
// underline and mouse hit-testing all use it, so they always agree.
func tabLayout(w int) []tabSpan {
	try := func(names []string, gap int) ([]tabSpan, bool) {
		spans := make([]tabSpan, len(names))
		x := tabStart
		for i, n := range names {
			spans[i] = tabSpan{n, x}
			x += width(n) + gap
		}
		return spans, x-gap+1 <= w
	}
	if spans, ok := try(tabNames[:], 3); ok {
		return spans
	}
	if spans, ok := try(tabNames[:], 2); ok {
		return spans
	}
	spans, _ := try(tabShort[:], 2)
	return spans
}

// tabAt maps a mouse x position on the header row to a tab.
func (m Model) tabAt(x int) (tab, bool) {
	for i, s := range tabLayout(m.w) {
		if x >= s.x-1 && x < s.x+width(s.label)+1 {
			return tab(i), true
		}
	}
	return 0, false
}

func (m Model) activeTab() int {
	if m.showHelp || m.detailPID != 0 {
		return -1
	}
	return int(m.tab)
}

// viewHeader is two rows: the logo's top half with the status on the right,
// then its bottom half with the tabs, which sit on the rule's underline.
func (m Model) viewHeader() string {
	var tabs strings.Builder
	tabs.WriteString(" " + logoLine(1))
	pos := 1 + logoW
	for i, sp := range tabLayout(m.w) {
		tabs.WriteString(strings.Repeat(" ", sp.x-pos))
		if i == m.activeTab() {
			tabs.WriteString(sBold.Render(sp.label))
		} else {
			tabs.WriteString(sMuted.Render(sp.label))
		}
		pos = sp.x + width(sp.label)
	}

	dot := sFaint.Render("  ·  ")
	state := fg(cGreen).Render("●") + sMuted.Render(" live "+shortDur(m.interval))
	if m.replay {
		state = fg(cPurple).Render("▶") + sMuted.Render(fmt.Sprintf(" replay ×%g", m.speed))
		if m.snap != nil {
			state += sMuted.Render("  ") + sSubtle.Render(m.snap.Time.Format("Jan 02 15:04:05"))
		}
	}
	if m.paused {
		state = fg(cYellow).Render("❚❚") + fg(cYellow).Render(" paused")
		if m.ended {
			state = fg(cYellow).Render("■") + fg(cYellow).Render(" ended")
		}
		if m.replay && m.snap != nil {
			state += sMuted.Render("  ") + sSubtle.Render(m.snap.Time.Format("Jan 02 15:04:05"))
		}
	}
	// Drop the least important items first when the terminal is narrow.
	items := []string{sSubtle.Render(strings.TrimSuffix(m.info.Hostname, ".local"))}
	if m.snap != nil {
		items = append(items, sMuted.Render("up ")+sSubtle.Render(format.Uptime(m.snap.Uptime)))
	}
	items = append(items, state)
	top := " " + logoLine(0)
	for {
		right := strings.Join(items, dot) + " "
		if width(top)+width(right)+2 <= m.w || len(items) == 1 {
			return spread(top, right, m.w) + "\n" + fit(tabs.String(), m.w)
		}
		items = items[1:]
	}
}

// viewRule is a faint full-width rule with an accent underline beneath the
// active tab.
func (m Model) viewRule() string {
	active := m.activeTab()
	if active < 0 {
		return sFaint.Render(strings.Repeat("─", m.w))
	}
	sp := tabLayout(m.w)[active]
	pos, aw := sp.x, width(sp.label)
	return sFaint.Render(strings.Repeat("─", pos-1)) +
		fg(cAccent).Render(strings.Repeat("━", aw+2)) +
		sFaint.Render(strings.Repeat("─", max(0, m.w-pos-1-aw)))
}

// loadText colours a load average relative to the number of CPUs: a load
// equal to the core count means every core has, on average, one runnable
// thread.
func loadText(v float64, ncpu int) string {
	frac := v / float64(max(ncpu, 1))
	c := cSubtle
	if frac >= 1 {
		c = cRed
	} else if frac >= 0.7 {
		c = cYellow
	}
	return fg(c).Render(fmt.Sprintf("%.2f", v))
}

func shortDur(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%gs", d.Seconds())
}

// -------------------------------------------------------------- footer ---

func hint(key, desc string) string { return sKey.Render(key) + " " + sMuted.Render(desc) }

func (m Model) viewFooter() string {
	var hints []string
	switch {
	case m.confirm != nil:
		msg := fmt.Sprintf(" Send %s to %s (PID %d)? ", sigName(m.confirm.sig), m.confirm.name, m.confirm.pid)
		return fit(" "+alertStyle().Render(msg)+"   "+
			hint("y", "confirm")+"   "+hint("any key", "cancel"), m.w)
	case m.filtering:
		return fit("  "+m.filterIn.View(), m.w-30) + fitLeft(hint("enter", "apply")+"   "+hint("esc", "clear")+"  ", 30)
	case m.showHelp:
		hints = []string{hint("esc", "close")}
	case m.detailPID != 0:
		hints = []string{hint("esc", "back"), hint("x", "terminate"), hint("X", "kill"), hint("space", "pause")}
	case m.tab == tabLearn:
		hints = []string{hint("↑↓", "scroll"), hint("tab", "next view"), hint("?", "help"), hint("q", "quit")}
	case m.tab == tabSystem || m.tab == tabNetwork:
		hints = []string{hint("tab", "next view"), hint("space", "pause"), hint("?", "help"), hint("q", "quit")}
	case m.replay:
		hints = []string{hint("space", "pause"), hint("+/-", "speed"), hint("↑↓", "select"), hint("enter", "details"),
			hint("/", "filter"), hint("?", "all keys"), hint("q", "quit")}
	default:
		hints = []string{hint("↑↓", "select"), hint("enter", "details"), hint("/", "filter"),
			hint("t", "tree"), hint("x", "kill"), hint("?", "all keys"), hint("q", "quit")}
	}
	left := "  " + strings.Join(hints, "    ")
	for len(hints) > 2 && width(left) > m.w-2 {
		hints = append(hints[:len(hints)-2], hints[len(hints)-1])
		left = "  " + strings.Join(hints, "    ")
	}

	right := ""
	if m.status != "" && time.Now().Before(m.statusUntil) {
		c := cGreen
		if m.statusErr {
			c = cRed
		}
		right = fg(c).Render(m.status) + "  "
	} else if m.table.filter != "" && m.tableVisible() {
		right = sMuted.Render("filter ") + fg(cYellow).Render(m.table.filter) + "  "
	}
	if right != "" && width(left)+width(right)+2 > m.w {
		left = fit(left, max(0, m.w-width(right)-2))
	}
	return spread(left, right, m.w)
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
		n = max(n, width(c.Name))
	}
	return n + 2 + 4 + 3 // name, gap, "100%", gap
}

// coresPerRow is how many core cells fit beside the cluster gutter.
func (m Model) coresPerRow(cpuW int) int {
	avail := cardInner(cpuW) - m.clusterGutter()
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
		ws := split(w, 0.58, 0.42)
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
		l.cpuH = cardChrome + 4 + t.graph + l.coreRows
		if l.stacked {
			l.memH, l.topH = 0, l.cpuH
			if t.mem > 0 {
				l.memH = cardChrome + t.mem
				l.topH += gapY + l.memH
			}
		} else {
			l.topH = max(l.cpuH, cardChrome+memCompactBody)
			l.cpuH, l.memH = l.topH, l.topH
		}
		l.ioH = 0
		if t.io > 0 {
			l.ioH = cardChrome + 3 + 2*t.io
		}
		l.tableH = bodyH - l.topH - gapY
		if l.ioH > 0 {
			l.tableH -= l.ioH + gapY
		}
		if l.tableH-cardChrome-1 >= t.minRows {
			break
		}
	}
	if l.tableH < cardChrome+3 {
		l.tableH = 0
	}
	// A tall narrow terminal can have rows to spare: give them to Memory's
	// details (swap, compressor, paging) before the table.
	if l.stacked && l.memH > 0 && l.tableH-cardChrome-1 > 16 {
		extra := min(memFullBody+cardChrome-l.memH, l.tableH-cardChrome-1-16)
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
		return chromeTop + 2 + head, max(0, cardBody(bodyH)-head)
	}
	if isResourceTab(m.tab) {
		topH, tableH := m.resourceLayout(m.w-2, bodyH)
		head := tableHead(false)
		return chromeTop + topH + gapY + 2 + head, max(0, cardBody(tableH)-head)
	}
	l := m.overviewLayout(m.w-2, bodyH)
	cardTop := chromeTop + l.topH + gapY
	if l.ioH > 0 {
		cardTop += l.ioH + gapY
	}
	head := tableHead(false)
	return cardTop + 2 + head, max(0, cardBody(l.tableH)-head)
}

func (m Model) tableRows() int {
	_, rows := m.tableGeometry()
	return rows
}

// renderTable draws a process table into a card of w×h. compact shows only
// the process name in the command column.
func (m Model) renderTable(title, info string, ids []colID, w, h int, toolbar string, compact bool) string {
	inner := cardInner(w)
	cols := fitColumns(m.supportedColumns(ids), inner)
	t := m.table
	head := tableHead(toolbar != "")
	rows := max(0, cardBody(h)-head)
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
		body = append(body, "", sMuted.Render(msg))
	}

	if len(t.rows) > rows && rows > 0 {
		pos := sMuted.Render(fmt.Sprintf("%d–%d of %d", t.offset+1, min(t.offset+rows, len(t.rows)), len(t.rows)))
		if info != "" {
			info += sFaint.Render("  ·  ")
		}
		info += pos
	}
	return panel(title, info, body, w, h, false)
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
