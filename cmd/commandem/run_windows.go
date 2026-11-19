//go:build windows

package main

import (
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func startDetachedRun(cfg *registry.ProjectConfig, command string) (int, string, error) {
	return 0, "", fmt.Errorf("detached shell run: not supported on Windows yet")
}
func detachSelf(args []string) (int, string, error) {
	return 0, "", fmt.Errorf("detached CLI session: not supported on Windows yet")
}
func refreshClaudeUsageForAccount(timeout time.Duration, account, agentHome string) (*claudeRealUsage, error) {
	return nil, fmt.Errorf("interactive usage probe PTY and process-group cleanup: not supported on Windows yet")
}
func maybeAutoRefreshUsage(account string) {
	fmt.Fprintln(os.Stderr, "commandem: background usage refresh not supported on Windows yet")
}
func maybeAutoSyncRoadmap(wd, project string, missions []registry.Mission, afterMutation bool) {
	fmt.Fprintln(os.Stderr, "commandem: background roadmap sync not supported on Windows yet; use explicit sync")
}
