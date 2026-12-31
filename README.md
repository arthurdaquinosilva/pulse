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

- **It tells you what's happening.** The Overview opens with a few plain sentences: memory pressure and who causes it, a busy CPU and which process (naming system processes like *a virtual machine* or *Spotlight indexing*), work stuck on the efficiency cores, clocks held down, heat, nearly full disks, container limits. Press `e` on anything to open the Learn topic behind it.
- **Clock speeds and heat.** Each cluster's real clock, averaged over the time its cores were running, and a histogram of time at each speed step (DVFS). Temperatures by part, fans and the OS's thermal-pressure verdict. From IOReport and the SMC on macOS without root, cpufreq and hwmon on Linux.
- **Real CPU topology.** Cores are grouped by cluster (Efficiency, Performance, Super…) as the hardware reports them, not assumed. User time and kernel time are shown separately.
- **Memory as the OS sees it.** App / Wired / Compressed / Cached / Free on macOS, and Apps / Kernel / zswap / Cache / Free on Linux. Also compression ratio, swap, paging rates, and the kernel's own *memory pressure* verdict.
- **Hardware counters per process.** **IPC** (instructions per cycle) shows whether a program keeps the core busy or stalls on memory. **Power in watts** per process is shown too (macOS).
- **Measured power and GPU.** Whole-machine watts from the SMC and per-domain energy from IOReport on macOS, without root; RAPL package power and AMD GPU load on Linux.
- **Container-aware.** Inside Docker or Kubernetes, pulse shows usage against the cgroup's memory and CPU limits, CPU throttling and the allowed cores, not the host's totals.
- **Rewind.** Press `[` to step back through the last half hour, or `{` to jump to the moment something changed ("memory is tight", "the disk is 97% full"). Every view shows that moment, graphs included, and the footer becomes a timeline you can click. `esc` returns to live.
- **Look inside a process.** A process's details have pages for its threads (each one's CPU, and on Apple Silicon the share of its time on each core type), its memory map (code, libraries, heap, stacks and mapped files, region by region, like `vmmap`), and its open files and network connections with their state. No root needed for your own processes.
- **Record, replay, export.** Record a session and replay it later at any speed, stream JSON lines, or serve Prometheus metrics.
- **Full process management.** Sort by any column, filter, tree view, a live detail page, and SIGTERM/SIGKILL with confirmation.
- **One tab per resource, like Activity Monitor.** Memory, Energy, Disk and Network each explain their resource and rank every process by it.
- **Light on resources.** One live sample of ~800 processes takes ~1.1 ms (about 0.1% of one core at a 1 s refresh); a frame renders in under 1 ms, and still in ~1.2 ms with 5,000 processes in tree view. Clock speeds and temperatures add up to about 1 ms on Apple Silicon: the SMC answers slowly, so pulse refreshes a few of its sensors per sample, each within seven samples.
- **Adapts to any terminal** from 70×20 to ultrawide, with mouse support, dark, light, colour-blind-safe and monochrome themes, and `NO_COLOR` support.

<table>
<tr>
<td width="50%"><img src="docs/processes.svg" alt="Processes view with IPC, disk I/O and power columns"><br><sub><b>Processes</b>: sort, filter, tree view. IPC, disk I/O and power per process.</sub></td>
<td width="50%"><img src="docs/details.svg" alt="Process detail view"><br><sub><b>Details</b>: full command line, CPU history, memory footprint, page faults, context switches, syscalls.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/threads.svg" alt="A process's threads"><br><sub><b>Threads</b>: each thread's CPU, time and IPC, and how its time splits between performance and efficiency cores.</sub></td>
<td width="50%"><img src="docs/memorymap.svg" alt="A process's memory map"><br><sub><b>Memory map</b>: what the address space holds, by kind and region by region, resident against reserved.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/system.svg" alt="System view with CPU topology and memory hierarchy"><br><sub><b>System</b>: per-cluster caches and live core load, plus a memory-hierarchy latency ladder ("if one cycle took one second").</sub></td>
<td width="50%"><img src="docs/learn.svg" alt="Learn view glossary"><br><sub><b>Learn</b>: what each metric means, why it behaves as it does, and which kernel interface it comes from.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/memory.svg" alt="Memory tab"><br><sub><b>Memory</b>: what each category means, pressure history, swap, compression and paging, the registers and caches on the chip, with processes ranked by memory.</sub></td>
<td width="50%"><img src="docs/energy.svg" alt="Energy tab"><br><sub><b>Energy</b>: total power, the top consumers, each cluster's clock and time at each speed, temperatures, fans and thermal pressure, and processes ranked by watts (macOS).</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/disk.svg" alt="Disk tab"><br><sub><b>Disk</b>: throughput, IOPS, latency and bytes per operation, volume usage, and processes ranked by disk I/O.</sub></td>
<td width="50%"><img src="docs/network.svg" alt="Network tab"><br><sub><b>Network</b>: throughput, packet rates and average packet size, the processes using the network (macOS), and every interface.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/percpu.svg" alt="Registers and caches of each CPU"><br><sub><b>Memory per CPU</b> (<code>v</code>): each CPU's registers and L1 caches, and which CPUs share its L2 and L3.</sub></td>
<td width="50%"><img src="docs/consumers.svg" alt="Top consumers of CPU, memory, disk and network"><br><sub><b>Top consumers</b> (<code>v</code> on the Overview): the processes that use the most CPU, memory, disk and network.</sub></td>
</tr>
</table>

