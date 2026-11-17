package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
)

func TestSplitJSONL(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"\n\n", 0},                     // blank lines skipped
		{`{"a":1}`, 1},                  // no trailing newline
		{"{\"a\":1}\n", 1},              // trailing newline
		{"{\"a\":1}\n{\"b\":2}", 2},     // two, last unterminated
		{"{\"a\":1}\n\n{\"b\":2}\n", 2}, // blank line between
	}
	for _, c := range cases {
		if got := store.SplitLines([]byte(c.in)); len(got) != c.want {
			t.Errorf("store.SplitLines(%q) = %d lines, want %d", c.in, len(got), c.want)
		}
	}
}

func TestQuotaSamplesPersistDedupBound(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Round-trip + dedup by window key.
	m := map[string]quotaSample{
		"2026-05-16T19:00:00Z": {ResetsAt: "2026-05-16T19:00:00Z", FlipTS: "a", OutTokens: 1200},
		"2026-05-17T00:00:00Z": {ResetsAt: "2026-05-17T00:00:00Z", FlipTS: "b", OutTokens: 800},
	}
	saveQuotaSamples(m)
	got := loadQuotaSamples()
	if len(got) != 2 || got["2026-05-16T19:00:00Z"].OutTokens != 1200 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Bounding: write more than the cap, keep the newest by ResetsAt.
	big := map[string]quotaSample{}
	for i := 0; i < maxQuotaSamples+20; i++ {
		k := fmt.Sprintf("2026-01-%02dT00:00:00Z", (i%28)+1) + fmt.Sprintf("#%d", i)
		big[k] = quotaSample{ResetsAt: k, OutTokens: int64(i)}
	}
	saveQuotaSamples(big)
	if n := len(loadQuotaSamples()); n != maxQuotaSamples {
		t.Errorf("bounded cache = %d entries, want %d", n, maxQuotaSamples)
	}
}

// estimateQuota with an empty registry must NOT sample (no transcript
// parsing); with cached samples for every observed flip it returns
// the empirical estimate purely from the cache.
func TestEstimateQuotaFromCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	supp := filepath.Join(home, "state")
	t.Setenv("COMMANDEM_HOME", supp)
	if err := os.MkdirAll(supp, 0o755); err != nil {
		t.Fatal(err)
	}
	// Two overage-flip windows in the rate-limit telemetry.
	rl := `{"ts":"2026-05-16T17:30:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T19:00:00Z","overage":true}
{"ts":"2026-05-16T22:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-17T00:00:00Z","overage":true}`
	if err := os.WriteFile(filepath.Join(supp, "ratelimit.jsonl"), []byte(rl), 0o644); err != nil {
		t.Fatal(err)
	}
	// Both windows already sampled -> estimateQuota does zero parsing.
	qs := `{"resets_at":"2026-05-16T19:00:00Z","flip_ts":"2026-05-16T17:30:00Z","out_tokens":1000,"counting":"message"}
{"resets_at":"2026-05-17T00:00:00Z","flip_ts":"2026-05-16T22:00:00Z","out_tokens":3000,"counting":"message"}`
	if err := os.WriteFile(filepath.Join(supp, "quota_samples.jsonl"), []byte(qs), 0o644); err != nil {
		t.Fatal(err)
	}

	est := estimateQuota([]registry.ProjectConfig{}) // empty registry
	if est.Samples != 2 {
		t.Fatalf("Samples = %d, want 2", est.Samples)
	}
	if est.MinOut != 1000 || est.MaxOut != 3000 || est.MedianOut != 2000 {
		t.Errorf("estimate = %+v; want min1000 median2000 max3000", est)
	}

	// No telemetry at all -> no estimate (Samples 0).
	os.Remove(filepath.Join(supp, "ratelimit.jsonl"))
	os.Remove(filepath.Join(supp, "quota_samples.jsonl"))
	if est := estimateQuota(nil); est.Samples != 0 {
		t.Errorf("no telemetry must yield Samples=0, got %+v", est)
	}
}

