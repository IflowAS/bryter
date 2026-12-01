# bryter

("switch" in Norwegian; sibling to *tavle*, the board TUI.)

Go TUI (Bubble Tea v2 + Lip Gloss v2, `charm.land/...` import paths) that manages
a local dev environment: dev servers, ngrok tunnels, and a SQL query pane.
Everything the TUI does is also a subcommand (`up`/`down`/`status`/`logs`/…).

## Layout
- `main.go`   – entry; routes `serve`/`supervise`/CLI/TUI. Quitting the TUI leaves processes running.
- `config.go` – TOML config: `$BRYTER_CONFIG`, else the nearest `bryter.toml` at or above the
                working directory (a project config), else `os.UserConfigDir()`/bryter/config.toml,
                which is written with the defaults on first run. A project's relative `dir`s
                resolve against its folder
- `cli.go`    – subcommand dispatch, name resolution, table/JSON output
- `completion.go` – bash/zsh/fish scripts; they call `list --names` so they never go stale
- `skill.go`  – `bryter skill`: prints the embedded `skill.md` (an agent SKILL.md) with
                `{{usage}}` swapped for `cliUsage`, so the reference half cannot drift.
                `--install` writes it under `~/.claude` (or `$CLAUDE_CONFIG_DIR`), `--project`
                beside the project config. Like `completion.go` it names no servers:
                the agent is told to run `list --names`
- `skill_test.go` – frontmatter, usage substitution and the two install paths
- `state.go`  – on-disk state: `os.UserCacheDir()`/bryter/`<name>`.{json,log,stop,lock}, or
                `.bryter/` beside a project config. `startSupervisor` pins the config in
                `BRYTER_CONFIG` so the supervisor finds the same one
- `supervise.go` – hidden `supervise <name>`: the detached minder that actually runs a command,
                writes its log and keeps its state file current
- `proc.go`   – `Process`/`Manager`: a *handle* on an entry, not its parent. Reads the state and
                log files, asks a supervisor to start/stop. 5000-line in-memory tail for the TUI,
                servers polled on their `port` to flag "external" processes; `r` takes them over.
                Servers sharing a port are twins: a running twin is not "external", starting
                one by name stops the other, a group start picks one of each pair.
                A `group` on an entry files it under `Manager.Groups` (config order, servers
                before tunnels, ungrouped ones under "other"); `Ordered()` is the screen's
                order, `All()` keeps the old servers-then-tunnels one. Naming a group on the
                CLI counts as naming its entries, so it switches twins
                OS-specific bits live in `proc_unix.go` / `proc_windows.go` (shell, process groups,
                kill, detaching, pid liveness) and `proc_linux.go` / `proc_bsd.go` /
                `proc_windows.go` (port-owner lookup)
- `serve.go`  – `bryter serve <dir> <port>`: built-in static file server (no PHP/Python needed)
- `db.go`     – one `DB` handle per `[[databases]]` entry (a legacy `[db]` table becomes the
                first). `driver` picks go-mssqldb, pgx or go-sql-driver/mysql (`mariadb` is
                the MySQL one) and with it the default port and how `encrypt`/
                `trust_server_certificate` map to sslmode/tls; `auth = "azcli"` is SQL Server
                only. Password from the env var named in that entry's `password_env`
                (`BRYTER_DB_PASSWORD` on SQL Server, otherwise none means no password);
                `ctrl+n` cycles in the TUI, `query --db <name>` picks one from the CLI
- `db_test.go` – driver aliases, per-driver DSNs and the TLS matrix; `go test ./...`
- `ui.go`     – model/update/view: process list + log pane, SQL screen; polls state off the UI goroutine.
                `sectionHeaders` puts a heading above each group, or the original
                SERVERS/TUNNELS split when the config has no groups
- `group_test.go` – group ordering, headings and name validation
- `hide_test.go` – the `o` toggle that hides the output pane (`hide_output` in config starts hidden)
- `styles.go` – palette and Lip Gloss styles

## Conventions
- No JS/TS/Python; keep it a single static Go binary.
- Targets Linux, macOS and Windows. Keep OS differences behind the helpers in `proc_*.go`;
  no `runtime.GOOS` checks in shared code. Cross-compile all three before calling a change done:
  `for t in linux/amd64 darwin/arm64 windows/amd64; do GOOS=${t%/*} GOARCH=${t#*/} go build -o /dev/null . || break; done`
- Never store the DB password in config or code.
- Processes outlive the process that started them: `up` spawns a detached `supervise`, and
  nothing stops implicitly. A stop is a file the supervisor polls, never a signal to it —
  a Windows console control event only reaches processes sharing the sender's console.
- Lip Gloss v2 counts the border inside `Width`/`Height`, so `panel()` asks for `w+2`/`h+2`
  to get a w×h content area. Get this wrong and lines of exactly `w` wrap, the view grows
  past the terminal height, and the bottom row (the status bar) is pushed off screen.
- `go mod tidy && go build -o ~/.local/bin/bryter .`
- Releases: the `release` workflow picks the version, builds and publishes, and the release
  creates the tag (README «Releasing»). Keep it to git, go and gh on the runner, with no
  third-party actions.
- The first build after generation was never run in a sandbox — if the Bubble Tea v2
  API differs (e.g. `tea.PasteMsg` fields, `ansi.Hardwrap`), fix against the real docs.

## Ports in the sample config (informational)
api 8080 · admin-api 8081 · desktop 8000 · mobile 9000 · admin 5173 · static 8989
