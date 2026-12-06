package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHooksInstallCommitMsgFleet(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	fixtures := []struct {
		name    string
		file    string
		content string
		dir     string
	}{
		{name: "go", file: "go.mod", content: "module example.test/hooks\n\ngo 1.25\n"},
		{name: "swift", file: "Package.swift", content: "// swift-tools-version: 6.0\nimport PackageDescription\nlet package = Package(name: \"Hooks\")\n"},
		{name: "python", file: "pyproject.toml", content: "[project]\nname = \"hooks\"\nversion = \"1.0.0\"\n"},
		{name: "javascript", file: "package.json", content: "{\"name\":\"hooks\",\"version\":\"1.0.0\"}\n"},
		{name: "generic", file: "README.md", content: "# Hooks fixture\n"},
	}
	for i := range fixtures {
		fixture := &fixtures[i]
		fixture.dir = filepath.Join(c.home, "Code", "hook-"+fixture.name)
		if err := os.MkdirAll(fixture.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(fixture.dir, fixture.file), fixture.content)
		for _, args := range [][]string{
			{"init", "-q"},
			{"config", "user.name", "Test Author"},
			{"config", "user.email", "12345+fixture@users.noreply.github.com"},
			{"add", "--", fixture.file},
			{"commit", "-qm", "chore: seed fixture"},
		} {
			if out, err := identityGit(t, c.home, fixture.dir, args...); err != nil {
				t.Fatalf("%s: git %v: %v\n%s", fixture.name, args, err, out)
			}
		}
		if out, stderr, code := c.run("init", fixture.dir); code != 0 {
			t.Fatalf("%s: init exited %d\n%s\n%s", fixture.name, code, out, stderr)
		}
		if out, stderr, code := c.run("add", fixture.dir); code != 0 {
			t.Fatalf("%s: add exited %d\n%s\n%s", fixture.name, code, out, stderr)
		}
	}

	// Dry run by default (a multi-repo write needs --apply): a named-key JSON
	// object and no hook written anywhere.
	dry, dryErr, dryCode := c.run("hooks", "--install-commit-msg", "--json")
	var plan struct {
		Hooks []struct {
			Project string `json:"project"`
			Status  string `json:"status"`
		} `json:"commit_msg_hooks"`
		Applied bool `json:"applied"`
	}
	if dryCode != 0 || json.Unmarshal([]byte(dry), &plan) != nil || plan.Applied || len(plan.Hooks) == 0 || plan.Hooks[0].Status != "would_install" {
		t.Fatalf("dry run must print {commit_msg_hooks:[...would_install], applied:false} (exit %d):\n%s\n%s", dryCode, dry, dryErr)
	}
	for _, fixture := range fixtures {
		if _, err := os.Stat(filepath.Join(fixture.dir, ".git", "hooks", "commit-msg")); err == nil {
			t.Fatalf("dry run wrote a hook into %s", fixture.name)
		}
	}

	out, stderr, code := c.run("hooks", "--install-commit-msg", "--apply")
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			before, err := identityGit(t, c.home, fixture.dir, "rev-parse", "HEAD")
			if err != nil {
				t.Fatal(err)
			}

			bad, err := identityGit(t, c.home, fixture.dir, "commit", "--allow-empty",
				"-m", "chore: exercise hook", "-m", "Co-Authored-By: Test Collaborator <collaborator@example.invalid>")
			if err == nil || !strings.Contains(strings.ToLower(bad), "co-authored-by") {
				t.Errorf("commit with Co-Authored-By trailer must be refused, got %v\n%s", err, bad)
			}
			after, err := identityGit(t, c.home, fixture.dir, "rev-parse", "HEAD")
			if err != nil || before != after {
				t.Errorf("refused commit changed HEAD from %q to %q: %v", before, after, err)
			}

			if clean, err := identityGit(t, c.home, fixture.dir, "commit", "--allow-empty", "-m", "chore: exercise hook"); err != nil {
				t.Errorf("commit without a trailer failed: %v\n%s", err, clean)
			}
		})
	}
	if code != 0 {
		t.Errorf("hooks --install-commit-msg exited %d\n%s\n%s", code, out, stderr)
	}
}

// The dry run runs every check, so a repo whose existing commit-msg hook
// would be preserved is reported "blocked" (and exits 1) before anything is
// written (post-landing audit 2026-12-06: it used to say would_install for
// every repo and exit 0).
func TestHooksInstallCommitMsgDryRunPredictsBlockedRepos(t *testing.T) {
	c := newCLI(t)
	dir := filepath.Join(c.home, "foreignhook")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := identityGit(t, c.home, dir, "init", "-q"); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	hook := filepath.Join(dir, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", dir}, {"add", dir}} {
		if out, stderr, code := c.run(args...); code != 0 {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	out, _, code := c.run("hooks", "--install-commit-msg", "--json")
	if code == 0 || !strings.Contains(out, `"status":"blocked"`) || strings.Contains(out, `"would_install"`) {
		t.Fatalf("dry run must report the foreign hook as blocked and exit non-zero (exit %d): %s", code, out)
	}
	if data, _ := os.ReadFile(hook); string(data) != "#!/bin/sh\nexit 0\n" {
		t.Fatalf("dry run changed the foreign hook: %q", data)
	}
}
