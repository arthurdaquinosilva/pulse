package linux

import (
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

func withCPUs(t *testing.T, f map[string]string) *Source {
	t.Helper()
	s := NewAt(fixture(t, f))
	if _, err := s.SystemInfo(); err != nil {
		t.Fatal(err)
	}
	if s.ncpu < 2 {
		t.Fatalf("fixture has %d CPUs", s.ncpu)
	}
	return s
}

func TestClocksTimeInState(t *testing.T) {
	f := baseFiles()
	// Listed fastest first, as some drivers do.
	f["sys/devices/system/cpu/cpu0/cpufreq/stats/time_in_state"] = "3600000 100\n2400000 50\n800000 900\n"
	f["sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq"] = "3600000"
	f["sys/devices/system/cpu/cpu1/cpufreq/scaling_cur_freq"] = "1800000"
	c, ok := withCPUs(t, f).Clocks()
	if !ok {
		t.Fatal("no clocks")
	}
	c0 := c.CPUs[0]
	if len(c0.StepsMHz) != 3 || c0.StepsMHz[0] != 800 || c0.Ticks[0] != 900 || c0.StepsMHz[2] != 3600 || c0.MaxMHz != 3600 {
		t.Fatalf("cpu0: %+v", c0)
	}
	if c.CPUs[1].MHz != 1800 || c.CPUs[1].Ticks != nil {
		t.Fatalf("cpu1 gauge: %+v", c.CPUs[1])
	}
}

func TestClocksNone(t *testing.T) {
	if _, ok := withCPUs(t, baseFiles()).Clocks(); ok {
		t.Fatal("clocks reported without cpufreq (a VM)")
	}
}

func TestThermalHwmon(t *testing.T) {
	f := baseFiles()
	f["sys/class/hwmon/hwmon0/name"] = "coretemp"
	f["sys/class/hwmon/hwmon0/temp1_input"] = "61000"
	f["sys/class/hwmon/hwmon0/temp1_label"] = "Package id 0"
	f["sys/class/hwmon/hwmon0/temp2_input"] = "58500"
	f["sys/class/hwmon/hwmon1/name"] = "nvme"
	f["sys/class/hwmon/hwmon1/temp1_input"] = "39850"
	f["sys/class/hwmon/hwmon1/temp2_input"] = "-273150" // absent sensor
	f["sys/class/hwmon/hwmon2/name"] = "thinkpad"
	f["sys/class/hwmon/hwmon2/fan1_input"] = "2900"
	f["sys/class/hwmon/hwmon2/temp1_input"] = "45000"
	f["sys/class/thermal/thermal_zone0/type"] = "x86_pkg_temp" // ignored: hwmon has sensors
	f["sys/class/thermal/thermal_zone0/temp"] = "61000"
	f["sys/devices/system/cpu/cpu0/thermal_throttle/core_throttle_count"] = "3"
	f["sys/devices/system/cpu/cpu1/thermal_throttle/core_throttle_count"] = "4"
	th, ok := withCPUs(t, f).Thermal()
	if !ok || len(th.Sensors) != 4 || len(th.Fans) != 1 {
		t.Fatalf("thermal: %+v", th)
	}
	want := map[string]string{"coretemp Package id 0": "CPU", "coretemp temp2": "CPU", "nvme temp1": "SSD", "thinkpad temp1": "Board"}
	for _, sn := range th.Sensors {
		if want[sn.Name] != sn.Group {
			t.Errorf("%q in group %q", sn.Name, sn.Group)
		}
	}
	if th.Fans[0].RPM != 2900 || th.Fans[0].Name != "thinkpad fan1" {
		t.Errorf("fan: %+v", th.Fans[0])
	}
	if !th.HasThrottles || th.Throttles != 7 || th.Pressure != "" {
		t.Errorf("throttles %d %v, pressure %q", th.Throttles, th.HasThrottles, th.Pressure)
	}
}

// Single-board computers often have thermal zones and no hwmon.
func TestThermalZones(t *testing.T) {
	f := baseFiles()
	f["sys/class/thermal/thermal_zone0/type"] = "cpu-thermal"
	f["sys/class/thermal/thermal_zone0/temp"] = "47236"
	f["sys/class/thermal/thermal_zone1/type"] = "gpu\x1b[31m-thermal"
	f["sys/class/thermal/thermal_zone1/temp"] = "45000"
	th, ok := withCPUs(t, f).Thermal()
	if !ok || len(th.Sensors) != 2 {
		t.Fatalf("thermal: %+v", th)
	}
	if th.Sensors[0].Group != metrics.GroupCPU || th.Sensors[0].Celsius != 47.236 {
		t.Errorf("zone 0: %+v", th.Sensors[0])
	}
	if th.Sensors[1].Name != "gpu[31m-thermal" || th.Sensors[1].Group != metrics.GroupGPU {
		t.Errorf("zone 1 not cleaned or grouped: %+v", th.Sensors[1])
	}
}

func FuzzTimeInState(f *testing.F) {
	f.Add("3600000 100\n800000 900\n")
	f.Fuzz(func(t *testing.T, s string) {
		mhz, ticks := parseTimeInState(s)
		if len(mhz) != len(ticks) {
			t.Fatal("lengths differ")
		}
		for i := 1; i < len(mhz); i++ {
			if mhz[i] < mhz[i-1] {
				t.Fatal("not ascending")
			}
		}
	})
}
