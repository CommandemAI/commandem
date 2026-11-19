package gemini

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestReadConversationMatchesUsesLatestSnapshotAndBoundedProjection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-fixture.jsonl")
	body := `{"sessionId":"fixture"}` + "\n" +
		`{"$set":{"messages":[{"type":"user","content":[{"text":"superseded needle"}]}]}}` + "\n" +
		`{"$set":{"messages":[{"type":"user","content":[{"text":"needle first"}]},{"type":"model","content":[{"text":"needle second"}]},{"type":"user","content":[{"text":"<session_context>needle ignored</session_context>"}]}]}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cs, hits, err := ReadConversationMatches(path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) {
		ok := strings.Contains(turn.Text, "needle")
		turn.Text = "bounded projection"
		return turn, ok
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if cs.ID != "fixture" || hits != 2 || len(cs.Turns) != 1 || cs.Turns[0].Text != "bounded projection" {
		t.Fatalf("hits=%d turns=%d", hits, len(cs.Turns))
	}
}

func TestReadConversationMatchesDisclosesOversizedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-fixture.jsonl")
	body := `{"$set":{"messages":[{"type":"user","content":[{"text":"match"}]}]}}` + "\n" + strings.Repeat("x", 16*1024*1024) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cs, hits, err := ReadConversationMatches(path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) { return turn, true }, 1)
	if err != nil || hits != 0 || len(cs.Turns) != 0 || !cs.CurrentSnapshotUnknown || cs.Omissions == nil || cs.Omissions.OversizedRecords != 1 || cs.Omissions.RecordPositions[0] != 2 {
		t.Fatal("oversized record was not skipped with explicit omission evidence")
	}
	legacy, ok := ReadConversation(path)
	if !ok || len(legacy.Turns) != 1 || legacy.CurrentSnapshotUnknown || legacy.Omissions != nil {
		t.Fatal("selected matching changed the ordinary reader contract")
	}
}

func TestReadConversationMatchesContextDiscardsCancelledPartialResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.jsonl")
	if err := os.WriteFile(path, []byte(`{"$set":{"messages":[{"type":"user","content":[{"text":"one"}]},{"type":"model","content":[{"text":"two"}]}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cs, hits, err := ReadConversationMatchesContext(ctx, path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) { cancel(); return turn, true }, 1)
	if !errors.Is(err, context.Canceled) || hits != 0 || len(cs.Turns) != 0 {
		t.Fatalf("cancelled partial result hits=%d turns=%d error=%v", hits, len(cs.Turns), err)
	}
}
