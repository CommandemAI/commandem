package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `announce name resolve <ref>` is the lane resolver behind the
// commandem://chat/open?lane=<ref> deep link: an @name (current or retired
// alias), a lane key and a provider@UUID address all land on the lane's
// project and tab key; an unknown or empty ref is a not-found error with a
// clean stdout.
func TestAnnounceNameResolve(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	const (
		project = "Deeplink"
		key     = "Deeplink\x01tab:7"
		address = "claude@0f8fad5b-d9cb-469f-a165-70867728950e"
	)
	names := map[string]any{"schema_version": 1, "bindings": []map[string]any{
		{"name": "deeplink-claude", "project": project, "preference_key": key, "created_at": "2026-12-01T00:00:00Z"},
		{"name": "old-name", "alias_for": "deeplink-claude", "project": project, "preference_key": key, "created_at": "2026-11-01T00:00:00Z"},
	}}
	ledger := []map[string]any{{"pid": 8101, "lstart": "Sun Oct 25 00:00:00 2026", "project": project, "agent": "claude",
		"preferenceKey": "Deeplink\x01tab:9", "address": address, "state": "idle"}}
	for path, v := range map[string]any{
		supportPath(c.home, "announce_names.json"): names,
		supportPath(c.home, "chat_processes.json"): ledger,
	} {
		raw, _ := json.Marshal(v)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		Lane struct {
			Kind          string `json:"kind"`
			Project       string `json:"project"`
			PreferenceKey string `json:"preference_key"`
			Name          string `json:"name"`
		} `json:"lane"`
	}
	for _, tc := range []struct{ ref, kind, key string }{
		{"@deeplink-claude", "name", key},
		{"@old-name", "name", key},
		{key, "key", key},
		{address, "address", "Deeplink\x01tab:9"},
	} {
		out, errOut, code := c.run("announce", "name", "resolve", tc.ref, "--json")
		var r result
		if code != 0 || json.Unmarshal([]byte(out), &r) != nil || r.Lane.Project != project ||
			r.Lane.PreferenceKey != tc.key || r.Lane.Kind != tc.kind {
			t.Fatalf("%q: exit %d out=%q err=%q", tc.ref, code, out, errOut)
		}
	}
	for _, ref := range []string{"@nobody", "claude@11111111-2222-3333-4444-555555555555", "Deeplink\x01tab:404"} {
		out, errOut, code := c.run("announce", "name", "resolve", ref, "--json")
		if code != 1 || out != "" || !strings.Contains(errOut, "commandem: ") || !strings.Contains(errOut, "not found") {
			t.Fatalf("%q: want exit 1, clean stdout, not found; got %d out=%q err=%q", ref, code, out, errOut)
		}
	}
}
