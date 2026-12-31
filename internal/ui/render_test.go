package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func newTestModel(t testing.TB, w, h int) Model {
	t.Helper()
	return newTestModelFrom(t, metricstest.New(), w, h)
}

func newTestModelFrom(t testing.TB, src metrics.Source, w, h int) Model {
	t.Helper()
	s, err := metrics.NewSampler(src)
	if err != nil {
		t.Fatal(err)
	}
	m := New(s, Options{Interval: 1e9, Version: "test", Rewind: 30 * time.Minute})
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for i := 0; i < 3; i++ {
		snap, err := s.Sample()
		if err != nil {
			t.Fatal(err)
		}
		tm, _ = tm.Update(snapMsg{snap: snap})
	}
	return tm.(Model)
}

func press(m Model, keys ...string) Model {
	var tm tea.Model = m
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		tm, _ = tm.Update(msg)
	}
	return tm.(Model)
}

func init() { frametest.DumpEnv = "PULSE_DUMP" } // make frames prints them

// inspected runs the inspection a detail view asks for, twice so thread
// rates exist, as the program would after a sample.
func inspected(m Model) Model {
	var tm tea.Model = m
	for i := 0; i < 2; i++ {
		if cmd := tm.(Model).inspectCmd(); cmd != nil {
			tm, _ = tm.Update(cmd())
		}
	}
	return tm.(Model)
}

func checkFrame(t *testing.T, name string, frame string, w, h int) {
	t.Helper()
	frametest.Check(t, name, frame, w, h)
}

func TestFramesFitTerminal(t *testing.T) {
	for _, cards := range style.CardStyles() {
		t.Run(cards, func(t *testing.T) {
			frametest.WithCards(t, cards)
			testFramesFitTerminal(t)
		})
	}
}

