//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// spawnUsageRefresh starts the detached refresh; it is never waited on.
func spawnUsageRefresh(account string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if account == "" {
		account = "default"
	}
	c := exec.Command(self, "usage", "--account", account, "--refresh")
	c.Stdout, c.Stderr, c.Stdin = nil, nil, nil
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("usage refresh spawn: %w", err)
	}
	return nil
}
