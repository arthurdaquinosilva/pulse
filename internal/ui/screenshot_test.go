package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
	"github.com/arthurdaquinosilva/tuikit/ansisvg"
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

	const w, h = 120, 38
	m, detail := demoModel(t, w, h, 150)

	shots := []struct {
		file, title string
		keys        []string
	}{
		{"overview.svg", "pulse — overview", nil},
		{"processes.svg", "pulse — processes", []string{"2"}},
		{"details.svg", "pulse — process details", nil},
		{"threads.svg", "pulse — threads", []string{"tab"}},
		{"memorymap.svg", "pulse — memory map", []string{"tab", "tab"}},
		{"system.svg", "pulse — system", []string{"3"}},
		{"learn.svg", "pulse — learn", []string{"4"}},
		{"memory.svg", "pulse — memory", []string{"5"}},
		{"consumers.svg", "pulse — top consumers", []string{"v"}},
		{"percpu.svg", "pulse — memory per CPU", []string{"5", "v"}},
		{"energy.svg", "pulse — energy", []string{"6"}},
		{"disk.svg", "pulse — disk", []string{"7"}},
		{"network.svg", "pulse — network", []string{"8"}},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sh := range shots {
		frame := press(m, sh.keys...).View()
		switch sh.file {
		case "details.svg", "threads.svg", "memorymap.svg":
			frame = press(detail.(Model), sh.keys...).View()
		}
		checkFrame(t, sh.file, frame, w, h)
		svg := ansisvg.Render(frame, ansisvg.Options{Title: sh.title})
		if err := os.WriteFile(filepath.Join(dir, sh.file), []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (%d KiB)", sh.file, len(svg)/1024)
	}
}

// demoFeed is the demo machine sampled once a simulated second: next
// advances the clock and takes a sample.
func demoFeed(t testing.TB) (*metrics.Sampler, func() *metrics.Snapshot) {
	t.Helper()
	demo := metricstest.NewDemo()
	now := demo.Start
	s, err := metrics.NewSamplerWithClock(demo, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return s, func() *metrics.Snapshot {
		now = now.Add(time.Second)
		snap, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
}

// demoModel runs the demo machine for n simulated seconds and returns the
// model plus the same model with a process's details open, its CPU graph
// filled from the rewind history.
func demoModel(t testing.TB, w, h, n int) (Model, tea.Model) {
	t.Helper()
	s, next := demoFeed(t)
	var tm tea.Model = New(s, Options{Interval: time.Second, Version: "v0.1.0", Rewind: 30 * time.Minute})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for i := 0; i < n; i++ {
		tm, _ = tm.Update(snapMsg{snap: next()})
	}
	// Inspect the process twice, a simulated second apart, so its threads
	// have rates. The sample in between only moves the demo's clock.
	detail := inspectOnce(press(tm.(Model), "2", "enter"))
	next()
	return tm.(Model), inspectOnce(detail)
}

// inspectOnce runs the inspection a detail view asks for.
func inspectOnce(m Model) Model {
	if cmd := m.inspectCmd(); cmd != nil {
		tm, _ := m.Update(cmd())
		return tm.(Model)
	}
	return m
}

// TestDemoFrames renders every tab from the demo machine with realistic
// rates (TestFramesFitTerminal samples faster than the demo's clock). With
// PULSE_DUMP=1 it prints them.
func TestDemoFrames(t *testing.T) {
	for _, sz := range [][2]int{{120, 38}, {90, 30}, {200, 55}} {
		m, _ := demoModel(t, sz[0], sz[1], 150)
		for _, k := range []string{"1", "5", "6", "e"} {
			checkFrame(t, fmt.Sprintf("demo-%s@%dx%d", k, sz[0], sz[1]), press(m, k).View(), sz[0], sz[1])
		}
	}
}
