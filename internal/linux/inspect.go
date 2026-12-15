package linux

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// Limits on what InspectProcess reads: a process can have tens of
// thousands of mappings or descriptors.
const (
	maxThreads = 4096
	maxRegions = 16384
	maxFiles   = 4096
)

// InspectProcess implements metrics.Inspector: threads from
// /proc/[pid]/task, the memory map from smaps, open files from fd.
func (s *Source) InspectProcess(pid int) (metrics.InspectRaw, error) {
	var out metrics.InspectRaw
	dir := s.path("proc", strconv.Itoa(pid))
	if _, err := os.Stat(dir); err != nil {
		return out, err
	}

	if ents, err := os.ReadDir(dir + "/task"); err != nil {
		out.ThreadsErr = denied(err)
	} else {
		for _, e := range ents {
			if len(out.Threads) >= maxThreads {
				break
			}
			ps, ok := parseProcStat(s.read("proc", strconv.Itoa(pid), "task", e.Name(), "stat"))
			if !ok {
				continue // exited between the listing and the read
			}
			id, _ := strconv.ParseUint(e.Name(), 10, 64)
			out.Threads = append(out.Threads, metrics.ThreadRaw{
				ID: id, Name: ps.comm, State: metrics.ProcState(ps.state), Priority: ps.priority,
				User: time.Duration(ps.utime * nsPerTick), System: time.Duration(ps.stime * nsPerTick), LastCPU: ps.processor,
			})
		}
	}

	exe, _ := os.Readlink(dir + "/exe")
	if f, err := os.Open(dir + "/smaps"); err != nil {
		out.RegionsErr = denied(err)
	} else {
		out.Regions, err = parseSmaps(f, exe)
		f.Close()
		if err != nil {
			out.Regions, out.RegionsErr = nil, denied(err)
		}
	}

	if ents, err := os.ReadDir(dir + "/fd"); err != nil {
		out.FilesErr = denied(err)
	} else {
		var socks map[uint64]metrics.OpenFile
		for _, e := range ents {
			if len(out.Files) >= maxFiles {
				break
			}
			fd, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			target, err := os.Readlink(dir + "/fd/" + e.Name())
			if err != nil {
				continue
			}
			f := classifyFD(fd, target)
			if f.Kind == metrics.FileRegular {
				if st, err := os.Stat(dir + "/fd/" + e.Name()); err == nil && st.IsDir() {
					f.Kind = metrics.FileDir
				}
			}
			if ino, ok := socketInode(target); ok {
				if socks == nil {
					socks = s.sockets(pid)
				}
				if sk, ok := socks[ino]; ok {
					sk.FD = fd
					f = sk
				}
			}
			out.Files = append(out.Files, f)
		}
	}
	return out, nil
}

// denied says why a part of a process could not be read.
func denied(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "another user's process: run pulse as root to see inside it"
	}
	return err.Error()
}

// parseSmaps reads /proc/[pid]/smaps: a header line per mapping, then
// "Key: value kB" lines, of which pulse keeps Rss and Swap.
func parseSmaps(r io.Reader, exe string) ([]metrics.Region, error) {
	var out []metrics.Region
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if k, v, ok := strings.Cut(line, ":"); ok && !strings.Contains(k, " ") && !strings.Contains(k, "-") {
			if len(out) == 0 {
				continue
			}
			r := &out[len(out)-1]
			switch k {
			case "Rss":
				r.Resident = kB(v)
			case "Swap":
				r.Swapped = kB(v)
			}
			continue
		}
		if len(out) >= maxRegions {
			break
		}
		if r, ok := parseMapsLine(line, exe); ok {
			out = append(out, r)
		}
	}
	return out, sc.Err()
}

func kB(v string) uint64 {
	f := strings.Fields(v)
	if len(f) == 0 {
		return 0
	}
	return atou(f[0]) * 1024
}

// parseMapsLine reads "start-end perms offset dev inode [path]".
func parseMapsLine(line, exe string) (metrics.Region, bool) {
	f := strings.Fields(line)
	if len(f) < 5 {
		return metrics.Region{}, false
	}
	lo, hi, ok := strings.Cut(f[0], "-")
	if !ok {
		return metrics.Region{}, false
	}
	start, err1 := strconv.ParseUint(lo, 16, 64)
	end, err2 := strconv.ParseUint(hi, 16, 64)
	if err1 != nil || err2 != nil || end < start || len(f[1]) < 4 {
		return metrics.Region{}, false
	}
	path := ""
	if len(f) > 5 {
		path = strings.Join(f[5:], " ")
	}
	perms := f[1]
	return metrics.Region{Start: start, Size: end - start, Path: path, Prot: perms[:3],
		Kind: mapsKind(path, perms, exe)}, true
}

