package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Status int

const (
	StatusStopped Status = iota
	StatusRunning
	StatusStopping
	StatusFailed
	StatusExternal // port is bound by a process bryter did not start
)

func (s Status) String() string {
	switch s {
	case StatusRunning:
		return "running"
	case StatusStopping:
		return "stopping"
	case StatusFailed:
		return "failed"
	case StatusExternal:
		return "external"
	default:
		return "stopped"
	}
}

const maxLogLines = 5000

var (
	ansiRe     = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	ngrokURLRe = regexp.MustCompile(`url=(https?://\S+)`)
)

// sanitizeLogLine strips control sequences so a line is safe to store and to
// render inside a panel.
func sanitizeLogLine(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\t", "    ")
}

// ProcState is an immutable snapshot of a Process for rendering.
type ProcState struct {
	Status    Status
	PID       int
	StartedAt time.Time
	ExitMsg   string
	URL       string
}

// Process is a handle on one configured entry. The process itself belongs to a
// detached supervisor (see supervise.go), so this type only reads the state and
// log files that supervisor maintains and asks it to start or stop.
type Process struct {
	Cfg ProcConfig

	mu              sync.Mutex
	st              State
	external        bool
	externalChecked bool
	externalSince   time.Time
	lines           []string
	logOff          int64

	// detectPort, when > 0, is polled to notice a server started outside bryter.
	detectPort int
	// Kind is "server" or "tunnel".
	Kind string

	// twins are the other servers configured on the same port (api and
	// api-beta, say). One of them holding the port is not "external".
	twins []*Process
}

// twinSkip says why a batch start (S, "up servers", autostart) should leave p
// alone, so it starts one of each pair rather than switching back and forth:
// a twin comes earlier in the batch, or, unless the batch switches, already
// runs. Empty means start it.
func (p *Process) twinSkip(earlier []*Process, switching bool) string {
	for _, t := range p.twins {
		for _, e := range earlier {
			if e == t {
				return fmt.Sprintf("its twin %s starts on :%d", t.Cfg.Name, p.detectPort)
			}
		}
	}
	if t := p.liveTwin(); t != nil && !switching {
		return fmt.Sprintf("its twin %s is running on :%d", t.Cfg.Name, p.detectPort)
	}
	return ""
}

// liveTwin returns the twin that is running on the shared port, if any.
func (p *Process) liveTwin() *Process {
	for _, t := range p.twins {
		if loadState(t.Cfg.Name).live() {
			return t
		}
	}
	return nil
}

// Refresh re-reads the state file and picks up whatever the supervisor has
// appended to the log since the last call.
func (p *Process) Refresh() {
	st := loadState(p.Cfg.Name)

	p.mu.Lock()
	defer p.mu.Unlock()
	p.st = st

	lines, next, reset := tailLog(p.Cfg.Name, p.logOff)
	if reset {
		p.lines = nil
	}
	p.logOff = next
	if len(lines) == 0 {
		return
	}
	p.lines = append(p.lines, lines...)
	if len(p.lines) > maxLogLines {
		p.lines = append([]string(nil), p.lines[len(p.lines)-maxLogLines:]...)
	}
}

func (p *Process) State() ProcState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state()
}

func (p *Process) state() ProcState {
	ps := ProcState{PID: p.st.PID, StartedAt: p.st.StartedAt, ExitMsg: p.st.ExitMsg, URL: p.st.URL}
	switch p.st.Status {
	case stRunning:
		ps.Status = StatusRunning
	case stStopping:
		ps.Status = StatusStopping
	case stFailed:
		ps.Status = StatusFailed
	default:
		ps.Status = StatusStopped
	}
	// Something else holding the port outranks the result of our last run.
	if p.external && (ps.Status == StatusStopped || ps.Status == StatusFailed) {
		ps.Status = StatusExternal
		ps.PID = 0
		ps.ExitMsg = ""
		ps.StartedAt = p.externalSince
		ps.URL = ""
	}
	return ps
}

// Lines returns a copy of the captured output.
func (p *Process) Lines() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.lines))
	copy(out, p.lines)
	return out
}

