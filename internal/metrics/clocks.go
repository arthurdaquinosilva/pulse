package metrics

import "sort"

// ------------------------------------------------------------- clocks ---
//
// A modern CPU core changes speed many times a second (DVFS: dynamic voltage
// and frequency scaling). Like CPU time, the kernel or firmware reports this
// as cumulative counters: how long the core has spent at each speed step.
// The Sampler diffs two readings to get the average clock over the interval
// and the share of time at each step.

// ClocksReader reports how fast each logical CPU has been running.
type ClocksReader interface {
	Clocks() (ClocksRaw, bool)
}

// ClocksRaw holds one entry per logical CPU, indexed by CPU number. A
// source fills Steps and Ticks when it has residency counters (macOS
// IOReport, Linux cpufreq stats), and only MHz when it has just the
// current speed (Linux scaling_cur_freq).
type ClocksRaw struct {
	CPUs []CPUClockRaw
}

// CPUClockRaw is one logical CPU's clock counters.
type CPUClockRaw struct {
	StepsMHz []float64 // the speed of each step, ascending; shared by a cluster's CPUs
	Ticks    []uint64  // cumulative time at each step (any unit), same length as StepsMHz
	MHz      float64   // the current speed, for sources without residency counters
	MaxMHz   float64   // the fastest the CPU can run; 0 if unknown
}

// ClocksSnapshot is the average clock speed over the last interval.
type ClocksSnapshot struct {
	CPUs     []CPUClock     `json:"cpus"`     // indexed by logical CPU
	Clusters []ClusterClock `json:"clusters"` // in SystemInfo.Clusters order
}

// CPUClock is one logical CPU's average speed while it was running. A CPU
// that was idle for the whole interval has MHz 0.
type CPUClock struct {
	MHz    float64 `json:"frequency_mhz"`
	MaxMHz float64 `json:"max_frequency_mhz"`
}

// ClusterClock summarises a cluster: its average speed weighted by how
// long each core ran, and the share of running time spent at each step.
type ClusterClock struct {
	Name   string      `json:"name"`
	MHz    float64     `json:"frequency_mhz"`
	MaxMHz float64     `json:"max_frequency_mhz"`
	MinMHz float64     `json:"min_frequency_mhz"` // the slowest step, 0 if unknown
	Steps  []ClockStep `json:"steps,omitempty"`   // empty without residency counters
}

// ClockStep is one speed step and the share of the cluster's running time
// spent at it over the interval.
type ClockStep struct {
	MHz   float64 `json:"frequency_mhz"`
	Share float64 `json:"share_ratio"`
}

// Fraction returns the cluster's average speed as a fraction of its
// maximum, or 0 when either is unknown.
func (c ClusterClock) Fraction() float64 {
	if c.MaxMHz <= 0 {
		return 0
	}
	return clamp01(c.MHz / c.MaxMHz)
}

func (s *Sampler) clocksSnap(c ClocksRaw) *ClocksSnapshot {
	out := &ClocksSnapshot{CPUs: make([]CPUClock, len(c.CPUs))}
	busy := make([]float64, len(c.CPUs)) // running time this interval, for weighting
	type steps struct {
		mhz   []float64
		ticks []uint64
	}
	agg := make([]*steps, len(s.info.Clusters))
	for i, cpu := range c.CPUs {
		out.CPUs[i].MaxMHz = cpu.MaxMHz
		if cpu.MaxMHz == 0 && len(cpu.StepsMHz) > 0 {
			out.CPUs[i].MaxMHz = cpu.StepsMHz[len(cpu.StepsMHz)-1]
		}
		if len(cpu.Ticks) == 0 || len(cpu.Ticks) != len(cpu.StepsMHz) {
			out.CPUs[i].MHz, busy[i] = cpu.MHz, 1
			continue
		}
		var prev []uint64
		if i < len(s.prevClocks.CPUs) {
			prev = s.prevClocks.CPUs[i].Ticks
		}
		if len(prev) != len(cpu.Ticks) {
			continue // no baseline yet
		}
		var sum, weighted float64
		d := make([]uint64, len(cpu.Ticks))
		for k := range cpu.Ticks {
			d[k] = delta(cpu.Ticks[k], prev[k])
			sum += float64(d[k])
			weighted += float64(d[k]) * cpu.StepsMHz[k]
		}
		if sum > 0 {
			out.CPUs[i].MHz, busy[i] = weighted/sum, sum
		}
		if ci := s.clusterOf(i); ci >= 0 {
			if agg[ci] == nil {
				agg[ci] = &steps{mhz: cpu.StepsMHz, ticks: make([]uint64, len(d))}
			}
			if len(agg[ci].ticks) == len(d) {
				for k := range d {
					agg[ci].ticks[k] += d[k]
				}
			}
		}
	}
	for ci, cl := range s.info.Clusters {
		cc := ClusterClock{Name: cl.Name}
		var w, sum float64
		for _, cpu := range cl.CPUs {
			if cpu >= len(out.CPUs) {
				continue
			}
			cc.MaxMHz = max(cc.MaxMHz, out.CPUs[cpu].MaxMHz)
			if out.CPUs[cpu].MHz > 0 {
				sum += out.CPUs[cpu].MHz * busy[cpu]
				w += busy[cpu]
			}
		}
		if w > 0 {
			cc.MHz = sum / w
		}
		if a := agg[ci]; a != nil {
			cc.MinMHz = a.mhz[0]
			var total uint64
			for _, t := range a.ticks {
				total += t
			}
			for k, t := range a.ticks {
				share := 0.0
				if total > 0 {
					share = float64(t) / float64(total)
				}
				cc.Steps = append(cc.Steps, ClockStep{MHz: a.mhz[k], Share: share})
			}
		}
		out.Clusters = append(out.Clusters, cc)
	}
	s.prevClocks = c
	return out
}

