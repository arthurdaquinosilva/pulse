package format

import (
	"reflect"
	"testing"
	"time"
)

func TestBytes(t *testing.T) {
	cases := map[uint64]string{0: "0 B", 512: "512 B", 1536: "1.50 KiB", 10 << 20: "10.0 MiB", 16 << 30: "16.0 GiB", 300 << 30: "300 GiB"}
	for in, want := range cases {
		if got := Bytes(in); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestBytesShort(t *testing.T) {
	cases := map[uint64]string{100: "100B", 1536: "1.5K", 50 << 20: "50M", 8 << 30: "8.0G"}
	for in, want := range cases {
		if got := BytesShort(in); got != want {
			t.Errorf("BytesShort(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestCount(t *testing.T) {
	cases := map[float64]string{0: "0", 7: "7", 2.5: "2.5", 950: "950", 12345: "12.3k", 4.1e6: "4.10M", 2e9: "2.00G"}
	for in, want := range cases {
		if got := Count(in); got != want {
			t.Errorf("Count(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestCPUTime(t *testing.T) {
	cases := map[time.Duration]string{
		3250 * time.Millisecond:                      "0:03.25",
		12*time.Minute + 34560*time.Millisecond:      "12:34.56",
		3*time.Hour + 12*time.Minute + 7*time.Second: "3h12:07",
	}
	for in, want := range cases {
		if got := CPUTime(in); got != want {
			t.Errorf("CPUTime(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestUptime(t *testing.T) {
	if got := Uptime(50*time.Hour + 30*time.Minute); got != "2d 2h" {
		t.Errorf("got %q", got)
	}
	if got := Uptime(90 * time.Second); got != "1m" {
		t.Errorf("got %q", got)
	}
}

func TestWrap(t *testing.T) {
	got := Wrap("the quick brown fox jumps", 10)
	want := []string{"the quick", "brown fox", "jumps"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	got = Wrap("/a/very/long/path/name", 8)
	if !reflect.DeepEqual(got, []string{"/a/very/", "long/pat", "h/name"}) {
		t.Errorf("hard break: got %q", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("hello world", 6); got != "hello…" {
		t.Errorf("got %q", got)
	}
	if got := Truncate("hi", 6); got != "hi" {
		t.Errorf("got %q", got)
	}
}
