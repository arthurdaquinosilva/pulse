package ui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/tuikit/style"
)

// What colours mean in pulse, in every theme: green is user work, red
// kernel work or danger, cyan inbound and purple outbound, yellow and
// orange warning levels. Views use these names rather than raw hues, and
// they follow the theme through style.OnChange.
var (
	colUser, colSystem, colNice                            lipgloss.Color
	colMemApp, colMemWired, colMemCompressed, colMemCached lipgloss.Color
	colRx, colTx, colRead, colWrite                        lipgloss.Color
	clusterColors, shareColors                             []lipgloss.Color
)

func init() {
	style.OnChange(func() {
		c := style.C
		colUser, colSystem, colNice = c.Green, c.Red, c.Blue
		colMemApp, colMemWired, colMemCompressed, colMemCached = c.Blue, c.Purple, c.Yellow, c.Teal
		colRx, colTx, colRead, colWrite = c.Cyan, c.Purple, c.Teal, c.Orange
		clusterColors = []lipgloss.Color{c.Purple, c.Blue, c.Teal, c.Yellow, c.Pink}
		shareColors = []lipgloss.Color{c.Yellow, c.Orange, c.Purple, c.Blue, c.Teal}
	})
}

// cpuSeverity colours per-process CPU%, where 100% means one full core.
func cpuSeverity(pct float64) lipgloss.Color {
	switch {
	case pct >= 90:
		return style.C.Orange
	case pct >= 40:
		return style.C.Yellow
	case pct >= 0.5:
		return style.C.Text
	}
	return style.C.Muted
}

// memSeverity colours a process memory footprint.
func memSeverity(b uint64) lipgloss.Color {
	switch {
	case b >= 2<<30:
		return style.C.Orange
	case b >= 1<<30:
		return style.C.Yellow
	case b >= 16<<20:
		return style.C.Text
	}
	return style.C.Muted
}
