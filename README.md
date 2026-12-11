<div align="center">

# pulse

**A modern system monitor for macOS and Linux that explains what it shows.**

Every number comes straight from the kernel, with a note on what it means in computer-organization terms.

[![CI](https://github.com/arthurdaquinosilva/pulse/actions/workflows/ci.yml/badge.svg)](https://github.com/arthurdaquinosilva/pulse/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/go-1.26-00ADD8?logo=go&logoColor=white)
![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-7aa2f7)
[![License: MIT](https://img.shields.io/badge/license-MIT-9ece6a)](LICENSE)

<img src="docs/hero.png" alt="pulse overview: CPU clusters, memory, network, disk and top processes" width="100%">

</div>

pulse is in the spirit of `htop` and `mactop`, but built for people who want to understand the machine, not only watch it. It never parses the output of `ps`, `vm_stat`, `free` or `top`. On macOS it calls Mach, libproc, sysctl and IOKit directly; on Linux it reads `/proc` and `/sys`. A built-in **Learn** view and the [data-source tables](#where-every-number-comes-from) below say where each value comes from.

> Screenshots are rendered from pulse's built-in demo data (`make screenshots`, `make hero`), not from a real machine.

## Highlights

- **Real CPU topology.** Cores are grouped by cluster (Efficiency, Performance, Super…) as the hardware reports them, not assumed. User time and kernel time are shown separately.
- **Memory as the OS sees it.** App / Wired / Compressed / Cached / Free on macOS, and Apps / Kernel / zswap / Cache / Free on Linux. Also compression ratio, swap, paging rates, and the kernel's own *memory pressure* verdict.
- **Hardware counters per process.** **IPC** (instructions per cycle) shows whether a program keeps the core busy or stalls on memory. **Power in watts** per process is shown too (macOS).
- **Full process management.** Sort by any column, filter, tree view, a live detail page, and SIGTERM/SIGKILL with confirmation.
- **One tab per resource, like Activity Monitor.** Memory, Energy, Disk and Network each explain their resource and rank every process by it.
- **Light on resources.** One sample of ~770 processes takes ~3 ms; a frame renders in ~1.5 ms.
- **Adapts to any terminal** from 70×20 to ultrawide, with mouse support and a `--json` mode for scripts.

<table>
<tr>
<td width="50%"><img src="docs/processes.svg" alt="Processes view with IPC, disk I/O and power columns"><br><sub><b>Processes</b>: sort, filter, tree view. IPC, disk I/O and power per process.</sub></td>
<td width="50%"><img src="docs/details.svg" alt="Process detail view"><br><sub><b>Details</b>: full command line, CPU history, memory footprint, page faults, context switches, syscalls.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/system.svg" alt="System view with CPU topology and memory hierarchy"><br><sub><b>System</b>: per-cluster caches and live core load, plus a memory-hierarchy latency ladder ("if one cycle took one second").</sub></td>
<td width="50%"><img src="docs/learn.svg" alt="Learn view glossary"><br><sub><b>Learn</b>: what each metric means, why it behaves as it does, and which kernel interface it comes from.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/memory.svg" alt="Memory tab"><br><sub><b>Memory</b>: what each category means, pressure history, swap, compression and paging, with processes ranked by memory.</sub></td>
<td width="50%"><img src="docs/energy.svg" alt="Energy tab"><br><sub><b>Energy</b>: total power, energy used, the top consumers, and processes ranked by watts (macOS).</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/disk.svg" alt="Disk tab"><br><sub><b>Disk</b>: throughput, IOPS, latency and bytes per operation, volume usage, and processes ranked by disk I/O.</sub></td>
<td width="50%"><img src="docs/network.svg" alt="Network tab"><br><sub><b>Network</b>: throughput, packet rates and average packet size, and every interface.</sub></td>
</tr>
</table>

## Install

**Prebuilt binaries** are attached to each [GitHub release](https://github.com/arthurdaquinosilva/pulse/releases): `pulse-darwin-arm64`, plus static `pulse-linux-amd64` and `pulse-linux-arm64`.

```sh
gh release download --repo arthurdaquinosilva/pulse --pattern 'pulse-darwin-arm64'
chmod +x pulse-darwin-arm64 && mv pulse-darwin-arm64 /usr/local/bin/pulse
```

**From source** (Go 1.26+; on macOS, the Xcode Command Line Tools for cgo):

```sh
git clone git@github.com:arthurdaquinosilva/pulse.git && cd pulse
make install          # → /usr/local/bin/pulse   (PREFIX=~/.local to change)
```

The Linux binaries are a single static file with no dependencies. Copy one to any server and run it.

## Usage

```sh
pulse                 # interactive UI, 1 s refresh
pulse -i 500ms        # faster refresh (minimum 250ms)
pulse --json | jq .snapshot.memory
sudo pulse            # also show CPU/memory of other users' processes (macOS)
```

| Key | Action |
|---|---|
| `1` `2` `3` `4` / `tab` | Overview · Processes · System · Learn |
| `5` `6` `7` `8` | Memory · Energy · Disk · Network |
| `↑↓` `j k` `pgup pgdn` `g G` | move selection |
| `enter` | live process details |
| `/` · `esc` | filter · clear / back |
| `c m w i d T p n` | sort by CPU, memory, power\*, IPC\*, disk, CPU time, PID, name (press again to reverse) |
| `t` · `u` | tree view · only my processes |
| `x` · `X` | SIGTERM · SIGKILL (asks for confirmation) |
| `space` · `+` `-` | pause · change refresh interval |
| `?` · `q` | help · quit |

\* macOS only. The help screen and footer show only the keys your platform supports.

## Platforms

| | macOS (Apple Silicon & Intel) | Linux (x86-64, arm64, riscv64, …) |
|---|---|---|
| Kernel interface | Mach / libproc / sysctl / IOKit via cgo | `/proc` + `/sys`, pure Go |
| Binary | built with the Xcode Command Line Tools | **static**, cross-compiles from anywhere |
| Core types | clusters from the device tree | Intel hybrid P/E · ARM big.LITTLE · otherwise one group |
| Memory | App · Wired · Compressed · Cached · Free | Apps · Kernel · zswap · Cache · Free |
| Memory pressure | kernel's Normal / Warning / Critical | PSI (`/proc/pressure/memory`) |
| Per-process IPC & power | ✅ hardware counters, energy | — (columns hidden; Energy tab ranks by CPU time) |
| Other users' processes without root | name / PID / owner only | everything except disk I/O and executable path |

Linux works on bare metal, in VMs and inside containers.

## How it works

```
cmd/pulse            flags, --json, program start
internal/darwin      probe.c  ── C calls into Mach / libproc / sysctl / IOKit
                     source.go ─ cgo bridge implementing metrics.Source
                     topology.go reconciles perf levels with device-tree clusters
internal/linux       parse.go ── pure parsers for /proc and /sys formats
                     source.go ─ metrics.Source reading files under a configurable root
internal/platform    picks the Source for the running OS (build tags)
internal/metrics     Source interface (raw cumulative counters) + Capabilities
                     Sampler: diffs two readings → rates & percentages → Snapshot
internal/ui          Bubble Tea model, views, widgets (bars, area graphs, panels)
internal/ansisvg     renders terminal frames as SVG for the screenshots above
internal/format      bytes (IEC), rates, durations
```

The design rule is that **a `Source` only reads cumulative counters, and the `Sampler` does all the math.** The kernel never says "CPU is 40% busy". It says "this core has spent N ticks idle since boot", and a monitor divides the difference between two readings by the wall-clock time between them. Keeping that split makes the math testable against a fake source. Adding Linux took one new `Source` and almost no changes elsewhere. A `Capabilities` struct tells the UI which optional metrics exist, so it hides a column instead of showing zeros.

Sampling runs off the UI goroutine. The next tick is scheduled only after a sample returns, so two samples never overlap and the sampler needs no locks.

## Where every number comes from

<details>
<summary><b>macOS</b></summary>

| Metric | Kernel interface |
|---|---|
| Per-core CPU ticks | `host_processor_info(PROCESSOR_CPU_LOAD_INFO)` |
| Core clusters | `sysctl hw.perflevelN.*` + IORegistry `IODeviceTree:/cpus` → `cluster-type` |
| Memory pages, faults, compressor | `host_statistics64(HOST_VM_INFO64)` |
| Memory pressure | `sysctl kern.memorystatus_vm_pressure_level`, `kern.memorystatus_level` |
| Swap | `sysctl vm.swapusage` |
| Load average | `getloadavg(3)` |
| Process list | `proc_listpids(PROC_ALL_PIDS)` |
| Process CPU time, RSS, threads, faults, ctx switches, syscalls | `proc_pidinfo(PROC_PIDTASKALLINFO)` |
| Footprint, disk I/O, instructions, cycles, energy | `proc_pid_rusage(RUSAGE_INFO_V6)` |
| Command line | `sysctl kern.procargs2` |
| Network | `sysctl NET_RT_IFLIST2` (64-bit `if_data64` counters) |
| Disk I/O | IOKit `IOBlockStorageDriver` → `Statistics` |
| Volumes | `getfsstat(2)` |

</details>

<details>
<summary><b>Linux</b></summary>

| Metric | Kernel interface |
|---|---|
| Per-core CPU ticks, boot time | `/proc/stat` |
| Core types | `/sys/devices/cpu_core\|cpu_atom/cpus`, `cpuN/cpu_capacity`, `cpufreq/cpuinfo_max_freq` |
| Caches, SMT topology | `/sys/devices/system/cpu/cpuN/cache/index*/`, `topology/core_id` |
| Memory categories, zswap | `/proc/meminfo` |
| Faults, major faults, swap-in/out | `/proc/vmstat` |
| Memory pressure | `/proc/pressure/memory` (PSI) |
| Load average | `/proc/loadavg` |
| Process CPU time, state, faults, threads | `/proc/[pid]/stat` |
| Owner, private memory, context switches | `/proc/[pid]/status` |
| Per-process disk I/O | `/proc/[pid]/io` |
| Command line, executable | `/proc/[pid]/cmdline`, `/proc/[pid]/exe` |
| Network | `/proc/net/dev` + `/sys/class/net/<if>/{flags,device}` |
| Disk I/O | `/proc/diskstats` (whole physical disks only) |
| Volumes | `/proc/self/mounts` + `statfs(2)` |

</details>

### Low-level gotchas pulse handles

- **Mach time is not nanoseconds on Apple Silicon.** Process CPU times are in 24 MHz ticks and must be scaled by `mach_timebase_info` (125/3). Skipping this under-reports CPU by about 40×.
- **PIDs are recycled.** Processes are keyed by (PID, start time), so a new process never inherits its predecessor's counters.
- **32-bit network counters wrap at 4 GiB.** `getifaddrs()`'s `if_data` would wrap, so pulse reads the 64-bit table.
- **CPU numbering differs by chip.** On some chips the efficiency cores come first, and the performance classes are tagged `P`/`M` in the device tree. pulse matches tags to perf levels by name, then by unique core count, then by order.
- **`mach_host_self()` leaks a port right per call.** pulse acquires it once.
- **Linux CPU times are in USER_HZ (1/100 s) ticks.** That's why per-process CPU% on Linux moves in ~1% steps at a 1 s refresh.
- **`/proc/[pid]/stat` command names may contain spaces and `)`.** pulse parses from the *last* `)`, and recovers names truncated to 15 characters from `argv[0]`.
- **Double counting.** Partitions, device-mapper, md and loop devices sit on top of physical disks, and bridges and veths on top of physical NICs. pulse sums only the physical layer.
- **iowait is idle time,** not busy time: the core was free to run something else.
- **Bubble Tea v1 probes the terminal's background colour in `init()`** and can stall 5 s on terminals that never reply. `internal/termsetup` turns the probe off, relying on Go's spec-defined package init order.

## Development

```sh
make check            # gofmt + vet + tests
make race             # tests under the race detector
make frames           # print real UI frames rendered from your machine
make screenshots      # regenerate docs/*.svg from the demo data
make hero             # render docs/hero.png, the README banner (needs Chrome)
make test-linux       # full suite + live frames on a Linux kernel, in Docker
make dist             # release binaries into dist/
```

- The Linux `Source` reads every path under a configurable root. Its tests run the real implementation against fake `/proc` and `/sys` trees (Intel hybrid, homogeneous, kernel threads, D-state processes, virtual NICs), so they pass on macOS too.
- `internal/ui/render_test.go` renders every view at sizes from 70×20 to 220×60. It checks that each frame exactly fills the terminal, with no overflowing or missing lines.
- CI runs on macOS, Linux x86-64 and Linux arm64, and cross-compiles for riscv64.

## Roadmap

- **GPU, Neural Engine and whole-chip power.** On macOS this needs Apple's private IOReport framework (what `mactop` and `powermetrics` use). On Linux the equivalents are RAPL (`/sys/class/powercap`) and per-vendor GPU interfaces.
- **Per-process IPC on Linux** via `perf_event_open(2)`, subject to `perf_event_paranoid`.
- **Windows and BSD** are not supported. pulse exits with a clear error there.

## License

[MIT](LICENSE)
