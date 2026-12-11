package main

import (
	"fmt"
	"io"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/doctor"
	"github.com/arthurdaquinosilva/pulse/internal/platform"
)

func runDoctor(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("doctor", stderr, "pulse doctor")
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
	}
	src, err := platform.NewSource()
	if err != nil {
		return err
	}
	r, err := doctor.Run(src, version, time.Second)
	if err != nil {
		return err
	}
	r.Print(stdout)
	return nil
}
