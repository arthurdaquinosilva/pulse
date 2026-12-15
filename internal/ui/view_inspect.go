package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// The process detail view has pages: the summary, then what pulse reads
// from inside the process only while its details are open.
type detailPage int

const (
	pageSummary detailPage = iota
	pageThreads
	pageMemory
	pageFiles
	numDetailPages
)

var detailPageNames = [numDetailPages]string{"Summary", "Threads", "Memory map", "Open files"}

// pageTabs is the row of page names at the top of every detail page.
func (m Model) pageTabs() string {
	var parts []string
	for i, name := range detailPageNames {
		label := name
		if in := m.insp; in != nil && in.PID == m.detailPID {
			switch detailPage(i) {
			case pageThreads:
				if len(in.Threads) > 0 {
					label += fmt.Sprintf(" %d", len(in.Threads))
				}
			case pageMemory:
				if in.Map != nil {
					label += " " + format.BytesShort(in.Map.Resident)
				}
			case pageFiles:
				if len(in.Files) > 0 {
					label += fmt.Sprintf(" %d", len(in.Files))
				}
			}
		}
		if detailPage(i) == m.detailPage {
			parts = append(parts, style.FG(style.C.Accent).Bold(true).Underline(true).Render(label))
		} else {
			parts = append(parts, style.S.Muted.Render(label))
		}
	}
	return strings.Join(parts, "   ") + style.S.Faint.Render("    tab ←/→")
}

// inspectNote says why a page has nothing to show, or "" when it has.
func (m Model) inspectNote(errText string) string {
	switch {
	case m.replay:
		return "Recordings keep each process's totals, not its threads, memory map or open files."
	case m.rewound():
		return "Threads, the memory map and open files are read live, and are not kept for rewind. Press esc to return to live."
	case m.insp == nil || m.insp.PID != m.detailPID:
		if m.inspectUnsupported {
			return "This platform does not let pulse look inside processes."
		}
		return "Reading…"
	case errText != "":
		return "Not available: " + errText + "."
	}
	return ""
}

func (m Model) detailCard(p *metrics.Process, body []string, w, h int) string {
	title := fmt.Sprintf("%s · PID %d", p.Name, p.PID)
	return widget.Card(title, style.S.Muted.Render("updates every "+shortDur(m.interval)), body, w, h, true)
}

// noteCard is a page with only a message.
func (m Model) noteCard(p *metrics.Process, note string, w, h int) string {
	body := []string{m.pageTabs(), ""}
	for _, l := range format.Wrap(note, widget.CardInner(w)) {
		body = append(body, style.S.Muted.Render(l))
	}
	return m.detailCard(p, body, w, h)
}

// ------------------------------------------------------------ threads ---

const (
	colTID = iota
	colTName
	colTState
	colTCPU
	colTTime
	colTWhere
	colTIPC
)

func (m Model) viewThreads(p *metrics.Process, w, h int) string {
	in := m.insp
	if note := m.inspectNote(errOf(in, func(in *metrics.Inspection) string { return in.ThreadsErr })); note != "" || len(in.Threads) == 0 {
		if note == "" {
			note = "No threads: the process may have just exited."
		}
		return m.noteCard(p, note, w, h)
	}
	running := 0
	for _, t := range in.Threads {
		if t.State == 'R' {
			running++
		}
	}
	summary := style.S.Text.Render(plural(len(in.Threads), "thread")) + style.S.Muted.Render(fmt.Sprintf(", %d running", running))
	if where := m.shareText(in.ClusterShare); where != "" {
		summary += style.S.Muted.Render("  ·  CPU time since start: ") + where
	}
	inner := widget.CardInner(w)
	above := []string{m.pageTabs(), "", layout.Fit(summary, inner), ""}

	hasShare := len(in.ClusterShare) > 0
	whereTitle := "LAST CPU"
	if hasShare {
		whereTitle = "WHERE IT RAN"
	}
	cols := []widget.Column{
		{ID: colTID, Title: "TID", Width: 8, Right: true},
		{ID: colTName, Title: "NAME", Width: 14, Flex: true},
		{ID: colTState, Title: "STATE", Width: 8, Prio: 3},
		{ID: colTCPU, Title: "CPU%", Width: 6, Right: true, Active: true},
		{ID: colTTime, Title: "TIME", Width: 9, Right: true, Prio: 2},
		{ID: colTWhere, Title: whereTitle, Width: 22, Prio: 1},
	}
	hasIPC := false
	for _, t := range in.Threads {
		hasIPC = hasIPC || t.IPC > 0
	}
	if hasIPC {
		cols = append(cols, widget.Column{ID: colTIPC, Title: "IPC", Width: 5, Right: true, Prio: 4})
	}
	t := widget.Table{
		Columns: cols,
		Rows:    len(in.Threads),
		Above:   above,
		Cursor:  widget.Cursor{Pos: m.pageCur[pageThreads]},
		Cell: func(i int, c widget.Column, sel bool) string {
			th := in.Threads[i]
			plain := func(s string, st lipgloss.Style) string {
				if sel {
					return s
				}
				return st.Render(s)
			}
			switch c.ID {
			case colTID:
				return plain(fmt.Sprint(th.ID), style.S.Subtle)
			case colTName:
				if th.Name == "" {
					return plain("(unnamed)", style.S.Faint)
				}
				return plain(th.Name, style.S.Text)
			case colTState:
				return plain(metrics.StateName(byte(th.State)), style.FG(stateColor(byte(th.State))))
			case colTCPU:
				return plain(fmt.Sprintf("%.1f", th.CPU), style.FG(cpuSeverity(th.CPU)))
			case colTTime:
				return plain(format.CPUTime(th.CPUTime), style.S.Subtle)
			case colTWhere:
				if hasShare {
					return m.shareBar(th.Share, c.Width, sel)
				}
				return plain(m.lastCPUText(th.LastCPU), style.S.Subtle)
			case colTIPC:
				if th.IPC == 0 {
					return plain(dash, style.S.Faint)
				}
				return plain(fmt.Sprintf("%.2f", th.IPC), style.FG(ipcColor(th.IPC)))
			}
			return ""
		},
	}
	return t.Render(fmt.Sprintf("%s · PID %d", p.Name, p.PID), "", w, h, true)
}

