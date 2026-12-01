package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `announce name prune` frees the names of tabs whose project is no longer
// registered, never a hand-set name, and is dry run unless --apply.
func TestAnnounceNamePrune(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, args := range [][]string{
		{"announce", "name", "ensure", "Gone", "codex", "Gone", "--json"},
		{"announce", "name", "ensure", "Kept", "claude", "Kept", "--json"},
		{"announce", "name", "rename", "kept-claude", "boss", "--json"},
	} {
		if out, errOut, code := c.run(args...); code != 0 {
			t.Fatalf("%v: exit %d %s %s", args, code, out, errOut)
		}
	}
	type result struct {
		Prune struct {
			DryRun  bool `json:"dry_run"`
			Applied bool `json:"applied"`
			Freed   int  `json:"freed"`
			Tabs    []struct {
				Project string   `json:"project"`
				Names   []string `json:"names"`
				Reason  string   `json:"reason"`
			} `json:"tabs"`
		} `json:"prune"`
	}
	decode := func(out string) result {
		t.Helper()
		var r result
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		return r
	}

	// Dry run lists only the allocator-made group and writes nothing.
	out, errOut, code := c.run("announce", "name", "prune", "--json")
	if code != 0 {
		t.Fatalf("dry run: exit %d out=%q err=%q", code, out, errOut)
	}
	r := decode(out)
	if code != 0 || !r.Prune.DryRun || r.Prune.Freed != 1 || len(r.Prune.Tabs) != 1 ||
		r.Prune.Tabs[0].Project != "Gone" || r.Prune.Tabs[0].Reason != "unregistered_project" {
		t.Fatalf("dry run: exit %d %+v err=%q", code, r, errOut)
	}
	if ls, _, _ := c.run("announce", "name", "ls", "--json"); !strings.Contains(ls, "gone-codex") {
		t.Fatalf("a dry run must not free names:\n%s", ls)
	}

	out, _, code = c.run("announce", "name", "prune", "--apply", "--json")
	if r := decode(out); code != 0 || !r.Prune.Applied || r.Prune.Freed != 1 {
		t.Fatalf("apply: exit %d %+v", code, r)
	}
	ls, _, _ := c.run("announce", "name", "ls", "--json")
	if strings.Contains(ls, "gone-codex") || !strings.Contains(ls, `"name": "boss"`) || !strings.Contains(ls, "kept-claude") {
		t.Fatalf("apply must free only the allocator group and keep the hand-set tab:\n%s", ls)
	}
	out, _, code = c.run("announce", "name", "prune", "--json")
	if r := decode(out); code != 0 || r.Prune.Freed != 0 {
		t.Fatalf("second run must find nothing: exit %d %+v", code, r)
	}
}

// A full registry of hand-set names refuses `ensure` with the dedicated exit
// status the app maps to "Name limit reached", and clean stdout.
func TestAnnounceNameEnsureAtLimitExitsThree(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	var bindings []map[string]any
	for i := 0; i < 128; i++ {
		bindings = append(bindings, map[string]any{"name": fmt.Sprintf("hand-%d", i), "project": "Full",
			"preference_key": fmt.Sprintf("Full\x01tab:%d", i), "created_at": "2026-11-01T00:00:00Z"})
	}
	raw, _ := json.Marshal(map[string]any{"schema_version": 1, "bindings": bindings})
	path := supportPath(c.home, "announce_names.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := c.run("announce", "name", "ensure", "Full", "claude", "Full\x01tab:999", "--json")
	if code != 3 || out != "" || !strings.Contains(errOut, "commandem: ") || !strings.Contains(errOut, "limit reached") {
		t.Fatalf("exit %d out=%q err=%q, want exit 3, clean stdout, limit text on stderr", code, out, errOut)
	}
}
