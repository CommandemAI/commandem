package main

import (
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestShortAge(t *testing.T) {
	cases := map[time.Duration]string{
		3 * time.Second:  "3s",
		45 * time.Second: "45s",
		5 * time.Minute:  "5m",
		90 * time.Minute: "1h",
		3 * time.Hour:    "3h",
	}
	for d, want := range cases {
		if got := shortAge(d); got != want {
			t.Errorf("shortAge(%v) = %q, want %q", d, got, want)
		}
	}
}

// liveActivity degrades to empty on an unknown/empty dir (no panic, no
// spurious output).
func TestLiveActivityEmptyDir(t *testing.T) {
	r := &agents.AgentRun{Phase: agents.Executing, SessionID: "s"}
	if got := liveActivityLine(r, ""); got != "" {
		t.Errorf("liveActivityLine(empty dir) = %q, want empty", got)
	}
	if got := liveActivityLine(r, "/nonexistent/does/not/exist"); got != "" {
		t.Errorf("liveActivityLine(missing) = %q, want empty", got)
	}
}

// TestLiveActivityCache: the TTL cache collapses repeated per-tick lookups
// (web /api/queue polled by two clients, queue --watch) to one real session
// scan per project per TTL, and an expired entry refetches. The scan is
// stubbed so the test measures cache behavior, not the filesystem.
func TestLiveActivityCache(t *testing.T) {
	origFetch := liveActivityFetch
	defer func() {
		liveActivityFetch = origFetch
		liveActCache.mu.Lock()
		liveActCache.m = map[string]liveActEntry{}
		liveActCache.mu.Unlock()
	}()

	calls := 0
	liveActivityFetch = func(dir, sid string) string {
		calls++
		return "assistant: working  (2s ago)"
	}
	liveActCache.mu.Lock()
	liveActCache.m = map[string]liveActEntry{}
	liveActCache.mu.Unlock()

	const dir = "/fake/project"
	// First call scans; the next N within the TTL are cache hits.
	for i := 0; i < 5; i++ {
		if got := liveActivityPlain(dir, "s"); got != "assistant: working  (2s ago)" {
			t.Fatalf("liveActivityPlain = %q", got)
		}
	}
	if calls != 1 {
		t.Errorf("scan calls within TTL = %d, want 1 (cache must absorb the polling)", calls)
	}

	// A different project is its own key (no cross-project bleed).
	if liveActivityPlain("/fake/other", "s"); calls != 2 {
		t.Errorf("second project: scan calls = %d, want 2", calls)
	}

	// Expire the first entry: the next call refetches.
	liveActCache.mu.Lock()
	e := liveActCache.m[dir+"\x00s"]
	e.expires = time.Now().Add(-time.Second)
	liveActCache.m[dir+"\x00s"] = e
	liveActCache.mu.Unlock()
	liveActivityPlain(dir, "s")
	if calls != 3 {
		t.Errorf("post-expiry: scan calls = %d, want 3 (TTL must refetch)", calls)
	}

	// Empty dir short-circuits without scanning or caching.
	if got := liveActivityPlain("", "s"); got != "" || calls != 3 {
		t.Errorf("empty dir: got %q calls=%d, want empty and no scan", got, calls)
	}
}

// TestLiveActivityCacheConcurrent hammers the cache from parallel
// goroutines (the web server's handler goroutines call liveActivityPlain
// concurrently); run under -race this pins the mutex discipline.
func TestLiveActivityCacheConcurrent(t *testing.T) {
	origFetch := liveActivityFetch
	defer func() {
		liveActivityFetch = origFetch
		liveActCache.mu.Lock()
		liveActCache.m = map[string]liveActEntry{}
		liveActCache.mu.Unlock()
	}()
	liveActivityFetch = func(dir, sid string) string { return "assistant: busy  (1s ago)" }
	liveActCache.mu.Lock()
	liveActCache.m = map[string]liveActEntry{}
	liveActCache.mu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			dirs := [...]string{"/fake/a", "/fake/b", "/fake/c"}
			for j := 0; j < 200; j++ {
				if got := liveActivityPlain(dirs[(i+j)%len(dirs)], "s"); got == "" {
					t.Errorf("concurrent liveActivityPlain returned empty")
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

// The execution-economics rollup (Gartner G00851361 lever): total spend/effort
// + how many runs actually completed their goal (done/verified) vs. hit a cap.
func TestReceiptEconomicsRollup(t *testing.T) {
	rs := []agents.Receipt{
		{Project: "a", Reason: "done", Turns: 3, CostUSD: 0.50, InTokens: 100, OutTokens: 20, DurationS: 120},
		{Project: "b", Reason: "max-turns", Turns: 25, CostUSD: 2.00, InTokens: 200, OutTokens: 40, DurationS: 600, VerifyFails: 1},
		{Project: "c", Reason: "verified", Turns: 5, CostUSD: 0, DurationS: 90}, // Max-plan ($0)
		{Project: "d", Reason: "quota_exhausted"},
	}
	e := receiptEconomics(rs)
	if e.Runs != 4 || e.Turns != 33 || e.DurationS != 810 || e.VerifyFails != 1 {
		t.Errorf("rollup wrong: %+v", e)
	}
	if e.CostUSD < 2.49 || e.CostUSD > 2.51 {
		t.Errorf("cost sum = %v, want ~2.50", e.CostUSD)
	}
	if e.Completed != 2 { // done + verified; max-turns is incomplete
		t.Errorf("completed = %d, want 2 (done+verified, NOT max-turns)", e.Completed)
	}
	if e.InputTokens != 300 || e.OutputTokens != 60 || e.TokenReportedRuns != 2 || e.TokenUnknownRuns != 2 {
		t.Errorf("token attribution wrong: %+v", e)
	}
	if e.CostReportedRuns != 2 || e.CostUnknownRuns != 2 || e.QuotaExhausted != 1 {
		t.Errorf("cost/quota attribution wrong: %+v", e)
	}
	if !receiptCompleted("done") || !receiptCompleted("verified") ||
		receiptCompleted("killed") || receiptCompleted("max-turns") || receiptCompleted("budget") {
		t.Error("receiptCompleted classification wrong")
	}
}

func TestHumanizeDur(t *testing.T) {
	for s, want := range map[int]string{45: "45s", 125: "2m05s", 3700: "1h01m"} {
		if got := humanizeDur(s); got != want {
			t.Errorf("humanizeDur(%d) = %q, want %q", s, got, want)
		}
	}
}

func receiptGroupFixture() []agents.Receipt {
	return []agents.Receipt{
		{Project: "a", Role: "worker", Agent: "claude", Account: "default", Model: "sonnet", Effort: "high", Reason: "done", Turns: 3, CostUSD: 0.50, InTokens: 100, OutTokens: 20},
		{Project: "b", Role: "super", Agent: "claude", Account: "work", Model: "opus", Effort: "high", Reason: "verified", Turns: 5, CostUSD: 1.50, InTokens: 200, OutTokens: 40},
		{Project: "c", Role: "worker", Agent: "codex", Account: "default", Model: "gpt-5", Effort: "low", Reason: "max-turns", Turns: 10, CostUSD: 2.00},
	}
}

// Grouping by a single field merges rows that differ only in the other
// fields; grouping by multiple fields keeps them split.
func TestGroupReceipts(t *testing.T) {
	rs := receiptGroupFixture()

	byAgent := groupReceipts(rs, []string{"agent"})
	if len(byAgent) != 2 {
		t.Fatalf("group by agent: got %d groups, want 2 (claude, codex): %+v", len(byAgent), byAgent)
	}
	var claude, codex *receiptGroup
	for i := range byAgent {
		switch byAgent[i].Agent {
		case "claude":
			claude = &byAgent[i]
		case "codex":
			codex = &byAgent[i]
		}
	}
	if claude == nil || codex == nil {
		t.Fatalf("expected claude and codex groups: %+v", byAgent)
	}
	if claude.Runs != 2 || claude.Turns != 8 || claude.CostUSD < 1.99 || claude.CostUSD > 2.01 {
		t.Errorf("claude group rollup wrong: %+v", claude)
	}
	if claude.InputTokens != 300 || claude.OutputTokens != 60 || claude.TokenUnknownRuns != 0 {
		t.Errorf("claude token rollup wrong: %+v", claude)
	}
	if claude.Role != "" || claude.Account != "" || claude.Model != "" || claude.Effort != "" {
		t.Errorf("unselected fields should stay zero-valued: %+v", claude)
	}
	if codex.Runs != 1 || codex.Completed != 0 { // max-turns is incomplete
		t.Errorf("codex group rollup wrong: %+v", codex)
	}

	byAgentModel := groupReceipts(rs, []string{"agent", "model"})
	if len(byAgentModel) != 3 {
		t.Fatalf("group by agent,model: got %d groups, want 3 (each row distinct): %+v", len(byAgentModel), byAgentModel)
	}
	for _, g := range byAgentModel {
		if g.Runs != 1 {
			t.Errorf("group by agent,model should split every row: %+v", g)
		}
	}

	byRole := groupReceipts(rs, []string{"role"})
	if len(byRole) != 2 || byRole[0].Role != "super" || byRole[0].Runs != 1 || byRole[1].Role != "worker" || byRole[1].Runs != 2 {
		t.Fatalf("group by role = %+v", byRole)
	}
}

func TestGroupReceiptsNamesLegacyUnknownAttribution(t *testing.T) {
	groups := groupReceipts([]agents.Receipt{{Project: "legacy", Reason: "done"}}, receiptGroupFields)
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	g := groups[0]
	if g.Role != unknownReceiptDimension || g.Agent != unknownReceiptDimension || g.Account != unknownReceiptDimension ||
		g.Model != unknownReceiptDimension || g.Effort != unknownReceiptDimension || g.Attribution != "unknown" {
		t.Fatalf("legacy attribution was not named honestly: %+v", g)
	}
	if g.CostUnknownRuns != 1 || g.TokenUnknownRuns != 1 || g.CostReportedRuns != 0 || g.TokenReportedRuns != 0 {
		t.Fatalf("legacy reporting state was not preserved: %+v", g)
	}
}

func TestParseReceiptGroupBy(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{in: "agent", want: []string{"agent"}},
		{in: "role", want: []string{"role"}},
		{in: "agent,model", want: []string{"agent", "model"}},
		{in: " role, agent , account , model , effort ", want: []string{"role", "agent", "account", "model", "effort"}},
		{in: "bogus", wantErr: true},
		{in: "agent,bogus", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tc := range cases {
		got, err := parseReceiptGroupBy(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseReceiptGroupBy(%q): expected error, got %v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseReceiptGroupBy(%q): unexpected error: %v", tc.in, err)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("parseReceiptGroupBy(%q) = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("parseReceiptGroupBy(%q) = %v, want %v", tc.in, got, tc.want)
				break
			}
		}
	}
}

func TestFilterReceiptsSince(t *testing.T) {
	now := time.Now().UTC()
	rs := []agents.Receipt{
		{Project: "old", FinishedAt: now.Add(-2 * time.Hour)},
		{Project: "boundary", FinishedAt: now.Add(-1 * time.Hour)},
		{Project: "new", FinishedAt: now},
	}
	cutoff := now.Add(-1 * time.Hour)
	got := filterReceiptsSince(rs, cutoff)
	if len(got) != 2 {
		t.Fatalf("filterReceiptsSince: got %d receipts, want 2 (boundary + new): %+v", len(got), got)
	}
	for _, r := range got {
		if r.Project == "old" {
			t.Errorf("filterReceiptsSince kept a receipt strictly before cutoff: %+v", r)
		}
	}
}
