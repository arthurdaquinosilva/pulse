package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/export"
)

// runServe exposes metrics for Prometheus. It samples on its own schedule
// rather than per scrape: rates need a steady interval, and several
// scrapers (or a curl) must not make each other's intervals shorter.
func runServe(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("serve", stderr, "pulse serve [flags]")
	listen := fs.String("listen", "127.0.0.1:9842", "`address` to listen on; use :9842 to accept remote scrapers")
	interval := fs.Duration("i", 5*time.Second, "sampling `interval`")
	top := fs.Int("top", 0, "also export the `N` busiest processes (each is a new series: keep N small)")
	debugPath := debugFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Errorf("unexpected argument %q", fs.Arg(0))}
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
	srv := newMetricsServer(sampler, export.Options{TopProcesses: max(0, *top), Version: version})
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go srv.loop(ctx, clampInterval(*interval))

	hs := &http.Server{Handler: srv.mux(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		hs.Shutdown(sctx)
	}()
	fmt.Fprintf(stderr, "serving metrics on http://%s/metrics every %v; ctrl+c to stop\n", ln.Addr(), clampInterval(*interval))
	if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type metricsServer struct {
	sampler feed
	opt     export.Options

	mu   sync.RWMutex
	body []byte // the latest exposition, rendered once per sample
	err  error
}

func newMetricsServer(s feed, opt export.Options) *metricsServer {
	m := &metricsServer{sampler: s, opt: opt}
	m.sample()
	return m
}

func (m *metricsServer) sample() {
	snap, err := m.sampler.Sample()
	var buf bytes.Buffer
	if err == nil {
		err = export.WritePrometheus(&buf, m.sampler.Info(), snap, m.opt)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
	if err == nil {
		m.body = buf.Bytes()
	}
}

func (m *metricsServer) loop(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.sample()
		}
	}
}

func (m *metricsServer) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		m.mu.RLock()
		body, err := m.body, m.err
		m.mu.RUnlock()
		if err != nil {
			http.Error(w, "sampling failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", export.ContentType)
		w.Write(body)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "pulse %s\n\nMetrics: /metrics\n", version)
	})
	return mux
}