// clusterColor gives each core type a colour: the fastest purple, then
// blue, the efficiency cores green.
func (m Model) clusterColor(i int) lipgloss.Color {
	n := len(m.info.Clusters)
	switch {
	case i == n-1 && n > 1:
		return style.C.Green
	case i == 0 && n > 2:
		return style.C.Purple
	}
	return style.C.Blue
}

func (m Model) clusterName(i int) string {
	if i < len(m.info.Clusters) {
		return m.info.Clusters[i].Name
	}
	return fmt.Sprintf("type %d", i)
}

// shareText says how CPU time divides between core types:
// "● Performance 61%  ● Efficiency 39%".
func (m Model) shareText(share []float64) string {
	var parts []string
	for i, s := range share {
		if s < 0.005 {
			continue
		}
		parts = append(parts, style.FG(m.clusterColor(i)).Render("●")+" "+style.S.Muted.Render(m.clusterName(i))+" "+
			style.S.Text.Render(fmt.Sprintf("%.0f%%", 100*s)))
	}
	return strings.Join(parts, "  ")
}

// shareBar draws a thread's time by core type as one bar, the fastest
// cores on the left.
func (m Model) shareBar(share []float64, w int, sel bool) string {
	if len(share) == 0 {
		return dash
	}
	if sel {
		var b strings.Builder
		for i, s := range share {
			if s >= 0.005 {
				fmt.Fprintf(&b, "%s %.0f%%  ", clusterShort(m.info.Clusters, i), 100*s)
			}
		}
		return strings.TrimSpace(b.String())
	}
	segs := make([]widget.Segment, len(share))
	for i, s := range share {
		segs[i] = widget.Segment{Frac: s, Color: m.clusterColor(i)}
	}
	return widget.StackedBar(segs, w)
}

func clusterShort(cl []metrics.Cluster, i int) string {
	if i < len(cl) && cl[i].Short != "" {
		return cl[i].Short
	}
	return fmt.Sprint(i)
}

func (m Model) lastCPUText(cpu int) string {
	if cpu < 0 {
		return dash
	}
	s := fmt.Sprintf("cpu %d", cpu)
	if cpu < len(m.info.CPUCluster) {
		s += " · " + m.clusterName(m.info.CPUCluster[cpu])
	}
	return s
}

// --------------------------------------------------------- memory map ---

// What each kind of region is, for the legend.
var regionAbout = map[string]string{
	metrics.RegionProgram: "the program's own code and data",
	metrics.RegionLibrary: "shared libraries; their pages are shared with every process using them",
	metrics.RegionHeap:    "malloc: the objects the program creates",
	metrics.RegionStack:   "one per thread: local variables and return addresses",
	metrics.RegionFile:    "other files mapped into memory: caches, databases, fonts",
	metrics.RegionGraphic: "IOKit, GPU and window buffers",
	metrics.RegionShared:  "shared memory not backed by a file",
	metrics.RegionOther:   "anonymous memory of other kinds: runtimes, JIT, large allocations",
	metrics.RegionGuard:   "address space set aside, never touched: guard pages, room to grow",
}

