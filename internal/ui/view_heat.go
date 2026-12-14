package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The Energy tab's second row: how fast each cluster runs, and how hot the
// machine is. Either card appears only when the platform reports it.

func (m Model) hasHeat() bool { return m.snap != nil && m.snap.Thermal != nil }

// energyMidH is the height of the clocks-and-heat row in a body of bodyH
// rows, 0 when there is nothing to show or no room. The row has a full form
// (a scale under each cluster, a temperature graph and a bar per part) and
// a compact one (a line per cluster, temperatures and fans on a line each),
// used when the full one would squeeze the process table.
func (m Model) energyMidH(bodyH int) int {
	if !m.hasClocks() && !m.hasHeat() {
		return 0
	}
	topH, tableH := m.resourceLayoutBase(bodyH)
	room := bodyH - topH - 2*layout.GapY - (widget.CardChrome + 3)
	if tableH == 0 {
		return 0
	}
	for _, compact := range []bool{false, true} {
		if h := widget.CardChrome + m.midRows(compact); h <= room {
			return h
		}
	}
	return 0
}

// midCompact reports whether a row of height h is the compact form.
func (m Model) midCompact(h int) bool { return h < widget.CardChrome+m.midRows(false) }

func (m Model) midRows(compact bool) int {
	n := 0
	if m.hasClocks() {
		k := len(m.snap.Clocks.Clusters)
		n = 3*k - 1
		if compact {
			n = k
		}
	}
	if m.hasHeat() {
		th := m.snap.Thermal
		heat := 1 + 1 + 2 + 1 + len(th.Groups) + len(th.Fans) // head, gap, graph, gap, rows
		if compact {
			heat = 1 + 1 + 1 + min(1, len(th.Fans)) // head, gap, temperatures, fans
		}
		n = max(n, heat)
	}
	return n
}

func (m Model) energyMid(w, h int) string {
	compact := m.midCompact(h)
	switch {
	case m.hasClocks() && m.hasHeat():
		if w < 100 {
			return m.heatCard(w, h, compact)
		}
		ws := layout.Split(w, 0.5, 0.5)
		return layout.Row(m.clocksCard(ws[0], h, compact), m.heatCard(ws[1], h, compact))
	case m.hasClocks():
		return m.clocksCard(w, h, compact)
	}
	return m.heatCard(w, h, compact)
}

// ------------------------------------------------------------- clocks ---

func (m Model) clocksCard(w, h int, compact bool) string {
	inner := widget.CardInner(w)
	nameW := 0
	for _, c := range m.info.Clusters {
		nameW = max(nameW, layout.Width(c.Name))
	}
	lead := nameW + 2 + clockW + 2 + 10 // name, clock, "of 4.5 GHz"
	var body []string
	for ci, c := range m.snap.Clocks.Clusters {
		if ci > 0 && !compact {
			body = append(body, "")
		}
		name := c.Name
		if ci < len(m.info.Clusters) {
			name = m.info.Clusters[ci].Name
		}
		of := ""
		if c.MaxMHz > 0 {
			of = "of " + clockText(c.MaxMHz)
		}
		head := style.FG(clusterColor(ci)).Render(layout.Fit(name, nameW)) + "  " + m.clusterClock(ci) + "  " +
			style.S.Muted.Render(layout.Fit(of, 10))
		histW := inner - lead - 2
		if len(c.Steps) == 0 || histW < len(c.Steps) {
			body = append(body, head)
			if !compact {
				body = append(body, "")
			}
			continue
		}
		body = append(body, head+"  "+stepBars(c.Steps, histW))
		if !compact {
			body = append(body, strings.Repeat(" ", lead+2)+style.S.Faint.Render(layout.Spread(clockText(c.Steps[0].MHz), clockText(c.Steps[len(c.Steps)-1].MHz), histW)))
		}
	}
	info := style.S.Muted.Render("time at each speed")
	if !m.hasStepCounters() {
		info = style.S.Muted.Render("current speed")
	}
	return widget.Card("Clocks", info, body, w, h, false)
}

func (m Model) hasStepCounters() bool {
	for _, c := range m.snap.Clocks.Clusters {
		if len(c.Steps) > 0 {
			return true
		}
	}
	return false
}

