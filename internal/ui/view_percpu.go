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

// The per-CPU view (v on the Memory and System tabs): the storage each
// logical CPU can use, one card per CPU, or one row where the cards don't
// fit.

func (m Model) perCPUVisible() bool { return m.perCPU && m.tab == tabMemory }

// cpuMem is one logical CPU's storage.
type cpuMem struct {
	cpu, cluster int
	busy         float64
	c            metrics.Cluster
}

// cpuMems lists the CPUs, fastest core type first.
func (m Model) cpuMems() []cpuMem {
	var out []cpuMem
	for ci, c := range m.info.Clusters {
		for _, cpu := range c.CPUs {
			r := cpuMem{cpu: cpu, cluster: ci, c: c}
			if m.snap != nil && cpu < len(m.snap.CPU.Cores) {
				r.busy = m.snap.CPU.Cores[cpu].Busy()
			}
			out = append(out, r)
		}
	}
	return out
}

// cpuRanges writes CPU numbers, in order, as "6–7, 9–11".
func cpuRanges(cpus []int) string {
	var parts []string
	for i := 0; i < len(cpus); {
		j := i
		for j+1 < len(cpus) && cpus[j+1] == cpus[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, fmt.Sprint(cpus[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d–%d", cpus[i], cpus[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// sharing says which other CPUs use the same cache as cpu; "" if unknown.
func sharing(ids []int, cpu, w int) string {
	all := metrics.SharedWith(ids, cpu)
	if len(all) == 0 {
		return ""
	}
	var others []int
	for _, o := range all {
		if o != cpu {
			others = append(others, o)
		}
	}
	if len(others) == 0 {
		return "its own"
	}
	if s := "with " + cpuRanges(others); layout.Width(s) <= w {
		return s
	}
	return fmt.Sprintf("with %d others", len(others))
}

func sizeText(b uint64) string {
	if b == 0 {
		return "?"
	}
	return format.Bytes(b)
}

func (m Model) hasL3() bool {
	for _, c := range m.info.Clusters {
		if c.L3 > 0 {
			return true
		}
	}
	return false
}

// l3Of is the L3 a CPU uses: 0 if it has none, though its neighbours do.
func (m Model) l3Of(r cpuMem) uint64 {
	if m.info.CPUL3 != nil && len(metrics.SharedWith(m.info.CPUL3, r.cpu)) == 0 {
		return 0
	}
	return r.c.L3
}

const cpuCardW = 35 // the narrowest card that fits "20.0 MiB  with 6–7, 9–11"

// perCPUGrid is the card grid's shape; ok is false when it does not fit.
func (m Model) perCPUGrid(w, h int) (cols, cardH int, ok bool) {
	n := len(m.cpuMems())
	cols = max(1, min(n, (w+layout.GapX)/(cpuCardW+layout.GapX)))
	cardH = widget.CardChrome + 6 // load, gap, registers, L1i, L1d, L2
	if m.hasL3() {
		cardH++
	}
	rows := (n + cols - 1) / cols
	return cols, cardH, n > 0 && rows*cardH+(rows-1)*layout.GapY <= h
}

func (m Model) viewPerCPU(w, h int) string {
	cols, cardH, ok := m.perCPUGrid(w, h)
	if !ok {
		return m.perCPUTable(w, h)
	}
	cpus := m.cpuMems()
	fr := make([]float64, cols)
	for i := range fr {
		fr[i] = 1 / float64(cols)
	}
	ws := layout.Split(w, fr...)
	var rows []string
	for i := 0; i < len(cpus); i += cols {
		var row []string
		for k := i; k < min(i+cols, len(cpus)); k++ {
			row = append(row, m.cpuCard(cpus[k], ws[k-i], cardH))
		}
		rows = append(rows, layout.Row(row...))
	}
	return layout.Stack(rows...)
}

func (m Model) cpuCard(r cpuMem, w, h int) string {
	inner := widget.CardInner(w)
	const labelW, sizeW = 5, 8
	noteW := inner - labelW - sizeW - 2
	line := func(label string, size uint64, note string) string {
		return style.S.Muted.Render(layout.Fit(label, labelW)) + style.S.Text.Render(layout.FitLeft(sizeText(size), sizeW)) +
			"  " + style.S.Muted.Render(note)
	}
	pct := format.Percent(r.busy * 100)
	regs := m.info.Registers
	regNote := ""
	if regs.Bytes() > 0 {
		regNote = fmt.Sprintf("%d + %d %s", regs.General, regs.Vector, regs.VectorISA)
	}
	body := []string{
		style.S.Muted.Render(layout.Fit("Load", labelW)) + "  " +
			widget.Bar(r.busy, max(4, inner-labelW-2-8), style.Severity(r.busy)) + style.S.Subtle.Render(layout.FitLeft(pct, 8)),
		"",
		line("Regs", regs.Bytes(), regNote),
		line("L1i", r.c.L1I, sharing(m.info.CPUL1, r.cpu, noteW)),
		line("L1d", r.c.L1D, sharing(m.info.CPUL1, r.cpu, noteW)),
		line("L2", r.c.L2, sharing(m.info.CPUL2, r.cpu, noteW)),
	}
	if m.hasL3() {
		if l3 := m.l3Of(r); l3 > 0 {
			body = append(body, line("L3", l3, sharing(m.info.CPUL3, r.cpu, noteW)))
		} else {
			body = append(body, style.S.Muted.Render(layout.Fit("L3", labelW)+layout.FitLeft("none", sizeW)))
		}
	}
	return widget.Card(fmt.Sprintf("CPU %d", r.cpu), style.FG(clusterColor(r.cluster)).Render(r.c.Name), body, w, h, false)
}

// ---------------------------------------------------- the table form ---

// perCPURows is how many CPUs the table form shows in a body of h rows.
func perCPURows(h int) int { return max(1, widget.CardBody(h)-tableHead(false)) }

// perCPUMax is the furthest the view scrolls, 0 when every CPU is in view.
func (m Model) perCPUMax() int {
	h := m.h - chromeH()
	if _, _, ok := m.perCPUGrid(m.w-2, h); ok {
		return 0
	}
	return max(0, len(m.cpuMems())-perCPURows(h))
}

func (m *Model) scrollPerCPU(key string) {
	page := max(1, perCPURows(m.h-chromeH())-1)
	switch key {
	case "up", "k":
		m.perCPUOff--
	case "down", "j":
		m.perCPUOff++
	case "pgup", "ctrl+u", "ctrl+b":
		m.perCPUOff -= page
	case "pgdown", "ctrl+d", "ctrl+f":
		m.perCPUOff += page
	case "home", "g":
		m.perCPUOff = 0
	case "end", "G":
		m.perCPUOff = m.perCPUMax()
	}
	m.perCPUOff = max(0, min(m.perCPUMax(), m.perCPUOff))
}

func (m Model) perCPUTable(w, h int) string {
	cpus := m.cpuMems()
	inner := widget.CardInner(w)
	typeW := 2 // the one-letter tag, or the name where there is room
	if inner >= 80 {
		for _, c := range m.info.Clusters {
			typeW = max(typeW, layout.Width(c.Name))
		}
	}
	shareW := 20
	row := func(cpu, typ, load, regs, l1i, l1d, l2, with, l3 string) string {
		s := layout.FitLeft(cpu, 3) + "  " + layout.Fit(typ, typeW) + layout.FitLeft(load, 7) + layout.FitLeft(regs, 8) +
			layout.FitLeft(l1i, 10) + layout.FitLeft(l1d, 10) + layout.FitLeft(l2, 10) + "  "
		if m.hasL3() {
			return s + layout.Fit(with, shareW) + layout.FitLeft(l3, 10)
		}
		return s + with
	}
	typeHead := "TYPE"
	if typeW < 4 {
		typeHead = ""
	}
	body := []string{style.S.Muted.Render(row("CPU", typeHead, "LOAD", "REGS", "L1I", "L1D", "L2", "L2 SHARED", "L3"))}
	n := perCPURows(h)
	off := max(0, min(m.perCPUOff, len(cpus)-n))
	end := min(len(cpus), off+n)
	for _, r := range cpus[off:end] {
		typ := r.c.Name
		if typeW < 4 {
			typ = r.c.Short
		}
		l3 := "none"
		if b := m.l3Of(r); b > 0 {
			l3 = sizeText(b)
		}
		tx := style.S.Text
		body = append(body, row(style.S.Bold.Render(fmt.Sprint(r.cpu)), style.FG(clusterColor(r.cluster)).Render(typ),
			style.FG(style.Severity(r.busy)).Render(format.Percent(r.busy*100)), tx.Render(sizeText(m.info.Registers.Bytes())),
			tx.Render(sizeText(r.c.L1I)), tx.Render(sizeText(r.c.L1D)), tx.Render(sizeText(r.c.L2)),
			style.S.Muted.Render(sharing(m.info.CPUL2, r.cpu, shareW)), tx.Render(l3)))
	}
	info := style.S.Muted.Render(fmt.Sprintf("%d–%d of %d", min(off+1, end), end, len(cpus)))
	return widget.Card("Memory per CPU", info, body, w, min(h, widget.CardChrome+len(body)), false)
}
