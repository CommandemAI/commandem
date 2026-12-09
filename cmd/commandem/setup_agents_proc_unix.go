//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// detachFromTerminal gives the installer its own session so it has no
// controlling terminal to prompt on.
func detachFromTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
