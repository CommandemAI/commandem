package agents

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// bigResumeFixture builds a synthetic session far larger than the old 150 MB
// ceiling would allow at 1 MB, plus a fake claude that records its argv. The
// transcript is sparse-extended so the test does not write hundreds of MB.
func bigResumeFixture(t *testing.T, ceilingEnv string) (home, repo, sessDir, argsPath string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_CHAT_RESUME_MAX_MB", ceilingEnv) // inert now; proves no gate reads it
	repo = t.TempDir()
	sessDir = filepath.Join(home, ".claude", "projects", claude.EncodePath(repo))
	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	argsPath = filepath.Join(t.TempDir(), "args")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\n" +
		"cat >/dev/null\n" +
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"22222222-2222-4222-8222-222222222222\"}'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"22222222-2222-4222-8222-222222222222\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	return
}

func writeBigTranscript(t *testing.T, dir, id string, extra int64) {
	t.Helper()
	path := filepath.Join(dir, id+".jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Filler head (a sparse hole reads as NULs, a junk line the reader skips),
	// then real conversation lines at the TAIL where display reads from.
	if err := f.Truncate(extra); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\n"+`{"type":"user","message":{"role":"user","content":"first-tail-question"}}`+"\n"+
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"latest-tail-answer"}]}}`+"\n"), extra); err != nil {
		t.Fatal(err)
	}
}

func runBigChat(t *testing.T, repo, resume, argsPath string) (args, out string) {
	t.Helper()
	var buf bytes.Buffer
	err := Chat(t.Context(), ChatOpts{Project: "bigresume-fixture", WorkingDir: repo, ResumeID: resume, PagedHistoryDisplay: true},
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

// An explicit pick of a very large transcript resumes THAT session: --resume
// is passed, the hello reports it, no "too large" notice or skip appears, and
// the newest rows plus a history_page event are shown. A stale oversize
// redirect recorded by the removed size gate must not divert it.
func TestExplicitPickOfHugeSessionResumesItself(t *testing.T) {
	_, repo, sessDir, argsPath := bigResumeFixture(t, "1")
	const picked = "11111111-1111-4111-8111-111111111111"
	writeBigTranscript(t, sessDir, picked, 160<<20) // 160 MB sparse
	store, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetOversizeRedirect(ChatSessionStoreKey("bigresume-fixture", "claude", ""), picked,
		"33333333-3333-4333-8333-333333333333"); err != nil {
		t.Fatal(err)
	}
	args, out := runBigChat(t, repo, picked, argsPath)
	if !strings.Contains(args, "--resume\n"+picked) {
		t.Fatalf("picked session was not resumed, argv=%q", args)
	}
	if !strings.Contains(out, `"resumed":"`+picked+`"`) || strings.Contains(out, "skipped_resume") {
		t.Fatalf("hello must report the resume, not a skip:\n%s", out)
	}
	if strings.Contains(out, "too large") {
		t.Fatalf("no size notice expected:\n%s", out)
	}
	if !strings.Contains(out, "latest-tail-answer") || !strings.Contains(out, `"event":"history_page"`) {
		t.Fatalf("newest rows and history_page must be emitted:\n%s", out)
	}
}

// @latest with a recorded last chat that is a huge file resumes it too.
func TestLatestRecordedHugeSessionResumes(t *testing.T) {
	_, repo, sessDir, argsPath := bigResumeFixture(t, "")
	const last = "44444444-4444-4444-8444-444444444444"
	writeBigTranscript(t, sessDir, last, 200<<20)
	store, err := LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetLastChatSession("bigresume-fixture", last); err != nil {
		t.Fatal(err)
	}
	args, out := runBigChat(t, repo, ResumeLatest, argsPath)
	if !strings.Contains(args, "--resume\n"+last) || !strings.Contains(out, `"resumed":"`+last+`"`) {
		t.Fatalf("recorded last chat not resumed: args=%q\n%s", args, out)
	}
}

// When claude itself refuses the resume, the picked conversation's history
// stays on screen (display is decoupled from resume), the hello names it, and
// one plain line says the chat continues in a new session.
func TestFailedResumeKeepsPickedHistoryOnScreen(t *testing.T) {
	_, repo, sessDir, argsPath := bigResumeFixture(t, "")
	const picked = "55555555-5555-4555-8555-555555555555"
	writeBigTranscript(t, sessDir, picked, 1<<20)
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsPath + "'\n" +
		"for a in \"$@\"; do if [ \"$a\" = \"--resume\" ]; then echo 'No conversation found with session ID: x'; exit 1; fi; done\n" +
		"cat >/dev/null\n" +
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"66666666-6666-4666-8666-666666666666\"}'\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"66666666-6666-4666-8666-666666666666\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	_, out := runBigChat(t, repo, picked, argsPath)
	if !strings.Contains(out, `"history_session":"`+picked+`"`) {
		t.Fatalf("hello must name the history session:\n%s", out)
	}
	if !strings.Contains(out, "latest-tail-answer") || !strings.Contains(out, `"event":"history_page"`) {
		t.Fatalf("picked history must still be emitted:\n%s", out)
	}
	if !strings.Contains(out, "Continuing in a new session; earlier messages above.") {
		t.Fatalf("one-line notice missing:\n%s", out)
	}
}
