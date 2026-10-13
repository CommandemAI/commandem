package agents

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// TestChatRefusesForeignResumeEndToEnd reproduces the 2026-10-13 Kinemeter
// incident through the REAL Chat() pipeline (not just the unit-level
// verifyResumeOwnership check): a chat for project "Kinemeter" is asked to
// --resume a session id that only exists under a DIFFERENT project's
// ("mids-capstone") claude session store. Before the ownership guard, that id
// reached chatArgs verbatim and claude -- which resumes an id GLOBALLY,
// regardless of the cwd it's launched in -- would have happily loaded the
// foreign conversation. The guard must refuse it before the first spawn.
func TestChatRefusesForeignResumeEndToEnd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))

	kinemeter := t.TempDir()
	midsCapstone := t.TempDir()

	const foreign = "414bd9db-35fd-41a6-98c5-227363523199" // the real incident's id, shape-only
	const fresh = "55555555-5555-4555-8555-555555555555"

	foreignDir := filepath.Join(home, ".claude", "projects", claude.EncodePath(midsCapstone))
	if err := os.MkdirAll(foreignDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreignDir, foreign+".jsonl"),
		[]byte(`{"type":"user","message":{"role":"user","content":"mids-capstone's own conversation"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kinemeterDir := filepath.Join(home, ".claude", "projects", claude.EncodePath(kinemeter))
	if err := os.MkdirAll(kinemeterDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Fake claude: records its argv, then answers as a FRESH session `fresh`
	// (exactly what a real claude does when given no --resume, or when a
	// --resume it's given is rejected).
	argsPath := filepath.Join(t.TempDir(), "args")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\n" +
		"printf '%s\\n' '{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"hi\"}}' >> '" +
		filepath.Join(kinemeterDir, fresh+".jsonl") + "'\n" +
		"cat >/dev/null\n" +
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"" + fresh + "\"}'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"" + fresh + "\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(t.Context(), ChatOpts{Project: "Kinemeter", WorkingDir: kinemeter, ResumeID: foreign},
		strings.NewReader("{\"text\":\"hi\"}\n"), &out)
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out.String())
	}

	args, rerr := os.ReadFile(argsPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	// THE load-bearing assertion: the foreign id must NEVER reach the claude
	// argv, in any form.
	if strings.Contains(string(args), foreign) {
		t.Fatalf("foreign session id leaked into claude's argv: %q", string(args))
	}
	if strings.Contains(string(args), "--resume") {
		t.Fatalf("no --resume at all is expected (the id was refused pre-spawn), got args %q", string(args))
	}

	wire := out.String()
	if strings.Contains(wire, `"resumed":"`+foreign+`"`) {
		t.Fatalf("hello must not report the foreign id as resumed:\n%s", wire)
	}
	if !strings.Contains(wire, "different project") {
		t.Fatalf("a system notice must disclose WHY this started fresh:\n%s", wire)
	}
	// Reuses the oversize-skip wire field so the EXISTING Swift self-heal
	// (CommandemChat.swift's repinFrom/repinPick, fired off skipped_resume)
	// re-pins the project's stale pick to the fresh session with no new
	// client-side code -- see the `session` event handler.
	if !strings.Contains(wire, `"skipped_resume":"`+foreign+`"`) {
		t.Fatalf("hello must name the refused id via skipped_resume so the client self-heals its pin:\n%s", wire)
	}
	if !strings.Contains(wire, `"session":"`+fresh+`"`) && !strings.Contains(wire, fresh) {
		t.Fatalf("the fresh session's own id must still reach the client:\n%s", wire)
	}

	// The foreign project's own transcript must be left completely alone --
	// this guard refuses a READ-SIDE hazard, it must never touch data.
	if _, err := os.Stat(filepath.Join(foreignDir, foreign+".jsonl")); err != nil {
		t.Fatalf("mids-capstone's own transcript must be untouched: %v", err)
	}
}