func (s *Sampler) clusterOf(cpu int) int {
	if cpu < len(s.info.CPUCluster) {
		return s.info.CPUCluster[cpu]
	}
	return -1
}

// ------------------------------------------------------------ thermal ---

// ThermalReader reports temperatures, fans and the operating system's
// verdict on thermal pressure. All are gauges.
type ThermalReader interface {
	Thermal() (ThermalRaw, bool)
}

// ThermalRaw is one reading of the machine's thermal state.
type ThermalRaw struct {
	// Pressure is the OS's own verdict, one of the Pressure* constants, or
	// "" when the OS does not publish one.
	Pressure string
	// Throttles counts thermal throttling events since boot, summed over
	// CPUs (Linux thermal_throttle), when HasThrottles is set.
	Throttles    uint64
	HasThrottles bool
	Sensors      []Sensor
	Fans         []Fan
}

// Thermal pressure levels, from macOS's thermal notification
// (NSProcessInfo.thermalState plus the two levels beyond it).
const (
	PressureNominal  = "nominal"
	PressureModerate = "moderate"
	PressureHeavy    = "heavy"
	PressureTrapping = "trapping"
	PressureSleeping = "sleeping"
)

// Sensor is one temperature sensor.
type Sensor struct {
	Name    string  `json:"name"`  // the hardware's own label, e.g. "Tp05", "Package id 0"
	Group   string  `json:"group"` // one of the Group* constants
	Celsius float64 `json:"temperature_celsius"`
}

// Sensor groups, so different machines can be summarised the same way.
const (
	GroupCPU     = "CPU"
	GroupGPU     = "GPU"
	GroupSSD     = "SSD"
	GroupBattery = "Battery"
	GroupBoard   = "Board"
)

// Fan is one fan's speed.
type Fan struct {
	Name   string  `json:"name"`
	RPM    float64 `json:"speed_rpm"`
	MinRPM float64 `json:"min_speed_rpm"` // 0 if unknown
	MaxRPM float64 `json:"max_speed_rpm"` // 0 if unknown
}

// Fraction returns how fast the fan spins within its range, 0–1, or -1
// when the range is unknown.
func (f Fan) Fraction() float64 {
	if f.MaxRPM <= f.MinRPM {
		return -1
	}
	return clamp01((f.RPM - f.MinRPM) / (f.MaxRPM - f.MinRPM))
}

// ThermalSnapshot is the thermal state, with sensors summarised by group.
type ThermalSnapshot struct {
	Pressure      string        `json:"pressure,omitempty"`
	ThrottlesPerS *float64      `json:"throttles_ps,omitempty"` // throttling events per second; nil without counters (macOS)
	Groups        []SensorGroup `json:"groups"`
	Sensors       []Sensor      `json:"sensors"`
	Fans          []Fan         `json:"fans"`
}

// SensorGroup summarises the sensors of one group.
type SensorGroup struct {
	Name    string  `json:"name"`
	Max     float64 `json:"max_celsius"`
	Mean    float64 `json:"mean_celsius"`
	Sensors int     `json:"sensors"`
}

// Hottest returns the hottest group, if any.
func (t *ThermalSnapshot) Hottest() (SensorGroup, bool) {
	var best SensorGroup
	for _, g := range t.Groups {
		if g.Max > best.Max {
			best = g
		}
	}
	return best, best.Sensors > 0
}

// Group returns the named group, if it has sensors.
func (t *ThermalSnapshot) Group(name string) (SensorGroup, bool) {
	for _, g := range t.Groups {
		if g.Name == name {
			return g, true
		}
	}
	return SensorGroup{}, false
}

// groupOrder is how groups are listed: the parts people ask about first.
var groupOrder = map[string]int{GroupCPU: 0, GroupGPU: 1, GroupSSD: 2, GroupBattery: 3, GroupBoard: 4}

func (s *Sampler) thermalSnap(t ThermalRaw, dt float64) *ThermalSnapshot {
	out := &ThermalSnapshot{Pressure: t.Pressure, Sensors: t.Sensors, Fans: t.Fans}
	if out.Sensors == nil {
		out.Sensors = []Sensor{}
	}
	if out.Fans == nil {
		out.Fans = []Fan{}
	}
	if t.HasThrottles {
		r := 0.0
		if s.prevThermal.HasThrottles && dt > 0 {
			r = rate(t.Throttles, s.prevThermal.Throttles, dt)
		}
		out.ThrottlesPerS = &r
	}
	s.prevThermal = t
	byName := map[string]*SensorGroup{}
	for _, sn := range t.Sensors {
		g, ok := byName[sn.Group]
		if !ok {
			g = &SensorGroup{Name: sn.Group}
			byName[sn.Group] = g
		}
		g.Max = max(g.Max, sn.Celsius)
		g.Mean += sn.Celsius
		g.Sensors++
	}
	for _, g := range byName {
		g.Mean /= float64(g.Sensors)
		out.Groups = append(out.Groups, *g)
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		a, aok := groupOrder[out.Groups[i].Name]
		b, bok := groupOrder[out.Groups[j].Name]
		if !aok {
			a = len(groupOrder)
		}
		if !bok {
			b = len(groupOrder)
		}
		if a != b {
			return a < b
		}
		return out.Groups[i].Name < out.Groups[j].Name
	})
	if out.Groups == nil {
		out.Groups = []SensorGroup{}
	}
	return out
}
