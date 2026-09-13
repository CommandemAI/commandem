package brief

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTargetsExistingAndExplicitCreation(t *testing.T) {
	dir := t.TempDir()
	if got := Targets(dir, false); !reflect.DeepEqual(got, []string{"CLAUDE.md"}) {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("guide"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := Targets(dir, false); !reflect.DeepEqual(got, []string{"CLAUDE.md", "AGENTS.md"}) {
		t.Fatal(got)
	}
	if got := Targets(dir, true); len(got) != 3 {
		t.Fatal(got)
	}
}
