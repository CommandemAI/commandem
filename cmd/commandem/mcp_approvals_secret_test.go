package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/approvals"
)

// TestMCPApprovalsOmitsSocketAndNonce pins the 2026-10-13 MCP-audit fix: the
// socket path + nonce are what AUTHORIZE a decision, so an MCP client must see
// the pending card but never the means to answer it.
func TestMCPApprovalsOmitsSocketAndNonce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sock = "/tmp/commandem-mcp-audit-test.sock"
	const nonce = "nonce-0123456789abcdef"
	if err := approvals.Write(approvals.Entry{ID: "a1", Project: "p", Tool: "Bash",
		Preview: "git push", Socket: sock, Nonce: nonce, Kind: "override",
		OwnerPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	res := mcpToolApprovals()
	if res.IsError {
		t.Fatalf("approvals tool errored: %+v", res)
	}
	text := mcpResultText(res)
	if strings.Contains(text, sock) || strings.Contains(text, nonce) {
		t.Fatalf("MCP approvals leaked the socket/nonce:\n%s", text)
	}
	var out struct {
		Approvals []map[string]any `json:"approvals"`
		Count     int              `json:"count"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("output not JSON: %v\n%s", err, text)
	}
	if out.Count != 1 || len(out.Approvals) != 1 {
		t.Fatalf("want one approval, got %+v", out)
	}
	a := out.Approvals[0]
	for _, k := range []string{"socket", "nonce"} {
		if _, ok := a[k]; ok {
			t.Errorf("key %q present in MCP output", k)
		}
	}
	// The card's displayable content survives.
	if a["id"] != "a1" || a["tool"] != "Bash" || a["preview"] != "git push" || a["kind"] != "override" {
		t.Errorf("card content lost: %+v", a)
	}
}
