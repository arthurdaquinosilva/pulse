// Command pulse is a modern, educational system monitor for the terminal.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/platform"
	_ "github.com/arthurdaquinosilva/pulse/internal/termsetup" // must init before bubbletea
	"github.com/arthurdaquinosilva/pulse/internal/ui"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pulse:", err)
		os.Exit(1)
	}
}

func run() error {
	interval := flag.Duration("i", time.Second, "refresh `interval` (e.g. 500ms, 2s; minimum 250ms)")
	jsonOut := flag.Bool("json", false, "print one snapshot as JSON and exit")
	noMouse := flag.Bool("no-mouse", false, "disable mouse support")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "pulse %s — a modern system monitor\n\nUsage:\n  pulse [flags]\n\nFlags:\n", version)
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, "\nRun with sudo to see CPU and memory details of processes owned by other users.")
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("pulse", version)
		return nil
	}
	if *interval < 250*time.Millisecond {
		*interval = 250 * time.Millisecond
	}

	src, err := platform.NewSource()
	if err != nil {
		return err
	}
	sampler, err := metrics.NewSampler(src)
	if err != nil {
		return err
	}

	if *jsonOut {
		return printJSON(sampler, *interval)
	}

	opts := []tea.ProgramOption{tea.WithAltScreen()}
	if !*noMouse {
		opts = append(opts, tea.WithMouseCellMotion())
	}
	model := ui.New(sampler, ui.Options{Interval: *interval, Version: version})
	_, err = tea.NewProgram(model, opts...).Run()
	return err
}

func printJSON(s *metrics.Sampler, interval time.Duration) error {
	time.Sleep(interval)
	snap, err := s.Sample()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		System   metrics.SystemInfo `json:"system"`
		Snapshot *metrics.Snapshot  `json:"snapshot"`
	}{s.Info(), snap})
}
