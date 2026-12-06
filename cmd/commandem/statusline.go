package main

// `commandem statusline` is a Claude Code statusLine provider. The user sets
// it in ~/.claude/settings.json:
//
//	"statusLine": { "type": "command", "command": "commandem statusline" }
//
// Claude Code then invokes it on every status-line render, passing the
// session context as JSON on stdin. That payload is the ONLY place the
// real Claude subscription usage is exposed to a program: a `rate_limits`
// object with five_hour / seven_day used_percentage (present for
// subscribers after the first API response). The CLI has no `usage`
// subcommand and headless `/usage` returns only a generic line, so this
// documented extension point is how commandem gets ground-truth usage rather
// than its activity-derived estimate.
//
// The command does two things: (1) prints a compact status line to stdout
// (model + 5h/7d usage + cost) so it is worth using AS a status line, and
// (2) caches the rate_limits to claude_usage.json so the Usage view and
// the composer ring can show the REAL numbers. It must be fast and never
// fail the render: any error degrades to a minimal line, exit 0.

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// statusLineInput is the subset of Claude Code's statusLine stdin payload
// commandem reads. Decoded leniently (all optional); unknown fields ignored.
type statusLineInput struct {
	Model struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Cost struct {
		TotalCostUSD float64 `json:"total_cost_usd"`
	} `json:"cost"`
	// Kept raw: the sub-shape (five_hour/seven_day/..., used_percentage,
	// resets_at, status) is an external contract we pass through verbatim so
	// the cache survives Claude adding window types or fields. nil/absent for
	// non-subscribers or before the first API response.
	RateLimits json.RawMessage `json:"rate_limits"`
}

// ClaudeUsageCacheVersion is the on-disk schema for claude_usage.json.
const claudeUsageCacheVersion = 2

type claudeUsageCache struct {
	SchemaVersion int             `json:"schema_version"`
	CapturedAt    string          `json:"captured_at"` // RFC3339 UTC
	Profile       string          `json:"profile"`
	Model         string          `json:"model,omitempty"`
	RateLimits    json.RawMessage `json:"rate_limits,omitempty"`
}

// claudeUsageCachePath is where the real-usage cache lives, next to the
// other commandem state. The Swift Usage view + composer ring read it.
func claudeUsageCachePath() string {
	return agents.ClaudeRealUsagePath(agentaccount.DefaultName)
}

func claudeUsageCachePathForAccount(account string) string {
	return agents.ClaudeRealUsagePath(account)
}

// currentClaudeUsageAccount maps Claude's selected config root back to a
// Commandem profile name. An unregistered inherited root remains explicitly
// unbound so it cannot contaminate the shared default quota cache.
func currentClaudeUsageAccount() string {
	if account, ok := agents.ResolveClaudeUsageAccount(agentaccount.DefaultName, os.Getenv("CLAUDE_CONFIG_DIR")); ok {
		return account
	}
	return accountSourceEnv
}

func cmdStatusline(args []string) int {
	fs := flag.NewFlagSet("statusline", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: commandem statusline")
		fmt.Fprintln(fs.Output(),
			"  A Claude Code statusLine provider: reads the session JSON on stdin,")
		fmt.Fprintln(fs.Output(),
			"  prints a compact status line, and caches the real subscription usage")
		fmt.Fprintln(fs.Output(),
			"  (rate_limits) so commandem can show ground-truth numbers. Set it with:")
		fmt.Fprintln(fs.Output(),
			"    \"statusLine\": {\"type\":\"command\",\"command\":\"commandem statusline\"}")
		fmt.Fprintln(fs.Output(), "  in ~/.claude/settings.json.")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	// Never block the render: cap stdin and tolerate any decode failure.
	raw, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20)) // 1 MiB is ample
	var in statusLineInput
	_ = json.Unmarshal(raw, &in) // partial decode; zero values are safe

	// Cache the real usage when present (only subscribers, after the first
	// API response, get rate_limits).
	hasRL := len(in.RateLimits) > 0 && string(in.RateLimits) != "null"
	if hasRL {
		cacheClaudeStatusLineUsage(in)
	}
	// ALWAYS record that we were CALLED, separately from whether usage was
	// in the payload.
	//
	// Without this the two failure modes are indistinguishable: a missing
	// claude_usage.json means either "claude never invoked the status line"
	// or "it did, and the payload carried no rate_limits" -- and those have
	// completely different fixes (wire up the provider vs. wait for an API
	// response / not a subscriber). Diagnosing the owner's stale-usage
	// question, that was exactly the fork we could not resolve from disk.
	// One tiny file, no secrets, best-effort.
	_ = writeStatusLineSeen(in, hasRL)

	fmt.Println(formatStatusLine(in))
	return 0
}

