package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// ------------------------------------------------------------- sorting ---

type sortKey int

const (
	sortCPU sortKey = iota
	sortMem
	sortPower
	sortIPC
	sortDisk
	sortThreads
	sortTime
	sortPID
	sortName
	sortUser
	numSortKeys
)

var sortNames = [...]string{"CPU", "Memory", "Power", "IPC", "Disk I/O", "Threads", "CPU time", "PID", "Name", "User"}

func (k sortKey) String() string { return sortNames[k] }

// defaultDesc reports whether a key naturally sorts largest-first.
func (k sortKey) defaultDesc() bool {
	return k != sortPID && k != sortName && k != sortUser
}

func lessBy(k sortKey, a, b *metrics.Process) (less, equal bool) {
	cmpF := func(x, y float64) (bool, bool) { return x < y, x == y }
	switch k {
	case sortCPU:
		return cmpF(a.CPU, b.CPU)
	case sortMem:
		return a.Memory < b.Memory, a.Memory == b.Memory
	case sortPower:
		return cmpF(a.PowerW, b.PowerW)
	case sortIPC:
		return cmpF(a.IPC, b.IPC)
	case sortDisk:
		return cmpF(a.DiskReadBps+a.DiskWriteBps, b.DiskReadBps+b.DiskWriteBps)
	case sortThreads:
		return a.Threads < b.Threads, a.Threads == b.Threads
	case sortTime:
		return a.CPUTime < b.CPUTime, a.CPUTime == b.CPUTime
	case sortPID:
		return a.PID < b.PID, a.PID == b.PID
	case sortName:
		x, y := strings.ToLower(a.Name), strings.ToLower(b.Name)
		return x < y, x == y
	case sortUser:
		return a.User < b.User, a.User == b.User
	}
	return false, true
}

// sortProcs orders ps in place. Ties are broken by PID so rows never jitter
// between refreshes.
func sortProcs(ps []*metrics.Process, k sortKey, desc bool) {
	sort.SliceStable(ps, func(i, j int) bool {
		less, eq := lessBy(k, ps[i], ps[j])
		if eq {
			return ps[i].PID < ps[j].PID
		}
		if desc {
			return !less
		}
		return less
	})
}

// ---------------------------------------------------------- table state ---

type tableRow struct {
	p      *metrics.Process
	prefix string // tree drawing characters
}

type procTable struct {
	rows     []tableRow
	cursor   int
	selPID   int
	offset   int
	sort     sortKey
	desc     bool
	tree     bool
	filter   string
	onlyMine bool
	myUID    uint32
}

func newProcTable(uid uint32) procTable {
	return procTable{sort: sortCPU, desc: true, myUID: uid}
}

func (t *procTable) setSort(k sortKey) {
	if t.sort == k {
		t.desc = !t.desc
		return
	}
	t.sort = k
	t.desc = k.defaultDesc()
}

func matches(p *metrics.Process, f string) bool {
	if f == "" {
		return true
	}
	f = strings.ToLower(f)
	return strings.Contains(strings.ToLower(p.Name), f) ||
		strings.Contains(strings.ToLower(p.Command), f) ||
		strings.Contains(strings.ToLower(p.User), f) ||
		strings.HasPrefix(strconv.Itoa(p.PID), f)
}

// rebuild recomputes visible rows from a fresh process list, keeping the
// cursor on the same PID when it still exists (as htop does).
func (t *procTable) rebuild(procs []metrics.Process) {
	list := make([]*metrics.Process, 0, len(procs))
	for i := range procs {
		p := &procs[i]
		if t.onlyMine && p.UID != t.myUID {
			continue
		}
		if !matches(p, t.filter) {
			continue
		}
		list = append(list, p)
	}

	if t.tree {
		t.rows = buildTree(list, t.sort, t.desc)
	} else {
		sortProcs(list, t.sort, t.desc)
		t.rows = make([]tableRow, len(list))
		for i, p := range list {
			t.rows[i] = tableRow{p: p}
		}
	}

	if t.selPID != 0 {
		for i, r := range t.rows {
			if r.p.PID == t.selPID {
				t.cursor = i
				return
			}
		}
	}
	t.clampCursor()
}

