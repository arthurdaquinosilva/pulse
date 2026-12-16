package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/pulse/internal/config"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/record"
	"github.com/arthurdaquinosilva/pulse/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func configPathHint() string { return config.Path() }

// uiFlags are the flags shared by the live UI and replay.
type uiFlags struct {
	theme, cards     string
	configPath       string
	noMouse, noState bool
	rewind           time.Duration
}

func (f *uiFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.theme, "theme", "", "colour `theme`: dark, light, colorblind or mono (default dark; mono under NO_COLOR)")
	fs.StringVar(&f.cards, "cards", "", "card `style`: bordered, or filled (a background instead of a border)")
	fs.StringVar(&f.configPath, "config", config.Path(), "settings `file`")
	fs.BoolVar(&f.noMouse, "no-mouse", false, "disable mouse support")
	fs.BoolVar(&f.noState, "no-state", false, "neither restore nor save the last session")
	fs.DurationVar(&f.rewind, "rewind", defaultRewind, "keep this much of the recent past to rewind through with [ and ] (`duration`; 0 = off)")
}

// defaultRewind is half an hour: at 1 s, 1800 samples, about 35 MiB.
const defaultRewind = 30 * time.Minute

// settings is the merged result of defaults, the last session, the config
// file and the command line, in increasing priority.
type settings struct {
	interval time.Duration
	rewind   time.Duration
	prefs    ui.Prefs
	mouse    bool
	remember bool
	cfg      config.Config
}

func loadSettings(f uiFlags, set map[string]bool, flagInterval time.Duration, flagPrefs ui.Prefs) (settings, error) {
	cfg, err := config.Load(f.configPath)
	if err != nil {
		return settings{}, err
	}
	if err := (ui.Prefs{Tab: cfg.Tab, Sort: cfg.Sort}).Validate(); err != nil {
		return settings{}, fmt.Errorf("%s: %w", f.configPath, err)
	}
	if err := flagPrefs.Validate(); err != nil {
		return settings{}, usageError{err}
	}
	s := settings{interval: time.Second, rewind: defaultRewind, mouse: true, cfg: cfg, remember: cfg.ShouldRemember() && !f.noState}
	if cfg.Rewind != nil {
		s.rewind = *cfg.Rewind
	}
	if set["rewind"] {
		if f.rewind < 0 {
			return settings{}, usageError{fmt.Errorf("--rewind must not be negative")}
		}
		s.rewind = f.rewind
	}

	if s.remember {
		if st, ok := config.LoadState(config.StatePath()); ok {
			rev := st.Reverse
			s.prefs = ui.Prefs{Tab: st.Tab, Sort: st.Sort, Reverse: &rev, Tree: st.Tree, OnlyMine: st.OnlyMine}
			if st.Sort == "" {
				s.prefs.Reverse = nil
			}
			if s.prefs.Validate() != nil {
				s.prefs = ui.Prefs{} // stale state from another version: ignore it
			}
			if d, err := time.ParseDuration(st.Interval); err == nil && d > 0 {
				s.interval = d
			}
		}
	}

	if cfg.Interval > 0 {
		s.interval = cfg.Interval
	}
	if cfg.Tab != "" {
		s.prefs.Tab = cfg.Tab
	}
	if cfg.Sort != "" {
		s.prefs.Sort, s.prefs.Reverse = cfg.Sort, nil
	}
	if cfg.Reverse != nil {
		s.prefs.Reverse = cfg.Reverse
	}
	if cfg.Tree != nil {
		s.prefs.Tree = *cfg.Tree
	}
	if cfg.OnlyMine != nil {
		s.prefs.OnlyMine = *cfg.OnlyMine
	}
	if cfg.Mouse != nil {
		s.mouse = *cfg.Mouse
	}

	if set["i"] {
		s.interval = flagInterval
	}
	if flagPrefs.Tab != "" {
		s.prefs.Tab = flagPrefs.Tab
	}
	if flagPrefs.Sort != "" {
		s.prefs.Sort, s.prefs.Reverse = flagPrefs.Sort, nil
	}
	if set["tree"] {
		s.prefs.Tree = flagPrefs.Tree
	}
	if f.noMouse {
		s.mouse = false
	}
	s.interval = clampInterval(s.interval)

	cards := cfg.Cards
	if f.cards != "" {
		cards = f.cards
	}
	if err := style.SetCards(cards); err != nil {
		if f.cards != "" {
			return settings{}, usageError{err}
		}
		return settings{}, fmt.Errorf("%s: %w", f.configPath, err)
	}
	theme := cfg.Theme
	if f.theme != "" {
		theme = f.theme
	}
	if err := style.Configure(theme); err != nil {
		if f.theme != "" {
			return settings{}, usageError{err}
		}
		return settings{}, fmt.Errorf("%s: %w", f.configPath, err)
	}
	return s, nil
}