func regionColor(kind string) lipgloss.Color {
	switch kind {
	case metrics.RegionProgram:
		return style.C.Blue
	case metrics.RegionLibrary:
		return style.C.Purple
	case metrics.RegionHeap:
		return style.C.Green
	case metrics.RegionStack:
		return style.C.Yellow
	case metrics.RegionFile:
		return style.C.Teal
	case metrics.RegionGraphic:
		return style.C.Orange
	case metrics.RegionShared:
		return style.C.Cyan
	}
	return style.C.Subtle
}

const (
	colRAddr = iota
	colRProt
	colRKind
	colRRes
	colRSize
	colRPath
)

func (m Model) viewMemoryMap(p *metrics.Process, w, h int) string {
	in := m.insp
	if note := m.inspectNote(errOf(in, func(in *metrics.Inspection) string { return in.RegionsErr })); note != "" || in.Map == nil {
		if note == "" {
			note = "No memory map."
		}
		return m.noteCard(p, note, w, h)
	}
	mm := in.Map
	inner := widget.CardInner(w)
	above := []string{m.pageTabs(), ""}
	head := style.S.Text.Bold(true).Render(format.Bytes(mm.Resident)) + style.S.Muted.Render(" resident in ") +
		style.S.Text.Render(format.Bytes(mm.Virtual)) + style.S.Muted.Render(fmt.Sprintf(" of address space, %s", plural(len(mm.Regions), "region")))
	above = append(above, layout.Fit(head, inner), "")
	var segs []widget.Segment
	for _, k := range mm.Kinds {
		if mm.Resident > 0 && k.Resident > 0 {
			segs = append(segs, widget.Segment{Frac: float64(k.Resident) / float64(mm.Resident), Color: regionColor(k.Kind)})
		}
	}
	above = append(above, widget.StackedBar(segs, inner), "")
	// The legend: one line per kind, with what it is when there is room.
	legendRows := len(mm.Kinds)
	if room := widget.CardBody(h) - len(above) - 1 - 6; room < legendRows {
		legendRows = max(0, room)
	}
	for _, k := range mm.Kinds[:legendRows] {
		line := style.FG(regionColor(k.Kind)).Render("●") + " " + style.S.Text.Render(layout.Fit(k.Kind, 13)) +
			style.S.Subtle.Render(layout.FitLeft(format.BytesShort(k.Resident), 7)) + style.S.Muted.Render(" resident") +
			style.S.Faint.Render(layout.FitLeft(format.BytesShort(k.Virtual), 8)+" reserved") +
			style.S.Faint.Render(layout.FitLeft(fmt.Sprint(k.Count), 6)+map[bool]string{true: " region   ", false: " regions  "}[k.Count == 1]) + style.S.Muted.Render(regionAbout[k.Kind])
		above = append(above, layout.Fit(line, inner))
	}
	above = append(above, "")

	t := widget.Table{
		Columns: []widget.Column{
			{ID: colRAddr, Title: "ADDRESS", Width: 25, Prio: 2},
			{ID: colRProt, Title: "PROT", Width: 4, Prio: 3},
			{ID: colRKind, Title: "KIND", Width: 12},
			{ID: colRRes, Title: "RESIDENT", Width: 8, Right: true, Active: true},
			{ID: colRSize, Title: "SIZE", Width: 8, Right: true, Prio: 1},
			{ID: colRPath, Title: "FILE", Width: 10, Flex: true},
		},
		Rows:   len(mm.Regions),
		Above:  above,
		Cursor: widget.Cursor{Pos: m.pageCur[pageMemory]},
		Cell: func(i int, c widget.Column, sel bool) string {
			r := mm.Regions[i]
			plain := func(s string, st lipgloss.Style) string {
				if sel {
					return s
				}
				return st.Render(s)
			}
			switch c.ID {
			case colRAddr:
				return plain(fmt.Sprintf("%012x–%012x", r.Start, r.Start+r.Size), style.S.Faint)
			case colRProt:
				return plain(r.Prot, style.S.Subtle)
			case colRKind:
				return plain(r.Kind, style.FG(regionColor(r.Kind)))
			case colRRes:
				if r.Resident == 0 {
					return plain(dash, style.S.Faint)
				}
				return plain(format.BytesShort(r.Resident), style.S.Text)
			case colRSize:
				return plain(format.BytesShort(r.Size), style.S.Subtle)
			case colRPath:
				return plain(r.Path, style.S.Muted)
			}
			return ""
		},
	}
	return t.Render(fmt.Sprintf("%s · PID %d", p.Name, p.PID), style.S.Muted.Render("largest resident first"), w, h, true)
}

// --------------------------------------------------------- open files ---