// A sample stored before the message-level count (no counting field) summed
// every streamed line, so it is not comparable with the window's consumption
// any more. It must not feed the estimate; it is left to be re-measured.
func TestEstimateQuotaIgnoresLegacyPerLineSamples(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	supp := filepath.Join(home, "state")
	t.Setenv("COMMANDEM_HOME", supp)
	if err := os.MkdirAll(supp, 0o755); err != nil {
		t.Fatal(err)
	}
	rl := `{"ts":"2026-05-16T17:30:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T19:00:00Z","overage":true}
{"ts":"2026-05-16T22:00:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-17T00:00:00Z","overage":true}`
	qs := `{"resets_at":"2026-05-16T19:00:00Z","flip_ts":"2026-05-16T17:30:00Z","out_tokens":1700}
{"resets_at":"2026-05-17T00:00:00Z","flip_ts":"2026-05-16T22:00:00Z","out_tokens":1000,"counting":"message"}`
	for name, body := range map[string]string{"ratelimit.jsonl": rl, "quota_samples.jsonl": qs} {
		if err := os.WriteFile(filepath.Join(supp, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	est := estimateQuota([]registry.ProjectConfig{})
	if est.Samples != 1 || est.MedianOut != 1000 {
		t.Errorf("estimate = %+v, want only the message-counted sample (1 sample, median 1000)", est)
	}
}

func TestPctOfNilSafe(t *testing.T) {
	if pctOf(nil) != 0 {
		t.Error("pctOf(nil) must be 0, not a panic")
	}
	if got := pctOf(&claudeRealWindow{UsedPercentage: 81}); got != 81 {
		t.Errorf("pctOf = %v want 81", got)
	}
}

func TestUsageProbeDirUnderSupport(t *testing.T) {
	if d := usageProbeDir(); filepath.Base(d) != "usage-probe" {
		t.Errorf("probe dir = %q, want .../usage-probe", d)
	}
}

// A STALE weekly window (rolled since the last event) must NOT render its
// pre-reset status: showing "approaching limit" post-reset read as "near the
// limit" when there was headroom (the 73%/approaching-limit dogfood pair).
func TestTrafficLineStaleWindowDropsDeadStatus(t *testing.T) {
	line := trafficLine(windowLight{
		Type: "seven_day", Status: "allowed_warning", Stale: true,
	})
	if strings.Contains(line, "approaching limit") {
		t.Errorf("stale window still asserts a dead status: %q", line)
	}
	if !strings.Contains(line, "reset") {
		t.Errorf("stale window should say it reset, got %q", line)
	}
	// A FRESH warning still shows the real status.
	fresh := trafficLine(windowLight{
		Type: "seven_day", Status: "allowed_warning",
		ResetsAt: time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339),
	})
	if !strings.Contains(fresh, "approaching limit") {
		t.Errorf("fresh warning should show the status, got %q", fresh)
	}
}

func auditUsageFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := roleFixture(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ANTHROPIC_ADMIN_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	root := filepath.Join(home, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	// A backstop makes any accidental refresh local and observable, never paid.
	fake := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho unexpected-provider-refresh >&2\nexit 91\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	path := filepath.Join(root, "projects", claude.EncodePath(dir))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path, root
}
func TestUsageRetainsUnavailableProject(t *testing.T) {
	path, _ := auditUsageFixture(t)
	healthy := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "healthy", WorkingDir: healthy}); err != nil {
		t.Fatal(err)
	}
	// Valid JSON is insufficient: the real scanner must handle the line.
	file := filepath.Join(path, "oversized.jsonl")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", 9*1024*1024)), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "usage", "--json")
	var got struct {
		Projects []struct {
			Name  string
			Error string
		}
		TotalsPartial bool `json:"totals_partial"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err, out)
	}
	found, good := false, false
	for _, r := range got.Projects {
		if r.Name == "role-fixture" {
			found = r.Error != ""
		}
		if r.Name == "healthy" {
			good = r.Error == ""
		}
	}
	if !found || !good || !got.TotalsPartial || code == 0 {
		t.Fatalf("failure hidden: code=%d report=%+v stderr=%s", code, got, diag)
	}
	_, out, _ = roleVerb(t, "usage")
	if !strings.Contains(out, "partial") || !strings.Contains(out, "role-fixture") || !strings.Contains(out, "unavailable") {
		t.Fatalf("text hides failed scope: %s", out)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	code, out, _ = roleVerb(t, "usage", "--json")
	got.TotalsPartial = false
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if code != 0 || got.TotalsPartial || len(got.Projects) != 2 {
		t.Fatalf("healthy recovery: %d %s", code, out)
	}
}

func TestEstimateQuotaDoesNotCachePartialProjectSample(t *testing.T) {
	path, _ := auditUsageFixture(t)
	root := filepath.Dir(path)
	other := t.TempDir()
	otherPath := filepath.Join(root, claude.EncodePath(other))
	if err := os.MkdirAll(otherPath, 0700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","message":{"role":"assistant","usage":{"output_tokens":100}},"timestamp":"2026-05-16T17:00:00Z"}`
	if err := os.WriteFile(filepath.Join(path, "ok.jsonl"), []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(otherPath, "bad.jsonl")
	if err := os.WriteFile(bad, []byte(strings.Repeat("x", 9*1024*1024)), 0600); err != nil {
		t.Fatal(err)
	}
	rl := `{"ts":"2026-05-16T17:30:00Z","project":"P","session":"s","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T19:00:00Z","overage":true}`
	if err := os.WriteFile(filepath.Join(stateDir(), "ratelimit.jsonl"), []byte(rl), 0600); err != nil {
		t.Fatal(err)
	}
	if windows := agents.RateLimitFlips(); len(windows) != 1 {
		t.Fatalf("fixture rate-limit window not delivered: count=%d", len(windows))
	}
	configs := []registry.ProjectConfig{{}, {WorkingDir: other}}
	// Resolve the registered fixture's exact working directory.
	cfgs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	configs[0] = cfgs[0]
	if got := estimateQuota(configs); got.Samples != 0 || len(loadQuotaSamples()) != 0 {
		t.Fatalf("partial sample cached: %+v cache=%+v", got, loadQuotaSamples())
	}
	if err := os.WriteFile(bad, []byte(line+"\n"+line), 0600); err != nil {
		t.Fatal(err)
	}
	if got := estimateQuota(configs); got.Samples != 1 || got.MedianOut != 300 {
		t.Fatalf("repaired sample not retried completely: %+v", got)
	}
}

func TestUsageActivityDistinguishesUnreadableAndAbsentCache(t *testing.T) {
	_, root := auditUsageFixture(t)
	path := filepath.Join(root, "stats-cache.json")
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "usage", "--json")
	var got struct {
		ActivityError string          `json:"activity_error"`
		Activity      *activityReport `json:"activity"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err, out)
	}
	if code == 0 || got.ActivityError == "" || got.Activity != nil {
		t.Errorf("read failure missing from result: %d %s %s", code, out, diag)
	}
	_, out, _ = roleVerb(t, "usage", "--analysis")
	if strings.Contains(out, "no stats-cache.json found") || !strings.Contains(out, "activity unavailable") {
		t.Errorf("read failure called absent: %s", out)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	code, out, _ = roleVerb(t, "usage", "--analysis")
	if code != 0 || !strings.Contains(out, "no stats-cache.json found") {
		t.Errorf("absent cache changed: %d %s", code, out)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"lastComputedDate":"2026-11-05","dailyActivity":[{"date":"2026-11-05","messageCount":7,"sessionCount":1}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = roleVerb(t, "usage", "--json")
	got.ActivityError = ""
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if code != 0 || got.ActivityError != "" || got.Activity == nil {
		t.Errorf("healthy cache unavailable: %d %s", code, out)
	}
}
