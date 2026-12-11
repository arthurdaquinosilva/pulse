package ui

import (
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestPrefsRoundTrip(t *testing.T) {
	s, err := metrics.NewSampler(metricstest.New())
	if err != nil {
		t.Fatal(err)
	}
	asc := false
	m := New(s, Options{Interval: time.Second, Prefs: Prefs{Tab: "Memory", Sort: "name", Reverse: &asc, Tree: true}})
	if m.tab != tabMemory || m.table.sort != sortMem {
		t.Fatalf("memory tab should open with its own table: tab %v sort %v", m.tab, m.table.sort)
	}
	m = press(m, "2")
	if m.table.sort != sortName || m.table.desc || !m.table.tree {
		t.Fatalf("shared table: sort %v desc %v tree %v", m.table.sort, m.table.desc, m.table.tree)
	}
	// Quitting from a resource tab must remember the shared table, not the
	// tab's own.
	m = press(m, "m", "5")
	p := m.Prefs()
	if p.Tab != "memory" || p.Sort != "memory" || !*p.Reverse || !p.Tree {
		t.Fatalf("prefs: %+v (reverse %v)", p, *p.Reverse)
	}
}

func TestPrefsValidate(t *testing.T) {
	if err := (Prefs{Tab: "procs"}).Validate(); err == nil {
		t.Error("unknown tab accepted")
	}
	if err := (Prefs{Sort: "speed"}).Validate(); err == nil {
		t.Error("unknown sort accepted")
	}
	if err := (Prefs{Tab: "Network", Sort: "IPC"}).Validate(); err != nil {
		t.Error(err)
	}
}
