package grok

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverProjectsDecodesFolderNamesAndSkipsNoise(t *testing.T) {
	grokHome := t.TempDir()
	t.Setenv("GROK_HOME", grokHome)
	work := t.TempDir()
	if underDir(work, "/tmp") || underDir(work, "/private/tmp") {
		t.Skip("discovery deliberately excludes directories under /tmp")
	}
	project := filepath.Join(work, "demo project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := func(cwd, id string, withSummary bool) {
		dir := filepath.Join(grokHome, "sessions", encodeCWD(cwd), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if withSummary {
			if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte(`{"chat_format_version":1}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	seed(project, "s1", true)
	seed(project, "s2", true)
	seed(project, "s3", false)                            // no summary: not a session
	seed(filepath.Join(work, "gone"), "s1", true)         // directory does not exist
	seed(filepath.Join(grokHome, "internal"), "s1", true) // Grok's own folder
	if err := os.MkdirAll(filepath.Join(grokHome, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := DiscoverProjects()
	if len(got) != 1 || got[0].WorkingDir != project || got[0].SessionCount != 2 {
		t.Fatalf("want one project %q with 2 sessions, got %+v", project, got)
	}
}
