package agents

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

// TestCodexApprovalEnabledRefusesUnattended: an unattended launch never gains
// the watched approval transport, even with a watching client flag set, the
// same as MuseApprovalEnabled (audit 2026-12-09, finding A).
func TestCodexApprovalEnabledRefusesUnattended(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	base := ChatOpts{InteractiveApproval: true, Mode: "default", Autonomy: AutonomyGuarded}
	if !CodexApprovalEnabled(base) {
		t.Fatal("control: an attended interactive chat must keep the watched transport")
	}
	un := base
	un.Unattended = true
	if CodexApprovalEnabled(un) {
		t.Fatal("CodexApprovalEnabled admitted an Unattended launch")
	}
}

// TestCodexFullAutoKeepsSandboxWithoutExplicitLift pins the owner decision of
// 2026-12-05: Full autonomy keeps Codex's workspace-write sandbox; only the
// explicit unsandboxed setting ([claude_sandbox] mode = "off" in the global
// policy.toml, the launcher floor's engine-wide lift) starts it with
// danger-full-access. Both branches disclose at spawn.
func TestCodexFullAutoKeepsSandboxWithoutExplicitLift(t *testing.T) {
	codexApprovalFixture(t)
	for _, tc := range []struct {
		name   string
		lift   bool
		notice string
	}{
		{"full-default", false, "Codex runs in its workspace-write sandbox"},
		{"full-lifted", true, "Codex sandbox lifted by the owner"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := os.Getenv("COMMANDEM_HOME")
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			pol := filepath.Join(home, "policy.toml")
			_ = os.Remove(pol)
			if tc.lift {
				t.Setenv("COMMANDEM_TEST_EXPECT_FULL_ACCESS", "1")
				if err := os.WriteFile(pol, []byte("[claude_sandbox]\nmode = \"off\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				defer os.Remove(pol)
			} else {
				t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
			var notices []string
			sid, err := runCodexApprovalTurn(ctx, opts, "", "summary-only", func(e ChatEvent) {
				if e.Event == "notice" {
					notices = append(notices, e.Text)
				}
			})
			if err != nil || sid != "owned-thread" {
				t.Fatalf("%s: wrong sandbox/approval policy at thread start (fixture rejected it): sid=%q err=%v", tc.name, sid, err)
			}
			if !strings.Contains(strings.Join(notices, "\n"), tc.notice) {
				t.Fatalf("%s: spawn disclosure missing %q; notices=%q", tc.name, tc.notice, notices)
			}
		})
	}
}

// isCodexSandboxDisclosure lets notice-counting tests ignore the Full-mode
// spawn disclosure, which is asserted on its own above.
func isCodexSandboxDisclosure(text string) bool {
	return strings.HasPrefix(text, "Codex runs in its workspace-write sandbox") || strings.HasPrefix(text, "Codex sandbox lifted by the owner") ||
		strings.HasPrefix(text, "Codex sandbox also allows writes to:") // lane-store grant disclosure (m-6b207f98 gap 5)
}

// writeCodexSandboxLift turns on the owner's explicit unsandboxed setting in
// the test's private global policy.toml.
func writeCodexSandboxLift(t *testing.T) {
	t.Helper()
	home := os.Getenv("COMMANDEM_HOME")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "policy.toml"), []byte("[claude_sandbox]\nmode = \"off\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestCodexUnattendedFullStaysWatchedAndSandboxed (Opus review 2026-12-09,
// blocking 3): an unattended Full turn keeps the watched transport, where
// deny rules run, gets no cards or steering, and never honors the lift.
func TestCodexUnattendedFullStaysWatchedAndSandboxed(t *testing.T) {
	codexApprovalFixture(t)
	opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, Unattended: true}
	if !codexWatchedTransport(opts) || CodexApprovalEnabled(opts) {
		t.Fatalf("unattended Full: watched=%v cards=%v, want watched with no cards", codexWatchedTransport(opts), CodexApprovalEnabled(opts))
	}
	writeCodexSandboxLift(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var notices []string
	sid, err := runCodexApprovalTurn(ctx, opts, "", "summary-only", func(e ChatEvent) {
		if e.Event == "notice" {
			notices = append(notices, e.Text)
		}
	})
	if err != nil || sid != "owned-thread" {
		t.Fatalf("unattended Full with the lift did not keep workspace-write (fixture rejected it): sid=%q err=%v", sid, err)
	}
	if !strings.Contains(strings.Join(notices, "\n"), "Codex runs in its workspace-write sandbox") {
		t.Fatalf("unattended spawn disclosure missing; notices=%q", notices)
	}
}

// TestCodexFullWideningBeatsEveryEarlyAccept (third review 2026-12-09): a
// request that widens the sandbox must never be accepted by an earlier
// path (a saved grant, a legacy policy allow, a sub-agent thread) while
// Full runs without the lift. Each case must end in the widening decline.
func TestCodexFullWideningBeatsEveryEarlyAccept(t *testing.T) {
	codexApprovalFixture(t)
	for _, tc := range []struct{ name, prompt, setup string }{
		{"full-savedgrant-network", "network-expansion", "grant"},
		{"full-legacyallow-network", "network-expansion", "allow"},
		{"full-child-network", "child-network", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := os.Getenv("COMMANDEM_HOME")
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			pol := filepath.Join(home, "policy.toml")
			_ = os.Remove(pol)
			t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
			root := t.TempDir()
			t.Setenv("COMMANDEM_TEST_FIXTURE_CWD", root)
			project := "widen-" + tc.setup
			switch tc.setup {
			case "grant":
				actions, err := policy.GrantCommand(root, root, "ls")
				if err != nil || len(actions) == 0 {
					t.Fatalf("INSTRUMENT_INVALID: no grant actions for ls: %v", err)
				}
				if err := policy.AddGrant(project, "", "codex", "project", actions); err != nil {
					t.Fatal(err)
				}
			case "allow":
				if err := os.WriteFile(pol, []byte("allow = [\"ls\"]\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				defer os.Remove(pol)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			decisions := make(chan decisionLine, 2)
			opts := ChatOpts{WorkingDir: root, Project: project, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalDecisions: decisions}
			var joined string
			if _, err := runCodexApprovalTurn(ctx, opts, "owned-thread", tc.prompt, func(e ChatEvent) {
				joined += e.Event + " " + e.Text + "\n"
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
				}
			}); err != nil {
				t.Fatalf("turn failed: %v\n%s", err, joined)
			}
			if strings.Contains(joined, "confirm ") || strings.Contains(joined, "decision=accept") || !strings.Contains(joined, "asked to widen its sandbox") {
				t.Fatalf("a widening request was not declined before the early accept:\n%s", joined)
			}
		})
	}
}

// TestCodexHandlerChecksWideningBeforeAnyAccept is a structural guard: in
// runCodexApprovalTurn's request handler, the Full widening decline must
// come before every reply that can accept (a literal "accept" or a
// computed decision). A new accept path above it fails this test.
func TestCodexHandlerChecksWideningBeforeAnyAccept(t *testing.T) {
	src, err := os.ReadFile("codexapproval.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	start := strings.Index(s, "if err := json.Unmarshal(msg.Params, &p); err != nil {")
	if start < 0 {
		t.Fatal("INSTRUMENT_INVALID: request handler not found")
	}
	body := s[start:]
	check := strings.Index(body, "if fullAuto && !fullLifted && nativeExpansion {")
	if check < 0 {
		t.Fatal("widening decline not found in the request handler")
	}
	accepts := regexp.MustCompile(`reply\(msg\.ID, (\"accept\"|decision)\)`).FindAllStringIndex(body, -1)
	if len(accepts) == 0 {
		t.Fatal("INSTRUMENT_INVALID: no accept replies found")
	}
	for _, loc := range accepts {
		if loc[0] < check {
			line := strings.Count(s[:start+loc[0]], "\n") + 1
			t.Errorf("codexapproval.go:%d can accept before the widening decline", line)
		}
	}
}

// TestCodexFullSubAgentProtectedTargetStops: under Full a sub-agent's
// command to a protected target (~/.ssh) is declined, as the parent's is
// (parity gap 8); before, the sub-agent path accepted it unchecked.
func TestCodexFullSubAgentProtectedTargetStops(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_UNTRUSTED", "1")
	root := t.TempDir()
	t.Setenv("COMMANDEM_TEST_FIXTURE_CWD", root)
	for _, tc := range []struct{ prompt, want string }{
		{"child-ssh", "Denied a sub-agent command: protected entry"},
		// Fail closed: an unannounced item has no diff to check.
		{"child-unannounced-file", "Sub-agent file change lacked a concrete diff; denied"},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			opts := ChatOpts{WorkingDir: root, Project: "child-ssh", Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
			var joined string
			if _, err := runCodexApprovalTurn(ctx, opts, "owned-thread", tc.prompt, func(e ChatEvent) {
				joined += e.Event + " " + e.Text + "\n"
			}); err != nil {
				t.Fatalf("turn failed: %v\n%s", err, joined)
			}
			if strings.Contains(joined, "decision=accept") || !strings.Contains(joined, tc.want) {
				t.Fatalf("a Full sub-agent request was not stopped (want %q):\n%s", tc.want, joined)
			}
		})
	}
}
