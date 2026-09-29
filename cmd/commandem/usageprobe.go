package main

// The usage-refresh harvester, now the FALLBACK path -- read the next
// paragraph before reaching for it.
//
// SUPERSEDED PREMISE (2026-09-08). This existed because exact subscription
// usage was exposed ONLY to an interactive-terminal statusLine and never
// headlessly (phase 159 measured 0/681 headless events carrying it). That was
// true when measured and is FALSE now: re-probing claude 2.1.263 showed
// headless `rate_limit_event` carries `unifiedWindows` with per-window
// `utilization`, so the ordinary chat proxy harvests usage on every turn
// (agents.PersistRealUsage). That is the primary source -- continuous, free,
// and requiring nothing of the user.
//
// This PTY probe is kept because it is the only harvester that works when no
// chat turn has run yet (a cold cache, or a claude old enough to predate
// unifiedWindows). It costs a forced Haiku turn, so it is the second choice.
// The lesson is the standing one about external contracts: a measured "the CLI
// cannot do X" is a fact about a VERSION, not a permanent property -- this one
// silently became wrong and left the numbers ten days stale.
//
// How it works: run a BRIEF interactive claude session ourselves, under a
// pseudo-terminal, in a dedicated pre-trusted probe directory, and let its
// statusLine (`commandem statusline`) cache the rate_limits the same way a real
// terminal session would.
//
// Validated end to end (2026-08-23): an empty probe dir avoids the MCP +
// CLAUDE.md onboarding prompts, leaving only the one-time folder-trust dialog
// (which claude then persists), so a single accept + one minimal turn harvests
// five_hour + seven_day used_percentage into claude_usage.json.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/support"
)

var (
	usageProbeTrustDelay  = 5 * time.Second
	usageProbePromptDelay = 3 * time.Second
	usageProbePollEvery   = time.Second
)

// pctOf is the nil-safe used_percentage of a harvested window.
func pctOf(w *claudeRealWindow) float64 {
	if w == nil {
		return 0
	}
	return w.UsedPercentage
}

// usageProbeDir is the dedicated cwd for the harvest session: empty (no
// CLAUDE.md, no .mcp.json) so claude shows no onboarding prompt beyond the
// one-time trust dialog it then remembers.
func usageProbeDir() string { return filepath.Join(support.Dir(), "usage-probe") }

// refreshClaudeUsage runs one brief interactive claude turn under a PTY to
// harvest the exact subscription usage, then returns the freshly-cached value.
// It COSTS one minimal Haiku turn (negligible on a subscription; disclosed by
// the caller). timeout bounds the whole attempt.
//
// Isolation is load-bearing: the child runs in its OWN process group (Setpgid)
// and is stopped by killing that group only -- it never signals other claude
// processes (the interactive chat, this very agent). We drive `/usr/bin/script`
// (a system PTY allocator -- dep-free) because the statusLine renders only when
// claude believes it is on a terminal.
func refreshClaudeUsage(timeout time.Duration) (*claudeRealUsage, error) {
	return refreshClaudeUsageForAccount(timeout, "default", "")
}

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

func usageProbeShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
