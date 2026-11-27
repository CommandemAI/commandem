//go:build linux

package main

import "golang.org/x/sys/unix"

// waitProbeLeaderExit blocks until pid has exited without reaping it
// (waitid with WEXITED|WNOWAIT leaves the zombie, so its pid and process group
// id cannot be reused).
func waitProbeLeaderExit(pid int) {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err == unix.EINTR {
			continue
		}
		return
	}
}
