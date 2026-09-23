package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsScopedByCwd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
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
	t.Setenv("CODEX_HOME", "")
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

func TestSearchSessionsFullTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	wd := filepath.Join(home, "Code", "proj")

	dir := filepath.Join(home, ".codex", "sessions", "2026", "06", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mine := `{"timestamp":"2026-06-20T10:00:00Z","type":"session_meta","payload":{"id":"abc","cwd":"` + wd + `"}}
{"timestamp":"2026-06-20T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"fix the retry RACE condition"}}
{"timestamp":"2026-06-20T10:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"patched the mutex"}}
`
	os.WriteFile(filepath.Join(dir, "rollout-a.jsonl"), []byte(mine), 0o644)
	// Different cwd -> excluded.
	os.WriteFile(filepath.Join(dir, "rollout-b.jsonl"),
		[]byte(`{"timestamp":"2026-06-20T11:00:00Z","type":"session_meta","payload":{"id":"xyz","cwd":"/elsewhere"}}
{"timestamp":"2026-06-20T11:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"unrelated"}}
`), 0o644)

	got, err := SearchSessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1 (cwd-scoped)", len(got))
	}
	s := got[0]
	if s.Source != "codex" || s.ID != "abc" {
		t.Errorf("session = %+v, want codex/abc", s)
	}
	if len(s.Turns) != 2 {
		t.Fatalf("got %d turns, want 2 (both user+agent): %+v", len(s.Turns), s.Turns)
	}
	if s.Turns[0].Role != "user" || s.Turns[0].Text != "fix the retry RACE condition" {
		t.Errorf("turn0 = %+v", s.Turns[0])
	}
	if s.Turns[1].Role != "assistant" || s.Turns[1].Text != "patched the mutex" {
		t.Errorf("turn1 = %+v", s.Turns[1])
	}
	if s.LastActivity.IsZero() {
		t.Errorf("LastActivity should be the newest turn's timestamp")
	}
}

func TestSearchSessionsAtKeepsNamedProfileIsolated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	profileHome := t.TempDir()
	wd := filepath.Join(home, "Code", "proj")
	dir := filepath.Join(profileHome, "sessions", "2026", "09", "23")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"timestamp":"2026-09-23T10:00:00Z","type":"session_meta","payload":{"id":"named","cwd":"` + wd + `"}}
{"timestamp":"2026-09-23T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"named profile turn"}}
`
	if err := os.WriteFile(filepath.Join(dir, "rollout-named.jsonl"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SearchSessionsAt(profileHome, wd)
	if err != nil || len(got) != 1 || got[0].ID != "named" {
		t.Fatalf("named Profile search = %+v, %v", got, err)
	}
	if defaultGot, err := SearchSessions(wd); err != nil || len(defaultGot) != 0 {
		t.Fatalf("default Profile leaked named history: %+v, %v", defaultGot, err)
	}
}

func TestModernResponseMessagesFeedGraphAndSearch(t *testing.T) {
	wd := "/fixture/modern"
	raw := `{"timestamp":"2026-09-21T10:00:00Z","type":"session_meta","payload":{"id":"modern","cwd":"/fixture/modern"}}
{"timestamp":"2026-09-21T10:00:01Z","type":"response_item","payload":{"type":"message","id":"u1","role":"user","content":[{"type":"input_text","text":"inspect the account graph"}]}}
{"timestamp":"2026-09-21T10:00:02Z","type":"response_item","payload":{"type":"message","id":"a1","role":"assistant","content":[{"type":"output_text","text":"done"}]}}
`
	sd, cwd, ok := parseReader(strings.NewReader(raw), "fallback")
	if !ok || cwd != wd || sd.ID != "modern" || sd.Title != "inspect the account graph" || len(sd.Times) != 2 || len(sd.UUIDs) != 2 {
		t.Fatalf("modern graph parse = %+v cwd=%q ok=%v", sd, cwd, ok)
	}
	cs, cwd, ok := parseConvReader(strings.NewReader(raw), "fallback")
	if !ok || cwd != wd || len(cs.Turns) != 2 || cs.Turns[0].Role != "user" || cs.Turns[1].Text != "done" {
		t.Fatalf("modern search parse = %+v cwd=%q ok=%v", cs, cwd, ok)
	}
}
