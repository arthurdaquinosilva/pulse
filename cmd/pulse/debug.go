package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/platform"
	"github.com/arthurdaquinosilva/pulse/internal/ui"
)

// feed is what every command samples from: a Sampler, maybe wrapped to log.
type feed = ui.Feed

// debugFlag registers --debug on fs.
func debugFlag(fs *flag.FlagSet) *string {
	return fs.String("debug", "", "write a diagnostic log to `FILE` (attach it to bug reports)")
}

// openDebug opens the log named by --debug; with no name it returns a nil
// logger and a no-op close.
func openDebug(path string) (*slog.Logger, func(), error) {
	if path == "" {
		return nil, func() {}, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("debug log: %w", err)
	}
	log := slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelDebug}))
	log.Info("pulse starting", "version", version, "go", runtime.Version(), "os", runtime.GOOS, "arch", runtime.GOARCH,
		"args", os.Args[1:], "euid", os.Geteuid())
	return log, func() { log.Info("pulse exiting"); f.Close() }, nil
}

// newSampler opens the platform source. With a logger, every sample is
// timed and logged, and missing metrics are explained once.
func newSampler(log *slog.Logger) (feed, error) {
	src, err := platform.NewSource()
	if err != nil {
		return nil, err
	}
	s, err := metrics.NewSampler(src)
	if err != nil {
		if log != nil {
			log.Error("cannot start sampling", "err", err)
		}
		return nil, err
	}
	if log == nil {
		return s, nil
	}
	i := s.Info()
	log.Info("system", "os", i.OSName, "os_version", i.OSVersion, "kernel", i.KernelRelease, "model", i.Model,
		"chip", i.Chip, "cpus", i.LogicalCPUs, "clusters", len(i.Clusters), "memory", i.MemTotal, "root", i.IsRoot)
	ex, _ := src.(metrics.Explainer)
	return &debugFeed{Sampler: s, log: log, explain: ex}, nil
}

// debugFeed logs what the Sampler does. Samples are logged one by one at
// debug level and summarised every summaryEvery samples, so a long session
// leaves a log of reasonable size.
type debugFeed struct {
	*metrics.Sampler
	log     *slog.Logger
	explain metrics.Explainer

	n, errors int
	total     time.Duration
	maxDur    time.Duration
	lastProcs int
	described bool
}

const (
	summaryEvery = 60
	slowSample   = 100 * time.Millisecond
)

func (d *debugFeed) Sample() (*metrics.Snapshot, error) {
	start := time.Now()
	snap, err := d.Sampler.Sample()
	dur := time.Since(start)
	d.n++
	if err != nil {
		d.errors++
		d.log.Error("sample failed", "n", d.n, "err", err, "took", dur)
		return nil, err
	}
	d.total += dur
	d.maxDur = max(d.maxDur, dur)
	if dur > slowSample {
		d.log.Warn("slow sample", "n", d.n, "took", dur, "processes", len(snap.Processes))
	}
	if !d.described {
		d.described = true
		d.describe(snap)
	}
	if delta := len(snap.Processes) - d.lastProcs; d.lastProcs > 0 && (delta > 200 || delta < -200) {
		d.log.Info("process count jumped", "from", d.lastProcs, "to", len(snap.Processes))
	}
	d.lastProcs = len(snap.Processes)
	d.log.Debug("sample", "n", d.n, "took", dur, "processes", len(snap.Processes), "restricted", snap.Tasks.Restricted)
	if d.n%summaryEvery == 0 {
		d.log.Info("sampling summary", "samples", d.n, "errors", d.errors,
			"avg", (d.total / time.Duration(d.n-d.errors)).Round(time.Microsecond), "max", d.maxDur)
	}
	return snap, nil
}

// describe logs, once, which optional metrics are present and why the
// others are not: the questions most bug reports start with.
func (d *debugFeed) describe(s *metrics.Snapshot) {
	why := func(topic string) []any {
		if d.explain == nil {
			return nil
		}
		w, fix := d.explain.Explain(topic)
		return []any{"why", w, "fix", fix}
	}
	present := func(name string, ok bool, topic string, attrs ...any) {
		if ok {
			d.log.Info(name+" available", attrs...)
		} else {
			d.log.Info(name+" unavailable", why(topic)...)
		}
	}
	present("memory pressure", s.Memory.Pressure != metrics.PressureUnknown, "pressure", "level", s.Memory.Pressure)
	var doms []string
	if s.Power != nil {
		for _, dm := range s.Power.Domains {
			doms = append(doms, dm.Name)
		}
	}
	present("power", s.Power != nil, "power", "domains", doms)
	present("gpu", s.GPU != nil, "gpu")
	var clusters []string
	if s.Clocks != nil {
		for _, c := range s.Clocks.Clusters {
			clusters = append(clusters, fmt.Sprintf("%s %d steps, max %.0f MHz", c.Name, len(c.Steps), c.MaxMHz))
		}
	}
	present("clock speeds", s.Clocks != nil, "clocks", "clusters", clusters)
	var heat []any
	if t := s.Thermal; t != nil {
		heat = []any{"pressure", t.Pressure, "sensors", len(t.Sensors), "fans", len(t.Fans)}
	}
	present("thermal", s.Thermal != nil, "thermal", heat...)
	if d.Info().OS == "linux" {
		present("container limits", s.Limits != nil, "limits")
	}
	if s.Tasks.Restricted > 0 {
		d.log.Info("restricted processes", append([]any{"count", s.Tasks.Restricted}, why("restricted")...)...)
	}
	d.log.Info("first sample", "processes", len(s.Processes), "interfaces", len(s.Network.Interfaces), "volumes", len(s.Disk.Volumes))
}
