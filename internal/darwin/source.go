//go:build darwin

// Package darwin implements metrics.Source on macOS by calling Mach, BSD and
// IOKit interfaces directly (see probe.c). Nothing is obtained by spawning
// other programs.
package darwin

/*
#cgo CFLAGS: -O2 -Wall
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation -lIOReport
#include "probe.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Source reads macOS kernel counters. Buffers are reused between calls, so a
// Source must not be used from multiple goroutines concurrently.
type Source struct {
	cpuBuf  []C.pl_cpu_ticks
	procBuf []C.pl_proc
	netBuf  []C.pl_netif
	npBuf   []C.pl_netproc
	clocks  clockState
}

// New returns a Source for the running Mac.
func New() *Source {
	return &Source{
		cpuBuf:  make([]C.pl_cpu_ticks, 256),
		procBuf: make([]C.pl_proc, 2048),
		netBuf:  make([]C.pl_netif, 128),
		npBuf:   make([]C.pl_netproc, 1024),
	}
}

var _ metrics.Source = (*Source)(nil)

// CPUTicks implements metrics.Source.
func (s *Source) CPUTicks() ([]metrics.CPUTicks, error) {
	var n C.int
	if C.pl_cpu_ticks_read(&s.cpuBuf[0], C.int(len(s.cpuBuf)), &n) != 0 {
		return nil, errors.New("host_processor_info failed")
	}
	out := make([]metrics.CPUTicks, int(n))
	for i := range out {
		t := s.cpuBuf[i]
		out[i] = metrics.CPUTicks{
			User: uint64(t.user), System: uint64(t.system),
			Idle: uint64(t.idle), Nice: uint64(t.nice),
		}
	}
	return out, nil
}

// VM implements metrics.Source.
func (s *Source) VM() (metrics.VMStats, error) {
	var v C.pl_vm
	if C.pl_vm_read(&v) != 0 {
		return metrics.VMStats{}, errors.New("host_statistics64 failed")
	}
	return metrics.VMStats{
		PageSize:          uint64(v.page_size),
		Total:             uint64(v.total_bytes),
		Free:              uint64(v.free_count),
		Active:            uint64(v.active_count),
		Inactive:          uint64(v.inactive_count),
		Speculative:       uint64(v.speculative_count),
		Wired:             uint64(v.wire_count),
		Compressor:        uint64(v.compressor_count),
		Purgeable:         uint64(v.purgeable_count),
		External:          uint64(v.external_count),
		Internal:          uint64(v.internal_count),
		Throttled:         uint64(v.throttled_count),
		Compressed:        uint64(v.compressed_count),
		Faults:            uint64(v.faults),
		COWFaults:         uint64(v.cow_faults),
		Pageins:           uint64(v.pageins),
		Pageouts:          uint64(v.pageouts),
		Swapins:           uint64(v.swapins),
		Swapouts:          uint64(v.swapouts),
		Compressions:      uint64(v.compressions),
		Decompressions:    uint64(v.decompressions),
		SwapTotal:         uint64(v.swap_total),
		SwapUsed:          uint64(v.swap_used),
		PressureAvailable: int(v.pressure_available),
		PressureState:     int(v.pressure_state),
	}, nil
}

// LoadAvg implements metrics.Source.
func (s *Source) LoadAvg() ([3]float64, error) {
	var l [3]C.double
	if C.pl_loadavg(&l[0]) != 0 {
		return [3]float64{}, errors.New("getloadavg failed")
	}
	return [3]float64{float64(l[0]), float64(l[1]), float64(l[2])}, nil
}

// Processes implements metrics.Source.
func (s *Source) Processes() ([]metrics.ProcRaw, error) {
	var n int
	for {
		n = int(C.pl_procs_read(&s.procBuf[0], C.int(len(s.procBuf))))
		if n < 0 {
			return nil, errors.New("proc_listpids failed")
		}
		if n < len(s.procBuf) {
			break
		}
		s.procBuf = make([]C.pl_proc, len(s.procBuf)*2)
	}

	traffic, _ := s.traffic()
	out := make([]metrics.ProcRaw, n)
	for i := 0; i < n; i++ {
		p := &s.procBuf[i]
		flags := uint32(p.flags)
		out[i] = metrics.ProcRaw{
			PID:            int(p.pid),
			PPID:           int(p.ppid),
			UID:            uint32(p.uid),
			Status:         uint32(p.status),
			Nice:           int(p.nice),
			Priority:       int(p.priority),
			Name:           C.GoString(&p.name[0]),
			Start:          time.Unix(int64(p.start_sec), int64(p.start_usec)*1000),
			HasTask:        flags&C.PL_PROC_HAS_TASK != 0,
			HasRusage:      flags&C.PL_PROC_HAS_RUSAGE != 0,
			Threads:        int(p.threads),
			RunningThreads: int(p.running_threads),
			UserNS:         uint64(p.user_ns),
			SystemNS:       uint64(p.system_ns),
			RSS:            uint64(p.rss),
			VSize:          uint64(p.vsize),
			Footprint:      uint64(p.footprint),
			Faults:         uint64(p.faults),
			Pageins:        uint64(p.pageins),
			CSW:            uint64(p.csw),
			Syscalls:       uint64(p.syscalls_mach) + uint64(p.syscalls_unix),
			DiskRead:       uint64(p.disk_read),
			DiskWritten:    uint64(p.disk_written),
			Instructions:   uint64(p.instructions),
			Cycles:         uint64(p.cycles),
			EnergyNJ:       uint64(p.energy_nj),
		}
		if t, ok := traffic[out[i].PID]; ok {
			out[i].NetRx, out[i].NetTx = uint64(t.rx), uint64(t.tx)
		}
	}
	return out, nil
}

// traffic reads the bytes each process has moved over the network, by PID;
// false when macOS does not say.
func (s *Source) traffic() (map[int]C.pl_netproc, bool) {
	for {
		n := int(C.pl_netprocs_read(&s.npBuf[0], C.int(len(s.npBuf))))
		if n < 0 {
			return nil, false
		}
		if n == len(s.npBuf) { // maybe cut short
			s.npBuf = make([]C.pl_netproc, 2*n)
			continue
		}
		out := make(map[int]C.pl_netproc, n)
		for _, p := range s.npBuf[:n] {
			out[int(p.pid)] = p
		}
		return out, true
	}
}

// ProcessDetail implements metrics.Source.
func (s *Source) ProcessDetail(pid int) (string, []string) {
	var path string
	buf := make([]byte, 4096) // PROC_PIDPATHINFO_MAXSIZE
	if n := C.pl_proc_path(C.int(pid), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf))); n > 0 {
		path = string(buf[:n])
	}
	var args []string
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil {
		args = ParseProcArgs(raw)
	}
	return path, args
}

// Network implements metrics.Source.
func (s *Source) Network() ([]metrics.NetIfRaw, error) {
	n := int(C.pl_net_read(&s.netBuf[0], C.int(len(s.netBuf))))
	if n < 0 {
		return nil, errors.New("sysctl NET_RT_IFLIST2 failed")
	}
	out := make([]metrics.NetIfRaw, n)
	for i := 0; i < n; i++ {
		f := &s.netBuf[i]
		flags := uint32(f.flags)
		out[i] = metrics.NetIfRaw{
			Name:      C.GoString(&f.name[0]),
			Up:        flags&unix.IFF_UP != 0,
			Loopback:  flags&unix.IFF_LOOPBACK != 0,
			RxBytes:   uint64(f.ibytes),
			TxBytes:   uint64(f.obytes),
			RxPackets: uint64(f.ipackets),
			TxPackets: uint64(f.opackets),
			RxErrors:  uint64(f.ierrors),
			TxErrors:  uint64(f.oerrors),
		}
	}
	return out, nil
}

// Disk implements metrics.Source.
func (s *Source) Disk() (metrics.DiskRaw, error) {
	var d C.pl_disk
	if C.pl_disk_read(&d) != 0 {
		return metrics.DiskRaw{}, errors.New("IOKit block storage query failed")
	}
	return metrics.DiskRaw{
		BytesRead:    uint64(d.bytes_read),
		BytesWritten: uint64(d.bytes_written),
		Reads:        uint64(d.reads),
		Writes:       uint64(d.writes),
		ReadTimeNS:   uint64(d.read_time_ns),
		WriteTimeNS:  uint64(d.write_time_ns),
	}, nil
}

// Filesystems implements metrics.Source. It reports user-visible local
// volumes. On APFS every volume in a container shares the same free space,
// so "/" already reflects the whole internal disk.
func (s *Source) Filesystems() ([]metrics.FSUsage, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	stats := make([]unix.Statfs_t, n)
	if n, err = unix.Getfsstat(stats, unix.MNT_NOWAIT); err != nil {
		return nil, err
	}
	var out []metrics.FSUsage
	for _, st := range stats[:n] {
		mount := unix.ByteSliceToString(st.Mntonname[:])
		if st.Flags&unix.MNT_LOCAL == 0 || st.Blocks == 0 {
			continue
		}
		if mount != "/" && (st.Flags&unix.MNT_DONTBROWSE != 0 || strings.HasPrefix(mount, "/System/Volumes")) {
			continue
		}
		bs := uint64(st.Bsize)
		total := st.Blocks * bs
		avail := st.Bavail * bs
		out = append(out, metrics.FSUsage{
			Mount:  mount,
			Device: unix.ByteSliceToString(st.Mntfromname[:]),
			Type:   unix.ByteSliceToString(st.Fstypename[:]),
			Total:  total,
			Avail:  avail,
			Used:   total - min(avail, total),
		})
	}
	return out, nil
}

// Power implements metrics.PowerReader. The SMC's whole-system reading,
// when present, is the total; the IOReport domains are parts of it.
func (s *Source) Power() (metrics.PowerRaw, bool) {
	var p C.pl_power
	if C.pl_power_read(&p) != 0 {
		return metrics.PowerRaw{}, false
	}
	has := uint32(p.has)
	system := has&C.PL_PW_SYSTEM != 0
	var out metrics.PowerRaw
	if system {
		out.Domains = append(out.Domains, metrics.PowerDomainRaw{Name: "System", Watts: float64(p.system_w), Gauge: true})
	}
	for _, d := range []struct {
		bit  uint32
		name string
		nj   C.uint64_t
	}{
		{C.PL_PW_CPU, "CPU", p.cpu_nj}, {C.PL_PW_GPU, "GPU", p.gpu_nj},
		{C.PL_PW_ANE, "ANE", p.ane_nj}, {C.PL_PW_DRAM, "DRAM", p.dram_nj},
	} {
		if has&d.bit != 0 {
			out.Domains = append(out.Domains, metrics.PowerDomainRaw{Name: d.name, NJ: uint64(d.nj), Part: system})
		}
	}
	return out, true
}

// GPU implements metrics.GPUReader.
func (s *Source) GPU() (metrics.GPURaw, bool) {
	var g C.pl_gpu
	if C.pl_gpu_read(&g) != 0 {
		return metrics.GPURaw{}, false
	}
	return metrics.GPURaw{
		Name:    C.GoString(&g.name[0]),
		Util:    float64(g.util) / 100,
		MemUsed: uint64(g.mem_used),
	}, true
}

// SystemInfo implements metrics.Source.
func (s *Source) SystemInfo() (metrics.SystemInfo, error) {
	info := metrics.SystemInfo{
		OS:            "darwin",
		KernelName:    "Darwin",
		Caps:          metrics.Capabilities{ProcCounters: true, ProcEnergy: true, ProcSyscalls: true},
		OSName:        "macOS",
		Hostname:      sysctlString("kern.hostname"),
		OSVersion:     sysctlString("kern.osproductversion"),
		OSBuild:       sysctlString("kern.osversion"),
		KernelRelease: sysctlString("kern.osrelease"),
		Model:         sysctlString("hw.model"),
		Chip:          sysctlString("machdep.cpu.brand_string"),
		Arch:          sysctlString("hw.machine"),
		MemTotal:      sysctlU64("hw.memsize"),
		PageSize:      sysctlU64("hw.pagesize"),
		CacheLine:     sysctlU64("hw.cachelinesize"),
		LogicalCPUs:   int(sysctlU64("hw.logicalcpu")),
		PhysicalCPUs:  int(sysctlU64("hw.physicalcpu")),
		IsRoot:        os.Geteuid() == 0,
	}
	_, info.Caps.ProcNetwork = s.traffic()
	if info.LogicalCPUs == 0 {
		return info, errors.New("could not determine CPU count")
	}
	if tv, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		info.BootTime = time.Unix(tv.Unix())
	}
	if h, err := os.Hostname(); err == nil && info.Hostname == "" {
		info.Hostname = h
	}

	// The AVX sysctls exist on Intel Macs only; elsewhere they read as 0.
	info.Registers = metrics.RegistersOf(info.Arch, sysctlU64("hw.optional.avx1_0") == 1, sysctlU64("hw.optional.avx512f") == 1)

	levels := readPerfLevels()
	types, physical := deviceTreeClusters(info.LogicalCPUs)
	info.Clusters, info.CPUCluster = BuildTopology(info.LogicalCPUs, levels, types)
	l1, l2 := CacheIDs(info.Clusters, info.CPUCluster, levels, physical)
	info.SetCaches(l1, l2, nil)
	return info, nil
}

func readPerfLevels() []PerfLevel {
	n := int(sysctlU64("hw.nperflevels"))
	levels := make([]PerfLevel, 0, n)
	for i := 0; i < n; i++ {
		p := fmt.Sprintf("hw.perflevel%d.", i)
		levels = append(levels, PerfLevel{
			Name:         sysctlString(p + "name"),
			LogicalCPUs:  int(sysctlU64(p + "logicalcpu")),
			PhysicalCPUs: int(sysctlU64(p + "physicalcpu")),
			L1I:          sysctlU64(p + "l1icachesize"),
			L1D:          sysctlU64(p + "l1dcachesize"),
			L2:           sysctlU64(p + "l2cachesize"),
			CPUsPerL2:    int(sysctlU64(p + "cpusperl2")),
			SharesL2:     sysctlU64(p + "sharesl2"),
		})
	}
	return levels
}

// deviceTreeClusters returns each logical CPU's cluster-type letter and the
// number of the physical cluster it sits in (-1 if not published); nil when
// the device tree does not list every CPU.
func deviceTreeClusters(ncpu int) (types []byte, physical []int) {
	types = make([]byte, ncpu)
	ids := make([]C.int, ncpu)
	n := int(C.pl_cpu_clusters((*C.char)(unsafe.Pointer(&types[0])), &ids[0], C.int(ncpu)))
	if n != ncpu {
		return nil, nil
	}
	physical = make([]int, ncpu)
	for i, id := range ids {
		physical[i] = int(id)
	}
	return types, physical
}

func sysctlString(name string) string {
	v, err := unix.Sysctl(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

func sysctlU64(name string) uint64 {
	if v, err := unix.SysctlUint64(name); err == nil {
		return v
	}
	if v, err := unix.SysctlUint32(name); err == nil {
		return uint64(v)
	}
	return 0
}
