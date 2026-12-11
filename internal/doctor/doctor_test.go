package doctor

import (
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

// explaining wraps a fake source with canned explanations.
type explaining struct {
	*metricstest.Fake
	why map[string]string
}

func (e explaining) Explain(topic string) (string, string) {
	return e.why[topic], map[bool]string{true: "do X"}[topic == "power"]
}

func find(t *testing.T, r *Report, area string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.Area == area {
			return c
		}
	}
	t.Fatalf("no %q check in %+v", area, r.Checks)
	return Check{}
}

func TestDoctorExplainsWhatIsMissing(t *testing.T) {
	src := explaining{metricstest.New(), map[string]string{"power": "no counters here", "gpu": "no GPU here"}}
	r, err := Run(src, "vtest", 0)
	if err != nil {
		t.Fatal(err)
	}
	if c := find(t, r, "CPU"); c.Status != OK {
		t.Errorf("CPU: %+v", c)
	}
	if c := find(t, r, "Power"); c.Status != Unavailable || c.Detail != "no counters here" || c.Fix != "do X" {
		t.Errorf("Power should carry the source's explanation: %+v", c)
	}
	if c := find(t, r, "GPU"); c.Status != Unavailable || c.Detail != "no GPU here" {
		t.Errorf("GPU: %+v", c)
	}
	var b strings.Builder
	r.Print(&b)
	for _, want := range []string{"pulse vtest", "✗ Power", "→ do X", "One sample of"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}

func TestDoctorWithEverything(t *testing.T) {
	f := metricstest.NewContainer()
	f.PowerDomains, f.GPUName = []string{"Package", "DRAM"}, "Radeon"
	r, err := Run(f, "vtest", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, area := range []string{"Power", "GPU", "Container limits"} {
		if c := find(t, r, area); c.Status != OK {
			t.Errorf("%s: %+v", area, c)
		}
	}
	if c := find(t, r, "Container limits"); !strings.Contains(c.Detail, "CPUs") {
		t.Errorf("limits detail: %q", c.Detail)
	}
}
