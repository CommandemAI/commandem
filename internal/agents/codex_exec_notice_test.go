package agents

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// TestCodexExecSpawnNotice is the fake-process check the Codex Full sandbox
// fix left out. The watched app-server already discloses codexSandboxNotice.
// The exec transport must emit the same notice on a first turn and on resume,
// both while the sandbox stays on and after the owner lifts it.
func TestCodexExecSpawnNotice(t *testing.T) {
	for _, lifted := range []bool{false, true} {
		name := "confined"
		if lifted {
			name = "lifted"
		}
		t.Run(name, func(t *testing.T) {
			capturingCodexExec(t)
			// A slot-level support override must not hide the policy file
			// this test writes under COMMANDEM_HOME.
			t.Setenv("COMMANDEM_SUPPORT_DIR", "")
			t.Setenv("POLARIS_SUPPORT_DIR", "")
			if lifted {
				writeCodexSandboxLift(t)
			}
			dir := t.TempDir()
			snap := policy.SnapshotClaudeSandbox(dir)
			if snap.Lifted() != lifted {
				t.Fatalf("policy lift = %v, want %v (%+v)", snap.Lifted(), lifted, snap)
			}
			want := codexSandboxNotice(lifted, snap)
			other := codexSandboxNotice(!lifted, snap)
			if want == other || !isCodexSandboxDisclosure(want) {
				t.Fatalf("instrument cannot tell the two notices apart: %q vs %q", want, other)
			}
			sandboxArg := "workspace-write"
			if lifted {
				sandboxArg = "danger-full-access"
			}

			notices, argv, err := codexExecNoticeTurn(t, dir, "")
			if err != nil {
				t.Fatalf("first turn: %v\n%s", err, argv)
			}
			assertCodexExecNotice(t, "first turn", notices, argv, want, sandboxArg, false)

			notices, argv, err = codexExecNoticeTurn(t, dir, "exec-thread-1")
			if err != nil {
				t.Fatalf("resume: %v\n%s", err, argv)
			}
			assertCodexExecNotice(t, "resume", notices, argv, want, sandboxArg, true)

			notices, argv, err = codexExecNoticeTurn(t, dir, "exec-thread-1")
			if err != nil {
				t.Fatalf("second resume: %v\n%s", err, argv)
			}
			if len(sandboxNotices(notices)) != 0 {
				t.Fatalf("second resume repeated the spawn notice: %q\n%s", notices, argv)
			}
		})
	}
}

func codexExecNoticeTurn(t *testing.T, dir, resume string) (notices []string, argv string, err error) {
	t.Helper()
	capture := os.Getenv("PERSONA_CAPTURE")
	_ = os.Remove(capture)
	_, err = runAgentTurn(context.Background(), codexAgent{}, ChatOpts{
		WorkingDir: dir,
		Project:    "exec-notice",
		Mode:       "bypassPermissions",
		Autonomy:   AutonomyFull,
	}, resume, "hello", func(e ChatEvent) {
		if e.Event == "notice" {
			notices = append(notices, e.Text)
		}
	})
	body, readErr := os.ReadFile(capture)
	if readErr != nil && err == nil {
		err = readErr
	}
	return notices, string(body), err
}

func assertCodexExecNotice(t *testing.T, when string, notices []string, argv, want, sandboxArg string, resume bool) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(argv), "\n")
	if len(lines) == 0 || lines[0] != "exec" {
		t.Fatalf("%s did not take the exec transport:\n%s", when, argv)
	}
	if resume {
		if !strings.Contains(argv, "\nresume\n") || !strings.Contains(argv, "sandbox_mode="+sandboxArg) {
			t.Fatalf("%s argv is not a %s resume:\n%s", when, sandboxArg, argv)
		}
	} else if !strings.Contains(argv, "\n-s\n"+sandboxArg+"\n") {
		t.Fatalf("%s argv is not a %s first turn:\n%s", when, sandboxArg, argv)
	}
	got := sandboxNotices(notices)
	if len(got) != 1 || got[0] != want {
		t.Fatalf("%s spawn notice = %q, want %q", when, got, want)
	}
}

func sandboxNotices(notices []string) []string {
	var out []string
	for _, text := range notices {
		if isCodexSandboxDisclosure(text) {
			out = append(out, text)
		}
	}
	return out
}
