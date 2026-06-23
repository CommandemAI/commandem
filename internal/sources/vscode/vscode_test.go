package vscode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileURIToPath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"file:///Users/x/proj", "/Users/x/proj"},
		{"file:///Users/x/Sample%20Project%20-%20ML", "/Users/x/Sample Project - ML"},
		{"file:///Users/x/a//b/", "/Users/x/a/b"}, // Clean collapses + trims
		{"vscode-remote://ssh/x", ""},             // not a file URI
		{"", ""},
		{"file://", ""},
	}
	for _, tc := range tests {
		if got := fileURIToPath(tc.in); got != tc.want {
			t.Errorf("fileURIToPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// forceVSCodeRunning stubs the process gate so storage.json parsing
// is exercised deterministically regardless of whether VS Code is
// actually running on the test machine.
func forceVSCodeRunning(t *testing.T, running bool) {
	t.Helper()
	orig := vscodeRunning
	vscodeRunning = func(context.Context) bool { return running }
	t.Cleanup(func() { vscodeRunning = orig })
}

func writeStorage(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "Code",
		"User", "globalStorage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "storage.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFetchOpenFolders(t *testing.T) {
	forceVSCodeRunning(t, true)
	// lastActiveWindow + openedWindows; one percent-encoded; a
	// workspace window (no folder) ignored; a project not open absent.
	writeStorage(t, `{
	  "windowsState": {
	    "lastActiveWindow": {"folder": "file:///Users/x/polaris"},
	    "openedWindows": [
	      {"folder": "file:///Users/x/polaris"},
	      {"folder": "file:///Users/x/Sample%20Project"},
	      {"workspace": {"configPath": "file:///Users/x/multi.code-workspace"}},
	      {"folder": "file:///Users/x/GameSim"}
	    ]
	  }
	}`)
	wds := []string{
		"/Users/x/polaris",
		"/Users/x/Sample Project",
		"/Users/x/GameSim",
		"/Users/x/not-open",
	}
	got := Fetch(context.Background(), wds)
	for _, open := range []string{"/Users/x/polaris", "/Users/x/Sample Project", "/Users/x/GameSim"} {
		if !got[open] {
			t.Errorf("%s should be reported open", open)
		}
	}
	if got["/Users/x/not-open"] {
		t.Error("a project with no VS Code window must not be open")
	}
	if len(got) != 3 {
		t.Errorf("got %d open, want 3 (%v)", len(got), got)
	}
}

func TestFetchToleratesMissingAndGarbage(t *testing.T) {
	forceVSCodeRunning(t, true)
	// No storage.json at all (VS Code never run): empty, no panic.
	t.Setenv("HOME", t.TempDir())
	if g := Fetch(context.Background(), []string{"/Users/x/p"}); len(g) != 0 {
		t.Errorf("missing storage.json must yield empty, got %v", g)
	}
	// Garbage JSON: empty, no error/panic.
	writeStorage(t, `not json at all`)
	if g := Fetch(context.Background(), []string{"/Users/x/p"}); len(g) != 0 {
		t.Errorf("garbage storage.json must yield empty, got %v", g)
	}
	// Valid JSON, missing windowsState: empty.
	writeStorage(t, `{"other": 1}`)
	if g := Fetch(context.Background(), []string{"/Users/x/p"}); len(g) != 0 {
		t.Errorf("no windowsState must yield empty, got %v", g)
	}
}

// The headline round-5 bug: storage.json is last-session layout, so a
// perfectly valid window list must NOT be reported when VS Code isn't
// running (else a closed editor shows projects as Active forever).
func TestFetchGatedWhenNotRunning(t *testing.T) {
	forceVSCodeRunning(t, false)
	writeStorage(t, `{"windowsState":{"openedWindows":[
	  {"folder":"file:///Users/x/polaris"}]}}`)
	if g := Fetch(context.Background(), []string{"/Users/x/polaris"}); len(g) != 0 {
		t.Errorf("VS Code not running: must report nothing, got %v", g)
	}
	// And it IS reported once running (same fixture) - proves the gate
	// is the only thing suppressing it.
	forceVSCodeRunning(t, true)
	if g := Fetch(context.Background(), []string{"/Users/x/polaris"}); !g["/Users/x/polaris"] {
		t.Error("VS Code running: the open folder should be reported")
	}
}
