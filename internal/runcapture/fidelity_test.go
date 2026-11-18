package runcapture

import (
	"context"
	"crypto/rand"
	"fmt"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Fidelity: the capture must produce what the owner's own `git add -A && git
// commit` would have produced in that worktree, or refuse; never silently
// differ. These tests are built from the batch-20 re-check probes.

const upper = "tr a-z A-Z"
const lower = "tr A-Z a-z"

// cryptRepo prepares a repo whose OWN config (not the global one) defines a
// git-crypt-shaped clean/smudge pair: base blobs hold the "encrypted" (upper
// case) form, worktrees hold plaintext (lower case).
func cryptRepo(t *testing.T, name string) *fx {
	t.Helper()
	return newFx(t, func(repo string) {
		g(t, repo, "config", "filter."+name+".clean", upper)
		g(t, repo, "config", "filter."+name+".smudge", lower)
		g(t, repo, "config", "filter."+name+".required", "true")
		_ = os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.sec filter="+name+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "secret.sec"), []byte("secret plaintext\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "touched.sec"), []byte("old\n"), 0o644)
		g(t, repo, "add", "-A")
	})
}

func testLocalFilter(t *testing.T, name string) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := cryptRepo(t, name)
	baseSecret := g(t, f.repo, "rev-parse", f.base+":secret.sec")
	if got := g(t, f.repo, "show", f.base+":secret.sec"); got != "SECRET PLAINTEXT" {
		t.Fatalf("fixture: the base blob must be the filtered form, got %q", got)
	}
	f.write(t, "touched.sec", "new content\n")
	f.write(t, "plain.txt", "plain\n")
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		// The no-child policy cannot run this owner's required clean driver.
		// Keep the original fidelity assertions for a successful in-process path.
		causes := []string{fmt.Sprintf("git update-index requires the clean filter %q to start another process;", name)}
		if name == "lfs" {
			// The LFS helper can first be needed while staging or refreshing.
			causes = append(causes, `git add requires the clean filter "lfs" to start another process;`)
		}
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, causes...)
		return
	}
	if got := g(t, f.repo, "rev-parse", res.Tip+":secret.sec"); got != baseSecret {
		t.Fatalf("an UNTOUCHED filtered file must keep its base blob; it became %q (plaintext: %q)", got, g(t, f.repo, "show", res.Tip+":secret.sec"))
	}
	if got := g(t, f.repo, "show", res.Tip+":touched.sec"); got != "NEW CONTENT" {
		t.Fatalf("a touched filtered file must be cleaned by the owner's driver, got %q", got)
	}
	if got := g(t, f.repo, "show", res.Tip+":plain.txt"); got != "plain" {
		t.Fatalf("plain.txt = %q", got)
	}
}

func TestFidelityRepoLocalCleanFilterKeepsUntouchedBlobAndCleansTouched(t *testing.T) {
	testLocalFilter(t, "crypt")
}

// `git lfs install --local` writes filter.lfs.* into the repository's own config.
func TestFidelityLfsInstalledLocallyIsHonoured(t *testing.T) { testLocalFilter(t, "lfs") }

func TestFidelityFilterAttributeWithNoDriverRefusesTheCapture(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := newFx(t, func(repo string) {
		_ = os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.bin filter=ghostfilter\n"), 0o644)
		g(t, repo, "add", ".gitattributes")
	})
	f.write(t, "x.bin", "payload\n")
	before := f.ref(t)
	_, err := Capture(context.Background(), f.in)
	if err == nil || !strings.Contains(err.Error(), "ghostfilter") {
		t.Fatalf("a filter attribute with no trusted driver must refuse the capture, naming the filter; got %v", err)
	}
	if f.ref(t) != before {
		t.Fatal("a refused capture moved the branch")
	}
}

// A filter defined ONLY by a file the run can write (its own worktree's config
// or a nested repository) is never an owner-trusted driver.
func TestFidelityFilterDefinedOnlyInTheRunTreeIsNotTrusted(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := newFx(t, nil)
	f.write(t, ".gitattributes", "*.bin filter=planted\n")
	f.write(t, "x.bin", "payload\n")
	gd := g(t, f.tree, "rev-parse", "--absolute-git-dir")
	_ = os.WriteFile(filepath.Join(gd, "config.worktree"), []byte("[filter \"planted\"]\n\tclean = cat\n"), 0o644)
	_, err := Capture(context.Background(), f.in)
	if err == nil || !strings.Contains(err.Error(), "planted") {
		t.Fatalf("got %v", err)
	}
}

