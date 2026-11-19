package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/theme"
)

func TestImportThemePathsDedupesAndNamesNamelessFiles(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	src := t.TempDir()
	named := []byte(`{"name":"Shared Dark","colors":{"editor.background":"#111111","editor.foreground":"#eeeeee"}}`)
	nameless := []byte(`{"colors":{"editor.background":"#fefefe","editor.foreground":"#222222"}}`)
	paths := []string{
		filepath.Join(src, "shared-vscode.json"),
		filepath.Join(src, "shared-cursor.json"),
		filepath.Join(src, "ocean_night.json"),
	}
	for i, data := range [][]byte{named, named, nameless} {
		if err := os.WriteFile(paths[i], data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	result := importThemePaths(paths)
	if result.imported != 2 || result.skipped != 1 {
		t.Fatalf("result = imported %d skipped %d, want 2/1", result.imported, result.skipped)
	}
	if got, want := result.names[1], "Ocean Night"; got != want {
		t.Fatalf("nameless display name = %q, want %q", got, want)
	}
	if th, err := theme.Load("ocean-night"); err != nil || th.Name != "Ocean Night" {
		t.Fatalf("stored nameless theme = %#v, %v", th, err)
	}
}
