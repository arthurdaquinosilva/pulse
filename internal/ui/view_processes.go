package ui

import (
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

var fullColumns = []colID{colPID, colOwner, colState, colCPU, colCPUBar, colMem, colMemPct, colThreads,
	colIPC, colDiskRead, colDiskWrite, colPower, colTime, colCommand}

func (m Model) viewProcesses(w, h int) string {
	t := m.table
	inner := widget.CardInner(w)

	onOff := func(label string, on bool, onTxt, offTxt string) string {
		if on {
			return style.S.Muted.Render(label+" ") + style.FG(style.C.Green).Render(onTxt)
		}
		return style.S.Muted.Render(label+" ") + style.S.Subtle.Render(offTxt)
	}
	filter := style.S.Muted.Render("filter ") + style.S.Faint.Render("press /")
	if t.filter != "" {
		filter = style.S.Muted.Render("filter ") + style.FG(style.C.Yellow).Render(t.filter)
	}
	sep := "      "
	left := filter + sep + onOff("tree", t.tree, "on", "off") + sep + onOff("users", t.onlyMine, "mine", "all")

	right := ""
	if !m.info.IsRoot {
		if r := m.snap.Tasks.Restricted; r > 0 {
			right = style.S.Muted.Render(fmt.Sprintf("%d processes of other users show limited data · sudo shows all", r))
		} else if n := m.noIOCount(); n > 0 {
			right = style.S.Muted.Render(fmt.Sprintf("disk I/O of %d processes of other users is hidden · sudo shows all", n))
		}
	}
	toolbar := layout.Spread(left, right, inner)
	if layout.Width(left)+layout.Width(right)+2 > inner {
		toolbar = left
	}
	ts := m.snap.Tasks
	info := style.S.Subtle.Render(fmt.Sprint(ts.Processes)) + style.S.Muted.Render(" processes") + style.S.Faint.Render("  ·  ") +
		style.S.Subtle.Render(fmt.Sprint(ts.Threads)) + style.S.Muted.Render(" threads") + style.S.Faint.Render("  ·  ") +
		style.FG(style.C.Green).Render(fmt.Sprint(ts.Running)) + style.S.Muted.Render(" running")
	return m.renderTable("Processes", info, fullColumns, w, h, toolbar, false)
}

// -------------------------------------------------------------- detail ---

type kv struct{ k, v string }

func (m Model) viewDetail(w, h int) string {
	p := m.findProc(m.detailPID)
	if p == nil {
		body := []string{"", style.S.Muted.Render(fmt.Sprintf("Process %d has exited.", m.detailPID)), "", style.S.Muted.Render("Press esc to go back.")}
		return widget.Card("Process", "", body, w, h, true)
	}
	switch m.detailPage {
	case pageThreads:
		return m.viewThreads(p, w, h)
	case pageMemory:
		return m.viewMemoryMap(p, w, h)
	case pageFiles:
		return m.viewFiles(p, w, h)
	}
	inner := widget.CardInner(w)
	twoCol := inner >= 110
	colW := inner
	if twoCol {
		colW = (inner - 6) / 2
	}
	labelW := 13
	valW := colW - labelW

	section := func(title string, rows []kv) []string {
		out := []string{style.S.Title.Render(title)}
		for _, r := range rows {
			lines := strings.Split(r.v, "\n")
			for i, l := range lines {
				lab := ""
				if i == 0 {
					lab = r.k
				}
				out = append(out, style.S.Muted.Render(layout.Fit(lab, labelW))+layout.Fit(l, valW))
			}
		}
		return append(out, "")
	}
	wrap := func(s string) string {
		return style.S.Text.Render(strings.Join(format.Wrap(s, valW), "\n"))
	}
	na := style.S.Faint.Render("not available (another user's process; try sudo)")

	// ---- identity
	parent := fmt.Sprint(p.PPID)
	if pp := m.findProc(p.PPID); pp != nil {
		parent += style.S.Muted.Render(" · ") + pp.Name
	}
	var children []*metrics.Process
	for i := range m.snap.Processes {
		c := &m.snap.Processes[i]
		if c.PPID == p.PID && c.PID != p.PID {
			children = append(children, c)
		}
	}
	sortProcs(children, sortCPU, true)
	kids := len(children)
	state := style.FG(stateColor(byte(p.State))).Render(p.StateName())
	if !p.Restricted {
		state += style.S.Muted.Render(fmt.Sprintf(" · %s, %d running", plural(p.Threads, "thread"), p.Running))
	}
	ident := []kv{
		{"Command", wrap(p.Command)},
	}
	if p.Path != "" && p.Path != p.Command {
		ident = append(ident, kv{"Executable", wrap(p.Path)})
	}
	ident = append(ident,
		kv{"User", style.S.Text.Render(p.User) + style.S.Muted.Render(fmt.Sprintf(" (uid %d)", p.UID))},
		kv{"Parent", style.S.Text.Render(parent)},
		kv{"Children", style.S.Text.Render(fmt.Sprint(kids))},
		kv{"State", state},
		kv{"Started", style.S.Text.Render(p.Start.Format("Mon 02 Jan 15:04:05")) + style.S.Muted.Render(" · "+format.Ago(p.Start, m.now))},
	)
	if !p.Restricted {
		ident = append(ident, kv{"Scheduling", style.S.Text.Render(fmt.Sprintf("priority %d · nice %d", p.Priority, p.Nice))})
	}

	// ---- CPU
	var cpu []kv
	if p.Restricted {
		cpu = []kv{{"Usage", na}}
	} else {
		cpu = []kv{
			{"Usage", style.FG(cpuSeverity(p.CPU)).Bold(true).Render(format.Percent(p.CPU)) +
				style.S.Muted.Render("  user ") + style.FG(colUser).Render(format.Percent(p.UserCPU)) +
				style.S.Muted.Render(" · kernel ") + style.FG(colSystem).Render(format.Percent(p.SysCPU)) +
				style.S.Muted.Render("  (100% = one core)")},
			{"CPU time", style.S.Text.Render(format.CPUTime(p.CPUTime))},
			{"Ctx switches", style.S.Text.Render(format.Count(p.CSWPS)+"/s") + style.S.Muted.Render(" · "+format.Count(float64(p.CSW))+" total")},
		}
		if m.info.Caps.ProcSyscalls {
			cpu = append(cpu, kv{"System calls", style.S.Text.Render(format.Count(p.SyscallsPS)+"/s") + style.S.Muted.Render(" · "+format.Count(float64(p.Syscalls))+" total")})
		}
	}
	if p.Cycles > 0 {
		ipcNow := style.S.Faint.Render("idle")
		if p.IPC > 0 {
			ipcNow = style.FG(ipcColor(p.IPC)).Bold(true).Render(fmt.Sprintf("%.2f", p.IPC)) + style.S.Muted.Render(" now")
		}
		cpu = append(cpu,
			kv{"IPC", ipcNow + style.S.Muted.Render(" · ") + style.FG(ipcColor(p.LifetimeIPC)).Render(fmt.Sprintf("%.2f", p.LifetimeIPC)) + style.S.Muted.Render(" lifetime")},
			kv{"Retired", style.S.Text.Render(format.Count(float64(p.Instructions))) + style.S.Muted.Render(" instructions in ") +
				style.S.Text.Render(format.Count(float64(p.Cycles))) + style.S.Muted.Render(" cycles")},
		)
	}

	// ---- memory
	var mem []kv
	if p.Memory == 0 && p.RSS == 0 {
		mem = []kv{{"Footprint", na}}
		if !p.Restricted {
			mem = []kv{{"Memory", style.S.Muted.Render("none: kernel thread, no user address space")}}
		}
	} else {
		mem = []kv{
			{footprintLabel(m.info.OS), style.FG(memSeverity(p.Memory)).Bold(true).Render(format.Bytes(p.Memory)) +
				style.S.Muted.Render(fmt.Sprintf(" · %.2f%% of RAM", p.MemPct)+footprintNote(m.info.OS))},
		}
		if p.RSS > 0 {
			mem = append(mem,
				kv{"Resident", style.S.Text.Render(format.Bytes(p.RSS)) + style.S.Muted.Render(" pages currently in RAM")},
				kv{"Virtual", style.S.Text.Render(format.Bytes(p.VSize)) + style.S.Muted.Render(" address space reserved")},
				kv{"Page faults", style.S.Text.Render(format.Count(p.FaultsPS)+"/s") + style.S.Muted.Render(" · "+format.Count(float64(p.Faults))+" total · ") +
					style.S.Text.Render(format.Count(float64(p.Pageins))) + style.S.Muted.Render(" from disk")},
			)
		}
	}

	// ---- I/O and energy
	var io []kv
	if p.HasRusage {
		io = []kv{
			{"Disk read", style.FG(colRead).Render(format.Rate(p.DiskReadBps)) + style.S.Muted.Render(" · "+format.Bytes(p.DiskRead)+" total")},
			{"Disk write", style.FG(colWrite).Render(format.Rate(p.DiskWriteBps)) + style.S.Muted.Render(" · "+format.Bytes(p.DiskWritten)+" total")},
		}
		if m.info.Caps.ProcEnergy {
			io = append(io, kv{"Power", style.FG(powerColor(p.PowerW)).Bold(true).Render(fmt.Sprintf("%.2f W", p.PowerW)) + style.S.Muted.Render(" energy billed to this process")})
		}
	} else {
		io = []kv{{"Disk I/O", na}}
	}

	// ---- CPU history graph
	hist := m.detailHist.Last(colW)
	peak := 100.0
	for _, v := range hist {
		peak = max(peak, v)
	}
	scaled := make([]float64, len(hist))
	for i, v := range hist {
		scaled[i] = v / peak
	}
	graphBlock := []string{style.S.Title.Render("CPU history") + style.S.Muted.Render(fmt.Sprintf("   scale 0–%.0f%%", peak)), ""}
	graphBlock = append(graphBlock, widget.Graph(scaled, colW, 4, widget.Heat)...)
	graphBlock = append(graphBlock, "")

	leftCol := append(section("Identity", ident), section("Memory", mem)...)
	if len(children) > 0 {
		leftCol = append(leftCol, style.S.Title.Render("Children")+style.S.Muted.Render(fmt.Sprintf("  %d, busiest first", len(children))))
		room := widget.CardBody(h) - len(leftCol)
		if !twoCol {
			room = 8
		}
		for i, c := range children {
			if i >= room-1 && len(children) > room {
				leftCol = append(leftCol, style.S.Muted.Render(fmt.Sprintf("  … and %d more", len(children)-i)))
				break
			}
			cpuTxt := style.S.Faint.Render(layout.FitLeft(dash, 6))
			if !c.Restricted {
				cpuTxt = style.FG(cpuSeverity(c.CPU)).Render(layout.FitLeft(fmt.Sprintf("%.1f%%", c.CPU), 6))
			}
			leftCol = append(leftCol, "  "+style.S.Subtle.Render(layout.FitLeft(fmt.Sprint(c.PID), 6))+" "+cpuTxt+" "+
				style.FG(memSeverity(c.Memory)).Render(layout.FitLeft(format.BytesShort(c.Memory), 6))+"  "+style.S.Text.Render(c.Name))
		}
		leftCol = append(leftCol, "")
	}
	rightCol := append(graphBlock, section("CPU", cpu)...)
	rightCol = append(rightCol, section("I/O & energy", io)...)

	body := []string{m.pageTabs(), ""}
	if twoCol {
		n := max(len(leftCol), len(rightCol))
		for i := 0; i < n; i++ {
			l, r := "", ""
			if i < len(leftCol) {
				l = leftCol[i]
			}
			if i < len(rightCol) {
				r = rightCol[i]
			}
			body = append(body, layout.Fit(l, colW)+"      "+r)
		}
	} else {
		body = append(append(append(body, rightCol[:len(graphBlock)]...), leftCol...), rightCol[len(graphBlock):]...)
	}

	title := fmt.Sprintf("%s · PID %d", p.Name, p.PID)
	info := style.S.Muted.Render("updates every " + shortDur(m.interval))
	return widget.Card(title, info, body, w, h, true)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (m Model) noIOCount() int {
	n := 0
	for i := range m.snap.Processes {
		if !m.snap.Processes[i].HasRusage {
			n++
		}
	}
	return n
}

func footprintLabel(goos string) string {
	if goos == "linux" {
		return "Private"
	}
	return "Footprint"
}

func footprintNote(goos string) string {
	if goos == "linux" {
		return " · anonymous resident + swapped"
	}
	return ""
}