func runUI(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("pulse", stderr, "pulse [flags]")
	var (
		f          uiFlags
		interval   = fs.Duration("i", time.Second, "refresh `interval` (e.g. 500ms, 2s; minimum 250ms)")
		jsonOut    = fs.Bool("json", false, "print one snapshot as JSON and exit")
		stream     = fs.Bool("stream", false, "with --json: print a snapshot per interval, one JSON object per line")
		count      = fs.Int("n", 0, "with --json --stream: stop after `N` snapshots (0 = never)")
		recordPath = fs.String("record", "", "also record every snapshot to `FILE` (see pulse replay)")
		prefs      ui.Prefs
		showVer    = fs.Bool("version", false, "print version and exit")
		debugPath  = debugFlag(fs)
	)
	fs.StringVar(&prefs.Tab, "tab", "", "open this `view`: overview, processes, system, learn, memory, energy, disk, network")
	fs.StringVar(&prefs.Sort, "sort", "", "sort processes by `column`: cpu, memory, power, ipc, disk, threads, time, pid, name, user")
	fs.BoolVar(&prefs.Tree, "tree", false, "start in tree view")
	f.register(fs)
	fs.Usage = func() { usage(stderr, fs) }
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
	}
	if *showVer {
		return printVersion(stdout)
	}
	set := map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
	if (*stream || set["n"]) && !*jsonOut {
		return usageError{fmt.Errorf("--stream and -n need --json")}
	}
	if err := prefs.Validate(); err != nil {
		return usageError{err}
	}

	log, closeLog, err := openDebug(*debugPath)
	if err != nil {
		return err
	}
	defer closeLog()
	sampler, err := newSampler(log)
	if err != nil {
		return err
	}
	if *jsonOut {
		return printJSON(stdout, sampler, clampInterval(*interval), *stream, *count)
	}

	s, err := loadSettings(f, set, *interval, prefs)
	if err != nil {
		return err
	}
	if log != nil {
		log.Info("settings", "config", f.configPath, "interval", s.interval, "tab", s.prefs.Tab, "sort", s.prefs.Sort,
			"tree", s.prefs.Tree, "remember", s.remember, "theme", f.theme, "cards", style.Cards(), "no_color", os.Getenv("NO_COLOR") != "",
			"term", os.Getenv("TERM"))
	}

	var feed ui.Feed = sampler
	var rec *recordingFeed
	if *recordPath != "" {
		w, err := record.Create(*recordPath, version, sampler.Info())
		if err != nil {
			return err
		}
		rec = &recordingFeed{feed: sampler, w: w}
		feed = rec
	}

	model, err := runProgram(ui.New(feed, ui.Options{Interval: s.interval, Version: version, Prefs: s.prefs, Rewind: s.rewind}), s.mouse)
	if err != nil && log != nil {
		log.Error("UI stopped with an error", "err", err)
	}
	if rec != nil {
		if cerr := rec.w.Close(); cerr != nil && err == nil {
			err = cerr
		}
		fmt.Fprintf(stderr, "recorded %d snapshots to %s\n", rec.w.Count(), *recordPath)
	}
	if err != nil {
		return err
	}
	if s.remember {
		saveState(model, stderr)
	}
	return nil
}

func runProgram(m ui.Model, mouse bool) (ui.Model, error) {
	opts := []tea.ProgramOption{tea.WithAltScreen()}
	if mouse {
		opts = append(opts, tea.WithMouseCellMotion())
	}
	final, err := tea.NewProgram(m, opts...).Run()
	if fm, ok := final.(ui.Model); ok {
		m = fm
	}
	return m, err
}

func saveState(m ui.Model, stderr io.Writer) {
	p := m.Prefs()
	st := config.State{Tab: p.Tab, Sort: p.Sort, Tree: p.Tree, OnlyMine: p.OnlyMine, Interval: m.Interval().String()}
	if p.Reverse != nil {
		st.Reverse = *p.Reverse
	}
	if err := config.SaveState(config.StatePath(), st); err != nil {
		fmt.Fprintln(stderr, "pulse: could not remember this session:", err)
	}
}

// recordingFeed writes every live snapshot to a recording as the UI
// receives it.
type recordingFeed struct {
	feed
	w *record.Writer
}

func (r *recordingFeed) Sample() (*metrics.Snapshot, error) {
	s, err := r.feed.Sample()
	if err != nil {
		return nil, err
	}
	return s, r.w.Write(s)
}

// printJSON prints one snapshot, or with stream, one per interval as JSON
// lines (NDJSON), each flushed immediately so `pulse --json --stream | jq`
// works live.
func printJSON(w io.Writer, s feed, interval time.Duration, stream bool, count int) error {
	enc := json.NewEncoder(w)
	info := s.Info()
	if !stream {
		time.Sleep(interval)
		snap, err := s.Sample()
		if err != nil {
			return err
		}
		enc.SetIndent("", "  ")
		return enc.Encode(document(&info, snap))
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for n := 0; count == 0 || n < count; n++ {
		select {
		case <-stop:
			return nil
		case <-tick.C:
		}
		snap, err := s.Sample()
		if err != nil {
			return err
		}
		if err := enc.Encode(document(&info, snap)); err != nil {
			if isBrokenPipe(err) {
				return nil // the reader went away (e.g. | head): not an error
			}
			return err
		}
	}
	return nil
}

func document(info *metrics.SystemInfo, snap *metrics.Snapshot) metrics.Document {
	return metrics.Document{Schema: metrics.SchemaVersion, Pulse: version, System: info, Snapshot: snap}
}

func isBrokenPipe(err error) bool {
	for err != nil {
		if err == syscall.EPIPE {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
