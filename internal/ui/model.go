// Package ui implements pulse's terminal interface with Bubble Tea.
package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

type tab int

const (
	tabOverview tab = iota
	tabProcesses
	tabSystem
	tabLearn
	tabMemory
	tabEnergy
	tabDisk
	tabNetwork
	numTabs
)

var tabNames = [...]string{"Overview", "Processes", "System", "Learn", "Memory", "Energy", "Disk", "Network"}

// tabShort are the labels used when the full names do not fit the header.
var tabShort = [...]string{"Over", "Proc", "Sys", "Learn", "Mem", "Energy", "Disk", "Net"}

// Process tables. Overview and Processes share one table, so a selection
// carries between them; the resource tabs each keep their own, opened
// sorted by the resource they are about.
const noTable = -1

func tableGroup(t tab) int {
	switch t {
	case tabOverview, tabProcesses:
		return 0
	case tabMemory:
		return 1
	case tabEnergy:
		return 2
	case tabDisk:
		return 3
	}
	return noTable
}

var groupSort = map[int]sortKey{0: sortCPU, 1: sortMem, 2: sortPower, 3: sortDisk}

var intervals = []time.Duration{
	250 * time.Millisecond, 500 * time.Millisecond, time.Second,
	2 * time.Second, 3 * time.Second, 5 * time.Second, 10 * time.Second,
}

const historyLen = 600

// Options configure the UI.
type Options struct {
	Interval time.Duration
	Version  string
	Prefs    Prefs
	// Replay marks a feed that plays back a recording: time comes from the
	// snapshots, +/- change the playback speed, and signals are disabled
	// because the processes are not live.
	Replay bool
	Speed  float64 // initial replay speed; 0 means 1
	// Rewind is how much of the recent past to keep for [ and ]; 0 turns
	// rewind off.
	Rewind time.Duration
}

// Feed supplies snapshots: the live metrics.Sampler, or a recording being
// played back. Sample returns io.EOF when a recording ends.
type Feed interface {
	Info() metrics.SystemInfo
	Sample() (*metrics.Snapshot, error)
}

var speeds = []float64{0.25, 0.5, 1, 2, 4, 8, 16, 32, 64}

type killRequest struct {
	pid  int
	name string
	sig  syscall.Signal
}

// Model is the Bubble Tea model for the whole application.
type Model struct {
	feed     Feed
	replay   bool
	speed    float64 // replay speed, 1 = real time
	ended    bool    // the recording has no more snapshots
	info     metrics.SystemInfo
	snap     *metrics.Snapshot
	err      error
	version  string
	interval time.Duration
	paused   bool
	now      time.Time

	w, h int
	tab  tab

	consumers bool // the Overview shows each resource's top consumers
	perCPU    bool // the Memory tab shows each CPU's registers and caches
	perCPUOff int  // first CPU shown there

	showHelp   bool
	detailPID  int
	confirm    *killRequest
	filtering  bool
	filterIn   textinput.Model
	table      procTable         // the table of the current group
	tableGrp   int               // which group table holds
	tables     map[int]procTable // the other groups' tables, parked
	learn      viewport.Model
	learnWidth int

	status      string
	statusErr   bool
	statusUntil time.Time

	cpuHist, memHist *widget.Ring
	rxHist, txHist   *widget.Ring
	readHist, wrHist *widget.Ring
	clusterHist      []*widget.Ring
	detailHist       *widget.Ring
	detailHistPID    int

	pressHist *widget.Ring // memory pressure: 1 − available fraction
	swapHist  *widget.Ring // swap used, bytes
	powerHist *widget.Ring // hardware power if measured, else summed per-process power, watts
	energyJ   float64      // energy used since pulse started, same source as powerHist
	procWatts float64      // per-process power summed, this interval
	tempHist  *widget.Ring // hottest CPU sensor, °C

	diag     *insight.Diagnoser
	insights []insight.Insight // what the "What's happening" card says

	// The detail view's pages, and what pulse read inside the process.
	detailPage         detailPage
	pageCur            [numDetailPages]int
	insp               *metrics.Inspection
	inspectUnsupported bool

	past       *history          // the recent past, nil when rewind is off
	at         int64             // the sample shown while rewound; -1 when live
	liveSnap   *metrics.Snapshot // the newest snapshot, kept whole while rewound
	energyLive float64           // energy used since pulse started, counted while rewound too
	// learnBack is the tab e was pressed on, so esc in Learn returns to
	// it; -1 when Learn was opened directly.
	learnBack tab
}

