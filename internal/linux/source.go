// Package linux implements metrics.Source on Linux by reading the kernel's
// pseudo-filesystems: procfs (/proc) and sysfs (/sys). It is pure Go — no
// cgo — so Linux binaries are static and can be cross-compiled.
//
// Every path is resolved under a configurable root, which lets the tests run
// the real Source against a fixture directory on any OS.
package linux

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Source reads Linux kernel counters.
type Source struct {
	root     string
	pageSize uint64
	btime    int64
	ncpu     int

	// affinity counts the CPUs pulse may run on; nil when unknown. Only
	// the live system has one: a fixture root cannot describe the calling
	// thread's scheduler mask.
	affinity func() int

	rapl       []*raplZone
	raplProbed bool
}

// New returns a Source for the running system.
func New() *Source {
	s := NewAt("/")
	s.affinity = schedAffinity
	return s
}

// NewAt returns a Source that reads proc/, sys/ and etc/ under root.
func NewAt(root string) *Source {
	return &Source{root: root, pageSize: uint64(os.Getpagesize())}
}

var _ metrics.Source = (*Source)(nil)

func (s *Source) path(p ...string) string {
	return filepath.Join(append([]string{s.root}, p...)...)
}

func (s *Source) read(p ...string) string {
	b, err := os.ReadFile(s.path(p...))
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *Source) readTrim(p ...string) string {
	return strings.TrimSpace(strings.TrimRight(s.read(p...), "\x00"))
}

func (s *Source) exists(p ...string) bool {
	_, err := os.Stat(s.path(p...))
	return err == nil
}

// ------------------------------------------------------------------ CPU --

