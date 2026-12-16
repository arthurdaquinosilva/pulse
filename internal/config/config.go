// Package config loads pulse's settings file and remembers the last session.
//
// Two files, with different owners:
//
//	$XDG_CONFIG_HOME/pulse/config.toml   written by the user, never by pulse
//	$XDG_STATE_HOME/pulse/state.json     written by pulse on quit
//
// Settings in config.toml pin a value at startup. Anything not pinned is
// restored from the last session (view, sort, tree mode, refresh interval),
// unless remember = false. Command-line flags override both.
//
// config.toml uses a small subset of TOML: one `key = value` per line,
// `#` comments, and strings, booleans and durations as values. pulse has no
// tables or arrays to configure, so a full TOML parser (and dependency)
// would buy nothing.
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the content of config.toml. Pointer fields are nil when unset.
type Config struct {
	Interval time.Duration // 0 when unset
	Theme    string
	Cards    string // bordered or filled
	Mouse    *bool
	Tab      string
	Sort     string
	Reverse  *bool
	Tree     *bool
	OnlyMine *bool
	Remember *bool
	Rewind   *time.Duration // 0 turns rewind off
}

// ShouldRemember reports whether the last session should be restored and
// saved (the default).
func (c Config) ShouldRemember() bool { return c.Remember == nil || *c.Remember }

// Template is a commented config.toml listing every setting at its default.
const Template = `# pulse configuration. Every setting is optional; command-line flags win.
# Settings left commented out are restored from your last session instead.

# Refresh interval: 250ms to 10s.
# interval = "1s"

# Colour theme: dark, light, colorblind or mono (no colour, also chosen by
# the NO_COLOR environment variable).
# theme = "dark"

# Cards: bordered, or filled (a background barely off the terminal's,
# instead of a border).
# cards = "bordered"

# Mouse support: click rows and tabs, scroll with the wheel.
# mouse = true

# View at startup: overview, processes, system, learn, memory, energy,
# disk or network.
# tab = "overview"

# Process table: sort column (cpu, memory, power, ipc, disk, threads, time,
# pid, name, user), direction, tree view, and only your own processes.
# sort = "cpu"
# reverse = false
# tree = false
# only_mine = false

# Restore the last view, sort and refresh interval at startup.
# remember = true

# How much of the recent past to keep for rewinding with [ and ]; "0" turns
# rewind off. At most 3600 samples are kept (1 hour at a 1s interval).
# rewind = "30m"
`

// Dir returns the directory for pulse's config file. pulse follows the XDG
// base-directory spec on every OS, macOS included: ~/.config is where
// terminal users look, not ~/Library/Application Support.
func Dir() string { return xdg("XDG_CONFIG_HOME", ".config") }

// Path returns the default config file path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// StatePath returns the file where pulse remembers the last session.
func StatePath() string {
	return filepath.Join(xdg("XDG_STATE_HOME", filepath.Join(".local", "state")), "state.json")
}

func xdg(env, fallback string) string {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return filepath.Join(d, "pulse")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "pulse")
	}
	return filepath.Join(home, fallback, "pulse")
}

// Load reads a config file. A missing file is not an error: it yields the
// zero Config.
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	c, err := Parse(f)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse reads config.toml content.
func Parse(r io.Reader) (Config, error) {
	var c Config
	sc := bufio.NewScanner(r)
	seen := map[string]int{}
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(stripComment(sc.Text()))
		if line == "" {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("line %d: expected key = value", n)
		}
		key, raw = strings.TrimSpace(key), strings.TrimSpace(raw)
		if prev, dup := seen[key]; dup {
			return c, fmt.Errorf("line %d: %s already set on line %d", n, key, prev)
		}
		seen[key] = n
		if err := c.set(key, raw); err != nil {
			return c, fmt.Errorf("line %d: %w", n, err)
		}
	}
	return c, sc.Err()
}

// stripComment removes a # comment that is not inside a quoted string.
func stripComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote == 0 && c == '#':
			return s[:i]
		}
	}
	return s
}

func (c *Config) set(key, raw string) error {
	str := func() (string, error) {
		if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
			return raw[1 : len(raw)-1], nil
		}
		return "", fmt.Errorf("%s: expected a quoted string, got %s", key, raw)
	}
	boolean := func() (*bool, error) {
		v, err := strconv.ParseBool(raw)
		if err != nil || (raw != "true" && raw != "false") {
			return nil, fmt.Errorf("%s: expected true or false, got %s", key, raw)
		}
		return &v, nil
	}
	var err error
	switch key {
	case "interval":
		var s string
		if s, err = str(); err == nil {
			if c.Interval, err = time.ParseDuration(s); err == nil && c.Interval <= 0 {
				err = fmt.Errorf("interval must be positive")
			}
		}
	case "theme":
		c.Theme, err = str()
	case "cards":
		c.Cards, err = str()
	case "tab":
		c.Tab, err = str()
	case "sort":
		c.Sort, err = str()
	case "mouse":
		c.Mouse, err = boolean()
	case "reverse":
		c.Reverse, err = boolean()
	case "tree":
		c.Tree, err = boolean()
	case "only_mine":
		c.OnlyMine, err = boolean()
	case "remember":
		c.Remember, err = boolean()
	case "rewind":
		var s string
		if s, err = str(); err == nil {
			var d time.Duration
			if d, err = time.ParseDuration(s); err == nil && d < 0 {
				err = fmt.Errorf("rewind must not be negative")
			}
			c.Rewind = &d
		}
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	return err
}

// WriteTemplate creates path with Template, refusing to overwrite.
func WriteTemplate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(Template); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// State is what pulse remembers between runs.
type State struct {
	Tab      string `json:"tab,omitempty"`
	Sort     string `json:"sort,omitempty"`
	Reverse  bool   `json:"reverse,omitempty"`
	Tree     bool   `json:"tree,omitempty"`
	OnlyMine bool   `json:"only_mine,omitempty"`
	Interval string `json:"interval,omitempty"`
}

// LoadState reads the remembered session; ok is false if there is none or
// it cannot be read (a corrupt state file is ignored, not fatal).
func LoadState(path string) (State, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}, false
	}
	var s State
	if json.Unmarshal(b, &s) != nil {
		return State{}, false
	}
	return s, true
}

// SaveState writes the session atomically: a crash mid-write leaves the
// previous file intact rather than a truncated one.
func SaveState(path string, s State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
