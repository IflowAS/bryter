//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// newShellCommand runs cmd via "cmd /C" in a new console process group, so a
// Ctrl+Break can be sent to the whole tree. The command line is passed verbatim
// (CmdLine) to sidestep cmd.exe's quote-stripping rules for /C "...".
func newShellCommand(cmd string) *exec.Cmd {
	c := exec.Command("cmd")
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       "cmd /C " + expandTildes(cmd),
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	return c
}

// terminateGroup sends Ctrl+Break to the process group, which dotnet, node and
// ngrok all treat as a graceful shutdown request.
func terminateGroup(pid int) {
	_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(pid))
}

// killGroup ends the process and everything it spawned.
func killGroup(pid int) { taskkill(pid) }

// Windows has no signal for a graceful stop of a process outside our console,
// and taskkill without /F cannot end console programs, so takeover is forceful.
func terminatePID(pid int) { taskkill(pid) }
func killPID(pid int)      { taskkill(pid) }

func taskkill(pid int) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

var tildeRe = regexp.MustCompile(`(^|\s)~(/[^\s"]*)?`)

// expandTildes replaces ~ and ~/path at the start of each token with the user's
// profile directory, since cmd.exe does not do it. A result containing spaces
// is quoted.
func expandTildes(cmd string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return cmd
	}
	return tildeRe.ReplaceAllStringFunc(cmd, func(m string) string {
		sub := tildeRe.FindStringSubmatch(m)
		p := filepath.Join(home, filepath.FromSlash(sub[2]))
		if strings.ContainsAny(p, " \t") {
			p = `"` + p + `"`
		}
		return sub[1] + p
	})
}

// listeningPIDs parses "netstat -ano" for LISTENING sockets on port.
// Lines look like:  TCP    0.0.0.0:8989    0.0.0.0:0    LISTENING    1234
func listeningPIDs(port int) ([]int, error) {
	out, err := exec.Command("netstat", "-ano", "-p", "tcp").Output()
	if err != nil {
		return nil, fmt.Errorf("netstat: %w", err)
	}
	if out6, err := exec.Command("netstat", "-ano", "-p", "tcpv6").Output(); err == nil {
		out = append(out, out6...)
	}
	want := ":" + strconv.Itoa(port)
	seen := map[int]bool{}
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "TCP" || f[3] != "LISTENING" || !strings.HasSuffix(f[1], want) {
			continue
		}
		if pid, err := strconv.Atoi(f[4]); err == nil && pid > 0 && !seen[pid] {
			seen[pid] = true
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// detachedCommand builds a command that outlives us. CREATE_NO_WINDOW keeps the
// supervisor's console off screen while still giving it one, which it needs in
// order to send a Ctrl+Break to the process group of the command it runs.
func detachedCommand(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
	return c
}

var (
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	user32           = windows.NewLazySystemDLL("user32.dll")
	procGetConsoleCP = kernel32.NewProc("GetConsoleCP")
	procAllocConsole = kernel32.NewProc("AllocConsole")
	procGetConsoleWn = kernel32.NewProc("GetConsoleWindow")
	procShowWindow   = user32.NewProc("ShowWindow")
)

const swHide = 0

// prepareSupervisor makes sure the supervisor has a console. Without one,
// GenerateConsoleCtrlEvent cannot reach the process group of the command we
// run, and every stop would have to be a forceful taskkill. Any console we have
// to allocate ourselves is hidden straight away.
func prepareSupervisor() {
	if cp, _, _ := procGetConsoleCP.Call(); cp != 0 {
		return
	}
	if ok, _, _ := procAllocConsole.Call(); ok == 0 {
		return
	}
	if hwnd, _, _ := procGetConsoleWn.Call(); hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, uintptr(swHide))
	}
}

// pidAlive reports whether a process still exists.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
