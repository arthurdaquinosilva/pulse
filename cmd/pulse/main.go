// Command pulse is a modern, educational system monitor for the terminal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	_ "github.com/arthurdaquinosilva/pulse/internal/termsetup" // must init before bubbletea
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

// usageError marks a mistake on the command line: exit status 2, like flag.
type usageError struct{ error }

func main() {
	err := run(os.Args[1:], os.Stdout, os.Stderr)
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.As(err, new(usageError)):
		fmt.Fprintln(os.Stderr, "pulse:", err)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "pulse:", err)
		os.Exit(1)
	}
}

var commands = []struct {
	name, args, summary string
	run                 func(args []string, stdout, stderr io.Writer) error
}{
	{"record", "[flags] FILE", "record snapshots to a file, without the UI", runRecord},
	{"replay", "[flags] FILE", "play a recording back in the UI", runReplay},
	{"serve", "[flags]", "serve metrics for Prometheus over HTTP", runServe},
	{"doctor", "", "check which metrics work on this machine, and why not", runDoctor},
	{"config", "[--init]", "show where settings live, or create a config file", runConfig},
	{"completion", "bash|zsh|fish", "print a shell completion script", runCompletion},
	{"version", "", "print the version", func([]string, io.Writer, io.Writer) error { return printVersion(os.Stdout) }},
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if args[0] == "help" {
			usage(stderr, nil)
			return nil
		}
		for _, c := range commands {
			if c.name == args[0] {
				return c.run(args[1:], stdout, stderr)
			}
		}
		return usageError{fmt.Errorf("unknown command %q (see pulse --help)", args[0])}
	}
	return runUI(args, stdout, stderr)
}

func printVersion(w io.Writer) error {
	_, err := fmt.Fprintf(w, "pulse %s (%s, %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return err
}

// newFlags makes a flag set that reports errors instead of exiting, so
// every command shares one error path.
func newFlags(name string, stderr io.Writer, usageLine string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage:\n  %s\n\nFlags:\n", usageLine)
		fs.PrintDefaults()
	}
	return fs
}

// parse wraps flag parsing errors as usage errors.
func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{err}
	}
	return nil
}

func usage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, "pulse %s — a modern system monitor that explains what it shows\n\n", version)
	fmt.Fprintf(w, "Usage:\n  pulse %-26s interactive monitor\n", "[flags]")
	for _, c := range commands {
		fmt.Fprintf(w, "  pulse %-26s %s\n", strings.TrimSpace(c.name+" "+c.args), c.summary)
	}
	if fs != nil {
		fmt.Fprintf(w, "\nFlags:\n")
		fs.PrintDefaults()
	}
	fmt.Fprintf(w, "\nSettings: %s (see pulse config). Run with sudo to see other users'\n"+
		"processes in full on macOS, and CPU package power (RAPL) on most Linux systems.\n", configPathHint())
}

// clampInterval keeps the refresh interval within what pulse supports: below
// 250 ms the kernel's tick counters are too coarse to give stable rates.
func clampInterval(d time.Duration) time.Duration {
	return min(max(d, 250*time.Millisecond), time.Hour)
}