func TestFidelityOwnerIgnoresAreHonoured(t *testing.T) {
	need(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.WriteFile(filepath.Join(home, ".gitignore_global"), []byte(".DS_Store\n*.globalignored\n"), 0o644)
	_ = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[core]\n\texcludesFile = ~/.gitignore_global\n"), 0o644)
	f := newFx(t, nil)
	_ = os.WriteFile(filepath.Join(f.repo, ".git", "info", "exclude"), []byte("*.infoexcluded\n"), 0o644)
	f.write(t, "keep.txt", "k\n")
	f.write(t, ".DS_Store", "x")
	f.write(t, "n.globalignored", "x")
	f.write(t, "n.infoexcluded", "x")
	f.write(t, "sub/.DS_Store", "x")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	ls := g(t, f.repo, "ls-tree", "-r", "--name-only", res.Tip)
	for _, bad := range []string{".DS_Store", "globalignored", "infoexcluded"} {
		if strings.Contains(ls, bad) {
			t.Fatalf("%s is ignored by the owner and must not be captured:\n%s", bad, ls)
		}
	}
	if !strings.Contains(ls, "keep.txt") {
		t.Fatalf("keep.txt missing:\n%s", ls)
	}
}

func TestFidelityCaseOnlyRenameDoesNotFailTheCapture(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := newFx(t, nil)
	if err := os.Rename(filepath.Join(f.tree, "a.txt"), filepath.Join(f.tree, "A.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.tree, "a.txt")); err != nil {
		t.Skip("this filesystem is case-sensitive; a case-only rename is an ordinary rename here")
	}
	f.write(t, "b.txt", "other work\n")
	if _, err := Capture(context.Background(), f.in); err != nil {
		t.Fatalf("a case-only rename must not fail the capture: %v", err)
	}
}

// --- submodules ---

func submoduleFx(t *testing.T) (f *fx, libsrc string) {
	t.Helper()
	libsrc, _ = filepath.EvalSymlinks(t.TempDir())
	g(t, libsrc, "init", "-q")
	_ = os.WriteFile(filepath.Join(libsrc, "l"), []byte("l\n"), 0o644)
	g(t, libsrc, "add", "l")
	g(t, libsrc, "commit", "-qm", "lib")
	libsha := g(t, libsrc, "rev-parse", "HEAD")
	f = newFx(t, func(repo string) {
		g(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", libsrc, "vend")
		g(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+sha1hex("unpopulated")+",unpop")
	})
	// vend is POPULATED in the run's worktree; unpop never is.
	lib := filepath.Join(f.tree, "vend")
	_ = os.MkdirAll(lib, 0o755)
	g(t, lib, "init", "-q", ".")
	g(t, lib, "fetch", "-q", libsrc, "HEAD")
	g(t, lib, "reset", "-q", "--hard", libsha)
	return f, libsrc
}

func TestFidelityUntouchedSubmodulesAreCarriedSilently(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f, _ := submoduleFx(t)
	f.write(t, "ok.txt", "ordinary edit\n")
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
		return
	}
	if len(res.Skipped) != 0 {
		t.Fatalf("an untouched populated and an unpopulated submodule must not be reported: %+v", res.Skipped)
	}
	if !res.Changed || g(t, f.repo, "ls-tree", res.Tip, "vend") != g(t, f.repo, "ls-tree", f.base, "vend") ||
		!strings.Contains(g(t, f.repo, "ls-tree", res.Tip, "unpop"), sha1hex("unpopulated")) {
		t.Fatalf("the gitlinks must be carried over from the base: %+v\nbase: %s\ntip: %s", res, g(t, f.repo, "ls-tree", f.base), g(t, f.repo, "ls-tree", res.Tip))
	}
}

func TestFidelityEditInsideASubmoduleIsRecorded(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f, _ := submoduleFx(t)
	_ = os.WriteFile(filepath.Join(f.tree, "vend", "l"), []byte("edited inside\n"), 0o644)
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
	} else if len(res.Skipped) != 1 || res.Skipped[0].Path != "vend" {
		t.Fatalf("an edit inside the submodule must be recorded as not captured: %+v", res.Skipped)
	}
	// and a commit inside it (its HEAD moved)
	f2, _ := submoduleFx(t)
	_ = os.WriteFile(filepath.Join(f2.tree, "vend", "l"), []byte("committed inside\n"), 0o644)
	g(t, filepath.Join(f2.tree, "vend"), "commit", "-qam", "inside")
	beforeRef2, beforeTree2 := f2.ref(t), dCaptureRefusalTree(t, f2.tree)
	res2, err := Capture(context.Background(), f2.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f2, beforeRef2, beforeTree2, res2, err,
			`git diff-files while inspecting submodules requires the helper "status";`)
		return
	}
	if len(res2.Skipped) != 1 || res2.Skipped[0].Path != "vend" {
		t.Fatalf("a moved submodule HEAD must be recorded: %+v", res2.Skipped)
	}
}

