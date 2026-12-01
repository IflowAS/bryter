package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"
)

const cliUsage = `bryter — dev servers, ngrok tunnels and the dev DB

  bryter                      open the TUI
  bryter up [name...]         start servers/tunnels (default: the autostart ones)
  bryter down [name...]       stop them
  bryter restart [name...]    stop and start again
  bryter status [name...]     show what is running
  bryter list                 show everything in the config (--groups lists the groups)
  bryter logs <name>          print captured output
  bryter url [name]           print the ngrok URL of a tunnel
  bryter query <sql>          run a query against the dev DB
  bryter databases            list the configured databases
  bryter config               print the config file path
  bryter completion <shell>   print a completion script (bash|zsh|fish)
  bryter skill                print a SKILL.md for an AI agent (--install writes it)
  bryter serve <dir> <port>   serve a folder of static files

A name can be abbreviated as long as it stays unambiguous, and "servers",
"tunnels", "all" and any group named in the config select several at once. Processes started here keep running
after the command (and the TUI) exits; "bryter down --all" stops them.

Flags
  --all              act on every configured entry
  --wait             (up/restart) wait until the port accepts connections
  --timeout <secs>   grace period before a stop turns forceful (default 5)
  --json             machine-readable output (status, list, query)
  --names            (list) just the names, one per line
  --groups           (list) just the group names, one per line
  -n <count>         (logs) how many lines to show, default 200
  -f, --follow       (logs) keep printing as more arrives
  --csv              (query) comma-separated output
  --db <name>        (query) which database to run against (default: the first)
  --max-rows <n>     (query) override the configured row cap
  --edit             (config) open the config in $EDITOR
  --install          (skill) write SKILL.md instead of printing it
  --project          (skill) with --install, write beside the project config
`

// flagsWithValue lists the flags that consume the argument after them, so that
// flags and names can be mixed freely on the command line.
var flagsWithValue = map[string]bool{
	"--timeout": true, "-n": true, "--max-rows": true, "--lines": true,
	"--db": true,
}

type cliFlags struct {
	set  map[string]string
	args []string
}

func (f cliFlags) has(names ...string) bool {
	for _, n := range names {
		if _, ok := f.set[n]; ok {
			return true
		}
	}
	return false
}

// value returns the argument given after a flag, empty when it was not used.
func (f cliFlags) value(name string) string { return f.set[name] }

func (f cliFlags) num(def int, names ...string) (int, error) {
	for _, n := range names {
		if v, ok := f.set[n]; ok {
			i, err := strconv.Atoi(v)
			if err != nil || i < 0 {
				return 0, fmt.Errorf("%s needs a number, got %q", n, v)
			}
			return i, nil
		}
	}
	return def, nil
}

func (f cliFlags) timeout() (time.Duration, error) {
	secs, err := f.num(int(stopTimeout.Seconds()), "--timeout")
	if err != nil {
		return 0, err
	}
	if secs == 0 {
		secs = 1
	}
	return time.Duration(secs) * time.Second, nil
}