// buildTree arranges processes by parent, siblings ordered by the sort key.
func buildTree(list []*metrics.Process, k sortKey, desc bool) []tableRow {
	present := make(map[int]bool, len(list))
	for _, p := range list {
		present[p.PID] = true
	}
	children := map[int][]*metrics.Process{}
	var roots []*metrics.Process
	for _, p := range list {
		if p.PPID == p.PID || !present[p.PPID] {
			roots = append(roots, p)
			continue
		}
		children[p.PPID] = append(children[p.PPID], p)
	}
	sortProcs(roots, k, desc)

	rows := make([]tableRow, 0, len(list))
	visited := make(map[*metrics.Process]bool, len(list))
	var walk func(p *metrics.Process, indent string, last, root bool)
	walk = func(p *metrics.Process, indent string, last, root bool) {
		if visited[p] {
			return
		}
		visited[p] = true
		prefix := ""
		next := indent
		if !root {
			if last {
				prefix = indent + "└─ "
				next = indent + "   "
			} else {
				prefix = indent + "├─ "
				next = indent + "│  "
			}
		}
		rows = append(rows, tableRow{p: p, prefix: prefix})
		kids := children[p.PID]
		sortProcs(kids, k, desc)
		for i, c := range kids {
			walk(c, next, i == len(kids)-1, false)
		}
	}
	for _, r := range roots {
		walk(r, "", true, true)
	}
	// Processes whose parent links form a loop have no root above them.
	// The kernel never builds one, but a snapshot taken while PIDs are
	// being recycled can; show those processes at the top level rather
	// than drop them.
	if len(rows) < len(list) {
		var orphans []*metrics.Process
		for _, p := range list {
			if !visited[p] {
				orphans = append(orphans, p)
			}
		}
		sortProcs(orphans, k, desc)
		for _, p := range orphans {
			walk(p, "", true, true)
		}
	}
	return rows
}

func (t *procTable) clampCursor() {
	if t.cursor >= len(t.rows) {
		t.cursor = len(t.rows) - 1
	}
	if t.cursor < 0 {
		t.cursor = 0
	}
	if len(t.rows) > 0 {
		t.selPID = t.rows[t.cursor].p.PID
	} else {
		t.selPID = 0
	}
}

func (t *procTable) move(delta int) {
	t.cursor += delta
	t.clampCursor()
}

func (t *procTable) moveTo(i int) {
	t.cursor = i
	t.clampCursor()
}

func (t *procTable) selected() *metrics.Process {
	if t.cursor >= 0 && t.cursor < len(t.rows) {
		return t.rows[t.cursor].p
	}
	return nil
}

// scroll adjusts the viewport so the cursor is visible in h rows.
func (t *procTable) scroll(h int) {
	if h <= 0 {
		return
	}
	if t.cursor < t.offset {
		t.offset = t.cursor
	}
	if t.cursor >= t.offset+h {
		t.offset = t.cursor - h + 1
	}
	if max := len(t.rows) - h; t.offset > max {
		t.offset = max
	}
	if t.offset < 0 {
		t.offset = 0
	}
}

// ------------------------------------------------------------- columns ---

type colID int

const (
	colPID colID = iota
	colOwner
	colState
	colCPU
	colCPUBar
	colMem
	colMemPct
	colThreads
	colIPC
	colDiskRead
	colDiskWrite
	colPower
	colTime
	colCommand
	// Columns used by the resource tabs.
	colMemBar
	colRSS
	colFaults
	colDiskBar
	colDiskReadTotal
	colDiskWriteTotal
	colPowerBar
)

// rowScale holds the largest value of each barred quantity among the rows,
// so bars compare processes with each other.
type rowScale struct{ mem, power, disk float64 }

func scaleOf(rows []tableRow) rowScale {
	var sc rowScale
	for _, r := range rows {
		sc.mem = max(sc.mem, float64(r.p.Memory))
		sc.power = max(sc.power, r.p.PowerW)
		sc.disk = max(sc.disk, r.p.DiskReadBps+r.p.DiskWriteBps)
	}
	return sc
}

