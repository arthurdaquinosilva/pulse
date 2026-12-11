package ui

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Colours carry meaning consistently in every theme: green = user work,
// red = kernel work / danger, cyan = inbound, purple = outbound,
// yellow/orange = warning levels. The views only ever use these names, so a
// theme is just a different assignment of them.
var (
	cText, cSubtle, cMuted, cFaint lipgloss.Color
	cBorder, cBorderHi, cAccent    lipgloss.Color
	cSelectBg, cDarkFg, cTile      lipgloss.Color

	cBlue, cCyan, cTeal, cGreen, cYellow lipgloss.Color
	cOrange, cRed, cPurple, cPink        lipgloss.Color
)

// Semantic colours, derived from the palette.
var (
	colUser, colSystem, colNice                            lipgloss.Color
	colMemApp, colMemWired, colMemCompressed, colMemCached lipgloss.Color
	colRx, colTx, colRead, colWrite                        lipgloss.Color
	clusterColors, shareColors, logoShades                 []lipgloss.Color
	sText, sSubtle, sMuted, sFaint, sBorder, sBold, sTitle lipgloss.Style
	sBig, sKey                                             lipgloss.Style
	themeName                                              string
	mono                                                   bool // attributes instead of colours (NO_COLOR)
	monoGlyphs                                             map[lipgloss.Color]string
	monoStrong                                             map[lipgloss.Color]bool
	monoWeak                                               map[lipgloss.Color]bool
)

type palette struct {
	text, subtle, muted, faint  string
	border, borderHi, accent    string
	selectBg, darkFg, tile      string
	blue, cyan, teal, green     string
	yellow, orange, red, purple string
	pink                        string
	logo                        [5]string
}

var themes = map[string]palette{
	// Tokyo Night: the default, for dark terminals.
	"dark": {
		text: "#c0caf5", subtle: "#a9b1d6", muted: "#646c94", faint: "#2c3149",
		border: "#292e42", borderHi: "#3d59a1", accent: "#7aa2f7",
		selectBg: "#283457", darkFg: "#1a1b26", tile: "#222436",
		blue: "#7aa2f7", cyan: "#7dcfff", teal: "#73daca", green: "#9ece6a",
		yellow: "#e0af68", orange: "#ff9e64", red: "#f7768e", purple: "#bb9af7", pink: "#ff007c",
		logo: [5]string{"#7aa2f7", "#8a9ef7", "#9a9af7", "#ab97f7", "#bb9af7"},
	},
	// Tokyo Night Day, for light terminals.
	"light": {
		text: "#3760bf", subtle: "#4c5a8a", muted: "#7a82a8", faint: "#c4c8da",
		border: "#c4c8da", borderHi: "#2e7de9", accent: "#2e7de9",
		selectBg: "#b7c1e3", darkFg: "#e1e2e7", tile: "#d4d8e8",
		blue: "#2e7de9", cyan: "#007197", teal: "#118c74", green: "#587539",
		yellow: "#8c6c3e", orange: "#b15c00", red: "#d20f50", purple: "#9854f1", pink: "#d20065",
		logo: [5]string{"#2e7de9", "#4f71ec", "#6d66ee", "#835cf0", "#9854f1"},
	},
	// Dark, with the Okabe–Ito palette, which stays distinguishable with
	// every common colour-vision deficiency. Red/green pairs become
	// vermillion/blue: user time is sky blue, kernel time and danger
	// vermillion, and the traffic light runs blue → yellow → orange →
	// vermillion.
	"colorblind": {
		text: "#d8dce8", subtle: "#b4bacb", muted: "#767d94", faint: "#30354a",
		border: "#2c3146", borderHi: "#5a6b9c", accent: "#56b4e9",
		selectBg: "#2e3a5c", darkFg: "#15161e", tile: "#232638",
		blue: "#0072b2", cyan: "#56b4e9", teal: "#009e73", green: "#56b4e9",
		yellow: "#f0e442", orange: "#e69f00", red: "#d55e00", purple: "#cc79a7", pink: "#cc79a7",
		logo: [5]string{"#56b4e9", "#56b4e9", "#009e73", "#e69f00", "#cc79a7"},
	},
}