// New builds the model. A live sampler must already be primed.
func New(s Feed, opts Options) Model {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Placeholder = "name, command, user or PID"
	ti.PromptStyle = style.S.Key
	ti.TextStyle = style.S.Text
	ti.PlaceholderStyle = style.S.Muted
	ti.CharLimit = 64

	info := s.Info()
	m := Model{
		feed:       s,
		replay:     opts.Replay,
		speed:      1,
		info:       info,
		version:    opts.Version,
		interval:   opts.Interval,
		now:        time.Now(),
		filterIn:   ti,
		table:      newProcTable(uint32(os.Getuid())),
		learn:      viewport.New(0, 0),
		cpuHist:    widget.NewRing(historyLen),
		memHist:    widget.NewRing(historyLen),
		rxHist:     widget.NewRing(historyLen),
		txHist:     widget.NewRing(historyLen),
		readHist:   widget.NewRing(historyLen),
		wrHist:     widget.NewRing(historyLen),
		detailHist: widget.NewRing(historyLen),
		tables:     map[int]procTable{},
		pressHist:  widget.NewRing(historyLen),
		swapHist:   widget.NewRing(historyLen),
		powerHist:  widget.NewRing(historyLen),
		tempHist:   widget.NewRing(historyLen),
		diag:       insight.NewDiagnoser(info),
		learnBack:  -1,
		past:       newHistory(opts.Rewind, opts.Interval),
		at:         -1,
	}
	for range info.Clusters {
		m.clusterHist = append(m.clusterHist, widget.NewRing(historyLen))
	}
	if opts.Speed > 0 {
		m.speed = opts.Speed
	}
	m.applyPrefs(opts.Prefs)
	return m
}

// ------------------------------------------------------------- messages ---

type tickMsg time.Time

type snapMsg struct {
	snap *metrics.Snapshot
	err  error
}

// inspectMsg carries what was read inside the process whose details are
// open.
type inspectMsg struct {
	pid int
	in  *metrics.Inspection
	err error
}

// inspector is a Feed that can look inside a process: the live sampler.
type inspector interface {
	Inspect(pid int) (*metrics.Inspection, error)
}

// inspectCmd reads inside the process whose details are open, when the
// screen shows it live.
func (m Model) inspectCmd() tea.Cmd {
	ins, ok := m.feed.(inspector)
	if !ok || m.detailPID == 0 || m.replay || m.rewound() {
		return nil
	}
	pid := m.detailPID
	return func() tea.Msg {
		in, err := ins.Inspect(pid)
		return inspectMsg{pid: pid, in: in, err: err}
	}
}

func (m Model) sampleCmd() tea.Cmd {
	s := m.feed
	return func() tea.Msg {
		snap, err := s.Sample()
		return snapMsg{snap, err}
	}
}

func (m Model) tickCmd() tea.Cmd {
	return tea.Tick(m.tickInterval(), func(t time.Time) tea.Msg { return tickMsg(t) })
}

// tickInterval is the wall time until the next snapshot: the refresh
// interval when live; when replaying, the recorded interval scaled by the
// playback speed.
func (m Model) tickInterval() time.Duration {
	if !m.replay {
		return m.interval
	}
	d := m.interval
	if m.snap != nil && m.snap.Interval > 0 {
		d = m.snap.Interval
	}
	return max(20*time.Millisecond, time.Duration(float64(d)/m.speed))
}

