package execsurface

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// managedLegacyFixtureHandler keeps resource and lifecycle-event fixtures
// separate: neither list nor GET session resources carry stop_reason. It
// serves only the named read paths, so a list envelope can never accidentally
// satisfy a session GET or event-history request.
func managedLegacyFixtureHandler(t *testing.T, idleStops map[string]map[string]any, resources ...map[string]any) http.Handler {
	t.Helper()
	responses := map[string]any{
		"/v1/sessions": map[string]any{"data": resources, "next_page": nil},
	}
	seen := map[string]bool{}
	for _, resource := range resources {
		id, ok := resource["id"].(string)
		if !ok || id == "" || seen[id] {
			t.Fatalf("fixture needs a distinct session id: %#v", resource)
		}
		if _, present := resource["stop_reason"]; present {
			t.Fatalf("session resource %s must not contain event-only stop_reason", id)
		}
		seen[id] = true
		responses["/v1/sessions/"+id] = resource
		events := []map[string]any{}
		if stop := idleStops[id]; stop != nil {
			events = append(events, map[string]any{
				"id":           "sevt_" + id + "_idle",
				"type":         "session.status_idle",
				"processed_at": resource["updated_at"],
				"stop_reason":  stop,
			})
		}
		responses["/v1/sessions/"+id+"/events"] = map[string]any{"data": events, "next_page": nil}
	}
	for id := range idleStops {
		if !seen[id] {
			t.Fatalf("idle event fixture has no matching session resource: %s", id)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("fixture received unexpected method/path: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected fixture method", http.StatusMethodNotAllowed)
			return
		}
		payload, ok := responses[r.URL.Path]
		if !ok {
			t.Errorf("fixture received unexpected method/path: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/events") &&
			(r.URL.Query().Get("beta") != "true" || r.URL.Query().Get("order") != "desc" || r.URL.Query().Get("limit") != "2") {
			t.Errorf("fixture expected bounded newest lifecycle query, got %s", r.URL.RawQuery)
			http.Error(w, "unexpected fixture event query", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Errorf("encode fixture response: %v", err)
		}
	})
}
