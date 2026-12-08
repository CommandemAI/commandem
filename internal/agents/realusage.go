package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// RateWindowUsage is one subscription window's real utilization, in the SAME
// on-disk shape `commandem statusline` already writes to claude_usage.json --
// so every existing consumer (the Usage view, the composer ring, the weekly
// traffic light) reads fresh numbers with no change.
type RateWindowUsage struct {
	UsedPercentage int   `json:"used_percentage"`
	ResetsAt       int64 `json:"resets_at,omitempty"`
}

// realUsageCacheVersion mirrors cmd/commandem's claudeUsageCacheVersion. The
// two writers must agree; a reader tolerates a future version by ignoring
// unknown keys (the additive-only state contract).
const realUsageCacheVersion = 2

// realUsagePath is the cache `commandem statusline` also writes. Shared here
// as a named helper so the writer and its test can never disagree about which
// file "the usage cache" means.
func realUsagePath() string { return ClaudeRealUsagePath("default") }

// ClaudeRealUsagePath keeps subscription evidence inside the selected account
// boundary. The inherited profile retains the original path so older builds,
// the Usage dialog, and existing caches remain compatible.
func ClaudeRealUsagePath(account string) string {
	account = strings.TrimSpace(account)
	if account == "" || strings.EqualFold(account, "default") {
		return support.Path("claude_usage.json")
	}
	// Account names are registry-validated before a chat starts. Base is a
	// final defense so an internal caller can never turn a display label into
	// a path traversal.
	account = filepath.Base(account)
	return support.Path("agent-accounts", "claude", account, "usage.json")
}

// LoadRealUsage reads one Claude profile's last observed windows (the file
// PersistRealUsageForAccount / `commandem statusline` write). ok=false when
// absent or unreadable; usage telemetry never fails a caller.
func LoadRealUsage(account string) (windows map[string]RateWindowUsage, capturedAt time.Time, ok bool) {
	windows, capturedAt, _, ok = loadRealUsagePayload(account)
	return windows, capturedAt, ok
}

// LoadBoundRealUsage is the routing-grade reader. Legacy caches remain useful
// for display, but cannot authorize a Profile route because they do not prove
// which credential root wrote the shared default file.
func LoadBoundRealUsage(account string) (windows map[string]RateWindowUsage, capturedAt time.Time, ok bool) {
	windows, capturedAt, profile, ok := loadRealUsagePayload(account)
	if !ok || !strings.EqualFold(strings.TrimSpace(profile), normalizedClaudeUsageAccount(account)) {
		return nil, time.Time{}, false
	}
	return windows, capturedAt, true
}

