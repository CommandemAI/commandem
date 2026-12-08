//go:build windows

package pluginrun

import "os/exec"

func setGroup(*exec.Cmd) func() { return nil }

// signalGroup kills the plugin process; Windows has no POSIX group signal.
func signalGroup(cmd *exec.Cmd, kill bool) { _ = cmd.Process.Kill() }
