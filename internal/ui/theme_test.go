package ui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func withTheme(t *testing.T, name string, profile termenv.Profile) {
	t.Helper()
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(profile)
	if err := SetTheme(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		lipgloss.SetColorProfile(prevProfile)
		_ = SetTheme("dark")
	})
}

func TestThemesRenderEveryView(t *testing.T) {
	for _, name := range ThemeNames() {
		t.Run(name, func(t *testing.T) {
			withTheme(t, name, termenv.TrueColor)
			m := newTestModel(t, 120, 40)
			for _, keys := range [][]string{nil, {"2"}, {"3"}, {"5"}, {"6"}, {"7"}, {"8"}, {"x"}} {
				checkFrame(t, name+"/"+strings.Join(keys, ""), press(m, keys...).View(), 120, 40)
			}
		})
	}
	if err := SetTheme("nope"); err == nil {
		t.Fatal("unknown theme accepted")
	}
}

var colourSGR = regexp.MustCompile(`\x1b\[[0-9;]*(38|48);[25];`)

// Mono must emit no colour at all, yet keep the cursor row and the kill
// prompt visible through reverse video, and keep stacked bars readable.
func TestMonoHasNoColour(t *testing.T) {
	withTheme(t, "mono", termenv.ANSI)
	m := newTestModel(t, 120, 40)
	frame := press(m, "2").View()
	if loc := colourSGR.FindStringIndex(frame); loc != nil {
		t.Fatalf("colour escape in mono output: %q", frame[loc[0]:min(len(frame), loc[1]+10)])
	}
	if !strings.Contains(frame, "\x1b[1;7m") && !strings.Contains(frame, "\x1b[7;1m") && !strings.Contains(frame, ";7m") {
		t.Error("selected row is not in reverse video")
	}
	mem := ansi.Strip(press(m, "5").View())
	for _, g := range []string{"█", "▓", "▒", "░"} {
		if !strings.Contains(mem, g) {
			t.Errorf("memory breakdown lacks the %q segment glyph", g)
		}
	}
}

func TestConfigureColorHonoursNoColor(t *testing.T) {
	prev := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(prev); _ = SetTheme("dark") })

	t.Setenv("NO_COLOR", "1")
	lipgloss.SetColorProfile(termenv.Ascii) // what termenv picks under NO_COLOR
	if err := ConfigureColor(""); err != nil {
		t.Fatal(err)
	}
	if themeName != "mono" || lipgloss.ColorProfile() != termenv.ANSI {
		t.Fatalf("NO_COLOR gave theme %q, profile %v", themeName, lipgloss.ColorProfile())
	}
	// An explicit theme wins over NO_COLOR.
	if err := ConfigureColor("light"); err != nil || themeName != "light" {
		t.Fatalf("explicit theme: %q, %v", themeName, err)
	}
}
