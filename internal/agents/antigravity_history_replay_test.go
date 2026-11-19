package agents

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/sources/antigravity"
)

func TestAntigravityResumeReplaysNamedAccountHistory(t *testing.T) {
	const session = "11111111-2222-3333-4444-555555555555"
	defaultHome := t.TempDir()
	t.Setenv("HOME", defaultHome)
	profile := agentaccount.Profile{Name: "sample-account", Home: t.TempDir()}
	profileHome := profile.RuntimeHome("antigravity")
	writeTranscript := func(home, transcript string) {
		t.Helper()
		path := antigravity.TranscriptPath(home, session)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(transcript+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeTranscript(defaultHome, `{"type":"USER_INPUT","status":"DONE","created_at":"2026-11-17T12:00:00Z","content":"wrong account"}`)
	writeTranscript(profile.Home, `{"type":"USER_INPUT","status":"DONE","created_at":"2026-11-17T12:01:00Z","content":"saved question"}
{"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-17T12:01:03Z","content":"saved answer"}`)
	var output strings.Builder
	opts := ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), ResumeID: session, Account: profile.Name, AgentHome: profileHome}
	if err := ChatViaAgent(t.Context(), &antigravityAgent{}, opts, strings.NewReader(""), &output); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	var messages []ChatEvent
	var sessions int
	for {
		var event ChatEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch event.Event {
		case "session":
			if event.Session != session {
				t.Fatalf("resumed session = %q, want %q", event.Session, session)
			}
			sessions++
		case "message":
			messages = append(messages, event)
		}
	}
	if sessions != 1 || len(messages) != 2 {
		t.Fatalf("got %d session events and %d messages, want 1 session and 2 messages", sessions, len(messages))
	}
	for i, want := range []struct{ role, text, stamp string }{
		{"user", "saved question", "2026-11-17T12:01:00Z"},
		{"assistant", "saved answer", "2026-11-17T12:01:03Z"},
	} {
		got := messages[i]
		if !got.Historical || got.Role != want.role || got.Text != want.text || got.Ts != want.stamp {
			t.Fatalf("message %d: got (%t, %q, %q, %q), want historical (%q, %q, %q)",
				i, got.Historical, got.Role, got.Text, got.Ts, want.role, want.text, want.stamp)
		}
	}
}