func (p *Process) ClearLog() {
	truncateLog(p.Cfg.Name)
	p.mu.Lock()
	p.lines = nil
	p.logOff = 0
	p.mu.Unlock()
}

// Start hands the entry to a fresh detached supervisor and waits just long
// enough to report a command that could not be launched at all.
func (p *Process) Start() error {
	p.Refresh()
	switch p.State().Status {
	case StatusRunning, StatusStopping:
		return fmt.Errorf("%s is already running", p.Cfg.Name)
	case StatusExternal:
		return fmt.Errorf("%s is running outside bryter on :%d — restart it to take it over", p.Cfg.Name, p.detectPort)
	}
	// Starting one twin switches to it: the other gives up the shared port.
	if t := p.liveTwin(); t != nil {
		appendLog(p.Cfg.Name, fmt.Sprintf("── %s  stopping %s, which holds :%d", time.Now().Format("15:04:05"), t.Cfg.Name, p.detectPort))
		t.Stop(stopTimeout)
		if loadState(t.Cfg.Name).live() {
			return fmt.Errorf("%s shares :%d with %s, which did not stop", p.Cfg.Name, p.detectPort, t.Cfg.Name)
		}
	}
	err := startSupervisor(p.Cfg.Name)
	p.Refresh()
	return err
}

func startSupervisor(name string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := clearStop(name); err != nil {
		return err
	}

	c := detachedCommand(exe, "supervise", name)
	c.Env = append(os.Environ(), "PATH="+childPath())
	// Pin the config we read, so the supervisor reads the same one and keeps
	// its state in the same place whatever folder it starts in.
	if path, err := configPath(); err == nil {
		c.Env = append(c.Env, "BRYTER_CONFIG="+path)
	}
	// Anything the supervisor itself complains about belongs in the entry's log.
	if log, err := openLog(name); err == nil {
		c.Stdout, c.Stderr = log, log
		defer log.Close()
	}

	started := time.Now()
	if err := c.Start(); err != nil {
		return err
	}
	// Wait so the supervisor is reaped when it ends. Release doesn't reap on
	// Unix: under a parent that lives on, such as the TUI, it would stay a
	// zombie, which pidAlive counts as alive, so its lock would never look
	// stale. A parent that exits first leaves the reaping to init.
	go func() { _ = c.Wait() }()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(statePoll)
		st := loadState(name)
		if st.UpdatedAt.Before(started) {
			continue
		}
		switch st.Status {
		case stRunning, stStopping:
			return nil
		case stFailed:
			if st.ExitMsg != "" {
				return errors.New(st.ExitMsg)
			}
			return fmt.Errorf("%s failed to start", name)
		case stStopped:
			return fmt.Errorf("%s exited immediately — see \"bryter logs %s\"", name, name)
		}
	}
	if loadState(name).live() {
		return nil
	}
	return fmt.Errorf("timed out waiting for %s to start — see \"bryter logs %s\"", name, name)
}

// Stop asks the supervisor to end the process and blocks until it has, so call
// it from a goroutine/tea.Cmd.
func (p *Process) Stop(timeout time.Duration) {
	p.Refresh()
	if st := p.State().Status; st != StatusRunning && st != StatusStopping {
		return
	}
	if err := requestStop(p.Cfg.Name, timeout); err != nil {
		return
	}
	// The supervisor needs the grace period plus its own kill-and-wait margin.
	deadline := time.Now().Add(timeout + 8*time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(statePoll)
		if !loadState(p.Cfg.Name).live() {
			break
		}
	}
	_ = clearStop(p.Cfg.Name)
	p.Refresh()
}

func (p *Process) Restart(timeout time.Duration) error {
	if p.State().Status == StatusExternal {
		if err := p.takeOver(timeout); err != nil {
			return err
		}
	} else {
		p.Stop(timeout)
	}
	return p.Start()
}

// Group is a set of entries the config put under one "group" name, in the
// order they appear there. Entries that name no group land in one called
// "other", so every process belongs to exactly one group.
type Group struct {
	Name  string
	Procs []*Process
}

const defaultGroup = "other"

// Manager owns all configured processes.
type Manager struct {
	Servers []*Process
	Tunnels []*Process
	// Groups is empty unless at least one entry names a group.
	Groups []*Group
}