// parseArgs splits a command's arguments into flags and positional names,
// accepting them in any order.
func parseArgs(args []string) (cliFlags, error) {
	f := cliFlags{set: map[string]string{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.args = append(f.args, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			f.args = append(f.args, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		switch {
		case hasValue:
			f.set[name] = value
		case flagsWithValue[name]:
			if i+1 >= len(args) {
				return f, fmt.Errorf("%s needs a value", name)
			}
			i++
			f.set[name] = args[i]
		default:
			f.set[name] = ""
		}
	}
	return f, nil
}

// runCLI dispatches a subcommand and returns the process exit code.
func runCLI(args []string) int {
	cmd, rest := args[0], args[1:]
	f, err := parseArgs(rest)
	if err != nil {
		return cliErr(err)
	}

	switch cmd {
	case "help", "--help", "-h":
		fmt.Print(cliUsage)
		return 0
	case "completion":
		return cmdCompletion(f)
	case "skill":
		return cmdSkill(f)
	}

	cfg, path, err := loadConfig()
	if err != nil {
		return cliErr(err)
	}

	switch cmd {
	case "config":
		return cmdConfig(f, path)
	case "query":
		return cmdQuery(cfg, f)
	case "databases", "dbs":
		return cmdDatabases(cfg, f)
	case "list":
		return cmdList(cfg, f)
	}

	mgr := newManager(cfg)
	switch cmd {
	case "up", "start":
		return cmdUp(mgr, f)
	case "down", "stop":
		return cmdDown(mgr, f)
	case "restart":
		return cmdRestart(mgr, f)
	case "status", "ps":
		return cmdStatus(mgr, f)
	case "logs", "log":
		return cmdLogs(mgr, f)
	case "url":
		return cmdURL(mgr, f)
	}

	fmt.Fprintf(os.Stderr, "bryter: unknown command %q\n\n", cmd)
	fmt.Fprint(os.Stderr, cliUsage)
	return 2
}

func cliErr(err error) int {
	fmt.Fprintf(os.Stderr, "bryter: %v\n", err)
	return 1
}

// ── selecting processes ────────────────────────────────────────────────────

// selectProcs turns the positional arguments into processes. With none given it
// falls back to `fallback`, which differs per command.
// groupArgs are the names selectProcs expands to several entries.
var groupArgs = map[string]bool{"all": true, "servers": true, "server": true, "tunnels": true, "tunnel": true}

func selectProcs(mgr *Manager, f cliFlags, fallback func() []*Process) ([]*Process, error) {
	if f.has("--all", "-a") {
		return mgr.All(), nil
	}
	if len(f.args) == 0 {
		return fallback(), nil
	}
	var out []*Process
	seen := map[string]bool{}
	add := func(ps ...*Process) {
		for _, p := range ps {
			if !seen[p.Cfg.Name] {
				seen[p.Cfg.Name] = true
				out = append(out, p)
			}
		}
	}
	for _, a := range f.args {
		switch strings.ToLower(a) {
		case "all":
			add(mgr.All()...)
		case "servers", "server":
			add(mgr.Servers...)
		case "tunnels", "tunnel":
			add(mgr.Tunnels...)
		default:
			// A group name wins over a name it is merely a prefix of; the
			// config refuses a group that is spelled like an entry.
			if g := mgr.FindGroup(a); g != nil {
				add(g.Procs...)
				continue
			}
			p, err := mgr.Find(a)
			if err != nil {
				return nil, err
			}
			add(p)
		}
	}
	return out, nil
}

func autostartProcs(mgr *Manager) []*Process {
	var out []*Process
	for _, p := range mgr.All() {
		if p.Cfg.Autostart {
			out = append(out, p)
		}
	}
	return out
}

// ── up / down / restart ────────────────────────────────────────────────────

func cmdUp(mgr *Manager, f cliFlags) int {
	procs, err := selectProcs(mgr, f, func() []*Process { return autostartProcs(mgr) })
	if err != nil {
		return cliErr(err)
	}
	if len(procs) == 0 {
		fmt.Fprintln(os.Stderr, "bryter: nothing to start — name a server or pass --all")
		return 1
	}
	// Naming one twin switches to it, and so does naming the group it is in:
	// "up atlas" means bring up the atlas project, even though something
	// else holds the port. The blanket selectors (servers, --all, the
	// autostart default) start one of each pair instead and leave a
	// running twin alone.
	named := map[*Process]bool{}
	if !f.has("--all", "-a") {
		for _, a := range f.args {
			if groupArgs[strings.ToLower(a)] {
				continue
			}
			if g := mgr.FindGroup(a); g != nil {
				for _, p := range g.Procs {
					named[p] = true
				}
				continue
			}
			if p, err := mgr.Find(a); err == nil {
				named[p] = true
			}
		}
	}
	mgr.checkPorts()
	var picked []*Process
	return eachProc(procs, func(p *Process) error {
		switch p.State().Status {
		case StatusRunning:
			fmt.Printf("%-20s already running\n", p.Cfg.Name)
			return nil
		case StatusExternal:
			return fmt.Errorf("running outside bryter on :%d — \"bryter restart %s\" takes it over", p.Cfg.Port, p.Cfg.Name)
		}
		if why := p.twinSkip(picked, named[p]); why != "" {
			fmt.Printf("%-20s skipped — %s\n", p.Cfg.Name, why)
			return nil
		}
		picked = append(picked, p)
		if err := p.Start(); err != nil {
			return err
		}
		return reportStarted(p, f)
	})
}

func cmdDown(mgr *Manager, f cliFlags) int {
	timeout, err := f.timeout()
	if err != nil {
		return cliErr(err)
	}
	procs, err := selectProcs(mgr, f, func() []*Process { return runningProcs(mgr) })
	if err != nil {
		return cliErr(err)
	}
	if len(procs) == 0 {
		fmt.Println("nothing running")
		return 0
	}
	return eachProc(procs, func(p *Process) error {
		if st := p.State().Status; st != StatusRunning && st != StatusStopping {
			fmt.Printf("%-20s not running (%s)\n", p.Cfg.Name, st)
			return nil
		}
		p.Stop(timeout)
		if st := p.State().Status; st == StatusRunning || st == StatusStopping {
			return fmt.Errorf("still %s after %s", st, timeout)
		}
		fmt.Printf("%-20s stopped\n", p.Cfg.Name)
		return nil
	})
}

func cmdRestart(mgr *Manager, f cliFlags) int {
	timeout, err := f.timeout()
	if err != nil {
		return cliErr(err)
	}
	procs, err := selectProcs(mgr, f, func() []*Process { return runningProcs(mgr) })
	if err != nil {
		return cliErr(err)
	}
	if len(procs) == 0 {
		fmt.Fprintln(os.Stderr, "bryter: nothing to restart — name a server or pass --all")
		return 1
	}
	mgr.checkPorts()
	return eachProc(procs, func(p *Process) error {
		if err := p.Restart(timeout); err != nil {
			return err
		}
		return reportStarted(p, f)
	})
}

func runningProcs(mgr *Manager) []*Process {
	var out []*Process
	for _, p := range mgr.All() {
		if st := p.State().Status; st == StatusRunning || st == StatusStopping {
			out = append(out, p)
		}
	}
	return out
}

// reportStarted prints the outcome of a start, optionally waiting for the port
// to answer first.
func reportStarted(p *Process, f cliFlags) error {
	if f.has("--wait", "-w") && p.Cfg.Port > 0 {
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			if portBound(p.Cfg.Port) {
				fmt.Printf("%-20s started (pid %d, :%d ready)\n", p.Cfg.Name, p.State().PID, p.Cfg.Port)
				return nil
			}
			if st := p.State().Status; st != StatusRunning && st != StatusStopping {
				return fmt.Errorf("exited while starting — see \"bryter logs %s\"", p.Cfg.Name)
			}
			time.Sleep(250 * time.Millisecond)
		}
		return fmt.Errorf(":%d did not come up within 90s", p.Cfg.Port)
	}
	fmt.Printf("%-20s started (pid %d)\n", p.Cfg.Name, p.State().PID)
	return nil
}

// eachProc runs an action over every process, reporting each failure but
// carrying on, and returns a non-zero exit code if any of them failed.
func eachProc(procs []*Process, fn func(*Process) error) int {
	code := 0
	for _, p := range procs {
		if err := fn(p); err != nil {
			fmt.Fprintf(os.Stderr, "%-20s %v\n", p.Cfg.Name, err)
			code = 1
		}
	}
	return code
}

// ── status / list ──────────────────────────────────────────────────────────

type statusRow struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Group  string `json:"group,omitempty"`
	Status string `json:"status"`
	PID    int    `json:"pid,omitempty"`
	Port   int    `json:"port,omitempty"`
	Uptime string `json:"uptime,omitempty"`
	URL    string `json:"url,omitempty"`
	Error  string `json:"error,omitempty"`
}

// groupOrDefault names the group an entry shows up under, which for an entry
// that sets none is the catch-all group.
func groupOrDefault(g string) string {
	if g == "" {
		return defaultGroup
	}
	return g
}

func cmdStatus(mgr *Manager, f cliFlags) int {
	mgr.checkPorts()
	procs, err := selectProcs(mgr, f, func() []*Process { return mgr.All() })
	if err != nil {
		return cliErr(err)
	}

	rows := make([]statusRow, 0, len(procs))
	allUp := true
	for _, p := range procs {
		st := p.State()
		r := statusRow{Name: p.Cfg.Name, Kind: p.Kind, Group: p.Cfg.Group, Status: st.Status.String(), PID: st.PID, Port: p.Cfg.Port, URL: st.URL, Error: st.ExitMsg}
		if st.Status == StatusRunning || st.Status == StatusExternal {
			if !st.StartedAt.IsZero() {
				r.Uptime = uptime(time.Since(st.StartedAt))
			}
		} else {
			allUp = false
		}
		rows = append(rows, r)
	}

	if f.has("--json") {
		printJSON(rows)
	} else {
		head := []string{"NAME", "STATUS", "PID", "PORT", "UPTIME", "URL"}
		if mgr.Grouped() {
			head = append([]string{"NAME", "GROUP"}, head[1:]...)
		}
		table := [][]string{head}
		for _, r := range rows {
			detail := r.URL
			if detail == "" && r.Status == "failed" {
				detail = r.Error
			}
			row := []string{r.Name, r.Status, numOrBlank(r.PID), numOrBlank(r.Port), r.Uptime, detail}
			if mgr.Grouped() {
				row = append([]string{r.Name, groupOrDefault(r.Group)}, row[1:]...)
			}
			table = append(table, row)
		}
		printTable(table)
	}

	// Asking after specific entries is usually a check, so say so in the exit code.
	if len(f.args) > 0 && !allUp {
		return 1
	}
	return 0
}

func cmdList(cfg *Config, f cliFlags) int {
	type entry struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		Group     string `json:"group,omitempty"`
		Port      int    `json:"port,omitempty"`
		Autostart bool   `json:"autostart"`
		Dir       string `json:"dir,omitempty"`
		Cmd       string `json:"cmd"`
	}
	var entries []entry
	grouped := false
	for _, pc := range cfg.Servers {
		entries = append(entries, entry{pc.Name, "server", pc.Group, pc.Port, pc.Autostart, pc.Dir, pc.Cmd})
		grouped = grouped || pc.Group != ""
	}
	for _, pc := range cfg.Tunnels {
		entries = append(entries, entry{pc.Name, "tunnel", pc.Group, pc.Port, pc.Autostart, pc.Dir, pc.Cmd})
		grouped = grouped || pc.Group != ""
	}

	// Once groups are in use, list them the way the screen does: each group
	// where the config introduces it, its servers before its tunnels.
	if grouped {
		var order []string
		byGroup := map[string][]entry{}
		for _, e := range entries {
			g := strings.ToLower(groupOrDefault(e.Group))
			if _, ok := byGroup[g]; !ok {
				order = append(order, g)
			}
			byGroup[g] = append(byGroup[g], e)
		}
		entries = entries[:0]
		for _, g := range order {
			entries = append(entries, byGroup[g]...)
		}
	}

	switch {
	case f.has("--groups"):
		// Every group once, in the order the config introduces them.
		seen := map[string]bool{}
		for _, e := range entries {
			g := groupOrDefault(e.Group)
			if grouped && !seen[strings.ToLower(g)] {
				seen[strings.ToLower(g)] = true
				fmt.Println(g)
			}
		}
	case f.has("--names"):
		for _, e := range entries {
			fmt.Println(e.Name)
		}
	case f.has("--json"):
		printJSON(entries)
	default:
		head := []string{"NAME", "KIND", "PORT", "AUTOSTART", "COMMAND"}
		if grouped {
			head = append([]string{"NAME", "GROUP"}, head[1:]...)
		}
		table := [][]string{head}
		for _, e := range entries {
			auto := ""
			if e.Autostart {
				auto = "yes"
			}
			row := []string{e.Name, e.Kind, numOrBlank(e.Port), auto, e.Cmd}
			if grouped {
				row = append([]string{e.Name, groupOrDefault(e.Group)}, row[1:]...)
			}
			table = append(table, row)
		}
		printTable(table)
	}
	return 0
}

