package ui

import (
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func withTheme(t *testing.T, name string, profile termenv.Profile) {
	t.Helper()
	frametest.WithTheme(t, name, profile)
}

func TestThemesRenderEveryView(t *testing.T) {
	for _, name := range style.Names() {
		t.Run(name, func(t *testing.T) {
			withTheme(t, name, termenv.TrueColor)
			m := newTestModel(t, 120, 40)
			for _, keys := range [][]string{nil, {"2"}, {"3"}, {"5"}, {"6"}, {"7"}, {"8"}, {"x"}} {
				checkFrame(t, name+"/"+strings.Join(keys, ""), press(m, keys...).View(), 120, 40)
			}
		})
	}
	if err := style.Set("nope"); err == nil {
		t.Fatal("unknown theme accepted")
	}
}

// Mono must emit no colour at all, yet keep the cursor row and the kill
// prompt visible through reverse video, and keep stacked bars readable.
func TestMonoHasNoColour(t *testing.T) {
	withTheme(t, "mono", termenv.ANSI)
	m := newTestModel(t, 120, 40)
	frame := press(m, "2").View()
	frametest.NoColour(t, "processes", frame)
	if !strings.Contains(frame, "\x1b[1;7m") && !strings.Contains(frame, "\x1b[7;1m") && !strings.Contains(frame, ";7m") {
		t.Error("selected row is not in reverse video")
	}
	mem := ansi.Strip(press(m, "5").View())
	for _, g := range []string{"█", "▓", "▒", "░"} {
		if !strings.Contains(mem, g) {
			t.Errorf("memory breakdown lacks the %q widget.Segment glyph", g)
		}
	}
	// The demo has clocks, heat and insights: those views too stay
	// colourless, and an insight's level shows in its glyph.
	demo, _ := demoModel(t, 120, 40, 60)
	for _, k := range []string{"1", "6"} {
		frametest.NoColour(t, "demo "+k, press(demo, k).View())
	}
	// Calm and Info share a dot; a warning and an alert each have their own.
	info, _ := levelMark(insight.Info)
	warn, _ := levelMark(insight.Warn)
	alert, _ := levelMark(insight.Alert)
	if warn == info || alert == info || warn == alert {
		t.Errorf("insight glyphs do not tell levels apart: info %q warn %q alert %q", info, warn, alert)
	}
}
