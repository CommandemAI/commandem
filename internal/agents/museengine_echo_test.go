package agents

// Opt-in drift check against the REAL Muse binary, offline: COMMANDEM_MUSE_ECHO=1.
// The engine's `serve` is wrapped so Muse's built-in echo provider answers, in a
// throwaway HOME with no credentials. No sign-in, key, network model call or
// real provider is involved. It proves the handshake the engine depends on
// (initialize, session start, approval-mode check, turn, resume) still holds
// for the installed binary; it cannot prove tool approvals (echo makes no tool
// calls) or anything about a signed-in provider.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/musebin"
)

func TestMuseEchoProviderHandshake(t *testing.T) {
	if os.Getenv("COMMANDEM_MUSE_ECHO") != "1" {
		t.Skip("set COMMANDEM_MUSE_ECHO=1 to drive the installed muse binary with its echo provider")
	}
	real := musebin.Path()
	if real == "" {
		t.Skip("no muse binary on this machine")
	}
	root := t.TempDir()
	for _, d := range []string{"home", "project", "support"} {
		if err := os.Mkdir(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("MUSE_AUTH_PATH", filepath.Join(root, "no-auth.json"))
	t.Setenv("MUSE_NO_AUTO_UPDATE", "1")
	t.Setenv("XDG_CONFIG_HOME", "")
	wrapper := filepath.Join(root, "muse-echo")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(real, "'", "'\\''") + "' \"$@\" --provider echo\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", wrapper)

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "muse-echo", WorkingDir: filepath.Join(root, "project"), InteractiveApproval: true,
		approvalDecisions: make(chan decisionLine, 4), Autonomy: AutonomyStandard, approvalConversation: "muse-echo"}
	run := func(resume, prompt string) (string, string) {
		var text strings.Builder
		sid, err := runMuseApprovalTurn(ctx, opts, resume, prompt, func(e ChatEvent) {
			if e.Event == "delta" || e.Event == "message" {
				text.WriteString(e.Text)
			}
		})
		if err != nil {
			t.Fatalf("turn %q: %v", prompt, err)
		}
		return sid, text.String()
	}
	sid, out := run("", "hello echo")
	if sid == "" || !strings.Contains(out, "echo: hello echo") {
		t.Fatalf("first turn: sid=%q text=%q", sid, out)
	}
	sid2, out2 := run(sid, "again")
	if sid2 != sid || !strings.Contains(out2, "echo: again") {
		t.Fatalf("resume: sid=%q (want %q) text=%q", sid2, sid, out2)
	}
}
