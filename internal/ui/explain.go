package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/pulse/internal/insight"
)

// insightTopics maps each insight's topic to the Learn topic that explains
// it, per platform where they differ.
var insightTopics = map[insight.Topic][2]string{ // {default, linux}
	insight.TopicMemoryPressure: {"Memory pressure", "Memory pressure: PSI (Pressure Stall Information)"},
	insight.TopicSwap:           {"Page faults, page-ins, page-outs and swap"},
	insight.TopicCPU:            {"CPU utilisation: user, system, nice, idle"},
	insight.TopicClusters:       {"Heterogeneous cores and clusters"},
	insight.TopicClocks:         {"Clock speed: DVFS and performance states"},
	insight.TopicThermal:        {"Heat: temperatures, fans and thermal pressure"},
	insight.TopicDisk:           {"Disk space"},
	insight.TopicLimits:         {"Containers and cgroups"},
	insight.TopicLoad:           {"Load average is not CPU percentage"},
	insight.TopicGPU:            {"GPU utilisation"},
}

func topicTitle(t insight.Topic, goos string) string { return pick(insightTopics[t], goos) }

// tabTopic is what e explains on each tab when nothing more specific is in
// view.
var tabTopic = map[tab][2]string{ // {default, linux}
	tabProcesses: {"Per-process CPU% and CPU time"},
	tabSystem:    {"Heterogeneous cores and clusters"},
	tabMemory:    {"Memory categories: App, Wired, Compressed, Cached, Free", "Memory categories: Apps, Kernel, zswap, Cache, Free"},
	tabEnergy:    {"Measured power: SMC, IOReport and RAPL"},
	tabDisk:      {"Disk I/O: throughput, IOPS and latency"},
	tabNetwork:   {"Network counters"},
}

func pick(v [2]string, goos string) string {
	if goos == "linux" && v[1] != "" {
		return v[1]
	}
	return v[0]
}

// explainTitle is the Learn topic for whatever is in front of the user:
// the open process, the most important insight on the Overview, or the tab.
func (m *Model) explainTitle() string {
	switch {
	case m.detailPID != 0:
		switch m.detailPage {
		case pageThreads:
			return "Threads, and which cores they run on"
		case pageMemory:
			return "The address space: a process's memory map"
		case pageFiles:
			return "File descriptors: files, sockets and pipes"
		}
		return "Per-process CPU% and CPU time"
	case m.consumersVisible():
		return "Top consumers, and traffic per process"
	case m.perCPUVisible():
		return "Registers and caches"
	case m.tab == tabOverview:
		for _, in := range m.insights {
			if in.Topic != "" {
				return topicTitle(in.Topic, m.info.OS)
			}
		}
		return "What's happening: how pulse reads the signs"
	}
	return pick(tabTopic[m.tab], m.info.OS)
}

// explain opens Learn at the topic for what is on screen; esc returns.
func (m *Model) explain() {
	title := m.explainTitle()
	from := m.tab
	m.switchTab(tabLearn)
	m.learnBack = from
	m.resizeLearn()
	if line := learnLine(m.learnContent(), title); line >= 0 {
		m.learn.SetYOffset(line)
	}
}

// learnContent is the whole rendered Learn page.
func (m *Model) learnContent() string {
	if m.learnWidth == 0 {
		return ""
	}
	return renderLearn(m.learnWidth, m.info.OS)
}

// learnLine finds the line where a topic's title starts. Titles may wrap
// on narrow terminals, so it matches the first words.
func learnLine(content, title string) int {
	if title == "" || content == "" {
		return -1
	}
	key := title
	if len(key) > 24 {
		key = key[:24]
	}
	for i, l := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimLeft(ansi.Strip(l), "● "), key) {
			return i
		}
	}
	return -1
}
