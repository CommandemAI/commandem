package gemini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsViaProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")

	// history/<proj>/.project_root maps the gemini project name -> cwd.
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644)

	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	// Event-sourced: the LAST $set.messages snapshot wins.
	sess := `{"sessionId":"g1","projectHash":"h","kind":"chat","modelId":"gemini-3-pro"}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"old"}]}]}}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"design the parser"}]},{"timestamp":"2026-06-19T10:00:05Z","type":"model","content":[{"text":"ok"}]}]}}
`
	os.WriteFile(filepath.Join(chats, "session-2026-06-19T10-00-g1.jsonl"), []byte(sess), 0o644)

	got, err := Sessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1: %+v", len(got), got)
	}
	if got[0].Source != "gemini" || got[0].ID != "g1" || got[0].Title != "design the parser" {
		t.Errorf("session = %+v, want gemini/g1/'design the parser' (latest snapshot)", got[0])
	}
	if got[0].Runtime != "gemini-cli" || got[0].Model != "gemini-3-pro" {
		t.Errorf("identity = %q/%q", got[0].Runtime, got[0].Model)
	}
}

func TestSessionsNoMatchingProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".gemini"), 0o755)
	got, _ := Sessions(filepath.Join(home, "Code", "nope"))
	if len(got) != 0 {
		t.Errorf("no matching project should yield no sessions, got %d", len(got))
	}
}

func TestDiscoverProjects(t *testing.T) {
	home := discoveryHome(t)
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")
	os.MkdirAll(wd, 0o755)

	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd), 0o644)
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	os.WriteFile(filepath.Join(chats, "session-1.jsonl"), []byte(`{"sessionId":"g1"}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(chats, "session-2.jsonl"), []byte(`{"sessionId":"g2"}`+"\n"), 0o644)

	got := DiscoverProjects()
	if len(got) != 1 || got[0].WorkingDir != filepath.Clean(wd) || got[0].SessionCount != 2 {
		t.Fatalf("DiscoverProjects = %+v, want 1 entry {%s, 2}", got, wd)
	}
}

func TestSearchSessionsFullTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")

	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644)

	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	// Event-sourced: the LAST $set.messages snapshot is the full turn set.
	sess := `{"sessionId":"g1","kind":"chat"}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"stale"}]}]}}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"design the PARSER carefully"}]},{"timestamp":"2026-06-19T10:00:05Z","type":"model","content":[{"text":"here is the grammar"}]}]}}
