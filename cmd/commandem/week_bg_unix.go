//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// weekSpawnRefresh starts the detached background cache refresh: its own
// session, no stdio, the same binary with weekBackgroundEnv set. It never
// blocks or errors. A test binary never re-executes itself.
var weekSpawnRefresh = func() {
	exe, err := os.Executable()
	if err != nil || strings.HasSuffix(exe, ".test") {
		return
	}
	cmd := exec.Command(exe, "week", "--json")
	cmd.Env = append(os.Environ(), weekBackgroundEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return
	}
	_ = cmd.Process.Release()
}
