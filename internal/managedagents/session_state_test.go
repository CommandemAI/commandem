package managedagents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type m4StateTransport func(*http.Request) (*http.Response, error)

func (f m4StateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestManagedM4StateEvidenceBounds(t *testing.T) {
	idle := func(reason string) map[string]any {
		return map[string]any{"id": "sevt_" + reason + "_fixture", "processed_at": "2026-10-15T12:00:00Z", "type": "session.status_idle", "stop_reason": map[string]any{"type": reason, "event_ids": []string{"sevt_tool_fixture"}}}
	}
	transition := func(kind string) map[string]any {
		return map[string]any{"id": "sevt_transition_fixture", "processed_at": "2026-10-15T12:00:01Z", "type": kind}
	}
	cases := []struct {
		name, status, resourceID string
		events                   []any
		wantStop                 string
		wantError                bool
	}{
		{"latest-idle-wins", "idle", "sesn_fixture", []any{idle("end_turn"), idle("requires_action")}, "end_turn", false},
		{"new-running-invalidates-old-idle", "idle", "sesn_fixture", []any{transition("session.status_running"), idle("end_turn")}, "", true},
		{"missing-stop-does-not-trust-resource", "idle", "sesn_fixture", []any{transition("session.status_idle")}, "", false},
		{"idle-event-missing-identity", "idle", "sesn_fixture", []any{map[string]any{"type": "session.status_idle", "processed_at": "2026-10-15T12:00:00Z", "stop_reason": map[string]any{"type": "end_turn"}}}, "", true},
		{"idle-event-missing-processed-time", "idle", "sesn_fixture", []any{map[string]any{"id": "sevt_missing_time", "type": "session.status_idle", "stop_reason": map[string]any{"type": "end_turn"}}}, "", true},
		{"idle-event-zero-processed-time", "idle", "sesn_fixture", []any{map[string]any{"id": "sevt_zero_time", "type": "session.status_idle", "processed_at": "0001-01-01T00:00:00Z", "stop_reason": map[string]any{"type": "end_turn"}}}, "", true},
		{"empty-history-unknown", "idle", "sesn_fixture", []any{}, "", false},
		{"future-stop-retained-not-certified", "idle", "sesn_fixture", []any{idle("future_reason")}, "future_reason", false},
		{"malformed-stop", "idle", "sesn_fixture", []any{map[string]any{"id": "sevt_fixture", "processed_at": "2026-10-15T12:00:00Z", "type": "session.status_idle", "stop_reason": 7}}, "", true},
		{"response-window-bound", "idle", "sesn_fixture", []any{idle("end_turn"), idle("end_turn"), idle("end_turn")}, "", true},
		{"terminated-after-idle-budget", "terminated", "sesn_fixture", []any{transition("session.status_terminated"), idle("budget_reached")}, "budget_reached", false},
		{"terminated-after-running-not-old-done", "terminated", "sesn_fixture", []any{transition("session.status_terminated"), transition("session.status_running")}, "", false},
		{"terminated-without-archive-event-unknown", "terminated", "sesn_fixture", []any{idle("end_turn")}, "", false},
		{"active-resource-no-history", "running", "sesn_fixture", nil, "", false},
		{"resource-identity-mismatch", "idle", "sesn_other", nil, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_M4_STATE_TEST_KEY", "synthetic-fixture")
			c := NewClient(EnvCredential("COMMANDEM_M4_STATE_TEST_KEY"))
			c.BaseURL = "https://managed-m4.invalid"
			eventCalls := 0
			c.HTTPClient = &http.Client{Transport: m4StateTransport(func(r *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				rec.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/sessions/sesn_fixture":
					json.NewEncoder(rec).Encode(map[string]any{"id": tc.resourceID, "status": tc.status, "stop_reason": map[string]any{"type": "end_turn"}, "usage": map[string]any{"list_cost": map[string]any{"amount": "7", "currency": "USD"}}})
				case "/v1/sessions/sesn_fixture/events":
					eventCalls++
					if r.URL.Query().Get("order") != "desc" || r.URL.Query().Get("limit") != "2" || len(r.URL.Query()["types[]"]) != 4 || r.URL.Query().Get("page") != "" {
						t.Errorf("unbounded/wrong lifecycle query: %s", r.URL.RawQuery)
					}
					json.NewEncoder(rec).Encode(map[string]any{"data": tc.events, "next_page": "must_not_follow_older_history"})
				default:
					t.Errorf("unexpected method/path %s %s", r.Method, r.URL.Path)
					rec.WriteHeader(500)
				}
				return rec.Result(), nil
			})}
			got, err := c.GetSessionState(context.Background(), "sesn_fixture")
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v wantError%v", err, tc.wantError)
			}
			if tc.wantError {
				if got != nil {
					t.Error("unqualified evidence returned an actionable session")
				}
				return
			}
			stop := ""
			if got.StopReason != nil {
				stop = got.StopReason.Type
			}
			if stop != tc.wantStop {
				t.Errorf("event-derived stop=%q want%q", stop, tc.wantStop)
			}
			if got.Usage == nil || got.Usage.ListCost.Amount != "7" {
				t.Error("resource usage discarded or reconstructed from event")
			}
			wantCalls := 1
			if tc.status == "running" {
				wantCalls = 0
			}
			if eventCalls != wantCalls {
				t.Errorf("event reads=%d want%d", eventCalls, wantCalls)
			}
		})
	}
}

