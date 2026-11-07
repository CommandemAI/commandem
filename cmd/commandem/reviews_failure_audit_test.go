package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestAuditReviewsDisclosesFailedGHAndRetainsReadableProjects(t *testing.T) {
	dir := roleFixture(t, "")
	healthy := t.TempDir()
	for _, path := range []string{dir, healthy} {
		if out, err := exec.Command("git", "init", "--quiet", path).CombinedOutput(); err != nil {
			t.Fatalf("init: %v %s", err, out)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "healthy", WorkingDir: healthy}); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	marker := filepath.Join(binDir, "invoked")
	script := "#!/bin/sh\ntouch '" + marker + "'\nif [ \"$PWD\" = '" + healthy + "' ]; then printf '%s\\n' '[{\"number\":7,\"title\":\"readable fixture\"}]'; exit 0; fi\necho fixture-failure >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, args := range [][]string{{"reviews", "role-fixture", "--json"}, {"reviews", "role-fixture"}, {"reviews", "--json"}} {
		code, out, diag := roleVerb(t, args...)
		if code == 0 {
			t.Errorf("failed gh reported success for %v: %s %s", args, out, diag)
		}
		if !strings.Contains(strings.ToLower(out+diag), "fail") {
			t.Error("failed gh cause undisclosed")
		}
		if strings.Contains(out, "No PRs") {
			t.Error("failed gh claims no PRs")
		}
		if len(args) == 2 && args[1] == "--json" && !strings.Contains(out, "readable fixture") {
			t.Error("failure discarded other project's readable PR")
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("owned gh fixture was not invoked")
	}
}

func TestAuditReviewsHealthyEmptyStillSucceeds(t *testing.T) {
	dir := roleFixture(t, "")
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte("#!/bin/sh\nprintf '[]\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out, diag := roleVerb(t, "reviews", "role-fixture", "--json")
	if code != 0 || strings.Contains(out, "source_errors") || !strings.Contains(out, `"reviews": []`) {
		t.Fatalf("healthy empty read changed: %d %s %s", code, out, diag)
	}
}
