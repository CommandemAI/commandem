//go:build windows

package verifier

import "os/exec"

func setProcessGroup(*exec.Cmd) {}

func exitSignaled(*exec.ExitError) bool { return false }
