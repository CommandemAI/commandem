//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// slotDetachAttrs puts the detached job in its own session: no controlling
// terminal and its own process group, so tearing down the caller's group or
// closing its terminal cannot reach it.
func slotDetachAttrs(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
