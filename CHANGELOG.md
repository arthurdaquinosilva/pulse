# Changelog

All notable changes to pulse. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.10.0] - 2026-12-31

### Added
- `f` in a process table switches between following the selected process and staying at the top, where the biggest
  consumers are. `g`, or moving back up to the first row, also returns to the top and stays there.

### Changed
- Process tables start at the top and stay there. They used to follow whichever process was first when pulse started,
  even if you had not selected it.

## [0.9.0] - 2026-12-23

### Added
- `v` on the Overview shows the top consumers of CPU, memory, disk and network side by side.
- Traffic per process on macOS, without root: a Top consumers card on the Network tab, and `net_rx_bytes_ps` and
  `net_tx_bytes_ps` for each process in the JSON output. Linux offers this only through eBPF, so it is not shown there.

## [0.8.0] - 2026-12-23

### Added
- The Memory tab has a Registers and caches card: the whole machine's registers, L1, L2 and L3, and how many of which
  size each core type has. In a shorter terminal it shrinks to one line of totals.
- `v` on the Memory or System tab shows each CPU separately: its load, its registers, its own L1 caches, and which
  other CPUs share its L2 and L3.
- A Learn topic, "Registers and caches".
- JSON: `system.registers`; `system.cpu_l1`, `cpu_l2` and `cpu_l3`, which cache each CPU uses; and `l1_count`,
  `l2_count` and `l3_count` in `system.clusters`.

### Changed
- The System tab's Memory hierarchy adds up every cache on the machine and says what each total is made of, instead of
  showing only the largest one. It has a row for the L1 instruction caches, and the register size comes from the
  instruction set instead of a fixed "~1 KiB".

### Fixed
- On chips where two core types share one L2 (M6), the System tab and `cpus_per_l2` count every CPU on it, not only
  those of one type.

## [0.7.2] - 2026-12-17

### Changed
- A space separates a sorted column's title from its arrow: `CPU% ▼` instead of `CPU%▼`. THR, IPC, READ/s, WRITE/s
  and POWER are one cell wider to make room.

## [0.7.1] - 2026-12-17

### Changed
- The Overview's Disk card shows how much of the root volume is used, not only the percentage:
  "/  76%  173 GiB used of 228 GiB". In a narrow card it keeps the shorter "/  76% of 228 GiB".

## [0.7.0] - 2026-12-16

### Added
- `--cards filled` (or `cards = "filled"` in the settings) draws each card on a background barely off the terminal's,
  instead of a border, as in the sibling tools. Bordered stays the default.

## [0.6.1] - 2026-12-15

### Added
- A Homebrew formula: `brew install arthurdaquinosilva/tap/pulse`.
- Release binaries for Intel Macs.

### Changed
- The Overview keeps its Network and Disk cards in smaller terminals (from about 120×38): when their graphs don't
  fit, each shrinks to one line with both directions' rates, a one-row graph of each, and the disk's fullness.
  Before, both cards disappeared below about 160×45.

### Fixed
- `make dist` builds for macOS 13 and later, not only for the version of the Mac it runs on, and never with a local
  `go.work`.

### Security
- Release binaries are built with Go 1.27.5, which fixes two standard-library vulnerabilities (in `encoding/json`
  and HTTP/2) present in the v0.6.0 binaries.

## [0.6.0] - 2026-12-14

### Added
- **Rewind.** pulse keeps the last 30 minutes in memory. `[` and `]` step one sample back or forward, `{` and `}`
  jump to the previous or next event (an observation appearing on the What's happening card), and `esc` returns to
  live. Every view shows that moment, graphs included; the footer becomes a timeline with the events marked, and a
  click on it jumps there. Each sample keeps its busiest processes (by CPU, memory, power and disk), about 20 KiB,
  so half an hour costs about 35 MiB. Signals are off while rewound. `--rewind DURATION` or `rewind` in the config
  file changes the window; 0 turns it off. Works in replays too.
- **Look inside a process.** The detail view gains pages, switched with `tab` and `←`/`→`:
  - **Threads**: every thread's name, state, CPU%, CPU time and IPC. On Apple Silicon, a bar shows how each
    thread's time divides between core types (from the kernel's per-thread, per-core-type counters); on Linux,
    the CPU each thread last ran on.
  - **Memory map**: the address space by kind (program, libraries, heap, stacks, mapped files, graphics, shared,
    reserved) with resident and reserved sizes, then every region with its addresses, permissions and file.
  - **Open files**: every descriptor, with the path, or for sockets the local and remote address and TCP state.
  Read live, only while the details are open; another user's process says why it can't be read.