// ── logs ───────────────────────────────────────────────────────────────────

func cmdLogs(mgr *Manager, f cliFlags) int {
	if len(f.args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: bryter logs <name> [-n lines] [-f]")
		return 2
	}
	p, err := mgr.Find(f.args[0])
	if err != nil {
		return cliErr(err)
	}
	count, err := f.num(200, "-n", "--lines")
	if err != nil {
		return cliErr(err)
	}

	lines := p.Lines()
	if count > 0 && len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	for _, l := range lines {
		fmt.Println(l)
	}
	if !f.has("-f", "--follow") {
		return 0
	}

	// Follow: re-read the log until interrupted.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-sig:
			return 0
		case <-t.C:
			before := len(p.Lines())
			p.Refresh()
			now := p.Lines()
			for _, l := range now[min(before, len(now)):] {
				fmt.Println(l)
			}
		}
	}
}

// ── url ────────────────────────────────────────────────────────────────────

func cmdURL(mgr *Manager, f cliFlags) int {
	if len(f.args) == 1 {
		p, err := mgr.Find(f.args[0])
		if err != nil {
			return cliErr(err)
		}
		u := p.State().URL
		if u == "" {
			fmt.Fprintf(os.Stderr, "bryter: no URL for %s — is it running?\n", p.Cfg.Name)
			return 1
		}
		fmt.Println(u)
		return 0
	}

	found := false
	for _, p := range mgr.All() {
		if u := p.State().URL; u != "" {
			fmt.Printf("%-20s %s\n", p.Cfg.Name, u)
			found = true
		}
	}
	if !found {
		fmt.Fprintln(os.Stderr, "bryter: no tunnel has a URL yet")
		return 1
	}
	return 0
}