// mapsKind classifies a mapping by its path, or by its permissions when
// it is anonymous.
func mapsKind(path, perms, exe string) string {
	shared := len(perms) >= 4 && perms[3] == 's'
	switch {
	case path == "[heap]":
		return metrics.RegionHeap
	case strings.HasPrefix(path, "[stack"):
		return metrics.RegionStack
	case path == "[vdso]" || path == "[vvar]" || path == "[vsyscall]" || path == "[vvar_vclock]":
		return metrics.RegionLibrary
	case path != "" && path == exe:
		return metrics.RegionProgram
	case strings.Contains(path, ".so"):
		return metrics.RegionLibrary
	case strings.HasPrefix(path, "/dev/dri") || strings.HasPrefix(path, "/dev/nvidia") || strings.HasPrefix(path, "/dev/kfd"):
		return metrics.RegionGraphic
	case strings.HasPrefix(path, "/dev/shm/") || strings.HasPrefix(path, "/SYSV") || strings.HasPrefix(path, "/memfd:"):
		return metrics.RegionShared
	case strings.HasPrefix(path, "/"):
		return metrics.RegionFile
	case strings.HasPrefix(perms, "---"):
		return metrics.RegionGuard
	case shared:
		return metrics.RegionShared
	}
	return metrics.RegionOther
}

// classifyFD reads what an fd link points to.
func classifyFD(fd int, target string) metrics.OpenFile {
	f := metrics.OpenFile{FD: fd, Kind: metrics.FileOther, Path: target}
	switch {
	case strings.HasPrefix(target, "socket:["):
		f.Kind, f.Path = metrics.FileSocket, ""
	case strings.HasPrefix(target, "pipe:["):
		f.Kind, f.Path = metrics.FilePipe, ""
	case strings.HasPrefix(target, "anon_inode:"):
		kind := strings.Trim(strings.TrimPrefix(target, "anon_inode:"), "[]")
		f.Path = kind
		switch kind {
		case "eventpoll", "eventfd", "inotify", "timerfd", "signalfd", "fanotify", "io_uring", "pidfd":
			f.Kind = metrics.FileEvent
		}
	case strings.HasPrefix(target, "/memfd:") || strings.HasPrefix(target, "/dev/shm/"):
		f.Kind = metrics.FileShared
	case strings.HasPrefix(target, "/dev/"):
		f.Kind = metrics.FileDevice
	case strings.HasPrefix(target, "/"):
		f.Kind = metrics.FileRegular
	}
	return f
}

func socketInode(target string) (uint64, bool) {
	s, ok := strings.CutPrefix(target, "socket:[")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(s, "]"), 10, 64)
	return n, err == nil
}

// sockets reads the process's network namespace's sockets by inode.
func (s *Source) sockets(pid int) map[uint64]metrics.OpenFile {
	out := map[uint64]metrics.OpenFile{}
	base := []string{"proc", strconv.Itoa(pid), "net"}
	for _, t := range []struct{ file, kind string }{
		{"tcp", metrics.FileTCP}, {"tcp6", metrics.FileTCP}, {"udp", metrics.FileUDP}, {"udp6", metrics.FileUDP},
	} {
		parseInetSockets(strings.NewReader(s.read(append(base, t.file)...)), t.kind, out)
	}
	parseUnixSockets(strings.NewReader(s.read(append(base, "unix")...)), out)
	return out
}

// TCP states in /proc/net/tcp's "st" column (include/net/tcp_states.h).
var linuxTCPStates = map[string]string{
	"01": "established", "02": "syn sent", "03": "syn received", "04": "fin wait 1", "05": "fin wait 2",
	"06": "time wait", "07": "closed", "08": "close wait", "09": "last ack", "0A": "listen", "0B": "closing",
}

// parseInetSockets reads /proc/net/{tcp,udp}{,6}:
// "sl local_address rem_address st tx_queue:rx_queue tr:tm->when retrnsmt uid timeout inode".
func parseInetSockets(r io.Reader, kind string, out map[uint64]metrics.OpenFile) {
	sc := bufio.NewScanner(r)
	sc.Scan() // header
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		ino, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil || ino == 0 {
			continue
		}
		o := metrics.OpenFile{Kind: kind, Local: inetAddr(f[1]), Remote: inetAddr(f[2])}
		if kind == metrics.FileTCP {
			o.State = linuxTCPStates[strings.ToUpper(f[3])]
			if o.State == "listen" {
				o.Remote = ""
			}
		}
		out[ino] = o
	}
}

// inetAddr decodes "0100007F:1F90" (IPv4) or a 32-digit IPv6 address, each
// 32-bit word in the host's byte order (little-endian on every platform
// Linux runs pulse on), then a hex port.
func inetAddr(s string) string {
	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return ""
	}
	port, err := strconv.ParseUint(p, 16, 16)
	b, err2 := hex.DecodeString(h)
	if err != nil || err2 != nil || (len(b) != 4 && len(b) != 16) {
		return ""
	}
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	ip := net.IP(b)
	if ip.IsUnspecified() {
		if port == 0 {
			return ""
		}
		return fmt.Sprintf("*:%d", port)
	}
	return net.JoinHostPort(ip.String(), strconv.FormatUint(port, 10))
}

// parseUnixSockets reads /proc/net/unix:
// "Num RefCount Protocol Flags Type St Inode [Path]".
func parseUnixSockets(r io.Reader, out map[uint64]metrics.OpenFile) {
	sc := bufio.NewScanner(r)
	sc.Scan()
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 7 {
			continue
		}
		ino, err := strconv.ParseUint(f[6], 10, 64)
		if err != nil {
			continue
		}
		o := metrics.OpenFile{Kind: metrics.FileUnix}
		if len(f) > 7 {
			o.Path = strings.Join(f[7:], " ")
		}
		out[ino] = o
	}
}