- Learn topics on threads and core types, the address space, and file descriptors; `e` on each page opens its own.
- A process's detail view starts with its CPU history from the rewind buffer instead of an empty graph.

### Fixed
- The demo screenshots no longer show each sample twice in the graphs.

## [0.5.0] - 2026-12-14

### Added
- **What's happening.** The Overview opens with a few sentences on what the machine is doing and whether anything
  needs attention: memory pressure and swapping (with the largest process), a busy CPU and who is using it, work
  stuck on the efficiency cores, clocks held down, heat and thermal pressure, nearly full disks, container limits,
  GPU load. System processes get a plain description ("a virtual machine", "Spotlight indexing"). A condition must
  hold in two of the last three samples before it is shown; alerts show at once.
- **`e` explains what is on screen.** It opens the Learn topic behind the Overview's most important observation, the
  open process, or the current view; `esc` returns.
- **Clock speeds.** Each core's and cluster's average clock while running, and the share of time at each speed step,
  from IOReport and the power manager's frequency tables on macOS (no root) and cpufreq on Linux. Shown beside each
  cluster in the CPU card and in a new Clocks card on the Energy tab.
- **Heat.** Temperatures grouped by part (CPU, GPU, SSD, battery), fans and the OS's thermal-pressure verdict on macOS
  (SMC, no root); hwmon or thermal zones, fans and the thermal-throttling rate on Linux. A new Heat card on the
  Energy tab.
- `snapshot.clocks` and `snapshot.thermal` in the JSON output; `pulse_cpu_*frequency_mhz`,
  `pulse_temperature_celsius`, `pulse_fan_speed_rpm`, `pulse_thermal_pressure` and `pulse_thermal_throttles_ps` in
  the Prometheus metrics; clock and heat checks in `pulse doctor` and the debug log.
- Learn topics on clock speed (DVFS), heat and thermal pressure, disk space, and how the What's happening card
  decides what to say.

### Changed
- The UI is built on [tuikit](https://github.com/arthurdaquinosilva/tuikit), the kit shared with pulse's sibling
  tools; the screens look the same. Two layout fixes came with it: a card narrower than its title no longer draws
  its top border one cell too wide, and a status message makes the footer drop its least important hints first
  instead of cutting off "q quit".
- `make test-linux` ignores a local `go.work`.

## [0.4.0] - 2026-12-11

### Added
- **Hardware power and GPU.** On macOS, whole-machine power from the SMC and per-domain energy (CPU, GPU, ANE, DRAM,
  whichever the chip publishes) from IOReport, without root; GPU utilisation and memory from IOKit. On Linux,
  RAPL package/core/DRAM power (root on most distributions) with counter wrap-around handled, and AMD GPU utilisation.
  Shown in the Energy tab, the CPU card and the System tab.
- **Container awareness.** On Linux, pulse reads the cgroup v1/v2 limits that apply to it (the tightest along the
  path), the cgroup's working set and CPU use against them, CFS throttling, and the CPU affinity mask. Shown in the
  Overview, Memory and System views.
- **Record and replay.** `pulse record FILE` samples without a UI; `pulse --record FILE` records while you watch;
  `pulse replay FILE` plays it back with speed control. Recordings are compressed JSON lines that survive being cut
  off mid-write.
- **Prometheus exporter.** `pulse serve` exposes metrics at `/metrics`, bound to localhost by default, with optional
  per-process series for the busiest processes.
- **Streaming JSON.** `pulse --json --stream [-n N]` prints one snapshot per interval as JSON lines.
- **Settings and session.** `~/.config/pulse/config.toml` (create it with `pulse config --init`) and a remembered
  session: view, sort, tree mode and interval. New flags `--tab`, `--sort`, `--tree`, `--theme`, `--config`,
  `--no-state`.
- **Themes.** `dark`, `light`, `colorblind` (Okabe–Ito) and `mono`. `NO_COLOR` selects mono, which keeps meaning
  through bold, reverse video and distinct glyphs for stacked bars.
- **`pulse doctor`** checks which metrics work on this machine and explains the ones that don't (no RAPL access,
  kernel without PSI, an unsupported GPU driver…), with what to do about it. Paste it into bug reports.
