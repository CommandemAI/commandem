package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Blocker 5 (Mission m-625f8d30): a Claude Custom auto spawn says what Custom
// auto lifts. Before this, its spawn output was byte-identical to Guarded.
func TestClaudeCustomAutoSpawnDisclosesLifts(t *testing.T) {
	f := newChatTransportCLI(t)
	fake := filepath.Join(f.home, "claude-idle")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ncat >/dev/null\n"), 0700); err != nil {
		t.Fatal(err)
	}
	stream := func(autonomy string) string {
		out, stderr, code := f.run([]string{"COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_CHAT_APPROVE=1"},
			"chat", "transport-smoke", "--agent", "claude", "--mode", "bypassPermissions", "--autonomy", autonomy)
		if code != 0 {
			t.Fatalf("chat --autonomy %s exit=%d stderr=%s", autonomy, code, stderr)
		}
		return out
	}
	full := stream("full")
	if !strings.Contains(full, "Custom auto") || !strings.Contains(full, "git push") {
		t.Fatalf("CUSTOM_AUTO_NOT_DISCLOSED: %s", full)
	}
	if guarded := stream("guarded"); strings.Contains(guarded, "Custom auto lifts") {
		t.Fatalf("GUARDED_CLAIMS_CUSTOM_AUTO: %s", guarded)
	}
}
