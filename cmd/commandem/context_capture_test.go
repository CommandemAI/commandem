package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/memory"
)

func TestContextCaptureRecordsDeliveredAndConsideredCandidates(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	secret := strings.Join([]string{"sk-ant", "api03", "abcdefghijklmnop_qrstuvwxyz"}, "-")
	var candidates []memory.Scored
	for i := 0; i < 7; i++ {
		candidates = append(candidates, memory.Scored{Entry: memory.Entry{ID: string(rune('a' + i)), Project: "P", Text: "lesson"}, Score: float64(7 - i)})
	}
	seed := memorySeedCapture{Text: "seed " + secret, Delivered: candidates[:3], Candidates: candidates, Ranker: "term-overlap"}
	seq := 0
	base := func(context.Context, string, string) (string, string, float64, error) {
		return "done", "session-1", 0, nil
	}
	turn := withContextCapture(base, roleRow{Agent: "codex", Model: "fixture", Account: "work"}, turnContextCapture{
		RunID: func() string { return "run-1" }, Project: "P", WorkingDir: t.TempDir(),
		FirstTask: "task", FirstPrompt: "seeded task", Memory: seed, Sequence: &seq,
	})
	if _, _, _, err := turn(context.Background(), "seeded task", ""); err != nil {
		t.Fatal(err)
	}
	m, path, err := contextmanifest.Read("run-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), secret) {
		t.Fatal("raw secret persisted")
	}
	delivered, considered, hasTask, hasSeed := 0, 0, false, false
	for _, e := range m.Entries {
		if e.Kind == "search_result" && e.State == "delivered" {
			delivered++
		}
		if e.Kind == "search_result" && e.State == "considered" {
			considered++
		}
		hasTask = hasTask || e.Kind == "task"
		hasSeed = hasSeed || e.Kind == "memory_seed" && e.Redacted
	}
	if delivered != 3 || considered != 4 || !hasTask || !hasSeed || m.SessionID != "session-1" {
		t.Fatalf("manifest delivered=%d considered=%d task=%v seed=%v session=%q", delivered, considered, hasTask, hasSeed, m.SessionID)
	}
}

func TestContextCaptureFailureDoesNotBlockTurn(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", file)
	seq := 0
	called := false
	turn := withContextCapture(func(context.Context, string, string) (string, string, float64, error) {
		called = true
		return "done", "session", 0, nil
	}, roleRow{Agent: "codex"}, turnContextCapture{RunID: func() string { return "run-fail" }, FirstPrompt: "task", Sequence: &seq})
	result, _, _, err := turn(context.Background(), "task", "")
	if err != nil || !called || result != "done" {
		t.Fatalf("capture blocked the turn: result=%q called=%v err=%v", result, called, err)
	}
}
