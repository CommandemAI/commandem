package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/nextitem"
)

// Mission m-92ecc379 (web Bridge). Trigger: the web dashboard had no tile or
// count summary; the plan asks for the four Bridge counts computed in Go once
// so the web cannot drift from the Mac app. These tests pin the counts, the
// card and row caps, and the rule that an unreadable source is "unknown",
// never 0.

func bridgeTile(t *testing.T, resp bridgeResponse, id string) bridgeTileJSON {
	t.Helper()
	for _, tile := range resp.Tiles {
		if tile.ID == id {
			return tile
		}
	}
	t.Fatalf("no %q tile in %+v", id, resp.Tiles)
	return bridgeTileJSON{}
}

func wantTile(t *testing.T, resp bridgeResponse, id, state string, value int) {
	t.Helper()
	tile := bridgeTile(t, resp, id)
	if tile.State != state {
		t.Fatalf("%s tile state = %q, want %q (%+v)", id, tile.State, state, tile)
	}
	if tile.Value == nil || *tile.Value != value {
		got := "null"
		if tile.Value != nil {
			got = fmt.Sprint(*tile.Value)
		}
		t.Fatalf("%s tile value = %s, want %d", id, got, value)
	}
}

func okSources() map[string]nextitem.Source {
	return map[string]nextitem.Source{
		"approvals": {Status: nextitem.SourceOK}, "runs": {Status: nextitem.SourceOK},
		"snapshot": {Status: nextitem.SourceOK}, "stalled": {Status: nextitem.SourceOK},
	}
}

func TestBridgeTileCountsFromExistingSources(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	wait := nextitem.ReasonWaitingOnYou
	in := bridgeInput{
		Waiting: []nextitem.Item{
			{ID: "approval:alpha:a1", Kind: "approval", Tier: nextitem.TierDecide, Project: "alpha", Reason: "waiting on your approval: Bash", ReasonKind: wait},
			{ID: "plan:alpha:r9", Kind: "plan", Tier: nextitem.TierDecide, Project: "alpha", Reason: "plan waiting for your approval: tidy", ReasonKind: wait, Ref: "r9"},
			{ID: "blocked:beta:r3", Kind: "blocked", Tier: nextitem.TierBlocked, Project: "beta", Reason: "agent stopped and asked for you", ReasonKind: wait},
			{ID: "run:beta:r4", Kind: "run", Tier: nextitem.TierBlocked, Project: "beta", Reason: "run failed: lint", ReasonKind: wait},
			// Not "waiting on you": a finished run to review, a quiet session, a failing check.
			{ID: "run:beta:r5", Kind: "run", Tier: nextitem.TierReview, Project: "beta", Reason: "run finished, needs your review", ReasonKind: wait},
			{ID: "stalled:gamma:claude:s1", Kind: "stalled", Tier: nextitem.TierStalled, Project: "gamma", Reason: "agent went quiet", ReasonKind: nextitem.ReasonAgentSilent},
			{ID: "check:gamma", Kind: "check", Tier: nextitem.TierCheck, Project: "gamma", Reason: "1 check failing", ReasonKind: wait},
		},
		WaitingSources: okSources(),
		Runs: []*agents.AgentRun{
			{RunID: "r1", Project: "alpha", Phase: agents.Executing, Task: "build"},
			{RunID: "r2", Project: "alpha", Phase: agents.Planning, Task: "plan"},
			{RunID: "r6", Project: "beta", Phase: agents.WaitingQuota, Task: "wait"},
			{RunID: "r7", Project: "beta", Phase: agents.Queued, Task: "later"},
			{RunID: "r8", Project: "gamma", Phase: agents.Queued, Task: "later too"},
			{RunID: "r9", Project: "alpha", Phase: agents.AwaitingApproval, Task: "tidy"},
			{RunID: "r10", Project: "alpha", Phase: agents.Done, Task: "old"},
			{RunID: "r11", Project: "alpha", Phase: agents.Failed, Task: "old bad"},
		},
		Receipts: []agents.Receipt{
			{RunID: "x1", Project: "alpha", Reason: "error", FinishedAt: now.Add(-2 * time.Hour)},
			{RunID: "x2", Project: "beta", Reason: "gate-rejected", FinishedAt: now.Add(-23 * time.Hour)},
			{RunID: "x3", Project: "beta", Reason: "killed", FinishedAt: now.Add(-25 * time.Hour)}, // outside 24h
			{RunID: "x4", Project: "alpha", Reason: "completed", FinishedAt: now.Add(-time.Hour)},  // not a failure
			{RunID: "x5", Project: "gamma", Reason: "verified", FinishedAt: now.Add(-time.Hour)},
		},
	}
	resp := buildBridge(in, now)
	if len(resp.Tiles) != 4 {
		t.Fatalf("want exactly four tiles, got %d", len(resp.Tiles))
	}
	for i, id := range []string{"waiting", "running", "queued", "failed"} {
		if resp.Tiles[i].ID != id {
			t.Fatalf("tile %d = %q, want %q", i, resp.Tiles[i].ID, id)
		}
	}
	wantTile(t, resp, "waiting", bridgeStateOK, 4)
	wantTile(t, resp, "running", bridgeStateOK, 3)
	wantTile(t, resp, "queued", bridgeStateOK, 2)
	wantTile(t, resp, "failed", bridgeStateOK, 2)
	if got := bridgeTile(t, resp, "waiting").Label; got != "Waiting on you" {
		t.Fatalf("waiting label = %q", got)
	}
	if got := bridgeTile(t, resp, "failed").Label; got != "Failed, last 24h" {
		t.Fatalf("failed label = %q", got)
	}
}

