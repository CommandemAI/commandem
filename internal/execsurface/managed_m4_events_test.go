package execsurface

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/managedagents"
)

type managedM4RoundTrip func(*http.Request) (*http.Response, error)

func (f managedM4RoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// These resource/event shapes follow the data managed sample note (internal) sections 6.1,
// 6.3-6.5. Resource responses deliberately contain no top-level stop_reason.
func checkManagedM4EventState(t *testing.T, loopback bool) {
	t.Helper()
	cases := []struct {
		name, stop, status string
		phase              agents.Phase
		reason             string
		receipt            bool
	}{
		{"successful", "end_turn", "idle", agents.Done, "done", true},
		{"budget", "budget_reached", "idle", agents.Failed, "budget", true},
		{"confirmation", "requires_action", "idle", agents.AwaitingApproval, "", false},
		{"running-opposite", "", "running", agents.Executing, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := map[string]int{}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls[r.Method+" "+r.URL.Path]++
				w.Header().Set("Content-Type", "application/json")
				metadata := map[string]string{"commandem_run_id": "run_fixture", "commandem_project": "fixture", "commandem_task": "synthetic"}
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/sessions":
					json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "sesn_fixture", "status": tc.status, "metadata": metadata}}, "next_page": nil})
				case "GET /v1/sessions/sesn_fixture":
					json.NewEncoder(w).Encode(map[string]any{"id": "sesn_fixture", "status": tc.status, "metadata": metadata, "usage": map[string]any{"list_cost": map[string]any{"amount": "7", "currency": "USD"}}})
				case "GET /v1/sessions/sesn_fixture/events":
					if r.URL.Query().Get("order") != "desc" || r.URL.Query().Get("limit") != "2" {
						t.Errorf("state read must select a bounded newest lifecycle window: %s", r.URL.RawQuery)
					}
					stop := map[string]any{"type": tc.stop}
					if tc.stop == "requires_action" {
						stop["event_ids"] = []string{"sevt_tool_fixture"}
					}
					json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "sevt_idle_fixture", "processed_at": "2026-10-15T12:00:00Z", "type": "session.status_idle", "stop_reason": stop}}, "next_page": "unused_older_history"})
				default:
					t.Errorf("unexpected fixture HTTP request: %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected", 500)
				}
			})
			t.Setenv("COMMANDEM_M4_TEST_CREDENTIAL", "synthetic-m4-fixture")
			client := managedagents.NewClient(managedagents.EnvCredential("COMMANDEM_M4_TEST_CREDENTIAL"))
			if loopback {
				srv := httptest.NewServer(handler)
				t.Cleanup(srv.Close)
				client.BaseURL = srv.URL
				client.HTTPClient = srv.Client()
			} else {
				client.BaseURL = "https://managed-m4.invalid"
				client.HTTPClient = &http.Client{Transport: managedM4RoundTrip(func(r *http.Request) (*http.Response, error) {
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, r)
					return rec.Result(), nil
				})}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			surface := NewManagedSurface("fixture", client)
			runs, err := surface.Runs(ctx)
			if err != nil {
				t.Fatalf("Runs: %v", err)
			}
			if len(runs) != 1 {
				t.Fatalf("resource not delivered: runs=%d", len(runs))
			}
			if runs[0].Phase != tc.phase {
				t.Errorf("real-shaped resource plus events: phase=%q want%q", runs[0].Phase, tc.phase)
			}
			wantErr := ""
			if tc.reason == "budget" {
				wantErr = "budget"
			}
			if runs[0].Err != wantErr {
				t.Errorf("real-shaped reason=%q want%q", runs[0].Err, wantErr)
			}
			receipts, err := surface.Receipts(ctx)
			if err != nil {
				t.Fatalf("Receipts: %v", err)
			}
			if tc.receipt {
				if len(receipts) != 1 {
					t.Errorf("receipts=%d want1", len(receipts))
				} else if receipts[0].Reason != tc.reason || math.Abs(receipts[0].CostUSD-.07) > 1e-9 {
					t.Errorf("event reason/resource GET cost: reason=%q cost=%g", receipts[0].Reason, receipts[0].CostUSD)
				}
			} else if len(receipts) != 0 {
				t.Errorf("nonterminal or approval-pending resource became finished receipt: %+v", receipts)
			}
			if calls["GET /v1/sessions"] != 2 {
				t.Errorf("actual owned-list input not delivered twice: %v", calls)
			}
			wantDetail := 2
			if tc.status == "running" {
				wantDetail = 0
			}
			if calls["GET /v1/sessions/sesn_fixture"] != wantDetail {
				t.Errorf("reported usage/current resource GET count=%d want%d", calls["GET /v1/sessions/sesn_fixture"], wantDetail)
			}
			wantEvents := 2
			if tc.status == "running" {
				wantEvents = 0
			}
			if calls["GET /v1/sessions/sesn_fixture/events"] != wantEvents {
				t.Errorf("actual event evidence not delivered: %v", calls)
			}
		})
	}
}

func TestManagedM4EventStateRecordedPayload(t *testing.T) { checkManagedM4EventState(t, false) }

// Coordinator runs this named HTTP integration twin; root's transport control
// above exercises the same request/response handler without binding a listener.
func TestManagedM4EventStateLoopback(t *testing.T) { checkManagedM4EventState(t, true) }
