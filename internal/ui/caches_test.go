package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestCachesShown(t *testing.T) {
	mac := []string{"8.91 KiB", "12×760 B", "1.81 MiB", "1.06 MiB", "S 2×128 KiB + P 4×64.0 KiB + E 6×96.0 KiB", "28.0 MiB", "S/P 1×20.0 MiB + E 1×8.00 MiB"}
	linux := []string{"17.0 KiB", "AVX-512", "4×48.0 KiB", "L3 cache", "1×12.0 MiB"}
	for _, c := range []struct {
		name string
		src  metrics.Source
		want []string
	}{{"mac", metricstest.New(), mac}, {"linux", metricstest.NewLinux(), linux}} {
		m := newTestModelFrom(t, c.src, 160, 50)
		for _, key := range []string{"3", "5"} {
			frame := ansi.Strip(press(m, key).View())
			for _, want := range c.want {
				if !strings.Contains(frame, want) {
					t.Errorf("%s, tab %s: lacks %q\n%s", c.name, key, want, frame)
				}
			}
		}
	}
}

// Recordings made before pulse counted caches say so instead of showing one
// cache as the total.
func TestCachesWithoutCounts(t *testing.T) {
	f := metricstest.New()
	f.Info.Registers = metrics.Registers{}
	f.Info.SetCaches(nil, nil, nil)
	frame := ansi.Strip(press(newTestModelFrom(t, f, 160, 50), "5").View())
	for _, want := range []string{"count not known", "not known for this CPU"} {
		if !strings.Contains(frame, want) {
			t.Errorf("lacks %q", want)
		}
	}
}

// The card on the Memory tab must not shift clicks on the table below it.
func TestMemoryRowsBelowCacheCard(t *testing.T) {
	for _, h := range []int{24, 32, 40, 60} {
		m := press(newTestModel(t, 120, h), "5")
		top, rows := m.tableGeometry()
		if rows < 3 {
			continue
		}
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		if !strings.Contains(lines[top-1], "PID") {
			t.Errorf("h=%d: row above the table is %q, want the column header", h, lines[top-1])
		}
	}
}

// Every CPU shows its own storage and who it shares the L2 with, as cards
// where they fit and as a table where they don't.
func TestPerCPUView(t *testing.T) {
	for _, sz := range [][2]int{{150, 50}, {120, 38}} {
		m := press(newTestModel(t, sz[0], sz[1]), "5", "v")
		frame := ansi.Strip(m.View())
		for _, want := range []string{"Super", "760 B", "192 KiB", "8–11", "6–7, 9–11", "0, 2–5"} {
			if !strings.Contains(frame, want) {
				t.Errorf("%v: lacks %q\n%s", sz, want, frame)
			}
		}
		if m.tableVisible() {
			t.Error("the hidden process table still takes keys")
		}
		if m = press(m, "esc"); !strings.Contains(m.View(), "Processes by memory") {
			t.Error("esc does not return to Memory")
		}
	}
	if m := press(newTestModel(t, 150, 50), "3", "v"); m.tab != tabMemory || !m.perCPUVisible() {
		t.Error("v on System does not open the per-CPU view")
	}
	if m := press(newTestModel(t, 150, 50), "5", "v", "e", "esc"); !m.perCPUVisible() {
		t.Error("esc from Learn does not return to the per-CPU view")
	}
}

func TestPerCPUScroll(t *testing.T) {
	m := press(newTestModel(t, 90, 20), "5", "v")
	if m.perCPUMax() == 0 {
		t.Fatal("12 CPUs should not fit in 20 rows")
	}
	m = press(m, "G", "down")
	if m.perCPUOff != m.perCPUMax() || !strings.Contains(ansi.Strip(m.View()), "of 12") {
		t.Errorf("offset %d, want %d", m.perCPUOff, m.perCPUMax())
	}
}

func TestCPURanges(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{{nil, ""}, {[]int{3}, "3"}, {[]int{0, 1, 2, 5, 7, 8}, "0–2, 5, 7–8"}} {
		if got := cpuRanges(c.in); got != c.want {
			t.Errorf("cpuRanges(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
