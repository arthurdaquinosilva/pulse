package linux

import (
	"bufio"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// userHZ is the unit of the tick counters in /proc/stat and /proc/[pid]/stat.
// The kernel exports them in USER_HZ, which is fixed at 100 on every
// mainstream architecture (independent of the internal CONFIG_HZ).
const userHZ = 100

const nsPerTick = 1e9 / userHZ

// maxCPUs bounds every CPU index pulse accepts from the kernel. Linux's own
// limit (NR_CPUS) is at most 8192; anything larger is a corrupt or hostile
// file, and trusting it would make pulse allocate without bound.
const maxCPUs = 8192

func atou(s string) uint64 {
	v, _ := strconv.ParseUint(s, 10, 64)
	return v
}

func atoi(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}

// ------------------------------------------------------------ /proc/stat --

// parseStat reads per-CPU tick counters and the boot time from /proc/stat.
//
//	cpu0 user nice system idle iowait irq softirq steal guest guest_nice
//
// Guest time is already included in user/nice, so it is not added again.
// iowait counts as idle: the CPU was free to run something else, it just
// happened to have a task blocked on I/O. Interrupt and steal time count as
// system: the core was busy, just not with your code.
func parseStat(r io.Reader) (ticks []metrics.CPUTicks, btime int64) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "btime ") {
			btime = int64(atou(strings.TrimSpace(line[6:])))
			continue
		}
		if !strings.HasPrefix(line, "cpu") || len(line) < 4 || line[3] < '0' || line[3] > '9' {
			continue
		}
		f := strings.Fields(line)
		n, err := strconv.Atoi(f[0][3:])
		if err != nil || n < 0 || n >= maxCPUs {
			continue
		}
		v := make([]uint64, 8)
		for i := 1; i < len(f) && i <= 8; i++ {
			v[i-1] = atou(f[i])
		}
		for len(ticks) <= n {
			ticks = append(ticks, metrics.CPUTicks{})
		}
		ticks[n] = metrics.CPUTicks{
			User:   v[0],
			Nice:   v[1],
			System: v[2] + v[5] + v[6] + v[7],
			Idle:   v[3] + v[4],
		}
	}
	return ticks, btime
}

// --------------------------------------------------------- /proc/meminfo --

// parseMeminfo returns /proc/meminfo values in bytes.
func parseMeminfo(r io.Reader) map[string]uint64 {
	out := map[string]uint64{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		v := atou(f[0])
		if len(f) > 1 && f[1] == "kB" {
			v *= 1024
		}
		out[k] = v
	}
	return out
}

// parseKV parses "key value" lines such as /proc/vmstat.
func parseKV(r io.Reader) map[string]uint64 {
	out := map[string]uint64{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 {
			out[f[0]] = atou(f[1])
		}
	}
	return out
}

// parsePSI extracts the "some avg10" value from /proc/pressure/memory: the
// percentage of the last 10 s during which at least one task was stalled
// waiting for memory.
func parsePSI(s string) (float64, bool) {
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "some ") {
			continue
		}
		for _, f := range strings.Fields(line) {
			if v, ok := strings.CutPrefix(f, "avg10="); ok {
				x, err := strconv.ParseFloat(v, 64)
				return x, err == nil
			}
		}
	}
	return 0, false
}

