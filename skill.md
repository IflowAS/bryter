---
name: bryter
description: Drive a local dev environment through the bryter CLI - start, stop and check dev servers and ngrok tunnels, read their captured logs, get tunnel URLs, and run SQL against the configured dev databases. Use for any task that mentions bryter or bryter.toml, and for any task that needs local dev servers or tunnels started, stopped, restarted or inspected.
---

# bryter

`bryter` runs a local dev environment: dev servers, ngrok tunnels and a SQL
connection to the dev databases, all declared in a `bryter.toml` (per project)
or in the user config. Every action has a subcommand, so you never need the
interactive screen.

## Do not run these

They are interactive or endless, and will hang until you time out.

| Avoid | Use instead |
| --- | --- |
| `bryter` with no subcommand (opens the TUI) | a subcommand, always |
| `bryter logs -f` / `--follow` | `bryter logs <name> -n 200` |
| `bryter config --edit` (opens `$EDITOR`) | `bryter config` for the path |
| `bryter serve <dir> <port>` (serves until killed) | run it in the background, or not at all |
| `bryter supervise <name>` (internal plumbing) | `bryter up <name>` |

## Processes outlive the command that started them

`up` hands each entry to a detached supervisor. Whatever you start keeps
running after your command returns, after your shell exits, and after the TUI
is quit. Nothing ever stops implicitly. So:

- Do not assume a clean slate. Run `bryter status` before starting anything;
  entries may already be up from an earlier session or another terminal.
- Do not assume your own cleanup is expected. `bryter down --all` stops
  everything the user has running, not just what you started. Run it only when
  the user asks for it; otherwise name the entries you started.

## Find out what is there

Read the config rather than guessing at names:

```sh
bryter list                 # every configured entry, as a table
bryter list --names         # one name per line
bryter list --groups        # group names, when the config uses groups
bryter list --json          # name, kind, group, port, autostart, dir, cmd
bryter databases --names    # names for "query --db"
bryter status --json        # name, status, pid, port, uptime, url, error
bryter config               # path of the config file in effect
```

Use the full names from `bryter list --names`. Abbreviations resolve only
while they stay unambiguous, so one that works today breaks when a similar
name is added - never generate one. `servers`, `tunnels`, `all` and any group
name each select several entries at once, and `--all` selects every entry.

## Start, stop, check

```sh
bryter up api --wait        # start, and block until the port accepts connections
bryter up                   # the entries marked autostart
bryter up atlas             # a group: its servers and tunnels
bryter restart api --wait
bryter down api
bryter status api           # exits non-zero when that entry is not running
```

Pass `--wait` on `up` and `restart` whenever a later step talks to the server.
Without it the command returns as soon as the supervisor is spawned, and the
next step races a port that is not listening yet.

`bryter status <name>` exiting non-zero makes the check a one-liner:

```sh
bryter status api >/dev/null || bryter up api --wait
```

Statuses are `running`, `stopped`, `failed`, `stopping` and `external`.
`external` means the port is held by a process bryter did not start (a server
launched from an IDE, say); `bryter restart <name>` takes it over, and a plain
`up` refuses rather than fighting for the port.

## Logs

```sh
bryter logs api             # last 200 lines
bryter logs api -n 50
```

Logs are captured by the supervisor and survive restarts, so a `failed` entry
still has the output that explains why. Read the log before re-running a
failing start.

## Tunnel URLs

```sh
bryter url                  # every tunnel that has a URL
bryter url ngrok-mobile     # one, exits non-zero when it has none yet
```

A tunnel needs a moment after `up` before its URL appears.

## Databases

```sh
bryter query "SELECT TOP 10 * FROM Users" --json
bryter query "SELECT 1" --db local --json
bryter query "SELECT ..." --json --max-rows 2000
```

`--json` gives `{columns, rows, truncated}`; `--csv` is there too. Without
`--db` the query runs against the first database in the config. Results are
capped (500 rows by default) and `truncated` says when the cap was hit.

Two rules:

- **Never put a password in a file.** Each database names an environment
  variable in `password_env` (`BRYTER_DB_PASSWORD` on SQL Server) and the
  password is read from there. Never write one into `bryter.toml`, a script, a
  commit or a command you suggest. If a query fails for a missing password,
  ask the user to export the variable.
- **These are the user's real dev databases.** Read-only queries are fine on
  your own initiative. Anything that writes, drops, alters or truncates needs
  the user to have asked for it.

## Config

`bryter config` prints the path of the file in effect: `$BRYTER_CONFIG`, else
the nearest `bryter.toml` at or above the working directory, else the user
config. A project's relative `dir`s resolve against the folder holding its
`bryter.toml`, not your working directory.

Two servers configured on the same port are twins - two ways to run the same
thing. Starting one by name stops the other; a group or blanket start picks one
of each pair. Expect `skipped - its twin X is running` rather than treating it
as an error.

## Full command and flag reference

```
{{usage}}
```
