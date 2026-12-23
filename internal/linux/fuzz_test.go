package linux

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// Fuzz targets for every parser that reads kernel text. procfs is not
// adversarial in practice, but process names are: anyone can name a process
// "a) (b" or fill it with control bytes, and a monitor must never panic or
// allocate without bound because of what another user's process is called.
//
// Run one for a while with, e.g.:
//
//	go test ./internal/linux -run '^$' -fuzz FuzzParseProcStat -fuzztime 1m
//
// Plain `go test` runs each target once over its seed corpus.

func FuzzParseProcStat(f *testing.F) {
	f.Add("4242 (my (odd) app) S 1 4242 4242 0 -1 4194560 1500 0 7 0 250 50 0 0 20 0 9 0 12345 104857600 2560 18446744073709551615")
	f.Add("1 (systemd) S 0 1 1 0 -1 4194560 0 0 0 0 0 0 0 0 20 0 1 0 1 0 0")
	f.Add("2 () R")
	f.Add("3 ()) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) ) )")
	f.Add("(")
	f.Add(")")
	f.Fuzz(func(t *testing.T, s string) {
		ps, ok := parseProcStat(s)
		if !ok {
			return
		}
		if !strings.Contains(s, "("+ps.comm+")") {
			t.Fatalf("comm %q is not the text between the parentheses of %q", ps.comm, s)
		}
	})
}

// FuzzProcStatName builds a well-formed stat line around an arbitrary
// command name and checks the name and the fields after it survive.
func FuzzProcStatName(f *testing.F) {
	for _, s := range []string{"bash", "my (odd) app", ") S 1", "a)(b", "", " ", "\x00\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, comm string) {
		line := "77 (" + comm + ") S 1 77 77 0 -1 64 10 0 2 0 30 4 0 0 20 0 3 0 999 4096 8"
		ps, ok := parseProcStat(line)
		if !ok {
			t.Fatalf("well-formed line did not parse: %q", line)
		}
		if ps.comm != comm || ps.state != 'S' || ps.ppid != 1 || ps.threads != 3 || ps.starttime != 999 {
			t.Fatalf("comm %q parsed as %+v", comm, ps)
		}
	})
}

func FuzzParseStat(f *testing.F) {
	f.Add("cpu  1 2 3 4 5 6 7 8 0 0\ncpu0 1 2 3 4 5 6 7 8 0 0\nbtime 1700000000\n")
	f.Add("cpu3 1 1 1 1\n")
	f.Add("cpu99999999999 1 2 3\n")
	f.Add("cpu0\n")
	f.Fuzz(func(t *testing.T, s string) {
		ticks, _ := parseStat(strings.NewReader(s))
		if len(ticks) > maxCPUs {
			t.Fatalf("%d CPUs from %d bytes of input", len(ticks), len(s))
		}
	})
}

func FuzzParseCPUList(f *testing.F) {
	for _, s := range []string{"0-3,8,10-11", "0", "", "5-2", "0-4294967295", "-1", "1-", ",,,"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		cpus := parseCPUList(s)
		if len(cpus) > maxCPUs {
			t.Fatalf("%d CPUs from %q", len(cpus), s)
		}
		for _, c := range cpus {
			if c < 0 || c >= maxCPUs {
				t.Fatalf("CPU %d out of range from %q", c, s)
			}
		}
	})
}

func FuzzParseMeminfo(f *testing.F) {
	f.Add("MemTotal:       16000000 kB\nMemFree: 1 kB\nHugePages_Total: 0\n")
	f.Add(":\n:::\nX: y z\n")
	f.Fuzz(func(t *testing.T, s string) {
		_ = parseMeminfo(strings.NewReader(s))
		_ = parseKV(strings.NewReader(s))
	})
}

func FuzzParseProcStatus(f *testing.F) {
	f.Add("Name:\tbash\nUid:\t1000\t1001\t1001\t1001\nRssAnon:\t    2048 kB\nVmSwap:\t     512 kB\n")
	f.Add("Uid:\n")
	f.Fuzz(func(t *testing.T, s string) { _ = parseProcStatus(s) })
}

func FuzzParseNetDev(f *testing.F) {
	f.Add("Inter-|   Receive\n face |bytes\n  eth0: 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16\n")
	f.Add("lo:\n:")
	f.Fuzz(func(t *testing.T, s string) {
		for _, ifc := range parseNetDev(strings.NewReader(s)) {
			if strings.ContainsRune(ifc.Name, ':') && !strings.Contains(s, ifc.Name+":") {
				t.Fatalf("interface name %q not in input", ifc.Name)
			}
		}
	})
}

func FuzzParseDiskstats(f *testing.F) {
	f.Add("   8       0 sda 100 0 800 50 200 0 1600 70 0 120 120\n 259 0 nvme0n1 1 2 3 4 5 6 7 8 9 10 11\n")
	f.Add("1 2 sda\n")
	f.Fuzz(func(t *testing.T, s string) { _ = parseDiskstats(strings.NewReader(s)) })
}

func FuzzSmallParsers(f *testing.F) {
	f.Add("some avg10=1.50 avg60=0.20 avg300=0.00 total=1\nfull avg10=0.00")
	f.Add("NAME=\"Ubuntu\"\nVERSION_ID='24.04'\n")
	f.Add("model name\t: Intel(R) Core(TM)\nCPU implementer\t: 0x41\nCPU part\t: 0xd0b\n")
	f.Add(`/dev/sda1 /mnt/my\040disk ext4 rw 0 0`)
	f.Add("32K")
	f.Add("1.2 0.5 0.1 1/100 42")
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = parsePSI(s)
		_, _ = parseOSRelease(s)
		_ = cpuModel(s)
		_ = parseCacheSize(s)
		_ = cpuFlags(s)
		_ = parseLoadavg(s)
		_, _ = parseProcIO(s)
		if u := unescape(s); len(u) > len(s) {
			t.Fatalf("unescape grew %q to %q", s, u)
		}
		args := parseCmdline([]byte(s))
		if len(args) > 0 && !bytes.Contains([]byte(s), []byte(args[0])) {
			t.Fatalf("argv[0] %q not in input", args[0])
		}
		if utf8.ValidString(s) && !utf8.ValidString(unescape(s)) && !strings.Contains(s, `\`) {
			t.Fatalf("unescape broke valid UTF-8 without escapes: %q", s)
		}
	})
}
