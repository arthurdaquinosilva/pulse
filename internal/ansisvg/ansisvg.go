// Package ansisvg renders a terminal frame (text with ANSI SGR colour codes)
// as an SVG image framed like a macOS terminal window.
//
// Block elements (▁▂▃▄▅▆▇█ ▏▎▍▌▋▊▉) and box-drawing characters (─│╭╮╰╯├└)
// are drawn as geometry instead of font glyphs, so bars, graphs and panel
// borders stay crisp and seamless regardless of which monospace font the
// viewer has. Everything else is text positioned on a fixed cell grid.
package ansisvg

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Options controls the rendering.
type Options struct {
	Title      string
	FontSize   float64 // px; cell size derives from it
	Foreground string  // default text colour
	Background string  // terminal background
}

func (o *Options) defaults() {
	if o.FontSize == 0 {
		o.FontSize = 14
	}
	if o.Foreground == "" {
		o.Foreground = "#c0caf5"
	}
	if o.Background == "" {
		o.Background = "#1a1b26"
	}
}

type cell struct {
	r        rune
	fg, bg   string
	bold     bool
	occupied bool
}

type style struct {
	fg, bg string
	bold   bool
}

// Parse converts an ANSI frame into a grid of styled cells.
func parse(frame string) [][]cell {
	lines := strings.Split(frame, "\n")
	grid := make([][]cell, len(lines))
	for y, line := range lines {
		var st style
		var row []cell
		for i := 0; i < len(line); {
			if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
				j := i + 2
				for j < len(line) && (line[j] < 0x40 || line[j] > 0x7e) {
					j++
				}
				if j < len(line) && line[j] == 'm' {
					st = applySGR(st, line[i+2:j])
				}
				i = j + 1
				continue
			}
			if line[i] == 0x1b && i+1 < len(line) && line[i+1] == ']' { // OSC: skip to BEL or ST
				j := i + 2
				for j < len(line) && line[j] != 0x07 && !(line[j] == 0x1b && j+1 < len(line) && line[j+1] == '\\') {
					j++
				}
				i = j + 1
				if j < len(line) && line[j] == 0x1b {
					i++
				}
				continue
			}
			r, size := decodeRune(line[i:])
			i += size
			w := ansi.StringWidth(string(r))
			if w <= 0 {
				continue
			}
			row = append(row, cell{r: r, fg: st.fg, bg: st.bg, bold: st.bold, occupied: true})
			for k := 1; k < w; k++ {
				row = append(row, cell{bg: st.bg}) // trailing half of a wide rune
			}
		}
		grid[y] = row
	}
	return grid
}

func decodeRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 1
}

