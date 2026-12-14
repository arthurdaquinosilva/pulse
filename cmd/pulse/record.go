package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/record"
	"github.com/arthurdaquinosilva/pulse/internal/ui"
)

// runRecord samples without a UI, for servers and for catching problems
// that happen while nobody is watching (say, from cron or under nohup).
func runRecord(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("record", stderr, "pulse record [flags] FILE")
	interval := fs.Duration("i", time.Second, "sampling `interval`")
	duration := fs.Duration("d", 0, "stop after this long (`duration`, e.g. 10m; 0 = until interrupted)")
	count := fs.Int("n", 0, "stop after `N` snapshots (0 = no limit)")
	quiet := fs.Bool("q", false, "do not print progress")
	debugPath := debugFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return usageError{fmt.Errorf("record needs exactly one output FILE")}
	}
	path := fs.Arg(0)
	iv := clampInterval(*interval)

	log, closeLog, err := openDebug(*debugPath)
	if err != nil {
		return err
	}
	defer closeLog()
	sampler, err := newSampler(log)
	if err != nil {
		return err
	}
	w, err := record.Create(path, version, sampler.Info())
	if err != nil {
		return err
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stop)
	var deadline <-chan time.Time
	if *duration > 0 {
		deadline = time.After(*duration)
	}
	if !*quiet {
		fmt.Fprintf(stderr, "recording to %s every %v; ctrl+c to stop\n", path, iv)
	}

	tick := time.NewTicker(iv)
	defer tick.Stop()
	start := time.Now()
loop:
	for *count == 0 || w.Count() < *count {
		select {
		case <-stop:
			break loop
		case <-deadline:
			break loop
		case <-tick.C:
		}
		snap, err := sampler.Sample()
		if err != nil {
			w.Close()
			return err
		}
		if err := w.Write(snap); err != nil {
			w.Close()
			return err
		}
		if !*quiet && w.Count()%60 == 0 {
			fmt.Fprintf(stderr, "  %d snapshots, %v\n", w.Count(), time.Since(start).Round(time.Second))
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	if !*quiet {
		size := ""
		if fi, err := os.Stat(path); err == nil {
			size = fmt.Sprintf(", %.1f MiB", float64(fi.Size())/(1<<20))
		}
		fmt.Fprintf(stderr, "recorded %d snapshots over %v to %s%s\n", w.Count(), time.Since(start).Round(time.Second), path, size)
	}
	return nil
}

func runReplay(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("replay", stderr, "pulse replay [flags] FILE")
	var f uiFlags
	speed := fs.Float64("speed", 1, "playback `speed` (2 = twice as fast); change it with + and - while playing")
	f.register(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return usageError{fmt.Errorf("replay needs exactly one recording FILE")}
	}
	if *speed <= 0 {
		return usageError{fmt.Errorf("--speed must be positive")}
	}
	r, err := record.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer r.Close()

	// A replay restores the theme and mouse settings but not the session:
	// the recording, not the last live run, decides what there is to see.
	f.noState = true
	s, err := loadSettings(f, map[string]bool{}, 0, ui.Prefs{})
	if err != nil {
		return err
	}
	_, err = runProgram(ui.New(r, ui.Options{Interval: time.Second, Version: version, Prefs: s.prefs, Replay: true, Speed: *speed, Rewind: s.rewind}), s.mouse)
	return err
}
