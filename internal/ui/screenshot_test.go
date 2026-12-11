package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/pulse/internal/ansisvg"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

// TestScreenshots renders the README images from the deterministic demo
// source (no real machine data). Opt-in:
//
//	make screenshots   # = PULSE_SCREENSHOTS=docs go test ./internal/ui -run TestScreenshots
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("PULSE_SCREENSHOTS")
	if dir == "" {
		t.Skip("set PULSE_SCREENSHOTS=<dir> to write SVG screenshots")
	}
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)

	demo := metricstest.NewDemo()
	now := demo.Start
	s, err := metrics.NewSamplerWithClock(demo, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	const w, h = 120, 38
	var tm tea.Model = New(s, Options{Interval: time.Second, Version: "v0.1.0"})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	// The detail view keeps its own per-process history, which only grows
	// while it is open: run a second model with it open from the start.
	var detail tea.Model
	for i := 0; i < 150; i++ { // fill the history graphs
		now = now.Add(time.Second)
		snap, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		tm, _ = tm.Update(snapMsg{snap: snap})
		if i == 0 {
			detail = press(tm.(Model), "2", "enter")
		} else {
			detail, _ = detail.Update(snapMsg{snap: snap})
		}
	}
	m := tm.(Model)

	shots := []struct {
		file, title string
		keys        []string
	}{
		{"overview.svg", "pulse — overview", nil},
		{"processes.svg", "pulse — processes", []string{"2"}},
		{"details.svg", "pulse — process details", []string{"2", "enter"}},
		{"system.svg", "pulse — system", []string{"3"}},
		{"learn.svg", "pulse — learn", []string{"4"}},
		{"memory.svg", "pulse — memory", []string{"5"}},
		{"energy.svg", "pulse — energy", []string{"6"}},
		{"disk.svg", "pulse — disk", []string{"7"}},
		{"network.svg", "pulse — network", []string{"8"}},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sh := range shots {
		frame := press(m, sh.keys...).View()
		if sh.file == "details.svg" {
			frame = detail.View()
		}
		checkFrame(t, sh.file, frame, w, h)
		svg := ansisvg.Render(frame, ansisvg.Options{Title: sh.title})
		if err := os.WriteFile(filepath.Join(dir, sh.file), []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (%d KiB)", sh.file, len(svg)/1024)
	}
}
