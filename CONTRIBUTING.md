# Contributing to pulse

Thanks for helping. pulse aims to be correct, light and easy to understand, so changes are judged on those three.

## Getting started

```sh
git clone git@github.com:arthurdaquinosilva/pulse.git && cd pulse
make run              # build and start
make check            # gofmt + vet + tests: run before every commit
```

Go 1.26 or newer. The UI comes from [tuikit](https://github.com/arthurdaquinosilva/tuikit), an ordinary Go module.
To change pulse and tuikit together, check tuikit out next to pulse and run `go work init . ../tuikit` (go.work is not committed). On macOS you also need the Xcode Command Line Tools (cgo). For `make test-linux` you need Docker
(colima works).

## How the code is laid out

Read [How it works](README.md#how-it-works) first. The one rule that keeps pulse testable: **a `Source` only reads
cumulative counters from the kernel, and the `Sampler` does all the math.** Optional data (power, GPU, container
limits) goes through the small `LimitsReader`/`PowerReader`/`GPUReader` interfaces, so a platform implements only what
it has.

## Making a change

- **New metric.** Add it to the `Source` (or an optional reader), turn it into a rate or gauge in the `Sampler`, add it
  to `metricstest.Fake` and `Demo`, then show it. Say where it comes from in the README tables and the Learn view.
- **New parser.** Add a fixture test (see `internal/linux/source_test.go`) and a fuzz target (`fuzz_test.go`). Assume
  anything a user controls, such as process names and command lines, is hostile.
- **UI.** Views are built from tuikit (cards, bars, graphs, the header and footer) and follow its `DESIGN.md`:
  padded cards, one headline number, colour only where it carries meaning. Every view must exactly fill terminals from
  70×20 to 220×60 in every theme; `render_test.go` and `theme_test.go` check it. Look at the result with
  `make screenshots`. A change to a shared component belongs in tuikit, not in pulse.
- **C code** (`internal/darwin/probe.c`). Release every CF and IOKit object, and run `make probe-check`, which fails on
  memory errors, undefined behaviour and leaked Mach ports.
- **Flags.** Document new flags in `docs/pulse.1` and the completion scripts; `cmd/pulse/main_test.go` checks this.
- **JSON and Prometheus output** are public interfaces. New fields and metrics are fine; renaming or removing one
  means bumping `metrics.SchemaVersion` (JSON) and a changelog entry under *Breaking*. Document every addition in
  `docs/json.md` or `docs/metrics.md`; tests check both, and that JSON names carry their unit.
- **A metric that can be missing** should say why: extend the platform's `Explain` so `pulse doctor` and the debug
  log can tell the user.

## Before you open a pull request

```sh
make check race lint vuln   # lint/vuln need staticcheck and govulncheck installed
make test-linux             # if you touched anything Linux-specific
make probe-check            # if you touched probe.c (macOS)
make bench                  # if you touched the sampler or the table
```

Add an entry under *Unreleased* in [CHANGELOG.md](CHANGELOG.md). Write commit messages that say why, not only what.

## Reporting bugs

Include the output of `pulse doctor`. If something goes wrong while pulse runs, reproduce it with
`pulse --debug pulse.log` and attach the log, which holds no process names. A short recording
(`pulse record -d 30s bug.pulse`) helps with display bugs, but it does contain your process list and command lines.

## Releasing

On a Mac, because the macOS binaries need its SDK:

1. Run `make check race` and `make test-linux`. In CHANGELOG.md, move what is under *Unreleased* to
   `## [X.Y.Z] - date`. Commit, push, and wait for CI to pass.
2. `git tag -a vX.Y.Z -m "pulse vX.Y.Z" && git push origin vX.Y.Z`.
3. With the tag checked out and nothing changed: `make dist`, then
   `gh release create vX.Y.Z --verify-tag --title "pulse vX.Y.Z" --notes "..." dist/*`, with that changelog section as
   the notes.
4. `make tap`: it points the Homebrew formula at the release and pushes it. It needs `gh`, logged in, and write access
   to the tap.
