package linux

import (
	"bufio"
	"path"
	"strconv"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Control groups (cgroups) are how Linux confines a group of processes:
// a container, a systemd service, a Kubernetes pod. Inside one, /proc/meminfo
// and /proc/stat still describe the whole host, so a container capped at
// 2 GiB on a 64 GiB machine would look nearly idle right up to the moment
// the kernel's OOM killer ends it. Limits reads the caps that actually apply
// to pulse's own cgroup, and what that cgroup is using against them.
//
// Both hierarchies are supported:
//
//	v2 (unified, every modern distro):  /sys/fs/cgroup/<path>/{memory.max, cpu.max, ...}
//	v1 (legacy, one tree per resource): /sys/fs/cgroup/{memory,cpu,cpuacct}/<path>/...
//
// A limit set on any ancestor applies to every descendant, so the tightest
// one along the path wins: pulse walks from its own cgroup up to the root.

// cgroupUnlimitedV1 is the value v1 reports for "no limit": the largest
// page-aligned int64. Anything this large is treated as unlimited.
const cgroupUnlimitedV1 = 1 << 62

// cgroupLine is one line of /proc/self/cgroup: "id:controllers:path".
type cgroupLine struct {
	controllers []string
	path        string
}

func parseProcCgroup(s string) []cgroupLine {
	var out []cgroupLine
	for _, line := range strings.Split(s, "\n") {
		_, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		ctl, p, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		var ctls []string
		if ctl != "" {
			ctls = strings.Split(ctl, ",")
		}
		out = append(out, cgroupLine{controllers: ctls, path: p})
	}
	return out
}

// parseCPUMax parses cgroup v2 cpu.max: "quota period" in microseconds,
// or "max period" when unlimited. It returns the limit in cores.
func parseCPUMax(s string) float64 {
	f := strings.Fields(s)
	if len(f) < 1 || f[0] == "max" {
		return 0
	}
	quota, err := strconv.ParseFloat(f[0], 64)
	if err != nil || quota <= 0 {
		return 0
	}
	period := 100000.0 // kernel default when the field is absent
	if len(f) >= 2 {
		if p, err := strconv.ParseFloat(f[1], 64); err == nil && p > 0 {
			period = p
		}
	}
	return quota / period
}

// parseLimit parses a byte limit; "max" (v2) and huge values (v1) mean none.
func parseLimit(s string) uint64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "max" {
		return 0
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil || v >= cgroupUnlimitedV1 {
		return 0
	}
	return v
}

// ancestors lists p and every parent up to "/", deepest first.
func ancestors(p string) []string {
	p = path.Clean("/" + p)
	out := []string{p}
	for p != "/" {
		p = path.Dir(p)
		out = append(out, p)
	}
	return out
}

// cgroupDir resolves a cgroup path under a hierarchy's mount point. Inside a
// container the hierarchy is usually mounted at the container's own cgroup,
// while /proc/self/cgroup may still show the host-side path (no cgroup
// namespace, common with v1). If the full path does not exist, the mount
// point itself is the cgroup.
func (s *Source) cgroupDir(mount, p string) (string, bool) {
	if p == "" || p == "/" {
		return mount, s.exists(mount)
	}
	if d := path.Join(mount, p); s.exists(d) {
		return d, true
	}
	return mount, s.exists(mount)
}

// Limits implements metrics.LimitsReader.
func (s *Source) Limits() (metrics.LimitsRaw, bool) {
	lines := parseProcCgroup(s.read("proc", "self", "cgroup"))
	var l metrics.LimitsRaw
	var ok bool
	switch {
	case len(lines) == 1 && len(lines[0].controllers) == 0:
		l, ok = s.limitsV2(lines[0].path)
	case len(lines) > 0:
		l, ok = s.limitsV1(lines)
		// Hybrid setups mount v2 alongside v1 with no controllers on it;
		// v1 then carries the limits.
	}
	if n := s.allowedCPUs(); n > 0 && n < s.ncpu {
		l.AllowedCPUs, ok = n, true
		if l.Source == "" {
			l.Source = "affinity"
		}
	}
	return l, ok
}

func (s *Source) limitsV2(p string) (metrics.LimitsRaw, bool) {
	const mount = "sys/fs/cgroup"
	leaf, found := s.cgroupDir(mount, p)
	if !found {
		return metrics.LimitsRaw{}, false
	}
	l := metrics.LimitsRaw{Source: "cgroup v2", Path: path.Clean("/" + p)}

	// Walk from the leaf up to the mount point; outside a container the
	// path is relative to the host root, inside one the mount is the root.
	rel := strings.TrimPrefix(leaf, mount)
	var memDir, cpuDir string
	for _, a := range ancestors(rel) {
		dir := path.Join(mount, a)
		if v := parseLimit(s.readTrim(dir, "memory.max")); v > 0 && (l.MemLimit == 0 || v < l.MemLimit) {
			l.MemLimit, memDir = v, dir
		}
		if v := parseCPUMax(s.readTrim(dir, "cpu.max")); v > 0 && (l.CPUQuota == 0 || v < l.CPUQuota) {
			l.CPUQuota, cpuDir = v, dir
		}
	}
	if memDir == "" {
		memDir = leaf
	}
	if cpuDir == "" {
		cpuDir = leaf
	}

	if cur := s.readTrim(memDir, "memory.current"); cur != "" {
		l.MemUsage = atou(cur)
		l.HasMemUsage = true
		st := parseKVString(s.read(memDir, "memory.stat"))
		l.MemReclaimable = st["inactive_file"]
	}
	if st := parseKVString(s.read(cpuDir, "cpu.stat")); len(st) > 0 {
		if v, ok := st["usage_usec"]; ok {
			l.CPUUsageNS = v * 1000
			l.HasCPUUsage = true
		}
		l.Periods, l.Throttled = st["nr_periods"], st["nr_throttled"]
	}
	return l, l.MemLimit > 0 || l.CPUQuota > 0
}

func (s *Source) limitsV1(lines []cgroupLine) (metrics.LimitsRaw, bool) {
	paths := map[string]string{}
	for _, ln := range lines {
		for _, c := range ln.controllers {
			paths[c] = ln.path
		}
	}
	l := metrics.LimitsRaw{Source: "cgroup v1"}
	if p, ok := paths["memory"]; ok {
		l.Path = path.Clean("/" + p)
		if dir, found := s.cgroupDir("sys/fs/cgroup/memory", p); found {
			l.MemLimit = parseLimit(s.readTrim(dir, "memory.limit_in_bytes"))
			if u := s.readTrim(dir, "memory.usage_in_bytes"); u != "" {
				l.MemUsage, l.HasMemUsage = atou(u), true
				l.MemReclaimable = parseKVString(s.read(dir, "memory.stat"))["total_inactive_file"]
			}
		}
	}
	if p, ok := paths["cpu"]; ok {
		if l.Path == "" {
			l.Path = path.Clean("/" + p)
		}
		// cpu and cpuacct are usually co-mounted as "cpu,cpuacct".
		for _, mount := range []string{"sys/fs/cgroup/cpu,cpuacct", "sys/fs/cgroup/cpu"} {
			dir, found := s.cgroupDir(mount, p)
			if !found {
				continue
			}
			quota, _ := strconv.ParseFloat(s.readTrim(dir, "cpu.cfs_quota_us"), 64)
			period, _ := strconv.ParseFloat(s.readTrim(dir, "cpu.cfs_period_us"), 64)
			if quota > 0 && period > 0 {
				l.CPUQuota = quota / period
			}
			st := parseKVString(s.read(dir, "cpu.stat"))
			l.Periods, l.Throttled = st["nr_periods"], st["nr_throttled"]
			break
		}
	}
	if p, ok := paths["cpuacct"]; ok {
		for _, mount := range []string{"sys/fs/cgroup/cpu,cpuacct", "sys/fs/cgroup/cpuacct"} {
			if dir, found := s.cgroupDir(mount, p); found {
				if u := s.readTrim(dir, "cpuacct.usage"); u != "" {
					l.CPUUsageNS, l.HasCPUUsage = atou(u), true
					break
				}
			}
		}
	}
	return l, l.MemLimit > 0 || l.CPUQuota > 0
}

// allowedCPUs is how many CPUs the scheduler may run pulse on (cpusets,
// taskset, docker --cpuset-cpus), or 0 if unknown.
func (s *Source) allowedCPUs() int {
	if s.affinity == nil {
		return 0
	}
	return s.affinity()
}

// parseKVString parses "key value" lines from a string.
func parseKVString(s string) map[string]uint64 {
	if s == "" {
		return nil
	}
	return parseKV(bufio.NewReader(strings.NewReader(s)))
}
