package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Processes started by "bryter up" — or from the TUI — outlive the command
// that launched them, so their bookkeeping lives on disk instead of in memory:
// per entry one JSON state file and one log file, written by the supervisor in
// supervise.go and read by the TUI and the CLI.

const (
	// Status values as stored in the state file.
	stRunning  = "running"
	stStopping = "stopping"
	stStopped  = "stopped"
	stFailed   = "failed"

	maxLogBytes  = 4 << 20 // a log file larger than this is truncated at start
	tailBytes    = 1 << 20 // how far back the first log tail reads
	statePoll    = 50 * time.Millisecond
	stopFilePoll = 150 * time.Millisecond
)

type State struct {
	Name          string    `json:"name"`
	Cmd           string    `json:"cmd"`
	Dir           string    `json:"dir,omitempty"`
	Port          int       `json:"port,omitempty"`
	Status        string    `json:"status"`
	SupervisorPID int       `json:"supervisor_pid"`
	PID           int       `json:"pid"`
	StartedAt     time.Time `json:"started_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	ExitMsg       string    `json:"exit_msg,omitempty"`
	URL           string    `json:"url,omitempty"`
}

// live reports whether a supervisor should still be attending this entry.
func (s State) live() bool { return s.Status == stRunning || s.Status == stStopping }

var stateDirOnce struct {
	sync.Once
	dir string
	err error
}

// stateDir is .bryter beside a project config, so each project has its own
// processes and logs. For the user config it is ~/.cache/bryter on Linux,
// ~/Library/Caches/bryter on macOS and %LocalAppData%\bryter on Windows.
func stateDir() (string, error) {
	stateDirOnce.Do(func() {
		var dir string
		if path, err := configPath(); err == nil && isProjectConfig(path) {
			dir = filepath.Join(filepath.Dir(path), ".bryter")
		} else {
			base, err := os.UserCacheDir()
			if err != nil {
				stateDirOnce.err = err
				return
			}
			dir = filepath.Join(base, "bryter")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			stateDirOnce.err = err
			return
		}
		stateDirOnce.dir = dir
	})
	return stateDirOnce.dir, stateDirOnce.err
}

// safeName keeps a config name usable as a filename on every platform.
func safeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func statePath(name string) string { return procPath(name, ".json") }
func logPath(name string) string   { return procPath(name, ".log") }
func stopPath(name string) string  { return procPath(name, ".stop") }
func lockPath(name string) string  { return procPath(name, ".lock") }

func procPath(name, ext string) string {
	dir, err := stateDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, safeName(name)+ext)
}

// loadState returns the recorded state, reconciled against reality: an entry
// whose supervisor is gone was killed without getting to write its result.
func loadState(name string) State {
	st, err := readState(name)
	if err != nil {
		return State{Name: name, Status: stStopped}
	}
	if st.live() && !pidAlive(st.SupervisorPID) {
		st.Status = stFailed
		if st.ExitMsg == "" {
			st.ExitMsg = "supervisor died without recording an exit"
		}
	}
	return st
}

func readState(name string) (State, error) {
	var st State
	p := statePath(name)
	if p == "" {
		return st, fmt.Errorf("no state directory")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, err
	}
	if st.Status == "" {
		st.Status = stStopped
	}
	return st, nil
}

// writeState replaces the state file atomically, so a concurrent reader either
// sees the previous contents or the new ones, never a half-written file.
func writeState(st State) error {
	st.UpdatedAt = time.Now()
	p := statePath(st.Name)
	if p == "" {
		return fmt.Errorf("no state directory")
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ── stop requests ──────────────────────────────────────────────────────────

// A stop is asked for by creating a file the supervisor polls, rather than by
// signalling it: on Windows a console control event only reaches processes that
// share the sender's console, which a detached supervisor never does.

// requestStop asks the supervisor to end the process, giving it the grace
// period to allow before the stop turns forceful.
func requestStop(name string, timeout time.Duration) error {
	p := stopPath(name)
	if p == "" {
		return fmt.Errorf("no state directory")
	}
	return os.WriteFile(p, []byte(strconv.Itoa(int(timeout.Seconds()))+"\n"), 0o644)
}

// stopRequest reports whether a stop was asked for, and with what grace period.
func stopRequest(name string) (time.Duration, bool) {
	p := stopPath(name)
	if p == "" {
		return 0, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return 0, false
	}
	if secs, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, true
	}
	return stopTimeout, true
}

func clearStop(name string) error {
	p := stopPath(name)
	if p == "" {
		return nil
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ── logs ───────────────────────────────────────────────────────────────────

// openLog opens the log file for appending, truncating it first if previous
// runs have let it grow past maxLogBytes.
func openLog(name string) (*os.File, error) {
	p := logPath(name)
	if p == "" {
		return nil, fmt.Errorf("no state directory")
	}
	if fi, err := os.Stat(p); err == nil && fi.Size() > maxLogBytes {
		_ = os.Truncate(p, 0)
	}
	return os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// appendLog adds one line to a log from outside the supervisor, for notes about
// a process bryter is not currently running.
func appendLog(name, line string) {
	f, err := openLog(name)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

func truncateLog(name string) {
	if p := logPath(name); p != "" {
		_ = os.Truncate(p, 0)
	}
}

// tailLog reads the log from offset `from` onwards and returns the complete
// lines found plus the offset to continue from. `reset` reports that the file
// shrank — it was cleared or rotated — so the caller should drop what it had.
// A `from` of 0 starts at most tailBytes from the end.
func tailLog(name string, from int64) (lines []string, next int64, reset bool) {
	p := logPath(name)
	if p == "" {
		return nil, from, false
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, from > 0
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, from, false
	}
	size := fi.Size()
	if size < from {
		from, reset = 0, true
	}
	seeked := false
	if from == 0 && size > tailBytes {
		from, seeked = size-tailBytes, true
	}
	if size == from {
		return nil, from, reset
	}

	buf := make([]byte, size-from)
	n, _ := f.ReadAt(buf, from)
	if n == 0 {
		return nil, from, reset
	}
	buf = buf[:n]

	// Keep any trailing partial line for the next call.
	end := strings.LastIndexByte(string(buf), '\n')
	if end < 0 {
		return nil, from, reset
	}
	lines = strings.Split(string(buf[:end]), "\n")
	next = from + int64(end) + 1

	// Seeking into the middle of the file lands mid-line; drop that fragment.
	if seeked && len(lines) > 0 {
		lines = lines[1:]
	}
	return lines, next, reset
}
