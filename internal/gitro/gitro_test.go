package gitro

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// StaleRepo builds a repo whose index stat data is stale (files touched after
// the add), the condition under which plain status rewrites the index.
func StaleRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	for _, n := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-qm", "i")
	future := time.Now().Add(2 * time.Second)
	for _, n := range []string{"a", "b"} {
		if err := os.Chtimes(filepath.Join(dir, n), future, future); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// IndexBytes returns the raw index so a rewrite is detectable by content,
// not just mtime.
func IndexBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestApplySetsEnvAndKeepsExisting(t *testing.T) {
	c := Apply(exec.Command("git", "status"))
	found := false
	for _, kv := range c.Env {
		if kv == Var {
			found = true
		}
	}
	if !found {
		t.Fatal("GIT_OPTIONAL_LOCKS=0 not set")
	}
	c = Apply(&exec.Cmd{Env: []string{"X=1"}})
	if c.Env[0] != "X=1" || c.Env[len(c.Env)-1] != Var || len(c.Env) != 7 {
		t.Fatalf("existing env not preserved: %v", c.Env)
	}
}

// The control: plain status DOES rewrite a stale index; the opt-out does not.
func TestPlainStatusRewritesIndexOptOutDoesNot(t *testing.T) {
	dir := StaleRepo(t)
	before := string(IndexBytes(t, dir))
	if out, err := Apply(exec.Command("git", "-C", dir, "status", "--porcelain=v2")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if string(IndexBytes(t, dir)) != before {
		t.Fatal("opt-out status rewrote the index")
	}
	if out, err := exec.Command("git", "-C", dir, "status", "--porcelain=v2").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if string(IndexBytes(t, dir)) == before {
		t.Skip("this git version did not refresh the index on plain status; control cannot discriminate")
	}
}
