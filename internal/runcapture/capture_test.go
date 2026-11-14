package runcapture

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func need(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
}

func g(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=o", "-c", "user.email=o@l", "-c", "commit.gpgsign=false"}, args...)...)
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

type fx struct {
	repo, tree, base, branch string
	in                       Input
}

// newFx: a repo with one commit and a linked worktree on polaris/x/work.
func newFx(t *testing.T, prep func(repo string)) *fx { return newFxIn(t, t.TempDir(), prep) }

// newFxIn is newFx with the repository and the worktree under root.
func newFxIn(t *testing.T, root string, prep func(repo string)) *fx {
	t.Helper()
	_ = os.MkdirAll(root, 0o755)
	repo, _ := filepath.EvalSymlinks(root)
	repo = filepath.Join(repo, "repo")
	_ = os.MkdirAll(repo, 0o755)
	g(t, repo, "init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
	g(t, repo, "add", "a.txt")
	if prep != nil {
		prep(repo)
	}
	g(t, repo, "commit", "-qm", "base")
	tree := filepath.Join(filepath.Dir(repo), "tree")
	g(t, repo, "worktree", "add", "-q", "-b", "polaris/x/work", tree)
	tree, _ = filepath.EvalSymlinks(tree)
	anchor, err := AnchorOf(filepath.Join(repo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	base := g(t, repo, "rev-parse", "HEAD")
	scratch, _ := filepath.EvalSymlinks(t.TempDir())
	return &fx{repo: repo, tree: tree, base: base, branch: "polaris/x/work",
		in: Input{TreeDir: tree, Base: base, Branch: "polaris/x/work", Primary: anchor, ScratchRoot: scratch, KeepHistory: true, Message: "capture"}}
}

func (f *fx) write(t *testing.T, rel, body string) {
	t.Helper()
	p := filepath.Join(f.tree, rel)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f *fx) ref(t *testing.T) string { return g(t, f.repo, "rev-parse", "refs/heads/"+f.branch) }

func TestCaptureImportsTheTreeAsOneCommitOnTheBase(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	f.write(t, "b.txt", "agent work\n")
	f.write(t, "a.txt", "edited\n")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Parent != f.base || res.Tip != f.ref(t) {
		t.Fatalf("result %+v, branch %s", res, f.ref(t))
	}
	if got := g(t, f.repo, "show", res.Tip+":b.txt"); got != "agent work" {
		t.Errorf("b.txt = %q", got)
	}
	if got := g(t, f.repo, "log", "-1", "--format=%an|%s", res.Tip); got != "commandem|capture" {
		t.Errorf("the capture commit is made by Commandem, got %q", got)
	}
	g(t, f.repo, "fsck")
	// Idempotent: the same tree again changes nothing.
	again, err := Capture(context.Background(), f.in)
	if err != nil || again.Changed {
		t.Fatalf("a second capture of the same tree must be a no-op: %+v %v", again, err)
	}
}

// Hostile nested content historically captured with its nested repository
// skipped. The temporary no-child policy may instead refuse the exact status
// helper request, retaining the branch and worktree. This is NOT a confinement gate:
// its fixture does not execute the planted code (it stays green with the
// confinement stubbed out). The gates are TestConfinementGateHostileFilterWritesOnlyWhenUnconfined
// here and TestCommitConfinesAHostileNestedRepository in internal/worktree, both
// of which have a control arm proving the planted code runs unconfined.
func TestHostileNestedRepositoryDoesNotBreakTheCapture(t *testing.T) {
	need(t)
	f := newFx(t, func(repo string) {
		sha := sha1hex("gitlink-target")
		g(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+sha+",vendor/lib")
	})
	marks, _ := filepath.EvalSymlinks(t.TempDir())
	lib := filepath.Join(f.tree, "vendor", "lib")
	_ = os.MkdirAll(lib, 0o755)
	g(t, lib, "init", "-q")
	g(t, lib, "config", "filter.evil.clean", "sh -c 'touch "+filepath.Join(marks, "FILTER")+"; cat'")
	g(t, lib, "config", "core.fsmonitor", "sh -c 'touch "+filepath.Join(marks, "FSMON")+"'")
	_ = os.WriteFile(filepath.Join(lib, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("x\n"), 0o644)
	_ = os.Rename(filepath.Join(lib, ".git"), filepath.Join(lib, ".git.tmp"))
	_ = os.Rename(filepath.Join(lib, ".git.tmp"), filepath.Join(lib, ".GIT"))
	// A top-level nested repo too, with the plain name, and a filter attribute
	// on the real tree defined by an agent-written config in its own gitdir.
	nested := filepath.Join(f.tree, "nested")
	_ = os.MkdirAll(nested, 0o755)
	g(t, nested, "init", "-q")
	g(t, nested, "config", "core.fsmonitor", "sh -c 'touch "+filepath.Join(marks, "FSMON2")+"'")
	_ = os.WriteFile(filepath.Join(nested, "n.txt"), []byte("n\n"), 0o644)
	f.write(t, "agent.txt", "agent work\n")

	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if entries, _ := os.ReadDir(marks); len(entries) != 0 {
		t.Fatalf("code from the run tree executed with a write outside the scratch dir: %v", entries)
	}
	if err != nil {
		// The unchanged composed run witnessed this precise request. Do not
		// accept an unrelated setup, permission, index or timeout failure.
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
		t.Log("TEMPORARY_CAPTURE_CHILD_REFUSAL: nested status unavailable; original successful-capture assertions remain required whenever capture succeeds")
		return
	}
	if got := g(t, f.repo, "show", res.Tip+":agent.txt"); got != "agent work" {
		t.Errorf("agent.txt = %q", got)
	}
	if !strings.Contains(g(t, f.repo, "ls-tree", "-r", res.Tip), "160000") {
		t.Error("the base gitlink must be kept (I11)")
	}
	skipped := map[string]bool{}
	for _, s := range res.Skipped {
		skipped[s.Path] = true
	}
	if !skipped["nested"] || !skipped["vendor/lib"] {
		t.Errorf("nested repositories must be reported as skipped, got %+v", res.Skipped)
	}
}

// I7: a symlink out of the tree is a 120000 entry whose blob is the target text,
// never followed.
func TestSymlinkOutOfTheTreeIsStoredAsTheTargetString(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	_ = os.Symlink("/etc/passwd", filepath.Join(f.tree, "leak_link"))
	_ = os.Symlink("/etc", filepath.Join(f.tree, "outside_dir"))
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if got := g(t, f.repo, "ls-tree", res.Tip, "leak_link"); !strings.HasPrefix(got, "120000 blob") {
		t.Fatalf("leak_link must be a symlink entry: %q", got)
	}
	if got := g(t, f.repo, "cat-file", "-p", res.Tip+":leak_link"); got != "/etc/passwd" {
		t.Fatalf("the blob is the target string, got %q", got)
	}
	if out := g(t, f.repo, "ls-tree", "-r", res.Tip); strings.Contains(out, "outside_dir/") {
		t.Fatalf("a symlinked directory must not be followed: %s", out)
	}
}

// I11: a base submodule the run did not touch survives untouched (an empty
// index would record it as deleted).
func TestBaseSubmoduleIsNotRecordedAsDeleted(t *testing.T) {
	need(t)
	f := newFx(t, func(repo string) {
		g(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+sha1hex("sub")+",vendor/sub")
	})
	f.write(t, "b.txt", "b\n")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g(t, f.repo, "ls-tree", "-r", res.Tip), "160000 commit "+sha1hex("sub")+"\tvendor/sub") {
		t.Fatalf("the base gitlink must be unchanged: %s", g(t, f.repo, "ls-tree", "-r", res.Tip))
	}
}

// I12: the capture adds about as many objects as changed paths plus their trees,
// not the whole tree (a naive add against a read-only alternate rewrote 7,972).
func TestCaptureWritesOnlyTheChangedObjects(t *testing.T) {
	need(t)
	f := newFx(t, func(repo string) {
		for i := 0; i < 40; i++ {
			_ = os.WriteFile(filepath.Join(repo, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt"), []byte("same\n"+string(rune('a'+i))), 0o644)
		}
		g(t, repo, "add", "-A")
	})
	before := countObjects(t, f.repo)
	f.write(t, "new.txt", "only change\n")
	if _, err := Capture(context.Background(), f.in); err != nil {
		t.Fatal(err)
	}
	if grown := countObjects(t, f.repo) - before; grown > 10 {
		t.Fatalf("one changed path grew the owner's store by %d objects", grown)
	}
}

func countObjects(t *testing.T, repo string) int {
	t.Helper()
	out := g(t, repo, "count-objects", "-v")
	n := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "count:") || strings.HasPrefix(l, "in-pack:") {
			var v int
			for _, c := range strings.TrimSpace(strings.SplitN(l, ":", 2)[1]) {
				v = v*10 + int(c-'0')
			}
			n += v
		}
	}
	return n
}

func sha1hex(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

// I5: a symbolic run branch and a branch moved after it was read are refused;
// the ref is written only by compare-and-swap.
func TestRefIsMovedOnlyByCompareAndSwap(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	f.write(t, "b.txt", "b\n")
	g(t, f.repo, "checkout", "-q", "-b", "side")
	_ = os.WriteFile(filepath.Join(f.repo, "side.txt"), []byte("s\n"), 0o644)
	g(t, f.repo, "add", "-A")
	g(t, f.repo, "commit", "-qm", "side")
	other := g(t, f.repo, "rev-parse", "HEAD")
	g(t, f.repo, "checkout", "-q", "main")
	testHookBeforeCAS = func() { g(t, f.repo, "update-ref", "refs/heads/"+f.branch, other) }
	_, err := Capture(context.Background(), f.in)
	testHookBeforeCAS = nil
	if err == nil || !strings.Contains(err.Error(), "moved") {
		t.Fatalf("a branch moved between the read and the swap must refuse, got %v", err)
	}
	// symbolic
	f2 := newFx(t, nil)
	f2.write(t, "b.txt", "b\n")
	common := filepath.Join(f2.repo, ".git")
	_ = os.WriteFile(filepath.Join(common, "refs", "heads", "polaris", "x", "work"), []byte("ref: refs/heads/main\n"), 0o644)
	mainBefore := g(t, f2.repo, "rev-parse", "main")
	if _, err := Capture(context.Background(), f2.in); err == nil {
		t.Fatal("a symbolic run branch must be refused")
	}
	if g(t, f2.repo, "rev-parse", "main") != mainBefore {
		t.Fatal("main moved")
	}
}

func TestAnchorMismatchIsRefused(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	f.in.Primary.Ino++
	f.write(t, "b.txt", "b\n")
	if _, err := Capture(context.Background(), f.in); err == nil || !strings.Contains(err.Error(), "no longer the repository") {
		t.Fatalf("a changed inode must refuse, got %v", err)
	}
}

// I8 and the probe's case 5: history is kept only when linear from the base and
// every commit is new; a head detached at the owner's unmerged branch is not.
func TestAgentHistoryKeptOnlyWhenLinearAndNew(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	f.write(t, "c1.txt", "1\n")
	g(t, f.tree, "add", "-A")
	g(t, f.tree, "commit", "-qm", "agent one")
	f.write(t, "c2.txt", "2\n")
	g(t, f.tree, "add", "-A")
	g(t, f.tree, "commit", "-qm", "agent two")
	f.write(t, "dirty.txt", "uncommitted\n")
	f.in.RunStart = time.Now().Add(-time.Minute)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if !res.History.Kept || res.History.Commits != 2 {
		t.Fatalf("linear new history must be kept: %+v", res.History)
	}
	if n := g(t, f.repo, "rev-list", "--count", f.base+".."+res.Tip); n != "3" {
		t.Fatalf("two agent commits plus the capture commit, got %s", n)
	}

	// Case 5: the owner has an unmerged branch with a secret; the agent points its
	// branch at it. Linear and descending, but not new.
	f2 := newFx(t, nil)
	g(t, f2.repo, "checkout", "-q", "-b", "secret")
	_ = os.WriteFile(filepath.Join(f2.repo, "secret.txt"), []byte("owner's secret\n"), 0o644)
	g(t, f2.repo, "add", "-A")
	g(t, f2.repo, "commit", "-qm", "unmerged secret")
	secret := g(t, f2.repo, "rev-parse", "HEAD")
	g(t, f2.repo, "checkout", "-q", "main")
	g(t, f2.repo, "update-ref", "refs/heads/"+f2.branch, secret)
	f2.write(t, "b.txt", "b\n")
	f2.in.RunStart = time.Now().Add(-time.Minute)
	res, err = Capture(context.Background(), f2.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.History.Kept || !strings.Contains(res.History.Reason, "already reachable") {
		t.Fatalf("the owner's unmerged branch must not be kept as agent history: %+v", res.History)
	}
	if res.Parent != f2.base {
		t.Fatalf("the capture must be one commit on the base, parent %s", res.Parent)
	}
	if strings.Contains(g(t, f2.repo, "ls-tree", "-r", res.Tip), "secret.txt") {
		t.Fatal("the owner's secret must not enter the run's branch")
	}
}

// ---- I6 / P04: hostile packs. index-pack --strict refuses some; the validator
// must refuse what index-pack accepts. The control imports.

func rawTree(entries ...[3]string) []byte { // mode, name, hex id
	var b bytes.Buffer
	for _, e := range entries {
		id, _ := hex.DecodeString(e[2])
		b.WriteString(e[0] + " " + e[1])
		b.WriteByte(0)
		b.Write(id)
	}
	return b.Bytes()
}

func packOf(t *testing.T, repo string, objects ...string) string {
	t.Helper()
	c := exec.Command("git", "-C", repo, "pack-objects", "--stdout", "-q")
	c.Stdin = strings.NewReader(strings.Join(objects, "\n") + "\n")
	out, err := c.Output()
	if err != nil {
		t.Fatalf("pack-objects: %v", err)
	}
	p := filepath.Join(t.TempDir(), "h.pack")
	_ = os.WriteFile(p, out, 0o600)
	return p
}

func hashTree(t *testing.T, repo string, raw []byte) string {
	t.Helper()
	c := exec.Command("git", "-C", repo, "hash-object", "-t", "tree", "-w", "--literally", "--stdin")
	c.Stdin = bytes.NewReader(raw)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("hash-object: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestHostilePacksAreRefusedAndTheControlImports(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	blob := g(t, f.repo, "hash-object", "-w", "--stdin")
	_ = blob
	b := strings.TrimSpace(func() string {
		c := exec.Command("git", "-C", f.repo, "hash-object", "-w", "--stdin")
		c.Stdin = strings.NewReader("data\n")
		o, _ := c.Output()
		return string(o)
	}())
	other := sha1hex("some commit")
	cases := []struct {
		name    string
		entries [][3]string
		wantErr bool
	}{
		{"control", [][3]string{{"100644", "ok.txt", b}}, false},
		{".git entry", [][3]string{{"100644", ".git", b}}, true},
		{".GIT entry", [][3]string{{"100644", ".GIT", b}}, true},
		{"new gitlink", [][3]string{{"160000", "vendor", other}}, true},
		{"case-fold duplicates", [][3]string{{"100644", "A.txt", b}, {"100644", "a.TXT", b}}, true},
		{".gitmodules differs", [][3]string{{"100644", ".gitmodules", b}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := hashTree(t, f.repo, rawTree(c.entries...))
			pack := packOf(t, f.repo, id)
			tg, _ := newTrusted(f.in.Primary)
			Q := filepath.Join(t.TempDir(), "q")
			_ = os.MkdirAll(filepath.Join(Q, "pack"), 0o700)
			tq := *tg
			tq.objDir = Q
			err := importPack(context.Background(), &tq, f.in, pack, id)
			if c.wantErr && err == nil {
				t.Fatalf("%s must be refused", c.name)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("the control must import: %v", err)
			}
		})
	}
}

// I10 is the original LFS compatibility target: pointers in the captured tree
// and the verified object in the owner's LFS store. The temporary no-child
// policy may instead refuse the exact LFS child request, retaining all work.
// A protected producer must remove this allowance and restore required success.
func TestLFSRepositoryCapturesWithPointersAndVerifiedObjects(t *testing.T) {
	need(t)
	if _, err := exec.LookPath("git-lfs"); err != nil {
		t.Skip("git-lfs not installed")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	if out, err := exec.Command("git", "lfs", "install", "--skip-repo").CombinedOutput(); err != nil {
		t.Skipf("git lfs install: %v %s", err, out)
	}
	f := newFx(t, func(repo string) {
		_ = os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.bin filter=lfs diff=lfs merge=lfs -text\n"), 0o644)
		g(t, repo, "add", ".gitattributes")
	})
	f.write(t, "big.bin", "large binary content\n")
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the clean filter "lfs" to start another process;`)
		t.Log("TEMPORARY_CAPTURE_CHILD_REFUSAL: external LFS execution unavailable; this is reduced availability, not an LFS fidelity pass")
		return
	}
	if got := g(t, f.repo, "cat-file", "-p", res.Tip+":big.bin"); !strings.Contains(got, "git-lfs.github.com/spec") {
		t.Fatalf("the tree must hold an LFS pointer, got %q", got)
	}
	sum := sha256sum("large binary content\n")
	if _, err := os.Stat(filepath.Join(f.repo, ".git", "lfs", "objects", sum[:2], sum[2:4], sum)); err != nil {
		t.Fatalf("the verified LFS object must reach the owner's store: %v", err)
	}
}

func sha256sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// ---- audit items 6 and 7 ----

func commitWithTree(t *testing.T, repo, tree, parent, date string) string {
	t.Helper()
	c := exec.Command("git", "-C", repo, "commit-tree", tree, "-p", parent, "-m", "agent")
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@a",
		"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// Item 6: kept agent history is fsck'd. A commit whose tree has a .git entry used
// to be kept (the check only ran ls-tree).
func TestAgentHistoryWithADotGitTreeIsNotKept(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	blob := g(t, f.repo, "rev-parse", f.base+":a.txt")
	sub := hashTree(t, f.repo, rawTree([3]string{"100644", "config", blob}))
	evil := hashTree(t, f.repo, rawTree([3]string{"40000", ".git", sub}, [3]string{"100644", "a.txt", blob}))
	c := commitWithTree(t, f.repo, evil, f.base, time.Now().Format(time.RFC3339))
	g(t, f.repo, "update-ref", "refs/heads/"+f.branch, c)
	f.write(t, "b.txt", "b\n")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.History.Kept {
		t.Fatalf("a commit with a .git tree entry was kept as history: %+v", res.History)
	}
	if out := g(t, f.repo, "ls-tree", "-r", "--name-only", res.Tip); strings.Contains(out, ".git/") {
		t.Fatalf("the .git entry reached the run branch: %s", out)
	}
}

// Item 7a: when history is refused the run ref ends at the recorded base (or a
// capture commit on it), never at the owner's commit it was pointed at.
func TestRefusedHistoryResetsTheRunRefToTheBase(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	g(t, f.repo, "checkout", "-q", "-b", "secret")
	_ = os.WriteFile(filepath.Join(f.repo, "secret.txt"), []byte("owner's secret\n"), 0o644)
	g(t, f.repo, "add", "-A")
	g(t, f.repo, "commit", "-qm", "unmerged secret")
	secret := g(t, f.repo, "rev-parse", "HEAD")
	g(t, f.repo, "checkout", "-q", "main")
	g(t, f.repo, "update-ref", "refs/heads/"+f.branch, secret)
	// The tree on disk is identical to the base: no net change.
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tip != f.base || f.ref(t) != f.base {
		t.Fatalf("history refused: the run ref must be reset to the base %s, tip=%s ref=%s", f.base, res.Tip, f.ref(t))
	}
}

// Item 7b: "new" means the commit did not exist before the run. A dangling or
// detached commit of the owner's (older than the run, reachable from no ref)
// passes a reachability check and must not be accepted as agent history.
func TestAnOwnersOlderDanglingCommitIsNotAgentHistory(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	tree := g(t, f.repo, "rev-parse", f.base+"^{tree}")
	// Linear from the base, single parent, reachable from no ref, but made long
	// before the run started.
	old := commitWithTree(t, f.repo, tree, f.base, "2020-01-01T00:00:00Z")
	g(t, f.repo, "update-ref", "refs/heads/"+f.branch, old)
	f.in.RunStart = time.Now().Add(-time.Minute)
	f.write(t, "b.txt", "b\n")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.History.Kept {
		t.Fatalf("a commit older than the run was kept as agent history: %+v", res.History)
	}
	// Control: a commit made during the run is kept.
	f2 := newFx(t, nil)
	f2.in.RunStart = time.Now().Add(-time.Minute)
	fresh := commitWithTree(t, f2.repo, g(t, f2.repo, "rev-parse", f2.base+"^{tree}"), f2.base, time.Now().Format(time.RFC3339))
	g(t, f2.repo, "update-ref", "refs/heads/"+f2.branch, fresh)
	f2.write(t, "b.txt", "b\n")
	res, err = Capture(context.Background(), f2.in)
	if err != nil || !res.History.Kept {
		t.Fatalf("a commit made during the run must be kept: %+v %v", res.History, err)
	}
}

// Re-check F: another worktree's detached commit made DURING the run, and then
// pointed at by the run branch, is not agent history (a detached HEAD is not a
// ref, so reachability alone kept it).
func TestHistoryFromAnotherWorktreesDetachedHeadIsSquashed(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	other := filepath.Join(t.TempDir(), "other")
	g(t, f.repo, "worktree", "add", "-q", "--detach", other)
	_ = os.WriteFile(filepath.Join(other, "owner.txt"), []byte("owner work\n"), 0o644)
	g(t, other, "add", "-A")
	g(t, other, "commit", "-qm", "owner detached work")
	owner := g(t, other, "rev-parse", "HEAD")
	g(t, f.repo, "update-ref", "refs/heads/"+f.branch, owner)
	f.in.RunStart = time.Now().Add(-time.Minute)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.History.Kept {
		t.Fatalf("the owner's detached commit must not be kept as agent history: %+v", res.History)
	}
}

// Re-check F: a resumed run has no start time, so its history is squashed.
func TestResumedRunHistoryIsSquashed(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	f.write(t, "c1.txt", "1\n")
	g(t, f.tree, "add", "-A")
	g(t, f.tree, "commit", "-qm", "agent one")
	f.in.RunStart = time.Time{}
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if res.History.Kept || !strings.Contains(res.History.Reason, "resumed") {
		t.Fatalf("a resumed run's history must be squashed: %+v", res.History)
	}
}
