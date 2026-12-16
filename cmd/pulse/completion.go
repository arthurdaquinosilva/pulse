package main

import (
	"fmt"
	"io"
	"strings"
)

const (
	tabWords   = "overview processes system learn memory energy disk network"
	sortWords  = "cpu memory power ipc disk threads time pid name user"
	themeWords = "dark light colorblind mono"
	cardWords  = "bordered filled"
	cmdWords   = "record replay serve doctor config completion version help"
	flagWords  = "-i --json --stream -n --record --tab --sort --tree --theme --cards --config --no-mouse --no-state --rewind --debug --version --help"
)

func runCompletion(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return usageError{fmt.Errorf("usage: pulse completion bash|zsh|fish")}
	}
	var script string
	switch args[0] {
	case "bash":
		script = bashCompletion
	case "zsh":
		script = zshCompletion
	case "fish":
		script = fishCompletion
	default:
		return usageError{fmt.Errorf("no completion for %q: choose bash, zsh or fish", args[0])}
	}
	r := strings.NewReplacer("@TABS@", tabWords, "@SORTS@", sortWords, "@THEMES@", themeWords, "@CARDS@", cardWords,
		"@CMDS@", cmdWords, "@FLAGS@", flagWords)
	_, err := io.WriteString(stdout, r.Replace(script))
	return err
}

// Install: source <(pulse completion bash)   (e.g. in ~/.bashrc)
const bashCompletion = `# bash completion for pulse
_pulse() {
    local cur prev cmd
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    cmd="${COMP_WORDS[1]}"
    case "$prev" in
        --tab|-tab) COMPREPLY=($(compgen -W "@TABS@" -- "$cur")); return ;;
        --sort|-sort) COMPREPLY=($(compgen -W "@SORTS@" -- "$cur")); return ;;
        --theme|-theme) COMPREPLY=($(compgen -W "@THEMES@" -- "$cur")); return ;;
        --cards|-cards) COMPREPLY=($(compgen -W "@CARDS@" -- "$cur")); return ;;
        --record|-record|--config|-config|--debug|-debug) COMPREPLY=($(compgen -f -- "$cur")); return ;;
        -i|-d|-n|--speed|--listen|--top) return ;;
    esac
    case "$cmd" in
        record) COMPREPLY=($(compgen -W "-i -d -n -q --debug" -f -- "$cur")) ;;
        replay) COMPREPLY=($(compgen -W "--speed --theme --cards --config --no-mouse" -f -- "$cur")) ;;
        serve) COMPREPLY=($(compgen -W "--listen -i --top --debug" -- "$cur")) ;;
        config) COMPREPLY=($(compgen -W "--init --config" -- "$cur")) ;;
        completion) COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur")) ;;
        *)
            if [[ $COMP_CWORD -eq 1 && "$cur" != -* ]]; then
                COMPREPLY=($(compgen -W "@CMDS@" -- "$cur"))
            else
                COMPREPLY=($(compgen -W "@FLAGS@" -- "$cur"))
            fi ;;
    esac
}
complete -F _pulse pulse
`

// Install: pulse completion zsh > "${fpath[1]}/_pulse"
const zshCompletion = `#compdef pulse
# zsh completion for pulse

_pulse() {
    local -a commands
    commands=(
        'record:record snapshots to a file, without the UI'
        'replay:play a recording back in the UI'
        'serve:serve metrics for Prometheus over HTTP'
        'doctor:check which metrics work on this machine, and why not'
        'config:show where settings live, or create a config file'
        'completion:print a shell completion script'
        'version:print the version'
    )
    local -a ui_flags
    ui_flags=(
        '-i[refresh interval]:interval (e.g. 1s):'
        '--json[print one snapshot as JSON and exit]'
        '--stream[with --json: one snapshot per interval, as JSON lines]'
        '-n[with --json --stream: number of snapshots]:count:'
        '--record[also record to a file]:file:_files'
        '--tab[view at startup]:view:(@TABS@)'
        '--sort[sort processes by]:column:(@SORTS@)'
        '--tree[start in tree view]'
        '--theme[colour theme]:theme:(@THEMES@)'
        '--cards[card style]:style:(@CARDS@)'
        '--config[settings file]:file:_files'
        '--no-mouse[disable mouse support]'
        '--no-state[neither restore nor save the session]'
        '--rewind[how much of the past to keep]:duration (e.g. 30m, 0 = off):'
        '--debug[write a diagnostic log]:file:_files'
        '--version[print version]'
    )
    if (( CURRENT == 2 )) && [[ $words[2] != -* ]]; then
        _describe 'command' commands
        return
    fi
    case $words[2] in
        record) _arguments '-i[sampling interval]:interval:' '-d[duration]:duration:' '-n[snapshots]:count:' '-q[quiet]' '--debug[diagnostic log]:file:_files' '*:file:_files' ;;
        replay) _arguments '--speed[playback speed]:speed:' '--theme[colour theme]:theme:(@THEMES@)' '--cards[card style]:style:(@CARDS@)' '--no-mouse[disable mouse]' '*:recording:_files' ;;
        serve) _arguments '--listen[address]:address:' '-i[sampling interval]:interval:' '--top[busiest processes to export]:count:' '--debug[diagnostic log]:file:_files' ;;
        config) _arguments '--init[create the settings file]' '--config[settings file]:file:_files' ;;
        completion) _values 'shell' bash zsh fish ;;
        *) _arguments $ui_flags ;;
    esac
}

_pulse "$@"
`

// Install: pulse completion fish > ~/.config/fish/completions/pulse.fish
const fishCompletion = `# fish completion for pulse
set -l cmds record replay serve doctor config completion version
complete -c pulse -f
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a record -d 'record snapshots to a file'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a replay -d 'play a recording back'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a serve -d 'serve metrics for Prometheus'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a doctor -d 'check which metrics work here'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a config -d 'show or create settings'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a completion -d 'print a completion script'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -a version -d 'print the version'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -o i -r -d 'refresh interval'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l json -d 'print a snapshot as JSON'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l stream -d 'with --json: JSON lines'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l record -r -F -d 'also record to a file'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l tab -x -a '@TABS@' -d 'view at startup'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l sort -x -a '@SORTS@' -d 'sort processes by'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l tree -d 'start in tree view'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l theme -x -a '@THEMES@' -d 'colour theme'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l cards -x -a '@CARDS@' -d 'card style'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l config -r -F -d 'settings file'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l no-mouse -d 'disable mouse support'
complete -c pulse -n "not __fish_seen_subcommand_from $cmds" -l no-state -d 'do not remember the session'
complete -c pulse -n "__fish_seen_subcommand_from replay; or not __fish_seen_subcommand_from $cmds" -l rewind -x -d 'how much of the past to keep'
complete -c pulse -n "__fish_seen_subcommand_from record serve; or not __fish_seen_subcommand_from $cmds" -l debug -r -F -d 'write a diagnostic log'
complete -c pulse -n "__fish_seen_subcommand_from record replay" -F
complete -c pulse -n "__fish_seen_subcommand_from replay" -l speed -x -d 'playback speed'
complete -c pulse -n "__fish_seen_subcommand_from serve" -l listen -x -d 'address'
complete -c pulse -n "__fish_seen_subcommand_from serve" -l top -x -d 'busiest processes to export'
complete -c pulse -n "__fish_seen_subcommand_from config" -l init -d 'create the settings file'
complete -c pulse -n "__fish_seen_subcommand_from completion" -a 'bash zsh fish'
`
