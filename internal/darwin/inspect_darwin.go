//go:build darwin

package darwin

/*
#include <stdlib.h>
#include "probe.h"
*/
import "C"

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// How much InspectProcess reads at most. A browser can have tens of
// thousands of regions; past this pulse shows the first ones.
const (
	maxThreads = 2048
	maxRegions = 16384
	maxFiles   = 4096
)

// InspectProcess implements metrics.Inspector.
func (s *Source) InspectProcess(pid int) (metrics.InspectRaw, error) {
	var out metrics.InspectRaw
	exe, _ := s.ProcessDetail(pid)

	threads := (*[maxThreads]C.pl_thread)(C.calloc(maxThreads, C.size_t(unsafe.Sizeof(C.pl_thread{}))))
	defer C.free(unsafe.Pointer(threads))
	n, err := C.pl_threads_read(C.int(pid), &threads[0], maxThreads)
	if n < 0 {
		if errors.Is(err, syscall.ESRCH) {
			return out, err
		}
		out.ThreadsErr = denied(err)
	}
	for i := 0; i < int(n); i++ {
		t := &threads[i]
		th := metrics.ThreadRaw{
			ID: uint64(t.tid), Name: clean(C.GoString(&t.name[0])), State: threadState(int(t.state)),
			Priority: int(t.priority), User: time.Duration(t.user_ns), System: time.Duration(t.system_ns), LastCPU: -1,
		}
		for k := 0; k < int(t.nlevels); k++ {
			th.ByCluster = append(th.ByCluster, metrics.ClusterCounters{Time: time.Duration(t.level_ns[k]),
				Cycles: uint64(t.level_cycles[k]), Instructions: uint64(t.level_instr[k]), EnergyNJ: uint64(t.level_energy_nj[k])})
		}
		out.Threads = append(out.Threads, th)
	}

	regions := (*[maxRegions]C.pl_region)(C.calloc(maxRegions, C.size_t(unsafe.Sizeof(C.pl_region{}))))
	defer C.free(unsafe.Pointer(regions))
	if n, err := C.pl_regions_read(C.int(pid), &regions[0], maxRegions); n < 0 {
		out.RegionsErr = denied(err)
	} else {
		out.Regions = make([]metrics.Region, 0, int(n))
		for i := 0; i < int(n); i++ {
			r := &regions[i]
			path := C.GoString(&r.path[0])
			out.Regions = append(out.Regions, metrics.Region{
				Start: uint64(r.addr), Size: uint64(r.size), Resident: uint64(r.resident), Swapped: uint64(r.swapped),
				Kind: regionKind(uint32(r.tag), int(r.share_mode), int(r.prot), path, exe), Path: path, Prot: protText(int(r.prot)),
			})
		}
	}

	files := (*[maxFiles]C.pl_file)(C.calloc(maxFiles, C.size_t(unsafe.Sizeof(C.pl_file{}))))
	defer C.free(unsafe.Pointer(files))
	if n, err := C.pl_files_read(C.int(pid), &files[0], maxFiles); n < 0 {
		out.FilesErr = denied(err)
	} else {
		out.Files = make([]metrics.OpenFile, 0, int(n))
		for i := 0; i < int(n); i++ {
			f := &files[i]
			out.Files = append(out.Files, metrics.OpenFile{
				FD: int(f.fd), Kind: fileKind(int(f.kind)), Path: C.GoString(&f.path[0]),
				Local:  hostPort(C.GoString(&f.laddr[0]), int(f.lport)),
				Remote: hostPort(C.GoString(&f.raddr[0]), int(f.rport)),
				State:  tcpState(int(f.tcp_state)),
			})
		}
	}
	return out, nil
}

// denied says why a part of a process could not be read.
func denied(err error) string {
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return "another user's process: run pulse with sudo to see inside it"
	}
	if err == nil {
		return "the kernel did not say"
	}
	return err.Error()
}