// vmFromLinux maps Linux memory accounting onto metrics.VMStats.
//
// VMStats is page-based (it mirrors Mach); here every "page" is one byte
// (PageSize = 1) so byte amounts can be stored directly. The categories are:
//
//	App        = AnonPages   anonymous memory: heaps, stacks, private mappings
//	Cached     = Buffers + Cached + SReclaimable   ("buff/cache" in free(1))
//	Compressed = Zswap       RAM used by the zswap compressed pool
//	Wired      = everything else that is not free: unreclaimable slab, page
//	             tables, kernel stacks, vmalloc, driver memory, reservations
//	Free       = MemFree
func vmFromLinux(mi, vs map[string]uint64, psi float64, psiOK bool) metrics.VMStats {
	total := mi["MemTotal"]
	anon := mi["AnonPages"]
	cache := mi["Buffers"] + mi["Cached"] + mi["SReclaimable"]
	zswap := mi["Zswap"]
	free := mi["MemFree"]
	kernel := uint64(0)
	if accounted := free + anon + cache + zswap; total > accounted {
		kernel = total - accounted
	}

	v := metrics.VMStats{
		PageSize:   1,
		Total:      total,
		Free:       free,
		Internal:   anon,
		External:   cache,
		Wired:      kernel,
		Compressor: zswap,
		Compressed: mi["Zswapped"],
		SwapTotal:  mi["SwapTotal"],

		Faults:         vs["pgfault"],
		Pageins:        vs["pgmajfault"], // faults that had to read from disk
		Pageouts:       vs["pswpout"],
		Swapins:        vs["pswpin"],
		Swapouts:       vs["pswpout"],
		Compressions:   vs["zswpout"],
		Decompressions: vs["zswpin"],

		PressureAvailable: -1,
	}
	if st := mi["SwapTotal"]; st >= mi["SwapFree"] {
		v.SwapUsed = st - mi["SwapFree"]
	}
	if total > 0 {
		if avail, ok := mi["MemAvailable"]; ok {
			v.PressureAvailable = int(avail * 100 / total)
		}
	}
	if psiOK {
		switch {
		case psi >= 25:
			v.PressureState = 4
		case psi >= 5:
			v.PressureState = 2
		default:
			v.PressureState = 1
		}
	}
	return v
}

// --------------------------------------------------------- /proc/loadavg --

func parseLoadavg(s string) [3]float64 {
	var out [3]float64
	f := strings.Fields(s)
	for i := 0; i < 3 && i < len(f); i++ {
		out[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return out
}

// --------------------------------------------------------- /proc/[pid] ----

type procStat struct {
	comm           string
	state          byte
	ppid           int
	flags          uint64
	minflt, majflt uint64
	utime, stime   uint64 // ticks
	priority, nice int
	threads        int
	starttime      uint64 // ticks since boot
	vsize          uint64 // bytes
	rss            uint64 // pages
	processor      int    // the CPU it last ran on; -1 when absent
}

// pfKthread is the PF_KTHREAD bit in /proc/[pid]/stat's flags field.
const pfKthread = 0x00200000

// parseProcStat parses /proc/[pid]/stat. The command name is wrapped in
// parentheses and may itself contain spaces or ')', so the last ')' marks
// its end.
func parseProcStat(s string) (procStat, bool) {
	open := strings.IndexByte(s, '(')
	end := strings.LastIndexByte(s, ')')
	if open < 0 || end < open || end+2 > len(s) {
		return procStat{}, false
	}
	f := strings.Fields(s[end+2:])
	if len(f) < 22 {
		return procStat{}, false
	}
	// f[k] is field number k+3 in proc(5).
	processor := -1
	if len(f) > 36 {
		processor = atoi(f[36])
	}
	return procStat{
		processor: processor,
		comm:      s[open+1 : end],
		state:     f[0][0],
		ppid:      atoi(f[1]),
		flags:     atou(f[6]),
		minflt:    atou(f[7]),
		majflt:    atou(f[9]),
		utime:     atou(f[11]),
		stime:     atou(f[12]),
		priority:  atoi(f[15]),
		nice:      atoi(f[16]),
		threads:   atoi(f[17]),
		starttime: atou(f[19]),
		vsize:     atou(f[20]),
		rss:       atou(f[21]),
	}, true
}

type procStatus struct {
	uid     uint32
	rssAnon uint64 // bytes
	vmSwap  uint64 // bytes
	ctxt    uint64 // voluntary + involuntary context switches
	hasUID  bool
}

func parseProcStatus(s string) procStatus {
	var st procStatus
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		switch k {
		case "Uid":
			if len(f) >= 2 {
				st.uid = uint32(atou(f[1])) // effective UID, like ps(1)
				st.hasUID = true
			}
		case "RssAnon":
			st.rssAnon = atou(f[0]) * 1024
		case "VmSwap":
			st.vmSwap = atou(f[0]) * 1024
		case "voluntary_ctxt_switches", "nonvoluntary_ctxt_switches":
			st.ctxt += atou(f[0])
		}
	}
	return st
}

// parseProcIO returns storage-level bytes read and written by a process.
func parseProcIO(s string) (read, written uint64) {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch k {
		case "read_bytes":
			read = atou(strings.TrimSpace(v))
		case "write_bytes":
			written = atou(strings.TrimSpace(v))
		}
	}
	return read, written
}

