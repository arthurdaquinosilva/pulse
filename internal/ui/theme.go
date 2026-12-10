package ui

import "github.com/charmbracelet/lipgloss"

// Palette. Colours are chosen to stay legible on dark terminals and to carry
// meaning consistently: green = user work, red = kernel work / danger,
// cyan = inbound, purple = outbound, yellow/orange = warning levels.
var (
	cText     = lipgloss.Color("#c0caf5")
	cSubtle   = lipgloss.Color("#a9b1d6")
	cMuted    = lipgloss.Color("#646c94")
	cFaint    = lipgloss.Color("#2c3149")
	cBorder   = lipgloss.Color("#292e42")
	cBorderHi = lipgloss.Color("#3d59a1")
	cAccent   = lipgloss.Color("#7aa2f7")
	cSelectBg = lipgloss.Color("#283457")
	cDarkFg   = lipgloss.Color("#1a1b26")
	cTile     = lipgloss.Color("#222436")

	cBlue   = lipgloss.Color("#7aa2f7")
	cCyan   = lipgloss.Color("#7dcfff")
	cTeal   = lipgloss.Color("#73daca")
	cGreen  = lipgloss.Color("#9ece6a")
	cYellow = lipgloss.Color("#e0af68")
	cOrange = lipgloss.Color("#ff9e64")
	cRed    = lipgloss.Color("#f7768e")
	cPurple = lipgloss.Color("#bb9af7")
	cPink   = lipgloss.Color("#ff007c")
)

// Semantic colours.
var (
	colUser   = cGreen
	colSystem = cRed
	colNice   = cBlue

	colMemApp        = cBlue
	colMemWired      = cPurple
	colMemCompressed = cYellow
	colMemCached     = cTeal

	colRx    = cCyan
	colTx    = cPurple
	colRead  = cTeal
	colWrite = cOrange
)

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	sText   = fg(cText)
	sSubtle = fg(cSubtle)
	sMuted  = fg(cMuted)
	sFaint  = fg(cFaint)
	sBorder = fg(cBorder)
	sBold   = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sTitle  = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sBig    = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sKey    = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	sHeader = lipgloss.NewStyle().Foreground(cMuted).Bold(true)
)

// severity maps a load fraction to a traffic-light colour.
func severity(frac float64) lipgloss.Color {
	switch {
	case frac >= 0.90:
		return cRed
	case frac >= 0.75:
		return cOrange
	case frac >= 0.50:
		return cYellow
	}
	return cGreen
}

// cpuSeverity colours per-process CPU%, where 100% means one full core.
func cpuSeverity(pct float64) lipgloss.Color {
	switch {
	case pct >= 90:
		return cOrange
	case pct >= 40:
		return cYellow
	case pct >= 0.5:
		return cText
	}
	return cMuted
}

// memSeverity colours a process memory footprint.
func memSeverity(b uint64) lipgloss.Color {
	switch {
	case b >= 2<<30:
		return cOrange
	case b >= 1<<30:
		return cYellow
	case b >= 16<<20:
		return cText
	}
	return cMuted
}
