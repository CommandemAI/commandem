package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
)

type managedConfirmationRoundTrip func(*http.Request) (*http.Response, error)

func (f managedConfirmationRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// The actual Cobra approve command reaches approveManagedSession. The resource
// has no stop_reason; only lifecycle events identify pending event IDs. Tool
// events distinguish confirmations from custom results, as the official event
// stream contract requires. All IDs and the credential are synthetic.
func checkManagedM4Confirmation(t *testing.T, loopback bool) {
	t.Helper()
	cases := []struct {
		name, status, stop string
		pending            []string
		deny               bool
		laterRunning       bool
		wantSend           bool
	}{
		{name: "allow-exact-ids-one-post", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_b", "sevt_tool_a"}, wantSend: true},
		{name: "deny-exact-ids-and-reason-one-post", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_b", "sevt_tool_a"}, deny: true, wantSend: true},
		{name: "not-pending-opposite", status: "idle", stop: "end_turn"},
		{name: "empty-pending-ids", status: "idle", stop: "requires_action"},
		{name: "blank-pending-id", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_a", " \t "}},
		{name: "duplicate-pending-id", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_a", "sevt_tool_a"}},
		{name: "custom-tool-needs-result", status: "idle", stop: "requires_action", pending: []string{"sevt_custom"}},
		{name: "mixed-custom-refuses-whole-batch", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_a", "sevt_custom"}},
		{name: "unknown-event-id", status: "idle", stop: "requires_action", pending: []string{"sevt_not_in_history"}},
		{name: "later-running-invalidates-old-ids", status: "idle", stop: "requires_action", pending: []string{"sevt_tool_a"}, laterRunning: true},
		{name: "running-resource-cannot-reuse-old-ids", status: "running", stop: "requires_action", pending: []string{"sevt_tool_a"}, laterRunning: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv("COMMANDEM_TEST_CONFIRMATION_KEY", "synthetic-confirmation-fixture")
			if err := fleet.Add(fleet.Node{
				Name: "m4-confirmation", Kind: fleet.KindManaged,
				CredentialRef: "COMMANDEM_TEST_CONFIRMATION_KEY",
				EnvironmentID: "env_fixture", AgentID: "agent_fixture",
			}); err != nil {
				t.Fatalf("register isolated fixture surface: %v", err)
			}
			resource := map[string]any{"id": "sesn_confirmation", "status": tc.status, "metadata": map[string]string{"commandem_run_id": "run_fixture"}}
			// Chronological event history; the fake applies the real list filters,
			// ordering and limit rather than returning one payload for every GET.
			history := []map[string]any{
				{"id": "sevt_tool_a", "type": "agent.tool_use", "name": "web_fetch", "input": map[string]any{"url": "https://example.invalid/a"}, "evaluated_permission": "ask"},
				{"id": "sevt_tool_b", "type": "agent.tool_use", "name": "web_fetch", "input": map[string]any{"url": "https://example.invalid/b"}, "evaluated_permission": "ask"},
				{"id": "sevt_custom", "type": "agent.custom_tool_use", "name": "fixture_lookup", "input": map[string]any{}},
				{"id": "sevt_idle", "type": "session.status_idle", "stop_reason": map[string]any{"type": tc.stop, "event_ids": tc.pending}},
			}
			if tc.laterRunning {
				history = append(history, map[string]any{"id": "sevt_running", "type": "session.status_running"})
			}
			for i, event := range history {
				event["processed_at"] = "2026-10-15T12:00:0" + strconv.Itoa(i) + "Z"
			}
			var mu sync.Mutex
			gets, posts := 0, 0
			var sent []map[string]any
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/sessions/sesn_confirmation":
					mu.Lock()
					gets++
					mu.Unlock()
					json.NewEncoder(w).Encode(resource)
				case "GET /v1/sessions/sesn_confirmation/events":
					if r.URL.Query().Get("beta") != "true" {
						t.Error("events query omitted beta=true")
					}
					types := r.URL.Query()["types[]"]
					data := []map[string]any{}
					for _, event := range history {
						include := len(types) == 0
						for _, kind := range types {
							include = include || event["type"] == kind
						}
						if include {
							data = append(data, event)
						}
					}
					if r.URL.Query().Get("order") == "desc" {
						for left, right := 0, len(data)-1; left < right; left, right = left+1, right-1 {
							data[left], data[right] = data[right], data[left]
						}
					}
					if limit, _ := strconv.Atoi(r.URL.Query().Get("limit")); limit > 0 && limit < len(data) {
						data = data[:limit]
					}
					json.NewEncoder(w).Encode(map[string]any{"data": data, "next_page": nil})
				case "POST /v1/sessions/sesn_confirmation/events":
					var body struct {
						Events []map[string]any `json:"events"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode confirmation request: %v", err)
					}
					mu.Lock()
					posts++
					sent = append(sent, body.Events...)
					mu.Unlock()
					json.NewEncoder(w).Encode(map[string]any{})
				default:
					t.Errorf("unexpected fixture request: %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected fixture request", http.StatusNotFound)
				}
			})
			if loopback {
				srv := httptest.NewServer(handler)
				t.Cleanup(srv.Close)
				t.Setenv(managedAgentsBaseURLEnv, srv.URL)
			} else {
				t.Setenv(managedAgentsBaseURLEnv, "https://managed-confirmation.invalid")
				original := http.DefaultTransport
				http.DefaultTransport = managedConfirmationRoundTrip(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "managed-confirmation.invalid" {
						t.Errorf("unexpected outbound host: %s", r.URL.Host)
					}
					recorder := httptest.NewRecorder()
					handler.ServeHTTP(recorder, r)
					return recorder.Result(), nil
				})
				t.Cleanup(func() { http.DefaultTransport = original })
			}
			args := []string{"approve", "--run", "m4-confirmation:sesn_confirmation"}
			if tc.deny {
				args = append(args, "--deny", "--reason", "synthetic denial control")
			}
			code, output := execVerb(t, args...)
			mu.Lock()
			gotGets, gotPosts := gets, posts
			gotSent := append([]map[string]any(nil), sent...)
			mu.Unlock()
			if gotGets != 1 {
				t.Errorf("real Cobra approval must read the requested resource once, got %d", gotGets)
			}
			if !tc.wantSend {
				if code == 0 || gotPosts != 0 || len(gotSent) != 0 {
					t.Fatalf("unsafe/non-pending approval must refuse with zero POSTs: code=%d posts=%d events=%#v output=%s", code, gotPosts, gotSent, output)
				}
				return
			}
			if code != 0 {
				t.Errorf("actual idle-event confirmation must be answerable: code=%d output=%s", code, output)
			}
			if gotPosts != 1 {
				t.Errorf("all pending confirmations must use exactly one POST, got %d", gotPosts)
			}
			result, verb := "allow", "Allowed"
			if tc.deny {
				result, verb = "deny", "Denied"
			}
			want := make([]map[string]any, 0, len(tc.pending))
			for _, id := range tc.pending {
				event := map[string]any{"type": "user.tool_confirmation", "tool_use_id": id, "result": result}
				if tc.deny {
					event["deny_message"] = "synthetic denial control"
				}
				want = append(want, event)
			}
			if !reflect.DeepEqual(gotSent, want) {
				t.Errorf("confirmation IDs/decision/reason must match exactly once: got=%#v want=%#v", gotSent, want)
			}
			if !strings.Contains(output, verb+" the pending tool call(s)") {
				t.Errorf("owner-facing confirmation result absent: %s", output)
			}
		})
	}
}

func TestManagedM4ConfirmationRecordedPayload(t *testing.T) { checkManagedM4Confirmation(t, false) }

// Named loopback twin is deferred to the coordinator; the transport twin above
// exercises the same real command and handler without opening a listener.
func TestManagedM4ConfirmationLoopback(t *testing.T) { checkManagedM4Confirmation(t, true) }
