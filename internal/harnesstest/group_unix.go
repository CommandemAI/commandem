//go:build !windows

package harnesstest

import (
	"os/exec"
	"syscall"
)

// setGroup puts the child in its own process group so a wall-cap kill also
// reaches what its shell tool started (sleep, a backgrounded child).
func setGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
