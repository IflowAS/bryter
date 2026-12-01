package main

import (
	"fmt"
	"os"
)

// Completion scripts call back into "bryter list --names" (and --groups,
// and "databases --names") for the names, so adding a server, a group or a
// database to the config never means regenerating them.

func cmdCompletion(f cliFlags) int {
	shell := ""
	if len(f.args) > 0 {
		shell = f.args[0]
	}
	switch shell {
	case "bash":
		fmt.Print(bashCompletion)
	case "zsh":
		fmt.Print(zshCompletion)
	case "fish":
		fmt.Print(fishCompletion)
	default:
		fmt.Fprintln(os.Stderr, "usage: bryter completion <bash|zsh|fish>")
		fmt.Fprintln(os.Stderr, "\n  bash:  eval \"$(bryter completion bash)\"")
		fmt.Fprintln(os.Stderr, "  zsh:   bryter completion zsh > \"${fpath[1]}/_bryter\"")
		fmt.Fprintln(os.Stderr, "  fish:  bryter completion fish > ~/.config/fish/completions/bryter.fish")
		return 2
	}
	return 0
}

const bashCompletion = `# bash completion for bryter
# install with:  eval "$(bryter completion bash)"
_bryter() {
    local cur prev cmds
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    cmds="up down restart status list logs url query databases config completion skill serve help"

    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=( $(compgen -W "$cmds" -- "$cur") )
        return
    fi

    case "${COMP_WORDS[1]}" in
        up|down|restart|status|logs|url)
            COMPREPLY=( $(compgen -W "$(bryter list --names 2>/dev/null) $(bryter list --groups 2>/dev/null) all servers tunnels --all --wait --timeout --json" -- "$cur") )
            ;;
        completion)
            COMPREPLY=( $(compgen -W "bash zsh fish" -- "$cur") )
            ;;
        query)
            if [ "$prev" = "--db" ]; then
                COMPREPLY=( $(compgen -W "$(bryter databases --names 2>/dev/null)" -- "$cur") )
            else
                COMPREPLY=( $(compgen -W "--csv --json --max-rows --db" -- "$cur") )
            fi
            ;;
        databases)
            COMPREPLY=( $(compgen -W "--names --json" -- "$cur") )
            ;;
        list)
            COMPREPLY=( $(compgen -W "--names --groups --json" -- "$cur") )
            ;;
        config)
            COMPREPLY=( $(compgen -W "--edit" -- "$cur") )
            ;;
        skill)
            COMPREPLY=( $(compgen -W "--install --project" -- "$cur") )
            ;;
    esac
}
complete -F _bryter bryter
`

const zshCompletion = `#compdef bryter
# zsh completion for bryter
# install with:  bryter completion zsh > "${fpath[1]}/_bryter"
_bryter() {
    local -a cmds names
    local state
    cmds=(
        'up:start servers and tunnels'
        'down:stop them'
        'restart:stop and start again'
        'status:show what is running'
        'list:show everything in the config'
        'logs:print captured output'
        'url:print a tunnel URL'
        'query:run a query against the dev DB'
        'databases:list the configured databases'
        'config:print the config file path'
        'completion:print a completion script'
        'skill:print a SKILL.md for an AI agent'
        'serve:serve a folder of static files'
    )
    if (( CURRENT == 2 )); then
        _describe 'command' cmds
        return
    fi
    case "$words[2]" in
        up|down|restart|status|logs|url)
            names=(${(f)"$(bryter list --names 2>/dev/null)"} ${(f)"$(bryter list --groups 2>/dev/null)"} all servers tunnels)
            _describe 'name' names
            _arguments '--all[act on everything]' '--wait[wait for the port]' '--timeout[grace period]:seconds:' '--json[machine-readable]'
            ;;
        completion)
            _values 'shell' bash zsh fish
            ;;
        query)
            _arguments '--csv[comma-separated]' '--json[machine-readable]' '--max-rows[row cap]:rows:' \
                '--db[which database]:database:->dbs'
            if [[ "$state" == dbs ]]; then
                names=(${(f)"$(bryter databases --names 2>/dev/null)"})
                _describe 'database' names
            fi
            ;;
        databases)
            _arguments '--names[just the names]' '--json[machine-readable]'
            ;;
        list)
            _arguments '--names[just the names]' '--groups[just the group names]' '--json[machine-readable]'
            ;;
        config)
            _arguments '--edit[open in $EDITOR]'
            ;;
        skill)
            _arguments '--install[write SKILL.md]' '--project[beside the project config]'
            ;;
    esac
}
_bryter "$@"
`

const fishCompletion = `# fish completion for bryter
# install with:  bryter completion fish > ~/.config/fish/completions/bryter.fish
complete -c bryter -f

complete -c bryter -n __fish_use_subcommand -a up      -d 'Start servers and tunnels'
complete -c bryter -n __fish_use_subcommand -a down    -d 'Stop them'
complete -c bryter -n __fish_use_subcommand -a restart -d 'Stop and start again'
complete -c bryter -n __fish_use_subcommand -a status  -d 'Show what is running'
complete -c bryter -n __fish_use_subcommand -a list    -d 'Show everything in the config'
complete -c bryter -n __fish_use_subcommand -a logs    -d 'Print captured output'
complete -c bryter -n __fish_use_subcommand -a url     -d 'Print a tunnel URL'
complete -c bryter -n __fish_use_subcommand -a query   -d 'Run a query against the dev DB'
complete -c bryter -n __fish_use_subcommand -a databases -d 'List the configured databases'
complete -c bryter -n __fish_use_subcommand -a config  -d 'Print the config file path'
complete -c bryter -n __fish_use_subcommand -a completion -d 'Print a completion script'
complete -c bryter -n __fish_use_subcommand -a skill   -d 'Print a SKILL.md for an AI agent'
complete -c bryter -n __fish_use_subcommand -a serve   -d 'Serve a folder of static files'

set -l with_names up down restart status logs url
complete -c bryter -n "__fish_seen_subcommand_from $with_names" -a '(bryter list --names 2>/dev/null)'
complete -c bryter -n "__fish_seen_subcommand_from $with_names" -a '(bryter list --groups 2>/dev/null)'
complete -c bryter -n "__fish_seen_subcommand_from $with_names" -a 'all servers tunnels'
complete -c bryter -n "__fish_seen_subcommand_from up restart" -l wait -d 'Wait for the port'
complete -c bryter -n "__fish_seen_subcommand_from $with_names" -l all -d 'Act on everything'
complete -c bryter -n "__fish_seen_subcommand_from down restart" -l timeout -r -d 'Grace period in seconds'
complete -c bryter -n "__fish_seen_subcommand_from list" -l groups -d 'Just the group names'
complete -c bryter -n "__fish_seen_subcommand_from status list query" -l json -d 'Machine-readable output'
complete -c bryter -n "__fish_seen_subcommand_from query" -l csv -d 'Comma-separated output'
complete -c bryter -n "__fish_seen_subcommand_from query" -l db -r -a '(bryter databases --names 2>/dev/null)' -d 'Which database'
complete -c bryter -n "__fish_seen_subcommand_from databases" -l names -d 'Just the names'
complete -c bryter -n "__fish_seen_subcommand_from config" -l edit -d 'Open in $EDITOR'
complete -c bryter -n "__fish_seen_subcommand_from completion" -a 'bash zsh fish'
complete -c bryter -n "__fish_seen_subcommand_from skill" -l install -d 'Write SKILL.md'
complete -c bryter -n "__fish_seen_subcommand_from skill" -l project -d 'Beside the project config'
`