func frac(v, of float64) float64 {
	if of <= 0 {
		return 0
	}
	return v / of
}

type column struct {
	id    colID
	title string
	w     int
	right bool
	prio  int // lower survives longer when space is short
	sort  sortKey
}

const noSort sortKey = -1

var allColumns = []column{
	{colPID, "PID", 7, true, 0, sortPID}, // Linux PIDs reach 4194304
	{colOwner, "USER", 10, false, 3, sortUser},
	{colState, "S", 1, false, 4, noSort},
	{colCPU, "CPU%", 6, true, 0, sortCPU},
	{colCPUBar, "", 10, false, 7, noSort},
	{colMem, "MEM", 6, true, 0, sortMem},
	{colMemBar, "", 10, false, 7, noSort},
	{colMemPct, "MEM%", 5, true, 8, sortMem},
	{colRSS, "RESIDENT", 8, true, 5, noSort},
	{colFaults, "FAULTS/s", 8, true, 6, noSort},
	{colThreads, "THR", 4, true, 5, sortThreads},
	{colIPC, "IPC", 4, true, 4, sortIPC},
	{colDiskRead, "READ/s", 7, true, 6, sortDisk},
	{colDiskWrite, "WRITE/s", 7, true, 6, sortDisk},
	{colDiskBar, "", 10, false, 7, noSort},
	{colDiskReadTotal, "READ", 7, true, 5, noSort},
	{colDiskWriteTotal, "WRITTEN", 7, true, 5, noSort},
	{colPower, "POWER", 6, true, 3, sortPower},
	{colPowerBar, "", 10, false, 7, noSort},
	{colTime, "TIME+", 9, true, 5, sortTime},
	{colCommand, "COMMAND", 0, false, 0, sortName},
}

var compactColumns = []colID{colPID, colOwner, colCPU, colCPUBar, colMem, colPower, colCommand}

// colGap is the whitespace between table columns.
const colGap = 2

const minCommandWidth = 24

// fitColumns drops low-priority columns until everything fits in w, then
// gives the remainder to COMMAND.
func fitColumns(ids []colID, w int) []column {
	var cols []column
	for _, id := range ids {
		for _, c := range allColumns {
			if c.id == id {
				cols = append(cols, c)
			}
		}
	}
	need := func(cs []column) int {
		n := 0
		for _, c := range cs {
			if c.id == colCommand {
				n += minCommandWidth
			} else {
				n += c.w + colGap
			}
		}
		return n
	}
	for need(cols) > w {
		worst := -1
		for i, c := range cols {
			if c.id == colCommand {
				continue
			}
			if worst < 0 || c.prio > cols[worst].prio || (c.prio == cols[worst].prio && i > worst) {
				worst = i
			}
		}
		if worst < 0 || cols[worst].prio == 0 {
			break
		}
		cols = append(cols[:worst], cols[worst+1:]...)
	}
	used := 0
	for _, c := range cols {
		if c.id != colCommand {
			used += c.w + colGap
		}
	}
	for i := range cols {
		if cols[i].id == colCommand {
			cols[i].w = max(w-used, 8)
		}
	}
	return cols
}

// ------------------------------------------------------------ rendering ---

func renderTableHeader(cols []column, t *procTable) string {
	var b strings.Builder
	for i, c := range cols {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", colGap))
		}
		title := c.title
		active := c.sort == t.sort && c.sort != noSort &&
			!(c.id == colMemPct) && !(c.id == colDiskWrite)
		if active {
			arrow := "▲"
			if t.desc {
				arrow = "▼"
			}
			title += arrow
		}
		var cell string
		if c.right {
			cell = layout.FitLeft(title, c.w)
		} else {
			cell = layout.Fit(title, c.w)
		}
		if active {
			b.WriteString(style.FG(style.C.Accent).Render(cell))
		} else {
			b.WriteString(style.S.Muted.Render(cell))
		}
	}
	return b.String()
}

