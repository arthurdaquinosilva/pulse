package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// rewindModel is the demo after n samples, with a way to feed it more.
func rewindModel(t *testing.T, n int) (Model, func(Model, int) Model) {
	t.Helper()
	s, next := demoFeed(t)
	var tm tea.Model = New(s, Options{Interval: time.Second, Version: "test", Rewind: 30 * time.Minute})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	more := func(m Model, k int) Model {
		var tm tea.Model = m
		for i := 0; i < k; i++ {
			tm, _ = tm.Update(snapMsg{snap: next()})
		}
		return tm.(Model)
	}
	return more(tm.(Model), n), more
}

func TestRewindStepsBackAndReturns(t *testing.T) {
	m, _ := rewindModel(t, 60)
	newest := m.past.newest()
	liveTime := m.snap.Time

	r := press(m, "[", "[", "[")
	if !r.rewound() || r.at != newest-3 {
		t.Fatalf("at %d, want %d", r.at, newest-3)
	}
	if want := liveTime.Add(-3 * time.Second); !r.snap.Time.Equal(want) {
		t.Errorf("snapshot from %v, want %v", r.snap.Time, want)
	}
	if got := r.cpuHist.Len(); got != m.cpuHist.Len()-3 {
		t.Errorf("CPU graph has %d samples, want %d", got, m.cpuHist.Len()-3)
	}
	frame := ansi.Strip(r.View())
	for _, want := range []string{"◀ rewind", "3s ago", "busiest kept"} {
		if want == "busiest kept" {
			frame = ansi.Strip(press(r, "2").View())
		}
		if !strings.Contains(frame, want) {
			t.Errorf("rewound frame lacks %q", want)
		}
	}

	// ] steps forward; past the newest sample is live again.
	if f := press(r, "]"); f.at != newest-2 {
		t.Errorf("] went to %d, want %d", f.at, newest-2)
	}
	for _, keys := range [][]string{{"esc"}, {"]", "]", "]"}} {
		l := press(r, keys...)
		if l.rewound() || l.snap != m.snap {
			t.Errorf("%v did not return to the live snapshot", keys)
		}
	}
}

// Going back and returning must leave every graph exactly as live sampling
// built it: the rebuild and the live path push the same points.
func TestRewindRebuildMatchesLive(t *testing.T) {
	m, _ := rewindModel(t, 90)
	back := press(m, "[", "[", "esc")
	rings := func(m Model) [][]float64 {
		out := [][]float64{}
		for _, r := range []interface{ Last(int) []float64 }{m.cpuHist, m.memHist, m.rxHist, m.txHist, m.readHist,
			m.wrHist, m.pressHist, m.swapHist, m.powerHist, m.tempHist} {
			out = append(out, r.Last(historyLen))
		}
		for _, r := range m.clusterHist {
			out = append(out, r.Last(historyLen))
		}
		return out
	}
	a, b := rings(m), rings(back)
	for i := range a {
		if !slices.Equal(a[i], b[i]) {
			t.Errorf("graph %d differs after a rewind round trip:\nlive    %v\nrebuilt %v", i, a[i][len(a[i])-5:], b[i][len(b[i])-5:])
		}
	}
	if m.energyJ != back.energyJ || m.procWatts != back.procWatts {
		t.Errorf("energy %v/%v, process watts %v/%v", m.energyJ, back.energyJ, m.procWatts, back.procWatts)
	}
}

// Samples keep arriving while rewound: the screen stays put, and returning
// to live shows the newest.
func TestRewindFrozenWhileSampling(t *testing.T) {
	m, more := rewindModel(t, 30)
	r := press(m, "[", "[")
	at, when := r.at, r.snap.Time
	r = more(r, 5)
	if r.at != at || !r.snap.Time.Equal(when) {
		t.Fatalf("the rewound screen moved: at %d→%d, %v→%v", at, r.at, when, r.snap.Time)
	}
	l := press(r, "esc")
	if l.rewound() || l.snap.Time.Sub(when) != 7*time.Second {
		t.Errorf("live is %v after the shown moment, want 7s", l.snap.Time.Sub(when))
	}
}

func TestRewindRefusesSignals(t *testing.T) {
	m, _ := rewindModel(t, 10)
	r := press(m, "2", "[", "x")
	if r.confirm != nil {
		t.Fatal("asked to signal a process from the past")
	}
	if !strings.Contains(r.status, "past") {
		t.Errorf("status %q", r.status)
	}
}

func TestRewindOff(t *testing.T) {
	m, _ := rewindModel(t, 5)
	m.past = nil
	r := press(m, "[")
	if r.rewound() || !strings.Contains(r.status, "rewind is off") {
		t.Errorf("rewound %v, status %q", r.rewound(), r.status)
	}
}

