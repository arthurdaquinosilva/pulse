package linux

import (
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

const smapsFixture = `55d0c0a00000-55d0c0a20000 r-xp 00000000 08:01 1234 /usr/bin/demo
Size:                128 kB
Rss:                  96 kB
Swap:                  0 kB
VmFlags: rd ex mr mw me dw
55d0c1000000-55d0c1400000 rw-p 00000000 00:00 0 [heap]
Rss:                4096 kB
Swap:                 64 kB
7f00aa000000-7f00aa200000 r-xp 00000000 08:01 99 /usr/lib/x86_64-linux-gnu/libc.so.6
Rss:                1024 kB
7f00ab000000-7f00ab001000 ---p 00000000 00:00 0
Rss:                   0 kB
7f00ac000000-7f00ac100000 rw-s 00000000 00:05 7 /dev/shm/cache
Rss:                 512 kB
7f00ad000000-7f00ad800000 rw-p 00000000 00:00 0
Rss:                2048 kB
7ffc00000000-7ffc00021000 rw-p 00000000 00:00 0 [stack]
Rss:                  32 kB
7f00ae000000-7f00ae010000 r--p 00000000 08:01 55 /var/lib/demo/data file.db
Rss:                  16 kB
`

func TestParseSmaps(t *testing.T) {
	got, err := parseSmaps(strings.NewReader(smapsFixture), "/usr/bin/demo")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		kind     string
		resident uint64
	}{
		{metrics.RegionProgram, 96 << 10}, {metrics.RegionHeap, 4096 << 10}, {metrics.RegionLibrary, 1024 << 10},
		{metrics.RegionGuard, 0}, {metrics.RegionShared, 512 << 10}, {metrics.RegionOther, 2048 << 10},
		{metrics.RegionStack, 32 << 10}, {metrics.RegionFile, 16 << 10},
	}
	if len(got) != len(want) {
		t.Fatalf("%d regions, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Resident != w.resident {
			t.Errorf("region %d: %s %d, want %s %d", i, got[i].Kind, got[i].Resident, w.kind, w.resident)
		}
	}
	if got[1].Swapped != 64<<10 || got[1].Size != 0x400000 || got[1].Prot != "rw-" {
		t.Errorf("heap: %+v", got[1])
	}
	if got[7].Path != "/var/lib/demo/data file.db" {
		t.Errorf("a path with a space: %q", got[7].Path)
	}
}

func TestClassifyFD(t *testing.T) {
	for target, kind := range map[string]string{
		"/home/me/notes.txt":       metrics.FileRegular,
		"/dev/pts/0":               metrics.FileDevice,
		"pipe:[12345]":             metrics.FilePipe,
		"socket:[999]":             metrics.FileSocket,
		"anon_inode:[eventpoll]":   metrics.FileEvent,
		"anon_inode:inotify":       metrics.FileEvent,
		"/memfd:wayland (deleted)": metrics.FileShared,
		"anon_inode:[io_uring]":    metrics.FileEvent,
		"anon_inode:bpf-map":       metrics.FileOther,
	} {
		if got := classifyFD(3, target); got.Kind != kind {
			t.Errorf("%q: %s, want %s", target, got.Kind, kind)
		}
	}
	if ino, ok := socketInode("socket:[4026531993]"); !ok || ino != 4026531993 {
		t.Errorf("socket inode %d %v", ino, ok)
	}
}

func TestInetSockets(t *testing.T) {
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1538 00000000:0000 0A 00000000:00000000 00:00000000 00000000   999        0 111 1 0000000000000000 100 0 0 10 0
   1: 0F02000A:D2A4 2E1E5B8E:01BB 01 00000000:00000000 02:00000A3A 00000000  1000        0 222 2 0000000000000000 20 4 30 10 -1
   2: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 0 1
`
	tcp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000001000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 333 1
`
	unix := `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 444 /run/user/1000/bus
0000000000000000: 00000003 00000000 00000000 0001 03 555
`
	out := map[uint64]metrics.OpenFile{}
	parseInetSockets(strings.NewReader(tcp), metrics.FileTCP, out)
	parseInetSockets(strings.NewReader(tcp6), metrics.FileTCP, out)
	parseUnixSockets(strings.NewReader(unix), out)
	for ino, want := range map[uint64]metrics.OpenFile{
		111: {Kind: metrics.FileTCP, Local: "127.0.0.1:5432", State: "listen"},
		222: {Kind: metrics.FileTCP, Local: "10.0.2.15:53924", Remote: "142.91.30.46:443", State: "established"},
		333: {Kind: metrics.FileTCP, Local: "[::1]:80", State: "listen"},
		444: {Kind: metrics.FileUnix, Path: "/run/user/1000/bus"},
		555: {Kind: metrics.FileUnix},
	} {
		if got := out[ino]; got != want {
			t.Errorf("inode %d: %+v, want %+v", ino, got, want)
		}
	}
	if _, ok := out[0]; ok {
		t.Error("kept a socket without an inode")
	}
	if got := inetAddr("00000000:0035"); got != "*:53" {
		t.Errorf("unbound: %q", got)
	}
}

func TestProcStatProcessor(t *testing.T) {
	line := "42 (worker) S 1 42 42 0 -1 4194560 100 0 0 0 7 3 0 0 20 0 4 0 100 1000 50 18446744073709551615 1 1 0 0 0 0 0 0 0 0 0 0 17 5 0 0 0 0 0"
	ps, ok := parseProcStat(line)
	if !ok || ps.processor != 5 || ps.utime != 7 {
		t.Errorf("%+v %v", ps, ok)
	}
	short := "42 (worker) S 1 42 42 0 -1 4194560 100 0 0 0 7 3 0 0 20 0 4 0 100 1000 50"
	if ps, ok := parseProcStat(short); !ok || ps.processor != -1 {
		t.Errorf("without the field: %+v %v", ps, ok)
	}
}

func FuzzSmaps(f *testing.F) {
	f.Add(smapsFixture)
	f.Fuzz(func(t *testing.T, s string) {
		regions, _ := parseSmaps(strings.NewReader(s), "/x")
		for _, r := range regions {
			if r.Kind == "" {
				t.Fatalf("region without a kind: %+v", r)
			}
		}
		out := map[uint64]metrics.OpenFile{}
		parseInetSockets(strings.NewReader(s), metrics.FileTCP, out)
		parseUnixSockets(strings.NewReader(s), out)
	})
}