// ── query ──────────────────────────────────────────────────────────────────

// findDB resolves --db the way names are resolved elsewhere: exact first, then
// a unique prefix, then a unique substring.
func findDB(cfg *Config, name string) (DBConfig, error) {
	for _, d := range cfg.Databases {
		if d.Name == name {
			return d, nil
		}
	}
	lower := strings.ToLower(name)
	for _, match := range []func(string) bool{
		func(n string) bool { return strings.HasPrefix(n, lower) },
		func(n string) bool { return strings.Contains(n, lower) },
	} {
		var hits []DBConfig
		for _, d := range cfg.Databases {
			if match(strings.ToLower(d.Name)) {
				hits = append(hits, d)
			}
		}
		if len(hits) == 1 {
			return hits[0], nil
		}
		if len(hits) > 1 {
			names := make([]string, len(hits))
			for i, d := range hits {
				names[i] = d.Name
			}
			return DBConfig{}, fmt.Errorf("%q matches %s — be more specific", name, strings.Join(names, ", "))
		}
	}
	return DBConfig{}, fmt.Errorf("no database matches %q — configured: %s", name, strings.Join(dbNames(cfg), ", "))
}

func dbNames(cfg *Config) []string {
	out := make([]string, 0, len(cfg.Databases))
	for _, d := range cfg.Databases {
		out = append(out, d.Name)
	}
	return out
}