// Init starts the sampling loop. The sampler took its baseline at startup,
// so a short first interval gives a quick first frame.
func (m Model) Init() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// --------------------------------------------------------------- update ---

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm := next.(Model)
	// Keep the selected row inside the visible window. View has a value
	// receiver, so the scroll offset has to be settled here.
	nm.table.scroll(nm.tableRows())
	return nm, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.resizeLearn()
		return m, nil

	case tickMsg:
		m.now = time.Time(msg)
		if m.paused {
			return m, m.tickCmd()
		}
		return m, m.sampleCmd()

	case snapMsg:
		if m.replay && errors.Is(msg.err, io.EOF) {
			m.ended, m.paused = true, true
			m.setStatus("end of recording", false)
			return m, m.tickCmd()
		}
		if msg.err != nil {
			m.err = msg.err
			m.setStatus("sampling failed: "+msg.err.Error(), true)
		} else {
			m.err = nil
			m.apply(msg.snap)
		}
		return m, tea.Batch(m.tickCmd(), m.inspectCmd())

	case inspectMsg:
		if msg.pid == m.detailPID {
			if msg.in == nil && msg.err == nil {
				m.inspectUnsupported = true
			}
			if msg.err == nil {
				m.insp = msg.in
			}
		}
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// apply takes a new sample: it always goes into the rewind history, and
// onto the screen unless the screen shows the past.
func (m *Model) apply(s *metrics.Snapshot) {
	ins := m.diag.Update(s)
	procWatts := 0.0
	for i := range s.Processes {
		procWatts += s.Processes[i].PowerW
	}
	watts := procWatts
	if s.Power != nil {
		watts = s.Power.Total
	}
	m.energyLive += watts * s.Interval.Seconds()
	m.liveSnap = s
	if m.past != nil {
		m.past.add(entry{snap: m.past.trim(s, m.detailPID), insights: ins, watts: watts, procWatts: procWatts, energyJ: m.energyLive})
	}
	if m.rewound() {
		if m.at < m.past.first { // the moment shown has fallen out of the window
			m.showPast(m.past.first)
		}
		return
	}
	m.snap, m.now, m.insights, m.procWatts, m.energyJ = s, s.Time, ins, procWatts, m.energyLive
	m.pushPoint(s, watts)
	m.table.rebuild(s.Processes)
}

// resetRings empties every graph's history, before it is rebuilt from the
// rewind history.
func (m *Model) resetRings() {
	for _, r := range []**widget.Ring{&m.cpuHist, &m.memHist, &m.rxHist, &m.txHist, &m.readHist, &m.wrHist,
		&m.pressHist, &m.swapHist, &m.powerHist, &m.tempHist} {
		*r = widget.NewRing(historyLen)
	}
	for i := range m.clusterHist {
		m.clusterHist[i] = widget.NewRing(historyLen)
	}
	m.detailHist, m.detailHistPID = widget.NewRing(historyLen), m.detailPID
}

// pushPoint adds one sample to every graph's history. Live sampling and
// the rewind rebuild both go through here, so a rewound graph is the graph
// that was on screen then.
func (m *Model) pushPoint(s *metrics.Snapshot, watts float64) {
	m.cpuHist.Push(s.CPU.Total.Busy())
	m.memHist.Push(s.Memory.UsedFraction())
	m.rxHist.Push(s.Network.RxBps)
	m.txHist.Push(s.Network.TxBps)
	m.readHist.Push(s.Disk.ReadBps)
	m.wrHist.Push(s.Disk.WriteBps)
	if s.Memory.PressureAvailable >= 0 {
		m.pressHist.Push(1 - float64(s.Memory.PressureAvailable)/100)
	} else {
		m.pressHist.Push(s.Memory.UsedFraction())
	}
	m.swapHist.Push(float64(s.Memory.SwapUsed))
	m.powerHist.Push(watts)
	if t := s.Thermal; t != nil {
		if g, ok := t.Group(metrics.GroupCPU); ok {
			m.tempHist.Push(g.Max)
		}
	}
	for i, l := range s.CPU.Clusters {
		if i < len(m.clusterHist) {
			m.clusterHist[i].Push(l.Busy())
		}
	}
	if m.detailPID != 0 {
		if p := findIn(s, m.detailPID); p != nil {
			if m.detailHistPID != m.detailPID {
				m.detailHist = widget.NewRing(historyLen)
				m.detailHistPID = m.detailPID
			}
			m.detailHist.Push(p.CPU)
		}
	}
}

func (m Model) findProc(pid int) *metrics.Process { return findIn(m.snap, pid) }

func findIn(s *metrics.Snapshot, pid int) *metrics.Process {
	if s == nil {
		return nil
	}
	for i := range s.Processes {
		if s.Processes[i].PID == pid {
			return &s.Processes[i]
		}
	}
	return nil
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status = s
	m.statusErr = isErr
	m.statusUntil = time.Now().Add(4 * time.Second)
}

func (m *Model) rebuildTable() {
	if m.snap != nil {
		m.table.rebuild(m.snap.Processes)
	}
}

