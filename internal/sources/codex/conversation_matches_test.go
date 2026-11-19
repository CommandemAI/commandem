package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestReadConversationMatchesPreservesModernAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	body := `{"type":"session_meta","payload":{"id":"fixture"}}` + "\n" +
		`{"type":"event_msg","payload":{"type":"user_message","message":"legacy-only needle"}}` + "\n" +
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"modern needle"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"needle", "legacy-only", "absent"} {
		cs, hits, err := ReadConversationMatches(path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) {
			return turn, strings.Contains(turn.Text, query)
		}, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if query == "needle" {
			want = 1
		}
		if cs.ID != "fixture" || hits != want || len(cs.Turns) != want {
			t.Fatalf("query=%s hits=%d turns=%d", query, hits, len(cs.Turns))
		}
		if len(cs.Turns) > 0 && cs.Turns[0].Text != "modern needle" {
			t.Fatal("legacy event displaced authoritative modern turn")
		}
	}
}

func TestReadConversationMatchesDisclosesOversizedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	body := `{"type":"event_msg","payload":{"type":"user_message","message":"match"}}` + "\n" + strings.Repeat("x", 8*1024*1024) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cs, hits, err := ReadConversationMatches(path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) { return turn, true }, 1)
	if err != nil || hits != 1 || len(cs.Turns) != 1 || cs.Omissions == nil || cs.Omissions.OversizedRecords != 1 || cs.Omissions.RecordPositions[0] != 2 {
		t.Fatal("oversized record was not skipped with explicit omission evidence")
	}
}

func TestReadConversationMatchesContextDiscardsCancelledPartialResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"event_msg","payload":{"type":"user_message","message":"one"}}`+"\n"+`{"type":"event_msg","payload":{"type":"user_message","message":"two"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cs, hits, err := ReadConversationMatchesContext(ctx, path, func(turn sessiongraph.ConvTurn) (sessiongraph.ConvTurn, bool) { cancel(); return turn, true }, 1)
	if !errors.Is(err, context.Canceled) || hits != 0 || len(cs.Turns) != 0 {
		t.Fatalf("cancelled partial result hits=%d turns=%d error=%v", hits, len(cs.Turns), err)
	}
}
