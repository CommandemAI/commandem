package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Beta policy (owner, Dec 5): every Antigravity mode keeps a sandbox until
// its sandbox fix lands, so Full access is refused with a plain reason.
// Ask (default) is the control: it must still spawn.
func TestAntigravityFullAccessOffForBeta(t *testing.T) {
	a := &antigravityAgent{}
	full := a.Command(context.Background(), "", "", "", "", "bypassPermissions", "")
	if full.Err == nil || !strings.Contains(full.Err.Error(), "Full access is off") {
		t.Fatalf("plain Full spawn must be refused, got err=%v argv=%q", full.Err, full.Args)
	}
	if err := antigravityModeRefusal(ChatOpts{Mode: "bypassPermissions", InteractiveApproval: true}); err == nil {
		t.Fatal("interactive Full spawn must be refused")
	}
	for _, mode := range []string{"", "default", "plan", "acceptEdits"} {
		if err := antigravityModeRefusal(ChatOpts{Mode: mode, InteractiveApproval: true}); err != nil {
			t.Fatalf("mode %q must still spawn: %v", mode, err)
		}
	}
	ask := a.Command(context.Background(), "", "", "", "", "default", "")
	if ask.Err != nil || !strings.Contains(strings.Join(ask.Args, " "), "--sandbox") {
		t.Fatalf("Ask must still spawn sandboxed: err=%v argv=%q", ask.Err, ask.Args)
	}
}

// The picker shows the same reason the spawn refuses with.
func TestAntigravityFullAccessOffReasonMatchesSwift(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(mcRepoRoot(t), "menubar", "Sources", "CommandemMenuBar", "ChatPrefs.swift"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"`+AntigravityFullAccessOffReason+`"`) {
		t.Fatal("ChatPrefs.swift antigravityFullAccessOffReason drifted from Go's AntigravityFullAccessOffReason")
	}
}
