//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// matrixSpawnRefresh starts the detached refresh: its own session, no stdio,
// this binary running `sessions --graph --all --json` with the origin in its
// environment so the refresh journal records who asked. A test binary never
// re-executes itself; tests replace this variable.
var matrixSpawnRefresh = func(origin string) bool {
	exe, err := os.Executable()
	if err != nil || strings.HasSuffix(exe, ".test") {
		return false
	}
	cmd := exec.Command(exe, "sessions", "--graph", "--all", "--json")
	cmd.Env = append(os.Environ(), matrixRefreshOriginEnv+"="+origin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return false
	}
	_ = cmd.Process.Release()
	return true
}