// An empty but READ source is a real zero; an unreadable one is unknown.
func TestBridgeUnknownIsNeverZero(t *testing.T) {
	now := time.Now()
	loaded := buildBridge(bridgeInput{WaitingSources: okSources()}, now)
	for _, id := range []string{"waiting", "running", "queued", "failed"} {
		wantTile(t, loaded, id, bridgeStateOK, 0)
	}

	broken := map[string]nextitem.Source{"approvals": {Status: nextitem.SourceError, Error: "approvals store unreadable"}}
	failed := buildBridge(bridgeInput{
		WaitingSources: broken,
		RunsErr:        errors.New("agents.json is corrupt"),
		ReceiptsErr:    errors.New("receipt history gap"),
	}, now)
	for _, id := range []string{"waiting", "running", "queued", "failed"} {
		tile := bridgeTile(t, failed, id)
		if tile.State != bridgeStateUnknown {
			t.Fatalf("%s: state = %q, want unknown", id, tile.State)
		}
		if tile.Value != nil {
			t.Fatalf("%s: an unreadable source must give a null value, got %d", id, *tile.Value)
		}
		if tile.Reason == "" {
			t.Fatalf("%s: an unknown tile must say why", id)
		}
	}
	raw, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"value":0`) {
		t.Fatalf("an unknown count was serialized as 0: %s", raw)
	}

	// A failed source WITH rows is a lower bound, not an exact count.
	partial := buildBridge(bridgeInput{
		Waiting:        []nextitem.Item{{ID: "plan:a:r1", Kind: "plan", Tier: nextitem.TierDecide, Project: "a", ReasonKind: nextitem.ReasonWaitingOnYou}},
		WaitingSources: broken,
		Receipts:       []agents.Receipt{{RunID: "x", Project: "a", Reason: "failed", FinishedAt: now.Add(-time.Hour)}},
		ReceiptsErr:    errors.New("receipt history gap"),
	}, now)
	wantTile(t, partial, "waiting", bridgeStatePartial, 1)
	wantTile(t, partial, "failed", bridgeStatePartial, 1)
}

func TestBridgeCardsAreCappedPerProjectAndPerCard(t *testing.T) {
	now := time.Now()
	in := bridgeInput{WaitingSources: okSources()}
	// Nine active projects; p0 has more rows than one card may show.
	for i := 0; i < 9; i++ {
		name := fmt.Sprintf("p%d", i)
		in.Runs = append(in.Runs, &agents.AgentRun{RunID: "run-" + name, Project: name, Phase: agents.Executing, Task: "work"})
	}
	for i := 0; i < 5; i++ {
		in.Waiting = append(in.Waiting, nextitem.Item{
			ID: fmt.Sprintf("plan:p0:r%d", i), Kind: "plan", Tier: nextitem.TierDecide, Project: "p0",
			Reason: "plan waiting for your approval", ReasonKind: nextitem.ReasonWaitingOnYou,
		})
	}
	resp := buildBridge(in, now)
	if resp.CardCap != bridgeCardCap || bridgeCardCap != 6 {
		t.Fatalf("card cap = %d (const %d), want 6 like the Mac Bridge", resp.CardCap, bridgeCardCap)
	}
	if len(resp.Cards) != 6 {
		t.Fatalf("cards = %d, want the cap of 6", len(resp.Cards))
	}
	if resp.CardsTotal != 9 {
		t.Fatalf("cards_total = %d, want 9 so the client can say how many are hidden", resp.CardsTotal)
	}
	first := resp.Cards[0]
	if first.Project != "p0" {
		t.Fatalf("the project with decisions waiting must sort first, got %q", first.Project)
	}
	if len(first.Rows) != bridgeRowCap {
		t.Fatalf("rows = %d, want the per-card cap %d", len(first.Rows), bridgeRowCap)
	}
	if first.RowsTotal != 6 {
		t.Fatalf("rows_total = %d, want 6 (5 waiting + 1 running)", first.RowsTotal)
	}
	if first.Waiting == nil || *first.Waiting != 5 || first.Running == nil || *first.Running != 1 {
		t.Fatalf("card counts wrong: %+v", first)
	}
	// The tiles still count everything, capped cards or not.
	wantTile(t, resp, "running", bridgeStateOK, 9)
	wantTile(t, resp, "waiting", bridgeStateOK, 5)
}

func TestBridgeRouteIsReadOnly(t *testing.T) {
	rt, ok := matchWebRoute(http.MethodGet, "/api/bridge")
	if !ok {
		t.Fatal("GET /api/bridge is not routed")
	}
	if rt.requiresDispatchScope() {
		t.Fatal("/api/bridge must be readable by a read-scope device")
	}
	if _, ok := matchWebRoute(http.MethodPost, "/api/bridge"); ok {
		t.Fatal("/api/bridge must not accept POST")
	}
}

// Contract check from the plan: on one shared fixture the Bridge tiles and
// /api/queue's own phase counts agree, and the endpoint needs the token.
func TestWebBridgeEndpointMatchesQueueCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i, phase := range []agents.Phase{agents.Executing, agents.Planning, agents.Queued, agents.Queued, agents.Queued, agents.Done} {
		if err := store.PutRun(&agents.AgentRun{
			RunID: fmt.Sprintf("run-%d", i), Project: "alpha", Task: "t", Phase: phase, EnqueuedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: "old-1", Project: "alpha", Task: "t", Reason: "error", FinishedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	srv := newTestWebServer(t)

	unauth := httptest.NewRecorder()
	srv.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/api/bridge", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status = %d, want 401", unauth.Code)
	}

	get := func(path string, into any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer test-web-token")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d body = %s", path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	var bridge bridgeResponse
	get("/api/bridge", &bridge)
	var queue webQueueResponse
	get("/api/queue", &queue)

	wantTile(t, bridge, "running", bridgeStateOK, queue.Counts["executing"]+queue.Counts["planning"])
	wantTile(t, bridge, "queued", bridgeStateOK, queue.Counts["queued"])
	wantTile(t, bridge, "running", bridgeStateOK, 2)
	wantTile(t, bridge, "queued", bridgeStateOK, 3)
	wantTile(t, bridge, "failed", bridgeStateOK, 1)
	if len(bridge.Cards) != 1 || bridge.Cards[0].Project != "alpha" {
		t.Fatalf("cards = %+v, want one card for alpha", bridge.Cards)
	}
}
