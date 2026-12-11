package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/arthurdaquinosilva/pulse/internal/config"
)

func runConfig(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("config", stderr, "pulse config [--init] [--config FILE]")
	path := fs.String("config", config.Path(), "settings `file`")
	initFile := fs.Bool("init", false, "create the settings file with every option documented")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *initFile {
		if err := config.WriteTemplate(*path); err != nil {
			if errors.Is(err, os.ErrExist) {
				return fmt.Errorf("%s already exists; edit it, or remove it first", *path)
			}
			return err
		}
		fmt.Fprintf(stdout, "wrote %s\n", *path)
		return nil
	}

	cfg, err := config.Load(*path)
	status := "not created yet (pulse config --init writes one)"
	if _, serr := os.Stat(*path); serr == nil {
		status = "ok"
		if err != nil {
			status = "invalid: " + err.Error()
		}
	}
	fmt.Fprintf(stdout, "settings  %s\n          %s\n", *path, status)
	state := "nothing remembered yet"
	if st, ok := config.LoadState(config.StatePath()); ok {
		state = fmt.Sprintf("view %s · sort %s · tree %v · interval %s", or(st.Tab, "overview"), or(st.Sort, "cpu"), st.Tree, or(st.Interval, "1s"))
	}
	if !cfg.ShouldRemember() {
		state = "disabled (remember = false)"
	}
	fmt.Fprintf(stdout, "session   %s\n          %s\n", config.StatePath(), state)
	return nil
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