// A click on a process row selects that row, whatever the card style.
func TestRowClicks(t *testing.T) {
	for _, cards := range style.CardStyles() {
		frametest.WithCards(t, cards)
		for _, keys := range [][]string{nil, {"2"}, {"5"}} {
			m := press(newTestModel(t, 120, 40), keys...)
			top, rows := m.tableGeometry()
			if rows < 3 {
				t.Fatalf("%s %v: %d rows", cards, keys, rows)
			}
			lines := strings.Split(ansi.Strip(m.View()), "\n")
			next, _ := m.Update(tea.MouseMsg{X: 10, Y: top + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			got := next.(Model)
			sel := got.table.selected()
			if sel == nil || got.table.cursor != got.table.offset+2 {
				t.Fatalf("%s %v: a click on row 3 selected %d", cards, keys, got.table.cursor)
			}
			if pid := fmt.Sprint(sel.PID); !strings.Contains(lines[top+2], " "+pid+" ") {
				t.Errorf("%s %v: row 3 on screen is %q, but PID %s was selected", cards, keys, lines[top+2], pid)
			}
		}
	}
}

func testFramesFitTerminal(t *testing.T) {
	sizes := frametest.Sizes
	sources := map[string]func() metrics.Source{
		"mac":       func() metrics.Source { return metricstest.New() },
		"linux":     func() metrics.Source { return metricstest.NewLinux() },
		"container": func() metrics.Source { return metricstest.NewContainer() },
		"demo":      func() metrics.Source { return metricstest.NewDemo() },
	}
	for osName, mk := range sources {
		for _, sz := range sizes {
			w, h := sz[0], sz[1]
			m := newTestModelFrom(t, mk(), w, h)
			views := map[string]Model{
				"overview":    m,
				"processes":   press(m, "2"),
				"system":      press(m, "3"),
				"learn":       press(m, "4"),
				"help":        press(m, "?"),
				"detail":      press(m, "2", "down", "down", "enter"),
				"tree":        press(m, "2", "t"),
				"filter":      press(m, "2", "/", "p", "r", "o"),
				"filternone":  press(m, "2", "/", "z", "z", "z", "enter"),
				"confirm":     press(m, "x"),
				"memory":      press(m, "5"),
				"consumers":   press(m, "v"),
				"percpu":      press(m, "5", "v"),
				"percpuend":   press(m, "3", "v", "G"),
				"energy":      press(m, "6"),
				"disk":        press(m, "7"),
				"network":     press(m, "8"),
				"memdetail":   press(m, "5", "down", "enter"),
				"disktree":    press(m, "7", "t"),
				"explain":     press(m, "e"),
				"explainmem":  press(m, "5", "e"),
				"rewound":     press(m, "["),
				"rewoundproc": press(m, "2", "["),
			}
			opened := inspected(press(m, "2", "down", "enter"))
			views["threads"] = press(opened, "tab")
			views["memmap"] = press(opened, "tab", "tab")
			views["files"] = press(opened, "tab", "tab", "tab")
			views["memmapend"] = press(opened, "tab", "tab", "G")
			views["threadsreading"] = press(m, "2", "enter", "tab")
			for name, v := range views {
				checkFrame(t, fmt.Sprintf("%s/%s@%dx%d", osName, name, w, h), v.View(), w, h)
			}
		}
	}
}

func TestLinuxHidesUnsupportedColumns(t *testing.T) {
	m := newTestModelFrom(t, metricstest.NewLinux(), 220, 50)
	frame := press(m, "2").View()
	for _, col := range []string{" IPC", "POWER"} {
		if strings.Contains(frame, col) {
			t.Errorf("Linux process table should not show %q", col)
		}
	}
	if !strings.Contains(press(m, "1").View(), "Kernel") {
		t.Error("Linux memory panel should label wired memory as Kernel")
	}
}

func TestTooSmall(t *testing.T) {
	m := newTestModel(t, 40, 10)
	if !strings.Contains(m.View(), "too small") {
		t.Fatal("expected a 'too small' message")
	}
}

func TestSelectionFollowsPID(t *testing.T) {
	m := newTestModel(t, 120, 40)
	m = press(m, "down", "down", "down")
	pid := m.table.selected().PID
	m = press(m, "m") // re-sort by memory
	if got := m.table.selected().PID; got != pid {
		t.Fatalf("selection jumped from PID %d to %d after re-sort", pid, got)
	}
}

// Until a process is selected the table stays on the first row, whichever
// process that is; f, g and moving back up return to that.
func TestTableStaysAtTop(t *testing.T) {
	click := func(m Model, row int) Model {
		top, _ := m.tableGeometry()
		next, _ := m.Update(tea.MouseMsg{X: 10, Y: top + row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		return next.(Model)
	}
	// reverse turns the order around, so the first process becomes the last.
	atTop := func(name string, m Model) {
		t.Helper()
		pid := m.table.selPID
		m = press(m, "r")
		if m.table.cursor != 0 || m.table.offset != 0 || m.table.selPID == pid {
			t.Errorf("%s: cursor %d offset %d PID %d, want the new first row", name, m.table.cursor, m.table.offset, m.table.selPID)
		}
	}
	follows := func(name string, m Model) {
		t.Helper()
		pid := m.table.selPID
		if m = press(m, "r"); m.table.selPID != pid || m.table.cursor == 0 {
			t.Errorf("%s: PID %d at row %d, want to follow %d", name, m.table.selPID, m.table.cursor, pid)
		}
	}
	m := press(newTestModel(t, 120, 40), "2")
	atTop("start", m)
	atTop("up on the first row", press(m, "up"))
	atTop("f after selecting", press(m, "down", "down", "f"))
	atTop("g", press(m, "G", "g"))
	atTop("back up", press(m, "down", "up"))
	atTop("f after a click", press(click(m, 2), "f"))
	follows("down", press(m, "down"))
	follows("f on the first row", press(m, "f"))
	first := click(m, 0)
	if first.detailPID != 0 {
		t.Error("the first click on the first row opened it instead of selecting it")
	}
	follows("click on the first row", first)
	if click(first, 0).detailPID == 0 {
		t.Error("the second click did not open the process")
	}
}

func TestScrollKeepsCursorVisible(t *testing.T) {
	m := newTestModel(t, 120, 30)
	m = press(m, "2")
	for i := 0; i < 80; i++ {
		m = press(m, "down")
	}
	_, rows := m.tableGeometry()
	if m.table.cursor < m.table.offset || m.table.cursor >= m.table.offset+rows {
		t.Fatalf("cursor %d outside window [%d,%d)", m.table.cursor, m.table.offset, m.table.offset+rows)
	}
}

func TestCommandParts(t *testing.T) {
	cases := []struct {
		cmd, path, name, wantName, wantArgs string
	}{
		{"/usr/bin/node --watch x.js", "/usr/bin/node", "node", "node", "--watch x.js"},
		{"/opt/go/bin/go test ./...", "", "go", "go", "test ./..."},
		{"postgres: walwriter", "/opt/pg/bin/postgres", "postgres", "postgres: walwriter", ""},
		{"-zsh", "/bin/zsh", "zsh", "zsh", "-zsh"},
		{"[kworker/0:1]", "", "[kworker/0:1]", "[kworker/0:1]", ""},
	}
	for _, c := range cases {
		p := &metrics.Process{Command: c.cmd, Path: c.path, Name: c.name}
		if n, a := commandParts(p); n != c.wantName || a != c.wantArgs {
			t.Errorf("commandParts(%q) = %q, %q; want %q, %q", c.cmd, n, a, c.wantName, c.wantArgs)
		}
	}
}

// Resource tabs keep their own table: switching to one and back must not
// disturb the Overview/Processes sort or selection.
func TestResourceTabsKeepOwnTables(t *testing.T) {
	m := newTestModel(t, 160, 48)
	m = press(m, "2", "down", "down", "n") // select a row, sort by name
	pid, sortKey := m.table.selPID, m.table.sort
	m = press(m, "5")
	if m.table.sort != sortMem {
		t.Fatalf("memory tab sorts by %v, want memory", m.table.sort)
	}
	m = press(m, "6")
	if m.table.sort != sortPower {
		t.Fatalf("energy tab sorts by %v, want power", m.table.sort)
	}
	m = press(m, "7", "2")
	if m.table.sort != sortKey || m.table.selPID != pid {
		t.Fatalf("processes table changed: sort %v sel %d, want %v %d", m.table.sort, m.table.selPID, sortKey, pid)
	}
}

func TestLinuxEnergyFallsBackToCPUTime(t *testing.T) {
	m := newTestModelFrom(t, metricstest.NewLinux(), 160, 48)
	m = press(m, "6")
	if m.table.sort != sortTime {
		t.Fatalf("linux energy tab sorts by %v, want CPU time", m.table.sort)
	}
	if strings.Contains(m.View(), "POWER") {
		t.Fatal("linux energy tab shows a POWER column")
	}
}

// Every tab must stay clickable at every width, including the short labels.
func TestTabClicksMatchLabels(t *testing.T) {
	for _, w := range []int{70, 90, 120, 200} {
		m := newTestModel(t, w, 30)
		spans := m.header().Layout(w)
		for i, sp := range spans {
			if got, ok := m.tabAt(sp.X); !ok || int(got) != i {
				t.Errorf("w=%d: click on %q selects %d, want %d", w, sp.Label, got, i)
			}
		}
		last := spans[numTabs-1]
		if end := last.X + layout.Width(last.Label); end > w {
			t.Errorf("w=%d: tabs end at %d, past the edge", w, end)
		}
	}
}

func TestContainerLimitsShown(t *testing.T) {
	m := newTestModelFrom(t, metricstest.NewContainer(), 160, 48)
	l := m.snap.Limits
	if l == nil || l.MemUsed != 1600<<20 || l.CPULimit != 1.5 {
		t.Fatalf("limits: %+v", l)
	}
	for name, v := range map[string]Model{"overview": m, "system": press(m, "3"), "memory": press(m, "5")} {
		frame := ansi.Strip(v.View())
		for _, want := range map[string][]string{
			"overview": {"of 1.5 CPUs", "2.00 GiB limit", "throttled 30%"},
			"system":   {"cgroup v2", "2 of 8 cores"},
			"memory":   {"Limit"},
		}[name] {
			if !strings.Contains(frame, want) {
				t.Errorf("%s view lacks %q", name, want)
			}
		}
	}
}

func TestHardwarePowerShown(t *testing.T) {
	f := metricstest.NewLinux()
	f.PowerDomains, f.GPUName = []string{"Package", "DRAM"}, "AMD GPU"
	m := newTestModelFrom(t, f, 160, 48)
	energy := ansi.Strip(press(m, "6").View())
	for _, want := range []string{"whole package", "Package", "DRAM", "RAPL", "GPU busy 40%"} {
		if !strings.Contains(energy, want) {
			t.Errorf("energy view lacks %q", want)
		}
	}
	if strings.Contains(energy, "sudo") {
		t.Error("energy view asks for sudo although power is readable")
	}
	if !strings.Contains(ansi.Strip(m.View()), "gpu 40%") {
		t.Error("overview lacks GPU utilisation")
	}
	if !strings.Contains(ansi.Strip(press(m, "3").View()), "AMD GPU") {
		t.Error("system view lacks the GPU")
	}
	if !strings.Contains(ansi.Strip(press(newTestModelFrom(t, metricstest.NewLinux(), 160, 48), "6").View()), "sudo") {
		t.Error("linux without RAPL access should explain how to get it")
	}
}

// Every insight links a Learn topic that exists on its platform, and so
// does every tab.
func TestExplainTopicsExist(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		content := renderLearn(100, goos)
		for _, tp := range insight.Topics {
			if tp == insight.TopicLimits && goos == "darwin" {
				continue // container limits are read on Linux only
			}
			if title := topicTitle(tp, goos); learnLine(content, title) < 0 {
				t.Errorf("%s: insight topic %s -> %q is not in Learn", goos, tp, title)
			}
		}
		for tb, v := range tabTopic {
			if title := pick(v, goos); learnLine(content, title) < 0 {
				t.Errorf("%s: tab %s -> %q is not in Learn", goos, tabNames[tb], title)
			}
		}
	}
}

func TestExplainOpensTopicAndReturns(t *testing.T) {
	m := newTestModelFrom(t, metricstest.NewLinux(), 120, 40)
	m = press(m, "5", "e")
	if m.tab != tabLearn || m.learnBack != tabMemory {
		t.Fatalf("tab %v back %v", m.tab, m.learnBack)
	}
	top := strings.Split(m.learn.View(), "\n")[0]
	if !strings.Contains(ansi.Strip(top), "Memory categories: Apps, Kernel") {
		t.Fatalf("Learn opened at %q", ansi.Strip(top))
	}
	m = press(m, "esc")
	if m.tab != tabMemory {
		t.Fatalf("esc went to %v", m.tab)
	}
	// Opening Learn directly: esc stays.
	m = press(m, "4", "esc")
	if m.tab != tabLearn {
		t.Fatalf("esc left Learn opened directly: %v", m.tab)
	}
}

func TestRootUsage(t *testing.T) {
	v := metrics.FSUsage{Mount: "/", Total: 228 << 30, Used: 173 << 30}
	if got := ansi.Strip(rootUsage(v, 60)); got != "/  76%  173 GiB used of 228 GiB" {
		t.Errorf("roomy: %q", got)
	}
	if got := ansi.Strip(rootUsage(v, 20)); got != "/  76% of 228 GiB" {
		t.Errorf("narrow: %q", got)
	}
}

// A sorted column's title gains " ▼": it must fit the column, or it would
// be cut.
func TestSortArrowFits(t *testing.T) {
	for _, c := range allColumns {
		if c.sort == noSort || c.id == colCommand || c.id == colMemPct || c.id == colDiskWrite {
			continue
		}
		if need := len([]rune(c.title + " ▼")); need > c.w {
			t.Errorf("%s: %d cells wide, its sorted title needs %d", c.title, c.w, need)
		}
	}
}
