package linux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	root := t.TempDir()
	s := NewAt(root)

	if why, fix := s.Explain("pressure"); !strings.Contains(why, "CONFIG_PSI") || fix == "" {
		t.Errorf("pressure: %q %q", why, fix)
	}
	if why, _ := s.Explain("power"); !strings.Contains(why, "no /sys/class/powercap") {
		t.Errorf("power without powercap: %q", why)
	}
	if why, _ := s.Explain("gpu"); !strings.Contains(why, "no GPU driver") {
		t.Errorf("gpu without drm: %q", why)
	}

	// An Intel GPU: found, but not one pulse can read.
	drv := filepath.Join(root, "sys", "bus", "pci", "drivers", "i915")
	dev := filepath.Join(root, "sys", "class", "drm", "card0", "device")
	os.MkdirAll(drv, 0o755)
	os.MkdirAll(dev, 0o755)
	os.MkdirAll(filepath.Join(root, "sys", "class", "drm", "card0-DP-1"), 0o755)
	if err := os.Symlink(drv, filepath.Join(dev, "driver")); err != nil {
		t.Fatal(err)
	}
	if why, _ := s.Explain("gpu"); !strings.Contains(why, "card0 (i915)") || strings.Contains(why, "DP-1") {
		t.Errorf("gpu with i915: %q", why)
	}

	// RAPL present but root-only.
	zone := filepath.Join(root, "sys", "class", "powercap", "intel-rapl:0")
	os.MkdirAll(zone, 0o755)
	writeFile(t, zone, "name", "package-0\n")
	writeFile(t, zone, "energy_uj", "123\n")
	os.Chmod(filepath.Join(zone, "energy_uj"), 0)
	if os.Geteuid() != 0 {
		if why, fix := s.Explain("power"); !strings.Contains(why, "only by root") || fix == "" {
			t.Errorf("power without permission: %q %q", why, fix)
		}
	}
}
