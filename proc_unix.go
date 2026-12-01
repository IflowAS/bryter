//go:build !windows

package main

import (
	"errors"
	"os/exec"
	"syscall"
)

// newShellCommand runs cmd via sh -c in its own process group, so stopping it
// can take the whole tree (dotnet/npm spawn children) with it.
func newShellCommand(cmd string) *exec.Cmd {
	c := exec.Command("sh", "-c", cmd)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c
}

// terminateGroup asks the whole process group to exit (SIGTERM).
func terminateGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }

// killGroup forcibly ends the whole process group (SIGKILL).
func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// terminatePID / killPID target a single process we did not start (takeover).
func terminatePID(pid int) { _ = syscall.Kill(pid, syscall.SIGTERM) }
func killPID(pid int)      { _ = syscall.Kill(pid, syscall.SIGKILL) }

// detachedCommand builds a command that outlives us: Setsid gives it its own
// session, so it has no controlling terminal and is not in our process group.
func detachedCommand(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c
}

// prepareSupervisor is where a detached supervisor sets itself up. Setsid has
// already done everything that is needed here.
func prepareSupervisor() {}

// pidAlive reports whether a process still exists. EPERM means it exists but
// belongs to someone else, which still counts.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
