//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func maybeAutoRefreshUsage(account string) {
	p, err := support.LoadPreferences()
	if err != nil {
		return
	}
	capturedAt := ""
	if real := loadClaudeRealUsageForAccount(account); real != nil {
		capturedAt = real.CapturedAt
	}
	stamp := usageRefreshAttemptPath(account)
	lastAttempt := ""
	if b, e := os.ReadFile(stamp); e == nil {
		lastAttempt = strings.TrimSpace(string(b))
	}
	stale, cooldown := usageRefreshEvery(p.UsageRefreshInterval)
	if !shouldAutoRefreshUsageEvery(p.UsageAutoRefresh, capturedAt, lastAttempt, time.Now(), stale, cooldown) {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	// Stamp BEFORE the spawn so repeated failures still respect the cooldown.
	if err := store.WriteAtomic(stamp, []byte(time.Now().UTC().Format(time.RFC3339)), 0o644); err != nil {
		return
	}
	c := exec.Command(self, "usage", "--account", account, "--refresh")
	c.Stdout, c.Stderr, c.Stdin = nil, nil, nil
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // detach: outlive this call
	_ = c.Start()                                       // fire-and-forget; never Wait
}
