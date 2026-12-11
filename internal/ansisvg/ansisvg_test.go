package ansisvg

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestApplySGR(t *testing.T) {
	st := applySGR(style{}, "1;38;2;255;0;16;48;5;196")
	if !st.bold || st.fg != "#ff0010" || st.bg != "#ff0000" {
		t.Fatalf("got %+v", st)
	}
	if applySGR(st, "0") != (style{}) || applySGR(st, "") != (style{}) {
		t.Fatal("reset failed")
	}
	if got := applySGR(style{}, "31"); got.fg != basic[1] {
		t.Fatalf("basic colour: %+v", got)
	}
}

func TestParseGrid(t *testing.T) {
	g := parse("\x1b[38;2;1;2;3mab\x1b[0mc\x1b]11;?\x1b\\d\nxy")
	if len(g) != 2 || len(g[0]) != 4 || g[0][0].fg != "#010203" || g[0][2].fg != "" || g[0][3].r != 'd' {
		t.Fatalf("grid: %+v", g)
	}
}

func TestRenderIsWellFormedXML(t *testing.T) {
	frame := "\x1b[1;38;2;122;162;247m╭─ CPU <&> ─╮\x1b[0m\n│ ▁▃▅█ ▏▎▍▌▋▊▉█ │\n╰──────────╯"
	svg := Render(frame, Options{Title: `pulse "demo"`})
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("invalid XML: %v\n%s", err, svg)
		}
	}
	if !strings.Contains(svg, "&lt;&amp;&gt;") {
		t.Fatal("text not escaped")
	}
	if strings.Contains(svg, ">─<") || strings.Contains(svg, "▃") {
		t.Fatal("box/block glyphs should be drawn as shapes, not text")
	}
}

func TestGraphVersusBar(t *testing.T) {
	g := parse("▂▄\n██\n██▌──\n███")
	if got := graphCells(g, 1); !got[0] || !got[1] {
		t.Errorf("graph body under a partial cap: %v", got)
	}
	if got := graphCells(g, 2); got[0] || got[1] {
		t.Errorf("run ending in ▌ is a bar: %v", got)
	}
	if got := graphCells(g, 3); !got[2] {
		t.Errorf("a run with a capped column is graph throughout: %v", got)
	}
	peakCol := parse("   █\n▂▄██")
	if got := graphCells(peakCol, 0); !got[3] {
		t.Errorf("a column at 100%% is graph: %v", got)
	}
	lone := parse("x\n████\nx")
	if got := graphCells(lone, 1); got[0] {
		t.Errorf("a lone row of full blocks is a bar: %v", got)
	}
}
