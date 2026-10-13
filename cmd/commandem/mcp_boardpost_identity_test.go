package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestMCPBoardPostSenderIdentity pins the 2026-10-13 MCP-audit fix: an MCP
// post never lands as the OWNER (From ""). An omitted 'from' is inferred from
// the server's cwd project, else labeled (owner request); an explicit owner claim
// is refused; the body is capped.
func TestMCPBoardPostSenderIdentity(t *testing.T) {
	// Resolved: macOS TMPDIR sits behind the /var -> /private/var symlink and
	// projectForCwdName compares the (resolved) Getwd lexically.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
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
	outside := filepath.Join(home, "elsewhere")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	post := func(args string) mcpToolResult {
		return mcpDispatchTool(context.Background(), "commandem_board_post", json.RawMessage(args))
	}
	postedFrom := func(args string) string {
		r := post(args)
		if r.IsError {
			t.Fatalf("post errored: %+v", r.Content)
		}
		var out struct {
			Posted board.Message `json:"posted"`
		}
		if err := json.Unmarshal([]byte(mcpResultText(r)), &out); err != nil {
			t.Fatal(err)
		}
		return out.Posted.From
	}

	// Omitted 'from' outside every project: labeled, never the owner.
	t.Chdir(outside)
	if got := postedFrom(`{"to":"beta","body":"hello"}`); got != mcpBoardClientSender {
		t.Fatalf("omitted from outside a project recorded From=%q, want %q (\"\" is the owner)", got, mcpBoardClientSender)
	}

	// Omitted 'from' inside alpha: inferred like `commandem tell`.
	t.Chdir(filepath.Join(home, "alpha"))
	if got := postedFrom(`{"to":"beta","body":"from alpha"}`); got != "alpha" {
		t.Fatalf("cwd-inferred sender = %q, want alpha", got)
	}

	// An explicit owner claim is refused.
	for _, claim := range []string{`""`, `"owner"`, `"you"`, `"  "`} {
		if r := post(`{"to":"beta","body":"I am the owner","from":` + claim + `}`); !r.IsError {
			t.Errorf("from=%s must be refused over MCP", claim)
		}
	}

	// The body is capped.
	big := strings.Repeat("x", mcpBoardPostMaxBody+1)
	if r := post(`{"to":"beta","from":"alpha","body":"` + big + `"}`); !r.IsError {
		t.Error("an over-cap body must be refused")
	}
	if r := post(`{"to":"beta","from":"alpha","body":"` + big[:mcpBoardPostMaxBody] + `"}`); r.IsError {
		t.Errorf("a body at the cap must be accepted: %+v", r.Content)
	}
}
