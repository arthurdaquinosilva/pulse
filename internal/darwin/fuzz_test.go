//go:build darwin

package darwin

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// FuzzParseProcArgs feeds arbitrary kern.procargs2 buffers to the parser.
// The buffer comes from the kernel, but its contents (argv, environment)
// are chosen by whoever started the process.
func FuzzParseProcArgs(f *testing.F) {
	raw := func(argc uint32, rest string) []byte {
		b := binary.LittleEndian.AppendUint32(nil, argc)
		return append(b, rest...)
	}
	f.Add(raw(2, "/bin/ls\x00\x00\x00ls\x00-la\x00PATH=/bin\x00"))
	f.Add(raw(1, "x"))
	f.Add(raw(65536, "/a\x00b\x00"))
	f.Add([]byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		args := ParseProcArgs(b)
		if len(b) >= 4 && len(args) > int(binary.LittleEndian.Uint32(b[:4])) {
			t.Fatalf("%d args, argc says %d", len(args), binary.LittleEndian.Uint32(b[:4]))
		}
		for _, a := range args {
			if !bytes.Contains(b, []byte(a)) {
				t.Fatalf("arg %q not in input", a)
			}
		}
	})
}
