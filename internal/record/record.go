// Package record writes snapshots to a file and plays them back.
//
// A recording is a gzip-compressed stream of JSON lines: a header with the
// system description, then one snapshot per line, exactly as `pulse --json`
// prints them. The stream is flushed after every snapshot, so a recording
// cut short (pulse killed, machine crashed — often the reason it was being
// recorded) is still readable up to its last complete snapshot.
//
//	{"format":"pulse-recording","version":1,"schema":1,"pulse":"v0.4.0","system":{...}}
//	{"time":"2026-12-11T03:00:00Z","cpu":{...},"processes":[...]}
//	...
//
// One saving matters: a process's name, command line, executable path and
// owner never change, and command lines can run to kilobytes (think of a
// browser's helper processes). gzip only looks back 32 KiB, much less than
// one snapshot, so it cannot notice them repeating from one snapshot to the
// next. The writer therefore stores them only in the first snapshot a
// process appears in, and the reader fills them back in. Likewise an idle
// process, whose every field is unchanged since the previous snapshot, is
// written as {"pid":…,"start":…,"same":true}. Together these make a
// recording several times smaller.
package record

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Format identifies pulse recordings; Version changes when old readers
// could misread new files.
const (
	Format  = "pulse-recording"
	Version = 1
)

// Header is the first line of a recording.
type Header struct {
	Format  string             `json:"format"`
	Version int                `json:"version"`
	Schema  int                `json:"schema"` // metrics.SchemaVersion of the snapshots
	Pulse   string             `json:"pulse"`
	System  metrics.SystemInfo `json:"system"`
}

// Writer appends snapshots to a recording.
type Writer struct {
	f    *os.File
	gz   *gzip.Writer
	enc  *json.Encoder
	n    int
	prev map[procKey]metrics.Process // as last written, metadata blanked
}

// recSnapshot and recProc are the on-disk forms of a snapshot and a process.
type recSnapshot struct {
	metrics.Snapshot
	Processes []recProc `json:"processes"`
}

type recProc struct {
	metrics.Process
	Same bool `json:"same,omitempty"` // identical to the previous snapshot
}

// procKey identifies a process across snapshots; PIDs alone are recycled.
type procKey struct {
	pid   int
	start int64
}

func keyOf(p *metrics.Process) procKey { return procKey{p.PID, p.Start.UnixNano()} }

// Create starts a recording at path, replacing any file there.
func Create(path, pulseVersion string, info metrics.SystemInfo) (*Writer, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(f)
	w := &Writer{f: f, gz: gz, enc: json.NewEncoder(gz), prev: map[procKey]metrics.Process{}}
	if err := w.write(Header{Format: Format, Version: Version, Schema: metrics.SchemaVersion, Pulse: pulseVersion, System: info}); err != nil {
		f.Close()
		return nil, err
	}
	return w, nil
}

// Write appends one snapshot and flushes it to the file. s is not modified.
func (w *Writer) Write(s *metrics.Snapshot) error {
	out := recSnapshot{Snapshot: *s, Processes: make([]recProc, len(s.Processes))}
	out.Snapshot.Processes = nil
	next := make(map[procKey]metrics.Process, len(s.Processes))
	for i := range s.Processes {
		p := s.Processes[i]
		k := keyOf(&p)
		prev, known := w.prev[k]
		if known {
			p.Name, p.Command, p.Path, p.User = "", "", "", ""
		}
		next[k] = p
		if known && p == prev {
			out.Processes[i] = recProc{Process: metrics.Process{PID: p.PID, Start: p.Start}, Same: true}
		} else {
			out.Processes[i] = recProc{Process: p}
		}
	}
	if err := w.write(&out); err != nil {
		return err
	}
	w.prev = next // forget processes that exited
	w.n++
	return nil
}

func (w *Writer) write(v any) error {
	if err := w.enc.Encode(v); err != nil {
		return fmt.Errorf("recording: %w", err)
	}
	if err := w.gz.Flush(); err != nil {
		return fmt.Errorf("recording: %w", err)
	}
	return nil
}

// Count is how many snapshots have been written.
func (w *Writer) Count() int { return w.n }

// Close finishes the gzip stream and the file.
func (w *Writer) Close() error {
	err := w.gz.Close()
	if cerr := w.f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Reader plays back a recording. It satisfies ui.Feed.
type Reader struct {
	f      *os.File
	gz     *gzip.Reader
	dec    *json.Decoder
	header Header
	prev   map[procKey]metrics.Process // as last returned, metadata included
}

// Open reads a recording's header and positions it at the first snapshot.
func Open(path string) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s is not a pulse recording: %w", path, err)
	}
	r := &Reader{f: f, gz: gz, dec: json.NewDecoder(gz), prev: map[procKey]metrics.Process{}}
	if err := r.dec.Decode(&r.header); err != nil || r.header.Format != Format {
		r.Close()
		return nil, fmt.Errorf("%s is not a pulse recording", path)
	}
	if r.header.Version > Version || r.header.Schema > metrics.SchemaVersion {
		r.Close()
		return nil, fmt.Errorf("%s was recorded by a newer pulse (format %d); upgrade to replay it", path, r.header.Version)
	}
	return r, nil
}

// Header returns the recording's header.
func (r *Reader) Header() Header { return r.header }

// Info returns the recorded system's description.
func (r *Reader) Info() metrics.SystemInfo { return r.header.System }

// Sample returns the next snapshot, or io.EOF after the last one. A
// recording that was cut off mid-write ends at its last whole snapshot.
func (r *Reader) Sample() (*metrics.Snapshot, error) {
	var rs recSnapshot
	if err := r.dec.Decode(&rs); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			return nil, io.EOF // truncated in the middle of a line
		}
		return nil, fmt.Errorf("reading recording: %w", err)
	}
	s := rs.Snapshot
	s.Processes = make([]metrics.Process, len(rs.Processes))
	next := make(map[procKey]metrics.Process, len(rs.Processes))
	for i, rp := range rs.Processes {
		p := rp.Process
		k := keyOf(&p)
		prev := r.prev[k]
		switch {
		case rp.Same:
			p = prev
		case p.Name == "" && p.Command == "":
			p.Name, p.Command, p.Path, p.User = prev.Name, prev.Command, prev.Path, prev.User
		}
		s.Processes[i] = p
		next[k] = p
	}
	r.prev = next
	return &s, nil
}

// Close releases the file.
func (r *Reader) Close() error {
	r.gz.Close()
	return r.f.Close()
}
