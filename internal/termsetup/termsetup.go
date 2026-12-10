// Package termsetup must be imported (blank) by main. It stops the terminal
// background-colour probe that Bubble Tea v1 performs in its own init().
//
// That probe writes an OSC 11 query and blocks for up to termenv.OSCTimeout
// (5 s) waiting for the reply. Terminals that never answer (serial consoles,
// some tmux/screen setups, minimal SSH clients) would stall pulse's startup.
// pulse uses a fixed dark palette, so the answer is never needed.
//
// Why this runs early enough: since Go 1.21 the spec fixes package
// initialisation order — packages sorted by import path, each initialised
// once its imports are. This package depends only on Lip Gloss and its path
// (github.com/arthurdaquinosilva/...) sorts before github.com/charmbracelet/
// bubbletea, so this init() always runs first.
package termsetup

import "github.com/charmbracelet/lipgloss"

func init() {
	lipgloss.SetHasDarkBackground(true)
}