// --- survivors ---

// Audit E: a process that starts its OWN SESSION is not in the step's process
// group, so killing the group does not reach it. It must still not be able to
// add a file to the tip: the tip is verified against the index the trusted side
// copied out when the add step exited.
func TestFidelityASetsidSurvivorCannotAddAFileToTheTip(t *testing.T) {
	need(t)
	marker := "CM_CAPTURE_SURVIVOR_" + rand.Text()
	t.Logf("OWNED_SURVIVOR_MARKER %s", marker)
	t.Setenv("HOME", t.TempDir())
	bin, _ := gitbin.Path()
	script := `#!/bin/sh
S="$TMPDIR/.."
/usr/bin/perl -MPOSIX -e 'fork and exit; POSIX::setsid(); open(STDIN,"</dev/null");open(STDOUT,">/dev/null");open(STDERR,">/dev/null"); my $S=$ARGV[0]; $ENV{GIT_DIR}="$S/git"; $ENV{GIT_INDEX_FILE}="$S/index"; delete $ENV{GIT_WORK_TREE}; delete $ENV{GIT_PREFIX}; my $b=` + "`echo stolen | GITBIN hash-object -w --stdin`" + `; chomp $b; for(1..3000){ last unless -e "$S/index.lock"; select(undef,undef,undef,0.002);} system("GITBIN","update-index","--add","--cacheinfo","100644,$b,STOLEN.txt"); sleep 20; # FIDELITYSURVIVOR' "$S" </dev/null >/dev/null 2>&1
cat
`
	script = strings.ReplaceAll(script, "GITBIN", bin)
	script = strings.ReplaceAll(script, "FIDELITYSURVIVOR", marker)
	f, _ := auditHostile(t, script)
	defer func() { _ = exec.Command("pkill", "-f", marker).Run() }()
	res, err := Capture(context.Background(), f.in)
	if err == nil {
		if ls := g(t, f.repo, "ls-tree", "-r", "--name-only", res.Tip); strings.Contains(ls, "STOLEN.txt") {
			t.Fatalf("a setsid process the run left behind added STOLEN.txt to the tip:\n%s", ls)
		}
		return
	}
	// A refusal must be readable, not raw git text.
	if strings.Contains(err.Error(), "exit status") || strings.Contains(err.Error(), "index.lock") {
		t.Fatalf("the refusal must be plain, not raw git output: %v", err)
	}
}

// Re-check 3: there is NO fallback. A missing worktree index refuses the capture
// with a plain reason and moves nothing.
func TestMissingWorktreeIndexRefusesTheCapture(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := newFx(t, nil)
	f.write(t, "c1.txt", "agent committed\n")
	g(t, f.tree, "add", "-A")
	g(t, f.tree, "commit", "-qm", "agent one")
	gd := g(t, f.tree, "rev-parse", "--absolute-git-dir")
	if err := os.Remove(filepath.Join(gd, "index")); err != nil {
		t.Fatal(err)
	}
	f.write(t, "d.txt", "late\n")
	f.in.RunStart = time.Now().Add(-time.Minute)
	before := f.ref(t)
	_, err := Capture(context.Background(), f.in)
	if err == nil || !strings.Contains(err.Error(), "index cannot be used") || !strings.Contains(err.Error(), "git reset") || strings.Contains(err.Error(), "would fail there too") || strings.Contains(err.Error(), "exit status") {
		t.Fatalf("a missing index must refuse plainly, got %v", err)
	}
	if f.ref(t) != before {
		t.Fatal("a refused capture moved the branch")
	}
}

// --- read-denies (re-check H, I) ---

func catUnderCaptureProfile(t *testing.T, path, scratch string, deny []string) error {
	t.Helper()
	n, a, ok := wrapCapture("/bin/cat", []string{path}, scratch, deny)
	if !ok {
		t.Fatal("no sandbox")
	}
	return exec.Command(n, a...).Run()
}

