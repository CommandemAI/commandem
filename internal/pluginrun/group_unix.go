//go:build !windows

package pluginrun

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

func setGroup(cmd *exec.Cmd) func() {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true

	input, ok := cmd.Stdin.(*os.File)
	if !ok {
		return nil
	}
	fd := int(input.Fd())
	parent, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil || parent != unix.Getpgrp() {
		return nil
	}

	// A command launched from a foreground terminal must still be able to
	// read it after we give the child its own process group.
	cmd.SysProcAttr.Foreground = true
	cmd.SysProcAttr.Ctty = fd
	return func() {
		current, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
		if err != nil || cmd.Process == nil || current != cmd.Process.Pid {
			return
		}
		// Reclaiming the terminal from the background would stop the caller
		// with SIGTTOU. This path runs only for a foreground CLI invocation.
		if !signal.Ignored(syscall.SIGTTOU) {
			signal.Ignore(syscall.SIGTTOU)
			defer signal.Reset(syscall.SIGTTOU)
		}
		_ = unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, parent)
	}
}

// signalGroup signals the plugin's whole process group (the plugin is the
// group leader, so the group id is its pid).
func signalGroup(cmd *exec.Cmd, kill bool) {
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-cmd.Process.Pid, sig)
}
