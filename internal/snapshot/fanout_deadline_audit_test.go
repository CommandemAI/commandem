package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestAuditFanoutDeadlineDoesNotCacheQuietSuccess(t *testing.T) {
	t.Setenv("COMMANDEM_TEMP_ATTENTION", "1") // fixture projects live under a temp dir, which the needs-you count otherwise treats as ephemeral
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "300ms") // well under the fake git's 1 s sleep, but long enough for the fake to start under load (50 ms lost the race 1 in 240 at 6x concurrency)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "deadline-fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	prior := []project.Project{{Name: "deadline-fixture", WorkingDir: dir, Git: &project.GitStatus{Dirty: true}}}
	if err := cache.Write(&cache.Entry{Projects: prior}); err != nil {
		t.Fatal(err)
	}
	before, ok := cache.ReadLast()
	if !ok {
		t.Fatal("last-good cache fixture missing")
	}
	bin := t.TempDir()
	marker := filepath.Join(bin, "git-invoked")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf invoked > '"+marker+"'\nexec /bin/sleep 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap, err := FetchFresh(ctx)
	if err != nil {
		t.Fatalf("fixture pipeline: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("source timeout treatment not delivered")
	}
	if len(snap.Projects) != 1 {
		t.Fatal("project fixture missing")
	}
	p := snap.Projects[0]
	if !strings.Contains(strings.ToLower(p.Error), "source") {
		t.Error("interrupted source has no causal project error")
	}
	if rules.Bucket(p) == "quiet" {
		t.Error("interrupted source claims quiet project")
	}
	after, ok := cache.ReadLast()
	if !ok || !after.Timestamp.Equal(before.Timestamp) {
		t.Error("incomplete fan-out overwrote last-good cache")
	}
	// Recovery is a real fresh source response, not a permanently red gate.
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf '# branch.head main\\n# branch.oid (initial)\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SNAPSHOT_TIMEOUT", "2s")
	freshCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	recovered, err := FetchFresh(freshCtx)
	if err != nil || len(recovered.Projects) != 1 || recovered.Projects[0].Error != "" {
		t.Errorf("recovered source remained unavailable: %v", err)
	}
	fresh, ok := cache.ReadLast()
	if !ok || !fresh.Timestamp.After(before.Timestamp) {
		t.Error("healthy fan-out no longer warms cache")
	}

}
