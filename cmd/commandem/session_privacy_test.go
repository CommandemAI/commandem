package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// A run staged from an incognito session (assist, handoff) must record that
// privacy even when the staging process itself was launched without it (the
// app's helper calls carry no COMMANDEM_PRIVACY_MODE).
func TestAssistAndHandoffInheritSessionPrivacy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLastChatSessionPrivacy("Origin", "sess-1", agents.PrivacyIncognito); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "handoff", "--from", "Origin", "Target", "Do", "it"); code != 0 {
		t.Fatalf("handoff %d: %s", code, out)
	}
	if got := stagedRunFor(t, "Target").Privacy; got != agents.PrivacyIncognito {
		t.Fatalf("handoff run privacy = %q, want incognito", got)
	}
	if code, out := execVerb(t, "assist", "Origin", "help", "me"); code != 0 {
		t.Fatalf("assist %d: %s", code, out)
	}
	store, _ := agents.LoadStore()
	found := false
	for _, r := range store.ListRuns() {
		if r.Project == "Origin" && r.Kind == "help" {
			found = true
			if r.Privacy != agents.PrivacyIncognito {
				t.Fatalf("assist run privacy = %q, want incognito", r.Privacy)
			}
		}
	}
	if !found {
		t.Fatal("no assist run")
	}
}

func TestStricterPrivacy(t *testing.T) {
	cases := [][3]string{
		{"standard", "incognito", "incognito"},
		{"incognito", "standard", "incognito"},
		{"strict", "incognito", "strict"},
		{"standard", "", "standard"},
		{"standard", "unknown", "unknown"},
	}
	for _, c := range cases {
		if got := agents.StricterPrivacy(c[0], c[1]); got != c[2] {
			t.Errorf("Stricter(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
}
