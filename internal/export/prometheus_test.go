package export

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func snapshot(t *testing.T) (metrics.SystemInfo, *metrics.Snapshot) {
	t.Helper()
	f := metricstest.NewContainer()
	f.PowerDomains, f.GPUName = []string{"Package", "DRAM"}, `GPU "0"`
	f.StepsMHz = []float64{800, 3600}
	f.Sensors, f.ThermalPressure = []metrics.Sensor{{Name: "Package id 0", Group: metrics.GroupCPU, Celsius: 61}}, metrics.PressureNominal
	f.Throttles = true
	now := time.Unix(1_700_000_000, 0)
	s, err := metrics.NewSamplerWithClock(f, func() time.Time { now = now.Add(time.Second); return now })
	if err != nil {
		t.Fatal(err)
	}
	snap, err := s.Sample()
	if err != nil {
		t.Fatal(err)
	}
	return s.Info(), snap
}

// A line of the text format: name{labels} value.
var sampleLine = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*(\{([a-zA-Z_][a-zA-Z0-9_]*="([^"\\\n]|\\["\\n])*",?)*\})? [-+0-9.eEInfNa]+$`)

func TestPrometheusFormat(t *testing.T) {
	info, snap := snapshot(t)
	var b strings.Builder
	if err := WritePrometheus(&b, info, snap, Options{TopProcesses: 5}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	types := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "# TYPE "):
			f := strings.Fields(line)
			if _, dup := types[f[2]]; dup {
				t.Errorf("family %s declared twice", f[2])
			}
			types[f[2]] = f[3]
		case strings.HasPrefix(line, "# HELP "):
		default:
			if !sampleLine.MatchString(line) {
				t.Errorf("malformed sample line: %q", line)
				continue
			}
			name := line[:strings.IndexAny(line, "{ ")]
			typ, ok := types[name]
			if !ok {
				t.Errorf("sample %s before its TYPE line", name)
			}
			if strings.HasSuffix(name, "_total") != (typ == "counter") {
				t.Errorf("%s: counters, and only counters, end in _total (type %s)", name, typ)
			}
		}
	}
	for _, want := range []string{
		`pulse_cpu_utilization_ratio{mode="user"}`,
		`pulse_cpu_core_busy_ratio{cpu="0",cluster="CPU"}`,
		`pulse_memory_bytes{kind="total"} 17179869184`,
		`pulse_power_domain_watts{domain="DRAM",part="false"}`,
		`pulse_gpu_busy_ratio{gpu="GPU \"0\""} 0.4`,
		`pulse_cgroup_memory_limit_bytes 2147483648`,
		`pulse_cgroup_cpu_limit_cores 1.5`,
		`pulse_process_cpu_ratio{pid="`,
		`pulse_network_bytes_total{direction="receive"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %s", want)
		}
	}
	if n := strings.Count(out, "pulse_process_cpu_ratio{"); n != 5 {
		t.Errorf("%d process series, want the top 5", n)
	}
}

func TestPrometheusNoProcessesByDefault(t *testing.T) {
	info, snap := snapshot(t)
	var b strings.Builder
	if err := WritePrometheus(&b, info, snap, Options{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "pulse_process_") {
		t.Fatal("per-process series must be opt-in")
	}
}

func TestEscape(t *testing.T) {
	if got := escape("a\\b\"c\nd"); got != `a\\b\"c\nd` {
		t.Fatalf("escape: %s", got)
	}
}

// docs/metrics.md is the reference for dashboards and alerts: it must list
// every metric family pulse can export, and no family that is gone.
func TestMetricsDocumented(t *testing.T) {
	info, snap := snapshot(t)
	var b strings.Builder
	if err := WritePrometheus(&b, info, snap, Options{TopProcesses: 3}); err != nil {
		t.Fatal(err)
	}
	families := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^# TYPE (\S+) `).FindAllStringSubmatch(b.String(), -1) {
		families[m[1]] = true
	}
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "metrics.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `(pulse_[a-z_]+)`").FindAllStringSubmatch(string(doc), -1) {
		documented[m[1]] = true
	}
	for f := range families {
		if !documented[f] {
			t.Errorf("docs/metrics.md does not document %s", f)
		}
	}
	// Families only some machines produce, absent from the test fixture.
	optional := map[string]bool{"pulse_memory_available_ratio": true, "pulse_cpu_cluster_busy_ratio": true}
	for f := range documented {
		if !families[f] && !optional[f] {
			t.Errorf("docs/metrics.md documents %s, which pulse no longer exports", f)
		}
	}
}
