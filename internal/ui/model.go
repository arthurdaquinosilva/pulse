// Package ui implements pulse's terminal interface with Bubble Tea.
package ui

import (
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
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
}

type killRequest struct {
	pid  int
	name string
	sig  syscall.Signal
}

// Model is the Bubble Tea model for the whole application.
type Model struct {
	sampler  *metrics.Sampler
	info     metrics.SystemInfo
	snap     *metrics.Snapshot
	err      error
	version  string
	interval time.Duration
	paused   bool
	now      time.Time

	w, h int
	tab  tab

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

	cpuHist, memHist *ring
	rxHist, txHist   *ring
	readHist, wrHist *ring
	clusterHist      []*ring
	detailHist       *ring
	detailHistPID    int

	pressHist *ring   // memory pressure: 1 − available fraction
	swapHist  *ring   // swap used, bytes
	powerHist *ring   // summed per-process power, watts
	energyJ   float64 // energy summed over all processes since pulse started
}

// New builds the model. The sampler must already be primed.
func New(s *metrics.Sampler, opts Options) Model {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.Placeholder = "name, command, user or PID"
	ti.PromptStyle = sKey
	ti.TextStyle = sText
	ti.PlaceholderStyle = sMuted
	ti.CharLimit = 64

	info := s.Info()
	m := Model{
		sampler:    s,
		info:       info,
		version:    opts.Version,
		interval:   opts.Interval,
		now:        time.Now(),
		filterIn:   ti,
		table:      newProcTable(uint32(os.Getuid())),
		learn:      viewport.New(0, 0),
		cpuHist:    newRing(historyLen),
		memHist:    newRing(historyLen),
		rxHist:     newRing(historyLen),
		txHist:     newRing(historyLen),
		readHist:   newRing(historyLen),
		wrHist:     newRing(historyLen),
		detailHist: newRing(historyLen),
		tables:     map[int]procTable{},
		pressHist:  newRing(historyLen),
		swapHist:   newRing(historyLen),
		powerHist:  newRing(historyLen),
	}
	for range info.Clusters {
		m.clusterHist = append(m.clusterHist, newRing(historyLen))
	}
	return m
}

// ------------------------------------------------------------- messages ---

type tickMsg time.Time

type snapMsg struct {
	snap *metrics.Snapshot
	err  error
}

func (m Model) sampleCmd() tea.Cmd {
	s := m.sampler
	return func() tea.Msg {
		snap, err := s.Sample()
		return snapMsg{snap, err}
	}
}

func (m Model) tickCmd() tea.Cmd {
	return tea.Tick(m.interval, func(t time.Time) tea.Msg { return tickMsg(t) })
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
		if msg.err != nil {
			m.err = msg.err
			m.setStatus("sampling failed: "+msg.err.Error(), true)
		} else {
			m.err = nil
			m.apply(msg.snap)
		}
		return m, m.tickCmd()

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *Model) apply(s *metrics.Snapshot) {
	m.snap = s
	m.now = s.Time
	m.cpuHist.push(s.CPU.Total.Busy())
	m.memHist.push(s.Memory.UsedFraction())
	m.rxHist.push(s.Network.RxBps)
	m.txHist.push(s.Network.TxBps)
	m.readHist.push(s.Disk.ReadBps)
	m.wrHist.push(s.Disk.WriteBps)
	if s.Memory.PressureAvailable >= 0 {
		m.pressHist.push(1 - float64(s.Memory.PressureAvailable)/100)
	} else {
		m.pressHist.push(s.Memory.UsedFraction())
	}
	m.swapHist.push(float64(s.Memory.SwapUsed))
	watts := 0.0
	for i := range s.Processes {
		watts += s.Processes[i].PowerW
	}
	m.powerHist.push(watts)
	m.energyJ += watts * s.Interval.Seconds()
	for i, l := range s.CPU.Clusters {
		if i < len(m.clusterHist) {
			m.clusterHist[i].push(l.Busy())
		}
	}
	m.table.rebuild(s.Processes)
	if m.detailPID != 0 {
		if p := m.findProc(m.detailPID); p != nil {
			if m.detailHistPID != m.detailPID {
				m.detailHist = newRing(historyLen)
				m.detailHistPID = m.detailPID
			}
			m.detailHist.push(p.CPU)
		}
	}
}

func (m Model) findProc(pid int) *metrics.Process {
	if m.snap == nil {
		return nil
	}
	for i := range m.snap.Processes {
		if m.snap.Processes[i].PID == pid {
			return &m.snap.Processes[i]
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
	w, h := cardInner(m.w-2), cardBody(m.h-chromeH)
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
	return tableGroup(m.tab) != noTable && !m.showHelp && m.detailPID == 0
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
			m.table.cursor, m.table.selPID, m.table.offset = 0, 0, 0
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
		m.switchTab(m.tab + 1)
		return m, nil
	case "shift+tab", "left":
		m.switchTab(m.tab - 1)
		return m, nil
	case " ", "p":
		if key == "p" && m.tableVisible() {
			break // p sorts by PID in tables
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
	case "esc":
		switch {
		case m.showHelp:
			m.showHelp = false
		case m.detailPID != 0:
			m.detailPID = 0
		case m.table.filter != "":
			m.filterIn.SetValue("")
			m.table.filter = ""
			m.rebuildTable()
		}
		return m, nil
	}

	if m.showHelp {
		return m, nil
	}

	if m.detailPID != 0 {
		switch key {
		case "enter", "backspace":
			m.detailPID = 0
		case "x", "X":
			if p := m.findProc(m.detailPID); p != nil {
				m.askKill(p, key == "X")
			}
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
		m.table.moveTo(0)
	case "end", "G":
		m.table.moveTo(len(m.table.rows) - 1)
	case "enter":
		if p := m.table.selected(); p != nil {
			m.openDetail(p)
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

func (m *Model) openDetail(p *metrics.Process) {
	m.detailPID = p.PID
	m.detailHist = newRing(historyLen)
	m.detailHist.push(p.CPU)
	m.detailHistPID = p.PID
}

func (m *Model) askKill(p *metrics.Process, force bool) {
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
		} else if m.tableVisible() {
			m.table.move(d)
		}
	case tea.MouseButtonLeft:
		if msg.Y >= 1 && msg.Y <= 2 { // tab row or its underline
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
					if idx == m.table.cursor && m.table.selected() != nil {
						m.openDetail(m.table.selected()) // second click opens
					}
					m.table.moveTo(idx)
				}
			}
		}
	}
	return m, nil
}
