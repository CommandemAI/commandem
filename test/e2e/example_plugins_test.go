// Example plugins (examples/plugins) run through the real dispatcher. They
// ship in the public tree, so a script that cannot run is a public defect:
// four read a `projects --json` shape that no longer exists and one was
// shadowed by a built-in verb. Each case installs the script the way a user
// would (copy into ~/.config/commandem/plugins) and invokes it as
// `commandem <name>`.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func installExamplePlugin(t *testing.T, c *cli, file string) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "examples", "plugins", file))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(c.home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), src, 0o755); err != nil {
		t.Fatal(err)
	}
}

func requireJQ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed: the example plugins parse `projects --json` with it")
	}
}

func examplePluginGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestExamplePluginClean(t *testing.T) {
	t.Parallel()
	requireJQ(t)
	c := newCLI(t)
	dir := c.gitRepo("clean-proj")
	if err := os.MkdirAll(filepath.Join(dir, ".build"), 0o755); err != nil {
		t.Fatal(err)
	}
	installExamplePlugin(t, c, "commandem-clean")
	out, stderr, code := c.run("clean")
	if code != 0 || !strings.Contains(out, "cleaned .build/ in clean-proj") {
		t.Fatalf("clean exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, ".build")); err == nil {
		t.Error(".build still exists after the clean plugin")
	}
}

func TestExamplePluginLintAll(t *testing.T) {
	t.Parallel()
	requireJQ(t)
	c := newCLI(t)
	dir := c.gitRepo("lint-proj")
	writeF(t, filepath.Join(dir, "go.mod"), "module example.test/lint\n\ngo 1.21\n")
	installExamplePlugin(t, c, "commandem-lint-all")
	out, stderr, code := c.run("lint-all")
	if code != 0 || !strings.Contains(out, "PASS  lint-proj") || !strings.Contains(out, "1 passed, 0 failed") {
		t.Fatalf("lint-all exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
}

func TestExamplePluginStandup(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("standup-proj")
	installExamplePlugin(t, c, "commandem-standup")
	out, stderr, code := c.run("standup")
	if code != 0 || !strings.Contains(out, "Standup ") || !strings.Contains(out, "Today:") || !strings.Contains(out, "commit(s)") {
		t.Fatalf("standup exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
}

func TestExamplePluginPRCreate(t *testing.T) {
	t.Parallel()
	requireJQ(t)
	c := newCLI(t)
	dir := c.gitRepo("pr-proj")
	examplePluginGit(t, dir, "checkout", "-q", "-b", "feature/x")
	// A fake gh records its arguments; no network is reached.
	bin := t.TempDir()
	rec := filepath.Join(bin, "gh.args")
	writeF(t, filepath.Join(bin, "gh"), "#!/bin/sh\necho \"$@\" > "+rec+"\n")
	if err := os.Chmod(filepath.Join(bin, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	installExamplePlugin(t, c, "commandem-pr-create")
	out, stderr, code := c.runEnv([]string{"PATH=" + bin + ":" + os.Getenv("PATH")}, "pr-create", "pr-proj", "My title")
	if code != 0 {
		t.Fatalf("pr-create exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
	got, err := os.ReadFile(rec)
	if err != nil || !strings.Contains(string(got), "pr create --title My title") {
		t.Fatalf("gh was not called as expected: %q (%v)", got, err)
	}
}

func TestExamplePluginPushBranch(t *testing.T) {
	t.Parallel()
	requireJQ(t)
	c := newCLI(t)
	dir := c.gitRepo("push-proj")
	origin := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", origin).CombinedOutput(); err != nil {
		t.Fatalf("bare init: %v\n%s", err, out)
	}
	examplePluginGit(t, dir, "remote", "add", "origin", origin)
	installExamplePlugin(t, c, "commandem-push-branch")
	out, stderr, code := c.run("push-branch", "push-proj")
	if code != 0 {
		t.Fatalf("push-branch exit %d\nstdout: %s\nstderr: %s", code, out, stderr)
	}
	want := strings.TrimSpace(examplePluginGit(t, dir, "rev-parse", "HEAD"))
	branch := strings.TrimSpace(examplePluginGit(t, dir, "branch", "--show-current"))
	got := strings.TrimSpace(examplePluginGit(t, origin, "rev-parse", branch))
	if got != want {
		t.Errorf("origin %s = %s, want %s", branch, got, want)
	}
}

// Every example must be covered above and none may be named like a built-in
// verb (cobra wins, so the plugin would never dispatch).
func TestExamplePluginsAreAllCovered(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	entries, err := os.ReadDir(filepath.Join("..", "..", "examples", "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{"clean": true, "lint-all": true, "standup": true, "pr-create": true, "push-branch": true}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, "commandem-") {
			continue
		}
		verb := strings.TrimPrefix(n, "commandem-")
		if !covered[verb] {
			t.Errorf("example plugin %s has no dispatch test", n)
		}
		installExamplePlugin(t, c, n)
	}
	out, stderr, code := c.run("plugins", "ls", "--json")
	if code != 0 {
		t.Fatalf("plugins ls exit %d: %s", code, stderr)
	}
	if strings.Contains(out, `"shadowed": true`) {
		t.Errorf("an example plugin is shadowed by a built-in verb:\n%s", out)
	}
}

// A hand-dropped plugin named like a built-in verb can never dispatch (the
// built-in wins). `plugins ls` must say so instead of listing it as healthy.
func TestPluginsLsFlagsBuiltinVerbCollision(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, ".config", "commandem", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem-status"), "#!/bin/sh\necho plugin ran\n")
	writeF(t, filepath.Join(dir, "commandem-fine-name"), "#!/bin/sh\necho ok\n")
	for _, n := range []string{"commandem-status", "commandem-fine-name"} {
		if err := os.Chmod(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, stderr, code := c.run("plugins", "ls", "--json")
	if code != 0 {
		t.Fatalf("plugins ls exit %d: %s", code, stderr)
	}
	var res struct {
		Plugins []struct {
			Name     string `json:"name"`
			Shadowed bool   `json:"shadowed"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("bad json: %v\n%s", err, out)
	}
	got := map[string]bool{}
	for _, p := range res.Plugins {
		got[p.Name] = p.Shadowed
	}
	if !got["status"] || got["fine-name"] {
		t.Errorf("shadowed flags = %v, want status=true fine-name=false", got)
	}
	text, _, _ := c.run("plugins", "ls")
	if !strings.Contains(text, "built-in verb") {
		t.Errorf("text listing does not warn about the collision:\n%s", text)
	}
}