// parseCmdline splits /proc/[pid]/cmdline (NUL-separated argv).
func parseCmdline(b []byte) []string {
	s := strings.TrimRight(string(b), "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

// ------------------------------------------------------- /proc/net/dev ----

func parseNetDev(r io.Reader) []metrics.NetIfRaw {
	var out []metrics.NetIfRaw
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 16 {
			continue
		}
		name = strings.TrimSpace(name)
		out = append(out, metrics.NetIfRaw{
			Name:      name,
			Up:        true,
			Loopback:  name == "lo",
			RxBytes:   atou(f[0]),
			RxPackets: atou(f[1]),
			RxErrors:  atou(f[2]),
			TxBytes:   atou(f[8]),
			TxPackets: atou(f[9]),
			TxErrors:  atou(f[10]),
		})
	}
	return out
}

// ----------------------------------------------------- /proc/diskstats ----

// wholeDisk matches physical whole-disk devices, excluding partitions,
// device-mapper, md RAID, loop and RAM disks — those are layered on top of
// physical disks and would double-count their I/O.
var wholeDisk = regexp.MustCompile(`^((s|v|xv|h)d[a-z]+|nvme\d+n\d+|mmcblk\d+)$`)

// diskSector is the unit of /proc/diskstats sector counts — always 512 bytes,
// regardless of the device's real sector size.
const diskSector = 512

func parseDiskstats(r io.Reader) metrics.DiskRaw {
	var d metrics.DiskRaw
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 11 || !wholeDisk.MatchString(f[2]) {
			continue
		}
		d.Reads += atou(f[3])
		d.BytesRead += atou(f[5]) * diskSector
		d.ReadTimeNS += atou(f[6]) * 1e6
		d.Writes += atou(f[7])
		d.BytesWritten += atou(f[9]) * diskSector
		d.WriteTimeNS += atou(f[10]) * 1e6
	}
	return d
}

// ---------------------------------------------------------- misc / sysfs --

// parseCPUList parses the kernel's cpulist format: "0-3,8,10-11".
func parseCPUList(s string) []int {
	var out []int
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		if a < 0 || b >= maxCPUs {
			continue
		}
		for i := a; i <= b && len(out) < maxCPUs; i++ {
			out = append(out, i)
		}
	}
	return out
}

// cpuFlags returns the feature flags of the first CPU in /proc/cpuinfo (x86).
func cpuFlags(cpuinfo string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(cpuinfo, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "flags" {
			for _, f := range strings.Fields(v) {
				out[f] = true
			}
			break
		}
	}
	return out
}

// parseCacheSize parses sysfs cache sizes such as "32K", "1024K", "8M".
func parseCacheSize(s string) uint64 {
	s = strings.TrimSpace(s)
	mult := uint64(1)
	switch {
	case strings.HasSuffix(s, "K"):
		mult, s = 1<<10, s[:len(s)-1]
	case strings.HasSuffix(s, "M"):
		mult, s = 1<<20, s[:len(s)-1]
	case strings.HasSuffix(s, "G"):
		mult, s = 1<<30, s[:len(s)-1]
	}
	return atou(s) * mult
}

