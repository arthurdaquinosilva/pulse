package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

type explainingFake struct{ *metricstest.Fake }

func (explainingFake) Explain(topic string) (string, string) {
	if topic == "power" {
		return "counters need root", "sudo"
	}
	return "", ""
}

func TestDebugFeedLogsWhyAndTimings(t *testing.T) {
	src := explainingFake{metricstest.New()}
	s, err := metrics.NewSampler(src)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	d := &debugFeed{Sampler: s, log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), explain: src}
	for range summaryEvery {
		if _, err := d.Sample(); err != nil {
			t.Fatal(err)
		}
	}
	out := buf.String()
	for _, want := range []string{`msg="power unavailable" why="counters need root" fix=sudo`, `msg="first sample"`, `msg=sample n=1`, `msg="sampling summary" samples=60 errors=0`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s:\n%s", want, out)
		}
	}
	if strings.Count(out, "power unavailable") != 1 {
		t.Error("availability should be described once, not per sample")
	}
	snap, _ := d.Sampler.Sample()
	for _, p := range snap.Processes {
		if len(p.Name) > 3 && strings.Contains(out, p.Name) {
			t.Fatalf("the debug log must not contain process names, found %q", p.Name)
		}
	}
}

func TestOpenDebug(t *testing.T) {
	log, closeLog, err := openDebug("")
	if log != nil || err != nil {
		t.Fatal("no path should mean no log")
	}
	closeLog()
	path := filepath.Join(t.TempDir(), "d.log")
	log, closeLog, err = openDebug(path)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hello")
	closeLog()
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "pulse starting") || !strings.Contains(string(b), "pulse exiting") {
		t.Fatalf("log:\n%s", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("debug log should be private, mode %v", st.Mode().Perm())
	}
}