// stepBars draws the share of running time at each speed step as a row of
// columns, slowest on the left, scaled so the busiest step is full height.
func stepBars(steps []metrics.ClockStep, w int) string {
	top := 0.0
	for _, s := range steps {
		top = max(top, s.Share)
	}
	cell := max(1, (w+1)/len(steps)-1) // columns, a gap between them
	var b strings.Builder
	for i, s := range steps {
		if i > 0 && cell > 1 {
			b.WriteString(" ")
		}
		level := 0
		if top > 0 {
			level = int(math.Round(s.Share / top * 8))
		}
		frac := float64(i) / float64(max(1, len(steps)-1))
		glyph := strings.Repeat(string(widget.Block(max(level, 1))), cell)
		if level == 0 {
			b.WriteString(style.S.Faint.Render(strings.Repeat("▁", cell)))
			continue
		}
		b.WriteString(style.FG(clockColor(frac)).Render(glyph))
	}
	return layout.Fit(b.String(), w)
}

// --------------------------------------------------------------- heat ---

// tempColor: green when cool, warm colours as a chip nears the point where
// it slows itself down (about 100 °C for most).
func tempColor(c float64) lipgloss.Color {
	return style.Severity(widget.Clamp((c-40)/60, 0, 1))
}

func pressureText(p string) string {
	if p == "" {
		return ""
	}
	c := style.C.Green
	switch p {
	case metrics.PressureModerate:
		c = style.C.Yellow
	case metrics.PressureHeavy, metrics.PressureTrapping, metrics.PressureSleeping:
		c = style.C.Red
	}
	return style.S.Muted.Render("pressure ") + style.FG(c).Render(p)
}

func (m Model) heatCard(w, h int, compact bool) string {
	th := m.snap.Thermal
	inner := widget.CardInner(w)
	body := []string{}
	cpu, hasCPU := th.Group(metrics.GroupCPU)
	var head string
	if hasCPU {
		head = style.FG(tempColor(cpu.Max)).Bold(true).Render(fmt.Sprintf("%.0f °C", cpu.Max)) + style.S.Muted.Render("  hottest CPU sensor")
	} else if g, ok := th.Hottest(); ok {
		head = style.FG(tempColor(g.Max)).Bold(true).Render(fmt.Sprintf("%.0f °C", g.Max)) + style.S.Muted.Render("  hottest "+g.Name+" sensor")
	}
	right := ""
	if r := th.ThrottlesPerS; r != nil && *r > 0 {
		right = style.FG(style.C.Red).Render(fmt.Sprintf("throttling %.1f/s", *r))
	}
	body = append(body, layout.Spread(head, right, inner))
	if compact {
		var temps, fans []string
		for _, g := range th.Groups {
			temps = append(temps, style.S.Muted.Render(g.Name+" ")+style.FG(tempColor(g.Max)).Render(fmt.Sprintf("%.0f °C", g.Max)))
		}
		for _, f := range th.Fans {
			fans = append(fans, style.S.Muted.Render(f.Name+" ")+style.S.Subtle.Render(fmt.Sprintf("%.0f", f.RPM))+style.S.Muted.Render(" rpm"))
		}
		body = append(body, "", strings.Join(temps, "   "))
		if len(fans) > 0 {
			body = append(body, strings.Join(fans, "   "))
		}
		return widget.Card("Heat", pressureText(th.Pressure), body, w, h, false)
	}

	rows := len(th.Groups) + len(th.Fans)
	graphH := widget.CardBody(h) - 1 - 1 - rows - 1
	if hasCPU && graphH >= 1 {
		hist := m.tempHist.Last(inner)
		norm := make([]float64, len(hist))
		for i, v := range hist {
			norm[i] = widget.Clamp((v-30)/80, 0, 1) // 30–110 °C
		}
		body = append(body, "")
		body = append(body, widget.Graph(norm, inner, min(graphH, 4), widget.Heat)...)
	}
	body = append(body, "")
	labelW, valueW := 9, 10
	barW := max(0, inner-labelW-valueW-2)
	for _, g := range th.Groups {
		val := style.FG(tempColor(g.Max)).Render(layout.FitLeft(fmt.Sprintf("%.0f °C", g.Max), valueW-2)) + "  "
		bar := ""
		if barW >= 6 {
			bar = widget.Bar(widget.Clamp(g.Max/110, 0, 1), barW, tempColor(g.Max))
		}
		body = append(body, kvRow(g.Name, labelW, val+bar))
	}
	for _, f := range th.Fans {
		val := style.S.Subtle.Render(layout.FitLeft(fmt.Sprintf("%.0f", f.RPM), valueW-6)) + style.S.Muted.Render(" rpm  ")
		bar := ""
		if fr := f.Fraction(); fr >= 0 && barW >= 6 {
			bar = widget.Bar(fr, barW, style.C.Cyan)
		}
		body = append(body, kvRow(layout.Fit(f.Name, labelW), labelW, val+bar))
	}
	return widget.Card("Heat", pressureText(th.Pressure), body, w, h, false)
}