## Install

**With Homebrew**, on macOS or Linux (the man page and shell completions come too):

```sh
brew install arthurdaquinosilva/tap/pulse
```

**Prebuilt binaries** are attached to each [GitHub release](https://github.com/arthurdaquinosilva/pulse/releases): `pulse-darwin-arm64` and `pulse-darwin-amd64` for macOS 13 or later, plus static `pulse-linux-amd64` and `pulse-linux-arm64`.

```sh
gh release download --repo arthurdaquinosilva/pulse --pattern 'pulse-darwin-arm64'
chmod +x pulse-darwin-arm64 && mv pulse-darwin-arm64 /usr/local/bin/pulse
```

**From source** (Go 1.26+; on macOS, the Xcode Command Line Tools for cgo):

```sh
git clone git@github.com:arthurdaquinosilva/pulse.git && cd pulse
make install          # → /usr/local/bin/pulse and its man page   (PREFIX=~/.local to change)
```

Shell completions: `source <(pulse completion bash)`, `pulse completion zsh > "${fpath[1]}/_pulse"`, or `pulse completion fish > ~/.config/fish/completions/pulse.fish`.

The Linux binaries are a single static file with no dependencies. Copy one to any server and run it.

## Usage

```sh
pulse                          # interactive UI, 1 s refresh
pulse -i 500ms --tab memory    # faster refresh (minimum 250ms), open on the Memory tab
pulse --theme light            # also: colorblind, mono (the default under NO_COLOR)
pulse --cards filled           # cards on a background instead of a border
sudo pulse                     # other users' processes in full (macOS), RAPL power (Linux)

pulse --json | jq .snapshot.memory                          # one snapshot
pulse --json --stream -i 2s | jq -c '.snapshot.cpu.total'   # a JSON line per interval

pulse record -d 1h -i 2s night.pulse     # record without the UI…
pulse replay --speed 32 night.pulse      # …and watch it back later
pulse serve --top 10                     # Prometheus metrics on 127.0.0.1:9842/metrics
pulse doctor                             # what works on this machine, and why not
```

`pulse doctor` shows which metrics work on your machine and why the others don't. The JSON output and the
Prometheus metrics are documented field by field, with a compatibility promise, in [docs/json.md](docs/json.md) and
[docs/metrics.md](docs/metrics.md).

Rewind keeps the last 30 minutes (`--rewind 1h` for more, at most 3,600 samples; `--rewind 0` to turn it off). It stores each sample with only its busiest processes, about 20 KiB a sample, so half an hour costs about 35 MiB.

pulse remembers the view, sort, tree mode and interval between runs. To pin settings instead, run `pulse config --init` and edit `~/.config/pulse/config.toml`; `pulse config` shows where everything lives. Precedence: defaults, then the last session, then the config file, then flags. See `man pulse` for everything.

| Key | Action |
|---|---|
| `1` `2` `3` `4` / `tab` | Overview · Processes · System · Learn |
| `5` `6` `7` `8` | Memory · Energy · Disk · Network |
| `↑↓` `j k` `pgup pgdn` `G` / click | select a process and follow it as it moves |
| `g` · `f` | go to the top and stay there · switch between following and staying at the top |
| `enter` | live process details |
| `v` | in Overview: the top consumers of CPU, memory, disk and network |
| `v` | in Memory and System: the registers and caches of each CPU |
| `e` | explain what is on screen (opens its Learn topic; `esc` returns) |
| `[` `]` · `{` `}` | rewind: one sample back / forward · previous / next event (`esc`: live) |
| `/` · `esc` | filter · clear / back |
| `c m w i d T p n` | sort by CPU, memory, power\*, IPC\*, disk, CPU time, PID, name (press again to reverse) |
| `t` · `u` | tree view · only my processes |
| `x` · `X` | SIGTERM · SIGKILL (asks for confirmation) |
| `space` · `+` `-` | pause · change refresh interval (replay: speed) |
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
| Machine power | ✅ SMC + IOReport, no root | RAPL (root on most distributions) |
| GPU load | ✅ Apple and other IOAccelerator GPUs | AMD (`amdgpu`) |
| Clock speeds | ✅ per core, time at each step | cpufreq: time at each step, or the current speed |
| Heat | ✅ CPU, GPU, SSD, battery sensors, fans, thermal pressure | hwmon / thermal zones, fans, throttling rate |
| Container limits | — | ✅ cgroup v1 and v2, CPU affinity |
| Other users' processes without root | name / PID / owner only | everything except disk I/O and executable path |

Linux works on bare metal, in VMs and inside containers.

## How it works

```
cmd/pulse            commands and flags: the UI, --json, record, replay, serve, doctor
internal/darwin      probe.c  ── C calls into Mach / libproc / sysctl / IOKit
                     source.go ─ cgo bridge implementing metrics.Source
                     topology.go reconciles perf levels with device-tree clusters
internal/linux       parse.go ── pure parsers for /proc and /sys formats
                     source.go ─ metrics.Source reading files under a configurable root
internal/platform    picks the Source for the running OS (build tags)
internal/metrics     Source interface (raw cumulative counters) + Capabilities
                     Sampler: diffs two readings → rates & percentages → Snapshot
internal/ui          Bubble Tea model and pulse's views
internal/doctor      pulse doctor; record, export and config are their own packages
```

The look itself (cards, bars, graphs, header and tabs, themes, help and Learn screens, SVG screenshots) lives in
**tuikit**, a separate module shared with sibling tools, so they all look and behave alike. Its design guide is
`DESIGN.md` in that repository.

The design rule is that **a `Source` only reads cumulative counters, and the `Sampler` does all the math.** The kernel never says "CPU is 40% busy". It says "this core has spent N ticks idle since boot", and a monitor divides the difference between two readings by the wall-clock time between them. Keeping that split makes the math testable against a fake source. Adding Linux took one new `Source` and almost no changes elsewhere. A `Capabilities` struct tells the UI which optional metrics exist, so it hides a column instead of showing zeros.

Sampling runs off the UI goroutine. The next tick is scheduled only after a sample returns, so two samples never overlap and the sampler needs no locks.

## Where every number comes from

<details>
<summary><b>macOS</b></summary>

| Metric | Kernel interface |
|---|---|
| Per-core CPU ticks | `host_processor_info(PROCESSOR_CPU_LOAD_INFO)` |
| Core clusters | `sysctl hw.perflevelN.*` + IORegistry `IODeviceTree:/cpus` → `cluster-type` |
| Cache sizes, and which CPUs share them | `sysctl hw.perflevelN.*` (`l1icachesize`, `l1dcachesize`, `l2cachesize`, `cpusperl2`, `sharesl2`) + IORegistry `IODeviceTree:/cpus` → `logical-cluster-id` |
| Registers | not measured: what the instruction set defines (`hw.machine`, `hw.optional.avx*`) |
| Memory pages, faults, compressor | `host_statistics64(HOST_VM_INFO64)` |
| Memory pressure | `sysctl kern.memorystatus_vm_pressure_level`, `kern.memorystatus_level` |
| Swap | `sysctl vm.swapusage` |
| Load average | `getloadavg(3)` |
| Process list | `proc_listpids(PROC_ALL_PIDS)` |
| Process CPU time, RSS, threads, faults, ctx switches, syscalls | `proc_pidinfo(PROC_PIDTASKALLINFO)` |
| Footprint, disk I/O, instructions, cycles, energy | `proc_pid_rusage(RUSAGE_INFO_V6)` |
| Command line | `sysctl kern.procargs2` |
| Network | `sysctl NET_RT_IFLIST2` (64-bit `if_data64` counters) |
| Traffic per process | NetworkStatistics `NStatManager`, per connection (private framework, as `nettop` uses) |
| Disk I/O | IOKit `IOBlockStorageDriver` → `Statistics` |
| Volumes | `getfsstat(2)` |
| Whole-machine power | AppleSMC key `PSTR` |
| Power per domain (CPU, GPU, ANE, DRAM) | IOReport `Energy Model` channels (private framework) |
| GPU utilisation and memory | IOKit `IOAccelerator` → `PerformanceStatistics` |
| Clock speeds | IOReport `CPU Stats` → `CPU Core Performance States` (residency per step) + IORegistry `pmgr` → `voltage-states1-sram`, `voltage-states5-sram` (the frequency of each step) |
| Temperatures and fans | AppleSMC keys `Tp*` `Te*` (CPU), `Tg*` (GPU), `TH*` (SSD), `TB*` (battery); `F0Ac`, `F0Mn`, `F0Mx` |
| Thermal pressure | `notify_get_state("com.apple.system.thermalpressurelevel")` |

</details>

<details>
<summary><b>Linux</b></summary>

| Metric | Kernel interface |
|---|---|
| Per-core CPU ticks, boot time | `/proc/stat` |
| Core types | `/sys/devices/cpu_core\|cpu_atom/cpus`, `cpuN/cpu_capacity`, `cpufreq/cpuinfo_max_freq` |
| Caches, SMT topology | `/sys/devices/system/cpu/cpuN/cache/index*/`, `topology/core_id` |
| Registers | not measured: what the instruction set defines, with `/proc/cpuinfo` flags for AVX |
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
| Container limits | `/proc/self/cgroup` → `memory.max`/`memory.limit_in_bytes`, `cpu.max`/`cpu.cfs_quota_us`, `cpu.stat`, `memory.stat` |
| Allowed CPUs | `sched_getaffinity(2)` |
| CPU package power | `/sys/class/powercap/intel-rapl:*/energy_uj` |
| GPU utilisation | `/sys/class/drm/cardN/device/gpu_busy_percent` |
| Clock speeds | `cpuN/cpufreq/stats/time_in_state`, else `scaling_cur_freq`; `cpuinfo_max_freq` |
| Temperatures and fans | `/sys/class/hwmon/*/temp*_input`, `fan*_input`; `/sys/class/thermal/thermal_zone*` without hwmon |
| Thermal throttling | `cpuN/thermal_throttle/core_throttle_count` |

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
- **Containers see the host's `/proc/meminfo`.** A container capped at 512 MiB on a 64 GiB host looks nearly empty to tools that only read `/proc`. pulse walks its cgroup path and uses the tightest limit along it, and counts the working set (usage minus inactive file cache), as `docker stats` does.
- **RAPL counters wrap** every few minutes under load, at `max_energy_range_uj`. pulse detects the wrap and keeps a 64-bit total.
- **SMC structs are 80 bytes, not what the headers suggest.** The `AppleSMC` user client takes a fixed-layout struct; one byte of padding off and every call fails quietly.
- **Bubble Tea v1 probes the terminal's background colour in `init()`** and can stall 5 s on terminals that never reply. `tuikit/termsetup` turns the probe off, relying on Go's spec-defined package init order.

## Development

```sh
make check            # gofmt + vet + tests
make race             # tests under the race detector
make lint vuln        # staticcheck and govulncheck
make fuzz             # fuzz every parser (FUZZTIME=30s each)
make bench            # sampler and UI benchmarks at 800 and 5000 processes
make overhead         # pulse's own CPU cost on your machine
make probe-check      # macOS: the C probe under ASan/UBSan, plus Mach port and heap leak checks
make frames           # print real UI frames rendered from your machine
make screenshots      # regenerate docs/*.svg from the demo data
make hero             # render docs/hero.png, the README banner (needs Chrome)
make test-linux       # full suite + live frames on a Linux kernel, then cgroup limits in a capped container (Docker)
make dist             # release binaries into dist/
```

- The Linux `Source` reads every path under a configurable root. Its tests run the real implementation against fake `/proc` and `/sys` trees (Intel hybrid, homogeneous, kernel threads, D-state processes, virtual NICs), so they pass on macOS too.
- `internal/ui/render_test.go` renders every view at sizes from 70×20 to 220×60. It checks that each frame exactly fills the terminal, with no overflowing or missing lines.
- Every procfs/sysfs parser, `kern.procargs2` and the SVG renderer has a fuzz target, since process names and command lines are chosen by other users.
- CI runs on macOS, Linux x86-64 and Linux arm64, and cross-compiles for riscv64. It also runs staticcheck, govulncheck, short fuzzing (longer weekly), the probe sanitizer check and the container test.

See [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md) and [CHANGELOG.md](CHANGELOG.md).

## Roadmap

- **A deeper process view.** Threads and the cluster each runs on, the memory map (code, heap, stacks, libraries), open files and sockets.

- **CPU and Neural Engine power on newer Macs.** On the M6 with macOS 27, IOReport publishes only GPU energy to unprivileged processes, so pulse shows the SMC whole-machine figure with the GPU as its one known part.
- **Intel and NVIDIA GPUs on Linux** (perf events and NVML).
- **Per-process IPC on Linux** via `perf_event_open(2)`, subject to `perf_event_paranoid`.
- **Windows and BSD** are not supported. pulse exits with a clear error there.

## License

[MIT](LICENSE)
