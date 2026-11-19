package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// TestNudgeCodexRefusesWithoutOwnedSession proves the generalized ownership
// gate (mission 607 task 8) still refuses cleanly for a non-claude agent with
// nothing to verify -- roleFixture clears CODEX_HOME, so no archive exists at
// all, mirroring the existing claude refusal case in test/e2e/e2e_test.go.
func TestNudgeCodexRefusesWithoutOwnedSession(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("HOME", t.TempDir())

	code, out, stderr := roleVerb(t, "nudge", "role-fixture", "--agent", "codex", "--yes")
	if code != 1 {
		t.Fatalf("exit %d, want 1\nout=%s\nerr=%s", code, out, stderr)
	}
	if !strings.Contains(stderr, "no commandem-owned codex session") {
		t.Errorf("refusal should name the agent and the gate:\n%s", stderr)
	}
	if !strings.Contains(stderr, "--agent codex") {
		t.Errorf("refusal should point at `commandem chat ... --agent codex`:\n%s", stderr)
	}
}

// TestNudgeCodexVerifiesOwnershipAndComposesFromCodexHistory proves the other
// half: given a REAL codex archive (the exact rollout-file shape
// codexsource.ReadHistoryAt reads, seeded the same way
// internal/agents/codexresume_test.go does) and commandem's own last-chat
// pointer recorded under the new namespaced key
// (agents.ChatSessionStoreKey), the ownership gate verifies it and
// continuation composition proceeds -- proven by the FAILURE MODE: with no
// real codex binary on PATH, the turn attempt itself fails, and that failure
// must be a TURN failure ("nudge turn failed"), never the "no
// commandem-owned session" refusal a broken ownership check would produce.
func TestNudgeCodexVerifiesOwnershipAndComposesFromCodexHistory(t *testing.T) {
	dir := roleFixture(t, "")
	t.Setenv("HOME", t.TempDir())
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)

	sessDir := filepath.Join(codexHome, "sessions")
	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{
		"type": "session_meta", "payload": map[string]string{"id": "codex-owned", "cwd": dir},
	})
	userMsg, _ := json.Marshal(map[string]any{
		"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": "finish the policy migration"},
	})
	data := string(meta) + "\n" + string(userMsg) + "\n" +
		`{"type":"event_msg","payload":{"type":"agent_message","message":"moved the first three call sites"}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessDir, "rollout-date-codex-owned.jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLastChatSession(agents.ChatSessionStoreKey("role-fixture", "codex", ""), "codex-owned"); err != nil {
		t.Fatal(err)
	}

	// No real codex binary: point at a path that cannot exist so the turn
	// fails fast and predictably, rather than actually spending a codex
	// invocation or hanging on a real network/auth attempt.
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "does-not-exist"))

	code, out, stderr := roleVerb(t, "nudge", "role-fixture", "--agent", "codex", "--yes")
	if code != 1 {
		t.Fatalf("exit %d, want 1\nout=%s\nerr=%s", code, out, stderr)
	}
	if strings.Contains(stderr, "no commandem-owned") {
		t.Fatalf("ownership gate refused a session it should have verified:\n%s", stderr)
	}
	if !strings.Contains(stderr, "nudge turn failed") {
		t.Errorf("want a turn-execution failure (proving ownership + composition succeeded first), got:\n%s", stderr)
	}
}
