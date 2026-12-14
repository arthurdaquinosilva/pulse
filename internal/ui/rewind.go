package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Rewind keeps the recent past in memory so any view can be shown as it
// was a few minutes ago. Every sample is stored as an entry; the graphs of
// a past moment are rebuilt from the entries before it, so a rewound view
// is drawn by exactly the same code as a live one.
//
// A full snapshot of ~570 processes is about 190 KiB, which for half an
// hour would be over 300 MiB. An entry therefore keeps only the processes
// worth looking back at, the busiest by CPU, memory, power and disk, and
// shares the strings (names, commands, users) that repeat from sample to
// sample.

// maxRewindSamples bounds memory whatever the window and interval.
const maxRewindSamples = 3600

// How many of the busiest processes an entry keeps, by each measure. The
// union is usually 50–90 processes (53 of 570 on an idle Mac, ~19 KiB).
const (
	keepByCPU   = 50
	keepByMem   = 50
	keepByPower = 15
	keepByDisk  = 15
)

// eventQuiet is how many samples an insight must have been absent before
// its return counts as a new event on the timeline.
const eventQuiet = 60

type entry struct {
	snap      *metrics.Snapshot // processes trimmed to the busiest
	insights  []insight.Insight
	watts     float64 // what the power graph got
	procWatts float64 // power billed to processes, all of them
	energyJ   float64 // energy used since pulse started
}

// event is a moment worth jumping to: an insight that was not there the
// sample before.
type event struct {
	seq   int64
	key   string
	level insight.Level
	text  string
}

// history is a ring of entries addressed by sequence number: the first
// sample pulse took is 0, and numbers keep growing as old entries drop out.
type history struct {
	buf    []entry
	first  int64 // the oldest entry held
	next   int64 // the number the next entry gets
	events []event
	strs   map[string]string
}

// newHistory holds window worth of samples taken every interval, at least
// as many as the graphs show and at most maxRewindSamples. A zero window
// turns rewind off.
func newHistory(window, interval time.Duration) *history {
	if window <= 0 || interval <= 0 {
		return nil
	}
	n := int(window / interval)
	n = max(historyLen, min(maxRewindSamples, n))
	return &history{buf: make([]entry, n), strs: map[string]string{}}
}

func (h *history) len() int            { return int(h.next - h.first) }
func (h *history) newest() int64       { return h.next - 1 }
func (h *history) at(seq int64) *entry { return &h.buf[seq%int64(len(h.buf))] }

// span is how far back the history reaches.
func (h *history) span() time.Duration {
	if h.len() < 2 {
		return 0
	}
	return h.at(h.newest()).snap.Time.Sub(h.at(h.first).snap.Time)
}

func (h *history) add(e entry) {
	var prev []insight.Insight
	if h.len() > 0 {
		prev = h.at(h.newest()).insights
	}
	if h.len() == len(h.buf) {
		h.first++
		i := 0
		for i < len(h.events) && h.events[i].seq < h.first {
			i++
		}
		h.events = h.events[i:]
	}
	seq := h.next
	*h.at(seq) = e
	h.next++
	for _, in := range e.insights {
		if in.Level == insight.Calm || hasInsight(prev, in.Key) || h.recentEvent(in.Key, seq) {
			continue
		}
		h.events = append(h.events, event{seq: seq, key: in.Key, level: in.Level, text: in.Text})
	}
}

func hasInsight(list []insight.Insight, key string) bool {
	for _, in := range list {
		if in.Key == key {
			return true
		}
	}
	return false
}

// recentEvent reports whether key already marked the timeline within the
// last eventQuiet samples, so a condition hovering at its threshold does
// not fill the timeline with markers.
func (h *history) recentEvent(key string, seq int64) bool {
	for i := len(h.events) - 1; i >= 0 && h.events[i].seq > seq-eventQuiet; i-- {
		if h.events[i].key == key {
			return true
		}
	}
	return false
}

