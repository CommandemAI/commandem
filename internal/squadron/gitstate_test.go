package squadron

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func fixtureGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func fixtureWrite(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", name)
	fixtureGit(t, dir, "commit", "-m", "edit "+name)
}

// A lane that merged main must not be charged with the files main brought in,
// while files it edited itself (z) still count.
func TestObserveGitIgnoresFilesReceivedByMergingMain(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "primary")
	if err := os.Mkdir(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, primary, "init", "-b", "main")
	fixtureWrite(t, primary, "base.txt")
	wtA := filepath.Join(root, "a")
	wtB := filepath.Join(root, "b")
	fixtureGit(t, primary, "worktree", "add", "-b", "agent/a", wtA)
	fixtureGit(t, primary, "worktree", "add", "-b", "agent/b", wtB)
	fixtureWrite(t, wtA, "x.txt")
	fixtureWrite(t, wtA, "z.txt")
	fixtureWrite(t, wtB, "y.txt")
	fixtureWrite(t, wtB, "z.txt")
	// A lands on main.
	fixtureGit(t, primary, "merge", "--no-ff", "-m", "land a", "agent/a")
	// B merges main, receiving x and z from A; B's z edit conflicts, so B
	// resolves by keeping its own.
	cmd := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "merge", "--no-ff", "-m", "merge main", "main")
	cmd.Dir = wtB
	_ = cmd.Run()
	fixtureGit(t, wtB, "checkout", "--ours", "z.txt")
	fixtureGit(t, wtB, "add", "z.txt")
	fixtureGit(t, wtB, "commit", "-m", "merge main", "--allow-empty")

	// Make the primary look detached the way the live checkout does.
	fixtureGit(t, primary, "checkout", "--detach")

	got, ok := ObserveGit(wtB)
	if !ok {
		t.Fatal("ObserveGit not ok")
	}
	want := []string{"y.txt", "z.txt"}
	if !reflect.DeepEqual(got.Touched, want) {
		t.Fatalf("lane B touched %v, want %v (x.txt came from main)", got.Touched, want)
	}
	// A has landed, so nothing of A remains its own: no A/B overlap.
	a, _ := ObserveGit(wtA)
	if len(a.Touched) != 0 {
		t.Fatalf("landed lane A touched %v", a.Touched)
	}
	mv := func(id string, p []string) MemberView {
		m := MemberView{Status: StatusRunning, TouchedPaths: p}
		m.ID = id
		return m
	}
	if ov := overlaps([]MemberView{mv("a", a.Touched), mv("b", got.Touched)}); len(ov) != 0 {
		t.Fatalf("false overlap: %+v", ov)
	}
	// True-overlap control: an unlanded lane C also edits z and must report.
	wtC := filepath.Join(root, "c")
	fixtureGit(t, primary, "worktree", "add", "-b", "agent/c", wtC, "main~1")
	fixtureWrite(t, wtC, "z.txt")
	c, _ := ObserveGit(wtC)
	ov := overlaps([]MemberView{mv("b", got.Touched), mv("c", c.Touched)})
	if len(ov) != 1 || len(ov[0].Paths) != 1 || ov[0].Paths[0] != "z.txt" {
		t.Fatalf("true overlap lost: %+v", ov)
	}
}

// The first porcelain line starts with a space (" M path"); trimming the whole
// output used to cost the first dirty file its first character.
func TestObserveGitDirtyFirstPathKeepsItsFirstCharacter(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, repo, "init", "-b", "main")
	if err := os.Mkdir(filepath.Join(repo, "gallery"), 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureWrite(t, repo, "gallery/content.css")
	fixtureWrite(t, repo, "other.txt")
	// Tracked modification sorts first in porcelain output: " M gallery/content.css".
	if err := os.WriteFile(filepath.Join(repo, "gallery/content.css"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "name with space.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, repo, "mv", "other.txt", "renamed.txt")
	g, ok := ObserveGit(repo)
	if !ok || !g.Dirty {
		t.Fatalf("ObserveGit ok=%v dirty=%v", ok, g.Dirty)
	}
	want := []string{"gallery/content.css", "name with space.txt", "renamed.txt"}
	if !reflect.DeepEqual(g.Touched, want) {
		t.Fatalf("touched %v, want %v", g.Touched, want)
	}
}
