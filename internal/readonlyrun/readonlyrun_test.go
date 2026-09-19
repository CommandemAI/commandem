package readonlyrun

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInspectNamesEveryGitDivergenceClass(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	write(t, dir, "base.txt", "base\n")
	runGit(t, dir, "add", "base.txt")
	runGit(t, dir, "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "base")
	snap, err := Capture(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := Inspect(dir, snap); err != nil || !d.Empty() {
		t.Fatalf("clean inspect = %+v, %v", d, err)
	}

	write(t, dir, "committed.txt", "committed\n")
	runGit(t, dir, "add", "committed.txt")
	runGit(t, dir, "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "agent commit")
	write(t, dir, "staged.txt", "staged\n")
	runGit(t, dir, "add", "staged.txt")
	write(t, dir, "base.txt", "unstaged\n")
	write(t, dir, "untracked.txt", "untracked\n")
	if _, err := CaptureClean(dir); err == nil {
		t.Fatal("CaptureClean accepted a dirty repository")
	}

	d, err := Inspect(dir, snap)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := d.String(), "committed:committed.txt; staged:staged.txt; unstaged:base.txt; untracked:untracked.txt"; got != want {
		t.Fatalf("divergence = %q, want %q (%+v)", got, want, d)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
