//go:build !windows

package stashguard

import (
	"os/exec"
	"syscall"
)

// detachProcess starts the install in its own session so it outlives the push.
func detachProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
