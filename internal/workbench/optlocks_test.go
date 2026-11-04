package workbench

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestObserveLeavesStaleIndexUntouched(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	f := filepath.Join(dir, "a")
	os.WriteFile(f, []byte("a"), 0o644)
	run("add", ".")
	run("commit", "-qm", "i")
	future := time.Now().Add(2 * time.Second)
	os.Chtimes(f, future, future)
	idx := filepath.Join(dir, ".git", "index")
	before, _ := os.ReadFile(idx)
	if _, err := Observe(dir, "main", "main"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(idx)
	if !bytes.Equal(before, after) {
		t.Fatal("Observe rewrote the index (optional lock not disabled)")
	}
}

func TestAheadCountsOnlyRevList(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o644)
	run("add", ".")
	run("commit", "-qm", "i")
	run("checkout", "-q", "-b", "agent/x")
	run("commit", "-q", "--allow-empty", "-m", "one")
	run("commit", "-q", "--allow-empty", "-m", "two")
	n, err := Ahead(dir, "agent/x", "main")
	if err != nil || n != 2 {
		t.Fatalf("Ahead = %d, %v; want 2", n, err)
	}
	st, err := Observe(dir, "agent/x", "main")
	if err != nil || st.Ahead != n {
		t.Fatalf("Observe.Ahead = %d (%v) disagrees with Ahead %d", st.Ahead, err, n)
	}
}
