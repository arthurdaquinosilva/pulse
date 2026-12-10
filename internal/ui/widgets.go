package ui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// ------------------------------------------------------------- layout ----

// width returns the display width of s, ignoring ANSI escape sequences.
func width(s string) int { return ansi.StringWidth(s) }

// fit truncates or right-pads s (which may contain ANSI) to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := width(s)
	if sw > w {
		s = ansi.Truncate(s, w, "…")
		sw = width(s)
	}
	if sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// fitLeft right-aligns s in w cells.
func fitLeft(s string, w int) string {
	sw := width(s)
	if sw > w {
		return ansi.Truncate(s, w, "…")
	}
	return strings.Repeat(" ", w-sw) + s
}

// spread places left and right text at opposite ends of w cells.
func spread(left, right string, w int) string {
	gap := w - width(left) - width(right)
	if gap < 1 {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

// hjoin places blocks side by side; each block is a slice of lines with
// the given width.
func hjoin(sep string, blocks ...string) string {
	return lipgloss.JoinHorizontal(lipgloss.Top, interleave(sep, blocks)...)
}

func interleave(sep string, blocks []string) []string {
	if sep == "" || len(blocks) < 2 {
		return blocks
	}
	out := make([]string, 0, len(blocks)*2-1)
	for i, b := range blocks {
		if i > 0 {
			out = append(out, sep)
		}
		out = append(out, b)
	}
	return out
}

// ------------------------------------------------------------- panels ----

// Card geometry. A card is a rounded, faint border with the title embedded
// in the top edge, one row of top padding and cardPadX columns of padding on
// each side: whitespace, not lines, separates content.
const (
	cardPadX   = 2
	cardChrome = 3 // top border + padding row + bottom border
	gapX       = 1 // columns between side-by-side cards
	gapY       = 1 // rows between stacked cards
)

// cardInner is the content width of a card w cells wide.
func cardInner(w int) int { return w - 2 - 2*cardPadX }

// cardBody is the number of content rows of a card h rows tall.
func cardBody(h int) int { return h - cardChrome }

// panel draws a card of exactly w×h cells.
func panel(title, info string, body []string, w, h int, focused bool) string {
	if w < 8 || h < cardChrome {
		return ""
	}
	bs := sBorder
	if focused {
		bs = fg(cBorderHi)
	}
	inner := cardInner(w)

	t := " " + sTitle.Render(title) + " "
	i := ""
	if info != "" {
		i = " " + info + " "
	}
	// ╭─ title ───── info ─╮
	fill := w - 3 - width(t) - width(i) - 1
	if fill < 1 {
		i = ""
		fill = w - 3 - width(t) - 1
	}
	if fill < 0 {
		t = ""
		fill = w - 3
	}
	var b strings.Builder
	b.WriteString(bs.Render("╭─") + t + bs.Render(strings.Repeat("─", fill)) + i + bs.Render("─╮"))

	side := bs.Render("│")
	pad := strings.Repeat(" ", cardPadX)
	for row := 0; row < h-2; row++ {
		line := ""
		if j := row - 1; j >= 0 && j < len(body) {
			line = body[j]
		}
		b.WriteString("\n" + side + pad + fit(line, inner) + pad + side)
	}
	b.WriteString("\n" + bs.Render("╰"+strings.Repeat("─", w-2)+"╯"))
	return b.String()
}

// stackV joins blocks vertically with gapY blank rows between them.
func stackV(blocks ...string) string {
	out := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b != "" {
			out = append(out, b)
		}
	}
	return strings.Join(out, strings.Repeat("\n", gapY+1))
}

// row joins cards side by side with gapX columns between them.
func row(blocks ...string) string {
	return hjoin(strings.Repeat(" ", gapX), blocks...)
}

// split divides w into n widths, accounting for the gaps between cards.
func split(w int, fracs ...float64) []int {
	avail := w - gapX*(len(fracs)-1)
	out := make([]int, len(fracs))
	used := 0
	for i, f := range fracs {
		if i == len(fracs)-1 {
			out[i] = avail - used
			break
		}
		out[i] = int(float64(avail) * f)
		used += out[i]
	}
	return out
}

// --------------------------------------------------------------- bars ----

// Bars are thin lines: a heavy rule for the filled part with a half cell
// (╸) for precision, on a faint track of the same rule.
const (
	barFull = "━"
	barHalf = "╸"
)

// bar renders frac∈[0,1] as a thin horizontal bar with half-cell precision.
func bar(frac float64, w int, c lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	frac = clampF(frac, 0, 1)
	units := int(math.Round(frac * float64(w*2)))
	full, half := units/2, units%2
	s := strings.Repeat(barFull, full)
	used := full
	if half > 0 {
		s += barHalf
		used++
	}
	return fg(c).Render(s) + sFaint.Render(strings.Repeat(barFull, w-used))
}

type segment struct {
	frac  float64
	color lipgloss.Color
}

// stackedBar renders consecutive segments in one bar. Cell counts are
// allocated with the largest-remainder method so rounding never makes the
// bar longer than w or drops a visible segment unfairly.
func stackedBar(segs []segment, w int) string {
	if w <= 0 {
		return ""
	}
	cells := make([]int, len(segs))
	rems := make([]float64, len(segs))
	total := 0
	var sum float64
	for i, s := range segs {
		f := clampF(s.frac, 0, 1)
		if sum+f > 1 {
			f = 1 - sum
		}
		sum += f
		exact := f * float64(w)
		cells[i] = int(exact)
		rems[i] = exact - float64(cells[i])
		total += cells[i]
	}
	target := int(math.Round(sum * float64(w)))
	for total < target {
		best := -1
		for i := range rems {
			if best < 0 || rems[i] > rems[best] {
				best = i
			}
		}
		if best < 0 || rems[best] <= 0 {
			break
		}
		cells[best]++
		rems[best] = -1
		total++
	}
	var b strings.Builder
	for i, s := range segs {
		if cells[i] > 0 {
			b.WriteString(fg(s.color).Render(strings.Repeat(barFull, cells[i])))
		}
	}
	if total < w {
		b.WriteString(sFaint.Render(strings.Repeat(barFull, w-total)))
	}
	return b.String()
}

// ------------------------------------------------------------- graphs ----

var vblocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// graph renders an area chart of values (each in [0,1]) w cells wide and h
// rows tall, newest sample on the right. colorFor picks a colour per row
// (row 0 is the bottom), which lets CPU graphs shade from green to red.
func graph(values []float64, w, h int, colorFor func(row, h int) lipgloss.Color) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	cols := make([]float64, w)
	off := w - len(values)
	for i := range cols {
		if j := i - off; j >= 0 && j < len(values) {
			cols[i] = clampF(values[j], 0, 1)
		} else {
			cols[i] = -1 // no data yet
		}
	}
	lines := make([]string, h)
	buf := make([]rune, w)
	for row := h - 1; row >= 0; row-- {
		for i, v := range cols {
			if v < 0 {
				buf[i] = ' '
				continue
			}
			level := v*float64(h*8) - float64(row*8)
			// Always show a sliver on the baseline so "idle" is visible.
			if row == 0 && level < 1 {
				level = 1
			}
			buf[i] = vblocks[int(clampF(math.Round(level), 0, 8))]
		}
		lines[h-1-row] = fg(colorFor(row, h)).Render(string(buf))
	}
	return lines
}

