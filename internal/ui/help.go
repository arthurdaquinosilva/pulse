package ui

import "strings"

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
		{"space", "pause / resume sampling", ""},
		{"+ / -", "slower / faster refresh (replay: speed)", ""},
		{"? h", "toggle this help", ""},
		{"q ctrl+c", "quit", ""},
	}},
	{"Process table", []binding{
		{"↑↓ j k", "move selection", ""},
		{"pgup pgdn", "page up / down", ""},
		{"g G", "first / last row", ""},
		{"enter", "open process details", ""},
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
		{"click", "select row · click again to open", ""},
		{"click tab", "switch view", ""},
	}},
}

func (m Model) viewHelp(w, h int) string {
	inner := cardInner(w)
	colW := inner
	cols := 1
	if inner >= 100 {
		cols = 2
		colW = (inner - 4) / 2
	}

	render := func(g bindingGroup) []string {
		out := []string{sTitle.Render(g.title)}
		for _, b := range g.items {
			if (b.needs == "energy" && !m.info.Caps.ProcEnergy) || (b.needs == "counters" && !m.info.Caps.ProcCounters) {
				continue
			}
			out = append(out, "  "+sKey.Render(fit(b.keys, 12))+sSubtle.Render(b.desc))
		}
		return append(out, "")
	}

	var left, right []string
	for i, g := range helpGroups {
		if cols == 2 && i%2 == 1 {
			right = append(right, render(g)...)
		} else {
			left = append(left, render(g)...)
		}
	}
	var body []string
	if cols == 2 {
		for i := 0; i < max(len(left), len(right)); i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			body = append(body, fit(l, colW)+"    "+r)
		}
	} else {
		body = left
	}
	body = append(body,
		sMuted.Render(strings.Repeat("─", min(inner, 60))),
		sMuted.Render("New to these metrics? Open the ")+sKey.Render("Learn")+sMuted.Render(" view (4) for what every number means."),
	)
	info := sMuted.Render("pulse " + m.version)
	return panel("Keyboard & mouse", info, body, w, h, true)
}