func cmdDatabases(cfg *Config, f cliFlags) int {
	type row struct {
		Name     string `json:"name"`
		Driver   string `json:"driver"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Database string `json:"database"`
		Auth     string `json:"auth"`
		MaxRows  int    `json:"max_rows"`
	}
	var rows []row
	for _, d := range cfg.Databases {
		rows = append(rows, row{d.Name, d.Driver, d.Host, d.Port, d.Database, d.Auth, d.MaxRows})
	}
	if f.has("--names") {
		for _, r := range rows {
			fmt.Println(r.Name)
		}
		return 0
	}
	if f.has("--json") {
		printJSON(rows)
		return 0
	}
	table := [][]string{{"NAME", "DRIVER", "HOST", "DATABASE", "AUTH", "MAX ROWS"}}
	for _, r := range rows {
		host := r.Host
		if r.Port != 0 && r.Port != defaultPort(r.Driver) {
			host = fmt.Sprintf("%s:%d", r.Host, r.Port)
		}
		table = append(table, []string{r.Name, r.Driver, host, r.Database, r.Auth, numOrBlank(r.MaxRows)})
	}
	printTable(table)
	return 0
}

func cmdQuery(cfg *Config, f cliFlags) int {
	q := strings.TrimSpace(strings.Join(f.args, " "))
	if q == "" {
		fmt.Fprintln(os.Stderr, `usage: bryter query "SELECT ..." [--db <name>] [--csv|--json]`)
		return 2
	}
	dbCfg := cfg.Databases[0]
	if name := f.value("--db"); name != "" {
		d, err := findDB(cfg, name)
		if err != nil {
			return cliErr(err)
		}
		dbCfg = d
	}
	maxRows, err := f.num(dbCfg.MaxRows, "--max-rows")
	if err != nil {
		return cliErr(err)
	}
	if maxRows == 0 {
		maxRows = int(^uint(0) >> 1)
	}

	db := newDB(dbCfg)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	res := db.Query(ctx, q, maxRows)
	if res.Err != nil {
		return cliErr(res.Err)
	}
	if len(res.Columns) == 0 {
		fmt.Fprintf(os.Stderr, "ok (%s)\n", res.Duration.Round(time.Millisecond))
		return 0
	}

	switch {
	case f.has("--json"):
		printJSON(struct {
			Columns   []string   `json:"columns"`
			Rows      [][]string `json:"rows"`
			Truncated bool       `json:"truncated"`
		}{res.Columns, res.Rows, res.Truncated})
	case f.has("--csv"):
		w := csv.NewWriter(os.Stdout)
		_ = w.Write(res.Columns)
		for _, r := range res.Rows {
			_ = w.Write(r)
		}
		w.Flush()
	default:
		printTable(append([][]string{res.Columns}, res.Rows...))
	}
	if res.Truncated {
		fmt.Fprintf(os.Stderr, "truncated at %d rows (--max-rows to raise)\n", maxRows)
	}
	return 0
}

// ── config ─────────────────────────────────────────────────────────────────

func cmdConfig(f cliFlags, path string) int {
	if !f.has("--edit", "-e") {
		fmt.Println(path)
		return 0
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		fmt.Fprintln(os.Stderr, "bryter: set $EDITOR to use --edit")
		return 1
	}
	// Run the editor in our own process group so it keeps the terminal.
	parts := strings.Fields(editor)
	c := exec.Command(parts[0], append(parts[1:], path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return cliErr(err)
	}
	return 0
}

// ── output helpers ─────────────────────────────────────────────────────────

func numOrBlank(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// printTable pads columns to a common width, leaving the last one unpadded so
// nothing trails whitespace.
func printTable(rows [][]string) {
	if len(rows) == 0 {
		return
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			if i < len(widths) && len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}
	var b strings.Builder
	for _, r := range rows {
		b.Reset()
		for i, c := range r {
			if i > 0 {
				b.WriteString("  ")
			}
			if i == len(r)-1 || i >= len(widths) {
				b.WriteString(c)
				continue
			}
			b.WriteString(c)
			b.WriteString(strings.Repeat(" ", max(0, widths[i]-len(c))))
		}
		fmt.Println(strings.TrimRight(b.String(), " "))
	}
}
