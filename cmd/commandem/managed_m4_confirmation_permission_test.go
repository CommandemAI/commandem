package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/fleet"
)

// This separate current-API supplement keeps the first Cobra baseline frozen.
// It covers the direct caller's MCP positive and permission-field opposites.
func TestManagedM4ConfirmationPermissionRecordedPayload(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		permission any
		wantSend   bool
	}{
		{name: "mcp-ask-is-confirmable", kind: "agent.mcp_tool_use", permission: "ask", wantSend: true},
		{name: "tool-allow-is-not-confirmable", kind: "agent.tool_use", permission: "allow"},
		{name: "tool-missing-permission-is-not-confirmable", kind: "agent.tool_use"},
		{name: "mcp-deny-is-not-confirmable", kind: "agent.mcp_tool_use", permission: "deny"},
		{name: "permission-object-is-not-the-ask-string", kind: "agent.tool_use", permission: map[string]any{"type": "ask"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_TEST_CONFIRMATION_KEY", "synthetic-confirmation-fixture")
			t.Setenv(managedAgentsBaseURLEnv, "https://managed-confirmation.invalid")
			tool := map[string]any{"id": "sevt_requested", "processed_at": "2026-10-15T12:00:00Z", "type": tc.kind, "name": "fixture_tool", "input": map[string]any{}}
			if tc.permission != nil {
				tool["evaluated_permission"] = tc.permission
			}
			idle := map[string]any{
				"id": "sevt_idle", "processed_at": "2026-10-15T12:00:01Z", "type": "session.status_idle",
				"stop_reason": map[string]any{"type": "requires_action", "event_ids": []string{"sevt_requested"}},
			}
			gets, posts := 0, 0
			var sent []map[string]any
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/sessions/sesn_permission":
					gets++
					json.NewEncoder(w).Encode(map[string]any{"id": "sesn_permission", "status": "idle"})
				case "GET /v1/sessions/sesn_permission/events":
					data := []map[string]any{}
					types := r.URL.Query()["types[]"]
					for _, event := range []map[string]any{tool, idle} {
						include := len(types) == 0
						for _, kind := range types {
							include = include || event["type"] == kind
						}
						if include {
							data = append(data, event)
						}
					}
					json.NewEncoder(w).Encode(map[string]any{"data": data, "next_page": nil})
				case "POST /v1/sessions/sesn_permission/events":
					posts++
					var body struct {
						Events []map[string]any `json:"events"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode request: %v", err)
					}
					sent = body.Events
					json.NewEncoder(w).Encode(map[string]any{})
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected fixture request", http.StatusNotFound)
				}
			})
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
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := approveManagedSession(ctx, fleet.Node{CredentialRef: "COMMANDEM_TEST_CONFIRMATION_KEY"}, "sesn_permission", true, "")
			if gets != 1 {
				t.Errorf("resource treatment not delivered once: gets=%d", gets)
			}
			if !tc.wantSend {
				if err == nil || posts != 0 || len(sent) != 0 {
					t.Fatalf("non-ask event must refuse before any POST: err=%v posts=%d events=%#v", err, posts, sent)
				}
				return
			}
			if err != nil || posts != 1 || len(sent) != 1 {
				t.Fatalf("MCP ask confirmation must be sent once: err=%v posts=%d events=%#v", err, posts, sent)
			}
			if sent[0]["type"] != "user.tool_confirmation" || sent[0]["tool_use_id"] != "sevt_requested" || sent[0]["result"] != "allow" {
				t.Fatalf("wrong MCP confirmation body: %#v", sent[0])
			}
		})
	}
}
