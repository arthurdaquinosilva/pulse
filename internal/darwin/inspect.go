package darwin

import (
	"fmt"
	"strings"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// This file maps what the kernel says about a process's regions, threads
// and files onto pulse's portable kinds. It has no cgo, so it is tested on
// every platform.

// VM_MEMORY_* user tags (mach/vm_statistics.h) that pulse groups.
var regionTags = map[uint32]string{
	1: metrics.RegionHeap, 2: metrics.RegionHeap, 3: metrics.RegionHeap, 4: metrics.RegionHeap, // MALLOC, _SMALL, _LARGE, _HUGE
	7: metrics.RegionHeap, 8: metrics.RegionHeap, 9: metrics.RegionHeap, 11: metrics.RegionHeap, // _TINY, _LARGE_REUSABLE, _LARGE_REUSED, _NANO
	12: metrics.RegionHeap, 13: metrics.RegionHeap, 61: metrics.RegionHeap, // _MEDIUM, _PROB_GUARD, DYLD_MALLOC
	30: metrics.RegionStack, 31: metrics.RegionGuard, // STACK, GUARD
	32: metrics.RegionLibrary, 33: metrics.RegionLibrary, 35: metrics.RegionLibrary, // SHARED_PMAP (the dyld shared cache), DYLIB, UNSHARED_PMAP (its written pages)
	21: metrics.RegionGraphic, 42: metrics.RegionGraphic, 51: metrics.RegionGraphic, // IOKIT, COREGRAPHICS, LAYERKIT
	54: metrics.RegionGraphic, 55: metrics.RegionGraphic, 56: metrics.RegionGraphic, // COREGRAPHICS_DATA, _SHARED, _FRAMEBUFFERS
	57: metrics.RegionGraphic, 58: metrics.RegionGraphic, 68: metrics.RegionGraphic, // _BACKINGSTORES, _XALLOC, COREIMAGE
	70: metrics.RegionGraphic, 88: metrics.RegionGraphic, // IMAGEIO, IOSURFACE
}

// Share modes (sys/proc_info.h SM_*).
const (
	smEmpty         = 3 // nothing mapped yet: a reservation
	smShared        = 4
	smTrueShared    = 5
	smSharedAliased = 7
)

// regionKind classifies one region: by its file when it maps one, else by
// the tag the allocator gave it.
func regionKind(tag uint32, shareMode, prot int, path, exe string) string {
	switch {
	case path != "" && path == exe:
		return metrics.RegionProgram
	case strings.Contains(path, "dyld_shared_cache") || strings.HasSuffix(path, ".dylib") ||
		strings.Contains(path, ".framework/") || strings.HasSuffix(path, "/dyld"):
		return metrics.RegionLibrary
	case path != "":
		return metrics.RegionFile
	}
	if k, ok := regionTags[tag]; ok {
		return k
	}
	if prot == 0 || shareMode == smEmpty {
		return metrics.RegionGuard // no access, or nothing mapped yet
	}
	if shareMode == smShared || shareMode == smTrueShared || shareMode == smSharedAliased {
		return metrics.RegionShared
	}
	return metrics.RegionOther
}

// protText writes VM_PROT_* bits as "rwx".
func protText(prot int) string {
	b := []byte("---")
	if prot&1 != 0 {
		b[0] = 'r'
	}
	if prot&2 != 0 {
		b[1] = 'w'
	}
	if prot&4 != 0 {
		b[2] = 'x'
	}
	return string(b)
}

// threadState maps TH_STATE_* onto the process-state letters.
func threadState(s int) metrics.ProcState {
	switch s {
	case 1:
		return 'R'
	case 2, 5: // stopped, halted
		return 'T'
	case 3:
		return 'S'
	case 4:
		return 'D'
	}
	return 0
}

var fileKinds = []string{metrics.FileOther, metrics.FileRegular, metrics.FileDir, metrics.FileDevice, metrics.FilePipe,
	metrics.FileTCP, metrics.FileUDP, metrics.FileUnix, metrics.FileSocket, metrics.FileEvent, metrics.FileShared} // PL_FILE_* order

func fileKind(k int) string {
	if k < 0 || k >= len(fileKinds) {
		return metrics.FileOther
	}
	return fileKinds[k]
}

// TSI_S_* (netinet/tcp_fsm.h) in the words netstat uses.
var tcpStates = []string{"closed", "listen", "syn sent", "syn received", "established", "close wait",
	"fin wait 1", "closing", "last ack", "fin wait 2", "time wait"}

func tcpState(s int) string {
	if s < 0 || s >= len(tcpStates) {
		return ""
	}
	return tcpStates[s]
}

// hostPort joins an address and port; "*" for an unbound address, and
// brackets around IPv6 addresses.
func hostPort(addr string, port int) string {
	if port == 0 && (addr == "" || addr == "0.0.0.0" || addr == "::") {
		return ""
	}
	if addr == "" || addr == "0.0.0.0" || addr == "::" {
		addr = "*"
	} else if strings.Contains(addr, ":") {
		addr = "[" + addr + "]"
	}
	return fmt.Sprintf("%s:%d", addr, port)
}
