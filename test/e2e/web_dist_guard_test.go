package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// e2f33d0bb2 staged web/src without regenerating web/dist and only the full
// suite noticed. The pre-commit web-dist-guard compares the staged web/dist to
// a fresh build. This test runs the real script in a scratch repo (never the
// real index) with a fake generator that derives every dist file from
// web/src/a.txt.
func TestWebDistGuardRefusesStaleStagedDist(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, repo, "init", "-q", "-b", "main")
	mustHookGit(t, home, repo, "config", "user.email", "t@e.com")
	mustHookGit(t, home, repo, "config", "user.name", "t")
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "web-dist-guard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	gen := filepath.Join(home, "fakegen.sh")
	writeF(t, gen, "#!/bin/sh\nfor f in app.js app.css app.js.gz app.css.gz; do cat web/src/a.txt > \"$1/$f\"; done\n")
	if err := os.Chmod(gen, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"src", "dist"} {
		if err := os.MkdirAll(filepath.Join(repo, "web", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"COMMANDEM_WEB_DIST_GEN=" + gen}
	nm := filepath.Join(repo, "web", "node_modules", "react")
	writeF(t, filepath.Join(repo, "web", "src", "a.txt"), "one\n")
	run0 := func() (string, int) {
		cmd := exec.Command("sh", script, "web/src/a.txt")
		cmd.Dir = repo
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}, env...)
		raw, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(raw), code
	}
	// Missing node_modules: refuse and name npm install (never fail cryptically
	// or pass silently).
	if out, code := run0(); code == 0 || !strings.Contains(out, "npm install") || !strings.Contains(out, "web/") {
		t.Fatalf("missing node_modules must refuse naming npm install in web/ (%d): %s", code, out)
	}
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(env []string, files ...string) (string, int) {
		t.Helper()
		cmd := exec.Command("sh", append([]string{script}, files...)...)
		cmd.Dir = repo
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}, env...)
		raw, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(raw), code
	}
	writeDist := func(content string) {
		for _, f := range []string{"app.js", "app.css", "app.js.gz", "app.css.gz"} {
			writeF(t, filepath.Join(repo, "web", "dist", f), content)
		}
	}

	writeF(t, filepath.Join(repo, "web", "src", "a.txt"), "one\n")
	writeDist("one\n")
	mustHookGit(t, home, repo, "add", "-A")
	if out, code := run(env, "web/src/a.txt"); code != 0 {
		t.Fatalf("in-sync staged dist refused (%d): %s", code, out)
	}
	mustHookGit(t, home, repo, "commit", "-q", "-m", "chore: base")

	// Red: web/src changes, dist is not regenerated.
	writeF(t, filepath.Join(repo, "web", "src", "a.txt"), "two\n")
	mustHookGit(t, home, repo, "add", "-A")
	out, code := run(env, "web/src/a.txt")
	if code == 0 {
		t.Fatalf("stale staged dist was accepted: %s", out)
	}
	if !strings.Contains(out, "go generate ./web/...") || !strings.Contains(out, "stage web/dist") {
		t.Fatalf("refusal must say how to fix it, got: %s", out)
	}

	// Escape hatch is disclosed and works.
	if out, code := run(append([]string{"COMMANDEM_SKIP_WEB_DIST_CHECK=1"}, env...), "web/src/a.txt"); code != 0 {
		t.Fatalf("skip env refused (%d): %s", code, out)
	}

	// Control: dist regenerated and staged.
	writeDist("two\n")
	mustHookGit(t, home, repo, "add", "-A")
	if out, code := run(env, "web/src/a.txt"); code != 0 {
		t.Fatalf("regenerated staged dist refused (%d): %s", code, out)
	}

	// No matching files: the script exits at once without building.
	if out, code := run([]string{"COMMANDEM_WEB_DIST_GEN=false"}); code != 0 {
		t.Fatalf("no-arg run must skip (%d): %s", code, out)
	}
}
