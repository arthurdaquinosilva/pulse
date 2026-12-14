package insight

import (
	"sort"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Diagnoser smooths Analyze over time: a condition must be seen in two of
// the last three samples before it is shown (an alert, at once), so a
// one-sample spike does not flash a warning, and a condition that holds
// keeps its place even if one sample dips below the threshold.
type Diagnoser struct {
	info metrics.SystemInfo
	seen map[string]uint8 // last three samples, newest in bit 0
	last map[string]Insight
}

// NewDiagnoser returns a Diagnoser for one machine.
func NewDiagnoser(info metrics.SystemInfo) *Diagnoser {
	return &Diagnoser{info: info, seen: map[string]uint8{}, last: map[string]Insight{}}
}

// Update adds a sample and returns what to show, most important first.
func (d *Diagnoser) Update(s *metrics.Snapshot) []Insight {
	now := Analyze(d.info, s)
	active := map[string]bool{}
	for _, in := range now {
		if in.Level != Calm {
			active[in.Key] = true
			d.last[in.Key] = in
		}
	}
	for k := range d.last {
		d.seen[k] = (d.seen[k]<<1 | b2u(active[k])) & 0b111
		if d.seen[k] == 0 {
			delete(d.seen, k)
			delete(d.last, k)
		}
	}
	var out []Insight
	for _, in := range now { // keeps Analyze's order for current insights
		if in.Level != Calm && (in.Level == Alert || ones(d.seen[in.Key]) >= 2) {
			out = append(out, in)
		}
	}
	var held []string // shown last time, missing from this sample
	for k := range d.last {
		if !active[k] && ones(d.seen[k]) >= 2 {
			held = append(held, k)
		}
	}
	sort.Strings(held)
	for _, k := range held {
		out = append(out, d.last[k])
	}
	sortByLevel(out)
	if len(out) == 0 {
		for _, in := range now {
			if in.Level == Calm {
				return []Insight{in}
			}
		}
		return []Insight{(&analysis{info: d.info, s: s}).calm()}
	}
	return out
}

func sortByLevel(in []Insight) {
	sort.SliceStable(in, func(i, j int) bool { return in[i].Level > in[j].Level })
}

func b2u(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func ones(b uint8) int { return int(b&1 + b>>1&1 + b>>2&1) }
