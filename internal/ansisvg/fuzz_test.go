package ansisvg

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// FuzzRender checks that any terminal frame, however malformed its escape
// sequences, renders without panicking into well-formed XML.
func FuzzRender(f *testing.F) {
	f.Add("\x1b[38;2;192;202;245mhello\x1b[0m ━━━ ▁▂▃█ ╭─╮\n│ <&> │\n╰─╯")
	f.Add("\x1b[48;2;1;2;3m\x1b[1m\x1b[")
	f.Add("\x1b[38;5;300m\x1b[38;2;999;0m")
	f.Add("\t\r\x00\xff")
	f.Fuzz(func(t *testing.T, frame string) {
		svg := Render(frame, Options{Title: "fuzz <&>"})
		d := xml.NewDecoder(strings.NewReader(svg))
		for {
			_, err := d.Token()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatalf("invalid SVG for %q: %v", frame, err)
			}
		}
	})
}
