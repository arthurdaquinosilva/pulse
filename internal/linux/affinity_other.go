//go:build !linux

package linux

// schedAffinity is unavailable off Linux; the package still builds there so
// its fixture-based tests run on any OS.
func schedAffinity() int { return 0 }
