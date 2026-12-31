package ui

import (
	"strings"

	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

type binding struct {
	keys, desc string
	needs      string // "energy" or "counters": only shown when the OS provides it
}

type bindingGroup struct {
	title string
	items []binding
}

var helpGroups = []bindingGroup{
	{"General", []binding{
		{"1 2 3 4", "Overview · Processes · System · Learn", ""},
		{"5 6 7 8", "Memory · Energy · Disk · Network", ""},
		{"tab ←/→", "next / previous view", ""},
		{"v", "in Overview: top consumers of CPU, memory, disk and network", ""},
		{"v", "in Memory and System: registers and caches of each CPU", ""},
		{"e", "explain what is on screen (opens Learn; esc returns)", ""},
		{"[ ]", "rewind: one sample back / forward (esc: live)", ""},
		{"{ }", "rewind: previous / next event on the timeline", ""},
		{"space", "pause / resume sampling", ""},
		{"+ / -", "slower / faster refresh (replay: speed)", ""},
		{"? h", "toggle this help", ""},
		{"q ctrl+c", "quit", ""},
	}},
	{"Process table", []binding{
		{"↑↓ j k", "select a process and follow it", ""},
		{"pgup pgdn", "page up / down", ""},
		{"g G", "stay at the top / last row", ""},
		{"f", "follow selected / stay at the top", ""},
		{"enter", "open process details", ""},
		{"tab ←/→", "in details: Summary · Threads · Memory map · Open files", ""},
		{"/", "filter by name, command, user, PID", ""},
		{"esc", "clear filter / go back", ""},
		{"t", "toggle tree view (parent → children)", ""},
		{"u", "only my processes / all users", ""},
		{"x / X", "send SIGTERM / SIGKILL (asks first)", ""},
	}},
	{"Sorting", []binding{
		{"c", "CPU", ""},
		{"m", "memory", ""},
		{"w", "power (watts)", "energy"},
		{"i", "IPC", "counters"},
		{"d", "disk I/O", ""},
		{"T", "accumulated CPU time", ""},
		{"p n", "PID · name", ""},
		{"< >", "cycle sort column", ""},
		{"r", "reverse order (pressing a key twice also flips)", ""},
	}},
	{"Mouse", []binding{
		{"wheel", "scroll tables and Learn", ""},
		{"click", "select and follow · click again to open", ""},
		{"click tab", "switch view", ""},
	}},
}

func (m Model) viewHelp(w, h int) string {
	var groups []chrome.Group
	for _, g := range helpGroups {
		cg := chrome.Group{Title: g.title}
		for _, b := range g.items {
			if (b.needs == "energy" && !m.info.Caps.ProcEnergy) || (b.needs == "counters" && !m.info.Caps.ProcCounters) {
				continue // the platform cannot provide it
			}
			cg.Items = append(cg.Items, chrome.Binding{Keys: b.keys, Desc: b.desc})
		}
		groups = append(groups, cg)
	}
	inner := widget.CardInner(w)
	note := []string{
		style.S.Muted.Render(strings.Repeat("─", min(inner, 60))),
		style.S.Muted.Render("New to these metrics? Open the ") + style.S.Key.Render("Learn") +
			style.S.Muted.Render(" view (4) for what every number means."),
	}
	return chrome.Help(style.S.Muted.Render("pulse "+m.version), groups, note, w, h)
}
