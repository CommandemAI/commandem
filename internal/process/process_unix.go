//go:build !windows

// Package process owns platform process operations needed by the CLI.
package process

import "syscall"

func Signal(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }
