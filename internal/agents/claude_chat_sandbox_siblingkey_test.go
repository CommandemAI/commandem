package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Security review 2026-12-09 (HIGH): a chat's push key sits in its scratch
// directory, and the app TMPDIR is a granted root, so a second sandboxed chat
// (an unattended run) could read the first chat's key and sign requests as it.
// A real child under the SECOND chat's real floor profile must not read the
// first chat's scratch, while the first chat still reads its own.
func TestClaudeChatFloorDeniesSiblingChatScratch(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	if exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run() != nil {
		t.Skip("Seatbelt cannot nest here; this check needs a real profile")
	}
	floorTestEnv(t)
	workA, workB := t.TempDir(), t.TempDir()
	ctxA, cleanA, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: workA, Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanA()
	ctxB, cleanB, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: workB, Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanB()
	a, _ := ChatHookSandboxFrom(ctxA)
	b, _ := ChatHookSandboxFrom(ctxB)
	key := filepath.Join(a.Scratch, "commandem-push-auth.json")
	if err := os.WriteFile(key, []byte(`{"secret":"deadbeef"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cat := func(w ChatHookSandbox) error {
		name, args, err := w.Wrap("/bin/cat", []string{key})
		if err != nil {
			t.Fatal(err)
		}
		return exec.Command(name, args...).Run()
	}
	if err := cat(a); err != nil {
		t.Fatalf("the chat cannot read its own scratch (control): %v", err)
	}
	if err := cat(b); err == nil {
		t.Fatal("a second sandboxed chat read the first chat's push key")
	}
}
