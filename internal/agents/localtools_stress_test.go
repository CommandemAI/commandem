package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
)

// An edit_file call without new_text must be refused as invalid, never run as a
// deletion once approved. An explicit empty string stays a legitimate delete.
func TestLocalEditFileRequiresNewText(t *testing.T) {
	root := localToolFixture(t)
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("keep this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	res := handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "e1", Name: "edit_file", Arguments: `{"path":"note.txt","old_text":"keep this"}`}, func(ChatEvent) {})
	if !res.IsError || !strings.HasPrefix(res.Text, "Invalid edit_file request:") || !strings.Contains(res.Text, "new_text is required") {
		t.Fatalf("result = %+v", res)
	}
	if b, _ := os.ReadFile(path); string(b) != "keep this\n" {
		t.Fatalf("file changed to %q", b)
	}
	res = handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "e2", Name: "edit_file", Arguments: `{"path":"note.txt","old_text":"keep this","new_text":""}`}, func(ChatEvent) {})
	if res.IsError {
		t.Fatalf("explicit empty new_text refused: %+v", res)
	}
	if b, _ := os.ReadFile(path); string(b) != "\n" {
		t.Fatalf("explicit deletion produced %q", b)
	}
}

// The read cap holds for a single very long line (cap by bytes, labelled) and
// the 400-line cap is labelled so the model can page (scenarios B2, B1).
func TestLocalReadFileCapsByBytesAndLabelsEveryCap(t *testing.T) {
	dir := t.TempDir()
	long := filepath.Join(dir, "long.json")
	if err := os.WriteFile(long, []byte(strings.Repeat("a", 3900*1024)), 0o644); err != nil {
		t.Fatal(err)
	}
	res := localReadFile(long, 0, 0)
	if res.IsError || len(res.Text) > localReadMaxBytes+512 || !strings.Contains(res.Text, "truncated by Commandem") {
		t.Fatalf("single long line: %d bytes error=%v tail=%q", len(res.Text), res.IsError, res.Text[max(0, len(res.Text)-200):])
	}
	var b strings.Builder
	for i := 1; i <= 1000; i++ {
		b.WriteString("row\n")
	}
	many := filepath.Join(dir, "many.txt")
	if err := os.WriteFile(many, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	res = localReadFile(many, 0, 0)
	if !strings.Contains(res.Text, "showing lines 1-400 of 1000") || !strings.Contains(res.Text, "offset 401") {
		t.Fatalf("line cap unlabelled: %q", res.Text[max(0, len(res.Text)-160):])
	}
	res = localReadFile(many, 401, 0)
	if !strings.Contains(res.Text, "showing lines 401-800 of 1000") {
		t.Fatalf("paging label wrong: %q", res.Text[max(0, len(res.Text)-160):])
	}
	small := filepath.Join(dir, "small.txt")
	_ = os.WriteFile(small, []byte("one\ntwo\n"), 0o644)
	if res = localReadFile(small, 0, 0); res.Text != "1\tone\n2\ttwo\n" {
		t.Fatalf("a file under the cap changed shape: %q", res.Text)
	}
}

// A shell command that never exits ends with a named timeout, and so does one
// that backgrounds a child holding the output pipe (scenario B6).
func TestLocalShellTimesOutHungAndBackgroundedCommands(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_SHELL_TIMEOUT", "1s")
	dir := t.TempDir()
	for _, cmd := range []string{"sleep 100000", "sleep 100000 &"} {
		start := time.Now()
		res := localShell(t.Context(), dir, cmd)
		if !res.IsError || !strings.Contains(res.Text, "timed out after 1s") || !strings.Contains(res.Text, "COMMANDEM_LOCAL_SHELL_TIMEOUT") || time.Since(start) > 10*time.Second {
			t.Fatalf("%q: %+v after %s", cmd, res, time.Since(start))
		}
	}
	if res := localShell(t.Context(), dir, "echo fine"); res.IsError || !strings.Contains(res.Text, "fine") {
		t.Fatalf("a quick command failed: %+v", res)
	}
}

// A credential-shaped read: a local server gets a disclosure notice before the
// contents are returned; a remote API profile must ask first, and a denial
// means the file is never read (owner decision 2026-11-13, scenario G5).
func TestCredentialShapedReadLocalNoticeAndAPICard(t *testing.T) {
	root := localToolFixture(t)
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	call := localchat.ToolCall{ID: "r1", Name: "read_file", Arguments: `{"path":".env"}`}

	var events []ChatEvent
	res := handleLocalTool(t.Context(), ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true}, call,
		func(e ChatEvent) { events = append(events, e) })
	if res.IsError || !strings.Contains(res.Text, "TOKEN=abc") || len(events) != 1 || events[0].Event != "notice" || !strings.Contains(events[0].Text, "credential") {
		t.Fatalf("local read: res=%+v events=%+v", res, events)
	}

	decisions := make(chan decisionLine, 1)
	api := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "c-123456",
		approvalDecisions: decisions, toolGrantProvider: "api:team"}
	cards := 0
	res = handleLocalTool(t.Context(), api, call, func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
			if e.Tool != "Read" || !e.PolicyAsk {
				t.Errorf("card = %+v", e)
			}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
		}
	})
	if cards != 1 || !res.IsError || strings.Contains(res.Text, "TOKEN=abc") {
		t.Fatalf("denied API read: cards=%d res=%+v", cards, res)
	}
	res = handleLocalTool(t.Context(), api, call, func(e ChatEvent) {
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow"}
		}
	})
	if res.IsError || !strings.Contains(res.Text, "TOKEN=abc") {
		t.Fatalf("allowed API read: %+v", res)
	}
	// An ordinary file needs neither a notice nor a card on either path.
	_ = os.WriteFile(filepath.Join(root, "plain.txt"), []byte("hello\n"), 0o644)
	plain := localchat.ToolCall{ID: "r2", Name: "read_file", Arguments: `{"path":"plain.txt"}`}
	res = handleLocalTool(t.Context(), api, plain, func(e ChatEvent) { t.Errorf("unexpected event %+v", e) })
	if res.IsError {
		t.Fatalf("plain API read: %+v", res)
	}
}