func renderRow(r tableRow, cols []column, selected bool, rowW int, compact bool, sc rowScale) string {
	gap := strings.Repeat(" ", colGap)
	if selected {
		var b strings.Builder
		for i, c := range cols {
			if i > 0 {
				b.WriteString(gap)
			}
			txt, _ := cellText(r, c)
			switch c.id {
			case colCPUBar:
				txt = plainBar(r.p.CPU/100, c.w)
			case colMemBar:
				txt = plainBar(frac(float64(r.p.Memory), sc.mem), c.w)
			case colPowerBar:
				txt = plainBar(frac(r.p.PowerW, sc.power), c.w)
			case colDiskBar:
				txt = plainBar(frac(r.p.DiskReadBps+r.p.DiskWriteBps, sc.disk), c.w)
			case colCommand:
				name, args := commandParts(r.p)
				txt = r.prefix + name
				if !compact && args != "" {
					txt += "  " + args
				}
			}
			if c.right {
				b.WriteString(layout.FitLeft(txt, c.w))
			} else {
				b.WriteString(layout.Fit(txt, c.w))
			}
		}
		return style.Selected().
			Render(layout.Fit(b.String(), rowW))
	}

	var b strings.Builder
	for i, c := range cols {
		if i > 0 {
			b.WriteString(gap)
		}
		switch c.id {
		case colCPUBar:
			if r.p.Restricted {
				b.WriteString(strings.Repeat(" ", c.w))
			} else {
				b.WriteString(widget.Bar(r.p.CPU/100, c.w, cpuBarColor(r.p.CPU)))
			}
		case colMemBar:
			b.WriteString(widget.Bar(frac(float64(r.p.Memory), sc.mem), c.w, colMemApp))
		case colPowerBar:
			b.WriteString(widget.Bar(frac(r.p.PowerW, sc.power), c.w, style.C.Yellow))
		case colDiskBar:
			b.WriteString(diskBar(r.p, sc.disk, c.w))
		case colCommand:
			b.WriteString(layout.Fit(styledCommand(r, compact), c.w))
		default:
			txt, col := cellText(r, c)
			if c.right {
				txt = layout.FitLeft(txt, c.w)
			} else {
				txt = layout.Fit(txt, c.w)
			}
			b.WriteString(style.FG(col).Render(txt))
		}
	}
	return b.String()
}

// diskBar shows a process's share of the busiest process's disk traffic,
// split into reads (teal) and writes (orange).
func diskBar(p *metrics.Process, of float64, w int) string {
	if of <= 0 || !p.HasRusage {
		return style.S.Faint.Render(strings.Repeat(style.BarFull, w))
	}
	return widget.StackedBar([]widget.Segment{{Frac: p.DiskReadBps / of, Color: colRead}, {Frac: p.DiskWriteBps / of, Color: colWrite}}, w)
}

// cpuBarColor keeps bars calm (accent) until a process uses most of a core.
func cpuBarColor(pct float64) lipgloss.Color {
	switch {
	case pct >= 90:
		return style.C.Orange
	case pct >= 40:
		return style.C.Yellow
	}
	return style.C.Accent
}

func plainBar(frac float64, w int) string {
	n := int(widget.Clamp(frac, 0, 1)*float64(w) + 0.5)
	return strings.Repeat(style.BarFull, n) + strings.Repeat(" ", w-n)
}

const dash = "—"

