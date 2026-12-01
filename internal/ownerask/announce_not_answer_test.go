package ownerask

// Mission m-5ff993a5 (Admiral on iOS, Android and web): a note a paired device
// stages for @admiral through `POST /api/admiral/say` is an ANNOUNCE. It must
// never count as the owner's answer to a step (FindAnswer), otherwise a stray
// phone message could close a decision step. The app delivers every announce
// with the "automatic v1: operator_note" wire prefix, which the transcript
// reader marks Injected; this pins that FindAnswer honors it for every header
// framing an announce can carry (device note, peer note, owner-origin note).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

const announceWirePrefix = "⟳ commandem automatic v1: operator_note\n\n"

func writeAnswerTranscript(t *testing.T, workDir, sid string, turns [][3]string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", claude.EncodePath(workDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, tr := range turns { // role, uuid, text
		line, _ := json.Marshal(map[string]any{
			"type": tr[0], "uuid": tr[1], "timestamp": "2026-12-01T10:0" + string(rune('0'+i)) + ":00Z",
			"message": map[string]any{"role": tr[0], "content": tr[2]},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnnouncedMessageNeverCountsAsAnOwnerAnswer(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	work := filepath.Join(root, "work")
	const sid = "11111111-2222-4333-8444-555555555555"
	opts := []string{"Ship it", "Hold"}
	ask := AnswerOptions{ChatRef: sid, WorkingDir: work, Anchor: AnchorPrefix + "ask-1",
		DecisionStep: true, Options: opts, TaskID: "t-1", PrivacyMode: "standard"}

	// Control: a reply the owner TYPED, matching an option, does answer. A
	// check that cannot go green proves nothing when it stays red.
	writeAnswerTranscript(t, work, sid, [][3]string{
		{"assistant", "ask-1", "Ship or hold?"},
		{"user", "typed-1", "Ship it"},
	})
	if got := FindAnswer(ask); !got.Answered {
		t.Fatalf("control: a typed option reply must answer the step: %+v", got)
	}

	for name, body := range map[string]string{
		"device note (what /api/admiral/say stages)": "[note] Via paired device: Ship it",
		"owner-origin note":                          "[operator from the owner] Ship it",
		"peer note":                                  "[note from @codex-1] (From another agent lane, not the owner.)\n\nShip it",
		"device note naming the step":                "[note] Via paired device: t-1 Ship it",
	} {
		writeAnswerTranscript(t, work, sid, [][3]string{
			{"assistant", "ask-1", "Ship or hold?"},
			{"user", "ann-1", announceWirePrefix + body},
		})
		if got := FindAnswer(ask); got.Answered {
			t.Errorf("%s: an announced message must not answer a step: %+v", name, got)
		}
	}

	// Task steps use a different branch of FindAnswer; same rule.
	task := AnswerOptions{ChatRef: sid, WorkingDir: work, Anchor: AnchorPrefix + "ask-1",
		TaskStep: true, Options: []string{"Done"}, TaskID: "t-1", PrivacyMode: "standard"}
	writeAnswerTranscript(t, work, sid, [][3]string{
		{"assistant", "ask-1", "Please sign in"},
		{"user", "ann-2", announceWirePrefix + "[note] Via paired device: Done"},
	})
	if got := FindAnswer(task); got.Answered {
		t.Errorf("task step: an announced message must not answer it: %+v", got)
	}
}