func (m *Model) resizeLearn() {
	w, h := widget.CardInner(m.w-2), widget.CardBody(m.h-chromeH())
	if w < 10 || h < 1 {
		return
	}
	m.learn.Width, m.learn.Height = w, h
	if w != m.learnWidth {
		m.learn.SetContent(renderLearn(w, m.info.OS))
		m.learnWidth = w
	}
}

func (m *Model) switchTab(t tab) {
	m.learnBack = -1
	m.tab = (t + numTabs) % numTabs
	m.showHelp = false
	m.detailPID = 0
	if g := tableGroup(m.tab); g != noTable && g != m.tableGrp {
		m.tables[m.tableGrp] = m.table
		if saved, ok := m.tables[g]; ok {
			m.table = saved
		} else {
			m.table = newProcTable(m.table.myUID)
			m.table.sort = groupSort[g]
			if g == tableGroup(tabEnergy) && !m.info.Caps.ProcEnergy {
				m.table.sort = sortTime // no per-process energy: rank by CPU time
			}
		}
		m.tableGrp = g
		m.rebuildTable()
	}
}

func (m *Model) changeInterval(dir int) {
	if m.replay {
		// In a replay, + plays faster (unlike live, where + means slower
		// refresh: a longer interval).
		idx := 0
		for i, s := range speeds {
			if s <= m.speed {
				idx = i
			}
		}
		m.speed = speeds[max(0, min(len(speeds)-1, idx+dir))]
		m.setStatus(fmt.Sprintf("playback speed ×%g", m.speed), false)
		return
	}
	idx := 0
	for i, d := range intervals {
		if d <= m.interval {
			idx = i
		}
	}
	idx = max(0, min(len(intervals)-1, idx+dir))
	m.interval = intervals[idx]
	m.setStatus("refresh interval: "+m.interval.String(), false)
}

