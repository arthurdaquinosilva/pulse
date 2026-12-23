package metrics

// Registers is the register set the instruction set gives one hardware
// thread: what a program can name. Cores hold several times more physical
// registers for renaming, but no OS interface reports how many.
type Registers struct {
	General     int    `json:"general"`      // general-purpose registers
	GeneralBits int    `json:"general_bits"` // width of each
	Vector      int    `json:"vector"`       // vector (or floating-point) registers
	VectorBits  int    `json:"vector_bits"`  // width of each
	VectorISA   string `json:"vector_isa"`   // "NEON", "SSE", "AVX", "AVX-512", "FP"
}

// Bytes is the size of one hardware thread's register set.
func (r Registers) Bytes() uint64 {
	return uint64(r.General*r.GeneralBits+r.Vector*r.VectorBits) / 8
}

// RegistersOf returns the register set of an architecture, under either its
// kernel or its Go name; zero if unknown. The AVX flags matter only on x86,
// where each extension widens the same registers.
func RegistersOf(arch string, avx, avx512 bool) Registers {
	switch arch {
	case "arm64", "aarch64":
		return Registers{General: 31, GeneralBits: 64, Vector: 32, VectorBits: 128, VectorISA: "NEON"}
	case "x86_64", "amd64":
		r := Registers{General: 16, GeneralBits: 64, Vector: 16, VectorBits: 128, VectorISA: "SSE"}
		switch {
		case avx512:
			r.Vector, r.VectorBits, r.VectorISA = 32, 512, "AVX-512"
		case avx:
			r.VectorBits, r.VectorISA = 256, "AVX"
		}
		return r
	case "riscv64":
		// x0 is wired to zero, so 31 hold data.
		return Registers{General: 31, GeneralBits: 64, Vector: 32, VectorBits: 64, VectorISA: "FP"}
	}
	return Registers{}
}
