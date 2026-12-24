package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/metrics/metricstest"
)

func TestConsumers(t *testing.T) {
	m := press(newTestModel(t, 160, 48), "v")
	frame := ansi.Strip(m.View())
	for _, want := range []string{"Where the CPU goes", "Where the memory goes", "Where the disk I/O goes", "Where the traffic goes",
		"cores", "others", "hidden without sudo", "proc-294"} { // the last PID with traffic
		if !strings.Contains(frame, want) {
			t.Errorf("lacks %q\n%s", want, frame)
		}
	}
	if m.tableVisible() {
		t.Error("the hidden process table still takes keys")
	}
	if got := press(m, "e", "esc"); !got.consumersVisible() {
		t.Error("esc from Learn does not return to the consumers")
	}
	if got := press(m, "esc"); got.consumersVisible() || !strings.Contains(got.View(), "Top processes") {
		t.Error("esc does not return to the Overview")
	}
	net := ansi.Strip(press(m, "8").View())
	if !strings.Contains(net, "Top consumers") || !strings.Contains(net, "proc-294") || !strings.Contains(net, "Packets") {
		t.Errorf("Network tab lacks its top consumers\n%s", net)
	}
}

// Linux has no traffic per process, and says so rather than showing zeros.
func TestConsumersLinux(t *testing.T) {
	m := newTestModelFrom(t, metricstest.NewLinux(), 160, 48)
	for _, key := range []string{"v", "8"} {
		if frame := ansi.Strip(press(m, key).View()); !strings.Contains(frame, "eBPF") {
			t.Errorf("%s: does not explain the missing traffic\n%s", key, frame)
		}
	}
}