// applySGR updates the style with a Select Graphic Rendition parameter list.
func applySGR(st style, params string) style {
	if params == "" {
		return style{}
	}
	p := strings.Split(params, ";")
	for i := 0; i < len(p); i++ {
		n, _ := strconv.Atoi(p[i])
		switch {
		case n == 0:
			st = style{}
		case n == 1:
			st.bold = true
		case n == 22:
			st.bold = false
		case n == 39:
			st.fg = ""
		case n == 49:
			st.bg = ""
		case (n == 38 || n == 48) && i+4 < len(p) && p[i+1] == "2":
			c := hexColor(p[i+2], p[i+3], p[i+4])
			if n == 38 {
				st.fg = c
			} else {
				st.bg = c
			}
			i += 4
		case (n == 38 || n == 48) && i+2 < len(p) && p[i+1] == "5":
			c := xterm256(atoi(p[i+2]))
			if n == 38 {
				st.fg = c
			} else {
				st.bg = c
			}
			i += 2
		case n >= 30 && n <= 37:
			st.fg = basic[n-30]
		case n >= 90 && n <= 97:
			st.fg = basic[n-90+8]
		case n >= 40 && n <= 47:
			st.bg = basic[n-40]
		case n >= 100 && n <= 107:
			st.bg = basic[n-100+8]
		}
	}
	return st
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func hexColor(r, g, b string) string {
	return fmt.Sprintf("#%02x%02x%02x", atoi(r)&255, atoi(g)&255, atoi(b)&255)
}

var basic = []string{
	"#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
	"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5",
}

func xterm256(n int) string {
	switch {
	case n < 16:
		return basic[n]
	case n < 232:
		n -= 16
		lv := []int{0, 95, 135, 175, 215, 255}
		return fmt.Sprintf("#%02x%02x%02x", lv[n/36], lv[(n/6)%6], lv[n%6])
	}
	v := 8 + (n-232)*10
	return fmt.Sprintf("#%02x%02x%02x", v, v, v)
}

// Render converts a frame to SVG.
func Render(frame string, o Options) string {
	o.defaults()
	grid := parse(frame)
	cols := 0
	for _, row := range grid {
		cols = max(cols, len(row))
	}
	cw := o.FontSize * 0.6 // monospace advance
	ch := o.FontSize * 1.35
	const pad, bar = 18.0, 34.0
	W := float64(cols)*cw + 2*pad
	H := float64(len(grid))*ch + 2*pad + bar

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.1f %.1f">`, W, H, W, H)
	b.WriteString(`<style>text{font-family:"SF Mono",SFMono-Regular,Menlo,Monaco,Consolas,"DejaVu Sans Mono","Liberation Mono",monospace;white-space:pre}</style>`)
	// Window chrome.
	fmt.Fprintf(&b, `<rect width="%.1f" height="%.1f" rx="10" fill="%s"/>`, W, H, o.Background)
	fmt.Fprintf(&b, `<rect width="%.1f" height="%.1f" rx="10" fill="#16161e"/><rect y="%.1f" width="%.1f" height="10" fill="#16161e"/>`, W, bar, bar-10, W)
	for i, c := range []string{"#ff5f57", "#febc2e", "#28c840"} {
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="6" fill="%s"/>`, 20+float64(i)*20, bar/2, c)
	}
	if o.Title != "" {
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="12" fill="#787c99" text-anchor="middle">%s</text>`, W/2, bar/2+4, esc(o.Title))
	}
	fmt.Fprintf(&b, `<g transform="translate(%.1f %.1f)" font-size="%.1f">`, pad, pad+bar, o.FontSize)

	for y, row := range grid {
		top := float64(y) * ch
		graphish := graphCells(grid, y)
		// Backgrounds, merged into runs.
		for x := 0; x < len(row); {
			bg := row[x].bg
			j := x
			for j < len(row) && row[j].bg == bg {
				j++
			}
			if bg != "" {
				fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, float64(x)*cw, top, float64(j-x)*cw+0.3, ch+0.3, bg)
			}
			x = j
		}
		// Geometry for blocks and box drawing; text runs for the rest.
		for x := 0; x < len(row); {
			c := row[x]
			fg := c.fg
			if fg == "" {
				fg = o.Foreground
			}
			inGraph := graphish[x]
			if isBlock(c.r) {
				// Merge a run of identical blocks into one rect: per-cell
				// rects leave anti-aliased seams between them.
				j := x + 1
				for j < len(row) && row[j].r == c.r && row[j].fg == c.fg &&
					graphish[j] == inGraph {
					j++
				}
				shape(&b, c.r, float64(x)*cw, top, float64(j-x)*cw, ch, fg, inGraph)
				x = j
				continue
			}
			if shape(&b, c.r, float64(x)*cw, top, cw, ch, fg, inGraph) || !c.occupied || c.r == ' ' {
				x++
				continue
			}
			j := x
			var run strings.Builder
			for j < len(row) && row[j].occupied && row[j].fg == c.fg && row[j].bold == c.bold && !isShape(row[j].r) {
				run.WriteRune(row[j].r)
				j++
			}
			text := strings.TrimRight(run.String(), " ")
			n := len([]rune(text))
			weight := ""
			if c.bold {
				weight = ` font-weight="700"`
			}
			fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" fill="%s"%s textLength="%.2f" lengthAdjust="spacingAndGlyphs">%s</text>`,
				float64(x)*cw, top+ch*0.74, fg, weight, float64(n)*cw, esc(text))
			x = j
		}
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

func at(grid [][]cell, y, x int) rune {
	if y < 0 || y >= len(grid) || x >= len(grid[y]) {
		return 0
	}
	return grid[y][x].r
}

// graphCells marks the cells of row y that belong to a vertical graph rather
// than a horizontal bar. Both are drawn with lower blocks, but they render
// differently: graph cells fill their whole cell so columns join, bars keep
// a gap above and below. A contiguous run of lower blocks is a graph if it
// contains a partial lower block (▁..▇: bars use left blocks for their
// fractions) or any of its columns is capped by one, unless it ends like a
// bar.
func graphCells(grid [][]cell, y int) []bool {
	row := grid[y]
	out := make([]bool, len(row))
	for x := 0; x < len(row); {
		if !isLower(row[x].r) {
			x++
			continue
		}
		j, graph := x, false
		for ; j < len(row) && isLower(row[j].r); j++ {
			graph = graph || row[j].r != 0x2588 || inGraphColumn(grid, y, j) ||
				isLower(at(grid, y-1, j)) || isLower(at(grid, y+1, j))
		}
		// A bar ends in a fractional left block or its empty track (─),
		// even when it sits right under a graph whose columns it would
		// otherwise appear to continue.
		if j < len(row) && (row[j].r >= 0x2589 && row[j].r <= 0x258f || row[j].r == '─') {
			graph = false
		}
		for k := x; k < j; k++ {
			out[k] = graph
		}
		x = j
	}
	return out
}

