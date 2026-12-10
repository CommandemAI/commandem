package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Security review 2026-12-09 (HIGH): the chat scratch folder holds each chat's
// push key. Every provider sandbox Commandem builds from the shared terminal
// denial list must refuse reads there, not only the Claude chat floor.
func TestProviderSandboxesDenyChatScratchReads(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("Seatbelt is macOS only")
	}
	if exec.Command("/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)", "/usr/bin/true").Run() != nil {
		t.Skip("Seatbelt cannot nest here; this check needs a real profile")
	}
	floorTestEnv(t)
	chats := filepath.Join(os.TempDir(), "cmdm-chats", "cOTHER")
	if err := os.MkdirAll(chats, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(chats, "commandem-push-auth.json")
	if err := os.WriteFile(key, []byte(`{"secret":"deadbeef"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	reads := terminalSandboxReadDenials()
	builders := map[string]func() (string, []string, bool){
		"gemini/custom-acp (WrapConfined)": func() (string, []string, bool) {
			return sandbox.WrapConfined("/bin/cat", []string{key}, []string{work}, reads...)
		},
		"antigravity (WrapWriteConfinedWithProtectedFiles)": func() (string, []string, bool) {
			return sandbox.WrapWriteConfinedWithProtectedFiles("/bin/cat", []string{key}, []string{work}, nil, reads...)
		},
		"runner full (WrapConfinedWithProtectedFiles)": func() (string, []string, bool) {
			return sandbox.WrapConfinedWithProtectedFiles("/bin/cat", []string{key}, []string{work}, nil, reads...)
		},
		"runner loopback (WrapLoopbackOnly)": func() (string, []string, bool) {
			return sandbox.WrapLoopbackOnly("/bin/cat", []string{key}, reads...)
		},
	}
	// Control: the same builder with no denials reads the key, so a failure
	// below is the denial and not a broken profile.
	if n, a, ok := sandbox.WrapConfined("/bin/cat", []string{key}, []string{work}); !ok || exec.Command(n, a...).Run() != nil {
		t.Fatal("control: an undenied sandbox could not read the key")
	}
	for name, build := range builders {
		n, a, ok := build()
		if !ok {
			t.Fatalf("%s: sandbox unavailable", name)
		}
		if err := exec.Command(n, a...).Run(); err == nil {
			t.Errorf("%s read another chat's push key", name)
		}
	}
}