// trim copies s keeping only the processes worth looking back at, plus
// the one pinned (the process whose details are open).
func (h *history) trim(s *metrics.Snapshot, pin int) *metrics.Snapshot {
	cp := *s
	keep := make(map[int]bool, 80)
	idx := make([]int, len(s.Processes))
	top := func(k int, val func(p *metrics.Process) float64) {
		for i := range idx {
			idx[i] = i
		}
		sort.Slice(idx, func(a, b int) bool { return val(&s.Processes[idx[a]]) > val(&s.Processes[idx[b]]) })
		for _, i := range idx[:min(k, len(idx))] {
			if val(&s.Processes[i]) > 0 {
				keep[i] = true
			}
		}
	}
	top(keepByCPU, func(p *metrics.Process) float64 { return p.CPU })
	top(keepByMem, func(p *metrics.Process) float64 { return float64(p.Memory) })
	top(keepByPower, func(p *metrics.Process) float64 { return p.PowerW })
	top(keepByDisk, func(p *metrics.Process) float64 { return p.DiskReadBps + p.DiskWriteBps })
	procs := make([]metrics.Process, 0, len(keep)+1)
	for i := range s.Processes {
		if keep[i] || (pin != 0 && s.Processes[i].PID == pin) {
			p := s.Processes[i]
			p.User, p.Name, p.Command, p.Path = h.intern(p.User), h.intern(p.Name), h.intern(p.Command), h.intern(p.Path)
			procs = append(procs, p)
		}
	}
	cp.Processes = procs
	return &cp
}

// intern returns a stored copy of s, so a command line seen in every
// sample is held once.
func (h *history) intern(s string) string {
	if v, ok := h.strs[s]; ok {
		return v
	}
	if len(h.strs) > 50_000 { // a fork bomb of unique names must not grow this forever
		h.strs = map[string]string{}
	}
	h.strs[s] = s
	return s
}

// ------------------------------------------------------------- model ---

// rewound reports whether the screen shows the past rather than now.
func (m Model) rewound() bool { return m.at >= 0 }

// showPast puts the screen at sample seq: the snapshot of that moment,
// what the What's happening card said then, and graphs that end there.
func (m *Model) showPast(seq int64) {
	h := m.past
	m.at = seq
	m.resetRings()
	for j := max(h.first, seq-historyLen+1); j <= seq; j++ {
		e := h.at(j)
		m.pushPoint(e.snap, e.watts)
	}
	e := h.at(seq)
	m.snap, m.insights, m.procWatts, m.energyJ, m.now = e.snap, e.insights, e.procWatts, e.energyJ, e.snap.Time
	m.table.rebuild(e.snap.Processes)
}

// goLive returns to the present, with every process again.
func (m *Model) goLive() {
	if m.past == nil || !m.rewound() {
		return
	}
	m.showPast(m.past.newest())
	m.at = -1
	if m.liveSnap != nil {
		m.snap = m.liveSnap
		m.table.rebuild(m.liveSnap.Processes)
	}
	m.setStatus("live", false)
}

// rewindReady says why rewind cannot be used yet, if it cannot.
func (m *Model) rewindReady() bool {
	switch {
	case m.past == nil:
		m.setStatus("rewind is off: start pulse with --rewind 30m to keep the recent past", true)
	case m.past.len() < 2:
		m.setStatus("nothing to rewind to yet", false)
	default:
		return true
	}
	return false
}

// step moves the screen d samples back (negative) or forward in time.
// Stepping forward past the newest sample returns to live.
func (m *Model) step(d int64) {
	if !m.rewindReady() {
		return
	}
	cur := m.at
	if cur < 0 {
		cur = m.past.newest()
		if d > 0 {
			return // already live
		}
	}
	t := cur + d
	if d > 0 && t >= m.past.newest() {
		m.goLive()
		return
	}
	if t < m.past.first {
		t = m.past.first
		m.setStatus("pulse remembers back to here ("+agoText(m.past.span())+")", false)
	}
	m.showPast(t)
}

