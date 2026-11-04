package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// inspect is a scheduled poller; it must not rewrite the index.
func TestInspectLeavesStaleIndexUntouched(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	f := filepath.Join(dir, "a")
	os.WriteFile(f, []byte("a"), 0o644)
	run("add", ".")
	run("commit", "-qm", "i")
	future := time.Now().Add(2 * time.Second)
	os.Chtimes(f, future, future)
	idx := filepath.Join(dir, ".git", "index")
	before, _ := os.ReadFile(idx)
	if _, err := inspect(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(idx)
	if !bytes.Equal(before, after) {
		t.Fatal("inspect rewrote the index (optional lock not disabled)")
	}
}
