package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The pre-push hook appends one tab-separated timing line per run to
// <git common dir>/commandem-hook/hook-timing.log (start, end, seconds, hook,
// tree, exit code, worktree) so hook cost stops being an estimate. It is
// observation only: a refused push must still be refused with the same code.
func TestPrePushLogsOneTimingLinePerRun(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "timingproj", prePushManifest)

	logPath := filepath.Join(work, ".git", "commandem-hook", "hook-timing.log")
	read := func() []string {
		raw, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("hook-timing.log not written: %v", err)
		}
		return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	}
	// A PATH shim can invoke the hook in trailers-only mode before the
	// transport invokes the full hook. Both are timed independently.
	before := len(read())
	if before != 1 && before != 2 {
		t.Fatalf("initial push logged %d hook invocations, want one full hook and at most one preflight", before)
	}

	// A refused push (feat commit, no roadmap binding) is logged with exit 1.
	commitFile(t, home, work, "gadget.go", "package main\n", "feat: add gadget")
	if _, _, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code == 0 {
		t.Fatal("feat push with no roadmap binding was accepted")
	}
	lines := read()
	if len(lines)-before != before {
		t.Fatalf("want %d new hook timings, got %d", before, len(lines)-before)
	}
	f := strings.Split(lines[len(lines)-1], "\t")
	if len(f) != 7 {
		t.Fatalf("timing line must have 7 tab-separated fields, got %d: %q", len(f), lines[len(lines)-1])
	}
	tree, _, _ := hookGit(t, home, work, nil, "rev-parse", "HEAD^{tree}")
	if f[3] != "pre-push" || f[4] != strings.TrimSpace(tree) || f[5] != "1" {
		t.Fatalf("hook/tree/exit = %q %q %q, want pre-push %s 1", f[3], f[4], f[5], strings.TrimSpace(tree))
	}

	// A passing push is logged with exit 0.
	commitFile(t, home, work, "commandem.toml", strings.Replace(prePushManifest, `  status = "next"`, `  status = "now"`, 1), "chore: roadmap")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (exit %d)\n%s\n%s", code, out, errb)
	}
	lines = read()
	if len(lines) != 3*before {
		t.Fatalf("want %d timings from three pushes, got %d", 3*before, len(lines))
	}
	f = strings.Split(lines[len(lines)-1], "\t")
	if len(f) != 7 || f[5] != "0" {
		t.Fatalf("passing push must log exit 0, got %q", lines[len(lines)-1])
	}
}
