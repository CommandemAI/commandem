package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
