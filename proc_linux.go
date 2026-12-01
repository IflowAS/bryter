//go:build linux

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// listeningPIDs finds processes with a LISTEN socket on port by joining
// /proc/net/tcp{,6} socket inodes against /proc/*/fd. Only works for processes
// we are allowed to inspect, which is exactly the set we could kill anyway.
func listeningPIDs(port int) ([]int, error) {
	inodes := map[string]bool{}
	want := fmt.Sprintf("%04X", port)
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 || fields[3] != "0A" { // 0A = LISTEN
				continue
			}
			if i := strings.LastIndexByte(fields[1], ':'); i >= 0 && fields[1][i+1:] == want {
				inodes["socket:["+fields[9]+"]"] = true
			}
		}
	}
	if len(inodes) == 0 {
		return nil, nil
	}

	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, d := range procs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		fds, err := os.ReadDir("/proc/" + d.Name() + "/fd")
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink("/proc/" + d.Name() + "/fd/" + fd.Name())
			if err == nil && inodes[target] {
				pids = append(pids, pid)
				break
			}
		}
	}
	return pids, nil
}