// parseOSRelease returns NAME and VERSION_ID from /etc/os-release.
func parseOSRelease(s string) (name, version string) {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "NAME":
			name = v
		case "VERSION_ID":
			version = v
		}
	}
	return name, version
}

// cpuModel derives a human-readable CPU name from /proc/cpuinfo. x86 reports
// "model name"; ARM reports numeric implementer/part IDs instead.
func cpuModel(s string) string {
	var model, impl, part string
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "model name", "Model Name", "cpu model":
			if model == "" {
				model = v
			}
		case "CPU implementer":
			if impl == "" {
				impl = strings.ToLower(v)
			}
		case "CPU part":
			if part == "" {
				part = strings.ToLower(v)
			}
		}
	}
	if model != "" {
		return strings.Join(strings.Fields(model), " ")
	}
	if impl == "" {
		return ""
	}
	return armName(impl, part)
}

var armImplementers = map[string]string{
	"0x41": "ARM", "0x42": "Broadcom", "0x43": "Cavium", "0x46": "Fujitsu",
	"0x48": "HiSilicon", "0x4e": "NVIDIA", "0x51": "Qualcomm", "0x61": "Apple",
	"0xc0": "Ampere", "0x6d": "Microsoft",
}

var armParts = map[string]string{
	"0xd03": "Cortex-A53", "0xd04": "Cortex-A35", "0xd05": "Cortex-A55", "0xd07": "Cortex-A57",
	"0xd08": "Cortex-A72", "0xd09": "Cortex-A73", "0xd0a": "Cortex-A75", "0xd0b": "Cortex-A76",
	"0xd0c": "Neoverse-N1", "0xd0d": "Cortex-A77", "0xd40": "Neoverse-V1", "0xd41": "Cortex-A78",
	"0xd44": "Cortex-X1", "0xd46": "Cortex-A510", "0xd47": "Cortex-A710", "0xd48": "Cortex-X2",
	"0xd49": "Neoverse-N2", "0xd4b": "Cortex-A78C", "0xd4d": "Cortex-A715", "0xd4e": "Cortex-X3",
	"0xd4f": "Neoverse-V2", "0xd80": "Cortex-A520", "0xd81": "Cortex-A720", "0xd82": "Cortex-X4",
	"0xd8e": "Neoverse-N3",
}

func armName(impl, part string) string {
	vendor, ok := armImplementers[impl]
	if !ok {
		vendor = "ARM implementer " + impl
	}
	if impl == "0x41" {
		if p, ok := armParts[part]; ok {
			return vendor + " " + p
		}
	}
	if part != "" && part != "0x000" {
		return vendor + " (part " + part + ")"
	}
	return vendor + " CPU" // e.g. virtualised cores that hide their part number
}

// ------------------------------------------------------------ topology ----

type cpuGroup struct {
	name string
	cpus []int
}

// groupByValue splits CPUs into tiers by a per-CPU number such as
// cpu_capacity or max frequency. Higher values come first. It returns nil
// when all CPUs are equal (a homogeneous chip).
func groupByValue(vals map[int]uint64) []cpuGroup {
	byVal := map[uint64][]int{}
	for cpu, v := range vals {
		byVal[v] = append(byVal[v], cpu)
	}
	if len(byVal) < 2 {
		return nil
	}
	keys := make([]uint64, 0, len(byVal))
	for k := range byVal {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] > keys[j] })

	names := map[int][]string{
		2: {"Performance", "Efficiency"},
		3: {"Prime", "Performance", "Efficiency"},
	}[len(keys)]
	out := make([]cpuGroup, len(keys))
	for i, k := range keys {
		cpus := byVal[k]
		sort.Ints(cpus)
		name := "Tier " + strconv.Itoa(i+1)
		if names != nil {
			name = names[i]
		}
		out[i] = cpuGroup{name: name, cpus: cpus}
	}
	return out
}