func (m Model) tableVisible() bool {
	return tableGroup(m.tab) != noTable && !m.perCPUVisible() && !m.consumersVisible() && !m.showHelp && m.detailPID == 0
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		return m, tea.Quit
	}

	// Kill confirmation captures the next key.
	if m.confirm != nil {
		req := m.confirm
		m.confirm = nil
		if key == "y" || key == "Y" {
			m.sendSignal(req)
		} else {
			m.setStatus("cancelled", false)
		}
		return m, nil
	}

	// Filter input captures typing.
	if m.filtering {
		switch key {
		case "enter":
			m.filtering = false
			m.filterIn.Blur()
		case "esc":
			m.filtering = false
			m.filterIn.Blur()
			m.filterIn.SetValue("")
		case "up", "down":
			m.filtering = false
			m.filterIn.Blur()
			return m.update(msg)
		}
		var cmd tea.Cmd
		m.filterIn, cmd = m.filterIn.Update(msg)
		if m.table.filter != m.filterIn.Value() {
			m.table.filter = m.filterIn.Value()
			m.table.toTop()
			m.rebuildTable()
		}
		return m, cmd
	}

	switch key {
	case "q":
		if m.showHelp {
			m.showHelp = false
			return m, nil
		}
		return m, tea.Quit
	case "?", "h":
		m.showHelp = !m.showHelp
		return m, nil
	case "1", "2", "3", "4", "5", "6", "7", "8":
		m.switchTab(tab(key[0] - '1'))
		return m, nil
	case "tab", "right":
		if m.detailPID != 0 && !m.showHelp {
			m.detailPage = (m.detailPage + 1) % numDetailPages
			return m, nil
		}
		m.switchTab(m.tab + 1)
		return m, nil
	case "shift+tab", "left":
		if m.detailPID != 0 && !m.showHelp {
			m.detailPage = (m.detailPage + numDetailPages - 1) % numDetailPages
			return m, nil
		}
		m.switchTab(m.tab - 1)
		return m, nil
	case " ", "p":
		if key == "p" && m.tableVisible() {
			break // p sorts by PID in tables
		}
		if m.ended {
			m.setStatus("end of recording", false)
			return m, nil
		}
		m.paused = !m.paused
		if m.paused {
			m.setStatus("paused — press space to resume", false)
		} else {
			m.setStatus("resumed", false)
		}
		return m, nil
	case "+", "=":
		m.changeInterval(+1)
		return m, nil
	case "-", "_":
		m.changeInterval(-1)
		return m, nil
	case "e":
		if !m.showHelp && m.tab != tabLearn {
			m.explain()
			return m, nil
		}
	case "v":
		if !m.showHelp && m.detailPID == 0 && m.tab == tabOverview {
			m.consumers = !m.consumers
			return m, nil
		}
		if !m.showHelp && m.detailPID == 0 && (m.tab == tabMemory || m.tab == tabSystem) {
			m.perCPU = !m.perCPUVisible()
			m.perCPUOff = 0
			m.switchTab(tabMemory)
			return m, nil
		}
	case "[", "]":
		m.step(map[string]int64{"[": -1, "]": 1}[key])
		return m, nil
	case "{", "}":
		m.jump(map[string]int{"{": -1, "}": 1}[key])
		return m, nil
	case "esc":
		switch {
		case m.showHelp:
			m.showHelp = false
		case m.tab == tabLearn && m.learnBack >= 0:
			m.switchTab(m.learnBack)
		case m.detailPID != 0:
			m.detailPID = 0
		case m.consumersVisible() && !m.rewound():
			m.consumers = false
		case m.perCPUVisible() && !m.rewound():
			m.perCPU = false
		case m.table.filter != "" && m.tableVisible():
			m.filterIn.SetValue("")
			m.table.filter = ""
			m.rebuildTable()
		case m.rewound():
			m.goLive()
		}
		return m, nil
	}

	if m.showHelp {
		return m, nil
	}

	if m.detailPID != 0 {
		cur, n := &m.pageCur[m.detailPage], m.pageRows()
		page := max(1, m.h-chromeH()-12)
		switch key {
		case "enter", "backspace":
			m.detailPID = 0
		case "x", "X":
			if p := m.findProc(m.detailPID); p != nil {
				m.askKill(p, key == "X")
			}
		case "up", "k":
			*cur = max(0, *cur-1)
		case "down", "j":
			*cur = max(0, min(n-1, *cur+1))
		case "pgup", "ctrl+u", "ctrl+b":
			*cur = max(0, *cur-page)
		case "pgdown", "ctrl+d", "ctrl+f":
			*cur = max(0, min(n-1, *cur+page))
		case "home", "g":
			*cur = 0
		case "end", "G":
			*cur = max(0, n-1)
		}
		return m, nil
	}

	if m.tab == tabLearn {
		var cmd tea.Cmd
		switch key {
		case "g", "home":
			m.learn.GotoTop()
		case "G", "end":
			m.learn.GotoBottom()
		default:
			m.learn, cmd = m.learn.Update(msg)
		}
		return m, cmd
	}

	if m.perCPUVisible() {
		m.scrollPerCPU(key)
		return m, nil
	}

	if !m.tableVisible() {
		return m, nil
	}

	page := max(1, m.tableRows()-1)
	switch key {
	case "up", "k":
		m.table.move(-1)
	case "down", "j":
		m.table.move(1)
	case "pgup", "ctrl+u", "ctrl+b":
		m.table.move(-page)
	case "pgdown", "ctrl+d", "ctrl+f":
		m.table.move(page)
	case "home", "g":
		m.table.toTop()
	case "end", "G":
		m.table.moveTo(len(m.table.rows) - 1)
	case "f":
		if m.table.follow {
			m.table.toTop()
			m.setStatus("staying at the top", false)
		} else if p := m.table.selected(); p != nil {
			m.table.moveTo(m.table.cursor)
			m.setStatus("following "+p.Name, false)
		}
	case "enter":
		if p := m.table.selected(); p != nil {
			m.openDetail(p)
			return m, m.inspectCmd()
		}
	case "/":
		m.filtering = true
		m.filterIn.SetValue(m.table.filter)
		m.filterIn.CursorEnd()
		return m, m.filterIn.Focus()
	case "c":
		m.table.setSort(sortCPU)
		m.rebuildTable()
	case "m":
		m.table.setSort(sortMem)
		m.rebuildTable()
	case "p":
		m.table.setSort(sortPID)
		m.rebuildTable()
	case "n":
		m.table.setSort(sortName)
		m.rebuildTable()
	case "w":
		m.table.setSort(sortPower)
		m.rebuildTable()
	case "i":
		m.table.setSort(sortIPC)
		m.rebuildTable()
	case "d":
		m.table.setSort(sortDisk)
		m.rebuildTable()
	case "T":
		m.table.setSort(sortTime)
		m.rebuildTable()
	case ">", ".":
		m.table.setSort((m.table.sort + 1) % numSortKeys)
		m.rebuildTable()
	case "<", ",":
		m.table.setSort((m.table.sort + numSortKeys - 1) % numSortKeys)
		m.rebuildTable()
	case "r":
		m.table.desc = !m.table.desc
		m.rebuildTable()
	case "t":
		m.table.tree = !m.table.tree
		m.rebuildTable()
		m.setStatus(map[bool]string{true: "tree view on", false: "tree view off"}[m.table.tree], false)
	case "u":
		m.table.onlyMine = !m.table.onlyMine
		m.rebuildTable()
		m.setStatus(map[bool]string{true: "showing only your processes", false: "showing all users"}[m.table.onlyMine], false)
	case "x", "X":
		if p := m.table.selected(); p != nil {
			m.askKill(p, key == "X")
		}
	}
	return m, nil
}

