package ui

import (
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

// listFeed replays a fixed list of snapshots, like a recording.
type listFeed struct {
	info  metrics.SystemInfo
	snaps []*metrics.Snapshot
}

func (f *listFeed) Info() metrics.SystemInfo { return f.info }
func (f *listFeed) Sample() (*metrics.Snapshot, error) {
	if len(f.snaps) == 0 {
		return nil, io.EOF
	}
	s := f.snaps[0]
	f.snaps = f.snaps[1:]
	return s, nil
}

func TestReplay(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	s, err := metrics.NewSamplerWithClock(metricstest.New(), func() time.Time { now = now.Add(2 * time.Second); return now })
	if err != nil {
		t.Fatal(err)
	}
	feed := &listFeed{info: s.Info()}
	for range 3 {
		snap, _ := s.Sample()
		feed.snaps = append(feed.snaps, snap)
	}
	var tm tea.Model = New(feed, Options{Interval: time.Second, Replay: true, Speed: 4})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	for range 4 { // three snapshots, then the end
		snap, err := feed.Sample()
		tm, _ = tm.Update(snapMsg{snap: snap, err: err})
	}
	m := tm.(Model)
	if !m.ended || !m.paused {
		t.Fatal("replay did not stop at the end of the recording")
	}
	if m.err != nil {
		t.Fatalf("end of recording reported as an error: %v", m.err)
	}
	if d := m.tickInterval(); d != 500*time.Millisecond {
		t.Fatalf("2 s recorded interval at ×4 should tick every 500ms, got %v", d)
	}
	head := ansi.Strip(m.View())
	if !strings.Contains(head, "ended") || !strings.Contains(head, "05:06:15") {
		t.Fatalf("header should show the end and the recorded time:\n%s", strings.SplitN(head, "\n", 4)[1])
	}
	m = press(m, "+")
	if m.speed != 8 {
		t.Fatalf("+ should play faster: speed %v", m.speed)
	}
	m = press(m, "2", "x")
	if m.confirm != nil || !strings.Contains(m.status, "recording") {
		t.Fatal("signals must be refused during a replay")
	}
}
