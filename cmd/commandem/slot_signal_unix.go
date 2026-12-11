//go:build !windows

package main

import "syscall"

// signalPID sends SIGTERM, or SIGKILL when force is set, to pid.
func signalPID(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(pid, sig)
}
