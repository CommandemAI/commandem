package agents

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Scarcrux/commandem/internal/sources/claude"
)

// An explicit pick of an oversized session is skipped ONCE: the fresh session
// that continues it is recorded as the pick's redirect, so the next spawn
// resumes that continuation instead of starting yet another fresh session and
// repeating the oversize notice (owner, 2026-10-08: "commandem keeps saying
// this"). Run 2 is the discriminating control -- before the redirect existed
// it showed the notice again and passed no --resume.
func TestOversizedPickResumesItsContinuationOnNextSpawn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", "1")
	repo := t.TempDir()

	sessDir := filepath.Join(home, ".claude", "projects", claude.EncodePath(repo))
	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	const picked = "11111111-1111-4111-8111-111111111111"
	const fresh = "22222222-2222-4222-8222-222222222222"
	big := bytes.Repeat([]byte(`{"type":"user","message":{"role":"user","content":"x"}}`+"\n"), 40000) // ~2.2 MB
	if err := os.WriteFile(filepath.Join(sessDir, picked+".jsonl"), big, 0o600); err != nil {
		t.Fatal(err)
	}

	// Fake claude: records its args, writes its own (small) transcript the
	// way the real CLI does, then answers one turn as session `fresh`.
	argsPath := filepath.Join(t.TempDir(), "args")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\n" +
		"printf '%s\\n' '{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"hi\"}}' >> '" +
		filepath.Join(sessDir, fresh+".jsonl") + "'\n" +
		"cat >/dev/null\n" +
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"" + fresh + "\"}'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"" + fresh + "\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	run := func() (args, out string) {
		t.Helper()
		var buf bytes.Buffer
		err := Chat(t.Context(), ChatOpts{Project: "redirect-fixture", WorkingDir: repo, ResumeID: picked},
			strings.NewReader("{\"text\":\"continue\"}\n"), &buf)
		if err != nil {
			t.Fatalf("chat: %v\n%s", err, buf.String())
		}
		a, rerr := os.ReadFile(argsPath)
		if rerr != nil {
			t.Fatal(rerr)
		}
		return string(a), buf.String()
	}

	args1, out1 := run()
	if !strings.Contains(out1, "too large to replay") {
		t.Fatalf("first spawn must disclose the oversize skip:\n%s", out1)
	}
	// The hello names the deliberate skip, so the app re-pins instead of
	// retrying the doomed pick as if it were a transient resume failure.
	if !strings.Contains(out1, `"skipped_resume":"`+picked+`"`) {
		t.Fatalf("first spawn's hello must name the skipped pick:\n%s", out1)
	}
	if strings.Contains(args1, picked) {
		t.Fatalf("first spawn must not replay the oversized pick: %q", args1)
	}

	args2, out2 := run()
	if strings.Contains(out2, "too large to replay") {
		t.Fatalf("second spawn repeated the oversize notice instead of following the redirect:\n%s", out2)
	}
	if strings.Contains(out2, "skipped_resume") {
		t.Fatalf("a followed redirect is a real resume, not a skip:\n%s", out2)
	}
	if !strings.Contains(out2, `"resumed":"`+fresh+`"`) {
		t.Fatalf("second spawn's hello must report the continuation it resumed:\n%s", out2)
	}
	if !strings.Contains(args2, "--resume\n"+fresh) {
		t.Fatalf("second spawn must resume the continuation %s, got args %q", fresh, args2)
	}
}
