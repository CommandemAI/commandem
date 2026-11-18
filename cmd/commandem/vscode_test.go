package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderVSCodeTasks(t *testing.T) {
	out := renderVSCodeTasks("my-proj")
	for _, label := range []string{
		"Commandem: Ask", "Commandem: Chat", "Commandem: Analyze image",
		"Commandem: Status", "Commandem: Open in claude", "Commandem: claude here",
	} {
		if !strings.Contains(out, label) {
			t.Errorf("rendered tasks.json missing %q", label)
		}
	}
	// The project name is baked into the commandem invocations (not
	// ${workspaceFolderBasename}), so the tasks resolve reliably.
	if !strings.Contains(out, "commandem ask my-proj ") {
		t.Error("project name not baked into the ask command")
	}
	if !strings.Contains(out, `"version": "2.0.0"`) || !strings.Contains(out, `"inputs"`) {
		t.Error("not a well-formed VS Code tasks file (version/inputs)")
	}
}

func TestVSCodeWriteAndNoClobber(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	registerForTest(t, "vstest", wd)
	path := filepath.Join(wd, ".vscode", "tasks.json")

	// Absent -> writes a fresh file.
	if code, _ := execVerb(t, "vscode", "vstest"); code != 0 {
		t.Fatalf("write returned exit %d", code)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "Commandem: Ask") {
		t.Fatalf("fresh tasks.json not written: err=%v", err)
	}

	// Present -> must NOT clobber the user's file without --force.
	sentinel := "// my own tasks\n{ \"version\": \"2.0.0\", \"tasks\": [] }\n"
	if err := os.WriteFile(path, []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _ := execVerb(t, "vscode", "vstest"); code != 0 {
		t.Fatalf("re-run returned exit %d", code)
	}
	if after, _ := os.ReadFile(path); string(after) != sentinel {
		t.Error("existing tasks.json was overwritten without --force")
	}

	// --force replaces it.
	if code, _ := execVerb(t, "vscode", "--force", "vstest"); code != 0 {
		t.Fatalf("--force returned exit %d", code)
	}
	if after, _ := os.ReadFile(path); !strings.Contains(string(after), "Commandem: Ask") {
		t.Error("--force did not rewrite the tasks file")
	}
}
