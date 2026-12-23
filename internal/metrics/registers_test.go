package metrics

import "testing"

func TestRegistersOf(t *testing.T) {
	for _, c := range []struct {
		arch        string
		avx, avx512 bool
		want        uint64
	}{
		{"arm64", false, false, 31*8 + 32*16},
		{"aarch64", false, false, 31*8 + 32*16},
		{"x86_64", false, false, 16*8 + 16*16},
		{"x86_64", true, false, 16*8 + 16*32},
		{"x86_64", true, true, 16*8 + 32*64},
		{"mips", false, false, 0},
	} {
		if got := RegistersOf(c.arch, c.avx, c.avx512).Bytes(); got != c.want {
			t.Errorf("%s avx=%v avx512=%v: %d bytes, want %d", c.arch, c.avx, c.avx512, got, c.want)
		}
	}
}
