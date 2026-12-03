```
 ██████╗ ██████╗ ██╗   ██╗████████╗███████╗██████╗
 ██╔══██╗██╔══██╗╚██╗ ██╔╝╚══██╔══╝██╔════╝██╔══██╗
 ██████╔╝██████╔╝ ╚████╔╝    ██║   █████╗  ██████╔╝
 ██╔══██╗██╔══██╗  ╚██╔╝     ██║   ██╔══╝  ██╔══██╗
 ██████╔╝██║  ██║   ██║      ██║   ███████╗██║  ██║
 ╚═════╝ ╚═╝  ╚═╝   ╚═╝      ╚═╝   ╚══════╝╚═╝  ╚═╝
      dev servers · ngrok tunnels · SQL — one screen, one binary
```

# bryter

[![release](https://img.shields.io/github/v/release/IflowAS/bryter?style=flat-square&color=A78BFA&label=release)](https://github.com/IflowAS/bryter/releases)
[![ci](https://img.shields.io/github/actions/workflow/status/IflowAS/bryter/ci.yml?branch=main&style=flat-square&label=ci)](https://github.com/IflowAS/bryter/actions/workflows/ci.yml)
[![go](https://img.shields.io/badge/go-1.26%2B-00ADD8?style=flat-square)](https://go.dev)
[![platforms](https://img.shields.io/badge/linux%20%C2%B7%20macOS%20%C2%B7%20windows-supported-6B7280?style=flat-square)](#platforms)
[![license](https://img.shields.io/badge/license-MIT-111827?style=flat-square)](LICENSE)

*Norwegian for "switch" — the thing you flip to turn something on.*

A TUI for your local dev setup: start/stop/restart the dev servers and ngrok
tunnels, watch each process's output live, and run queries against the dev
databases (SQL Server, Postgres, MySQL/MariaDB) — all from one screen. Everything the TUI does is also available as
ordinary commands (`bryter up`, `down`, `status`, `logs`, …) for scripts and
one-off checks.

Built with Go, [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss v2](https://github.com/charmbracelet/lipgloss). Single static binary,
no runtime to install.

## What it looks like

![bryter: starting a server, watching its output, copying a tunnel URL and running a query](https://github.com/user-attachments/assets/325c2722-eb66-4d7c-a88b-783df135d6bd)

The process list on the left, the selected process's output on the right. The
bar along the bottom is the only place the keys are written down, so it changes
with whatever has focus.

```
 bryter · example                                                     5 servers · 1 tunnels running 
╭──────────────────────────────────────╮╭──────────────────────────────────────────────────────────╮
│↑/↓ select · → output                 ││api · running · pid 48213 · up 12m                        │
│SERVERS                               ││Building...                                               │
│▎● api                      :8080  12m││info: Microsoft.Hosting.Lifetime[14]                      │
│ ● admin-api                :8081  12m││      Now listening on: http://localhost:8080             │
│ ○ desktop                       :8000││info: Microsoft.Hosting.Lifetime[0]                       │
│ ● mobile                    :9000  4m││      Application started. Press Ctrl+C to shut down.     │
│ ● admin               :5173  external││info: Microsoft.Hosting.Lifetime[0]                       │
│ ○ static                        :8989││      Hosting environment: Development                    │
│                                      ││info: Example.Api.Middleware.RequestLog[0]                │
│TUNNELS                               ││      GET  /api/health          → 200 in 3ms              │
│ ● ngrok-desktop            :8000  12m││      GET  /api/users?page=1    → 200 in 41ms             │
│   ↳ https://1a2b-3c4d.ngrok-free.app ││      POST /api/orders          → 201 in 88ms             │
│ ○ ngrok-mobile                  :9000││                                                          │
╰──────────────────────────────────────╯╰──────────────────────────────────────────────────────────╯
 PROCESSES   ↑↓ select  → output  s start  x stop  r restart  S/X all  c url  o hide output  tab sq…
```

`tab` swaps the output pane for a query line against the dev database — history
on `↑/↓`, `ctrl+n` to cycle databases, results capped at `max_rows`:

```
 bryter · example                                                     5 servers · 1 tunnels running 
╭──────────────────────────────────────────────────────────────────────────────────────────────────╮
│test (1/2) · sqlserver · az login@192.0.2.10:1433/AppDev                                          │
│› SELECT TOP 5 Id, Email, Role, CreatedAt FROM Users ORDER BY CreatedAt DESC█                     │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
╭──────────────────────────────────────────────────────────────────────────────────────────────────╮
│5 rows · 38ms                                                                                     │
│Id            Email                  Role    CreatedAt                                            │
│────────────  ─────────────────────  ──────  ───────────────────                                  │
│8f2a1c04-…4b  ada@example.com        admin   2026-11-28 09:14:02                                  │
│1b77d930-…7e  grace@example.com      editor  2026-11-27 16:40:55                                  │
│c40e5a18-…a2  linus@example.com      viewer  2026-11-27 11:02:19                                  │
│93bb0f6d-…11  margaret@example.com   editor  2026-11-26 08:55:41                                  │
│2d6c84fe-…c9  katherine@example.com  viewer  2026-11-25 20:31:07                                  │
│                                                                                                  │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 SQL   enter run  ctrl+n db  ↑↓ history  pgup/pgdn scroll  ctrl+u clear  ctrl+w del word  esc back …
```

On a terminal narrower than 96 columns the two panes take turns instead of
sharing the screen, and `o` hides the output pane entirely.

## Platforms

| OS | Status |
|---|---|
| Linux | supported |
| macOS (Apple Silicon and Intel) | supported |
| Windows 10/11 | supported (beta — please report issues). Use [Windows Terminal](https://aka.ms/terminal); the legacy console does not render the status glyphs. WSL2 also works, see [WSL](#wsl). |

## Prerequisites

Only the tools that your own dev servers need. The sample config, for example,
runs .NET APIs (`dotnet run`) and Node frontends (`npm run dev`), so it wants
the .NET SDK and Node.js — swap those entries for whatever you actually run.

- **ngrok** — optional, only for the tunnel entries. Run
  `ngrok config add-authtoken <token>` once after installing.

A folder of static files is served by bryter itself, so no PHP or Python is
needed for that.
For the `c` (copy URL) key, macOS and Windows use their built-in clipboard
tools; Linux needs `wl-clipboard` (Wayland) or `xclip` (X11).

## Install

### From a release

Download the binary for your OS from the Releases page and put it on your PATH:

```sh
# Linux
install -m 755 bryter-linux-amd64 ~/.local/bin/bryter

# macOS
install -m 755 bryter-darwin-arm64 /usr/local/bin/bryter   # Intel: -amd64
```

On **Windows**, create a folder such as `%LOCALAPPDATA%\Programs\bryter`, put
`bryter-windows-amd64.exe` there as `bryter.exe`, and add that folder to
your user PATH (Settings → System → About → Advanced system settings →
Environment Variables). Open a new terminal afterwards.

`~/.local/bin` is on the PATH by default on Fedora and most Linux distros. On
macOS use `/usr/local/bin` or `/opt/homebrew/bin` instead, or add
`export PATH="$HOME/.local/bin:$PATH"` to your shell profile.

**macOS Gatekeeper:** binaries downloaded through a browser are quarantined and
the first run is blocked with "cannot be opened". Clear it once with:

```sh
xattr -d com.apple.quarantine /usr/local/bin/bryter
```

Downloading with `curl` instead of the browser avoids the flag entirely.

### From source

Needs Go 1.26 or newer.

```sh
git clone <repo-url> && cd bryter
go build -o ~/.local/bin/bryter .
```

Cross-compile for a teammate with `GOOS=darwin GOARCH=arm64 go build -o bryter-darwin-arm64 .`.

## Setup

**1. DB login.** Pick one of two ways with `auth` on a `[[databases]]` entry in
the config (see step 2 for where it lives). `azcli` is SQL Server only; Postgres
and MySQL always use `auth = "sql"`:

- `auth = "azcli"` (the default): you connect as yourself through the
  [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli). Run
  `az login` once; no password is needed and `user`/`password_env` are ignored.
  If you are in several tenants, pick the right one with `az account set`.
  Your account must exist as a user in the database. If the SQL screen says
  "not a user in <database>", ask a DB admin to run
  `CREATE USER [you@example.com] FROM EXTERNAL PROVIDER` plus a role.
- `auth = "sql"`: the shared SQL login in `user`, with the
  password read from the environment variable named in `password_env`
  (`BRYTER_DB_PASSWORD` unless you change it — give each database its own
  variable). The password is never stored in the config. Set it as follows:

Linux and macOS: put it in your shell profile (`~/.bashrc`, `~/.zshrc`, or
`~/.config/fish/config.fish` with `set -gx`):

```sh
export BRYTER_DB_PASSWORD='...'
```

Windows: set it once as a user environment variable. Either run this in
PowerShell or cmd and then open a new terminal:

```
setx BRYTER_DB_PASSWORD "..."
```

or add it under Settings → System → About → Advanced system settings →
Environment Variables → *User variables*. Either way it is stored in the
registry under your account, not in any file in the repo.

**2. Run `bryter`.** On first start it writes a default config and opens the
TUI. The config lives at:

| OS | Path |
|---|---|
| Linux | `~/.config/bryter/config.toml` |
| macOS | `~/Library/Application Support/bryter/config.toml` |
| Windows | `%AppData%\bryter\config.toml` |

`bryter config` prints the path. Edit it to match where your repos are
checked out (the defaults are placeholders under `~/Projects/example/...`), add or remove entries, set
`autostart = true` on things you always want up, or change the DB connection.
The config is read once at startup, so quit and relaunch after editing. Delete
the file to get the defaults back.

**3. Several checkouts (optional).** A `bryter.toml` in a folder gives that
folder servers of its own. bryter uses the nearest one in the working
directory or a parent of it, so the TUI and every command run inside a checkout
see that checkout's servers. Two checkouts can use the same names side by side,
each on its own ports, and the TUI's header names the folder it belongs to.
`BRYTER_CONFIG` names a config file outright and wins over both.

A project config has the same format as the one above, `[[databases]]`
included, but is never written for you. Its commands run in the folder the file is in unless
they set `dir`, and a relative `dir` starts from there. Its processes and logs
live in `.bryter/` next to it, so add that to the repository's `.gitignore`
or `.git/info/exclude`.

### Several databases

List as many as you like; the first is the one selected at startup. `driver` is
`sqlserver` (the default), `postgres`, `mysql` or `mariadb` — MariaDB speaks the
MySQL protocol, so the two names mean the same driver:

```toml
[[databases]]
name = "test"
host = "192.0.2.10"
database = "AppDev"
auth = "azcli"
trust_server_certificate = true

[[databases]]
name = "localhost"
driver = "postgres"
host = "localhost"
database = "app"
user = "postgres"
password_env = "BRYTER_LOCAL_DB_PASSWORD"
```

The driver sets the default `port` (1433, 5432, 3306) and decides how `encrypt`
and `trust_server_certificate` are sent on, so one pair of settings covers all
three:

| Config | SQL Server | Postgres | MySQL/MariaDB |
|---|---|---|---|
| *(unset)* | `encrypt=true` | `sslmode=prefer` | `tls=preferred` |
| `encrypt = false` | `encrypt=false` | `sslmode=disable` | `tls=false` |
| `encrypt = true` | `encrypt=true` | `sslmode=verify-full` | `tls=true` |
| `encrypt = true`, `trust_server_certificate = true` | certificate not checked | `sslmode=require` | `tls=skip-verify` |

Left unset, SQL Server encrypts as it always has, while Postgres and MySQL take
whatever the server offers — which is what a local server without TLS needs.
Leave `password_env` out entirely for a local login that takes no password
(Postgres `trust`/`peer`); on SQL Server it still defaults to
`BRYTER_DB_PASSWORD`.

`name` is what the SQL screen shows and what `query --db <name>` takes; it
defaults to the `database` value. In the TUI, `ctrl+n` cycles through them —
the header above the query line says which one is selected (`local (2/2)`), and
the results on screen are cleared on the way so they are never mistaken for the
new one's. `max_rows`, `auth` and the rest are per database.

A single `[db]` table still works and becomes the first database, so existing
configs need no change.

## Keys

Process screen:

| Key | Action |
|---|---|
| `↑/↓` `j/k` | move selection (list) / scroll output (log pane) |
| `→` `enter` | focus the output pane |
| `←` `esc` | back to the list |
| `s` `x` `r` | start / stop / restart the selected process |
| `S` `X` | start all servers (one of each [twin pair](#twins-servers-that-share-a-port)) / stop everything |
| `f` | toggle follow (auto-scroll); `g`/`G` jump top/bottom |
| `c` | copy the ngrok public URL to the clipboard |
| `o` | hide / show the output pane — the list then has the whole screen (`hide_output = true` in the config starts that way) |
| `ctrl+l` | clear the output buffer |
| `tab` | SQL screen |
| `q` | quit — processes keep running |
| `Q` | stop every running process, then quit |

The bar along the bottom always lists the keys that work where you are: it
changes between the process list, the output pane and the SQL screen, and the
last action's result appears in it for a few seconds.

SQL screen:

| Key | Action |
|---|---|
| `enter` | run the query |
| `↑/↓` | query history |
| `pgup/pgdn` | scroll results |
| `ctrl+u` / `ctrl+w` | clear line / delete word |
| `ctrl+n` | next database (only when more than one is configured) |
| `esc` `tab` | back to processes |

## Process statuses

| Status | Meaning |
|---|---|
| `○` stopped | not running |
| `●` running (green) | started by bryter; output is captured in the log pane |
| `●` external (blue) | something else is listening on the server's `port` — e.g. you started it from another terminal or your IDE. Output is **not** captured. Press `r` (or run `bryter restart <name>`) to take it over: bryter terminates the process holding the port and starts the command itself. |
| `●` failed (red) | the process exited with an error; the log pane shows why |

Detection uses the `port` field on each server entry and is polled every two
seconds, so a server started or killed elsewhere shows up within a moment.
Tunnels are not probed; their `port` is the forwarding target.

### Twins: servers that share a port

Two servers with the same `port` are twins — the same app run two ways, such
as `api` against dev and `api-beta` against beta. Only one of a pair can run,
and the one that runs never makes the other look `external`.

- Starting a twin by name (`s`, `r`, `bryter up api-beta`) **switches** to
  it: bryter stops the twin that holds the port first, and notes it in the log.
- Starting a group (`S`, `up servers`, `up --all`, autostart) starts one of each
  pair: a running twin is left alone, else the first in the config wins. The
  CLI prints `skipped` for the other.
- Naming a **group** (`up atlas`) counts as naming its entries, so it switches
  too: bringing up a project takes the ports it needs from whatever held them.

### Groups: one config, several projects

Give any server or tunnel a `group` and the list is divided up by it, with the
groups in the order the config introduces them:

```toml
[[servers]]
name  = "orion-api"
group = "orion"
cmd   = "dotnet run --project ~/Projects/Orion/Orion.Api"
port  = 8080

[[servers]]
name  = "atlas-api"
group = "atlas"
cmd   = "dotnet run --project ~/Projects/Atlas/Atlas.Api"
port  = 55000

[[tunnels]]
name  = "ngrok-atlas"
group = "atlas"
cmd   = "ngrok http 55000 --host-header=localhost --log stdout"
```

```
ORION
 ● orion-api                    :8080  4m
 ○ orion-desktop                 :8000
 ● ngrok-desktop         tunnel  :8000  4m

ATLAS
 ○ atlas-api                    :55000
 ○ atlas-web                     :9000
```

Entries that name no group collect in one called `other`, so half a config can
be grouped while the rest stays as it was. A config with no groups at all keeps
the original `SERVERS`/`TUNNELS` split, unchanged.

A group name is also a selector, so `bryter up atlas`, `down atlas` and
`status atlas` act on the whole project; `bryter list --groups` prints the
names. Since groups are typed where entry names are, a group may not be called
`all`, `servers` or `tunnels`, or be spelled like one of the entries — the
config says so on startup rather than guessing.

`S` and `up servers` are unchanged: they still mean every server, whichever
group it is in.

## Commands

The TUI is what you get with no arguments. Everything it can do is also a
command, so you can drive the dev setup from a script or another terminal:

```
bryter                      open the TUI
bryter up [name...]         start servers/tunnels (default: the autostart ones)
bryter down [name...]       stop them
bryter restart [name...]    stop and start again
bryter status [name...]     show what is running
bryter list                 show everything in the config
bryter logs <name>          print captured output
bryter url [name]           print the ngrok URL of a tunnel
bryter query <sql>          run a query against the dev DB
bryter databases            list the configured databases
bryter config               print the config file path
bryter completion <shell>   print a completion script (bash|zsh|fish)
bryter skill                print a SKILL.md for an AI agent
bryter serve <dir> <port>   serve a folder of static files on localhost
```

A name can be abbreviated as long as it stays unambiguous — `bryter up desk`
reaches `desktop` — and `servers`, `tunnels`, `all` and any
[group](#groups-one-config-several-projects) select several at once.

```sh
bryter up api desktop --wait   # block until both ports answer
bryter restart desk            # unambiguous abbreviation
bryter up servers              # every server, no tunnels
bryter up atlas                # one project, servers and tunnels
bryter logs api -f             # follow, like tail -f
bryter url ngrok-mobile | pbcopy
bryter query "SELECT TOP 10 * FROM Users" --csv > users.csv
bryter query --db local "SELECT @@VERSION"  # against a named database
bryter down --all
```

Useful flags: `--all`, `--wait` (up/restart, waits for the port),
`--timeout <secs>` (grace period before a stop turns forceful), `--json`
(status/list/query), `--names`/`--groups` (list), `-n`/`-f` (logs), `--csv`,
`--db` and `--max-rows` (query). `--db` takes an abbreviation too, and without it a query runs against
the first database in the config.

`bryter status <name>` exits non-zero when that entry is not running, so it
works directly in a shell conditional:

```sh
bryter status api >/dev/null || bryter up api --wait
```

`serve` is what the sample config's `static` entry uses. It logs each request
and disables caching so edits show up on reload.

### Processes outlive the command that started them

`up` hands each entry to a small detached supervisor, so a server started from
the CLI keeps running after the command returns, and one started in the TUI
keeps running after you quit it. Both views read the same state, so you can
start something in one terminal and watch its log in another, or open the TUI
and find everything you started earlier already listed.

Nothing stops implicitly: use `bryter down --all`, or `X` in the TUI.

```
 bryter (TUI)  ─┐
                ├──→  bryter supervise <name>  ──→  your command, in its own
 bryter up …   ─┘       (detached, one per entry)      process group
                               │
                               ├──  <name>.json   status · pid · uptime · ngrok URL
                               ├──  <name>.log    captured output, trimmed at 4 MB
                               └──  <name>.stop   written by a client, polled by the supervisor
```

Both the TUI and the CLI are only *readers* of those files and askers of that
supervisor, which is why quitting either one leaves everything running.

State and logs live alongside the config, under `~/.cache/bryter` on Linux,
`~/Library/Caches/bryter` on macOS and `%LocalAppData%\bryter` on Windows
— one `.json` and one `.log` per entry. A project config keeps its own in
`.bryter/` beside it. Logs survive restarts and are trimmed once they pass
4 MB.

### Using bryter with an AI agent

Because every action is a subcommand with `--json` output, a coding agent can
drive the dev environment directly. `bryter skill` prints a `SKILL.md` that
tells it how — what to run, and the three things it otherwise gets wrong:
that bare `bryter` opens a TUI and never returns, that processes outlive the
command that started them (so `down --all` stops the user's work, not the
agent's), and that a database password belongs in `password_env` and never in
a file.

```sh
# for every project, on this machine
bryter skill --install

# or just this one, beside its bryter.toml
bryter skill --install --project

# or pipe it anywhere: AGENTS.md, a CLAUDE.md section, another agent's format
bryter skill >> AGENTS.md
```

`--install` writes `.claude/skills/bryter/SKILL.md` (under `$CLAUDE_CONFIG_DIR`
or `~/.claude` without `--project`) and prints the path. The command list in
the skill is the binary's own `--help` text, and the skill reads names from
`bryter list --names` rather than naming your servers, so a generated file
does not go stale as the config grows — re-run it after upgrading bryter.

### Shell completion

Completes subcommands, flags and the process names from your config:

```sh
# bash
eval "$(bryter completion bash)"            # or append to ~/.bashrc

# zsh
bryter completion zsh > "${fpath[1]}/_bryter"

# fish
bryter completion fish > ~/.config/fish/completions/bryter.fish
```

## WSL

If you prefer WSL over the native Windows binary, the Linux binary works inside
WSL2 with two conditions:

- Run the dev servers from inside WSL too (dotnet, node, ngrok installed in the
  distro, repos on the WSL filesystem rather than `/mnt/c` — the latter works
  but is very slow for dotnet and npm). Windows browsers reach them on
  `localhost` as usual.
- Servers started on the Windows side (e.g. from Visual Studio) are not visible
  to bryter, because default WSL2 networking does not expose Windows ports
  to WSL on `localhost`.

## Notes

- Processes run through `sh -c` (Linux/macOS) or `cmd /C` (Windows) in their
  own process group, so stopping a `dotnet run` or `npm run dev` also kills
  whatever it spawned. Stop sends SIGTERM, then SIGKILL after 5 s; on Windows
  it sends Ctrl+Break, then `taskkill /T /F`. A leading `~` in any command
  argument is expanded on every platform.
- Taking over an external process is graceful on Linux/macOS (SIGTERM first)
  but always forceful on Windows, since there is no signal for a process
  outside our console.
- ngrok runs with `--log stdout` so it doesn't try to draw its own UI; the
  public URL is parsed out of its log and shown under the tunnel in the list.
  If ngrok is missing or not authenticated the entry shows as failed with the
  reason in the log pane.
- Output is captured to a log file per process, of which the TUI keeps the last
  5000 lines on screen; ANSI colour codes from the tools are stripped so the
  panel stays tidy.
- SQL results are capped at the selected database's `max_rows` (default 500) so
  a `SELECT *` on a big table doesn't lock the UI. `uniqueidentifier` and `uuid`
  columns are shown as GUIDs, and binary columns (`varbinary`, `bytea`, `blob`)
  as hex.
- The drivers are [go-mssqldb](https://github.com/microsoft/go-mssqldb),
  [pgx](https://github.com/jackc/pgx) and
  [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) — all pure Go,
  so the binary stays static and needs no client libraries installed.

## Releasing

Run the `release` workflow and pick which part of the version to bump: from
**Actions → release → Run workflow**, with `ctrl+r` in gh-dash started in this
checkout (`.gh-dash.yml`), or from a shell:

```sh
gh workflow run release.yml -f bump=patch   # or minor, major
```

It bumps the latest `vX.Y.Z` tag (v0.3.1 → v0.3.2, v0.4.0 or v1.0.0), builds
the four binaries from main and publishes them as a GitHub release with notes
generated from the merged PRs. The release creates the tag, so there is nothing
to tag by hand. It refuses when main is already released.

Run on any other branch (`--ref <branch>`) it rehearses: it builds, and releases
nothing. A `v*` tag pushed by hand is still released as it is.

## Contributing

Bug reports, ideas and pull requests are welcome — see
[CONTRIBUTING.md](CONTRIBUTING.md) for how to build it, what to run before
opening a PR, and the handful of conventions that keep bryter a single
dependency-free binary on all three platforms.

## License

[MIT](LICENSE).
