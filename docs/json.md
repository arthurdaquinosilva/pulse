# pulse JSON output, schema 1

`pulse --json` prints one JSON document. `pulse --json --stream` prints one document per interval, one per line
([JSON Lines](https://jsonlines.org/)); each line stands alone, with the system info repeated. Recordings
(`pulse record`) store the same snapshots, compressed.

```sh
pulse --json | jq '.snapshot.memory.used_bytes'
pulse --json --stream -i 2s | jq -c '{t: .snapshot.time, cpu: (1 - .snapshot.cpu.total.idle_ratio)}'
```

## Compatibility

- `schema` changes only when a field is **renamed, removed or changes meaning**. Check it if you parse the output.
- **New fields can appear in any release** without a schema change. Ignore fields you don't know.
- Optional sections (`limits`, `power`, `gpu`) are absent when the machine can't provide them, not zero.
- A value pulse could not read is `0` (or `false`, or `""`). For processes, `restricted: true` means the kernel
  withheld most details because the process belongs to another user. Run `pulse doctor` to see what is
  available on a machine and why.

## Naming

| Suffix | Unit |
|---|---|
| `_bytes` | bytes |
| `_ps` | per second; `_bytes_ps` is bytes per second |
| `_ns`, `_ms` | nanoseconds, milliseconds |
| `_ratio` | a fraction from 0 to 1 |
| `_percent` | 0 to 100 (for process CPU, 100 means one whole core, so values above 100 are normal) |
| `_watts`, `_cores` | watts; CPU cores' worth of time |
| `_mhz`, `_celsius`, `_rpm` | megahertz; degrees Celsius; revolutions per minute |
| `_time` | an RFC 3339 timestamp |

Fields without a suffix are counts, names or flags. Rates and ratios cover the interval since the previous
snapshot; `_total` values are cumulative since boot (or since the process started).

## Document

| Field | Type | Meaning |
|---|---|---|
| `schema` | int | The schema version, `1` |
| `pulse` | string | The pulse version that wrote it |
| `system` | object | The machine, read once at startup: see below |
| `snapshot` | object | One sample: see below |

## `system`

| Field | Type | Meaning |
|---|---|---|
| `system.os` | string | `darwin` or `linux` |
| `system.kernel_name` | string | `Darwin` or `Linux` |
| `system.hostname` | string | |
| `system.os_name` | string | `macOS`, or the distribution's `PRETTY_NAME` |
| `system.os_version` | string | e.g. `27.2.1` |
| `system.os_build` | string | macOS build number; empty on Linux |
| `system.kernel_release` | string | e.g. `27.2.0`, `6.8.0-45-generic` |
| `system.model` | string | Hardware model, e.g. `Mac18,5` |
| `system.chip` | string | CPU or SoC name |
| `system.arch` | string | `arm64`, `amd64`, … |
| `system.memory_total_bytes` | int | Installed RAM |
| `system.page_size_bytes` | int | Virtual memory page size |
| `system.cache_line_bytes` | int | |
| `system.logical_cpus` | int | Hardware threads |
| `system.physical_cpus` | int | Cores |
| `system.clusters` | array | Core types, fastest first |
| `system.clusters.name` | string | `Performance`, `Efficiency`, `Super`, … |
| `system.clusters.short` | string | One-letter tag: `P`, `E`, `S` |
| `system.clusters.cpus` | array of int | Logical CPU numbers in this cluster |
| `system.clusters.l1i_bytes` | int | L1 instruction cache per core |
| `system.clusters.l1d_bytes` | int | L1 data cache per core |
| `system.clusters.l2_bytes` | int | One L2 cache |
| `system.clusters.cpus_per_l2` | int | Cores sharing one L2 |
| `system.clusters.l3_bytes` | int | Last-level cache, 0 if none |
| `system.clusters.l1_count` | int | L1 instruction caches, and as many data caches: one per physical core. For this and the next two, 0 if unknown |
| `system.clusters.l2_count` | int | L2 caches. One shared by several core types is counted in the first |
| `system.clusters.l3_count` | int | L3 caches. One shared by several core types is counted in the first |
| `system.cpu_l1` | array of int | For each logical CPU, which L1 it uses: equal numbers mean the same cache, -1 none. Null if the platform does not say |
| `system.cpu_l2` | array of int | The same for L2 |
| `system.cpu_l3` | array of int | The same for L3 |
| `system.registers` | object | Architectural registers of one hardware thread; zeros if the instruction set is unknown |
| `system.registers.general` | int | General-purpose registers |
| `system.registers.general_bits` | int | Width of each |
| `system.registers.vector` | int | Vector (or floating-point) registers |
| `system.registers.vector_bits` | int | Width of each |
| `system.registers.vector_isa` | string | `NEON`, `SSE`, `AVX`, `AVX-512` or `FP` |
| `system.cpu_cluster` | array of int | For each logical CPU, its index in `clusters` |
| `system.boot_time` | time | |
| `system.is_root` | bool | pulse ran as root |
| `system.capabilities` | object | Which per-process metrics this platform provides |
| `system.capabilities.process_counters` | bool | `instructions`, `cycles` and `ipc` (macOS) |
| `system.capabilities.process_energy` | bool | `power_watts` (macOS) |
| `system.capabilities.process_syscalls` | bool | `syscalls` (macOS) |
| `system.capabilities.process_network` | bool | `net_rx_bytes_ps` and `net_tx_bytes_ps` (macOS) |

## `snapshot`

| Field | Type | Meaning |
|---|---|---|
| `snapshot.time` | time | When the sample was taken |
| `snapshot.interval_ns` | int | Time since the previous sample, which rates are measured over |
| `snapshot.uptime_ns` | int | Time since boot |
| `snapshot.load_avg` | array of 3 numbers | 1, 5 and 15 minute load averages |
| `snapshot.limits` | object, optional | Container limits: see below |
| `snapshot.power` | object, optional | Measured hardware power: see below |
| `snapshot.gpu` | object, optional | See below |
| `snapshot.clocks` | object, optional | CPU clock speeds: see below |
| `snapshot.thermal` | object, optional | Temperatures, fans and thermal pressure: see below |
| `snapshot.tasks` | object | Counts: see below |

### `snapshot.cpu`

Each load splits time into user, system, nice and idle, as fractions that add up to 1. On Linux, interrupt,
soft-interrupt and steal time count as system, and iowait as idle.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.cpu` | object | |
| `snapshot.cpu.total` | load | The whole machine |
| `snapshot.cpu.cores` | array of load | One per logical CPU |
| `snapshot.cpu.clusters` | array of load | One per entry in `system.clusters` |
| `snapshot.cpu.total.user_ratio`, `snapshot.cpu.cores.user_ratio`, `snapshot.cpu.clusters.user_ratio` | number | Running user code |
| `snapshot.cpu.total.system_ratio`, `snapshot.cpu.cores.system_ratio`, `snapshot.cpu.clusters.system_ratio` | number | Running kernel code |
| `snapshot.cpu.total.nice_ratio`, `snapshot.cpu.cores.nice_ratio`, `snapshot.cpu.clusters.nice_ratio` | number | Running low-priority (niced) user code |
| `snapshot.cpu.total.idle_ratio`, `snapshot.cpu.cores.idle_ratio`, `snapshot.cpu.clusters.idle_ratio` | number | Idle |

### `snapshot.memory`

The categories are the operating system's own; see the Learn tab for what each means.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.memory` | object | |
| `snapshot.memory.total_bytes` | int | Installed RAM |
| `snapshot.memory.used_bytes` | int | App + wired + compressed (macOS); apps + kernel + zswap (Linux) |
| `snapshot.memory.app_bytes` | int | Anonymous memory owned by processes |
| `snapshot.memory.wired_bytes` | int | Memory that can never be paged out; on Linux, kernel memory |
| `snapshot.memory.compressed_bytes` | int | RAM used by the compressor (macOS) or zswap (Linux) |
| `snapshot.memory.compressed_original_bytes` | int | The data it holds, before compression |
| `snapshot.memory.cached_bytes` | int | File cache and purgeable memory, reclaimable |
| `snapshot.memory.free_bytes` | int | Unused |
| `snapshot.memory.swap_total_bytes` | int | |
| `snapshot.memory.swap_used_bytes` | int | |
| `snapshot.memory.pressure` | string | `Normal`, `Warning`, `Critical` or `Unknown` |
| `snapshot.memory.pressure_available_percent` | int | macOS: the kernel's "memory available" level |
| `snapshot.memory.page_size_bytes` | int | |
| `snapshot.memory.faults_ps` | number | Page faults |
| `snapshot.memory.pageins_ps` | number | Pages read from disk |
| `snapshot.memory.pageouts_ps` | number | Pages written to disk |
| `snapshot.memory.swapins_ps` | number | Pages read back from swap |
| `snapshot.memory.swapouts_ps` | number | Pages written to swap |
| `snapshot.memory.compressions_ps` | number | Pages compressed (macOS) |
| `snapshot.memory.decompressions_ps` | number | Pages decompressed (macOS) |

### `snapshot.network`

Physical interfaces only: loopback, bridges and veths are left out to avoid counting traffic twice.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.network` | object | |
| `snapshot.network.rx_bytes_ps` | number | Received |
| `snapshot.network.tx_bytes_ps` | number | Sent |
| `snapshot.network.rx_packets_ps` | number | |
| `snapshot.network.tx_packets_ps` | number | |
| `snapshot.network.rx_total_bytes` | int | Since boot |
| `snapshot.network.tx_total_bytes` | int | Since boot |
| `snapshot.network.interfaces` | array | Busiest first |
| `snapshot.network.interfaces.name` | string | e.g. `en0`, `eth0` |
| `snapshot.network.interfaces.rx_bytes_ps` | number | |
| `snapshot.network.interfaces.tx_bytes_ps` | number | |
| `snapshot.network.interfaces.rx_total_bytes` | int | |
| `snapshot.network.interfaces.tx_total_bytes` | int | |

### `snapshot.disk`

Whole physical disks only: partitions, device-mapper, RAID and loop devices are left out to avoid counting I/O twice.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.disk` | object | |
| `snapshot.disk.read_bytes_ps` | number | |
| `snapshot.disk.write_bytes_ps` | number | |
| `snapshot.disk.read_ops_ps` | number | Read operations (IOPS) |
| `snapshot.disk.write_ops_ps` | number | Write operations (IOPS) |
| `snapshot.disk.read_latency_ms` | number | Average time per read during the interval |
| `snapshot.disk.write_latency_ms` | number | Average time per write during the interval |
| `snapshot.disk.read_total_bytes` | int | Since boot |
| `snapshot.disk.write_total_bytes` | int | Since boot |
| `snapshot.disk.volumes` | array | Mounted filesystems |
| `snapshot.disk.volumes.mount` | string | Mount point |
| `snapshot.disk.volumes.device` | string | |
| `snapshot.disk.volumes.type` | string | Filesystem type |
| `snapshot.disk.volumes.total_bytes` | int | |
| `snapshot.disk.volumes.used_bytes` | int | |
| `snapshot.disk.volumes.available_bytes` | int | Free space usable without root |

### `snapshot.limits` (Linux, inside a cgroup with limits)

| Field | Type | Meaning |
|---|---|---|
| `snapshot.limits.source` | string | `cgroup v2`, `cgroup v1` or `affinity` |
| `snapshot.limits.path` | string | The cgroup, e.g. `/system.slice/docker-1a2b.scope` |
| `snapshot.limits.memory_limit_bytes` | int | The tightest memory limit along the cgroup path; absent if none |
| `snapshot.limits.memory_used_bytes` | int | Working set: charged memory minus inactive file cache (as `docker stats`) |
| `snapshot.limits.memory_charged_bytes` | int | Everything charged to the cgroup, page cache included |
| `snapshot.limits.cpu_limit_cores` | number | CPU quota in cores; absent if none |
| `snapshot.limits.cpu_used_cores` | number | CPU used by the cgroup, in cores |
| `snapshot.limits.throttled_percent` | number | Share of enforcement periods in which the cgroup was throttled |
| `snapshot.limits.allowed_cpus` | int | CPUs pulse may run on, if fewer than all; absent otherwise |

### `snapshot.power`

| Field | Type | Meaning |
|---|---|---|
| `snapshot.power.total_watts` | number | The sum of the domains that are not part of another |
| `snapshot.power.domains` | array | |
| `snapshot.power.domains.name` | string | `System` (macOS, whole machine), `CPU`, `GPU`, `ANE`, `DRAM`, `Package`, `Cores`, `Graphics`, `Platform`, … |
| `snapshot.power.domains.watts` | number | Average over the interval |
| `snapshot.power.domains.part_of_another` | bool | Already included in another domain, e.g. `GPU` in `System` |

### `snapshot.gpu`

| Field | Type | Meaning |
|---|---|---|
| `snapshot.gpu.name` | string | |
| `snapshot.gpu.utilization_ratio` | number | Share of time the GPU had work queued |
| `snapshot.gpu.memory_used_bytes` | int | Memory the GPU driver has in use |


### `snapshot.clocks`

How fast each CPU ran over the interval. On macOS this comes from IOReport's per-core performance-state residency
and the chip's frequency tables; on Linux from cpufreq (`stats/time_in_state` when the kernel has it, otherwise the
current speed, `scaling_cur_freq`). Speeds are averaged over the time each core was running: a core that was idle
for the whole interval reads 0.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.clocks.cpus` | array | One per logical CPU |
| `snapshot.clocks.cpus.frequency_mhz` | number | Average speed while running, MHz |
| `snapshot.clocks.cpus.max_frequency_mhz` | number | The fastest it can run, MHz; 0 if unknown |
| `snapshot.clocks.clusters` | array | One per entry in `system.clusters` |
| `snapshot.clocks.clusters.name` | string | The cluster's name |
| `snapshot.clocks.clusters.frequency_mhz` | number | Average speed of its cores, weighted by how long each ran |
| `snapshot.clocks.clusters.max_frequency_mhz` | number | Its fastest step |
| `snapshot.clocks.clusters.min_frequency_mhz` | number | Its slowest step; 0 if unknown |
| `snapshot.clocks.clusters.steps` | array, optional | Each speed step, slowest first; absent without residency counters |
| `snapshot.clocks.clusters.steps.frequency_mhz` | number | The step's speed |
| `snapshot.clocks.clusters.steps.share_ratio` | number | Share of the cluster's running time spent at this step |

### `snapshot.thermal`

Temperatures and fans as the hardware reports them, and the operating system's own verdict. On macOS, sensors come
from the SMC (readable without root) and pressure from the system's thermal notification; on Linux from hwmon and
thermal zones, and throttling from the CPUs' `thermal_throttle` counters. Sensor names are the hardware's own and
differ between machines; `group` puts them in comparable buckets.

| Field | Type | Meaning |
|---|---|---|
| `snapshot.thermal.pressure` | string, optional | `nominal`, `moderate`, `heavy`, `trapping` or `sleeping` (macOS) |
| `snapshot.thermal.throttles_ps` | number, optional | Thermal throttling events per second (Linux) |
| `snapshot.thermal.groups` | array | Sensors summarised by group, CPU first |
| `snapshot.thermal.groups.name` | string | `CPU`, `GPU`, `SSD`, `Battery` or `Board` |
| `snapshot.thermal.groups.max_celsius` | number | The hottest sensor in the group |
| `snapshot.thermal.groups.mean_celsius` | number | The average of its sensors |
| `snapshot.thermal.groups.sensors` | int | How many sensors it has |
| `snapshot.thermal.sensors` | array | Every sensor |
| `snapshot.thermal.sensors.name` | string | The hardware's label, e.g. `Tp05` or `Package id 0` |
| `snapshot.thermal.sensors.group` | string | Its group |
| `snapshot.thermal.sensors.temperature_celsius` | number | |
| `snapshot.thermal.fans` | array | Every fan |
| `snapshot.thermal.fans.name` | string | |
| `snapshot.thermal.fans.speed_rpm` | number | Current speed |
| `snapshot.thermal.fans.min_speed_rpm` | number | Slowest speed it runs at; 0 if unknown |
| `snapshot.thermal.fans.max_speed_rpm` | number | Fastest; 0 if unknown |
### `snapshot.processes`

| Field | Type | Meaning |
|---|---|---|
| `snapshot.processes` | array | Every process |
| `snapshot.processes.pid` | int | |
| `snapshot.processes.ppid` | int | Parent |
| `snapshot.processes.uid` | int | Owner's user ID |
| `snapshot.processes.user` | string | Owner's name |
| `snapshot.processes.name` | string | |
| `snapshot.processes.command` | string | Full command line |
| `snapshot.processes.path` | string | Executable, when readable |
| `snapshot.processes.state` | string | One letter: `R` running, `S` sleeping, `D` disk sleep, `T` stopped, `Z` zombie, `I` idle, `?` unknown |
| `snapshot.processes.nice` | int | |
| `snapshot.processes.priority` | int | |
| `snapshot.processes.cpu_percent` | number | 100 = one whole core |
| `snapshot.processes.cpu_user_percent` | number | The part running user code |
| `snapshot.processes.cpu_system_percent` | number | The part running kernel code |
| `snapshot.processes.cpu_time_ns` | int | CPU time since the process started |
| `snapshot.processes.memory_bytes` | int | Physical footprint on macOS; resident set on Linux |
| `snapshot.processes.rss_bytes` | int | Resident set size |
| `snapshot.processes.virtual_bytes` | int | Virtual address space |
| `snapshot.processes.memory_percent` | number | `memory_bytes` as a share of RAM |
| `snapshot.processes.threads` | int | |
| `snapshot.processes.running_threads` | int | |
| `snapshot.processes.disk_read_bytes_ps` | number | |
| `snapshot.processes.disk_write_bytes_ps` | number | |
| `snapshot.processes.net_rx_bytes_ps` | number | Network traffic received, loopback excluded |
| `snapshot.processes.net_tx_bytes_ps` | number | Network traffic sent, loopback excluded |
| `snapshot.processes.disk_read_total_bytes` | int | Since the process started |
| `snapshot.processes.disk_write_total_bytes` | int | Since the process started |
| `snapshot.processes.ipc` | number | Instructions per cycle this interval; 0 when unknown |
| `snapshot.processes.lifetime_ipc` | number | Since the process started |
| `snapshot.processes.instructions` | int | Retired instructions since the process started |
| `snapshot.processes.cycles` | int | CPU cycles since the process started |
| `snapshot.processes.power_watts` | number | The kernel's energy estimate for the process |
| `snapshot.processes.faults_ps` | number | Page faults |
| `snapshot.processes.ctx_switches_ps` | number | Context switches |
| `snapshot.processes.syscalls_ps` | number | System calls |
| `snapshot.processes.faults` | int | Page faults since the process started |
| `snapshot.processes.pageins` | int | Pages read from disk since the process started |
| `snapshot.processes.ctx_switches` | int | Since the process started |
| `snapshot.processes.syscalls` | int | Since the process started |
| `snapshot.processes.start_time` | time | |
| `snapshot.processes.restricted` | bool | The kernel withheld details (another user's process) |
| `snapshot.processes.has_rusage` | bool | macOS: disk, energy and instruction counters were readable |

### `snapshot.tasks`

| Field | Type | Meaning |
|---|---|---|
| `snapshot.tasks.processes` | int | |
| `snapshot.tasks.threads` | int | |
| `snapshot.tasks.running` | int | Processes in state `R` |
| `snapshot.tasks.restricted` | int | Processes whose details were withheld |
