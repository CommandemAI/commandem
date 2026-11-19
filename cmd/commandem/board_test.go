package main

// Mission 559: board content carries no untrusted-content framing at the
// point it's rendered for agent consumption, unlike internal/a2a's
// battery-validated Envelope. This test proves the board-specific
// EnvelopePreamble (internal/board) shows up in both agent-facing read
// surfaces -- the commandem_board MCP tool result and `commandem board
// --json` -- and that it is NOT a2a's wording verbatim (board is durable,
// pull-only mail; a2a is ephemeral, push-delivered steering).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestBoardContentCarriesUntrustedContentFraming(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"alpha", "beta"} {
		repo := filepath.Join(home, name)
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: repo}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	// Post alpha -> beta via the real `tell` verb.
	if code, out := execVerb(t, "tell", "beta", "hello", "--from", "alpha"); code != 0 {
		t.Fatalf("tell failed (code %d): %s", code, out)
	}

	// Read back over MCP: the commandem_board tool result must carry the
	// board-specific framing (decoded, since the raw JSON text escapes the
	// preamble's newlines and would never substring-match the Go constant).
	result := mcpDispatchTool(context.Background(), "commandem_board",
		json.RawMessage(`{"project":"beta"}`))
	if result.IsError || len(result.Content) == 0 {
		t.Fatalf("board read errored: %+v", result.Content)
	}
	var mcpOut struct {
		ContentNotice string `json:"content_notice"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &mcpOut); err != nil {
		t.Fatalf("commandem_board result JSON: %v", err)
	}
	if mcpOut.ContentNotice != board.EnvelopePreamble {
		t.Errorf("commandem_board result content_notice = %q, want %q", mcpOut.ContentNotice, board.EnvelopePreamble)
	}

	// Read back over the CLI: `commandem board --json` must carry it too.
	code, cliOut := execVerb(t, "board", "beta", "--json")
	if code != 0 {
		t.Fatalf("board --json failed (code %d): %s", code, cliOut)
	}
	var cliOutDecoded struct {
		ContentNotice string `json:"content_notice"`
	}
	if err := json.Unmarshal([]byte(cliOut), &cliOutDecoded); err != nil {
		t.Fatalf("`commandem board --json` output JSON: %v\noutput: %s", err, cliOut)
	}
	if cliOutDecoded.ContentNotice != board.EnvelopePreamble {
		t.Errorf("`commandem board --json` content_notice = %q, want %q", cliOutDecoded.ContentNotice, board.EnvelopePreamble)
	}

	// Board's framing is its own wording, not a2a's -- the design decision
	// (durable pull-based mail vs ephemeral push-delivered steering) is
	// enforced in code, not just in a comment.
	if board.EnvelopePreamble == a2a.EnvelopePreamble {
		t.Error("board.EnvelopePreamble must not equal a2a.EnvelopePreamble; board needs its own wording")
	}
}
