package linux

import (
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Clocks implements metrics.ClocksReader from cpufreq:
//
//	/sys/devices/system/cpu/cpuN/cpufreq/stats/time_in_state   "kHz 10ms-ticks" per line, cumulative
//	/sys/devices/system/cpu/cpuN/cpufreq/scaling_cur_freq       the current speed, kHz
//	/sys/devices/system/cpu/cpuN/cpufreq/cpuinfo_max_freq       the fastest, kHz
//
// time_in_state needs CONFIG_CPU_FREQ_STAT; without it only the current
// speed is known. Virtual machines usually have no cpufreq at all.
func (s *Source) Clocks() (metrics.ClocksRaw, bool) {
	out := metrics.ClocksRaw{CPUs: make([]metrics.CPUClockRaw, s.ncpu)}
	found := false
	for cpu := 0; cpu < s.ncpu; cpu++ {
		c := &out.CPUs[cpu]
		c.MaxMHz = float64(atou(s.readTrim(s.cpuDir(cpu, "cpufreq", "cpuinfo_max_freq")...))) / 1000
		if steps, ticks := parseTimeInState(s.read(s.cpuDir(cpu, "cpufreq", "stats", "time_in_state")...)); len(steps) > 1 {
			c.StepsMHz, c.Ticks = steps, ticks
			found = true
			continue
		}
		if khz := atou(s.readTrim(s.cpuDir(cpu, "cpufreq", "scaling_cur_freq")...)); khz > 0 {
			c.MHz = float64(khz) / 1000
			found = true
		}
	}
	return out, found
}

// parseTimeInState reads cpufreq's time_in_state, slowest step first.
func parseTimeInState(s string) (mhz []float64, ticks []uint64) {
	type row struct {
		khz, t uint64
	}
	var rows []row
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		khz, err1 := strconv.ParseUint(f[0], 10, 64)
		t, err2 := strconv.ParseUint(f[1], 10, 64)
		if err1 != nil || err2 != nil || khz == 0 {
			continue
		}
		rows = append(rows, row{khz, t})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].khz < rows[j].khz })
	for _, r := range rows {
		mhz = append(mhz, float64(r.khz)/1000)
		ticks = append(ticks, r.t)
	}
	return mhz, ticks
}

// Thermal implements metrics.ThermalReader from hwmon (temp*_input in
// millidegrees, fan*_input in rpm), falling back to thermal zones on boards
// without hwmon temperatures, and the CPUs' thermal_throttle counters.
// Linux publishes no overall verdict like macOS's thermal pressure.
func (s *Source) Thermal() (metrics.ThermalRaw, bool) {
	var out metrics.ThermalRaw
	base := path.Join("sys", "class", "hwmon")
	entries, _ := os.ReadDir(s.path(base))
	for _, e := range entries {
		dir := path.Join(base, e.Name())
		chip := clean(s.readTrim(dir, "name"))
		files, _ := os.ReadDir(s.path(dir))
		for _, f := range files {
			n := f.Name()
			switch {
			case strings.HasPrefix(n, "temp") && strings.HasSuffix(n, "_input"):
				raw, err := strconv.ParseInt(s.readTrim(dir, n), 10, 64)
				c := float64(raw) / 1000
				if err != nil || c <= 0 || c >= 150 {
					continue
				}
				idx := strings.TrimSuffix(n, "_input")
				label := clean(s.readTrim(dir, idx+"_label"))
				name := chip + " " + idx
				if label != "" {
					name = chip + " " + label
				}
				out.Sensors = append(out.Sensors, metrics.Sensor{Name: name, Group: hwmonGroup(chip), Celsius: c})
			case strings.HasPrefix(n, "fan") && strings.HasSuffix(n, "_input"):
				idx := strings.TrimSuffix(n, "_input")
				rpm := atou(s.readTrim(dir, n))
				label := clean(s.readTrim(dir, idx+"_label"))
				if label == "" {
					label = chip + " " + idx
				}
				out.Fans = append(out.Fans, metrics.Fan{Name: label, RPM: float64(rpm),
					MinRPM: float64(atou(s.readTrim(dir, idx+"_min"))), MaxRPM: float64(atou(s.readTrim(dir, idx+"_max")))})
			}
		}
	}
	if len(out.Sensors) == 0 {
		zones, _ := os.ReadDir(s.path("sys", "class", "thermal"))
		for _, z := range zones {
			if !strings.HasPrefix(z.Name(), "thermal_zone") {
				continue
			}
			dir := path.Join("sys", "class", "thermal", z.Name())
			raw, err := strconv.ParseInt(s.readTrim(dir, "temp"), 10, 64)
			c := float64(raw) / 1000
			if err != nil || c <= 0 || c >= 150 {
				continue
			}
			typ := clean(s.readTrim(dir, "type"))
			out.Sensors = append(out.Sensors, metrics.Sensor{Name: typ, Group: zoneGroup(typ), Celsius: c})
		}
	}
	sort.SliceStable(out.Sensors, func(i, j int) bool { return out.Sensors[i].Name < out.Sensors[j].Name })
	for cpu := 0; cpu < s.ncpu; cpu++ {
		if v := s.readTrim(s.cpuDir(cpu, "thermal_throttle", "core_throttle_count")...); v != "" {
			out.Throttles += atou(v)
			out.HasThrottles = true
		}
	}
	return out, len(out.Sensors) > 0 || len(out.Fans) > 0 || out.HasThrottles
}

// hwmonGroup puts a hwmon chip in a group by its driver name.
func hwmonGroup(chip string) string {
	switch {
	case chip == "coretemp" || chip == "k10temp" || chip == "zenpower" || strings.HasPrefix(chip, "cpu"):
		return metrics.GroupCPU
	case chip == "amdgpu" || chip == "nouveau" || chip == "radeon" || chip == "i915" || chip == "xe":
		return metrics.GroupGPU
	case chip == "nvme" || chip == "drivetemp":
		return metrics.GroupSSD
	case strings.HasPrefix(chip, "BAT") || chip == "battery":
		return metrics.GroupBattery
	}
	return metrics.GroupBoard
}

// zoneGroup puts a thermal zone in a group by its type.
func zoneGroup(typ string) string {
	t := strings.ToLower(typ)
	switch {
	case strings.Contains(t, "cpu") || strings.Contains(t, "x86_pkg") || strings.Contains(t, "soc"):
		return metrics.GroupCPU
	case strings.Contains(t, "gpu"):
		return metrics.GroupGPU
	case strings.Contains(t, "batt"):
		return metrics.GroupBattery
	}
	return metrics.GroupBoard
}

// clean keeps labels from sysfs printable: drivers write them, and a
// malicious module or a FUSE mount in a fixture should not drive the
// terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}