func newManager(cfg *Config) *Manager {
	m := &Manager{}
	for _, pc := range cfg.Servers {
		// Tunnels are skipped: their port is the forwarding target, not something ngrok listens on.
		m.Servers = append(m.Servers, &Process{Cfg: pc, Kind: "server", detectPort: pc.Port})
	}
	for _, p := range m.Servers {
		for _, q := range m.Servers {
			if q != p && p.detectPort > 0 && q.detectPort == p.detectPort {
				p.twins = append(p.twins, q)
			}
		}
	}
	for _, pc := range cfg.Tunnels {
		m.Tunnels = append(m.Tunnels, &Process{Cfg: pc, Kind: "tunnel"})
	}
	m.buildGroups()
	m.Refresh()
	return m
}

// buildGroups files every process under its group, keeping the config's order:
// a group appears where its first entry does, and within a group the servers
// come before the tunnels, as they do in the config itself.
func (m *Manager) buildGroups() {
	grouped := false
	for _, p := range m.All() {
		if p.Cfg.Group != "" {
			grouped = true
			break
		}
	}
	if !grouped {
		return
	}
	byName := map[string]*Group{}
	for _, p := range m.All() {
		name := p.Cfg.Group
		if name == "" {
			name = defaultGroup
		}
		key := strings.ToLower(name)
		g, ok := byName[key]
		if !ok {
			g = &Group{Name: name}
			byName[key] = g
			m.Groups = append(m.Groups, g)
		}
		g.Procs = append(g.Procs, p)
	}
}

// Grouped reports whether the config uses groups at all. Without them the list
// keeps its original shape: every server, then every tunnel.
func (m *Manager) Grouped() bool { return len(m.Groups) > 0 }

func (m *Manager) All() []*Process {
	out := make([]*Process, 0, len(m.Servers)+len(m.Tunnels))
	out = append(out, m.Servers...)
	out = append(out, m.Tunnels...)
	return out
}

// Ordered is All in the order the screen shows it: by group once groups are in
// use, otherwise unchanged.
func (m *Manager) Ordered() []*Process {
	if !m.Grouped() {
		return m.All()
	}
	out := make([]*Process, 0, len(m.Servers)+len(m.Tunnels))
	for _, g := range m.Groups {
		out = append(out, g.Procs...)
	}
	return out
}

// FindGroup resolves a group name, ignoring case. Group names cannot collide
// with entry names or the built-in selectors, so an exact match is enough.
func (m *Manager) FindGroup(name string) *Group {
	for _, g := range m.Groups {
		if strings.EqualFold(g.Name, name) {
			return g
		}
	}
	return nil
}

// Find resolves a name the way the CLI accepts it: an exact match first, then
// an unambiguous prefix, then an unambiguous substring.
func (m *Manager) Find(name string) (*Process, error) {
	all := m.All()
	for _, p := range all {
		if p.Cfg.Name == name {
			return p, nil
		}
	}
	lower := strings.ToLower(name)
	for _, match := range []func(string) bool{
		func(n string) bool { return strings.HasPrefix(n, lower) },
		func(n string) bool { return strings.Contains(n, lower) },
	} {
		var hits []*Process
		for _, p := range all {
			if match(strings.ToLower(p.Cfg.Name)) {
				hits = append(hits, p)
			}
		}
		if len(hits) == 1 {
			return hits[0], nil
		}
		if len(hits) > 1 {
			names := make([]string, len(hits))
			for i, p := range hits {
				names[i] = p.Cfg.Name
			}
			return nil, fmt.Errorf("%q matches %s — be more specific", name, strings.Join(names, ", "))
		}
	}
	return nil, fmt.Errorf("no server or tunnel matches %q", name)
}

func (m *Manager) Refresh() {
	for _, p := range m.All() {
		p.Refresh()
	}
}

func (m *Manager) autostart() {
	var picked []*Process
	for _, p := range m.All() {
		if p.Cfg.Autostart && p.State().Status == StatusStopped && p.twinSkip(picked, false) == "" {
			picked = append(picked, p)
			go func(p *Process) { _ = p.Start() }(p)
		}
	}
}

