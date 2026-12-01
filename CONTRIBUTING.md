# Contributing to bryter

Thanks for taking an interest. bryter is small on purpose: one Go binary that
starts your dev servers, shows their output and runs a query. Changes that keep
it that way are easy to accept — this file says what "that way" means, and what
to run before you open a pull request.

## What bryter is (and isn't)

These are the constraints behind most review comments, so they are worth
reading first:

- **One static binary.** Go only, no cgo, no JavaScript/TypeScript/Python, and
  nothing the user has to install to run bryter itself. The database drivers
  are pure Go for the same reason.
- **Three platforms, equally.** Linux, macOS and Windows. OS differences live
  behind the helpers in `proc_unix.go` / `proc_windows.go` (shell, process
  groups, kill, detaching) and `proc_linux.go` / `proc_bsd.go` /
  `proc_windows.go` (port-owner lookup) — no `runtime.GOOS` checks in shared
  code.
- **Every action is also a subcommand.** If you add something to the TUI, add
  the `bryter <verb>` form too, with `--json` where output is structured.
  Scripts and coding agents drive bryter through the CLI.
- **Processes outlive bryter.** `up` hands each entry to a detached
  `supervise`; quitting the TUI stops nothing. A stop is a file the supervisor
  polls, never a signal sent to it.
- **No secrets anywhere near the repo.** A database password is read from the
  environment variable named by `password_env` and is never written to the
  config, the state files or the log.
- **Few dependencies.** Bubble Tea v2, Lip Gloss v2, a TOML parser and the
  three SQL drivers. Adding another is a conversation — open an issue first.

## Getting set up

You need Go 1.26 or newer. Nothing else.

```sh
git clone https://github.com/IflowAS/bryter && cd bryter
go build -o ~/.local/bin/bryter .
go test ./...
```

### Running it without a real dev environment

You do not need .NET, Node or ngrok to work on bryter. Point `BRYTER_CONFIG` at
a scratch config whose entries are bryter's own static server and a couple of
shell one-liners — enough to see every process status on screen:

```toml
# /tmp/bryter-dev.toml
[[servers]]
name = "static"
cmd  = "bryter serve . 8989"
port = 8989

[[servers]]
name = "slow"
cmd  = "sh -c 'while true; do echo tick $(date +%T); sleep 1; done'"

[[servers]]
name = "broken"
cmd  = "sh -c 'echo could not bind; exit 1'"
```

```sh
BRYTER_CONFIG=/tmp/bryter-dev.toml ./bryter
```

(On Windows the two `sh -c` entries need `cmd` equivalents — or drop them and
keep `static`, which is bryter's own server and runs everywhere.)

Its state and logs go to `~/.cache/bryter` (`~/Library/Caches/bryter` on macOS,
`%LocalAppData%\bryter` on Windows) — delete that folder to start clean. To
see the `external` status, start something else on port 8989 from another
terminal; to see a project config, drop a `bryter.toml` in a folder and run
bryter from inside it.

## Before you open a pull request

CI (`.github/workflows/ci.yml`) runs all of this on every pull request, but it
is faster to find out before the push:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...

# all three platforms still compile
for t in linux/amd64 darwin/arm64 windows/amd64; do
  GOOS=${t%/*} GOARCH=${t#*/} go build -o /dev/null . || break
done
```

The cross-compile is not optional: most of what breaks in this codebase breaks
on the platform you are not using. CI compiles all four release targets for the
same reason, but it only compiles them — if your change touches process
handling, say so in the pull request and, if you can, run it on a second
platform.

## Conventions

- **Tests.** Table-driven, in-process, no network and no real database —
  `db_test.go` (drivers, DSNs, TLS matrix), `group_test.go` (ordering,
  headings, name validation), `hide_test.go`, `skill_test.go` are the pattern
  to copy. Config parsing, name resolution and anything with a matrix of
  options should come with one.
- **Comments say why.** The what is in the code. The sharp edges — Lip Gloss
  counting borders inside `Width`, stops being files rather than signals,
  Windows console control events — are commented where they bite.
- **Lip Gloss v2 widths.** `panel()` asks for `w+2`/`h+2` to get a `w`×`h`
  content area. Get it wrong and a line of exactly `w` wraps, the view grows
  past the terminal height and the status bar is pushed off screen. Check any
  layout change at 80 columns and at 24 rows.
- **A new key** goes in `ui.go`'s hint lists (the status bar is the only place
  keys are documented in the app) *and* in the key table in the README.
- **A new subcommand** goes in `cli.go`'s dispatch and in `cliUsage` — the
  usage text is what `bryter skill` embeds and what the README's command list
  mirrors — plus `completion.go` if it takes names or flags.
- **A new config field** goes in `config.go`, in the commented `defaultConfig`
  that first-run users get, and in the README.
- **Keep the generated things generated.** `completion.go` and `skill.md` never
  name your servers; they ask the binary (`bryter list --names`) so they cannot
  go stale.
- Update the README in the same pull request as the change it describes.

## Commits and pull requests

- Present tense, imperative subject: *"Take over external processes on
  Windows"*, not *"fixed stuff"*. Why in the body, not just what.
- One topic per pull request. A refactor and a fix in one branch is two
  reviews.
- Release notes are generated from merged pull request titles, so write the
  title as the changelog line you would want to read.
- Say in the description which platforms you actually ran it on.

## Reporting bugs

Open an issue with:

- the bryter version (the release you downloaded, or `git rev-parse --short HEAD`),
- OS and terminal (on Windows: Windows Terminal or the legacy console? WSL?),
- the relevant part of your config, with hosts and anything secret removed,
- what you expected and what happened,
- the entry's log if a process is involved — `bryter logs <name>`, or the
  `.log` file in the cache folder.

A `bryter status --json` dump is often enough to explain the rest.

## Security

Please do not open a public issue for a security problem. Use GitHub's
**Security → Report a vulnerability** on this repository, which opens a private
advisory.

## License

By contributing you agree that your work is licensed under the
[MIT License](LICENSE) that covers the project.