- **`--debug FILE`** (UI, `record`, `serve`) writes a diagnostic log: system, settings, which optional metrics are
  missing and why, and sample timings. It contains no process names.
- Reference documentation for the JSON output ([docs/json.md](docs/json.md)) and the Prometheus metrics
  ([docs/metrics.md](docs/metrics.md)), with a compatibility policy; tests fail if either falls out of date.
- Shell completions (`pulse completion bash|zsh|fish`) and a man page, installed by `make install`.
- Process state letters and `has_rusage` in JSON output.

### Changed
- **Breaking: the JSON output has a stable, versioned schema.** Every document now starts with `"schema": 1` and
  the pulse version. All field names are snake_case with their unit as a suffix (`memory.used` → `memory.used_bytes`,
  `cpu.total.user` → `cpu.total.user_ratio`, `system.MemTotal` → `system.memory_total_bytes`, …), and
  `--json --stream` lines have the same shape as `--json` output. See [docs/json.md](docs/json.md).
- One blank row above the logo, so the header no longer touches the terminal's top edge.
- `pulse version` and exit status 2 for command-line mistakes.

### Fixed
- A corrupt or hostile `/proc/stat` or cpulist (`cpu99999999`, `0-4294967295`) no longer makes pulse allocate without
  bound; CPU indices are capped at the kernel's own limit.
- The tree view no longer drops processes whose parent links form a loop (possible while PIDs are being recycled).

### Quality
- Fuzz tests for every procfs/sysfs parser, `kern.procargs2` and the SVG renderer; CI fuzzes on every push and for
  longer weekly.
- `make probe-check`: the C probe runs under AddressSanitizer and UBSan, with Mach port and heap leak checks.
- Benchmarks at 800 and 5000 processes (`make bench`), a live overhead measurement (`make overhead`) and a soak test
  that fails if memory grows while processes churn.
- CI adds staticcheck on Linux and macOS, govulncheck, a capped-container test and Dependabot.

## [0.3.2] - 2026-12-11
### Changed
- Overview: a blank row between consecutive core strips, so three core types no longer run together.
- README hero image rendered with headless Chrome (`make hero`).

## [0.3.1] - 2026-12-11
### Changed
- A two-row "pulse" logo replaces the diamond; the header grows one row so tabs never compete with the status.

## [0.3.0] - 2026-12-11
### Added
- Memory, Energy, Disk and Network tabs (keys 5–8), each with its own process table.

## [0.2.0] - 2026-12-10
### Changed
- Redesigned UI: padded cards, one headline number per card, thin bars, a calmer palette.

## [0.1.0] - 2026-12-10
### Added
- First release: macOS (Mach, libproc, sysctl, IOKit) and Linux (`/proc`, `/sys`) sources; Overview, Processes,
  System and Learn views; per-process IPC and power on macOS; `--json`.

[Unreleased]: https://github.com/arthurdaquinosilva/pulse/compare/v0.10.0...HEAD
[0.10.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.7.2...v0.8.0
[0.7.2]: https://github.com/arthurdaquinosilva/pulse/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/arthurdaquinosilva/pulse/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/arthurdaquinosilva/pulse/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.3.2...v0.4.0
[0.3.2]: https://github.com/arthurdaquinosilva/pulse/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/arthurdaquinosilva/pulse/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/arthurdaquinosilva/pulse/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/arthurdaquinosilva/pulse/releases/tag/v0.1.0