// Full autonomy on an API profile skips the card for a credential-shaped read,
// but must still disclose; and a directory-scoped search withholds hits inside
// credential-shaped files with a labelled line.
func TestCredentialReadFullAutoDisclosesAndSearchWithholdsHits(t *testing.T) {
	root := localToolFixture(t)
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=abc123456789\n"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "plain.txt"), []byte("TOKEN is documented here\n"), 0o644)
	api := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, toolGrantProvider: "api:team"}
	var events []ChatEvent
	res := handleLocalTool(t.Context(), api, localchat.ToolCall{ID: "r1", Name: "read_file", Arguments: `{"path":".env"}`},
		func(e ChatEvent) { events = append(events, e) })
	if res.IsError || len(events) != 1 || events[0].Event != "notice" || !strings.Contains(events[0].Text, "Full autonomy skips the confirmation") {
		t.Fatalf("full-auto API read: res=%+v events=%+v", res, events)
	}
	// Both searchers must behave the same: ripgrep and the pure-Go fallback each
	// see the hidden .env, and each has its hits withheld behind the labelled
	// line. Each path is run explicitly so the test cannot pass by accident on a
	// machine that only has one of them.
	realRg := ripgrepBin()
	searchers := []struct {
		name string
		bin  string
	}{{"fallback", ""}, {"ripgrep", realRg}}
	for _, s := range searchers {
		t.Run(s.name, func(t *testing.T) {
			if s.name == "ripgrep" && s.bin == "" {
				t.Skip("rg is not on PATH: the ripgrep searcher path is NOT exercised on this machine")
			}
			prev := ripgrepBin
			ripgrepBin = func() string { return s.bin }
			t.Cleanup(func() { ripgrepBin = prev })
			for _, opts := range []ChatOpts{api, {Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true}} {
				res := handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "s1", Name: "search", Arguments: `{"query":"TOKEN"}`}, func(ChatEvent) {})
				if res.IsError || strings.Contains(res.Text, "abc123456789") || !strings.Contains(res.Text, "plain.txt") ||
					!strings.Contains(res.Text, "withheld by Commandem") || !strings.Contains(res.Text, ".env") {
					t.Fatalf("search = %+v", res)
				}
			}
		})
	}
}

// A shell timeout override in effect is disclosed on the turn.
func TestShellTimeoutOverrideIsDisclosed(t *testing.T) {
	root := localToolFixture(t)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
	call := localchat.ToolCall{ID: "s", Name: "shell", Arguments: `{"command":"echo hi"}`}
	var notes []string
	collect := func(e ChatEvent) {
		if e.Event == "notice" {
			notes = append(notes, e.Text)
		}
	}
	handleLocalTool(t.Context(), opts, call, collect)
	if len(notes) != 0 {
		t.Fatalf("notice without an override: %v", notes)
	}
	t.Setenv("COMMANDEM_LOCAL_SHELL_TIMEOUT", "7s")
	handleLocalTool(t.Context(), opts, call, collect)
	if len(notes) != 1 || !strings.Contains(notes[0], "COMMANDEM_LOCAL_SHELL_TIMEOUT=7s") {
		t.Fatalf("notes = %v", notes)
	}
}
