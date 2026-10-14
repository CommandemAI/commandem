package managedagents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestListSessionsPaginatesAndFiltersByAgentID is the M2-addition acceptance
// test for ListSessions (sessions.go's doc comment on that method explains
// why it exists: M1 shipped no way to enumerate sessions at all, and
// ManagedSurface.Runs cannot implement design-agent-builder.md section 5.2's
// "lists sessions carrying commandem_run_id" without one).
//
// RED before this change: ListSessions did not exist, so this test failed to
// compile. GREEN after: it auto-follows next_page, sends agent_id when
// given, and -- the section 5.1 correction this package already carries for
// every other non-event endpoint -- never sends ?beta=true, which this test
// also pins so a future edit can't silently add it back.
func TestListSessionsPaginatesAndFiltersByAgentID(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var gotAgentIDs []string
	var gotBetaParams []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotAgentIDs = append(gotAgentIDs, r.URL.Query().Get("agent_id"))
		gotBetaParams = append(gotBetaParams, r.URL.Query().Get("beta"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "" {
			// First page: two sessions plus a next_page cursor.
			w.Write([]byte(`{
				"data": [
					{"id": "sesn_01", "status": "running"},
					{"id": "sesn_02", "status": "idle", "stop_reason": {"type": "end_turn"}}
				],
				"next_page": "cursor_abc"
			}`))
			return
		}
		if r.URL.Query().Get("page") != "cursor_abc" {
			t.Errorf("page cursor = %q, want cursor_abc", r.URL.Query().Get("page"))
		}
		// Second (last) page: one more session, no further cursor.
		w.Write([]byte(`{
			"data": [
				{"id": "sesn_03", "status": "terminated"}
			],
			"next_page": null
		}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	sessions, err := c.ListSessions(context.Background(), ListSessionsOptions{AgentID: "agent_1"})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if calls != 2 {
		t.Fatalf("server saw %d requests, want 2 (auto-follow next_page)", calls)
	}
	if len(sessions) != 3 {
		t.Fatalf("got %d sessions, want 3 across both pages", len(sessions))
	}
	wantIDs := []string{"sesn_01", "sesn_02", "sesn_03"}
	for i, s := range sessions {
		if s.ID != wantIDs[i] {
			t.Errorf("session[%d].ID = %q, want %q", i, s.ID, wantIDs[i])
		}
	}
	for i, got := range gotAgentIDs {
		if got != "agent_1" {
			t.Errorf("request %d agent_id = %q, want agent_1 (must be resent on every page)", i, got)
		}
	}
	for i, got := range gotBetaParams {
		if got != "" {
			t.Errorf("request %d beta param = %q, want absent (list sessions is not an event endpoint)", i, got)
		}
	}
}

// TestListSessionsNoFilterListsEverything pins the documented "empty
// AgentID lists every session in the organization" contract (no agent_id
// query parameter sent at all), which ManagedSurface.Runs relies on to
// discover sessions across every agent it doesn't individually track.
func TestListSessionsNoFilterListsEverything(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	var sawAgentIDParam bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.URL.Query()["agent_id"]; ok {
			sawAgentIDParam = true
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data": [{"id": "sesn_01", "status": "running"}], "next_page": null}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	sessions, err := c.ListSessions(context.Background(), ListSessionsOptions{})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	if sawAgentIDParam {
		t.Error("agent_id query parameter sent with no AgentID given, want omitted entirely")
	}
}

// TestSessionUsageDecodesListCost pins SessionUsage against the exact JSON
// shape published at session-observability.md#track-usage (quoted in this
// package's doc comment on SessionUsage, fetched 2026-10-13). RED before:
// Session had no Usage field, so this JSON's "usage" object silently
// dropped and ManagedSurface.Receipts (internal/execsurface/managed.go)
// could not read a session's own list-price cost. GREEN after: it decodes
// into typed fields, including the money shape shared with Budget.
func TestSessionUsageDecodesListCost(t *testing.T) {
	const docExample = `{
		"id": "sesn_01",
		"status": "idle",
		"usage": {
			"input_tokens": 5000,
			"output_tokens": 3200,
			"cache_read_input_tokens": 20000,
			"cache_creation": {
				"ephemeral_5m_input_tokens": 2000,
				"ephemeral_1h_input_tokens": 0
			},
			"list_cost": {
				"amount": "187",
				"currency": "USD"
			},
			"active_seconds": 342.5,
			"server_tool_use": {
				"web_search_requests": 3,
				"web_fetch_requests": 0
			}
		}
	}`
	var s Session
	if err := json.Unmarshal([]byte(docExample), &s); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if s.Usage == nil {
		t.Fatal("Usage is nil, want the decoded usage object")
	}
	if s.Usage.InputTokens != 5000 || s.Usage.OutputTokens != 3200 || s.Usage.CacheReadInputTokens != 20000 {
		t.Errorf("token counts = %+v, want 5000/3200/20000", s.Usage)
	}
	if s.Usage.CacheCreation == nil || s.Usage.CacheCreation.Ephemeral5mInputTokens != 2000 {
		t.Errorf("CacheCreation = %+v, want ephemeral_5m_input_tokens 2000", s.Usage.CacheCreation)
	}
	if s.Usage.ListCost.Amount != "187" || s.Usage.ListCost.Currency != "USD" {
		t.Errorf("ListCost = %+v, want {187 USD}", s.Usage.ListCost)
	}
	if s.Usage.ActiveSeconds != 342.5 {
		t.Errorf("ActiveSeconds = %v, want 342.5", s.Usage.ActiveSeconds)
	}
	if s.Usage.ServerToolUse == nil || s.Usage.ServerToolUse.WebSearchRequests != 3 || s.Usage.ServerToolUse.WebFetchRequests != 0 {
		t.Errorf("ServerToolUse = %+v, want {3 0}", s.Usage.ServerToolUse)
	}
}
