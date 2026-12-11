package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	c, err := Parse(strings.NewReader(`
# comment
interval = "500ms"   # trailing comment
theme = 'light'
mouse = false
tab = "processes"
sort = "memory"
tree = true
remember = false
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Interval != 500*time.Millisecond || c.Theme != "light" || c.Tab != "processes" || c.Sort != "memory" {
		t.Fatalf("strings: %+v", c)
	}
	if c.Mouse == nil || *c.Mouse || c.Tree == nil || !*c.Tree || c.Reverse != nil || c.ShouldRemember() {
		t.Fatalf("booleans: %+v", c)
	}
}

func TestParseErrors(t *testing.T) {
	for in, want := range map[string]string{
		"colour = \"red\"":          `unknown setting "colour"`,
		"theme = dark":              "expected a quoted string",
		"mouse = yes":               "expected true or false",
		"mouse = 1":                 "expected true or false",
		"interval = \"soon\"":       "invalid duration",
		"interval = \"-1s\"":        "must be positive",
		"just words":                "expected key = value",
		"tab = \"a\"\ntab = \"b\"":  "line 2: tab already set on line 1",
		"theme = \"a # not a cmt\"": "", // # inside quotes is kept
	} {
		_, err := Parse(strings.NewReader(in))
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: unexpected error %v", in, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: error %v, want %q", in, err, want)
		}
	}
	c, _ := Parse(strings.NewReader(`theme = "a # b"`))
	if c.Theme != "a # b" {
		t.Errorf("quoted #: %q", c.Theme)
	}
}

// The shipped template must parse, and set nothing: every line is a comment.
func TestTemplate(t *testing.T) {
	c, err := Parse(strings.NewReader(Template))
	if err != nil {
		t.Fatal(err)
	}
	if c != (Config{}) {
		t.Fatalf("template sets values: %+v", c)
	}
	// Uncommenting every setting must also parse.
	var b strings.Builder
	for _, l := range strings.Split(Template, "\n") {
		if strings.HasPrefix(l, "# ") && strings.Contains(l, " = ") {
			l = strings.TrimPrefix(l, "# ")
		}
		b.WriteString(l + "\n")
	}
	if _, err := Parse(strings.NewReader(b.String())); err != nil {
		t.Fatalf("uncommented template: %v", err)
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || c != (Config{}) {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestWriteTemplateRefusesOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.toml")
	if err := WriteTemplate(p); err != nil {
		t.Fatal(err)
	}
	if err := WriteTemplate(p); err == nil {
		t.Fatal("overwrote an existing config")
	}
}

func TestStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "state.json")
	if _, ok := LoadState(p); ok {
		t.Fatal("state from nowhere")
	}
	want := State{Tab: "memory", Sort: "name", Reverse: true, Tree: true, Interval: "2s"}
	if err := SaveState(p, want); err != nil {
		t.Fatal(err)
	}
	got, ok := LoadState(p)
	if !ok || got != want {
		t.Fatalf("got %+v", got)
	}
	if err := os.WriteFile(p, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadState(p); ok {
		t.Fatal("corrupt state accepted")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("XDG_STATE_HOME", "relative/ignored")
	t.Setenv("HOME", "/home/u")
	if Path() != "/cfg/pulse/config.toml" {
		t.Errorf("config path %s", Path())
	}
	if StatePath() != "/home/u/.local/state/pulse/state.json" {
		t.Errorf("state path %s (relative XDG paths must be ignored, per the spec)", StatePath())
	}
}
