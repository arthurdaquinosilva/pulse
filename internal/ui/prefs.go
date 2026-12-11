package ui

import (
	"fmt"
	"strings"
	"time"
)

// Prefs are the settings that survive a restart: where the user was and
// how they had the process table arranged.
type Prefs struct {
	Tab      string // "" keeps the default (overview)
	Sort     string // "" keeps the default (cpu)
	Reverse  *bool  // nil: the sort column's natural direction
	Tree     bool
	OnlyMine bool
}

var tabIDs = [...]string{"overview", "processes", "system", "learn", "memory", "energy", "disk", "network"}

var sortIDs = [...]string{"cpu", "memory", "power", "ipc", "disk", "threads", "time", "pid", "name", "user"}

func lookup(kind, name string, ids []string) (int, error) {
	for i, id := range ids {
		if strings.EqualFold(name, id) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unknown %s %q (one of: %s)", kind, name, strings.Join(ids, ", "))
}

// Validate reports a setting pulse does not know, so a typo in the config
// file fails loudly instead of being ignored.
func (p Prefs) Validate() error {
	if p.Tab != "" {
		if _, err := lookup("view", p.Tab, tabIDs[:]); err != nil {
			return err
		}
	}
	if p.Sort != "" {
		if _, err := lookup("sort column", p.Sort, sortIDs[:]); err != nil {
			return err
		}
	}
	return nil
}

// applyPrefs arranges the shared Overview/Processes table and opens the
// requested view. Invalid names are ignored here; Validate reports them.
func (m *Model) applyPrefs(p Prefs) {
	if i, err := lookup("", p.Sort, sortIDs[:]); err == nil && p.Sort != "" {
		m.table.sort = sortKey(i)
		m.table.desc = m.table.sort.defaultDesc()
	}
	if p.Reverse != nil {
		m.table.desc = *p.Reverse
	}
	m.table.tree, m.table.onlyMine = p.Tree, p.OnlyMine
	if i, err := lookup("", p.Tab, tabIDs[:]); err == nil && p.Tab != "" {
		m.switchTab(tab(i))
	}
}

// Prefs returns the current settings, to be remembered for the next run.
func (m Model) Prefs() Prefs {
	t := m.table
	if m.tableGrp != 0 {
		if saved, ok := m.tables[0]; ok {
			t = saved
		} else {
			t = newProcTable(t.myUID)
		}
	}
	desc := t.desc
	return Prefs{Tab: tabIDs[m.tab], Sort: sortIDs[t.sort], Reverse: &desc, Tree: t.tree, OnlyMine: t.onlyMine}
}

// Interval is the refresh interval the user ended up with.
func (m Model) Interval() time.Duration { return m.interval }
