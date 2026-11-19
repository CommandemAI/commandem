package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestAuditGitHubRepoFailuresRemainVisibleThroughSourceCache(t *testing.T) {
	t.Setenv("COMMANDEM_TEMP_ATTENTION", "1") // fixture projects live under a temp dir, which the needs-you count otherwise treats as ephemeral
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	root := t.TempDir()
	for _, name := range []string{"healthy", "failed", "skipped"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	marker := filepath.Join(bin, "failed-invoked")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nprintf '# branch.head main\\n# branch.oid (initial)\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = api ]; then echo fixture-user; exit 0; fi\ncase \"${PWD##*/}\" in\nhealthy) echo '[]';;\nskipped) echo 'none of the git remotes configured for this repository point to a known GitHub host' >&2; exit 1;;\n*) printf invoked > '" + marker + "'; echo fixture-failure >&2; exit 1;;\nesac\n"
	ghPath := filepath.Join(bin, "gh")
	if err := os.WriteFile(ghPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	for _, phase := range []string{"fresh", "cached"} {
		if phase == "cached" {
			if err := os.WriteFile(ghPath, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		snap, err := FetchFresh(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range snap.Projects {
			switch p.Name {
			case "failed":
				if !strings.Contains(strings.ToLower(p.Error), "github") {
					t.Errorf("%s failed repo has no GitHub source error", phase)
				}
				if rules.Bucket(p) == "quiet" {
					t.Errorf("%s failed repo claims quiet", phase)
				}
			case "healthy":
				if p.Error != "" || p.GH == nil || p.GH.OpenPRs != 0 {
					t.Errorf("%s healthy zero-PR control changed", phase)
				}
			case "skipped":
				if p.Error != "" || p.GH != nil {
					t.Errorf("%s known non-GitHub skip changed", phase)
				}
			}
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("failed-repo treatment not delivered")
	}
}