var fileKindNames = map[string][2]string{
	metrics.FileRegular: {"file", "files"}, metrics.FileDir: {"directory", "directories"},
	metrics.FileDevice: {"device", "devices"}, metrics.FilePipe: {"pipe", "pipes"},
	metrics.FileTCP: {"TCP socket", "TCP sockets"}, metrics.FileUDP: {"UDP socket", "UDP sockets"},
	metrics.FileUnix: {"unix socket", "unix sockets"}, metrics.FileSocket: {"other socket", "other sockets"},
	metrics.FileEvent: {"event queue", "event queues"}, metrics.FileShared: {"shared memory", "shared memory"},
	metrics.FileOther: {"other", "other"},
}

var fileKindOrder = []string{metrics.FileTCP, metrics.FileUDP, metrics.FileUnix, metrics.FileSocket, metrics.FileRegular,
	metrics.FileDir, metrics.FilePipe, metrics.FileDevice, metrics.FileEvent, metrics.FileShared, metrics.FileOther}

func fileColor(kind string) lipgloss.Color {
	switch kind {
	case metrics.FileTCP, metrics.FileUDP:
		return style.C.Cyan
	case metrics.FileUnix, metrics.FileSocket:
		return style.C.Teal
	case metrics.FileRegular:
		return style.C.Text
	case metrics.FileDir:
		return style.C.Blue
	case metrics.FilePipe:
		return style.C.Purple
	}
	return style.C.Subtle
}

// fileText describes what a descriptor is open on.
func fileText(f metrics.OpenFile) string {
	switch f.Kind {
	case metrics.FileTCP, metrics.FileUDP:
		local := f.Local
		if local == "" {
			local = "unbound"
		}
		s := local
		if f.Remote != "" {
			s += " → " + f.Remote
		}
		if f.State != "" {
			s += "  " + f.State
		}
		return s
	case metrics.FileUnix:
		if f.Path == "" {
			return "unnamed"
		}
	case metrics.FilePipe:
		if f.Path == "" {
			return "to another process, or to itself"
		}
	}
	return f.Path
}

const (
	colFFD = iota
	colFKind
	colFWhat
)

func (m Model) viewFiles(p *metrics.Process, w, h int) string {
	in := m.insp
	if note := m.inspectNote(errOf(in, func(in *metrics.Inspection) string { return in.FilesErr })); note != "" || in.Files == nil {
		if note == "" {
			note = "No open files."
		}
		return m.noteCard(p, note, w, h)
	}
	files := append([]metrics.OpenFile(nil), in.Files...)
	sort.SliceStable(files, func(i, j int) bool { return files[i].FD < files[j].FD })
	var parts []string
	for _, k := range fileKindOrder {
		if n := in.FileKinds[k]; n > 0 {
			name := fileKindNames[k][1]
			if n == 1 {
				name = fileKindNames[k][0]
			}
			parts = append(parts, style.S.Text.Render(fmt.Sprint(n))+" "+style.FG(fileColor(k)).Render(name))
		}
	}
	inner := widget.CardInner(w)
	summary := style.S.Text.Render(plural(len(files), "descriptor")) + style.S.Muted.Render(" open:  ") +
		strings.Join(parts, style.S.Faint.Render(" · "))
	above := []string{m.pageTabs(), "", layout.Fit(summary, inner), ""}
	t := widget.Table{
		Columns: []widget.Column{
			{ID: colFFD, Title: "FD", Width: 5, Right: true},
			{ID: colFKind, Title: "KIND", Width: 13},
			{ID: colFWhat, Title: "OPEN ON", Width: 20, Flex: true},
		},
		Rows:   len(files),
		Above:  above,
		Cursor: widget.Cursor{Pos: m.pageCur[pageFiles]},
		Cell: func(i int, c widget.Column, sel bool) string {
			f := files[i]
			plain := func(s string, st lipgloss.Style) string {
				if sel {
					return s
				}
				return st.Render(s)
			}
			switch c.ID {
			case colFFD:
				return plain(fmt.Sprint(f.FD), style.S.Subtle)
			case colFKind:
				return plain(fileKindNames[f.Kind][0], style.FG(fileColor(f.Kind)))
			case colFWhat:
				return plain(fileText(f), style.S.Text)
			}
			return ""
		},
	}
	return t.Render(fmt.Sprintf("%s · PID %d", p.Name, p.PID), "", w, h, true)
}

func errOf(in *metrics.Inspection, f func(*metrics.Inspection) string) string {
	if in == nil {
		return ""
	}
	return f(in)
}

// pageRows is how many rows a detail page has, for moving its cursor.
func (m Model) pageRows() int {
	in := m.insp
	if in == nil || in.PID != m.detailPID {
		return 0
	}
	switch m.detailPage {
	case pageThreads:
		return len(in.Threads)
	case pageMemory:
		if in.Map != nil {
			return len(in.Map.Regions)
		}
	case pageFiles:
		return len(in.Files)
	}
	return 0
}
