package darwin

import (
	"slices"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// FreqTable is one of the power manager's voltage-statesN-sram tables, as
// published: frequencies in Hz on some chips and kHz on others.
type FreqTable struct {
	ID   int
	Freq []uint32
}

// TableMHz converts a published table to MHz, ascending, or returns nil if
// it does not look like a frequency table.
func TableMHz(raw []uint32) []float64 {
	if len(raw) == 0 {
		return nil
	}
	top := slices.Max(raw)
	var div float64
	switch {
	case top >= 100_000_000: // Hz: at least 100 MHz
		div = 1e6
	case top >= 100_000: // kHz
		div = 1e3
	default:
		return nil
	}
	out := make([]float64, len(raw))
	for i, f := range raw {
		out[i] = float64(f) / div
	}
	if !slices.IsSorted(out) {
		return nil
	}
	return out
}

// PickTable chooses the frequency table for a cluster whose cores report
// steps performance states. Apple's tables are numbered by cluster type:
// the efficiency cores' is 1 and the performance cores' 5 on every chip so
// far; a table is used only if its length matches the number of states,
// and otherwise the one table of that length, if there is exactly one.
func PickTable(kind byte, steps int, tables []FreqTable) []float64 {
	want := 5
	if kind == 'E' {
		want = 1
	}
	var only []float64
	count := 0
	for _, t := range tables {
		mhz := TableMHz(t.Freq)
		if len(mhz) != steps {
			continue
		}
		if t.ID == want {
			return mhz
		}
		only = mhz
		count++
	}
	if count == 1 {
		return only
	}
	return nil
}

// AssignCores maps IOReport's cores, listed in its own order with their
// cluster letters, to logical CPU numbers using the device tree's letter
// for each CPU (types). The n-th core of a letter is the n-th CPU with that
// letter. Without device-tree letters, cores are taken in order. A core
// that cannot be placed maps to -1.
func AssignCores(kinds []byte, types []byte) []int {
	out := make([]int, len(kinds))
	if len(types) == 0 {
		for i := range out {
			out[i] = i
		}
		return out
	}
	queue := map[byte][]int{}
	for cpu, t := range types {
		queue[t] = append(queue[t], cpu)
	}
	for i, k := range kinds {
		q := queue[k]
		if len(q) == 0 {
			out[i] = -1
			continue
		}
		out[i], queue[k] = q[0], q[1:]
	}
	return out
}

// sensorGroup puts an SMC temperature key in a group, by the two-letter
// prefix Apple uses for each part of the machine. Keys outside these
// families have undocumented meanings and are left out.
func sensorGroup(key string) string {
	if len(key) < 2 {
		return ""
	}
	switch key[:2] {
	case "Tp", "Te", "TC", "Tc": // Apple Silicon performance and efficiency cores; Intel CPU
		return metrics.GroupCPU
	case "Tg", "TG":
		return metrics.GroupGPU
	case "TH":
		return metrics.GroupSSD
	case "TB":
		return metrics.GroupBattery
	}
	return ""
}

// sensorPrefixes is every prefix sensorGroup knows, for the probe.
const sensorPrefixes = "TpTeTCTcTgTGTHTB"

var pressureNames = []string{
	metrics.PressureNominal, metrics.PressureModerate, metrics.PressureHeavy,
	metrics.PressureTrapping, metrics.PressureSleeping,
}

func pressureName(level int) string {
	if level < 0 || level >= len(pressureNames) {
		return ""
	}
	return pressureNames[level]
}

// clean keeps SMC key names printable.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return -1
		}
		return r
	}, s)
}