func TestReadDenyListCoversTheLocationsTheAuditFound(t *testing.T) {
	need(t)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "Library", "Application Support", "commandem"))
	scratch := filepath.Join(home, "Library", "Application Support", "commandem", "captures", "c-x")
	_ = os.MkdirAll(scratch, 0o755)
	_ = os.WriteFile(filepath.Join(scratch, "own"), []byte("mine\n"), 0o600)
	deny := credentialPaths()
	for _, rel := range []string{
		".claude.json", ".gemini/oauth_creds.json", ".antigravity/token", ".cursor/mcp.json", ".azure/accessTokens.json",
		".cache/huggingface/token", ".huggingface/token", ".bash_history", ".zsh_history", ".python_history",
		"Library/Application Support/Google/Chrome/Default/Login Data", "Library/Safari/History.db",
		"Library/Application Support/Firefox/Profiles/p/cookies.sqlite", "Library/Application Support/Arc/StorableSidebar.json",
		"Library/Application Support/BraveSoftware/x", "Library/Application Support/Microsoft Edge/x",
		"Library/Cookies/Cookies.binarycookies", "Library/Mail/V10/x", "Library/Messages/chat.db",
		"Library/Application Support/commandem/runs.json",
		".ssh/id_ed25519", ".aws/credentials", ".netrc", ".config/gh/hosts.yml",
	} {
		p := filepath.Join(home, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("secret\n"), 0o600)
		if err := catUnderCaptureProfile(t, p, scratch, deny); err == nil {
			t.Errorf("%s was readable under the capture profile", rel)
		}
	}
	other := filepath.Join(home, "Documents", "notes.txt")
	_ = os.MkdirAll(filepath.Dir(other), 0o755)
	_ = os.WriteFile(other, []byte("fine\n"), 0o644)
	if err := catUnderCaptureProfile(t, other, scratch, deny); err != nil {
		t.Errorf("an ordinary file must stay readable (the list is a deny list, not an allowlist): %v", err)
	}
	if err := catUnderCaptureProfile(t, filepath.Join(scratch, "own"), scratch, deny); err != nil {
		t.Errorf("scratch inside the denied support dir must stay readable: %v", err)
	}
}

func TestEnvFilesInThePrimaryCheckoutAreDenied(t *testing.T) {
	need(t)
	t.Setenv("HOME", t.TempDir())
	f := newFx(t, nil)
	_ = os.WriteFile(filepath.Join(f.repo, ".env"), []byte("KEY=1\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(f.repo, "svc", "api"), 0o755)
	_ = os.WriteFile(filepath.Join(f.repo, "svc", "api", ".env.local"), []byte("KEY=2\n"), 0o600)
	deny := denyPaths(f.in)
	scratch := f.in.ScratchRoot
	for _, p := range []string{filepath.Join(f.repo, ".env"), filepath.Join(f.repo, "svc", "api", ".env.local")} {
		if err := catUnderCaptureProfile(t, p, scratch, deny); err == nil {
			t.Errorf("%s was readable", p)
		}
	}
	if err := catUnderCaptureProfile(t, filepath.Join(f.repo, "a.txt"), scratch, deny); err != nil {
		t.Errorf("tracked files stay readable: %v", err)
	}
}

func TestRunTreeUnderADeniedPathFailsWithAPlainMessage(t *testing.T) {
	need(t)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	f := newFxIn(t, filepath.Join(home, ".config", "gh", "proj"), nil)
	_, err := Capture(context.Background(), f.in)
	if err == nil || !strings.Contains(err.Error(), ".config/gh") || strings.Contains(err.Error(), "exit status 128") {
		t.Fatalf("want a plain message naming the denied path, got %v", err)
	}
}

// Re-check 3 item 8: entries the run marked assume-unchanged or skip-worktree
// that the owner's own index did not have are reported as review caveats.
func TestReviewCaveatsListFlagsTheOwnersIndexDidNotHave(t *testing.T) {
	need(t)
	h := dHome(t)
	f := newFx(t, nil)
	f.write(t, "a.txt", "MODIFIED but hidden\n")
	dMust(t, h, f.tree, "update-index", "--skip-worktree", "a.txt")
	f.write(t, "n.txt", "n\n")
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Caveats) != 1 || res.Caveats[0] != "a.txt" {
		t.Fatalf("caveats = %v, want [a.txt]", res.Caveats)
	}
	// A sparse primary's own skip-worktree entries are the owner's, not the run's.
	h2 := dHome(t)
	f2 := dSparse(t, h2, true)
	f2.write(t, "keep/new.txt", "agent\n")
	res2, err := Capture(context.Background(), f2.in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Caveats) != 0 {
		t.Fatalf("the owner's own sparse entries must not be caveats: %v", res2.Caveats)
	}
}

// Re-check 4: the review-caveat list stored on the run is capped (first 50 + a count).
func TestReviewCaveatsAreCapped(t *testing.T) {
	need(t)
	f := newFx(t, nil)
	tg, err := newTrusted(f.in.Primary)
	if err != nil {
		t.Fatal(err)
	}
	flagged := map[string]bool{}
	for i := 0; i < 80; i++ {
		flagged[fmt.Sprintf("p%03d.txt", i)] = true
	}
	got := caveatsFor(context.Background(), tg, flagged)
	if len(got) != 51 || !strings.Contains(got[50], "30 more") {
		t.Fatalf("want 50 paths and a count, got %d: last %q", len(got), got[len(got)-1])
	}
}
