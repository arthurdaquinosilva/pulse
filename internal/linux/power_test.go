package linux

import "testing"

func TestRAPL(t *testing.T) {
	f := baseFiles()
	f["sys/class/powercap/intel-rapl/enabled"] = "1"
	f["sys/class/powercap/intel-rapl:0/name"] = "package-0"
	f["sys/class/powercap/intel-rapl:0/energy_uj"] = "1000000"
	f["sys/class/powercap/intel-rapl:0/max_energy_range_uj"] = "262143328850"
	f["sys/class/powercap/intel-rapl:0:0/name"] = "core"
	f["sys/class/powercap/intel-rapl:0:0/energy_uj"] = "500000"
	f["sys/class/powercap/intel-rapl:0:0/max_energy_range_uj"] = "262143328850"
	f["sys/class/powercap/intel-rapl:0:1/name"] = "uncore"
	f["sys/class/powercap/intel-rapl:0:1/max_energy_range_uj"] = "1"
	// no energy_uj for uncore: unreadable zones are skipped
	root := fixture(t, f)
	s := NewAt(root)
	p, ok := s.Power()
	if !ok || len(p.Domains) != 2 {
		t.Fatalf("got %+v, %v", p, ok)
	}
	if d := p.Domains[0]; d.Name != "Package" || d.Part || d.NJ != 0 {
		t.Fatalf("first reading should start the counter at zero: %+v", d)
	}
	if d := p.Domains[1]; d.Name != "Cores" || !d.Part {
		t.Fatalf("core zone: %+v", d)
	}

	writeFile(t, root, "sys/class/powercap/intel-rapl:0/energy_uj", "3500000")
	p, _ = s.Power()
	if p.Domains[0].NJ != 2_500_000_000 {
		t.Fatalf("2.5 J expected, got %d nJ", p.Domains[0].NJ)
	}

	// The counter wraps at max_energy_range_uj.
	writeFile(t, root, "sys/class/powercap/intel-rapl:0/max_energy_range_uj", "4000000")
	s2 := NewAt(root)
	s2.Power() // last = 3.5 J
	writeFile(t, root, "sys/class/powercap/intel-rapl:0/energy_uj", "500000")
	p, _ = s2.Power()
	if p.Domains[0].NJ != 1_000_000_000 { // 0.5 J to the wrap + 0.5 J after
		t.Fatalf("wrap: got %d nJ", p.Domains[0].NJ)
	}
}

func TestRAPLUnreadable(t *testing.T) {
	f := baseFiles()
	f["sys/class/powercap/intel-rapl:0/name"] = "package-0"
	s := NewAt(fixture(t, f))
	if _, ok := s.Power(); ok {
		t.Fatal("no readable zone should mean no power")
	}
}

func TestAMDGPU(t *testing.T) {
	f := baseFiles()
	f["sys/class/drm/card0-DP-1/status"] = "connected"
	f["sys/class/drm/card1/device/gpu_busy_percent"] = "37\n"
	f["sys/class/drm/card1/device/mem_info_vram_used"] = "1073741824\n"
	s := NewAt(fixture(t, f))
	g, ok := s.GPU()
	if !ok || g.Util != 0.37 || g.MemUsed != 1<<30 || g.Name != "AMD GPU" {
		t.Fatalf("got %+v, %v", g, ok)
	}
}
