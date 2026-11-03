package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func digestStatRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	for i, body := range []string{"a\nb\nc\n", "a\nB\nc\nd\n", "x\n"} {
		name := []string{"f.txt", "f.txt", "g.txt"}[i]
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "c"+string(rune('0'+i)))
	}
	return dir
}

// Trigger: `git log --shortstat` over one busy repo took 27 s at load 77 and
// was the whole digest (40 s) leg of week --json. The bounded path must give
// the identical totals when it finishes, flag a lower bound when it cannot,
// and converge via the immutable per-commit cache.
func TestGitDigestBoundedMatchesLegacyAndConvergesAcrossDeadlines(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	dir := digestStatRepo(t)
	since := time.Now().Add(-time.Hour)
	wantCommits, _, wantFiles, wantIns, wantDel := gitDigest(dir, since)
	if wantCommits != 3 || wantIns == 0 {
		t.Fatalf("fixture broken: %d %d %d", wantCommits, wantFiles, wantIns)
	}

	expired, cancel := context.WithCancel(context.Background())
	cancel()
	c, _, f, i, d, partial := gitDigestBounded(expired, dir, since)
	if c != 3 || !partial || f+i+d != 0 {
		t.Fatalf("a deadline already past must give exact commits and a flagged lower bound: c=%d partial=%v %d/%d/%d", c, partial, f, i, d)
	}
	c, _, f, i, d, partial = gitDigestBounded(context.Background(), dir, since)
	if partial || c != wantCommits || f != wantFiles || i != wantIns || d != wantDel {
		t.Fatalf("bounded totals differ from legacy: got %d/%d/%d partial=%v want %d/%d/%d", f, i, d, partial, wantFiles, wantIns, wantDel)
	}
	if len(loadDigestStatCache()) != 3 {
		t.Fatalf("per-commit stats not cached: %v", loadDigestStatCache())
	}
	// Warm: complete even with a dead context, because nothing is missing.
	_, _, f, i, d, partial = gitDigestBounded(expired, dir, since)
	if partial || f != wantFiles || i != wantIns || d != wantDel {
		t.Fatalf("warm cache should satisfy a dead deadline: %d/%d/%d partial=%v", f, i, d, partial)
	}
}
