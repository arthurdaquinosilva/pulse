//go:build darwin

package darwin

import (
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// A download must count while its connection is open, not only once it
// closes.
//
//	PULSE_REAL=1 go test ./internal/darwin -run TestLiveTraffic -v
func TestLiveTraffic(t *testing.T) {
	if os.Getenv("PULSE_REAL") == "" {
		t.Skip("set PULSE_REAL=1 to download 4 MB")
	}
	s := New()
	before, ok := s.traffic()
	if !ok {
		t.Skip("no NetworkStatistics here")
	}
	const size = 4_000_000
	resp, err := http.Get("https://speed.cloudflare.com/__down?bytes=8000000")
	if err != nil {
		t.Skip(err)
	}
	defer resp.Body.Close()
	if _, err := io.CopyN(io.Discard, resp.Body, size); err != nil {
		t.Fatal(err)
	}
	after, _ := s.traffic() // the connection is still open
	if d := uint64(after[os.Getpid()].rx) - uint64(before[os.Getpid()].rx); d < size {
		t.Errorf("counted %d bytes after reading %d", d, size)
	}
}

// Bytes this process sends itself over loopback must not count as traffic.
func TestTrafficExcludesLoopback(t *testing.T) {
	s := New()
	before, ok := s.traffic()
	if !ok {
		t.Skip("no NetworkStatistics here")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	const size = 8 << 20
	go func() {
		if c, err := ln.Accept(); err == nil {
			_, _ = c.Write(make([]byte, size))
			c.Close()
		}
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(io.Discard, c); err != nil || n != size {
		t.Fatalf("read %d bytes: %v", n, err)
	}
	c.Close()
	time.Sleep(200 * time.Millisecond)
	after, _ := s.traffic()
	if d := uint64(after[os.Getpid()].rx) - uint64(before[os.Getpid()].rx); d > size/8 {
		t.Errorf("%d bytes of loopback counted as traffic", d)
	}
}
