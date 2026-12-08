package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// The REAL headless wire shape, captured from claude 2.1.263 on 2026-09-08.
// This is an EXTERNAL contract (the "re-verify on upgrade" rule), so it is
// pinned verbatim rather than paraphrased: the whole point of the finding is
// that the shape CHANGED -- rate_limit_event used to carry no utilization at
// all, which is why "real usage is statusLine-only" was true when it was
// written and is not true now.
const headlessRateLimitEvent = `{"type":"rate_limit_event","rate_limit_info":{` +
	`"status":"allowed_warning","resetsAt":1788894000,"rateLimitType":"seven_day",` +
	`"utilization":0.97,"isUsingOverage":false,"surpassedThreshold":0.75,` +
	`"unifiedWindows":{"five_hour":{"utilization":0.09,"resetsAt":1788878400},` +
	`"seven_day":{"utilization":0.97,"resetsAt":1788894000}}}}`

// A headless turn must LEAVE the usage on disk, not merely emit an event.
// That is the actual fix: the numbers were ten days stale because the only
// writer was the interactive-terminal statusLine, and commandem drives claude
// headlessly.
func TestHeadlessRateLimitEventPersistsRealUsage(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	evs := mapClaudeEvent([]byte(headlessRateLimitEvent), time.Now())
	if len(evs) != 1 || evs[0].Event != "ratelimit" {
		t.Fatalf("expected one ratelimit event, got %+v", evs)
	}

	b, err := os.ReadFile(realUsagePath())
	if err != nil {
		t.Fatalf("headless turn wrote no usage cache: %v", err)
	}
	var got struct {
		SchemaVersion int    `json:"schema_version"`
		CapturedAt    string `json:"captured_at"`
		Source        string `json:"source"`
		Profile       string `json:"profile"`
		RateLimits    map[string]struct {
			UsedPercentage int   `json:"used_percentage"`
			ResetsAt       int64 `json:"resets_at"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unreadable cache: %v\n%s", err, b)
	}
	if got.SchemaVersion != realUsageCacheVersion {
		t.Errorf("schema_version = %d, want %d", got.SchemaVersion, realUsageCacheVersion)
	}
	if got.CapturedAt == "" {
		t.Error("no captured_at -- staleness is unjudgeable without it")
	}
	if got.Source != "chat-proxy" {
		t.Errorf("source = %q, want chat-proxy (provenance of a headless capture)", got.Source)
	}
	if got.Profile != "default" {
		t.Errorf("profile = %q, want default", got.Profile)
	}
	// utilization is 0..1 on the wire; the cache contract is 0..100, because
	// that is what `commandem statusline` writes and every reader already
	// parses. Getting this backwards would render 97% as 1%.
	if w := got.RateLimits["seven_day"]; w.UsedPercentage != 97 {
		t.Errorf("seven_day used_percentage = %d, want 97", w.UsedPercentage)
	}
	if w := got.RateLimits["five_hour"]; w.UsedPercentage != 9 {
		t.Errorf("five_hour used_percentage = %d, want 9", w.UsedPercentage)
	}
	// resets_at must survive: the reader DROPS a window whose reset has passed
	// (the 73%-shown-when-actually-27% bug). Without it a stale high looks live.
	if w := got.RateLimits["seven_day"]; w.ResetsAt != 1788894000 {
		t.Errorf("seven_day resets_at = %d, want 1788894000", w.ResetsAt)
	}
}

// An older claude (or any event without the new key) must still map cleanly and
// must NOT write a cache -- an empty write would blank good numbers.
func TestRateLimitEventWithoutUnifiedWindowsWritesNothing(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	evs := mapClaudeEvent([]byte(`{"type":"rate_limit_event","rate_limit_info":`+
		`{"status":"allowed","resetsAt":1788894000,"rateLimitType":"seven_day"}}`), time.Now())
	if len(evs) != 1 || evs[0].Event != "ratelimit" {
		t.Fatalf("legacy shape stopped mapping: %+v", evs)
	}
	if _, err := os.Stat(realUsagePath()); !os.IsNotExist(err) {
		t.Errorf("wrote a usage cache with no windows to write (err=%v)", err)
	}
}

func TestHarvestRealUsageRejectsCategoricalEventWithoutFreshCache(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_APPROVE_ALL", "fixture")
	fake := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\n" +
		"if [ -n \"${COMMANDEM_CHAT_APPROVE_ALL:-}\" ]; then exit 97; fi\n" +
		"printf '%s\\n' '{\"type\":\"rate_limit_event\",\"rate_limit_info\":{\"status\":\"allowed\",\"resetsAt\":4102444800,\"rateLimitType\":\"seven_day\"}}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	err := HarvestRealUsageForAccount(context.Background(), time.Second, "work", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "no fresh usable unifiedWindows cache") {
		t.Fatalf("categorical-only refresh error = %v", err)
	}
	if _, err := os.Stat(ClaudeRealUsagePath("work")); !os.IsNotExist(err) {
		t.Fatalf("categorical event wrote or reused a named cache: %v", err)
	}
}

func TestNamedClaudeAccountPersistsSeparately(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := agentaccount.Add("claude", "second"); err != nil {
		t.Fatal(err)
	}
	_ = mapClaudeEventForAccount([]byte(headlessRateLimitEvent), time.Now(), "second")
	if _, err := os.Stat(realUsagePath()); !os.IsNotExist(err) {
		t.Fatalf("named profile contaminated default usage cache: %v", err)
	}
	b, err := os.ReadFile(ClaudeRealUsagePath("second"))
	if err != nil || !bytes.Contains(b, []byte(`"used_percentage": 97`)) {
		t.Fatalf("named profile usage was not preserved: %v %s", err, b)
	}

	evs := mapClaudeEventForAccount([]byte(headlessRateLimitEvent), time.Now(), "second")
	if len(evs) != 1 || evs[0].Event != "ratelimit" {
		t.Fatalf("named profile lost its live rate-limit event: %+v", evs)
	}
}

func TestHeadlessParserAttributesUsageToSelectedAccount(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := agentaccount.Add("claude", "work"); err != nil {
		t.Fatal(err)
	}
	_, _, _, _, _, err := parseAgentRunForAccount(
		strings.NewReader(headlessRateLimitEvent+"\n"), "p", "work", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(ClaudeRealUsagePath("work"))
	if err != nil || !bytes.Contains(b, []byte(`"used_percentage": 97`)) {
		t.Fatalf("selected account usage was not preserved: %v %s", err, b)
	}
}

func TestBoundRealUsageRejectsLegacyOrMismatchedCache(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	windows := map[string]RateWindowUsage{"five_hour": {UsedPercentage: 20, ResetsAt: time.Now().Add(time.Hour).Unix()}}
	PersistRealUsageForAccount(windows, "default")
	if _, _, ok := LoadBoundRealUsage("default"); !ok {
		t.Fatal("fresh profile-bound default cache was rejected")
	}
	path := ClaudeRealUsagePath("default")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(b, &payload); err != nil {
		t.Fatal(err)
	}
	delete(payload, "profile")
	b, _ = json.Marshal(payload)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := LoadBoundRealUsage("default"); ok {
		t.Fatal("legacy cache without Profile binding became routing evidence")
	}
}

func TestHistoryReplayDoesNotRewriteAccountUsage(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	_ = mapClaudeEventForAccount([]byte(headlessRateLimitEvent), time.Now(), "history-replay")
	if _, err := os.Stat(ClaudeRealUsagePath("history-replay")); !os.IsNotExist(err) {
		t.Fatalf("history replay wrote live usage evidence: %v", err)
	}
}