// ThemeNames lists the available themes, including "mono".
func ThemeNames() []string {
	names := []string{"mono"}
	for n := range themes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func init() { _ = SetTheme("dark") }

// SetTheme selects the colour theme for every later frame. "mono" uses no
// colour at all: emphasis comes from bold, faint and reverse video, and
// the segments of stacked bars from distinct glyphs. It is what NO_COLOR
// (https://no-color.org) selects.
func SetTheme(name string) error {
	if name == "mono" {
		applyMono()
		return nil
	}
	p, ok := themes[name]
	if !ok {
		return fmt.Errorf("unknown theme %q (available: %s)", name, strings.Join(ThemeNames(), ", "))
	}
	mono = false
	applyPalette(p)
	themeName = name
	return nil
}

func applyPalette(p palette) {
	c := func(s string) lipgloss.Color { return lipgloss.Color(s) }
	cText, cSubtle, cMuted, cFaint = c(p.text), c(p.subtle), c(p.muted), c(p.faint)
	cBorder, cBorderHi, cAccent = c(p.border), c(p.borderHi), c(p.accent)
	cSelectBg, cDarkFg, cTile = c(p.selectBg), c(p.darkFg), c(p.tile)
	cBlue, cCyan, cTeal, cGreen, cYellow = c(p.blue), c(p.cyan), c(p.teal), c(p.green), c(p.yellow)
	cOrange, cRed, cPurple, cPink = c(p.orange), c(p.red), c(p.purple), c(p.pink)
	logoShades = nil
	for _, s := range p.logo {
		logoShades = append(logoShades, c(s))
	}
	deriveStyles()
}

// applyMono gives every colour a distinct token that no terminal can
// parse, so it renders as no colour at all, while the views can still tell
// colours apart: fg() maps danger colours to bold and muted ones to faint,
// and stacked bars map each colour to its own glyph.
func applyMono() {
	tok := func(s string) lipgloss.Color { return lipgloss.Color("mono:" + s) }
	cText, cSubtle, cMuted, cFaint = tok("text"), tok("subtle"), tok("muted"), tok("faint")
	cBorder, cBorderHi, cAccent = tok("border"), tok("borderhi"), tok("accent")
	cSelectBg, cDarkFg, cTile = tok("selectbg"), tok("darkfg"), tok("tile")
	cBlue, cCyan, cTeal, cGreen, cYellow = tok("blue"), tok("cyan"), tok("teal"), tok("green"), tok("yellow")
	cOrange, cRed, cPurple, cPink = tok("orange"), tok("red"), tok("purple"), tok("pink")
	logoShades = []lipgloss.Color{cText}
	// Only the colours that share stacked bars need glyphs; status dots
	// in other colours stay "●".
	monoGlyphs = map[lipgloss.Color]string{
		cBlue: "█", cPurple: "▓", cYellow: "▒", cTeal: "░", cOrange: "▚", cCyan: "▞",
	}
	monoStrong = map[lipgloss.Color]bool{cRed: true, cOrange: true, cAccent: true, cText: false}
	monoWeak = map[lipgloss.Color]bool{cMuted: true, cFaint: true, cBorder: true}
	mono, themeName = true, "mono"
	deriveStyles()
}

func deriveStyles() {
	colUser, colSystem, colNice = cGreen, cRed, cBlue
	colMemApp, colMemWired, colMemCompressed, colMemCached = cBlue, cPurple, cYellow, cTeal
	colRx, colTx, colRead, colWrite = cCyan, cPurple, cTeal, cOrange
	clusterColors = []lipgloss.Color{cPurple, cBlue, cTeal, cYellow, cPink}
	shareColors = []lipgloss.Color{cYellow, cOrange, cPurple, cBlue, cTeal}

	sText, sSubtle, sMuted, sFaint, sBorder = fg(cText), fg(cSubtle), fg(cMuted), fg(cFaint), fg(cBorder)
	sBold = fg(cText).Bold(true)
	sTitle = fg(cText).Bold(true)
	sBig = fg(cText).Bold(true)
	sKey = fg(cAccent).Bold(true)
}

// fg is a style with foreground c. In mono, where colours carry no
// information, alarm colours become bold and muted ones faint.
func fg(c lipgloss.Color) lipgloss.Style {
	s := lipgloss.NewStyle().Foreground(c)
	if mono {
		switch {
		case monoStrong[c]:
			s = s.Bold(true)
		case monoWeak[c]:
			s = s.Faint(true)
		}
	}
	return s
}

// fill renders n cells of a bar segment of colour c: the thin rule in
// colour themes, a glyph unique to the colour in mono.
func fill(c lipgloss.Color, n int) string {
	if n <= 0 {
		return ""
	}
	if mono {
		if g, ok := monoGlyphs[c]; ok {
			return strings.Repeat(g, n)
		}
	}
	return fg(c).Render(strings.Repeat(barFull, n))
}

// dot is a small legend marker; in mono it shows the bar glyph of its
// colour, so a legend still matches its bar.
func dot(c lipgloss.Color) string {
	if mono {
		if g, ok := monoGlyphs[c]; ok {
			return g
		}
		if monoWeak[c] {
			return "·"
		}
		return fg(c).Render("●")
	}
	return fg(c).Render("●")
}

// selectedStyle highlights the table row under the cursor.
func selectedStyle() lipgloss.Style {
	if mono {
		return lipgloss.NewStyle().Reverse(true).Bold(true)
	}
	return lipgloss.NewStyle().Background(cSelectBg).Foreground(cText).Bold(true)
}

// alertStyle is the banner of a question that needs an answer (kill?).
func alertStyle() lipgloss.Style {
	if mono {
		return lipgloss.NewStyle().Reverse(true).Bold(true)
	}
	return lipgloss.NewStyle().Background(cRed).Foreground(cDarkFg).Bold(true)
}

// tileStyle is the soft background behind core cells and tiles.
func tileStyle() lipgloss.Style {
	if mono {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Background(cTile)
}

// ConfigureColor picks the colour profile and theme for the terminal.
// theme "" means automatic: mono when NO_COLOR is set, otherwise dark.
// NO_COLOR forbids colour, not emphasis, so mono keeps bold, faint and
// reverse video, which needs at least the basic ANSI profile.
func ConfigureColor(theme string) error {
	noColor := os.Getenv("NO_COLOR") != ""
	if theme == "" {
		theme = "dark"
		if noColor {
			theme = "mono"
		}
	}
	if err := SetTheme(theme); err != nil {
		return err
	}
	if mono && lipgloss.ColorProfile() == termenv.Ascii {
		lipgloss.SetColorProfile(termenv.ANSI)
	}
	return nil
}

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
