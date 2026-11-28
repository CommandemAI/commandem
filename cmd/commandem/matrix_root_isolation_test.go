package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// U3: one unreadable account root must keep its previous entries, be marked
// with a root state, and let every other root publish.
func TestOneUnreadableRootDoesNotBlockTheOthers(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)

	// A new Claude session appears, then the Codex root becomes unreadable.
	newClaude := filepath.Join(filepath.Dir(paths["claude"]), "c2.jsonl")
	writeMatrixFixture(t, newClaude, strings.Join([]string{
		`{"type":"user","cwd":"` + cfg[0].WorkingDir + `","uuid":"u1","message":{"role":"user","content":"fresh one"},"timestamp":"2026-09-02T10:00:00Z"}`,
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]},"timestamp":"2026-09-02T10:00:01Z"}`,
		`{"type":"user","uuid":"u2","message":{"role":"user","content":"fresh two"},"timestamp":"2026-09-02T10:00:02Z"}`,
		`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]},"timestamp":"2026-09-02T10:00:03Z"}`,
	}, "\n")+"\n")
	codexRoot := filepath.Join(profiles["codex"][0].Home, "sessions")
	if err := os.Chmod(codexRoot, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(codexRoot, 0o700) })

	stats := &sessiongraph.BuildStats{}
	data, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats)
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]int{}
	for _, d := range data {
		sources[d.Source]++
	}
	if sources["claude"] != 2 || sources["codex"] != 1 || sources["gemini"] != 1 {
		t.Fatalf("expected the new claude session published and codex retained, got %v (state=%s reason=%s)", sources, stats.IndexState, stats.IndexReason)
	}
	b, _ := json.Marshal(stats)
	var wire struct {
		Profiles []map[string]any `json:"profiles"`
	}
	_ = json.Unmarshal(b, &wire)
	states := map[string]any{}
	for _, p := range wire.Profiles {
		states[p["provider"].(string)] = p["root_state"]
	}
	if states["codex"] == nil || states["codex"] == "ok" || states["claude"] != "ok" {
		t.Fatalf("root states not marked: %v", states)
	}
	if stats.IndexState != "stale" {
		t.Fatalf("a partial refresh must not claim fresh: %s", stats.IndexState)
	}
	// The published inventory carries the new session and the old codex one.
	saved := loadMatrixIndex(index)
	if len(saved.Entries) != 4 {
		t.Fatalf("published inventory has %d entries", len(saved.Entries))
	}
}