func solid(c lipgloss.Color) func(int, int) lipgloss.Color {
	return func(int, int) lipgloss.Color { return c }
}

func heat(row, h int) lipgloss.Color {
	return severity(float64(row+1) / float64(h) * 0.999)
}

// sparkline is a one-row graph.
func sparkline(values []float64, w int, c lipgloss.Color) string {
	l := graph(values, w, 1, solid(c))
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

// normalize scales values by the max in the window (at least floor), so
// small traffic still renders but a quiet link does not look saturated.
func normalize(values []float64, floor float64) ([]float64, float64) {
	peak := floor
	for _, v := range values {
		peak = math.Max(peak, v)
	}
	out := make([]float64, len(values))
	for i, v := range values {
		out[i] = v / peak
	}
	return out, peak
}

func clampF(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// ------------------------------------------------------------ history ----

// ring is a fixed-capacity FIFO of float64 samples.
type ring struct {
	buf  []float64
	head int
	n    int
}

func newRing(capacity int) *ring { return &ring{buf: make([]float64, capacity)} }

func (r *ring) push(v float64) {
	r.buf[r.head] = v
	r.head = (r.head + 1) % len(r.buf)
	if r.n < len(r.buf) {
		r.n++
	}
}

// last returns up to n most recent samples, oldest first.
func (r *ring) last(n int) []float64 {
	if n > r.n {
		n = r.n
	}
	out := make([]float64, n)
	start := (r.head - n + len(r.buf)) % len(r.buf)
	for i := 0; i < n; i++ {
		out[i] = r.buf[(start+i)%len(r.buf)]
	}
	return out
}

func (r *ring) latest() float64 {
	if r.n == 0 {
		return 0
	}
	return r.buf[(r.head-1+len(r.buf))%len(r.buf)]
}
