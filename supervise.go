package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// runSupervise implements the hidden `bryter supervise <name>` subcommand.
// "up" spawns one of these detached from the terminal; it runs the configured
// command in its own process group, writes the output to the entry's log file
// and keeps the entry's state file current, so closing the TUI or the shell
// that started it leaves the server running.
func runSupervise(args []string) {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: bryter supervise <name>")
		os.Exit(2)
	}
	name := args[0]

	prepareSupervisor() // Windows needs a console to stop the child gracefully

	cfg, _, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "supervise: %v\n", err)
		os.Exit(1)
	}
	pc, ok := findProc(cfg, name)
	if !ok {
		fmt.Fprintf(os.Stderr, "supervise: no server or tunnel named %q\n", name)
		os.Exit(1)
	}

	release, err := acquireLock(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "supervise: %v\n", err)
		os.Exit(1)
	}
	_ = clearStop(name)

	// os.Exit skips deferred calls, so the lock is let go of by hand: by run,
	// before it writes the final state, so whoever waits on that state can
	// lock the entry at once, or here when run returns before that.
	s := &supervisor{cfg: pc, unlock: release}
	code := s.run()
	release()
	os.Exit(code)
}

type supervisor struct {
	cfg    ProcConfig
	log    *os.File
	unlock func()

	mu       sync.Mutex
	st       State
	stopping bool
}

func (s *supervisor) run() int {
	name := s.cfg.Name

	log, err := openLog(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "supervise: %v\n", err)
		return 1
	}
	s.log = log
	defer s.log.Close()

	s.st = State{
		Name:          name,
		Cmd:           s.cfg.Cmd,
		Dir:           s.cfg.Dir,
		Port:          s.cfg.Port,
		Status:        stRunning,
		SupervisorPID: os.Getpid(),
		StartedAt:     time.Now(),
	}

	c := newShellCommand(s.cfg.Cmd) // sh -c or cmd /C, in its own process group
	if s.cfg.Dir != "" {
		c.Dir = expandHome(s.cfg.Dir)
	}
	c.Env = append(os.Environ(),
		"PATH="+childPath(),
		"NO_COLOR=1",
		"FORCE_COLOR=0",
		"DOTNET_CLI_TELEMETRY_OPTOUT=1",
	)
	// If a grandchild keeps the pipe open after the main process dies, give up on it.
	c.WaitDelay = 2 * time.Second

	pr, pw := io.Pipe()
	c.Stdout = pw
	c.Stderr = pw

	if err := c.Start(); err != nil {
		pw.Close()
		s.writeLine(fmt.Sprintf("── %s  could not start: %v", time.Now().Format("15:04:05"), err))
		s.st.Status = stFailed
		s.st.ExitMsg = err.Error()
		s.unlock()
		_ = writeState(s.st)
		return 1
	}

	s.st.PID = c.Process.Pid
	_ = writeState(s.st)
	s.writeLine(fmt.Sprintf("── %s  started pid %d: %s", time.Now().Format("15:04:05"), c.Process.Pid, s.cfg.Cmd))

	done := make(chan struct{})
	go s.readLoop(pr)
	go s.watchStop(c.Process.Pid, done)

	err = c.Wait()
	pw.Close()
	close(done)

	s.mu.Lock()
	wasStopping := s.stopping
	s.mu.Unlock()

	switch {
	case err == nil:
		s.st.Status = stStopped
		s.st.ExitMsg = ""
		s.writeLine(fmt.Sprintf("── %s  exited normally", time.Now().Format("15:04:05")))
	case wasStopping:
		s.st.Status = stStopped
		s.st.ExitMsg = ""
		s.writeLine(fmt.Sprintf("── %s  stopped", time.Now().Format("15:04:05")))
	default:
		s.st.Status = stFailed
		s.st.ExitMsg = err.Error()
		s.writeLine(fmt.Sprintf("── %s  exited: %v", time.Now().Format("15:04:05"), err))
	}
	s.st.PID = 0
	// A tunnel's public URL dies with it; keeping it would let "bryter url"
	// hand out an address that no longer forwards anywhere.
	s.st.URL = ""
	// Done with the stop file and the lock before the final state is written:
	// a restart starts the next supervisor as soon as it reads that state.
	_ = clearStop(s.cfg.Name)
	s.unlock()
	_ = writeState(s.st)
	return 0
}

func (s *supervisor) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		s.writeLine(sc.Text())
	}
}

// writeLine appends one sanitised line to the log file and, when the line
// carries an ngrok URL, records it in the state file.
func (s *supervisor) writeLine(line string) {
	line = sanitizeLogLine(line)

	s.mu.Lock()
	_, _ = s.log.WriteString(line + "\n")
	url := ""
	if m := ngrokURLRe.FindStringSubmatch(line); m != nil && m[1] != s.st.URL {
		s.st.URL = m[1]
		url = m[1]
	}
	st := s.st
	s.mu.Unlock()

	if url != "" {
		_ = writeState(st)
	}
}

// watchStop ends the child when a stop is requested, either through the entry's
// stop file (what "bryter down" writes) or a signal sent to the supervisor.
func (s *supervisor) watchStop(pid int, done <-chan struct{}) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	t := time.NewTicker(stopFilePoll)
	defer t.Stop()

	for {
		timeout := stopTimeout
		select {
		case <-done:
			return
		case <-sig:
		case <-t.C:
			d, asked := stopRequest(s.cfg.Name)
			if !asked {
				continue
			}
			timeout = d
		}
		s.stop(pid, timeout, done)
		return
	}
}

func (s *supervisor) stop(pid int, timeout time.Duration, done <-chan struct{}) {
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return
	}
	s.stopping = true
	s.st.Status = stStopping
	st := s.st
	s.mu.Unlock()
	_ = writeState(st)

	s.writeLine(fmt.Sprintf("── %s  stopping (pid %d)", time.Now().Format("15:04:05"), pid))
	terminateGroup(pid)
	select {
	case <-done:
		return
	case <-time.After(timeout):
	}
	s.writeLine(fmt.Sprintf("── %s  still alive after %s, killing", time.Now().Format("15:04:05"), timeout))
	killGroup(pid)
}

// ── lock ───────────────────────────────────────────────────────────────────

// acquireLock makes sure only one supervisor attends an entry. The lock file
// holds the owner's pid so a lock left behind by a killed supervisor can be
// told apart from a live one. Only the first call to the returned func
// removes the lock, so a later one can't remove the next supervisor's.
func acquireLock(name string) (func(), error) {
	p := lockPath(name)
	if p == "" {
		return nil, fmt.Errorf("no state directory")
	}
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			var once sync.Once
			return func() { once.Do(func() { _ = os.Remove(p) }) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		data, readErr := os.ReadFile(p)
		if readErr == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && pidAlive(pid) {
				return nil, fmt.Errorf("%s is already supervised by pid %d", name, pid)
			}
		}
		_ = os.Remove(p) // stale lock from a supervisor that was killed
	}
	return nil, fmt.Errorf("could not lock %s", name)
}

// findProc looks an entry up by its exact configured name.
func findProc(cfg *Config, name string) (ProcConfig, bool) {
	for _, list := range [][]ProcConfig{cfg.Servers, cfg.Tunnels} {
		for _, pc := range list {
			if pc.Name == name {
				return pc, true
			}
		}
	}
	return ProcConfig{}, false
}
