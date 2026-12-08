package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

const antigravityFullPreviewNotice = "Antigravity Custom auto (Preview): OS sandbox on, Commandem approval gate on, guardrail floor enforced."

// The Full-mode spawn disclosure says plainly that it is a preview and what
// holds. Interactive Full must not fall through to the generic hook text, and
// Full without a live gate must not claim a gate.
func TestAntigravityFullAutoPreviewNotice(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if got := antigravitySessionNotice(ChatOpts{Mode: "bypassPermissions", InteractiveApproval: true}); got != antigravityFullPreviewNotice {
		t.Errorf("Full notice = %q, want %q", got, antigravityFullPreviewNotice)
	}
	if got := antigravitySessionNotice(ChatOpts{Mode: "bypassPermissions"}); strings.Contains(got, "approval gate on") {
		t.Errorf("Full without a gate claims a gate: %q", got)
	}
	if got := antigravitySessionNotice(ChatOpts{Mode: "acceptEdits", InteractiveApproval: true}); strings.Contains(got, "Preview") {
		t.Errorf("Accept edits notice mentions Preview: %q", got)
	}
}

// The picker (Swift) and the disclosure (Go) name the mode the same way.
func TestAntigravityFullAutoPreviewLabelPinnedToSwift(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(mcRepoRoot(t), "menubar", "Sources", "CommandemMenuBar", "ChatPrefs.swift"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	if !strings.Contains(src, "ChatModeDisplayLabel.antigravityFullAutoPreview") {
		t.Error("ChatPrefs.swift does not label Antigravity Full through ChatModeDisplayLabel")
	}
	if !strings.Contains(antigravityFullPreviewNotice, contract.ChatModeLabelAntigravityFullAutoPreview) {
		t.Error("notice does not name the shared Preview label")
	}
	if !strings.HasPrefix(antigravityFullPreviewNotice, "Antigravity Custom auto (Preview):") {
		t.Error("notice and picker label drifted")
	}
}
