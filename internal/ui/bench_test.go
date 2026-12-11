package ui

import (
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func benchModel(b *testing.B, procs int, keys ...string) Model {
	f := metricstest.New()
	f.Procs = procs
	m := newTestModelFrom(b, f, 200, 60)
	return press(m, keys...)
}

// BenchmarkFrame measures one UI refresh as the program does it: apply a
// new snapshot (history, table rebuild with sort/filter/tree) and render.
func benchFrame(b *testing.B, procs int, keys ...string) {
	m := benchModel(b, procs, keys...)
	snap := m.snap
	b.ReportAllocs()
	for b.Loop() {
		m.apply(snap)
		_ = m.View()
	}
}

func BenchmarkFrame800(b *testing.B)      { benchFrame(b, 800) }
func BenchmarkFrame5000(b *testing.B)     { benchFrame(b, 5000) }
func BenchmarkFrame5000Tree(b *testing.B) { benchFrame(b, 5000, "2", "t") }
func BenchmarkFrame5000Proc(b *testing.B) { benchFrame(b, 5000, "2") }
func BenchmarkFrame5000Filt(b *testing.B) { benchFrame(b, 5000, "2", "/", "1", "2", "enter") }
