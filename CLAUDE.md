# pulse

A system monitor for macOS and Linux that explains what it shows. Read README.md ("How it works") and
CONTRIBUTING.md first.

- The UI is built from tuikit (../tuikit, github.com/arthurdaquinosilva/tuikit) and follows its DESIGN.md. Shared
  components change in tuikit, not here; pulse keeps only its own views and the meaning of its colours
  (internal/ui/theme.go).
- A Source only reads cumulative counters; the Sampler does the math.
- JSON output and Prometheus metrics are public interfaces: see docs/json.md and docs/metrics.md.
- `make check` before committing; `make test-linux` for Linux changes; `make screenshots` and look at the result
  after visual changes.