func loadRealUsagePayload(account string) (windows map[string]RateWindowUsage, capturedAt time.Time, profile string, ok bool) {
	data, err := os.ReadFile(ClaudeRealUsagePath(account))
	if err != nil {
		return nil, time.Time{}, "", false
	}
	var payload struct {
		CapturedAt string                     `json:"captured_at"`
		Profile    string                     `json:"profile"`
		RateLimits map[string]RateWindowUsage `json:"rate_limits"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || len(payload.RateLimits) == 0 {
		return nil, time.Time{}, "", false
	}
	capturedAt, _ = time.Parse(time.RFC3339, payload.CapturedAt)
	return payload.RateLimits, capturedAt, payload.Profile, true
}

func normalizedClaudeUsageAccount(account string) string {
	account = strings.TrimSpace(account)
	if account == "" {
		return agentaccount.DefaultName
	}
	return account
}

// ResolveClaudeUsageAccount binds a cache writer to a registered Profile.
// An empty home is the inherited physical default only when the provider env
// is also empty. A non-empty unmanaged home is never relabeled as default.
func ResolveClaudeUsageAccount(account, agentHome string) (string, bool) {
	account = normalizedClaudeUsageAccount(account)
	providedHome := strings.TrimSpace(agentHome)
	if !strings.EqualFold(account, agentaccount.DefaultName) {
		profile, err := agentaccount.Resolve("claude", account)
		if err != nil || (providedHome != "" && !sameUsageHome(profile.Home, providedHome)) {
			return "", false
		}
		return profile.Name, true
	}
	agentHome = providedHome
	if agentHome == "" {
		agentHome = strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	}
	if agentHome == "" {
		return agentaccount.DefaultName, true
	}
	profiles, err := agentaccount.List("claude")
	if err != nil {
		return "", false
	}
	for _, profile := range profiles {
		if !strings.EqualFold(profile.Name, agentaccount.DefaultName) && sameUsageHome(profile.Home, agentHome) {
			return profile.Name, true
		}
	}
	return "", false
}

func sameUsageHome(a, b string) bool {
	a, b = filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if resolved, err := filepath.EvalSymlinks(a); err == nil {
		a = resolved
	}
	if resolved, err := filepath.EvalSymlinks(b); err == nil {
		b = resolved
	}
	return a == b
}

// PersistRealUsage writes the harvested per-window utilization to
// claude_usage.json.
//
// WHY THIS EXISTS (2026-09-08): the previous ONLY source of real subscription
// usage was the interactive-terminal statusLine, which commandem harvests via
// `commandem statusline`. But commandem drives claude HEADLESSLY, so that
// harvest only refreshed when the owner happened to open an interactive claude
// -- and in practice it had gone TEN DAYS stale, which is what "getting the
// usage % didn't work" actually was: not a bug, a starved source.
//
// Re-probing the CLI contract (the standing "re-verify on upgrade" rule) showed
// headless rate_limit_event now carries unifiedWindows with per-window
// utilization, so the proxy can keep this fresh from ordinary chat. Best-effort
// by design: usage telemetry must never fail a turn.
func PersistRealUsage(windows map[string]RateWindowUsage) {
	PersistRealUsageForAccount(windows, "default")
}

// PersistRealUsageForAccount writes one Claude profile's observed windows.
// It never launches a probe: the values came from that profile's live turn.
func PersistRealUsageForAccount(windows map[string]RateWindowUsage, account string) {
	if len(windows) == 0 {
		return
	}
	account, bound := ResolveClaudeUsageAccount(account, "")
	if !bound {
		return
	}
	rl, err := json.Marshal(windows)
	if err != nil {
		return
	}
	payload := struct {
		SchemaVersion int             `json:"schema_version"`
		CapturedAt    string          `json:"captured_at"`
		Source        string          `json:"source,omitempty"`
		Profile       string          `json:"profile"`
		RateLimits    json.RawMessage `json:"rate_limits,omitempty"`
	}{
		SchemaVersion: realUsageCacheVersion,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
		// Provenance: which surface captured it. The statusLine writer leaves
		// this empty, so a reader can tell a headless capture from an
		// interactive one without guessing.
		Source:     "chat-proxy",
		Profile:    account,
		RateLimits: rl,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_ = store.WriteAtomic(ClaudeRealUsagePath(account), data, 0o600)
}

// HarvestRealUsage refreshes claude_usage.json with ONE minimal headless turn.
//
// WHY THIS REPLACED THE PTY PROBE (2026-09-15). The older harvester drove an
// INTERACTIVE claude under a pseudo-terminal so its statusLine would write the
// cache -- expensive, needs a one-time folder-trust dialog, and built on the
// premise that exact usage was terminal-only. That premise died on 2026-09-08:
// headless `rate_limit_event` carries `unifiedWindows`, so a plain `claude -p`
// is enough.
//
// MEASURED cost of this exact invocation (2026-09-15, haiku): 3 input tokens,
// 4 output tokens, and $0.00057 on a warm prompt cache ($0.0023 cold). The
// spend is almost entirely the cached system prompt, not our prompt -- which
// is why polling this every few minutes is affordable where the PTY probe was
// not. It is still NOT free, and it consumes a sliver of the very quota it
// measures, so callers gate it on staleness rather than calling it blindly.
//
// Parsing is deliberately delegated to mapClaudeEvent, the same canonical
// parser chat and headless agent runs use -- it already calls PersistRealUsage
// on a rate_limit_event, so this function deliberately owns no shape knowledge
// of its own and cannot drift from the other two harvest paths.
func HarvestRealUsage(ctx context.Context, timeout time.Duration) error {
	return HarvestRealUsageForAccount(ctx, timeout, "default", "")
}

// HarvestRealUsageForAccount refreshes one exact Claude Profile's cache. The
// Profile name owns attribution while agentHome owns authentication/runtime
// isolation; callers must resolve both through agentaccount before invoking it.
// Keeping them explicit prevents a named Profile probe from spending against
// the inherited/default login and then writing that result under the requested
// Profile label.
func HarvestRealUsageForAccount(ctx context.Context, timeout time.Duration, account, agentHome string) error {
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	account = strings.TrimSpace(account)
	if account == "" {
		account = "default"
	}
	cachePath := ClaudeRealUsagePath(account)
	beforeInfo, _ := os.Stat(cachePath)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{
		"-p", "hi",
		"--model", "haiku",
		"--output-format", "stream-json", "--verbose", // unifiedWindows rides the event stream
		"--no-session-persistence", // a usage probe must not litter the session list
		"--max-turns", "1",
		"--tools", "", // no tool catalog: smaller prompt, no tool calls
		"--exclude-dynamic-system-prompt-sections", // trim what we are billed to cache
		"--system-prompt", "Reply with one character.",
	}
	cmd := exec.CommandContext(ctx, claudebin.Path(), args...)
	cmd.Env = childenv.WithoutChatLauncherControls(claudebin.CleanEnvAt(agentHome))
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return fmt.Errorf("usage probe: %w", err)
	}
	before := time.Now()
	found := false
	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		// mapClaudeEventForAccount persists usage as a side effect of parsing the
		// rate_limit_event; we only need to know one arrived.
		for _, ev := range mapClaudeEventForAccount(line, before, account) {
			if ev.Event == "ratelimit" {
				found = true
			}
		}
	}
	if !found {
		return fmt.Errorf("usage probe: no rate_limit_event in %d bytes of output", len(out))
	}
	afterInfo, statErr := os.Stat(cachePath)
	_, _, usable := LoadRealUsage(account)
	fresh := beforeInfo == nil || (afterInfo != nil && !os.SameFile(beforeInfo, afterInfo))
	if statErr != nil || !usable || !fresh {
		return fmt.Errorf("usage probe: rate_limit_event carried no fresh usable unifiedWindows cache")
	}
	return nil
}