// openDetail shows p's details. Its CPU graph starts from what the rewind
// history remembers of it, ending at the moment on screen.
func (m *Model) openDetail(p *metrics.Process) {
	if m.insp != nil && m.insp.PID != p.PID {
		m.insp = nil
	}
	m.pageCur = [numDetailPages]int{}
	m.detailPID = p.PID
	m.detailHist = widget.NewRing(historyLen)
	m.detailHistPID = p.PID
	if m.past != nil && m.past.len() > 0 {
		end := m.past.newest()
		if m.rewound() {
			end = m.at
		}
		for j := max(m.past.first, end-historyLen+1); j <= end; j++ {
			if q := findIn(m.past.at(j).snap, p.PID); q != nil {
				m.detailHist.Push(q.CPU)
			}
		}
		// Live, the newest entry is this sample; a process too quiet to be
		// kept in it still needs its current value.
		if m.rewound() || findIn(m.past.at(end).snap, p.PID) != nil {
			return
		}
	}
	m.detailHist.Push(p.CPU)
}

func (m *Model) askKill(p *metrics.Process, force bool) {
	if m.replay {
		m.setStatus("this is a recording: its processes are not running here", true)
		return
	}
	if m.rewound() {
		// The process may have exited since, and its PID gone to another.
		m.setStatus("this is the past: signals are off (esc returns to live)", true)
		return
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if p.PID <= 1 || p.PID == os.Getpid() {
		m.setStatus(fmt.Sprintf("refusing to signal PID %d", p.PID), true)
		return
	}
	m.confirm = &killRequest{pid: p.PID, name: p.Name, sig: sig}
}

func (m *Model) sendSignal(r *killRequest) {
	if err := syscall.Kill(r.pid, r.sig); err != nil {
		hint := ""
		if err == syscall.EPERM {
			hint = " (owned by another user — try sudo)"
		}
		m.setStatus(fmt.Sprintf("%s → %d failed: %v%s", sigName(r.sig), r.pid, err, hint), true)
		return
	}
	m.setStatus(fmt.Sprintf("sent %s to %d (%s)", sigName(r.sig), r.pid, r.name), false)
}

func sigName(s syscall.Signal) string {
	if s == syscall.SIGKILL {
		return "SIGKILL"
	}
	return "SIGTERM"
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		d := 3
		if msg.Button == tea.MouseButtonWheelUp {
			d = -3
		}
		if m.tab == tabLearn && !m.showHelp {
			if d < 0 {
				m.learn.ScrollUp(-d)
			} else {
				m.learn.ScrollDown(d)
			}
		} else if m.perCPUVisible() && !m.showHelp {
			m.perCPUOff = max(0, min(m.perCPUMax(), m.perCPUOff+d))
		} else if m.tableVisible() {
			m.table.move(d)
		}
	case tea.MouseButtonLeft:
		if m.rewound() && msg.Y == m.h-1 && m.confirm == nil && !m.filtering {
			m.timelineClick(msg.X)
			return m, nil
		}
		if msg.Y >= 2 && msg.Y <= 3 { // tab row or its underline
			if t, ok := m.tabAt(msg.X); ok {
				m.switchTab(t)
			}
			return m, nil
		}
		if m.tableVisible() {
			top, rows := m.tableGeometry()
			if i := msg.Y - top; i >= 0 && i < rows {
				idx := m.table.offset + i
				if idx < len(m.table.rows) {
					if m.table.follow && idx == m.table.cursor && m.table.selected() != nil {
						m.openDetail(m.table.selected()) // second click opens
						return m, m.inspectCmd()
					}
					m.table.moveTo(idx)
				}
			}
		}
	}
	return m, nil
}
