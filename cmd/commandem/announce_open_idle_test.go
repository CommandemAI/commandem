//go:build darwin || linux

package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// Source-only preparation: actual CLI handler, private files and no provider.
// Presence is observational status; it cannot grant a startup or supply a fake
// proxy pid. Native routing must use the current in-memory mount lease.
func TestAnnounceLanesReportsOpenUnstartedTabWithoutAProxy(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, `[]`)
	chatLanesWrite(t, filepath.Join(f.support, "announce_names.json"), []byte(`{"schema_version":1,"bindings":[{"name":"harbor-idle","project":"Harbor","preference_key":"Harbor\u0001tab:4","created_at":"2026-01-01T00:00:00Z"}]}`))
	presence := map[string]any{"schema_version": 1, "owner_pid": 4201, "owner_lstart": "synthetic-owner-birth", "observed_at": time.Now().UTC().Format(time.RFC3339Nano), "tabs": []map[string]any{{"project": "Harbor", "preference_key": "Harbor\x01tab:4", "agent": "codex", "chat_started": false}}}
	raw, err := json.Marshal(presence)
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, filepath.Join(f.support, "chat_open_tabs", "4201.fixture.json"), raw)
	before := chatLanesTree(t, f.support)
	defer chatLanesTreeUnchanged(t, f.support, before)
	result := chatLanesRun(t, false, "announce", "--lanes", "--json")
	if result.code != 0 {
		t.Fatalf("inspection failed: exit=%d stderr=%q", result.code, result.stderr)
	}
	var output struct {
		Lanes    []json.RawMessage `json:"lanes"`
		OpenTabs []struct {
			Project string   `json:"project"`
			Key     string   `json:"preference_key"`
			State   string   `json:"state"`
			Names   []string `json:"names"`
			PID     *int     `json:"pid"`
		} `json:"open_tabs"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Lanes) != 0 {
		t.Fatalf("idle tab invented a running proxy: %s", result.stdout)
	}
	if len(output.OpenTabs) != 1 {
		t.Fatalf("open idle named tab was omitted: %s", result.stdout)
	} else {
		tab := output.OpenTabs[0]
		if tab.Project != "Harbor" || tab.Key != "Harbor\x01tab:4" || tab.State != "open-chat-not-started" || len(tab.Names) != 1 || tab.Names[0] != "harbor-idle" || tab.PID != nil {
			t.Fatalf("idle status lost exact identity or invented a child: %+v", tab)
		}
	}
}

func TestAnnounceLanesDoesNotInferOpenTabFromNameAlone(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, `[]`)
	chatLanesWrite(t, filepath.Join(f.support, "announce_names.json"), []byte(`{"schema_version":1,"bindings":[{"name":"closed-harbor","project":"Harbor","preference_key":"Harbor","created_at":"2026-01-01T00:00:00Z"}]}`))
	before := chatLanesTree(t, f.support)
	defer chatLanesTreeUnchanged(t, f.support, before)
	result := chatLanesRun(t, false, "announce", "--lanes", "--json")
	var output struct {
		OpenTabs []json.RawMessage `json:"open_tabs"`
	}
	if result.code != 0 || json.Unmarshal([]byte(result.stdout), &output) != nil || len(output.OpenTabs) != 0 {
		t.Fatalf("a permanent name is not open-tab evidence: %s", result.stdout)
	}
}
