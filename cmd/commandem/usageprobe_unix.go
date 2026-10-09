//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/claudebin"
)

// refreshClaudeUsageForAccount is the legacy PTY fallback for one exact
// Profile. The headless harvester is preferred; this path still must preserve
// Profile identity when an older Claude CLI omits unifiedWindows.
func refreshClaudeUsageForAccount(timeout time.Duration, account, agentHome string) (*claudeRealUsage, error) {
	probe := usageProbeDir()
	if err := os.MkdirAll(probe, 0o755); err != nil {
		return nil, fmt.Errorf("probe dir: %w", err)
	}

	// The captured_at we must BEAT to know the harvest is fresh (not a stale
	// prior cache).
	before := ""
	if u := loadClaudeRealUsageForAccount(account); u != nil {
		before = u.CapturedAt
	}

	// `script -q /dev/null claude ...`: script gives claude a PTY and copies our
	// stdin into it. --model haiku keeps the forced turn as cheap as possible.
	claudePath := claudebin.Path()
	if claudePath == "" {
		return nil, fmt.Errorf("spawn claude: %s", claudebin.NotFoundMsg)
	}
	// A newly-created Profile has no settings yet. Supply the statusLine for
	// this probe explicitly so the fallback does not depend on a preconfigured
	// profile-local settings.json. Claude merges --settings for this process.
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve commandem for statusline: %w", err)
	}
	settings, err := os.CreateTemp(probe, "statusline-settings-*.json")
	if err != nil {
		return nil, fmt.Errorf("create probe settings: %w", err)
	}
	settingsPath := settings.Name()
	defer os.Remove(settingsPath)
	payload := struct {
		StatusLine struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}{}
	payload.StatusLine.Type = "command"
	payload.StatusLine.Command = usageProbeShellQuote(self) + " statusline"
	if err := json.NewEncoder(settings).Encode(payload); err != nil {
		_ = settings.Close()
		return nil, fmt.Errorf("write probe settings: %w", err)
	}
	if err := settings.Close(); err != nil {
		return nil, fmt.Errorf("close probe settings: %w", err)
	}
	cmd := exec.Command("/usr/bin/script", "-q", "/dev/null",
		claudePath, "--model", "haiku", "--settings", settingsPath)
	cmd.Dir = probe
	cmd.Env = claudebin.CleanEnvAt(agentHome)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("spawn claude: %w", err)
	}
	pgid := cmd.Process.Pid // == process-group id (Setpgid)

	// Drive the TUI on a timer (it has no machine handshake to await): accept
	// the one-time trust dialog with Enter (a no-op empty submit on later runs
	// once trust is remembered), then send a minimal prompt to force ONE API
	// response -- which is what makes claude re-render the statusLine WITH
	// rate_limits. stdin stays open; we stop the group once harvested.
	go func() {
		time.Sleep(usageProbeTrustDelay)
		_, _ = io.WriteString(stdin, "\r")
		time.Sleep(usageProbePromptDelay)
		_, _ = io.WriteString(stdin, "reply with only the word ok\r")
	}()

	// Poll the cache for a fresh capture; stop as soon as it lands.
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(usageProbePollEvery)
	defer ticker.Stop()
	var got *claudeRealUsage
	for time.Now().Before(deadline) {
		<-ticker.C
		if u := loadClaudeRealUsageForAccount(account); u != nil && u.CapturedAt != before {
			got = u
			break
		}
	}

	// Stop ONLY our process group (negative pid == the group), then reap.
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	_ = cmd.Wait()

	if got == nil {
		return nil, fmt.Errorf(
			"no fresh usage within %s -- the turn may not have completed "+
				"(claude logged out? probe dir untrusted?); run `claude` once in a terminal to check",
			timeout)
	}
	return got, nil
}
