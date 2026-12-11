package main

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/config"
	"github.com/arthurdaquinosilva/pulse/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"bogus"}, {"--nope"}, {"--stream"}, {"--tab", "x"}, {"record"}, {"replay"}, {"completion", "tcsh"}, {"extra-arg-after", "-i", "1s"}} {
		var out, errb bytes.Buffer
		err := run(args, &out, &errb)
		if !errors.As(err, new(usageError)) {
			t.Errorf("%q: got %v, want a usage error (exit 2)", args, err)
		}
	}
	var out, errb bytes.Buffer
	if err := run([]string{"--help"}, &out, &errb); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--help: %v", err)
	}
}

func uiFlagNames(t *testing.T) []string {
	t.Helper()
	var out, errb bytes.Buffer
	run([]string{"--help"}, &out, &errb)
	names := regexp.MustCompile(`(?m)^  -([a-z-]+)`).FindAllStringSubmatch(errb.String(), -1)
	if len(names) < 10 {
		t.Fatalf("could not read the flags from --help:\n%s", errb.String())
	}
	var out2 []string
	for _, n := range names {
		out2 = append(out2, n[1])
	}
	return out2
}

// Every flag must be in the man page and in every completion script, so
// they cannot silently fall behind the code.
func TestFlagsDocumented(t *testing.T) {
	man, err := os.ReadFile(filepath.Join("..", "..", "docs", "pulse.1"))
	if err != nil {
		t.Fatal(err)
	}
	manText := strings.ReplaceAll(string(man), `\-`, "-")
	for _, name := range uiFlagNames(t) {
		dash := "--" + name
		if len(name) == 1 {
			dash = "-" + name
		}
		if !strings.Contains(manText, dash) {
			t.Errorf("man page does not document %s", dash)
		}
		for _, shell := range []string{"bash", "zsh", "fish"} {
			var b bytes.Buffer
			if err := run([]string{"completion", shell}, &b, &b); err != nil {
				t.Fatal(err)
			}
			want := dash
			if shell == "fish" {
				want = map[bool]string{true: "-o " + name, false: "-l " + name}[len(name) == 1]
			}
			if name == "n" || name == "version" || name == "help" {
				continue // count only matters with --stream; version is trivial
			}
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s completion lacks %s", shell, want)
			}
		}
	}
}

func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("NO_COLOR", "")
	t.Cleanup(func() { style.Set("dark") })
	return dir
}

// Priority, lowest first: defaults, last session, config file, flags.
func TestSettingsPrecedence(t *testing.T) {
	isolate(t)
	if err := config.SaveState(config.StatePath(), config.State{Tab: "disk", Sort: "name", Tree: true, Interval: "3s"}); err != nil {
		t.Fatal(err)
	}
	f := uiFlags{configPath: config.Path()}

	s, err := loadSettings(f, map[string]bool{}, 0, ui.Prefs{})
	if err != nil {
		t.Fatal(err)
	}
	if s.prefs.Tab != "disk" || s.prefs.Sort != "name" || !s.prefs.Tree || s.interval != 3*time.Second {
		t.Fatalf("session not restored: %+v %v", s.prefs, s.interval)
	}

	os.MkdirAll(filepath.Dir(config.Path()), 0o755)
	os.WriteFile(config.Path(), []byte("tab = \"memory\"\ninterval = \"2s\"\ntheme = \"light\"\n"), 0o644)
	s, err = loadSettings(f, map[string]bool{}, 0, ui.Prefs{})
	if err != nil {
		t.Fatal(err)
	}
	if s.prefs.Tab != "memory" || s.prefs.Sort != "name" || s.interval != 2*time.Second {
		t.Fatalf("config should pin tab and interval, keep the session's sort: %+v %v", s.prefs, s.interval)
	}

	s, err = loadSettings(f, map[string]bool{"i": true}, 100*time.Millisecond, ui.Prefs{Tab: "network"})
	if err != nil {
		t.Fatal(err)
	}
	if s.prefs.Tab != "network" || s.interval != 250*time.Millisecond {
		t.Fatalf("flags should win (interval clamped to 250ms): %+v %v", s.prefs, s.interval)
	}

	f.noState = true
	s, _ = loadSettings(f, map[string]bool{}, 0, ui.Prefs{})
	if s.prefs.Sort != "" || s.remember {
		t.Fatalf("--no-state still restored the session: %+v", s.prefs)
	}
}

func TestSettingsErrorsNameTheFile(t *testing.T) {
	isolate(t)
	os.MkdirAll(filepath.Dir(config.Path()), 0o755)
	for _, content := range []string{"tab = \"nowhere\"\n", "theme = \"neon\"\n", "speed = 3\n"} {
		os.WriteFile(config.Path(), []byte(content), 0o644)
		_, err := loadSettings(uiFlags{configPath: config.Path()}, map[string]bool{}, 0, ui.Prefs{})
		if err == nil || !strings.Contains(err.Error(), config.Path()) {
			t.Errorf("%q: error %v should name the config file", content, err)
		}
	}
}
