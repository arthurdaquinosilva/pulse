# pulse Prometheus metrics

`pulse serve` exposes these metrics at `http://127.0.0.1:9842/metrics` in the Prometheus text format. It samples
the machine every `-i` (default 5s) in the background, so a scrape never waits on the kernel, and every scraper
sees the same sample.

```yaml
# prometheus.yml
scrape_configs:
  - job_name: pulse
    scrape_interval: 15s
    static_configs:
      - targets: ["localhost:9842"]
```

## Compatibility

Metric names, types and label names are stable: renaming or removing one is a breaking change and is called out in
the [changelog](../CHANGELOG.md). New metrics and new label values (a new power domain, a new memory category) can
appear in any release. Families marked *optional* are only exported where the machine provides them.

Names follow the [Prometheus conventions](https://prometheus.io/docs/practices/naming/): base units (bytes,
seconds, watts), `_ratio` for 0–1 fractions, `_total` for counters. Use `rate()` on counters; gauges already
average over pulse's sampling interval.

## Host

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_info` | gauge | `version`, `hostname`, `os`, `os_version`, `kernel`, `chip`, `arch` | Always 1; carries the labels |
| `pulse_boot_time_seconds` | gauge | | Boot time as a Unix timestamp |
| `pulse_tasks` | gauge | `kind`: processes, threads, running | Process and thread counts |

## CPU

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_load_average` | gauge | `period`: 1m, 5m, 15m | Load average |
| `pulse_cpu_utilization_ratio` | gauge | `mode`: user, system, nice, idle | Share of all CPU time per mode; the modes add up to 1 |
| `pulse_cpu_core_busy_ratio` | gauge | `cpu`, `cluster` | Share of time each logical CPU was not idle |
| `pulse_cpu_cluster_busy_ratio` | gauge | `cluster` | *Optional* (hybrid CPUs): average busy share of each core type |

## Memory

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_memory_bytes` | gauge | `kind`: total, used, app, wired, compressed, cached, free | Physical memory by category |
| `pulse_memory_available_ratio` | gauge | | *Optional* (macOS): the kernel's "memory available" level |
| `pulse_memory_pressure_level` | gauge | | 0 unknown, 1 normal, 2 warning, 3 critical |
| `pulse_swap_bytes` | gauge | `state`: total, used | Swap space |
| `pulse_memory_events_per_second` | gauge | `event`: fault, pagein, pageout, swapin, swapout, compression, decompression | Virtual-memory activity |

## Network and disk

Physical devices only, so traffic through bridges, veths, partitions or RAID is not counted twice.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_network_bytes_total` | counter | `direction`: receive, transmit | All physical interfaces |
| `pulse_network_interface_bytes_total` | counter | `interface`, `direction` | Per active interface |
| `pulse_disk_bytes_total` | counter | `direction`: read, write | All physical disks |
| `pulse_disk_operations_per_second` | gauge | `direction` | IOPS |
| `pulse_disk_latency_seconds` | gauge | `direction` | Average time per operation |
| `pulse_filesystem_bytes` | gauge | `mount`, `device`, `fstype`, `state`: total, used, available | Mounted filesystems |

## Power and GPU (optional)

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_power_watts` | gauge | | The whole machine (macOS) or the sum of the top-level RAPL domains (Linux) |
| `pulse_power_domain_watts` | gauge | `domain`, `part`: true, false | Each hardware domain; `part="true"` domains are already included in another, so don't sum them |
| `pulse_gpu_busy_ratio` | gauge | `gpu` | Share of time the GPU had work |
| `pulse_gpu_memory_used_bytes` | gauge | `gpu` | Memory the GPU driver has in use |

## Clock speeds (optional)

From IOReport and the power manager's frequency tables on macOS, cpufreq on Linux. Speeds are averaged over the time
each core was running; an idle core reads 0.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_cpu_cluster_frequency_mhz` | gauge | `cluster` | Average speed of the cluster's cores, weighted by how long each ran |
| `pulse_cpu_cluster_max_frequency_mhz` | gauge | `cluster` | The cluster's fastest step |
| `pulse_cpu_frequency_mhz` | gauge | `cpu` | Average speed of one logical CPU while running |

## Heat (optional)

From the SMC and the thermal pressure notification on macOS, hwmon, thermal zones and `thermal_throttle` on Linux.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_temperature_celsius` | gauge | `group`: CPU, GPU, SSD, Battery, Board | The hottest sensor in the group |
| `pulse_fan_speed_rpm` | gauge | `fan` | Fan speed |
| `pulse_thermal_pressure` | gauge | `level`: nominal, moderate, heavy, trapping, sleeping | 1 for the operating system's current level, 0 for the others (macOS) |
| `pulse_thermal_throttles_ps` | gauge | | Thermal throttling events per second, summed over CPUs (Linux) |

## Container limits (optional, Linux)

Exported when pulse runs inside a cgroup with limits, describing that cgroup: run `pulse serve` inside the container
you want to watch.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_cgroup_memory_limit_bytes` | gauge | | The tightest memory limit along the cgroup path |
| `pulse_cgroup_memory_working_set_bytes` | gauge | | Charged memory minus inactive file cache, as `docker stats` reports |
| `pulse_cgroup_cpu_limit_cores` | gauge | | CPU quota in cores |
| `pulse_cgroup_cpu_used_cores` | gauge | | CPU used, in cores |
| `pulse_cgroup_throttled_ratio` | gauge | | Share of scheduler periods in which the cgroup hit its quota |

## Processes (optional, `--top N`)

Off by default: every process is a new label set, and PIDs churn, so exporting all of them would grow a Prometheus
database without bound. `--top N` exports the N busiest processes by CPU at each sample.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `pulse_process_cpu_ratio` | gauge | `pid`, `name`, `user` | CPU used; 1 = one whole core |
| `pulse_process_memory_bytes` | gauge | `pid`, `name`, `user` | Memory footprint |

## Example queries

```promql
1 - pulse_cpu_utilization_ratio{mode="idle"}                        # CPU busy
pulse_memory_bytes{kind="used"} / pulse_memory_bytes{kind="total"}  # memory used
rate(pulse_network_bytes_total[5m])                                 # network throughput
pulse_cgroup_memory_working_set_bytes / pulse_cgroup_memory_limit_bytes > 0.9   # container close to OOM
```
