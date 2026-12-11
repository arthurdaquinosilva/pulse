package ui

import (
	"os"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/platform"
)

// TestRealFrames renders frames from the live system. Opt-in:
//
//	PULSE_REAL=1 PULSE_DUMP=1 go test ./internal/ui -run TestRealFrames -v
func TestRealFrames(t *testing.T) {
	if os.Getenv("PULSE_REAL") == "" {
		t.Skip("set PULSE_REAL=1 to render frames from the live system")
	}
	src, err := platform.NewSource()
	if err != nil {
		t.Skip(err)
	}
	s, err := metrics.NewSampler(src)
	if err != nil {
		t.Fatal(err)
	}
	w, h := 170, 50
	var tm tea.Model = New(s, Options{Interval: time.Second, Version: "dev"})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for i := 0; i < 6; i++ {
		time.Sleep(500 * time.Millisecond)
		start := time.Now()
		snap, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("sample %d took %v (%d processes)", i, time.Since(start), len(snap.Processes))
		tm, _ = tm.Update(snapMsg{snap: snap})
	}
	m := tm.(Model)
	start := time.Now()
	frame := m.View()
	t.Logf("render took %v", time.Since(start))
	checkFrame(t, "real-overview", frame, w, h)
	checkFrame(t, "real-processes", press(m, "2").View(), w, h)
	checkFrame(t, "real-system", press(m, "3").View(), w, h)
	checkFrame(t, "real-detail", press(m, "enter").View(), w, h)
	checkFrame(t, "real-energy", press(m, "6").View(), w, h)
}
