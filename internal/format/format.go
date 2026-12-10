// Package format renders numbers for humans: bytes, rates, durations.
//
// Byte quantities use binary (IEC) units — 1 KiB = 1024 B — because that is
// how memory is actually organised (pages, cache lines and DIMMs all come in
// powers of two).
package format

import (
	"fmt"
	"math"
	"strings"
	"time"
)

var iec = []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
var short = []string{"B", "K", "M", "G", "T", "P"}

func scale(b float64) (float64, int) {
	i := 0
	for b >= 1024 && i < len(iec)-1 {
		b /= 1024
		i++
	}
	return b, i
}

func num(v float64) string {
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

// Bytes formats with IEC units: "1.50 GiB", "12.3 MiB", "512 B".
func Bytes(b uint64) string { return BytesF(float64(b)) }

// BytesF is Bytes for floating-point values.
func BytesF(b float64) string {
	if b < 0 || math.IsNaN(b) {
		b = 0
	}
	v, i := scale(b)
	if i == 0 {
		return fmt.Sprintf("%.0f B", v)
	}
	return num(v) + " " + iec[i]
}

// BytesShort formats compactly for tables: "1.5G", "12M", "512B".
func BytesShort(b uint64) string {
	v, i := scale(float64(b))
	if i == 0 {
		return fmt.Sprintf("%dB", b)
	}
	if v >= 10 {
		return fmt.Sprintf("%.0f%s", v, short[i])
	}
	return fmt.Sprintf("%.1f%s", v, short[i])
}

// Rate formats bytes per second: "3.20 MiB/s".
func Rate(bps float64) string { return BytesF(bps) + "/s" }

// RateShort formats bytes per second compactly: "3.2M/s".
func RateShort(bps float64) string {
	if bps < 1 {
		return "0"
	}
	return BytesShort(uint64(bps)) + "/s"
}

// Count formats large counts with SI suffixes: "950", "12.3k", "4.10M".
func Count(v float64) string {
	if v < 0 || math.IsNaN(v) {
		v = 0
	}
	switch {
	case v >= 1e12:
		return num(v/1e12) + "T"
	case v >= 1e9:
		return num(v/1e9) + "G"
	case v >= 1e6:
		return num(v/1e6) + "M"
	case v >= 1e4:
		return num(v/1e3) + "k"
	case v >= 100 || v == math.Trunc(v):
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

// Percent formats a 0–100 value: "7.3%", "42%", "100%".
func Percent(p float64) string {
	if p < 0 || math.IsNaN(p) {
		p = 0
	}
	if p < 10 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// Uptime formats a long duration coarsely: "3d 4h", "5h 12m", "42m", "9s".
func Uptime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	case mins > 0:
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

// CPUTime formats accumulated CPU time like htop's TIME+ column:
// "0:03.25" (m:ss.cc), "12:34.56", or "3h12:07" once it passes an hour.
func CPUTime(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d >= time.Hour {
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		s := int(d.Seconds()) % 60
		return fmt.Sprintf("%dh%02d:%02d", h, m, s)
	}
	m := int(d.Minutes())
	s := d.Seconds() - float64(m*60)
	return fmt.Sprintf("%d:%05.2f", m, s)
}

// Ago formats how long ago t happened relative to now: "just now", "3m ago".
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	if d < 2*time.Second {
		return "just now"
	}
	return Uptime(d) + " ago"
}

// Truncate shortens plain (non-ANSI) text to w cells with an ellipsis.
func Truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}

// Wrap splits plain text into lines of at most w runes, breaking on spaces
// when possible and hard-breaking very long words (paths, hashes).
func Wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		cur := ""
		for _, word := range words {
			for len([]rune(word)) > w {
				if cur != "" {
					lines = append(lines, cur)
					cur = ""
				}
				r := []rune(word)
				lines = append(lines, string(r[:w]))
				word = string(r[w:])
			}
			switch {
			case cur == "":
				cur = word
			case len([]rune(cur))+1+len([]rune(word)) <= w:
				cur += " " + word
			default:
				lines = append(lines, cur)
				cur = word
			}
		}
		if cur != "" {
			lines = append(lines, cur)
		}
	}
	return lines
}
