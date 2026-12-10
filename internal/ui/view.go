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
	chromeH   = 3 // header + tab bar + footer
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
	var body string
	switch {
	case m.snap == nil:
		body = lipgloss.Place(m.w, bodyH, lipgloss.Center, lipgloss.Center,
			sTitle.Render("◆ pulse")+"\n"+sMuted.Render("reading kernel counters…"))
	case m.showHelp:
		body = m.viewHelp(m.w, bodyH)
	case m.detailPID != 0:
		body = m.viewDetail(m.w, bodyH)
	default:
		switch m.tab {
		case tabOverview:
			body = m.viewOverview(m.w, bodyH)
		case tabProcesses:
			body = m.viewProcesses(m.w, bodyH)
		case tabSystem:
			body = m.viewSystem(m.w, bodyH)
		case tabLearn:
			body = m.viewLearn(m.w, bodyH)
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
	return m.viewHeader() + "\n" + m.viewTabs() + "\n" + strings.Join(lines, "\n") + "\n" + m.viewFooter()
}

// -------------------------------------------------------------- header ---

func (m Model) viewHeader() string {
	logo := lipgloss.NewStyle().Background(cAccent).Foreground(cDarkFg).Bold(true).Render(" ◆ pulse ")
	host := strings.TrimSuffix(m.info.Hostname, ".local")
	dot := sMuted.Render(" · ")
	left := logo + " " + sBold.Render(host) + dot + sSubtle.Render(m.info.Chip) + dot +
		sSubtle.Render(m.info.OSName+" "+m.info.OSVersion)

	state := fg(cGreen).Render("● live") + sMuted.Render(" "+shortDur(m.interval))
	if m.paused {
		state = fg(cYellow).Bold(true).Render("⏸ paused")
	}
	right := state
	if m.snap != nil {
		l := m.snap.Load
		right += dot + sMuted.Render("up ") + sText.Render(format.Uptime(m.snap.Uptime)) +
			dot + sMuted.Render("load ") + loadText(l[0], m.info.LogicalCPUs) + " " +
			loadText(l[1], m.info.LogicalCPUs) + " " + loadText(l[2], m.info.LogicalCPUs)
	}
	right += dot + sText.Render(m.now.Format("15:04:05")) + " "
	return spread(left, right, m.w)
}

// loadText colours a load average relative to the number of CPUs: a load
// equal to the core count means every core has, on average, one runnable
// thread.
func loadText(v float64, ncpu int) string {
	frac := v / float64(max(ncpu, 1))
	c := cText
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

// ---------------------------------------------------------------- tabs ---

func tabLabel(i int) string { return fmt.Sprintf(" %d %s ", i+1, tabNames[i]) }

// tabAt maps a mouse x position on the tab bar to a tab.
func tabAt(x int) (tab, bool) {
	pos := 1
	for i := range tabNames {
		w := width(tabLabel(i))
		if x >= pos && x < pos+w {
			return tab(i), true
		}
		pos += w + 1
	}
	return 0, false
}

func (m Model) viewTabs() string {
	var b strings.Builder
	b.WriteString(" ")
	for i := range tabNames {
		if i > 0 {
			b.WriteString(" ")
		}
		if tab(i) == m.tab && !m.showHelp && m.detailPID == 0 {
			b.WriteString(lipgloss.NewStyle().Background(cSelectBg).Foreground(cAccent).Bold(true).Render(tabLabel(i)))
		} else {
			b.WriteString(sMuted.Render(fmt.Sprintf(" %d ", i+1)) + sSubtle.Render(tabNames[i]+" "))
		}
	}
	right := ""
	if m.snap != nil {
		t := m.snap.Tasks
		right = sText.Render(fmt.Sprint(t.Processes)) + sMuted.Render(" processes · ") +
			sText.Render(fmt.Sprint(t.Threads)) + sMuted.Render(" threads · ") +
			fg(cGreen).Render(fmt.Sprint(t.Running)) + sMuted.Render(" running ")
	}
	return spread(b.String(), right, m.w)
}

// -------------------------------------------------------------- footer ---

func hint(key, desc string) string { return sKey.Render(key) + " " + sMuted.Render(desc) }

func (m Model) viewFooter() string {
	var hints []string
	switch {
	case m.confirm != nil:
		msg := fmt.Sprintf(" Send %s to PID %d (%s)? ", sigName(m.confirm.sig), m.confirm.pid, m.confirm.name)
		return fit(lipgloss.NewStyle().Background(cRed).Foreground(cDarkFg).Bold(true).Render(msg)+"  "+
			hint("y", "confirm")+"   "+hint("any other key", "cancel"), m.w)
	case m.filtering:
		return fit(" "+m.filterIn.View(), m.w-30) + fitLeft(hint("enter", "apply")+"  "+hint("esc", "clear")+" ", 30)
	case m.showHelp:
		hints = []string{hint("esc", "close"), hint("q", "close")}
	case m.detailPID != 0:
		hints = []string{hint("esc", "back"), hint("x", "SIGTERM"), hint("X", "SIGKILL"), hint("space", "pause"), hint("q", "quit")}
	case m.tab == tabLearn:
		hints = []string{hint("↑↓ pgup pgdn", "scroll"), hint("tab", "next view"), hint("?", "help"), hint("q", "quit")}
	case m.tab == tabSystem:
		hints = []string{hint("tab", "next view"), hint("space", "pause"), hint("?", "help"), hint("q", "quit")}
	default:
		hints = []string{hint("↑↓", "select"), hint("enter", "details"), hint("/", "filter"),
			hint(m.sortHint(), "sort"), hint("t", "tree"), hint("x", "kill"), hint("space", "pause"),
			hint("?", "help"), hint("q", "quit")}
	}
	left := " " + strings.Join(hints, sFaint.Render("  "))

	right := ""
	if m.status != "" && time.Now().Before(m.statusUntil) {
		c := cGreen
		if m.statusErr {
			c = cRed
		}
		right = fg(c).Render(m.status) + " "
	} else if m.table.filter != "" && m.tableVisible() {
		right = sMuted.Render("filter: ") + fg(cYellow).Render(m.table.filter) + " "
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
	coreCols     int
	gutter       int
	ioH, ioGraph int
	tableH       int
}

func (m Model) clusterGutter() int {
	n := 0
	for _, c := range m.info.Clusters {
		n = max(n, len(c.Name))
	}
	return n + 6
}

func (m Model) coreLayout(cpuW int) (cols, rows, gutter int) {
	gutter = m.clusterGutter()
	inner := cpuW - 4
	avail := inner - gutter
	biggest := 1
	for _, c := range m.info.Clusters {
		biggest = max(biggest, len(c.CPUs))
	}
	const minCell = 17
	cols = max(1, min(biggest, (avail+2)/(minCell+2)))
	for _, c := range m.info.Clusters {
		rows += (len(c.CPUs) + cols - 1) / cols
	}
	return cols, rows, gutter
}

func (m Model) overviewLayout(w, bodyH int) ovLayout {
	l := ovLayout{stacked: w < 110}
	if l.stacked {
		l.cpuW, l.memW = w, w
	} else {
		l.cpuW = w * 58 / 100
		l.memW = w - l.cpuW
	}
	var coreRows int
	l.coreCols, coreRows, l.gutter = m.coreLayout(l.cpuW)

	const memMin = 9
	tiers := []struct{ graph, io, minTable int }{
		{5, 2, 12}, {4, 2, 10}, {3, 1, 8}, {2, 1, 6}, {2, 0, 5}, {1, 0, 0},
	}
	for _, t := range tiers {
		l.graphH, l.ioGraph = t.graph, t.io
		l.cpuH = 2 + 1 + t.graph + coreRows
		if l.stacked {
			l.memH = min(memMin, bodyH-l.cpuH)
			if l.memH < 4 {
				l.memH = 0
			}
			l.topH = l.cpuH + l.memH
		} else {
			l.topH = max(l.cpuH, memMin)
			l.cpuH, l.memH = l.topH, l.topH
		}
		l.ioH = 0
		if t.io > 0 {
			l.ioH = 4 + 2*t.io
		}
		l.tableH = bodyH - l.topH - l.ioH
		if l.tableH >= t.minTable {
			break
		}
	}
	if l.tableH < 4 {
		l.tableH = 0
	}
	return l
}

// tableGeometry returns the screen row of the first table row and how many
// rows are visible.
func (m Model) tableGeometry() (top, rows int) {
	bodyH := m.h - chromeH
	if m.tab == tabProcesses {
		return 2 + 3, max(0, bodyH-4)
	}
	l := m.overviewLayout(m.w, bodyH)
	return 2 + l.topH + l.ioH + 2, max(0, l.tableH-3)
}

func (m Model) tableRows() int {
	_, rows := m.tableGeometry()
	return rows
}

// renderTable draws a process table into a panel of w×h.
func (m Model) renderTable(title string, ids []colID, w, h int, toolbar string) string {
	inner := w - 4
	cols := fitColumns(m.supportedColumns(ids), inner)
	t := m.table
	head := 1
	if toolbar != "" {
		head = 2
	}
	rows := max(0, h-2-head)
	t.scroll(rows)

	body := make([]string, 0, h)
	if toolbar != "" {
		body = append(body, toolbar)
	}
	body = append(body, renderTableHeader(cols, &t))
	for i := 0; i < rows; i++ {
		idx := t.offset + i
		if idx >= len(t.rows) {
			break
		}
		body = append(body, renderRow(t.rows[idx], cols, idx == t.cursor, inner))
	}
	if len(t.rows) == 0 {
		msg := "no processes"
		if t.filter != "" {
			msg = fmt.Sprintf("no processes match %q", t.filter)
		}
		body = append(body, "", sMuted.Render(msg))
	}

	info := sMuted.Render("sort ") + sKey.Render(t.sort.String()) + sMuted.Render(arrow(t.desc))
	if len(t.rows) > rows && rows > 0 {
		info += sMuted.Render(fmt.Sprintf(" · %d–%d of %d", t.offset+1, min(t.offset+rows, len(t.rows)), len(t.rows)))
	}
	return panel(title, info, body, w, h, false)
}

func arrow(desc bool) string {
	if desc {
		return " ▼"
	}
	return " ▲"
}

// supportedColumns drops columns whose data this OS cannot provide, rather
// than showing a column of zeros.
func (m Model) supportedColumns(ids []colID) []colID {
	caps := m.info.Caps
	out := make([]colID, 0, len(ids))
	for _, id := range ids {
		if (id == colIPC && !caps.ProcCounters) || (id == colPower && !caps.ProcEnergy) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func (m Model) sortHint() string {
	if m.info.Caps.ProcEnergy {
		return "c m w i"
	}
	return "c m d T"
}
