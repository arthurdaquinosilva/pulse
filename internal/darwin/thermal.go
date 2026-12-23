//go:build darwin

package darwin

/*
#include <stdlib.h>
#include "probe.h"
*/
import "C"

import (
	"unsafe"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// clockState is what Clocks learns on its first call and keeps.
type clockState struct {
	tried  bool
	cpuOf  []int       // IOReport core index -> logical CPU, -1 if unplaced
	tables [][]float64 // per IOReport core: the MHz of each step
	buf    []C.pl_clock_core
	ncpu   int
}

// Clocks implements metrics.ClocksReader from IOReport's per-core
// performance-state residency and the power manager's frequency tables.
func (s *Source) Clocks() (metrics.ClocksRaw, bool) {
	st := &s.clocks
	if !st.tried {
		st.tried = true
		st.buf = make([]C.pl_clock_core, 256)
		st.ncpu = int(sysctlU64("hw.logicalcpu"))
	}
	n := int(C.pl_clocks_read(&st.buf[0], C.int(len(st.buf))))
	if n <= 0 || st.ncpu <= 0 {
		return metrics.ClocksRaw{}, false
	}
	if st.cpuOf == nil {
		kinds := make([]byte, n)
		for i := range n {
			kinds[i] = byte(st.buf[i].kind)
		}
		types, _ := deviceTreeClusters(st.ncpu)
		st.cpuOf = AssignCores(kinds, types)
		var raw [64]C.pl_freq_table
		nt := int(C.pl_freq_tables(&raw[0], C.int(len(raw))))
		tables := make([]FreqTable, 0, max(nt, 0))
		for i := range max(nt, 0) {
			t := FreqTable{ID: int(raw[i].id)}
			for k := range int(raw[i].n) {
				t.Freq = append(t.Freq, uint32(raw[i].freq[k]))
			}
			tables = append(tables, t)
		}
		st.tables = make([][]float64, n)
		for i := range n {
			st.tables[i] = PickTable(kinds[i], int(st.buf[i].nsteps), tables)
		}
	}
	out := metrics.ClocksRaw{CPUs: make([]metrics.CPUClockRaw, st.ncpu)}
	found := false
	for i := range min(n, len(st.cpuOf)) {
		cpu, mhz := st.cpuOf[i], st.tables[i]
		c := &st.buf[i]
		if cpu < 0 || cpu >= st.ncpu || mhz == nil || int(c.nsteps) != len(mhz) {
			continue
		}
		ticks := make([]uint64, len(mhz))
		for k := range ticks {
			ticks[k] = uint64(c.ticks[k])
		}
		out.CPUs[cpu] = metrics.CPUClockRaw{StepsMHz: mhz, Ticks: ticks, MaxMHz: mhz[len(mhz)-1]}
		found = true
	}
	return out, found
}

// Thermal implements metrics.ThermalReader from the SMC and the system's
// thermal pressure notification.
func (s *Source) Thermal() (metrics.ThermalRaw, bool) {
	var out metrics.ThermalRaw
	out.Pressure = pressureName(int(C.pl_thermal_pressure()))
	var sensors [512]C.pl_sensor
	prefixes := C.CString(sensorPrefixes)
	n := int(C.pl_sensors_read(prefixes, &sensors[0], C.int(len(sensors))))
	C.free(unsafe.Pointer(prefixes))
	for i := range max(n, 0) {
		key := clean(C.GoString(&sensors[i].key[0]))
		if g := sensorGroup(key); g != "" {
			out.Sensors = append(out.Sensors, metrics.Sensor{Name: key, Group: g, Celsius: float64(sensors[i].celsius)})
		}
	}
	var fans [10]C.pl_fan
	for i := range max(int(C.pl_fans_read(&fans[0], C.int(len(fans)))), 0) {
		name := "Fan"
		if i > 0 {
			name = "Fan " + string(rune('1'+i))
		}
		out.Fans = append(out.Fans, metrics.Fan{Name: name, RPM: float64(fans[i].rpm),
			MinRPM: float64(fans[i].min_rpm), MaxRPM: float64(fans[i].max_rpm)})
	}
	return out, out.Pressure != "" || len(out.Sensors) > 0 || len(out.Fans) > 0
}