// Coverage follow-up for an existing error contract. No production change or
// pre-fix RED is expected: unavailable event evidence returns no usable state.
func TestManagedM4StateEventFetchFailureReturnsNoState(t *testing.T) {
	for _, transportError := range []bool{false, true} {
		name := "http-unavailable"
		if transportError {
			name = "transport-unavailable"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("COMMANDEM_M4_STATE_TEST_KEY", "synthetic-state-coverage-fixture")
			client := NewClient(EnvCredential("COMMANDEM_M4_STATE_TEST_KEY"))
			client.BaseURL = "https://managed-m4.invalid"
			resourceCalls, eventCalls := 0, 0
			client.HTTPClient = &http.Client{Transport: m4StateTransport(func(r *http.Request) (*http.Response, error) {
				recorder := httptest.NewRecorder()
				recorder.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/sessions/sesn_unavailable":
					resourceCalls++
					json.NewEncoder(recorder).Encode(map[string]any{
						"id": "sesn_unavailable", "status": "idle",
						"usage": map[string]any{"list_cost": map[string]any{"amount": "7", "currency": "USD"}},
					})
				case "GET /v1/sessions/sesn_unavailable/events":
					eventCalls++
					if r.URL.Query().Get("order") != "desc" || r.URL.Query().Get("limit") != "2" || len(r.URL.Query()["types[]"]) != 4 {
						t.Errorf("unexpected lifecycle query: %s", r.URL.RawQuery)
					}
					if transportError {
						return nil, context.DeadlineExceeded
					}
					recorder.WriteHeader(http.StatusServiceUnavailable)
					json.NewEncoder(recorder).Encode(map[string]any{
						"type": "error", "error": map[string]any{"type": "api_error", "message": "synthetic lifecycle evidence unavailable"},
					})
				default:
					t.Errorf("unexpected fixture request: %s %s", r.Method, r.URL.Path)
					recorder.WriteHeader(http.StatusNotFound)
				}
				return recorder.Result(), nil
			})}
			state, err := client.GetSessionState(context.Background(), "sesn_unavailable")
			if resourceCalls != 1 || eventCalls != 1 {
				t.Errorf("failure treatment not delivered exactly once after resource GET: resource=%d events=%d", resourceCalls, eventCalls)
			}
			if err == nil || state != nil {
				t.Fatalf("unavailable lifecycle evidence returned usable state: state=%+v err=%v", state, err)
			}
		})
	}
}
