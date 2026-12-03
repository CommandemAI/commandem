//go:build windows

package stashguard

import "os/exec"

// detachProcess is a no-op on Windows; the post-push install is macOS-focused.
func detachProcess(cmd *exec.Cmd) {}
