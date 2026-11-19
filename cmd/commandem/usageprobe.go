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
	"fmt"
	"path/filepath"
	"strings"
	"time"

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

// harvestedUsageSummary renders only the windows a report actually carries.
// An absent window (a weekly-only plan has no 5h window) is omitted, never
// printed as 0%; a genuinely reported 0% still prints.
func harvestedUsageSummary(u *claudeRealUsage) string {
	var parts []string
	if u != nil && u.FiveHour != nil {
		parts = append(parts, fmt.Sprintf("5h %.0f%%", u.FiveHour.UsedPercentage))
	}
	if u != nil && u.SevenDay != nil {
		parts = append(parts, fmt.Sprintf("7d %.0f%%", u.SevenDay.UsedPercentage))
	}
	if len(parts) == 0 {
		return "no windows reported"
	}
	return strings.Join(parts, ", ")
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

func usageProbeShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