func cellText(r tableRow, c column) (string, lipgloss.Color) {
	p := r.p
	switch c.id {
	case colPID:
		return strconv.Itoa(p.PID), style.C.Muted
	case colOwner:
		return format.Truncate(p.User, c.w), style.C.Muted
	case colState:
		return string(rune(p.State)), stateColor(byte(p.State))
	case colCPU:
		if p.Restricted {
			return dash, style.C.Faint
		}
		return fmt.Sprintf("%.1f", p.CPU), cpuSeverity(p.CPU)
	case colMem:
		if p.Memory == 0 {
			return dash, style.C.Faint
		}
		return format.BytesShort(p.Memory), memSeverity(p.Memory)
	case colMemPct:
		if p.Memory == 0 {
			return dash, style.C.Faint
		}
		return fmt.Sprintf("%.1f", p.MemPct), memSeverity(p.Memory)
	case colThreads:
		if p.Threads == 0 {
			return dash, style.C.Faint
		}
		return strconv.Itoa(p.Threads), style.C.Muted
	case colIPC:
		if p.IPC <= 0 {
			return "", style.C.Faint
		}
		return fmt.Sprintf("%.2f", p.IPC), ipcColor(p.IPC)
	case colDiskRead:
		return ioCell(p.DiskReadBps, p.HasRusage)
	case colDiskWrite:
		return ioCell(p.DiskWriteBps, p.HasRusage)
	case colPower:
		if !p.HasRusage {
			return dash, style.C.Faint
		}
		if p.PowerW < 0.005 {
			return "·", style.C.Faint
		}
		return fmt.Sprintf("%.2fW", p.PowerW), powerColor(p.PowerW)
	case colTime:
		if p.Restricted {
			return dash, style.C.Faint
		}
		return format.CPUTime(p.CPUTime), style.C.Muted
	case colCommand:
		return r.prefix + p.Command, style.C.Text
	case colRSS:
		if p.RSS == 0 {
			return dash, style.C.Faint
		}
		return format.BytesShort(p.RSS), style.C.Subtle
	case colFaults:
		if p.Restricted {
			return dash, style.C.Faint
		}
		if p.FaultsPS < 1 {
			return "·", style.C.Faint
		}
		return format.Count(p.FaultsPS), style.C.Subtle
	case colDiskReadTotal:
		if !p.HasRusage {
			return dash, style.C.Faint
		}
		return format.BytesShort(p.DiskRead), style.C.Muted
	case colDiskWriteTotal:
		if !p.HasRusage {
			return dash, style.C.Faint
		}
		return format.BytesShort(p.DiskWritten), style.C.Muted
	}
	return "", style.C.Text
}

func ioCell(v float64, known bool) (string, lipgloss.Color) {
	if !known {
		return dash, style.C.Faint
	}
	if v < 1 {
		return "·", style.C.Faint
	}
	col := style.C.Subtle
	if v >= 50<<20 {
		col = style.C.Orange
	} else if v >= 5<<20 {
		col = style.C.Yellow
	}
	return format.RateShort(v), col
}

// commandParts splits a process's command line into its short name and the
// arguments, dropping the executable path: "/usr/bin/node --watch x.js"
// becomes ("node", "--watch x.js").
func commandParts(p *metrics.Process) (name, args string) {
	cmd, name := p.Command, p.Name
	if name == "" {
		name = cmd
	}
	if cmd == "" || cmd == name {
		return name, ""
	}
	if p.Path != "" && strings.HasPrefix(cmd, p.Path) {
		return name, strings.TrimSpace(cmd[len(p.Path):])
	}
	first, rest, _ := strings.Cut(cmd, " ")
	switch {
	case first == name || strings.HasSuffix(first, "/"+name):
		return name, strings.TrimSpace(rest)
	case strings.HasPrefix(first, name) && !strings.Contains(first, "/"):
		// A process that rewrote its own title, e.g. "postgres: walwriter".
		return cmd, ""
	}
	return name, cmd
}

func styledCommand(r tableRow, compact bool) string {
	pre := style.S.Faint.Render(r.prefix)
	name, args := commandParts(r.p)
	out := pre + style.S.Text.Render(name)
	if !compact && args != "" {
		out += "  " + style.S.Muted.Render(args)
	}
	return out
}

func stateColor(s byte) lipgloss.Color {
	switch s {
	case 'R':
		return style.C.Green
	case 'Z':
		return style.C.Red
	case 'T':
		return style.C.Yellow
	case '?':
		return style.C.Faint
	}
	return style.C.Muted
}

// ipcColor: high IPC means the core is retiring many instructions per clock
// (good use of the pipeline); low IPC usually means it is stalled waiting
// on memory or mispredicted branches.
func ipcColor(ipc float64) lipgloss.Color {
	switch {
	case ipc >= 2.5:
		return style.C.Green
	case ipc >= 0.6:
		return style.C.Subtle
	}
	return style.C.Yellow
}

func powerColor(w float64) lipgloss.Color {
	switch {
	case w >= 5:
		return style.C.Orange
	case w >= 1:
		return style.C.Yellow
	case w >= 0.05:
		return style.C.Subtle
	}
	return style.C.Muted
}
