package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionsScopedByCwd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")

	dir := filepath.Join(home, ".codex", "sessions", "2026", "06", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A session in our project.
	mine := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"abc","cwd":"` + wd + `"}}
{"timestamp":"2026-06-20T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"fix the retry race"}}
{"timestamp":"2026-06-20T10:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"done"}}
`
	os.WriteFile(filepath.Join(dir, "rollout-a.jsonl"), []byte(mine), 0o644)
	// A session in a DIFFERENT cwd -> must be excluded.
	other := `{"timestamp":"2026-06-20T11:00:00Z","type":"session_meta","payload":{"id":"xyz","cwd":"/somewhere/else"}}
{"timestamp":"2026-06-20T11:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"unrelated"}}
`
	os.WriteFile(filepath.Join(dir, "rollout-b.jsonl"), []byte(other), 0o644)

	got, err := Sessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1 (cwd-scoped): %+v", len(got), got)
	}
	if got[0].Source != "codex" || got[0].ID != "abc" || got[0].Title != "fix the retry race" {
		t.Errorf("session = %+v, want codex/abc/'fix the retry race'", got[0])
	}
}

func TestDiscoverProjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")
	os.MkdirAll(wd, 0o755)

	dir := filepath.Join(home, ".codex", "sessions", "2026", "06", "20")
	os.MkdirAll(dir, 0o755)
	for _, id := range []string{"a", "b"} {
		s := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"` + wd + `"}}` + "\n"
		os.WriteFile(filepath.Join(dir, "rollout-"+id+".jsonl"), []byte(s), 0o644)
	}
	got := DiscoverProjects()
	if len(got) != 1 || got[0].WorkingDir != filepath.Clean(wd) || got[0].SessionCount != 2 {
		t.Fatalf("DiscoverProjects = %+v, want 1 entry {%s, 2}", got, wd)
	}
}
