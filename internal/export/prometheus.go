// Package export renders snapshots for other tools: the Prometheus text
// exposition format (https://prometheus.io/docs/instrumenting/exposition_formats/).
package export

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// ContentType is the media type of WritePrometheus's output.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Options tune the exposition.
type Options struct {
	// TopProcesses exports per-process series for the N busiest processes
	// by CPU. Every process is a new label set, and a series per PID would
	// grow a Prometheus database without bound, so the default is none.
	TopProcesses int
	// Version is pulse's version, exported as a label of pulse_info.
	Version string
}

type writer struct {
	w   io.Writer
	err error
}

func (w *writer) printf(format string, a ...any) {
	if w.err == nil {
		_, w.err = fmt.Fprintf(w.w, format, a...)
	}
}

// family starts a metric family with its HELP and TYPE lines.
func (w *writer) family(name, help, typ string) {
	w.printf("# HELP %s %s\n# TYPE %s %s\n", name, help, name, typ)
}

func (w *writer) sample(name string, v float64, labels ...string) {
	w.printf("%s%s %s\n", name, labelSet(labels), num(v))
}

func (w *writer) gauge(name, help string, v float64, labels ...string) {
	w.family(name, help, "gauge")
	w.sample(name, v, labels...)
}

func num(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatFloat(v, 'f', 0, 64) // byte counts stay exact and readable
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// labelSet formats alternating names and values as {a="1",b="2"}.
func labelSet(kv []string) string {
	if len(kv) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i+1 < len(kv); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(kv[i])
		b.WriteString(`="`)
		b.WriteString(escape(kv[i+1]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

// escape applies the exposition format's escaping for label values.
func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

// WritePrometheus writes one snapshot in the Prometheus text format.
// Cumulative quantities (bytes transferred since boot) are counters, so
// Prometheus's rate() works on them; instantaneous ones are gauges.
func WritePrometheus(out io.Writer, info metrics.SystemInfo, s *metrics.Snapshot, opt Options) error {
	w := &writer{w: out}

	w.gauge("pulse_info", "Static description of the host; the value is always 1.", 1,
		"version", opt.Version, "hostname", info.Hostname, "os", info.OSName, "os_version", info.OSVersion,
		"kernel", info.KernelRelease, "chip", info.Chip, "arch", info.Arch)
	if !info.BootTime.IsZero() {
		w.gauge("pulse_boot_time_seconds", "When the host booted, as a Unix time.", float64(info.BootTime.Unix()))
	}

	w.family("pulse_load_average", "Runnable and uninterruptible threads, exponentially averaged.", "gauge")
	for i, p := range []string{"1m", "5m", "15m"} {
		w.sample("pulse_load_average", s.Load[i], "period", p)
	}

	// --- CPU
	w.family("pulse_cpu_utilization_ratio", "Fraction of all CPU time spent in each mode during the last interval.", "gauge")
	t := s.CPU.Total
	for _, m := range []struct {
		mode string
		v    float64
	}{{"user", t.User}, {"system", t.System}, {"nice", t.Nice}, {"idle", t.Idle}} {
		w.sample("pulse_cpu_utilization_ratio", m.v, "mode", m.mode)
	}
	w.family("pulse_cpu_core_busy_ratio", "Fraction of the last interval each logical CPU was not idle.", "gauge")
	for i, c := range s.CPU.Cores {
		cluster := ""
		if i < len(info.CPUCluster) && info.CPUCluster[i] < len(info.Clusters) {
			cluster = info.Clusters[info.CPUCluster[i]].Name
		}
		w.sample("pulse_cpu_core_busy_ratio", c.Busy(), "cpu", strconv.Itoa(i), "cluster", cluster)
	}
	if len(info.Clusters) > 1 {
		w.family("pulse_cpu_cluster_busy_ratio", "Average busy fraction of each core type.", "gauge")
		for i, c := range s.CPU.Clusters {
			if i < len(info.Clusters) {
				w.sample("pulse_cpu_cluster_busy_ratio", c.Busy(), "cluster", info.Clusters[i].Name)
			}
		}
	}

	// --- memory
	m := s.Memory
	w.family("pulse_memory_bytes", "Physical memory by category.", "gauge")
	for _, kv := range []struct {
		kind string
		v    uint64
	}{{"total", m.Total}, {"used", m.Used}, {"app", m.App}, {"wired", m.Wired},
		{"compressed", m.Compressed}, {"cached", m.Cached}, {"free", m.Free}} {
		w.sample("pulse_memory_bytes", float64(kv.v), "kind", kv.kind)
	}
	if m.PressureAvailable >= 0 {
		w.gauge("pulse_memory_available_ratio", "Fraction of memory the kernel considers available.", float64(m.PressureAvailable)/100)
	}
	w.gauge("pulse_memory_pressure_level", "Kernel memory pressure: 0 unknown, 1 normal, 2 warning, 3 critical.", float64(m.Pressure))
	w.family("pulse_swap_bytes", "Swap space.", "gauge")
	w.sample("pulse_swap_bytes", float64(m.SwapTotal), "state", "total")
	w.sample("pulse_swap_bytes", float64(m.SwapUsed), "state", "used")
	w.family("pulse_memory_events_per_second", "Virtual-memory events per second over the last interval.", "gauge")
	for _, kv := range []struct {
		ev string
		v  float64
	}{{"fault", m.FaultsPS}, {"pagein", m.PageinsPS}, {"pageout", m.PageoutsPS},
		{"swapin", m.SwapinsPS}, {"swapout", m.SwapoutsPS},
		{"compression", m.CompressionsPS}, {"decompression", m.DecompressionsPS}} {
		w.sample("pulse_memory_events_per_second", kv.v, "event", kv.ev)
	}

	// --- network
	n := s.Network
	w.family("pulse_network_bytes_total", "Bytes through physical interfaces since boot.", "counter")
	w.sample("pulse_network_bytes_total", float64(n.RxTotal), "direction", "receive")
	w.sample("pulse_network_bytes_total", float64(n.TxTotal), "direction", "transmit")
	if len(n.Interfaces) > 0 {
		ifs := append([]metrics.NetInterface(nil), n.Interfaces...)
		sort.Slice(ifs, func(i, j int) bool { return ifs[i].Name < ifs[j].Name })
		w.family("pulse_network_interface_bytes_total", "Bytes through each active interface since boot.", "counter")
		for _, i := range ifs {
			w.sample("pulse_network_interface_bytes_total", float64(i.RxTotal), "interface", i.Name, "direction", "receive")
			w.sample("pulse_network_interface_bytes_total", float64(i.TxTotal), "interface", i.Name, "direction", "transmit")
		}
	}

	// --- disk
	d := s.Disk
	w.family("pulse_disk_bytes_total", "Bytes transferred by physical disks since boot.", "counter")
	w.sample("pulse_disk_bytes_total", float64(d.ReadTotal), "direction", "read")
	w.sample("pulse_disk_bytes_total", float64(d.WriteTotal), "direction", "write")
	w.family("pulse_disk_operations_per_second", "Disk operations per second over the last interval.", "gauge")
	w.sample("pulse_disk_operations_per_second", d.ReadOps, "direction", "read")
	w.sample("pulse_disk_operations_per_second", d.WriteOps, "direction", "write")
	w.family("pulse_disk_latency_seconds", "Average time per disk operation over the last interval.", "gauge")
	w.sample("pulse_disk_latency_seconds", d.ReadLatency/1000, "direction", "read")
	w.sample("pulse_disk_latency_seconds", d.WriteLatency/1000, "direction", "write")
	if len(d.Volumes) > 0 {
		w.family("pulse_filesystem_bytes", "Capacity of mounted filesystems.", "gauge")
		for _, v := range d.Volumes {
			for _, kv := range []struct {
				state string
				v     uint64
			}{{"size", v.Total}, {"used", v.Used}, {"available", v.Avail}} {
				w.sample("pulse_filesystem_bytes", float64(kv.v), "mount", v.Mount, "device", v.Device, "fstype", v.Type, "state", kv.state)
			}
		}
	}

	// --- optional sections
	if p := s.Power; p != nil {
		w.gauge("pulse_power_watts", "Power drawn by the whole machine or package, averaged over the last interval.", p.Total)
		w.family("pulse_power_domain_watts", "Power drawn by each hardware domain; part=\"true\" domains are included in another one.", "gauge")
		for _, dom := range p.Domains {
			w.sample("pulse_power_domain_watts", dom.Watts, "domain", dom.Name, "part", strconv.FormatBool(dom.Part))
		}
	}
	if g := s.GPU; g != nil {
		w.gauge("pulse_gpu_busy_ratio", "Fraction of time the GPU was busy, as averaged by its driver.", g.Util, "gpu", g.Name)
		if g.MemUsed > 0 {
			w.gauge("pulse_gpu_memory_used_bytes", "Memory the GPU has in use.", float64(g.MemUsed), "gpu", g.Name)
		}
	}
	if c := s.Clocks; c != nil {
		w.family("pulse_cpu_cluster_frequency_mhz", "Average clock speed of each cluster's cores while running, over the last interval.", "gauge")
		for _, cl := range c.Clusters {
			w.sample("pulse_cpu_cluster_frequency_mhz", cl.MHz, "cluster", cl.Name)
		}
		w.family("pulse_cpu_cluster_max_frequency_mhz", "The fastest each cluster can run.", "gauge")
		for _, cl := range c.Clusters {
			w.sample("pulse_cpu_cluster_max_frequency_mhz", cl.MaxMHz, "cluster", cl.Name)
		}
		w.family("pulse_cpu_frequency_mhz", "Average clock speed of each logical CPU while running; 0 if it was idle.", "gauge")
		for i, cpu := range c.CPUs {
			w.sample("pulse_cpu_frequency_mhz", cpu.MHz, "cpu", strconv.Itoa(i))
		}
	}
	if t := s.Thermal; t != nil {
		w.family("pulse_temperature_celsius", "Hottest sensor in each group (CPU, GPU, SSD, Battery, Board).", "gauge")
		for _, g := range t.Groups {
			w.sample("pulse_temperature_celsius", g.Max, "group", g.Name)
		}
		if len(t.Fans) > 0 {
			w.family("pulse_fan_speed_rpm", "Fan speed.", "gauge")
			for _, f := range t.Fans {
				w.sample("pulse_fan_speed_rpm", f.RPM, "fan", f.Name)
			}
		}
		if t.Pressure != "" {
			w.family("pulse_thermal_pressure", "The operating system's thermal pressure level: 1 for the current level, 0 for the others.", "gauge")
			for _, lvl := range []string{metrics.PressureNominal, metrics.PressureModerate, metrics.PressureHeavy, metrics.PressureTrapping, metrics.PressureSleeping} {
				v := 0.0
				if lvl == t.Pressure {
					v = 1
				}
				w.sample("pulse_thermal_pressure", v, "level", lvl)
			}
		}
		if r := t.ThrottlesPerS; r != nil {
			w.gauge("pulse_thermal_throttles_ps", "Thermal throttling events per second, summed over CPUs (Linux).", *r)
		}
	}
	if l := s.Limits; l != nil {
		if l.MemLimit > 0 {
			w.gauge("pulse_cgroup_memory_limit_bytes", "Memory limit of pulse's cgroup.", float64(l.MemLimit))
		}
		w.gauge("pulse_cgroup_memory_working_set_bytes", "Memory charged to pulse's cgroup minus inactive file cache.", float64(l.MemUsed))
		if l.CPULimit > 0 {
			w.gauge("pulse_cgroup_cpu_limit_cores", "CPU quota of pulse's cgroup, in cores.", l.CPULimit)
		}
		w.gauge("pulse_cgroup_cpu_used_cores", "CPU used by pulse's cgroup over the last interval, in cores.", l.CPUUsed)
		w.gauge("pulse_cgroup_throttled_ratio", "Fraction of CFS periods in which the cgroup hit its quota.", l.ThrottledPct/100)
	}

	// --- processes
	w.family("pulse_tasks", "Processes and threads.", "gauge")
	w.sample("pulse_tasks", float64(s.Tasks.Processes), "kind", "processes")
	w.sample("pulse_tasks", float64(s.Tasks.Threads), "kind", "threads")
	w.sample("pulse_tasks", float64(s.Tasks.Running), "kind", "running")
	if opt.TopProcesses > 0 && len(s.Processes) > 0 {
		top := make([]*metrics.Process, len(s.Processes))
		for i := range s.Processes {
			top[i] = &s.Processes[i]
		}
		sort.SliceStable(top, func(i, j int) bool { return top[i].CPU > top[j].CPU })
		top = top[:min(opt.TopProcesses, len(top))]
		labels := func(p *metrics.Process) []string {
			return []string{"pid", strconv.Itoa(p.PID), "name", p.Name, "user", p.User}
		}
		w.family("pulse_process_cpu_ratio", "CPU used by the busiest processes; 1 = one full core.", "gauge")
		for _, p := range top {
			w.sample("pulse_process_cpu_ratio", p.CPU/100, labels(p)...)
		}
		w.family("pulse_process_memory_bytes", "Memory footprint of the busiest processes.", "gauge")
		for _, p := range top {
			w.sample("pulse_process_memory_bytes", float64(p.Memory), labels(p)...)
		}
	}
	return w.err
}
