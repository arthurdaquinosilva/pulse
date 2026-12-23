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

// Registers and caches: the storage on the chip, as the first rungs of the
// System tab's memory hierarchy and as a card on the Memory tab.

// onChipLevels lists the registers and every cache level, fastest first,
// each with the whole machine's total and what it is made of.
func (m Model) onChipLevels() []memLevel {
	regs := memLevel{"Registers", "?", 0.3, style.S.Muted.Render("not known for this CPU"), style.C.Green}
	if r := m.info.Registers; r.Bytes() > 0 {
		regs.size = format.Bytes(r.Bytes() * uint64(m.info.LogicalCPUs))
		regs.note = style.S.Subtle.Render(fmt.Sprintf("%d×%s", m.info.LogicalCPUs, format.Bytes(r.Bytes()))) +
			style.S.Muted.Render(fmt.Sprintf(": %d×%d-bit, %d×%d-bit %s", r.General, r.GeneralBits, r.Vector, r.VectorBits, r.VectorISA))
	}
	cache := func(name string, ns float64, c memLevel, ids []int, size func(metrics.Cluster) (uint64, int)) memLevel {
		c.name, c.latencyNS = name, ns
		c.size, c.note = m.cacheTotal(size, ids)
		return c
	}
	levels := []memLevel{
		regs,
		cache("L1 instructions", 1, memLevel{color: style.C.Teal}, m.info.CPUL1, func(c metrics.Cluster) (uint64, int) { return c.L1I, c.L1Count }),
		cache("L1 data", 1, memLevel{color: style.C.Teal}, m.info.CPUL1, func(c metrics.Cluster) (uint64, int) { return c.L1D, c.L1Count }),
		cache("L2 cache", 5, memLevel{color: style.C.Blue}, m.info.CPUL2, func(c metrics.Cluster) (uint64, int) { return c.L2, c.L2Count }),
	}
	for _, c := range m.info.Clusters {
		if c.L3 > 0 {
			return append(levels, cache("L3 cache", 15, memLevel{color: style.C.Purple}, m.info.CPUL3, func(c metrics.Cluster) (uint64, int) { return c.L3, c.L3Count }))
		}
	}
	return levels
}

// cacheTotal adds up one cache level over the machine and says how many of
// which size it is made of, tagged by the core types that use them where
// there are several: "S/P 1×20.0 MiB" is one cache serving two types.
func (m Model) cacheTotal(size func(metrics.Cluster) (uint64, int), ids []int) (total, madeOf string) {
	var sum, largest uint64
	var parts []string
	unknown := false
	for ci, c := range m.info.Clusters {
		b, n := size(c)
		largest = max(largest, b)
		if b == 0 {
			continue
		}
		if n == 0 {
			// Either shared with an earlier cluster, or never counted.
			unknown = unknown || sum == 0
			continue
		}
		sum += b * uint64(n)
		part := style.S.Subtle.Render(fmt.Sprintf("%d×%s", n, format.Bytes(b)))
		if len(m.info.Clusters) > 1 {
			part = m.sharerTags(ci, ids) + " " + part
		}
		parts = append(parts, part)
	}
	switch {
	case largest == 0:
		return "?", style.S.Muted.Render("not reported (common in VMs)")
	case unknown: // a recording from before pulse counted caches
		return format.Bytes(largest), style.S.Muted.Render("the largest one; count not known")
	}
	return format.Bytes(sum), strings.Join(parts, style.S.Faint.Render(" + "))
}

// sharerTags names cluster ci and the later clusters that use its caches.
func (m Model) sharerTags(ci int, ids []int) string {
	own := map[int]bool{}
	for _, cpu := range m.info.Clusters[ci].CPUs {
		if cpu < len(ids) && ids[cpu] >= 0 {
			own[ids[cpu]] = true
		}
	}
	tags := style.FG(clusterColor(ci)).Render(m.info.Clusters[ci].Short)
	for o := ci + 1; o < len(m.info.Clusters); o++ {
		for _, cpu := range m.info.Clusters[o].CPUs {
			if cpu < len(ids) && own[ids[cpu]] {
				tags += style.S.Muted.Render("/") + style.FG(clusterColor(o)).Render(m.info.Clusters[o].Short)
				break
			}
		}
	}
	return tags
}

// cacheCardH is the height of the Memory tab's registers-and-caches card in
// a body of bodyH rows, 0 when there is no room. Its full form has a row per
// level; the compact one puts the totals on a single line.
func (m Model) cacheCardH(bodyH int) int {
	topH, tableH := m.resourceLayoutBase(bodyH)
	if tableH == 0 {
		return 0
	}
	const minRows = 6 // processes to keep in view
	room := bodyH - topH - 2*layout.GapY - (widget.CardChrome + tableHead(false) + minRows)
	for _, rows := range []int{len(m.onChipLevels()), 1} {
		if h := widget.CardChrome + rows; h <= room {
			return h
		}
	}
	return 0
}

func (m Model) cacheCard(w, h int) string {
	levels := m.onChipLevels()
	var body []string
	if widget.CardBody(h) < len(levels) {
		var parts []string
		for _, lv := range levels {
			parts = append(parts, style.S.Muted.Render(strings.TrimSuffix(lv.name, " cache")+" ")+style.S.Text.Render(lv.size))
		}
		body = []string{strings.Join(parts, style.S.Faint.Render("  ·  "))}
	} else {
		for _, lv := range levels {
			body = append(body, style.Dot(lv.color)+" "+style.S.Muted.Render(layout.Fit(lv.name, 16))+
				style.S.Text.Render(layout.FitLeft(lv.size, 10))+"   "+lv.note)
		}
	}
	return widget.Card("Registers and caches", style.S.Muted.Render("whole machine · ")+style.S.Key.Render("v")+style.S.Muted.Render(" per CPU"), body, w, h, false)
}