// inGraphColumn reports whether the full block at (y, x) is part of a
// vertical graph column: the stack of full blocks it belongs to is capped by
// a partial lower block (▁..▇). Horizontal bars stacked in adjacent rows
// (e.g. a table's CPU% column) never are, so they keep their row gaps.
func inGraphColumn(grid [][]cell, y, x int) bool {
	for ; y >= 0 && at(grid, y, x) == 0x2588; y-- {
	}
	r := at(grid, y, x)
	return r >= 0x2581 && r <= 0x2587
}

// isBlock reports glyphs that tile horizontally into one shape: lower
// blocks (▁..█) and the heavy rule (━) used for thin bars.
func isBlock(r rune) bool { return r >= 0x2581 && r <= 0x2588 || r == '━' }

func isLower(r rune) bool { return r >= 0x2581 && r <= 0x2588 }

func isShape(r rune) bool {
	return (r >= 0x2580 && r <= 0x258f) || strings.ContainsRune("─│╭╮╰╯├└┤┌┐┘━╸╱╲", r)
}

// shape draws r as geometry; it reports false when r is not a shape glyph.
//
// inGraph says a vertically adjacent cell is also a lower block: then a full
// block must span the whole cell so graph columns join seamlessly; otherwise
// it belongs to a horizontal bar and gets the same inset as partial bars.
func shape(b *strings.Builder, r rune, x, y, w, h float64, fill string, inGraph bool) bool {
	const inset = 0.12
	switch {
	case r == 0x2588 && !inGraph:
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, y+h*inset, w+0.3, h*(1-2*inset), fill)
		return true
	case r >= 0x2581 && r <= 0x2588: // lower blocks ▁..█: k/8 of the height
		k := float64(r-0x2580) / 8
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, y+h*(1-k), w+0.3, h*k+0.3, fill)
		return true
	case r == 0x2580: // upper half block ▀
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, y, w+0.3, h/2+0.3, fill)
		return true
	case r >= 0x2589 && r <= 0x258f: // left blocks ▉..▏: (0x2590-r)/8 of the width
		k := float64(0x2590-r) / 8
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, y+h*inset, w*k, h*(1-2*inset), fill)
		return true
	}
	cx, cy := x+w/2, y+h/2
	thick := h * 0.2
	switch r {
	case '━': // thin bar: a rounded rule through the middle of the cell
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, cy-thick/2, w+0.3, thick, fill)
		return true
	case '╸': // its half-cell end
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, cy-thick/2, w/2, thick, fill)
		return true
	}
	line := func(d string) {
		fmt.Fprintf(b, `<path d="%s" stroke="%s" stroke-width="1.2" fill="none"/>`, d, fill)
	}
	rad := w / 2
	switch r {
	case '╱':
		line(fmt.Sprintf("M%.2f %.2fL%.2f %.2f", x, y+h, x+w, y))
	case '╲':
		line(fmt.Sprintf("M%.2f %.2fL%.2f %.2f", x, y, x+w, y+h))
	case '─':
		line(fmt.Sprintf("M%.2f %.2fH%.2f", x, cy, x+w))
	case '│':
		line(fmt.Sprintf("M%.2f %.2fV%.2f", cx, y, y+h))
	case '├':
		line(fmt.Sprintf("M%.2f %.2fV%.2fM%.2f %.2fH%.2f", cx, y, y+h, cx, cy, x+w))
	case '┤':
		line(fmt.Sprintf("M%.2f %.2fV%.2fM%.2f %.2fH%.2f", cx, y, y+h, x, cy, cx))
	case '└':
		line(fmt.Sprintf("M%.2f %.2fV%.2fH%.2f", cx, y, cy, x+w))
	case '┌':
		line(fmt.Sprintf("M%.2f %.2fV%.2fH%.2f", cx, y+h, cy, x+w))
	case '┐':
		line(fmt.Sprintf("M%.2f %.2fH%.2fV%.2f", x, cy, cx, y+h))
	case '┘':
		line(fmt.Sprintf("M%.2f %.2fH%.2fV%.2f", x, cy, cx, y))
	case '╭':
		line(fmt.Sprintf("M%.2f %.2fV%.2fA%.2f %.2f 0 0 1 %.2f %.2fH%.2f", cx, y+h, cy+rad, rad, rad, cx+rad, cy, x+w))
	case '╮':
		line(fmt.Sprintf("M%.2f %.2fH%.2fA%.2f %.2f 0 0 1 %.2f %.2fV%.2f", x, cy, cx-rad, rad, rad, cx, cy+rad, y+h))
	case '╰':
		line(fmt.Sprintf("M%.2f %.2fV%.2fA%.2f %.2f 0 0 0 %.2f %.2fH%.2f", cx, y, cy-rad, rad, rad, cx+rad, cy, x+w))
	case '╯':
		line(fmt.Sprintf("M%.2f %.2fH%.2fA%.2f %.2f 0 0 0 %.2f %.2fV%.2f", x, cy, cx-rad, rad, rad, cx, cy-rad, y))
	default:
		return false
	}
	return true
}

func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
