package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// levelMark is each level's glyph and colour. The glyphs differ, so the
// card reads the same without colour.
func levelMark(l insight.Level) (string, lipgloss.Color) {
	switch l {
	case insight.Alert:
		return "◆", style.C.Red
	case insight.Warn:
		return "▲", style.C.Yellow
	case insight.Info:
		return "●", style.C.Blue
	}
	return "●", style.C.Green
}

// insightLines lays the insights out for a card of width w: a mark, then
// the sentence wrapped beside it.
func (m Model) insightLines(w int) []string {
	inner := widget.CardInner(w)
	var out []string
	for _, in := range m.insights {
		mark, c := levelMark(in.Level)
		for i, l := range format.Wrap(in.Text, max(10, inner-2)) {
			lead := "  "
			if i == 0 {
				lead = style.FG(c).Render(mark) + " "
			}
			text := style.S.Subtle.Render(l)
			if in.Level == insight.Calm {
				text = style.S.Muted.Render(l)
			}
			out = append(out, lead+text)
		}
	}
	return out
}

// insightCardH is the height the card wants within a body of bodyH rows:
// up to a few lines on tall terminals, none on short ones, where the CPU
// and process table need the room.
func (m Model) insightCardH(w, bodyH int) int {
	if len(m.insights) == 0 {
		return 0
	}
	limit := 0
	switch {
	case bodyH >= 44:
		limit = 6
	case bodyH >= 34:
		limit = 4
	case bodyH >= 26:
		limit = 2
	case bodyH >= 22:
		limit = 1
	default:
		return 0
	}
	return widget.CardChrome + min(limit, len(m.insightLines(w)))
}

func (m Model) insightCard(w, h int) string {
	lines := m.insightLines(w)
	body := widget.CardBody(h)
	info := ""
	notes := 0
	for _, in := range m.insights {
		if in.Level != insight.Calm {
			notes++
		}
	}
	if len(lines) > body && body > 0 {
		// Show the whole first sentences that fit, and say what is left.
		lines = lines[:body]
		shown := 0
		for _, l := range lines {
			if !strings.HasPrefix(l, "  ") {
				shown++
			}
		}
		if more := notes - shown; more > 0 {
			info = style.S.Muted.Render(fmt.Sprintf("+%d more", more)) + style.S.Faint.Render("  ·  ")
		}
	}
	info += style.S.Key.Render("e") + style.S.Muted.Render(" explain")
	return widget.Card("What's happening", info, lines, w, h, false)
}

// clockText is a cluster's average clock, as it fits the CPU card's gutter.
func clockText(mhz float64) string {
	switch {
	case mhz <= 0:
		return "idle"
	case mhz < 1000:
		return fmt.Sprintf("%.0f MHz", mhz)
	}
	return fmt.Sprintf("%.1f GHz", mhz/1000)
}

// clockGutterW is the room the clock takes in the CPU card's gutter, or 0
// when clocks are unknown.
const clockW = 7 // "4.6 GHz"

func (m Model) hasClocks() bool {
	if m.snap == nil || m.snap.Clocks == nil {
		return false
	}
	for _, c := range m.snap.Clocks.Clusters {
		if c.MaxMHz > 0 {
			return true
		}
	}
	return false
}

func (m Model) clusterClock(ci int) string {
	c := m.snap.Clocks.Clusters[ci]
	text := layout.FitLeft(clockText(c.MHz), clockW)
	if c.MHz <= 0 {
		return style.S.Faint.Render(text)
	}
	return style.FG(clockColor(c.Fraction())).Render(text)
}

// clockColor: cool colours when a cluster runs slowly, warm near its top
// speed. Speed is not a problem in itself, so the scale never turns red.
func clockColor(frac float64) lipgloss.Color {
	switch {
	case frac >= 0.85:
		return style.C.Orange
	case frac >= 0.6:
		return style.C.Yellow
	case frac >= 0.35:
		return style.C.Green
	}
	return style.C.Teal
}
