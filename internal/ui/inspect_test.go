package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestDetailPages(t *testing.T) {
	m := newTestModel(t, 140, 44)
	d := inspected(press(m, "2", "down", "enter"))
	if d.insp == nil || d.insp.PID != d.detailPID {
		t.Fatalf("opening details did not inspect the process: %+v", d.insp)
	}
	for i, want := range []string{"WHERE IT RAN", "resident in", "descriptors open"} {
		keys := make([]string, i+1)
		for k := range keys {
			keys[k] = "tab"
		}
		p := press(d, keys...)
		if p.detailPage != detailPage(i+1) {
			t.Fatalf("%d tabs: page %d", i+1, p.detailPage)
		}
		if frame := ansi.Strip(p.View()); !strings.Contains(frame, want) {
			t.Errorf("page %s lacks %q", detailPageNames[i+1], want)
		}
	}
	if p := press(d, "shift+tab"); p.detailPage != pageFiles || p.detailPID == 0 {
		t.Errorf("shift+tab from the summary: page %d, detail %d", p.detailPage, p.detailPID)
	}
	// The fake's threads: main runs 100 ms and worker 50 ms per inspection.
	th := d.insp.Threads
	if len(th) != 3 || th[0].Name != "main" || th[0].CPU <= th[1].CPU {
		t.Errorf("threads %+v", th)
	}
	// Moving the cursor stays inside the page's rows.
	files := press(d, "tab", "tab", "tab", "G")
	if files.pageCur[pageFiles] != 3 {
		t.Errorf("G on files: cursor %d", files.pageCur[pageFiles])
	}
	if f := press(files, "down", "down"); f.pageCur[pageFiles] != 3 {
		t.Errorf("down past the end: %d", f.pageCur[pageFiles])
	}
	// esc leaves the detail view; tab then switches views again.
	if back := press(d, "tab", "esc"); back.detailPID != 0 {
		t.Error("esc did not close the details")
	}
}

func TestDetailPageNotes(t *testing.T) {
	m := newTestModel(t, 140, 44)
	d := inspected(press(m, "2", "down", "enter"))

	rewound := press(d, "[", "tab")
	if frame := ansi.Strip(rewound.View()); !strings.Contains(frame, "not kept for rewind") {
		t.Error("a rewound threads page does not say why it is empty")
	}
	// Another user's process: the reason, not an empty table.
	pid1 := d
	pid1.detailPID = 1
	pid1.snap = &metrics.Snapshot{Processes: append(pid1.snap.Processes, metrics.Process{PID: 1, Name: "launchd"})}
	pid1 = inspected(pid1)
	if frame := ansi.Strip(press(pid1, "tab").View()); !strings.Contains(frame, "another user") {
		t.Errorf("PID 1's threads page: %s", frame)
	}
	// A source that cannot inspect says so.
	l := newTestModelFrom(t, noInspect{metricstest.New()}, 140, 44)
	l = inspected(press(l, "2", "enter"))
	if frame := ansi.Strip(press(l, "tab").View()); !strings.Contains(frame, "does not let pulse look inside") {
		t.Errorf("unsupported: %s", frame)
	}
}

// noInspect hides the fake's Inspector.
type noInspect struct{ metrics.Source }

func TestExplainOnDetailPages(t *testing.T) {
	for _, src := range []metrics.Source{metricstest.New(), metricstest.NewLinux()} {
		m := newTestModelFrom(t, src, 140, 44)
		d := press(m, "2", "enter")
		for page := pageSummary; page < numDetailPages; page++ {
			p := d
			p.detailPage = page
			title := p.explainTitle()
			if learnLine(p.learnContent(), title) < 0 {
				t.Errorf("%s, page %s: e explains %q, which Learn does not have", p.info.OS, detailPageNames[page], title)
			}
			if e := press(p, "e"); e.tab != tabLearn {
				t.Errorf("e on page %s did not open Learn", detailPageNames[page])
			}
		}
	}
}