// CPUTicks implements metrics.Source.
func (s *Source) CPUTicks() ([]metrics.CPUTicks, error) {
	f, err := os.Open(s.path("proc", "stat"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ticks, btime := parseStat(f)
	if btime != 0 {
		s.btime = btime
	}
	// Offline CPUs vanish from /proc/stat; keep indices stable.
	for len(ticks) < s.ncpu {
		ticks = append(ticks, metrics.CPUTicks{})
	}
	return ticks, nil
}

// LoadAvg implements metrics.Source.
func (s *Source) LoadAvg() ([3]float64, error) {
	b, err := os.ReadFile(s.path("proc", "loadavg"))
	if err != nil {
		return [3]float64{}, err
	}
	return parseLoadavg(string(b)), nil
}

// --------------------------------------------------------------- Memory --

// VM implements metrics.Source.
func (s *Source) VM() (metrics.VMStats, error) {
	f, err := os.Open(s.path("proc", "meminfo"))
	if err != nil {
		return metrics.VMStats{}, err
	}
	mi := parseMeminfo(f)
	f.Close()

	var vs map[string]uint64
	if f, err := os.Open(s.path("proc", "vmstat")); err == nil {
		vs = parseKV(f)
		f.Close()
	}
	psi, ok := parsePSI(s.read("proc", "pressure", "memory"))
	return vmFromLinux(mi, vs, psi, ok), nil
}

// ------------------------------------------------------------ Processes --

// Processes implements metrics.Source.
func (s *Source) Processes() ([]metrics.ProcRaw, error) {
	entries, err := os.ReadDir(s.path("proc"))
	if err != nil {
		return nil, err
	}
	boot := time.Unix(s.btime, 0)
	out := make([]metrics.ProcRaw, 0, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := e.Name()
		ps, ok := parseProcStat(s.read("proc", dir, "stat"))
		if !ok {
			continue // exited while we were listing
		}
		st := parseProcStatus(s.read("proc", dir, "status"))
		ioText, ioErr := os.ReadFile(s.path("proc", dir, "io"))
		rd, wr := parseProcIO(string(ioText))

		name := ps.comm
		if ps.flags&pfKthread != 0 {
			name = "[" + name + "]" // kernel threads, shown like ps(1)
		}
		state := linuxState(ps.state)
		running := 0
		if state == 'R' {
			running = 1
		}
		out = append(out, metrics.ProcRaw{
			PID:            pid,
			PPID:           ps.ppid,
			UID:            st.uid,
			State:          state,
			Nice:           ps.nice,
			Priority:       ps.priority,
			Name:           name,
			Start:          boot.Add(time.Duration(ps.starttime) * nsPerTick),
			HasTask:        true, // /proc/[pid]/stat is world-readable
			HasRusage:      ioErr == nil,
			Threads:        ps.threads,
			RunningThreads: running,
			UserNS:         ps.utime * nsPerTick,
			SystemNS:       ps.stime * nsPerTick,
			RSS:            ps.rss * s.pageSize,
			VSize:          ps.vsize,
			Footprint:      st.rssAnon + st.vmSwap,
			Faults:         ps.minflt + ps.majflt,
			Pageins:        ps.majflt,
			CSW:            st.ctxt,
			DiskRead:       rd,
			DiskWritten:    wr,
		})
	}
	return out, nil
}

// linuxState normalises the many Linux state letters to the set the UI
// understands.
func linuxState(c byte) byte {
	switch c {
	case 'R', 'S', 'D', 'Z', 'T', 'I':
		return c
	case 't':
		return 'T' // stopped by a debugger (tracing stop)
	case 'X', 'x':
		return 'Z' // dead
	}
	return 'S'
}

// ProcessDetail implements metrics.Source.
func (s *Source) ProcessDetail(pid int) (string, []string) {
	dir := strconv.Itoa(pid)
	path, _ := os.Readlink(s.path("proc", dir, "exe")) // needs ptrace rights
	path = strings.TrimSuffix(path, " (deleted)")
	cmd, _ := os.ReadFile(s.path("proc", dir, "cmdline"))
	return path, parseCmdline(cmd)
}

// -------------------------------------------------------------- Network --

// Network implements metrics.Source.
func (s *Source) Network() ([]metrics.NetIfRaw, error) {
	f, err := os.Open(s.path("proc", "net", "dev"))
	if err != nil {
		return nil, err
	}
	ifs := parseNetDev(f)
	f.Close()
	for i := range ifs {
		n := ifs[i].Name
		if !s.exists("sys", "class", "net", n) {
			continue
		}
		if fl, err := strconv.ParseUint(strings.TrimPrefix(s.readTrim("sys", "class", "net", n, "flags"), "0x"), 16, 32); err == nil {
			ifs[i].Up = fl&unix.IFF_UP != 0
			ifs[i].Loopback = fl&unix.IFF_LOOPBACK != 0
		}
		// Hardware NICs have a backing device; bridges, veths, tunnels don't.
		ifs[i].Virtual = !s.exists("sys", "class", "net", n, "device")
	}
	return ifs, nil
}

// ----------------------------------------------------------------- Disk --

// Disk implements metrics.Source.
func (s *Source) Disk() (metrics.DiskRaw, error) {
	f, err := os.Open(s.path("proc", "diskstats"))
	if err != nil {
		return metrics.DiskRaw{}, err
	}
	defer f.Close()
	return parseDiskstats(f), nil
}

// Filesystems implements metrics.Source. It lists filesystems backed by a
// block device (plus "/", which may be an overlay inside a container).
func (s *Source) Filesystems() ([]metrics.FSUsage, error) {
	mounts := s.read("proc", "self", "mounts")
	seen := map[string]bool{}
	var out []metrics.FSUsage
	for _, line := range strings.Split(mounts, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		dev, mnt, typ := unescape(f[0]), unescape(f[1]), f[2]
		if mnt != "/" && (!strings.HasPrefix(dev, "/dev/") || typ == "squashfs" || typ == "iso9660") {
			continue
		}
		if seen[dev] && mnt != "/" {
			continue
		}
		if fi, err := os.Stat(s.path(mnt)); err != nil || !fi.IsDir() {
			continue // bind-mounted files (e.g. /etc/hosts in containers)
		}
		var st unix.Statfs_t
		if err := unix.Statfs(s.path(mnt), &st); err != nil || st.Blocks == 0 {
			continue
		}
		seen[dev] = true
		bs := uint64(st.Bsize)
		total, avail := st.Blocks*bs, st.Bavail*bs
		out = append(out, metrics.FSUsage{
			Mount: mnt, Device: dev, Type: typ,
			Total: total, Avail: avail, Used: total - min(avail, total),
		})
	}
	return out, nil
}

// unescape decodes the octal escapes (\040 for space) used in /proc/mounts.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ---------------------------------------------------------- System info --

// SystemInfo implements metrics.Source.
func (s *Source) SystemInfo() (metrics.SystemInfo, error) {
	f, err := os.Open(s.path("proc", "stat"))
	if err != nil {
		return metrics.SystemInfo{}, err
	}
	ticks, btime := parseStat(f)
	f.Close()
	s.btime, s.ncpu = btime, len(ticks)

	mi := map[string]uint64{}
	if f, err := os.Open(s.path("proc", "meminfo")); err == nil {
		mi = parseMeminfo(f)
		f.Close()
	}
	osRel := s.read("etc", "os-release")
	if osRel == "" {
		osRel = s.read("usr", "lib", "os-release")
	}
	osName, osVer := parseOSRelease(osRel)
	if osName == "" {
		osName = "Linux"
	}

	info := metrics.SystemInfo{
		OS:            "linux",
		KernelName:    "Linux",
		Hostname:      s.readTrim("proc", "sys", "kernel", "hostname"),
		OSName:        osName,
		OSVersion:     osVer,
		KernelRelease: s.readTrim("proc", "sys", "kernel", "osrelease"),
		Model:         s.model(),
		Chip:          cpuModel(s.read("proc", "cpuinfo")),
		Arch:          archName(runtime.GOARCH),
		MemTotal:      mi["MemTotal"],
		PageSize:      s.pageSize,
		CacheLine:     atou(s.readTrim("sys", "devices", "system", "cpu", "cpu0", "cache", "index0", "coherency_line_size")),
		LogicalCPUs:   s.ncpu,
		PhysicalCPUs:  s.physicalCores(),
		IsRoot:        os.Geteuid() == 0,
	}
	if btime > 0 {
		info.BootTime = time.Unix(btime, 0)
	}
	if info.Hostname == "" {
		info.Hostname, _ = os.Hostname()
	}
	if info.Chip == "" {
		info.Chip = info.Arch + " CPU"
	}
	flags := cpuFlags(s.read("proc", "cpuinfo"))
	info.Registers = metrics.RegistersOf(info.Arch, flags["avx"], flags["avx512f"])
	info.Clusters, info.CPUCluster = s.topology(s.ncpu)
	info.SetCaches(s.cacheIDs("1"), s.cacheIDs("2"), s.cacheIDs("3"))
	return info, nil
}

func archName(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "i686"
	}
	return goarch
}

func (s *Source) model() string {
	if m := s.readTrim("proc", "device-tree", "model"); m != "" {
		return m // ARM boards: "Raspberry Pi 5 Model B Rev 1.0"
	}
	vendor := s.readTrim("sys", "devices", "virtual", "dmi", "id", "sys_vendor")
	product := s.readTrim("sys", "devices", "virtual", "dmi", "id", "product_name")
	return strings.TrimSpace(vendor + " " + product)
}

func (s *Source) cpuDir(cpu int, rel ...string) []string {
	return append([]string{"sys", "devices", "system", "cpu", "cpu" + strconv.Itoa(cpu)}, rel...)
}

func (s *Source) physicalCores() int {
	cores := map[string]bool{}
	for cpu := 0; cpu < s.ncpu; cpu++ {
		pkg := s.readTrim(s.cpuDir(cpu, "topology", "physical_package_id")...)
		core := s.readTrim(s.cpuDir(cpu, "topology", "core_id")...)
		if core == "" {
			return s.ncpu
		}
		cores[pkg+":"+core] = true
	}
	if len(cores) == 0 {
		return s.ncpu
	}
	return len(cores)
}

// perCPU reads a numeric sysfs attribute for every CPU; nil unless all exist.
func (s *Source) perCPU(rel ...string) map[int]uint64 {
	out := make(map[int]uint64, s.ncpu)
	for cpu := 0; cpu < s.ncpu; cpu++ {
		v := s.readTrim(s.cpuDir(cpu, rel...)...)
		if v == "" {
			return nil
		}
		out[cpu] = atou(v)
	}
	return out
}

// topology groups CPUs into core types. Linux has no single interface for
// this, so several are tried in order:
//
//  1. Intel hybrid (Alder Lake and later) registers separate PMUs:
//     /sys/devices/cpu_core (P-cores) and /sys/devices/cpu_atom (E-cores).
//  2. ARM big.LITTLE / DynamIQ publishes a relative cpu_capacity per core.
//  3. Otherwise, differing maximum frequencies betray different core types.
//  4. If all cores look alike, it is one homogeneous cluster.
func (s *Source) topology(ncpu int) ([]metrics.Cluster, []int) {
	var groups []cpuGroup
	pc := parseCPUList(s.read("sys", "devices", "cpu_core", "cpus"))
	ec := parseCPUList(s.read("sys", "devices", "cpu_atom", "cpus"))
	if len(pc) > 0 && len(ec) > 0 {
		groups = []cpuGroup{{"Performance", pc}, {"Efficiency", ec}}
	}
	if groups == nil {
		groups = groupByValue(s.perCPU("cpu_capacity"))
	}
	if groups == nil {
		groups = groupByValue(s.perCPU("cpufreq", "cpuinfo_max_freq"))
	}
	if groups == nil {
		all := make([]int, ncpu)
		for i := range all {
			all[i] = i
		}
		groups = []cpuGroup{{"CPU", all}}
	}

	cpuCluster := make([]int, ncpu)
	assigned := make([]bool, ncpu)
	clusters := make([]metrics.Cluster, 0, len(groups))
	for gi, g := range groups {
		c := metrics.Cluster{Name: g.name, Short: g.name[:1]}
		for _, cpu := range g.cpus {
			if cpu < ncpu && !assigned[cpu] {
				c.CPUs = append(c.CPUs, cpu)
				cpuCluster[cpu] = gi
				assigned[cpu] = true
			}
		}
		if len(c.CPUs) > 0 {
			s.fillCaches(&c, c.CPUs[0])
		}
		clusters = append(clusters, c)
	}
	// CPUs not covered by any group (e.g. offline at boot) join the last one.
	last := len(clusters) - 1
	for cpu := 0; cpu < ncpu; cpu++ {
		if !assigned[cpu] {
			clusters[last].CPUs = append(clusters[last].CPUs, cpu)
			cpuCluster[cpu] = last
		}
	}
	sort.Ints(clusters[last].CPUs)
	return clusters, cpuCluster
}

// cacheIDs numbers the caches of one level by which CPUs share them: CPUs on
// the same cache publish the same shared_cpu_list for it. A CPU without one
// gets -1; nil if none has any.
func (s *Source) cacheIDs(level string) []int {
	out := make([]int, s.ncpu)
	ids := map[string]int{}
	for cpu := range out {
		out[cpu] = -1
		for i := 0; i < 10; i++ {
			idx := "index" + strconv.Itoa(i)
			if s.readTrim(s.cpuDir(cpu, "cache", idx, "level")...) != level ||
				s.readTrim(s.cpuDir(cpu, "cache", idx, "type")...) == "Instruction" {
				continue // L1i is shared exactly as L1d is
			}
			shared := s.readTrim(s.cpuDir(cpu, "cache", idx, "shared_cpu_list")...)
			if shared == "" {
				continue
			}
			if _, ok := ids[shared]; !ok {
				ids[shared] = len(ids)
			}
			out[cpu] = ids[shared]
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return out
}

// fillCaches reads the cache hierarchy seen by one CPU from sysfs.
func (s *Source) fillCaches(c *metrics.Cluster, cpu int) {
	for i := 0; i < 10; i++ {
		idx := "index" + strconv.Itoa(i)
		level := s.readTrim(s.cpuDir(cpu, "cache", idx, "level")...)
		if level == "" {
			continue // tolerate gaps in the index numbering
		}
		typ := s.readTrim(s.cpuDir(cpu, "cache", idx, "type")...)
		size := parseCacheSize(s.readTrim(s.cpuDir(cpu, "cache", idx, "size")...))
		switch {
		case level == "1" && typ == "Data":
			c.L1D = size
		case level == "1" && typ == "Instruction":
			c.L1I = size
		case level == "2":
			c.L2 = size
			c.CPUsPerL2 = len(parseCPUList(s.read(s.cpuDir(cpu, "cache", idx, "shared_cpu_list")...)))
		case level == "3":
			c.L3 = size
		}
	}
}