func (m *Manager) runningCount() int {
	n := 0
	for _, p := range m.All() {
		if p.State().Status == StatusRunning {
			n++
		}
	}
	return n
}

func (m *Manager) stopAll(timeout time.Duration) {
	var wg sync.WaitGroup
	for _, p := range m.All() {
		wg.Add(1)
		go func(p *Process) {
			defer wg.Done()
			p.Stop(timeout)
		}(p)
	}
	wg.Wait()
}

func copyToClipboard(s string) error {
	candidates := [][]string{
		{"pbcopy"}, // macOS
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
		{"xsel", "--clipboard", "--input"},
		{"clip"}, // Windows (clip.exe)
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(s)
		return cmd.Run()
	}
	return fmt.Errorf("no clipboard tool found (Linux: install wl-clipboard or xclip)")
}

func uptime(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

// ── external process detection ─────────────────────────────────────────────

const portPoll = 2 * time.Second

// portBound reports whether something is accepting TCP connections on localhost:port.
func portBound(port int) bool {
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, port), 250*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// checkExternal notes whether the configured port is held by something we did
// not start, which State() then reports instead of "stopped".
func (p *Process) checkExternal() {
	if p.detectPort == 0 {
		return
	}
	if loadState(p.Cfg.Name).live() || p.liveTwin() != nil {
		p.mu.Lock()
		p.external = false
		p.externalChecked = true
		p.mu.Unlock()
		return
	}

	bound := portBound(p.detectPort)

	p.mu.Lock()
	// The first observation seeds the flag rather than reporting a change: a
	// short-lived CLI command only ever gets this far once, and should not add
	// a note to the log every time it runs.
	first := !p.externalChecked
	changed := bound != p.external
	p.external = bound
	p.externalChecked = true
	if bound && changed {
		p.externalSince = time.Now()
	}
	p.mu.Unlock()

	if !changed || first {
		return
	}
	now := time.Now().Format("15:04:05")
	if bound {
		appendLog(p.Cfg.Name, fmt.Sprintf("── %s  :%d is in use by a process started outside bryter — output is not captured; restart it here to take it over", now, p.detectPort))
	} else {
		appendLog(p.Cfg.Name, fmt.Sprintf("── %s  the external process on :%d is gone", now, p.detectPort))
	}
}

// takeOver terminates whatever is listening on the configured port so Start can
// run the command here instead. SIGTERM first, SIGKILL after timeout.
func (p *Process) takeOver(timeout time.Duration) error {
	pids, err := listeningPIDs(p.detectPort)
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		return fmt.Errorf("could not find the process listening on :%d (not yours?)", p.detectPort)
	}

	appendLog(p.Cfg.Name, fmt.Sprintf("── %s  taking over :%d from pid %v (SIGTERM)", time.Now().Format("15:04:05"), p.detectPort, pids))
	for _, pid := range pids {
		terminatePID(pid)
	}
	if !waitPortFree(p.detectPort, timeout) {
		appendLog(p.Cfg.Name, fmt.Sprintf("── %s  still listening after %s, sending SIGKILL", time.Now().Format("15:04:05"), timeout))
		for _, pid := range pids {
			killPID(pid)
		}
		if !waitPortFree(p.detectPort, 3*time.Second) {
			return fmt.Errorf(":%d is still in use after SIGKILL", p.detectPort)
		}
	}

	p.mu.Lock()
	p.external = false
	p.mu.Unlock()
	return nil
}

func waitPortFree(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !portBound(port) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return !portBound(port)
}

// checkPorts runs one detection pass over all servers.
func (m *Manager) checkPorts() {
	for _, p := range m.Servers {
		p.checkExternal()
	}
}

// watchPorts polls forever; run it in a goroutine.
func (m *Manager) watchPorts() {
	t := time.NewTicker(portPoll)
	defer t.Stop()
	for range t.C {
		m.checkPorts()
	}
}

// childPath returns PATH with the directory of this binary prepended, so the
// config can run "bryter serve ..." even when the binary is not on PATH.
func childPath() string {
	path := os.Getenv("PATH")
	if exe, err := os.Executable(); err == nil {
		path = filepath.Dir(exe) + string(os.PathListSeparator) + path
	}
	return path
}