// jump moves to the previous (dir < 0) or next event on the timeline.
func (m *Model) jump(dir int) {
	if !m.rewindReady() {
		return
	}
	cur := m.at
	if cur < 0 {
		if dir > 0 {
			return
		}
		cur = m.past.next // live: the newest event counts as earlier
	}
	evs := m.past.events
	var found *event
	if dir < 0 {
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].seq < cur {
				found = &evs[i]
				break
			}
		}
	} else {
		for i := range evs {
			if evs[i].seq > cur {
				found = &evs[i]
				break
			}
		}
	}
	if found == nil {
		if dir > 0 {
			m.goLive()
			m.setStatus("no later events: live", false)
		} else {
			m.setStatus("no earlier events", false)
		}
		return
	}
	m.showPast(found.seq)
	m.setStatus(found.text, false)
}

// agoText is a duration as people say it: "45s", "3m 12s", "1h 05m".
func agoText(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

// ---------------------------------------------------------- timeline ---

// timelineLayout places the footer's parts while rewound: when, the
// timeline bar, then hints or the status message.
type timelineLayout struct {
	when, right string
	barX, barW  int
}

func (m Model) timelineLayout() timelineLayout {
	var l timelineLayout
	e := m.past.at(m.at)
	ago := m.past.at(m.past.newest()).snap.Time.Sub(e.snap.Time)
	l.when = "  " + style.FG(style.C.Purple).Render("◀") + " " + style.S.Text.Render(e.snap.Time.Format("15:04:05")) +
		style.S.Muted.Render("  "+agoText(ago)+" ago")
	if m.status != "" && time.Now().Before(m.statusUntil) {
		c := style.C.Green
		if m.statusErr {
			c = style.C.Red
		}
		l.right = style.FG(c).Render(m.status)
	} else {
		l.right = strings.Join([]string{chrome.Hint("[ ]", "step"), chrome.Hint("{ }", "events"), chrome.Hint("esc", "live")}, "   ")
	}
	whenW := layout.Width(l.when)
	// The bar gets at least a third of the width; a long status is cut.
	rightW := min(layout.Width(l.right), max(0, m.w-whenW-4-max(12, m.w/3)))
	l.right = layout.Fit(l.right, rightW)
	l.barX = whenW + 2
	l.barW = max(0, m.w-l.barX-rightW-3)
	return l
}

// cellSeq maps a timeline cell to the sample it stands for, and back.
func (m Model) cellSeq(cell, barW int) int64 {
	n := m.past.newest() - m.past.first
	if barW <= 1 || n <= 0 {
		return m.past.newest()
	}
	return m.past.first + (int64(cell)*n+int64(barW-1)/2)/int64(barW-1)
}

func (m Model) seqCell(seq int64, barW int) int {
	n := m.past.newest() - m.past.first
	if barW <= 1 || n <= 0 {
		return barW - 1
	}
	return int((seq - m.past.first) * int64(barW-1) / n)
}

// viewTimeline is the footer while rewound: the moment shown, then a bar
// for the whole remembered span with the events marked (● ▲ ◆, as on the
// What's happening card) and the moment shown as ┃.
func (m Model) viewTimeline() string {
	l := m.timelineLayout()
	glyph := make([]string, l.barW)
	level := make([]insight.Level, l.barW)
	for i := range level {
		level[i] = -1
	}
	for _, ev := range m.past.events {
		c := m.seqCell(ev.seq, l.barW)
		if c >= 0 && c < l.barW && ev.level > level[c] {
			level[c] = ev.level
			glyph[c], _ = levelMark(ev.level)
		}
	}
	cur := m.seqCell(m.at, l.barW)
	var b strings.Builder
	for i := 0; i < l.barW; i++ {
		switch {
		case i == cur:
			b.WriteString(style.FG(style.C.Purple).Render("┃"))
		case level[i] >= 0:
			_, c := levelMark(level[i])
			b.WriteString(style.FG(c).Render(glyph[i]))
		case i < cur:
			b.WriteString(style.S.Subtle.Render("━"))
		default:
			b.WriteString(style.S.Faint.Render("─"))
		}
	}
	return layout.Fit(l.when+"  "+b.String()+"  "+l.right, m.w)
}

// timelineClick moves to the moment under a click on the timeline.
func (m *Model) timelineClick(x int) {
	l := m.timelineLayout()
	if c := x - l.barX; c >= 0 && c < l.barW {
		m.showPast(m.cellSeq(c, l.barW))
	}
}