func cacheClaudeStatusLineUsage(in statusLineInput) {
	if account := currentClaudeUsageAccount(); account != accountSourceEnv {
		_ = writeClaudeUsageCacheForAccount(in, account)
	}
}

// statusLineSeen is the invocation trace: proof of life for the provider,
// independent of whether the payload carried usage.
type statusLineSeen struct {
	SchemaVersion int    `json:"schema_version"`
	LastSeen      string `json:"last_seen"`       // RFC3339 UTC
	Count         int    `json:"count"`           // invocations since first trace
	HadRateLimits bool   `json:"had_rate_limits"` // on the LAST call
	RLCount       int    `json:"rl_count"`        // calls that carried usage
	Model         string `json:"model,omitempty"`
}

func statusLineSeenPath() string {
	return filepath.Join(support.Dir(), "claude_statusline_seen.json")
}

// writeStatusLineSeen bumps the trace. Read-modify-write on a tiny file, and
// deliberately NOT flock-guarded: several claude windows can render at once,
// a lost increment costs nothing, and blocking a status-line render to take a
// lock would be the wrong trade in the one code path that must never be slow.
func writeStatusLineSeen(in statusLineInput, hadRL bool) error {
	var s statusLineSeen
	if b, err := os.ReadFile(statusLineSeenPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	s.SchemaVersion = 1
	s.LastSeen = time.Now().UTC().Format(time.RFC3339)
	s.Count++
	s.HadRateLimits = hadRL
	if hadRL {
		s.RLCount++
	}
	if m := in.Model.DisplayName; m != "" {
		s.Model = m
	} else if in.Model.ID != "" {
		s.Model = in.Model.ID
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return store.WriteAtomic(statusLineSeenPath(), b, 0o644)
}

// writeClaudeUsageCache persists the real usage atomically. Errors are
// swallowed by the caller: a failed cache write must never break the render.
func writeClaudeUsageCache(in statusLineInput) error {
	return writeClaudeUsageCacheForAccount(in, agentaccount.DefaultName)
}

func writeClaudeUsageCacheForAccount(in statusLineInput, account string) error {
	resolved, ok := agents.ResolveClaudeUsageAccount(account, os.Getenv("CLAUDE_CONFIG_DIR"))
	if !ok {
		return fmt.Errorf("Claude usage cache identity is not a registered Profile")
	}
	account = resolved
	model := in.Model.DisplayName
	if model == "" {
		model = in.Model.ID
	}
	c := claudeUsageCache{
		SchemaVersion: claudeUsageCacheVersion,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
		Profile:       account,
		Model:         model,
		RateLimits:    in.RateLimits,
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return store.WriteAtomic(claudeUsageCachePathForAccount(account), b, 0o600)
}

// formatStatusLine renders the compact line shown in Claude Code's status
// bar: "<model> · 5h:N% · 7d:N% · $cost". Each segment is omitted when its
// data is absent, so it degrades cleanly for non-subscribers / cold start.
// windowToken renders a template window token: a reported percentage
// (including a genuine 0%) or "n/a" when the window is not reported.
func windowToken(p *float64) string {
	if p == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%%", *p)
}

func formatStatusLine(in statusLineInput) string {
	out := ""
	if name := in.Model.DisplayName; name != "" {
		out = name
	} else if in.Model.ID != "" {
		out = in.Model.ID
	}

	var rl struct {
		FiveHour *struct {
			UsedPercentage *float64 `json:"used_percentage"`
		} `json:"five_hour"`
		SevenDay *struct {
			UsedPercentage *float64 `json:"used_percentage"`
		} `json:"seven_day"`
	}
	if len(in.RateLimits) > 0 {
		_ = json.Unmarshal(in.RateLimits, &rl)
	}
	// five/seven are nil when the window (or its percentage) is not reported:
	// absent is neither 0% nor 100% (a weekly-only plan has no 5h window).
	var five, seven *float64
	if rl.FiveHour != nil {
		five = rl.FiveHour.UsedPercentage
	}
	if rl.SevenDay != nil {
		seven = rl.SevenDay.UsedPercentage
	}
	if five != nil && *five > 0 {
		out = appendSeg(out, fmt.Sprintf("5h:%.0f%%", *five))
	}
	if seven != nil && *seven > 0 {
		out = appendSeg(out, fmt.Sprintf("7d:%.0f%%", *seven))
	}
	if in.Cost.TotalCostUSD > 0 {
		out = appendSeg(out, fmt.Sprintf("$%.2f", in.Cost.TotalCostUSD))
	}
	if out == "" {
		return "polaris"
	}
	// statusline_format template (customizable-surfaces phase 2): when the
	// pref is set, it replaces the fixed segment layout. Tokens: {model}
	// {5h} {7d} {cost}. Unknown tokens pass through literally (typos are
	// visible, never silent). Empty pref keeps the shipped format.
	if prefs, err := support.LoadPreferences(); err == nil && prefs.StatuslineFormat != "" {
		tpl := prefs.StatuslineFormat
		model := ""
		if name := in.Model.DisplayName; name != "" {
			model = name
		} else {
			model = in.Model.ID
		}
		r := strings.NewReplacer(
			"{model}", model,
			"{5h}", windowToken(five),
			"{7d}", windowToken(seven),
			"{cost}", fmt.Sprintf("$%.2f", in.Cost.TotalCostUSD),
		)
		if t := strings.TrimSpace(r.Replace(tpl)); t != "" {
			return t
		}
	}
	return out
}

func appendSeg(base, seg string) string {
	if base == "" {
		return seg
	}
	return base + " · " + seg
}

// claudeRealWindow is one ground-truth usage window (5h / 7d / per-model
// weekly) from Claude Code's statusLine rate_limits payload.
// claudeRealWindow and claudeRealUsage live in internal/usagefleet.
type (
	claudeRealWindow = usagefleet.ClaudeWindow
	claudeRealUsage  = usagefleet.ClaudeUsage
)

// loadClaudeRealUsage reads the rate_limits cached by `commandem statusline`.
// Returns nil if absent/unreadable/empty -- the statusline isn't installed,
// hasn't fired since the last Claude Code render, or you're not a
// subscriber. Callers fall back to the activity estimate.
func loadClaudeRealUsage() *claudeRealUsage {
	return loadClaudeRealUsageForAccount(agentaccount.DefaultName)
}

// claudeLoginCachePath answers "one number per login" (owner decision
// 2026-11-30). Profiles signed in as the same account share one quota, so a
// capture written through any of them must be readable through all of them.
// Records stay per profile (additive, no new state); a reader picks the
// freshest captured_at among the profiles with the same sign-in fingerprint
// (agentaccount.SameAccountGroups, the source the fleet warning uses). Unknown
// identity never groups, so an unrelated profile keeps its own record.
func claudeLoginCachePath(account string) string {
	own := claudeUsageCachePathForAccount(account)
	name := strings.TrimSpace(account)
	if name == "" {
		name = agentaccount.DefaultName
	}
	groups, err := agentaccount.SameAccountGroups("claude")
	if err != nil {
		return own
	}
	// A credit-kind login has no subscription window and a subscription login
	// must not borrow its record: such members never share a capture. Read the
	// stored homes so a managed lane's CLAUDE_CONFIG_DIR cannot relabel default.
	creditKind := func(a string) bool {
		profiles, perr := agentaccount.StorageProfiles("claude")
		if perr != nil {
			return false
		}
		for _, p := range profiles {
			if strings.EqualFold(p.Name, a) {
				return agentaccount.ClaudeHomeBillingKind(p.Home) == agentaccount.BillingAPICredits
			}
		}
		return false
	}
	capturedAt := func(path string) time.Time {
		b, err := os.ReadFile(path)
		if err != nil {
			return time.Time{}
		}
		var c claudeUsageCache
		if json.Unmarshal(b, &c) != nil || len(c.RateLimits) == 0 {
			return time.Time{}
		}
		t, _ := time.Parse(time.RFC3339, c.CapturedAt)
		return t
	}
	for _, g := range groups {
		member := false
		for _, a := range g.Accounts {
			member = member || strings.EqualFold(a, name)
		}
		if !member {
			continue
		}
		best, bestAt := own, capturedAt(own)
		for _, a := range g.Accounts {
			if path := claudeUsageCachePathForAccount(a); path != own && !creditKind(a) {
				if at := capturedAt(path); at.After(bestAt) {
					best, bestAt = path, at
				}
			}
		}
		return best
	}
	return own
}

func loadClaudeRealUsageForAccount(account string) *claudeRealUsage {
	account = strings.TrimSpace(account)
	if account == "" {
		account = agentaccount.DefaultName
	}
	if profiles, err := agentaccount.StorageProfiles("claude"); err == nil {
		for _, p := range profiles {
			if strings.EqualFold(p.Name, account) && agentaccount.ClaudeHomeBillingKind(p.Home) == agentaccount.BillingAPICredits {
				return nil // credits, not a subscription: no 5h/7d window exists
			}
		}
	}
	b, err := os.ReadFile(claudeLoginCachePath(account))
	if err != nil {
		return nil
	}
	var c claudeUsageCache
	if json.Unmarshal(b, &c) != nil || len(c.RateLimits) == 0 {
		return nil
	}
	var rl struct {
		FiveHour       *claudeRealWindow `json:"five_hour"`
		SevenDay       *claudeRealWindow `json:"seven_day"`
		SevenDayOpus   *claudeRealWindow `json:"seven_day_opus"`
		SevenDaySonnet *claudeRealWindow `json:"seven_day_sonnet"`
	}
	if json.Unmarshal(c.RateLimits, &rl) != nil {
		return nil
	}
	// Drop any window whose reset has PASSED since the harvest: after a window
	// resets, its captured used_percentage is a pre-reset high that no longer
	// reflects reality (the 73%-shown-when-actually-27% bug). A window with no
	// resets_at (older harvest) is kept as-is -- we can only guard what we know.
	now := time.Now().Unix()
	fresh := func(w *claudeRealWindow) *claudeRealWindow {
		if w != nil && w.ResetsAt > 0 && now > w.ResetsAt {
			return nil
		}
		return w
	}
	rl.FiveHour = fresh(rl.FiveHour)
	rl.SevenDay = fresh(rl.SevenDay)
	rl.SevenDayOpus = fresh(rl.SevenDayOpus)
	rl.SevenDaySonnet = fresh(rl.SevenDaySonnet)
	if rl.FiveHour == nil && rl.SevenDay == nil {
		return nil
	}
	return &claudeRealUsage{
		CapturedAt:     c.CapturedAt,
		Model:          c.Model,
		FiveHour:       rl.FiveHour,
		SevenDay:       rl.SevenDay,
		SevenDayOpus:   rl.SevenDayOpus,
		SevenDaySonnet: rl.SevenDaySonnet,
	}
}