`
	os.WriteFile(filepath.Join(chats, "session-g1.jsonl"), []byte(sess), 0o644)

	got, err := SearchSessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1", len(got))
	}
	s := got[0]
	if s.Source != "gemini" || s.ID != "g1" {
		t.Errorf("session = %+v, want gemini/g1", s)
	}
	// The newest snapshot's two turns, not the stale one.
	if len(s.Turns) != 2 {
		t.Fatalf("got %d turns, want 2 (newest snapshot): %+v", len(s.Turns), s.Turns)
	}
	if s.Turns[0].Role != "user" || s.Turns[0].Text != "design the PARSER carefully" {
		t.Errorf("turn0 = %+v", s.Turns[0])
	}
	if s.Turns[1].Role != "assistant" || s.Turns[1].Text != "here is the grammar" {
		t.Errorf("turn1 = %+v (model should map to assistant)", s.Turns[1])
	}
}

func TestSearchSessionsAtKeepsNamedProfileIsolated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GEMINI_CLI_HOME", "")
	profileHome := t.TempDir()
	wd := filepath.Join(home, "Code", "proj")
	hist := filepath.Join(profileHome, ".gemini", "history", "named-project")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(profileHome, ".gemini", "tmp", "named-project", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"sessionId":"named"}
{"$set":{"messages":[{"timestamp":"2026-09-23T10:00:00Z","type":"user","content":[{"text":"named profile turn"}]}]}}
`
	if err := os.WriteFile(filepath.Join(chats, "session-named.jsonl"), []byte(raw), 0o644); err != nil {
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

// writeGeminiFixtures seeds two sessions under wd's gemini project: one whose
// ONLY "user" turn is the <session_context> setup injection gemini-cli writes
// at the start of every session (no resumable content by gemini's own
// isIgnoredUserContent, aaf04ef2), and one with that same injection followed
// by a real exchange.
func writeGeminiFixtures(t *testing.T, home, wd string) {
	t.Helper()
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	contextOnly := `{"sessionId":"empty-g"}
{"$set":{"messages":[{"timestamp":"2026-09-15T00:00:00Z","type":"user","content":[{"text":"<session_context>\nThis is the Gemini CLI. We are setting up the context for our chat.\n...\n</session_context>"}]}]}}
`
	real := `{"sessionId":"real-g"}
{"$set":{"messages":[{"timestamp":"2026-09-15T01:00:00Z","type":"user","content":[{"text":"<session_context>\nThis is the Gemini CLI. We are setting up the context for our chat.\n...\n</session_context>"}]},{"timestamp":"2026-09-15T01:00:03Z","type":"user","content":[{"text":"what does this repo do"}]},{"timestamp":"2026-09-15T01:00:05Z","type":"model","content":[{"text":"It's a command center."}]}]}}
`
	if err := os.WriteFile(filepath.Join(chats, "session-empty.jsonl"), []byte(contextOnly), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chats, "session-real.jsonl"), []byte(real), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSessionContextInjectionExcludedFromGraph is a RED-first regression test
// for the residual half of Mission m-ac920c5c task t-e7e59015: aaf04ef2 fixed
// history.go's resume path but explicitly left this session-graph reader (the
// one Sessions()/commandem's cross-agent graph uses) untouched. Without the
// same isIgnoredGeminiUserContent filter, a session whose only turn is the
// setup injection is still counted as a real turn here (turns=1) and included
// in the graph with a blank "(untitled gemini session)" placeholder instead
// of being excluded entirely to match gemini's own hasResumableContent.
func TestSessionContextInjectionExcludedFromGraph(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := filepath.Join(home, "Code", "proj")
	writeGeminiFixtures(t, home, wd)

	got, err := Sessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1 (the context-only session has no resumable content and must be excluded): %+v", len(got), got)
	}
	if got[0].ID != "real-g" {
		t.Fatalf("kept the wrong session: %+v", got[0])
	}
	if got[0].Title != "what does this repo do" {
		t.Fatalf("title = %q, want the real first question", got[0].Title)
	}
}

// TestSearchSessionsExcludesSessionContextTurn is the chatsearch-side half of
// the same regression: parseConvReader appended the RAW session_context block
// to ConvSession.Turns as a literal "user" turn, so a chatsearch snippet could
// show gemini's internal setup blob instead of the user's real question, and
// a content-less session would surface in results at all.
func TestSearchSessionsExcludesSessionContextTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")
	writeGeminiFixtures(t, home, wd)

	got, err := SearchSessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1 (the context-only session has no searchable content): %+v", len(got), got)
	}
	s := got[0]
	if s.ID != "real-g" {
		t.Fatalf("kept the wrong session: %+v", s)
	}
	if len(s.Turns) != 2 {
		t.Fatalf("got %d turns, want 2 (the session_context injection must not appear as a turn): %+v", len(s.Turns), s.Turns)
	}
	for _, turn := range s.Turns {
		if strings.Contains(turn.Text, "session_context") {
			t.Fatalf("a turn leaked the session_context injection as a snippet: %+v", turn)
		}
	}
	if s.Title != "what does this repo do" {
		t.Fatalf("title = %q, want the real first question", s.Title)
	}
}

// discoveryHome returns a HOME the discoverer will not filter out as
// throwaway. It filters /tmp and /private/tmp, so prefer t.TempDir() (macOS
// /var/folders) and fall back to /var/tmp only when the temp dir sits under
// /tmp. Lane sandboxes deny writes to /var/tmp, so it is the last resort and
// the test skips, not fails, when even that is refused.
func discoveryHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if home != "/tmp" && home != "/private/tmp" &&
		!strings.HasPrefix(home, "/tmp/") && !strings.HasPrefix(home, "/private/tmp/") {
		return home
	}
	alt, err := os.MkdirTemp("/var/tmp", "commandem-discovery-")
	if err != nil {
		t.Skipf("temp dir %s is filtered as throwaway and /var/tmp is unwritable: %v", home, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(alt) })
	return alt
}
