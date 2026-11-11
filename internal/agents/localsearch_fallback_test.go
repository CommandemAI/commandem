package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Without an rg binary the local search tool must still search, honouring
// .gitignore, rather than failing with an exec error.
func TestLocalSearchWorksWithoutRipgrep(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available")
	}
	bin := t.TempDir()
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	root := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", "ignored.txt\n")
	write("a.go", "package a\nvar needle = 1\n")
	write("b.md", "needle in docs\n")
	write("ignored.txt", "needle hidden\n")

	res := localSearch(t.Context(), root, "needle", "")
	if res.IsError {
		t.Fatalf("search errored without rg: %s", res.Text)
	}
	if !strings.Contains(res.Text, "a.go") || !strings.Contains(res.Text, "b.md") {
		t.Fatalf("missing matches: %q", res.Text)
	}
	if strings.Contains(res.Text, "ignored.txt") {
		t.Fatalf("gitignored file was searched: %q", res.Text)
	}
	if res := localSearch(t.Context(), root, "needle", "*.go"); strings.Contains(res.Text, "b.md") || !strings.Contains(res.Text, "a.go") {
		t.Fatalf("glob not applied: %q", res.Text)
	}
	if res := localSearch(t.Context(), root, "zzz-nothing", ""); res.IsError || !strings.Contains(res.Text, "No matches") {
		t.Fatalf("no-match result = %+v", res)
	}
}
