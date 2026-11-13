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
		if !res.IsError || !strings.Contains(res.Text, "timed out after 1s") || time.Since(start) > 10*time.Second {
			t.Fatalf("%q: %+v after %s", cmd, res, time.Since(start))
		}
	}
	if res := localShell(t.Context(), dir, "echo fine"); res.IsError || !strings.Contains(res.Text, "fine") {
		t.Fatalf("a quick command failed: %+v", res)
	}
}
