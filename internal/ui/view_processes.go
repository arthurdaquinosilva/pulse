package ui

import (
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/format"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

var fullColumns = []colID{colPID, colOwner, colState, colCPU, colCPUBar, colMem, colMemPct, colThreads,
	colIPC, colDiskRead, colDiskWrite, colPower, colTime, colCommand}

func (m Model) viewProcesses(w, h int) string {
	t := m.table
	inner := cardInner(w)

	onOff := func(label string, on bool, onTxt, offTxt string) string {
		if on {
			return sMuted.Render(label+" ") + fg(cGreen).Render(onTxt)
		}
		return sMuted.Render(label+" ") + sSubtle.Render(offTxt)
	}
	filter := sMuted.Render("filter ") + sFaint.Render("press /")
	if t.filter != "" {
		filter = sMuted.Render("filter ") + fg(cYellow).Render(t.filter)
	}
	sep := "      "
	left := filter + sep + onOff("tree", t.tree, "on", "off") + sep + onOff("users", t.onlyMine, "mine", "all")

	right := ""
	if !m.info.IsRoot {
		if r := m.snap.Tasks.Restricted; r > 0 {
			right = sMuted.Render(fmt.Sprintf("%d processes of other users show limited data · sudo shows all", r))
		} else if n := m.noIOCount(); n > 0 {
			right = sMuted.Render(fmt.Sprintf("disk I/O of %d processes of other users is hidden · sudo shows all", n))
		}
	}
	toolbar := spread(left, right, inner)
	if width(left)+width(right)+2 > inner {
		toolbar = left
	}
	ts := m.snap.Tasks
	info := sSubtle.Render(fmt.Sprint(ts.Processes)) + sMuted.Render(" processes") + sFaint.Render("  ·  ") +
		sSubtle.Render(fmt.Sprint(ts.Threads)) + sMuted.Render(" threads") + sFaint.Render("  ·  ") +
		fg(cGreen).Render(fmt.Sprint(ts.Running)) + sMuted.Render(" running")
	return m.renderTable("Processes", info, fullColumns, w, h, toolbar, false)
}

// -------------------------------------------------------------- detail ---

type kv struct{ k, v string }

func (m Model) viewDetail(w, h int) string {
	p := m.findProc(m.detailPID)
	if p == nil {
		body := []string{"", sMuted.Render(fmt.Sprintf("Process %d has exited.", m.detailPID)), "", sMuted.Render("Press esc to go back.")}
		return panel("Process", "", body, w, h, true)
	}
	inner := cardInner(w)
	twoCol := inner >= 110
	colW := inner
	if twoCol {
		colW = (inner - 6) / 2
	}
	labelW := 13
	valW := colW - labelW

	section := func(title string, rows []kv) []string {
		out := []string{sTitle.Render(title)}
		for _, r := range rows {
			lines := strings.Split(r.v, "\n")
			for i, l := range lines {
				lab := ""
				if i == 0 {
					lab = r.k
				}
				out = append(out, sMuted.Render(fit(lab, labelW))+fit(l, valW))
			}
		}
		return append(out, "")
	}
	wrap := func(s string) string {
		return sText.Render(strings.Join(format.Wrap(s, valW), "\n"))
	}
	na := sFaint.Render("not available (another user's process; try sudo)")

	// ---- identity
	parent := fmt.Sprint(p.PPID)
	if pp := m.findProc(p.PPID); pp != nil {
		parent += sMuted.Render(" · ") + pp.Name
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
	state := fg(stateColor(byte(p.State))).Render(p.StateName())
	if !p.Restricted {
		state += sMuted.Render(fmt.Sprintf(" · %s, %d running", plural(p.Threads, "thread"), p.Running))
	}
	ident := []kv{
		{"Command", wrap(p.Command)},
	}
	if p.Path != "" && p.Path != p.Command {
		ident = append(ident, kv{"Executable", wrap(p.Path)})
	}
	ident = append(ident,
		kv{"User", sText.Render(p.User) + sMuted.Render(fmt.Sprintf(" (uid %d)", p.UID))},
		kv{"Parent", sText.Render(parent)},
		kv{"Children", sText.Render(fmt.Sprint(kids))},
		kv{"State", state},
		kv{"Started", sText.Render(p.Start.Format("Mon 02 Jan 15:04:05")) + sMuted.Render(" · "+format.Ago(p.Start, m.now))},
	)
	if !p.Restricted {
		ident = append(ident, kv{"Scheduling", sText.Render(fmt.Sprintf("priority %d · nice %d", p.Priority, p.Nice))})
	}

	// ---- CPU
	var cpu []kv
	if p.Restricted {
		cpu = []kv{{"Usage", na}}
	} else {
		cpu = []kv{
			{"Usage", fg(cpuSeverity(p.CPU)).Bold(true).Render(format.Percent(p.CPU)) +
				sMuted.Render("  user ") + fg(colUser).Render(format.Percent(p.UserCPU)) +
				sMuted.Render(" · kernel ") + fg(colSystem).Render(format.Percent(p.SysCPU)) +
				sMuted.Render("  (100% = one core)")},
			{"CPU time", sText.Render(format.CPUTime(p.CPUTime))},
			{"Ctx switches", sText.Render(format.Count(p.CSWPS)+"/s") + sMuted.Render(" · "+format.Count(float64(p.CSW))+" total")},
		}
		if m.info.Caps.ProcSyscalls {
			cpu = append(cpu, kv{"System calls", sText.Render(format.Count(p.SyscallsPS)+"/s") + sMuted.Render(" · "+format.Count(float64(p.Syscalls))+" total")})
		}
	}
	if p.Cycles > 0 {
		ipcNow := sFaint.Render("idle")
		if p.IPC > 0 {
			ipcNow = fg(ipcColor(p.IPC)).Bold(true).Render(fmt.Sprintf("%.2f", p.IPC)) + sMuted.Render(" now")
		}
		cpu = append(cpu,
			kv{"IPC", ipcNow + sMuted.Render(" · ") + fg(ipcColor(p.LifetimeIPC)).Render(fmt.Sprintf("%.2f", p.LifetimeIPC)) + sMuted.Render(" lifetime")},
			kv{"Retired", sText.Render(format.Count(float64(p.Instructions))) + sMuted.Render(" instructions in ") +
				sText.Render(format.Count(float64(p.Cycles))) + sMuted.Render(" cycles")},
		)
	}

	// ---- memory
	var mem []kv
	if p.Memory == 0 && p.RSS == 0 {
		mem = []kv{{"Footprint", na}}
		if !p.Restricted {
			mem = []kv{{"Memory", sMuted.Render("none: kernel thread, no user address space")}}
		}
	} else {
		mem = []kv{
			{footprintLabel(m.info.OS), fg(memSeverity(p.Memory)).Bold(true).Render(format.Bytes(p.Memory)) +
				sMuted.Render(fmt.Sprintf(" · %.2f%% of RAM", p.MemPct)+footprintNote(m.info.OS))},
		}
		if p.RSS > 0 {
			mem = append(mem,
				kv{"Resident", sText.Render(format.Bytes(p.RSS)) + sMuted.Render(" pages currently in RAM")},
				kv{"Virtual", sText.Render(format.Bytes(p.VSize)) + sMuted.Render(" address space reserved")},
				kv{"Page faults", sText.Render(format.Count(p.FaultsPS)+"/s") + sMuted.Render(" · "+format.Count(float64(p.Faults))+" total · ") +
					sText.Render(format.Count(float64(p.Pageins))) + sMuted.Render(" from disk")},
			)
		}
	}

	// ---- I/O and energy
	var io []kv
	if p.HasRusage {
		io = []kv{
			{"Disk read", fg(colRead).Render(format.Rate(p.DiskReadBps)) + sMuted.Render(" · "+format.Bytes(p.DiskRead)+" total")},
			{"Disk write", fg(colWrite).Render(format.Rate(p.DiskWriteBps)) + sMuted.Render(" · "+format.Bytes(p.DiskWritten)+" total")},
		}
		if m.info.Caps.ProcEnergy {
			io = append(io, kv{"Power", fg(powerColor(p.PowerW)).Bold(true).Render(fmt.Sprintf("%.2f W", p.PowerW)) + sMuted.Render(" energy billed to this process")})
		}
	} else {
		io = []kv{{"Disk I/O", na}}
	}

	// ---- CPU history graph
	hist := m.detailHist.last(colW)
	peak := 100.0
	for _, v := range hist {
		peak = max(peak, v)
	}
	scaled := make([]float64, len(hist))
	for i, v := range hist {
		scaled[i] = v / peak
	}
	graphBlock := []string{sTitle.Render("CPU history") + sMuted.Render(fmt.Sprintf("   scale 0–%.0f%%", peak)), ""}
	graphBlock = append(graphBlock, graph(scaled, colW, 4, heat)...)
	graphBlock = append(graphBlock, "")

	leftCol := append(section("Identity", ident), section("Memory", mem)...)
	if len(children) > 0 {
		leftCol = append(leftCol, sTitle.Render("Children")+sMuted.Render(fmt.Sprintf("  %d, busiest first", len(children))))
		room := cardBody(h) - len(leftCol)
		if !twoCol {
			room = 8
		}
		for i, c := range children {
			if i >= room-1 && len(children) > room {
				leftCol = append(leftCol, sMuted.Render(fmt.Sprintf("  … and %d more", len(children)-i)))
				break
			}
			cpuTxt := sFaint.Render(fitLeft(dash, 6))
			if !c.Restricted {
				cpuTxt = fg(cpuSeverity(c.CPU)).Render(fitLeft(fmt.Sprintf("%.1f%%", c.CPU), 6))
			}
			leftCol = append(leftCol, "  "+sSubtle.Render(fitLeft(fmt.Sprint(c.PID), 6))+" "+cpuTxt+" "+
				fg(memSeverity(c.Memory)).Render(fitLeft(format.BytesShort(c.Memory), 6))+"  "+sText.Render(c.Name))
		}
		leftCol = append(leftCol, "")
	}
	rightCol := append(graphBlock, section("CPU", cpu)...)
	rightCol = append(rightCol, section("I/O & energy", io)...)

	var body []string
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
			body = append(body, fit(l, colW)+"      "+r)
		}
	} else {
		body = append(append(rightCol[:len(graphBlock):len(graphBlock)], leftCol...), rightCol[len(graphBlock):]...)
	}

	title := fmt.Sprintf("%s · PID %d", p.Name, p.PID)
	info := sMuted.Render("updates every " + shortDur(m.interval))
	return panel(title, info, body, w, h, true)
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
