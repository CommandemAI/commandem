package e2e

import (
	"encoding/json"
	"testing"
	"time"
)

// The M3 fake server witnesses actual CLI admission. This integration check
// distinguishes notification-worthy remote decisions from ordinary running
// sessions, and keeps both reads free of mutating API calls.
func TestManagedRemoteInboxNotificationEpisodes(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	mf := newManagedFixture(t, c, "anthropic")
	mf.fake.mu.Lock()
	for _, tc := range []struct{ id, status, stop string }{
		{"decision", "idle", "requires_action"},
		{"budget", "idle", "budget_reached"},
		{"running", "running", ""},
		{"done", "idle", "end_turn"},
	} {
		sess := map[string]any{"id": tc.id, "status": tc.status,
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"metadata":   map[string]string{"commandem_run_id": tc.id, "commandem_project": "demo", "commandem_task": "fixture"}}
		mf.fake.sessions[tc.id] = sess
		if tc.stop != "" {
			mf.fake.setIdleLocked(tc.id, tc.stop, nil)
		}
	}
	mf.fake.mu.Unlock()
	var previous map[string]string
	for read := 0; read < 2; read++ {
		out, stderr, code := mf.run(c, "inbox", "--no-prs", "--json")
		if code != 0 {
			t.Fatalf("inbox exit%d: %s", code, stderr)
		}
		var response struct {
			Items []struct {
				Ref, Kind, Node, Episode string
				Notify                   bool
			}
		}
		if err := json.Unmarshal([]byte(out), &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Items) != 2 {
			t.Fatalf("expected exactly actionable sessions, got %s", out)
		}
		episodes := map[string]string{}
		for _, it := range response.Items {
			wantKind := map[string]string{"anthropic:decision": "plan", "anthropic:budget": "run"}[it.Ref]
			if wantKind == "" || it.Kind != wantKind || it.Node != "anthropic" {
				t.Fatalf("wrong admission: %+v", it)
			}
			if !it.Notify || it.Episode == "" {
				t.Errorf("actionable remote item lacks notification episode: %+v", it)
			}
			episodes[it.Ref] = it.Episode
			if read == 1 && it.Episode != previous[it.Ref] {
				t.Errorf("episode changed across read: %+v", it)
			}
		}
		if episodes["anthropic:decision"] == episodes["anthropic:budget"] {
			t.Error("different decisions share episode")
		}
		previous = episodes
	}
	if posts, order, _ := mf.fake.snapshot(); posts != 0 || len(order) != 0 {
		t.Fatalf("inbox wrote API: posts=%d order=%v", posts, order)
	}
}