func TestRewindStopsAtTheOldest(t *testing.T) {
	m, _ := rewindModel(t, 5)
	keys := slices.Repeat([]string{"["}, 20)
	r := press(m, keys...)
	if r.at != r.past.first {
		t.Errorf("at %d, want the oldest, %d", r.at, r.past.first)
	}
	if !strings.Contains(r.status, "remembers back to here") {
		t.Errorf("status %q", r.status)
	}
}

func TestTimelineClick(t *testing.T) {
	m, _ := rewindModel(t, 60)
	r := press(m, "[")
	left, right := -1, -1 // the ends of the bar
	for x := range r.w {
		if _, ok := r.timeline().PosAt(x, r.w); ok {
			if left < 0 {
				left = x
			}
			right = x
		}
	}
	var tm tea.Model = r
	tm, _ = tm.Update(tea.MouseMsg{X: left, Y: r.h - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if got := tm.(Model).at; got != r.past.first {
		t.Errorf("a click at the left end went to %d, want %d", got, r.past.first)
	}
	tm, _ = tm.Update(tea.MouseMsg{X: right, Y: r.h - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if got := tm.(Model).at; got != r.past.newest() {
		t.Errorf("a click at the right end went to %d, want %d", got, r.past.newest())
	}
}

func ins(level insight.Level, key string) insight.Insight {
	return insight.Insight{Level: level, Key: key, Text: key + " happened"}
}

func TestHistoryEventsAndWindow(t *testing.T) {
	h := &history{buf: make([]entry, 100), strs: map[string]string{}}
	snap := &metrics.Snapshot{}
	add := func(list ...insight.Insight) { h.add(entry{snap: snap, insights: list}) }

	add(ins(insight.Calm, "calm"))
	add(ins(insight.Warn, "memory")) // new: an event
	add(ins(insight.Warn, "memory")) // still there: no event
	add()
	add(ins(insight.Warn, "memory")) // back within eventQuiet: no event
	add(ins(insight.Alert, "disk"), ins(insight.Warn, "memory"))
	if len(h.events) != 2 || h.events[0].key != "memory" || h.events[0].seq != 1 || h.events[1].key != "disk" {
		t.Fatalf("events %+v", h.events)
	}
	for range 200 {
		add()
	}
	if h.len() != 100 || h.first != 106 || len(h.events) != 0 {
		t.Errorf("len %d first %d events %d after the window moved on", h.len(), h.first, len(h.events))
	}
}

func TestJumpBetweenEvents(t *testing.T) {
	m, _ := rewindModel(t, 20)
	h := m.past
	h.events = []event{{seq: h.first + 3, key: "a", level: insight.Warn, text: "first thing"},
		{seq: h.first + 10, key: "b", level: insight.Alert, text: "second thing"}}
	r := press(m, "{")
	if r.at != h.first+10 || r.status != "second thing" {
		t.Fatalf("{ from live: at %d status %q", r.at, r.status)
	}
	if r = press(r, "{"); r.at != h.first+3 {
		t.Errorf("second { went to %d", r.at)
	}
	if r = press(r, "{"); r.at != h.first+3 || r.status != "no earlier events" {
		t.Errorf("{ with nothing earlier: at %d status %q", r.at, r.status)
	}
	if r = press(r, "}", "}"); r.rewound() {
		t.Errorf("} past the last event did not return to live")
	}
}

func TestTrimKeepsTheBusiest(t *testing.T) {
	h := &history{strs: map[string]string{}}
	s := &metrics.Snapshot{}
	for i := 1; i <= 300; i++ {
		s.Processes = append(s.Processes, metrics.Process{PID: i, Name: fmt.Sprintf("p%d", i%7), Command: "same command",
			CPU: float64(i), Memory: uint64(301-i) << 20})
	}
	pin := 150
	got := h.trim(s, pin)
	if len(got.Processes) > keepByCPU+keepByMem+keepByPower+keepByDisk+keepByNet+1 {
		t.Errorf("kept %d processes", len(got.Processes))
	}
	has := func(pid int) bool { return findIn(got, pid) != nil }
	if !has(300) || !has(1) || !has(pin) || has(100) {
		t.Errorf("busiest CPU %v, most memory %v, pinned %v, quiet one %v", has(300), has(1), has(pin), has(100))
	}
	if len(s.Processes) != 300 {
		t.Error("trim changed the live snapshot")
	}
	if len(h.strs) != 9 { // 7 names, 1 command, and "" for the empty user and path
		t.Errorf("%d distinct strings stored, want 9", len(h.strs))
	}
}
