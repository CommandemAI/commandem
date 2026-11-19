// Package worktree isolates an agent run in a throwaway git worktree on a
// fresh branch, so an unattended agent (autopilot / runner) never mutates the
// user's live working tree. The caller runs the agent in Dir, then reviews the
// diff and merges or discards the branch. This is P2 of the conductor roadmap
// -- the local-first sandbox, the right-sized answer vs container sandboxes:
// the agent gets a real, writable checkout, but its blast radius is one branch
// you review before anything touches your working copy.
package worktree

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/runcapture"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// RunBranchLeaf ends every throwaway run branch: polaris/<name>/work. The run
// owns the whole directory refs/heads/polaris/<name>/, so a sandbox can be
// granted write access to that directory alone (git creates <ref>.lock beside
// the ref, which is why a single-ref grant is impossible) instead of all of
// refs/heads, where a run could move main or a sibling lane's branch.
const RunBranchLeaf = "/work"

// Worktree is an isolated git worktree on a new branch off the repo's HEAD.
type Worktree struct {
	Repo   string // the source repo working dir
	Dir    string // the isolated worktree dir (under os.TempDir)
	Branch string // the new branch the agent works on
	base   string // the commit HEAD pointed at when created (the diff base)

	// Pins recorded at creation, before any agent runs. The agent may be granted
	// write access to this worktree's own gitdir, so after the run nothing in
	// the worktree's git plumbing can be trusted: Verify compares these, and the
	// post-run git calls run with GIT_DIR/GIT_COMMON_DIR forced to them.
	pin pins

	// refs is every other ref at creation, for CheckRefs.
	refs map[string]string

	// toolOwned marks a scratch checkout Commandem itself moves HEAD in (gate
	// baselines, integration stacks): no agent runs there, so HEAD and the run
	// branch are not pinned, but the .git pointer, commondir and config.worktree
	// still are.
	toolOwned bool

	// confined: the run executed under a kernel sandbox, so every git command
	// on this tree runs inside a seatbelt profile with the same writable roots.
	confined bool

	tip string // the commit this instance's capture recorded

	created time.Time         // run start: agent history must be newer than this
	anchor  runcapture.Anchor // the owner's common dir by path + device + inode (the trusted side's only cwd)
	skipped []runcapture.Skipped
	caveats []string

	// changes is the advisory ref record of the last CheckRefs.
	changes []RefChange

	// integrity is the first integrity failure CheckIntegrity saw. It is sticky:
	// a later Commit must keep refusing.
	integrity error
}

type pins struct {
	gitFile   string            // exact content of <Dir>/.git
	gitdir    string            // absolute per-worktree git dir
	common    string            // absolute shared git dir
	commondir string            // exact content of <gitdir>/commondir
	head      string            // exact content of <gitdir>/HEAD (symbolic ref to Branch)
	files     map[string]string // sha256 of the gitdir files that carry config or attributes ("-" when absent)
	recorded  bool
}

// Base is the immutable commit from which this isolated branch was created.
func (w *Worktree) Base() string { return w.base }

// newRunDirectory resolves the trusted temporary parent before a new run root
// exists. The fresh canonical child is passed to Git and recorded before any
// agent runs; an existing or post-run R is never re-resolved into new authority.
func newRunDirectory() (string, error) {
	parent, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", fmt.Errorf("resolve worktree temporary parent: %w", err)
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", fmt.Errorf("resolve worktree temporary parent: %w", err)
	}
	return os.MkdirTemp(parent, "polaris-wt-")
}

// Create makes a worktree on a new branch off the repo's current HEAD. repoDir
// must be inside a git work tree with at least one commit. label seeds the
// branch name (sanitized); uniq disambiguates concurrent runs.
func Create(repoDir, label, uniq string) (*Worktree, error) {
	if !isGitRepo(repoDir) {
		return nil, fmt.Errorf("not a git repository: %s", repoDir)
	}
	base, err := git(repoDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("repo has no commits (worktree isolation needs a HEAD): %w", err)
	}
	// A short random suffix makes the branch collision-resistant: two runs in
	// the same wall-clock second (a second-resolution uniq) or a reused
	// timestamp would otherwise collide and the second `worktree add` would
	// fail before doing work. Create runs before the single-flight lock, so it
	// can't rely on serialization. (Audit L1.)
	branch := "polaris/" + sanitize(label) + "-" + sanitize(uniq) + "-" + randSuffix() + RunBranchLeaf
	dir, err := newRunDirectory()
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", "-b", branch, dir, "HEAD"); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add: %w", err)
	}
	return finishCreate(repoDir, dir, branch, strings.TrimSpace(base))
}

// CreateAt makes a worktree on a new (unnamed-branch-less, detached) checkout
// of a SPECIFIC PAST commit -- unlike Create, which always isolates the
// repo's CURRENT HEAD. This is `deploy --rollback`'s primitive (owner
// decision 2026-10-28 §5): re-deploying an old commit when the primary
// checkout's HEAD has since moved on, without ever touching the primary
// checkout's own HEAD (the design's "Commandem never runs git checkout for
// you" invariant -- it isolates the OLD commit in a throwaway dir instead).
// commit must resolve to a real commit in repoDir; label/uniq are the same
// branch-naming inputs Create takes.
func CreateAt(repoDir, label, uniq, commit string) (*Worktree, error) {
	if !isGitRepo(repoDir) {
		return nil, fmt.Errorf("not a git repository: %s", repoDir)
	}
	resolved, err := git(repoDir, "rev-parse", "--verify", strings.TrimSpace(commit)+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("commit %q does not exist in %s: %w", commit, repoDir, err)
	}
	resolved = strings.TrimSpace(resolved)
	branch := "polaris/" + sanitize(label) + "-" + sanitize(uniq) + "-" + randSuffix() + RunBranchLeaf
	dir, err := newRunDirectory()
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", "-b", branch, dir, resolved); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add: %w", err)
	}
	return finishCreate(repoDir, dir, branch, resolved)
}

// Resume checks out an existing isolated run branch into a fresh temporary
// worktree. A context-review pause commits and removes its first checkout so
// the branch survives app relaunches without leaving a temp directory as the
// authority. The merge base remains the diff baseline for final review.
func Resume(repoDir, branch string) (*Worktree, error) { return ResumeAt(repoDir, branch, "") }

// ResumeAt is Resume that refuses a branch not at wantTip, the commit Commandem
// recorded for it (persisted on the run record, so it also covers a restart:
// the in-process registry does not). Empty wantTip skips the comparison. The
// resumed instance starts with wantTip as its recorded tip, so a later move is
// caught by CheckIntegrity.
func ResumeAt(repoDir, branch, wantTip string, wantAnchor ...runcapture.Anchor) (*Worktree, error) {
	branch = strings.TrimSpace(branch)
	if !isGitRepo(repoDir) || branch == "" {
		return nil, errors.New("resume worktree requires a repository and branch")
	}
	if _, err := git(repoDir, "check-ref-format", "--branch", branch); err != nil {
		return nil, fmt.Errorf("invalid worktree branch: %w", err)
	}
	cur, err := git(repoDir, "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		return nil, fmt.Errorf("worktree branch no longer exists: %w", err)
	}
	if wantTip != "" && strings.TrimSpace(cur) != strings.TrimSpace(wantTip) {
		return nil, fmt.Errorf("%w: branch %s is at %s, not at the commit Commandem recorded (%s); refusing to resume it", ErrRefsMoved, branch, strings.TrimSpace(cur)[:12], strings.TrimSpace(wantTip)[:min(12, len(strings.TrimSpace(wantTip)))])
	}
	base, err := git(repoDir, "merge-base", "HEAD", branch)
	if err != nil {
		return nil, fmt.Errorf("worktree branch has no merge base: %w", err)
	}
	dir, err := newRunDirectory()
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", dir, branch); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add existing branch: %w", err)
	}
	w, err := finishCreate(repoDir, dir, branch, strings.TrimSpace(base))
	if err == nil && len(wantAnchor) > 0 && wantAnchor[0].CommonDir != "" {
		// The anchor recorded on the run record must still name this repository.
		if w.anchor != wantAnchor[0] {
			_ = w.Remove()
			return nil, fmt.Errorf("%w: the repository is not the one recorded for this run (path, device or inode differs); refusing to resume", ErrTampered)
		}
	}
	if err == nil {
		w.created = time.Time{} // a resumed run: earlier captures are legitimately older
	}
	if err == nil && wantTip != "" {
		w.tip = strings.TrimSpace(wantTip)
	}
	return w, err
}

// Commit captures everything the run changed onto its branch, so the branch is
// a self-contained, reviewable unit. Returns false (no error) if the run
// changed nothing on top of what the branch already held.
//
// The capture boundary (docs/architecture/17): the tree is read by a CONFINED
// process (deny-default seatbelt, write only its own scratch dir, no network)
// that never uses the agent's gitdir, and the result is imported into the
// owner's repository as checked data by a step that never opens the tree.
// Whatever a nested repository's filter or fsmonitor executes executes inside
// that profile. Commandem creates the capture commit itself and moves the run
// branch with update-ref --no-deref compare-and-swap. Nested repositories are
// skipped (SkippedPaths), not failures. Where no kernel sandbox exists the
// capture is refused (runcapture.ErrCannotConfine) unless the owner set
// COMMANDEM_UNCONFINED_CAPTURE=1 (never honoured inside an unattended run).
func (w *Worktree) Commit(message string) (changed bool, err error) {
	if !sandboxAvailable() {
		if os.Getenv("COMMANDEM_UNCONFINED_CAPTURE") == "1" && os.Getenv("COMMANDEM_AGENT_RUN") == "" {
			fmt.Fprintf(os.Stderr, "commandem: WARNING capturing %s UNCONFINED (COMMANDEM_UNCONFINED_CAPTURE=1, no kernel sandbox here): the tree is untrusted and git runs as you\n", w.Dir)
			return w.commitUnconfined(message)
		}
		return false, fmt.Errorf("%w (set COMMANDEM_UNCONFINED_CAPTURE=1 to capture as yourself, knowing the tree is untrusted)", runcapture.ErrCannotConfine)
	}
	if !w.pin.recorded {
		return false, errors.New("capture: the worktree has no recorded repository anchor")
	}
	res, err := runcapture.Capture(context.Background(), runcapture.Input{ // bounded inside by Timeout and StepTimeout
		TreeDir: w.Dir, Base: w.base, Branch: w.Branch, Primary: w.anchor, Message: message, KeepHistory: true, RunStart: w.created, IndexPath: filepath.Join(w.pin.gitdir, "index"),
	})
	if err != nil {
		return false, err
	}
	w.skipped = res.Skipped
	w.caveats = res.Caveats
	w.tip = res.Tip
	tipMu.Lock()
	tips[w.Branch] = res.Tip
	tipMu.Unlock()
	return res.Changed, nil
}

// sandboxAvailable is a seam so tests can stand in for a platform with no sandbox.
var sandboxAvailable = sandbox.Available

// CaptureAdmission refuses, before an agent spends tokens, a run whose capture
// could not be confined here: no sandbox-exec and no owner opt-in. It is the
// same condition Commit enforces after the work.
func CaptureAdmission() error {
	if sandboxAvailable() {
		return nil
	}
	if os.Getenv("COMMANDEM_UNCONFINED_CAPTURE") == "1" && os.Getenv("COMMANDEM_AGENT_RUN") == "" {
		return nil
	}
	return fmt.Errorf("%w (set COMMANDEM_UNCONFINED_CAPTURE=1 to capture as yourself, knowing the tree is untrusted)", runcapture.ErrCannotConfine)
}

// CreateForRun is Create preceded by CaptureAdmission, for an agent run whose
// result will be captured.
func CreateForRun(repoDir, label, uniq string) (*Worktree, error) {
	if err := CaptureAdmission(); err != nil {
		return nil, err
	}
	return Create(repoDir, label, uniq)
}

// RecordedAnchor is the repository anchor of a run branch's worktree, for the
// run record.
func RecordedAnchor(branch string) (runcapture.Anchor, bool) {
	tipMu.Lock()
	defer tipMu.Unlock()
	a, ok := anchors[branch]
	return a, ok
}

// SkippedPaths lists what the last capture deliberately did not capture
// (nested repositories), for Debrief.
func (w *Worktree) SkippedPaths() []runcapture.Skipped { return w.skipped }

// ReviewCaveats are paths the last capture flagged for review: marked
// assume-unchanged or skip-worktree by the run, not by the owner's index.
func (w *Worktree) ReviewCaveats() []string { return w.caveats }

// NotCapturedPaths are the nested repositories the last capture left in the
// worktree (paths relative to its root).
func (w *Worktree) NotCapturedPaths() []string {
	var out []string
	for _, s := range w.skipped {
		out = append(out, s.Path)
	}
	return out
}

// commitUnconfined is the pre-boundary capture, kept ONLY for the explicit
// owner opt-in on a platform with no sandbox.
func (w *Worktree) commitUnconfined(message string) (changed bool, err error) {
	if err := w.CheckIntegrity(); err != nil {
		return false, err
	}
	defer func() {
		if err == nil {
			w.recordTip()
		}
	}()
	if _, err := w.pgit("add", "-A"); err != nil {
		return false, err
	}
	if _, e := w.pgit("diff", "--cached", "--quiet", "--no-ext-diff"); e == nil {
		return false, nil
	}
	tree, err := w.pgit("write-tree")
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	old, err := w.pgit("rev-parse", "--verify", "refs/heads/"+w.Branch)
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	old = strings.TrimSpace(old)
	newSHA, err := w.pgit("-c", "user.name=commandem", "-c", "user.email=commandem@localhost",
		"commit-tree", strings.TrimSpace(tree), "-p", old, "-m", message)
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	if _, err := w.pgit("update-ref", "--no-deref", "-m", "commandem capture", "refs/heads/"+w.Branch, strings.TrimSpace(newSHA), old); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	w.recordTip()
	return true, w.CheckIntegrity()
}

// branchTip is the branch value for HasCommits, Diff and Stat: the captured tip
// when there is one, else read by the trusted side from the owner's repository.
func (w *Worktree) branchTip() (string, error) {
	if w.tip != "" {
		return w.tip, nil
	}
	return runcapture.RefValue(context.Background(), w.anchor, w.Branch)
}

// HasCommits reports whether the branch has moved past its base -- work the
// agent committed ITSELF or a capture commit.
func (w *Worktree) HasCommits() (bool, error) {
	tip, err := w.branchTip()
	if err != nil {
		return false, err
	}
	return tip != w.base, nil
}

// Diff returns the unified diff of the branch vs its base (what the run did),
// read from the owner's repository by object id.
func (w *Worktree) Diff() (string, error) {
	tip, err := w.branchTip()
	if err != nil {
		return "", err
	}
	return runcapture.Diff(context.Background(), w.anchor, w.base, tip)
}

// Stat returns a short diffstat summary (files changed, +ins, -dels), trimmed.
func (w *Worktree) Stat() (string, error) {
	tip, err := w.branchTip()
	if err != nil {
		return "", err
	}
	return runcapture.Stat(context.Background(), w.anchor, w.base, tip)
}

// ErrTampered means the worktree's git plumbing changed after creation. An
// agent granted its own gitdir can repoint commondir or the .git file at a
// directory it controls; any later git would then run its config and hooks.
var ErrTampered = safegit.ErrTampered

// finishCreate records the pins and refuses a worktree whose plumbing could not
// be recorded: an unpinned worktree would verify trivially, which is fail-open.
func finishCreate(repo, dir, branch, base string) (*Worktree, error) {
	w := newWorktree(repo, dir, branch, base)
	w.created = time.Now()
	if w.pin.recorded {
		if a, aerr := runcapture.AnchorOf(w.pin.common); aerr == nil {
			w.anchor = a
			tipMu.Lock()
			anchors[branch] = a
			tipMu.Unlock()
		}
		safegit.Register(dir, w)
	}
	if !w.pin.recorded {
		_, _ = git(repo, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("worktree %s: could not record its git plumbing; refusing an unverifiable worktree", dir)
	}
	return w, nil
}

func newWorktree(repo, dir, branch, base string) *Worktree {
	w := &Worktree{Repo: repo, Dir: dir, Branch: branch, base: base}
	w.pin = recordPins(dir)
	w.refs = w.snapshotRefs()
	return w
}

func recordPins(dir string) pins {
	var p pins
	b, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return p
	}
	p.gitFile = string(b)
	gd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p.gitFile), "gitdir:"))
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(dir, gd)
	}
	gd = filepath.Clean(gd)
	cd, err := os.ReadFile(filepath.Join(gd, "commondir"))
	if err != nil {
		return p
	}
	p.gitdir, p.commondir = gd, string(cd)
	c := strings.TrimSpace(p.commondir)
	if !filepath.IsAbs(c) {
		c = filepath.Join(gd, c)
	}
	p.common = filepath.Clean(c)
	if hb, herr := os.ReadFile(filepath.Join(gd, "HEAD")); herr == nil {
		p.head = string(hb)
	}
	p.files = hashPinnedFiles(gd)
	p.recorded = true
	return p
}

// ToolOwned declares this a scratch checkout the tool itself moves HEAD in.
func (w *Worktree) ToolOwned() *Worktree { w.toolOwned = true; return w }

// Verify checks that the .git pointer file and <gitdir>/commondir are byte-equal
// to what creation recorded. A worktree built without pins (never from Create,
// CreateAt or Resume) verifies trivially.
func (w *Worktree) Verify() error {
	if err := w.verifyPlumbing(); err != nil {
		return err
	}
	if w.toolOwned {
		return nil
	}
	return w.checkNested()
}

// verifyPlumbing is Verify without the nested-repository scan. The capture
// never trusts or uses the agent's gitdir, so nested content is skipped there,
// not a failure; mid-run reads through safegit still call the full Verify.
func (w *Worktree) verifyPlumbing() error {
	if !w.pin.recorded {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(w.Dir, ".git"))
	if err != nil || string(b) != w.pin.gitFile {
		return fmt.Errorf("%w: the .git pointer file was modified", ErrTampered)
	}
	cd, err := os.ReadFile(filepath.Join(w.pin.gitdir, "commondir"))
	if err != nil || string(cd) != w.pin.commondir {
		return fmt.Errorf("%w: commondir was modified", ErrTampered)
	}
	if w.toolOwned {
		return w.verifyConfigWorktree()
	}
	if hb, err := os.ReadFile(filepath.Join(w.pin.gitdir, "HEAD")); err != nil || (w.pin.head != "" && string(hb) != w.pin.head) {
		return fmt.Errorf("%w: HEAD was repointed (a capture commit would land on another branch)", ErrTampered)
	}
	if out, err := w.pgit("symbolic-ref", "-q", "refs/heads/"+w.Branch); err == nil && strings.TrimSpace(out) != "" {
		return fmt.Errorf("%w: the run branch became a symbolic ref (a commit would land on %s)", ErrTampered, strings.TrimSpace(out))
	}
	return w.verifyConfigWorktree()
}

// pinnedGitdirFiles are the files inside the (agent-writable) gitdir that can
// carry config or attributes. Pinned by CONTENT: existence alone let an edit of
// a file that pre-existed through.
var pinnedGitdirFiles = []string{"config", "config.worktree", "info/attributes"}

func hashPinnedFiles(gitdir string) map[string]string {
	m := map[string]string{}
	for _, f := range pinnedGitdirFiles {
		b, err := os.ReadFile(filepath.Join(gitdir, filepath.FromSlash(f)))
		if err != nil {
			m[f] = "-"
			continue
		}
		sum := sha256.Sum256(b)
		m[f] = hex.EncodeToString(sum[:])
	}
	return m
}

func (w *Worktree) verifyConfigWorktree() error {
	now := hashPinnedFiles(w.pin.gitdir)
	for f, was := range w.pin.files {
		if now[f] != was {
			return fmt.Errorf("%w: %s changed during the run", ErrTampered, f)
		}
	}
	return nil
}

// checkNested refuses a tree that holds a repository other than its own, a
// gitlink the base did not have, or a .gitmodules change. Such a tree makes git
// read configuration (filter, textconv and merge drivers, fsmonitor) from a
// file the run wrote; refusing it before any git call is cheaper than trying to
// neutralise every key.
func (w *Worktree) checkNested() error { return w.scanNested() } // never cached: a repo planted after a clean scan would run

func (w *Worktree) scanNested() error {
	own := filepath.Join(w.Dir, ".git")
	var bad error
	werr := filepath.WalkDir(w.Dir, func(path string, d fs.DirEntry, err error) error {
		if bad != nil {
			return filepath.SkipAll
		}
		if err != nil {
			// Fail CLOSED: a directory the scan cannot read could hold anything.
			bad = fmt.Errorf("%w: cannot scan %s for nested repositories: %v", ErrTampered, strings.TrimPrefix(path, w.Dir+string(filepath.Separator)), err)
			return filepath.SkipAll
		}
		// EqualFold: APFS and NTFS open .GIT as .git.
		if strings.EqualFold(d.Name(), ".git") && path != own {
			bad = fmt.Errorf("%w: a nested git repository was created at %s", ErrTampered, strings.TrimPrefix(path, w.Dir+string(filepath.Separator)))
			return filepath.SkipDir
		}
		return nil
	})
	if bad != nil {
		return bad
	}
	if werr != nil {
		return fmt.Errorf("%w: cannot scan the tree for nested repositories: %v", ErrTampered, werr)
	}
	index, err := w.pgit("ls-files", "-s")
	if err != nil {
		return fmt.Errorf("%w: cannot read the index to check gitlinks: %v", ErrTampered, err)
	}
	baseLinks := map[string]bool{}
	if w.base != "" {
		if out, e := w.pgit("ls-tree", "-r", "--full-tree", w.base); e == nil {
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "160000 ") {
					baseLinks[l[strings.Index(l, "\t")+1:]] = true
				}
			}
		}
	}
	for _, l := range strings.Split(index, "\n") {
		if strings.HasPrefix(l, "160000 ") {
			path := l[strings.Index(l, "\t")+1:]
			if !baseLinks[path] {
				return fmt.Errorf("%w: a gitlink at %s that the base did not have", ErrTampered, path)
			}
			// Even a gitlink the base has must not carry a repository the run made.
			if _, serr := os.Lstat(filepath.Join(w.Dir, filepath.FromSlash(path), ".git")); serr == nil {
				return fmt.Errorf("%w: gitlink %s holds a .git the run created", ErrTampered, path)
			}
		}
	}
	if _, serr := os.Stat(filepath.Join(w.Dir, ".gitmodules")); serr == nil {
		cur, e1 := w.pgit("hash-object", "--no-filters", ".gitmodules")
		baseBlob, e2 := w.pgit("rev-parse", "--verify", "-q", w.base+":.gitmodules")
		if e1 != nil || e2 != nil || strings.TrimSpace(cur) != strings.TrimSpace(baseBlob) {
			return fmt.Errorf("%w: .gitmodules differs from the base", ErrTampered)
		}
	}
	return nil
}

// pgit runs git in the worktree with the verified git dirs pinned and the two
// config-driven code-execution paths (fsmonitor, hooks) switched off.
func (w *Worktree) pgit(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", w.Dir}, args...)...)
	cmd.Env = append(append(safegit.CleanEnv(), safegit.OverrideEnv(false)...), w.PinEnv()...)
	if roots := w.ConfineRoots(); roots != nil {
		if err := safegit.Confine(cmd, roots); err != nil {
			return "", err
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// PinEnv is the recorded GIT_DIR/GIT_COMMON_DIR/GIT_WORK_TREE (safegit.Pinned).
func (w *Worktree) PinEnv() []string {
	if !w.pin.recorded {
		return nil
	}
	return []string{"GIT_DIR=" + w.pin.gitdir, "GIT_COMMON_DIR=" + w.pin.common, "GIT_WORK_TREE=" + w.Dir}
}

// RecordedGitDirs returns the gitdir, common dir and branch recorded at
// creation for dir, so a sandbox grant is derived from what Commandem
// recorded, never re-read from files the run can rewrite.
func RecordedGitDirs(dir string) (gitdir, common, branch string, ok bool) {
	p, _ := safegit.Lookup(dir).(*Worktree)
	if p == nil || !p.pin.recorded {
		return "", "", "", false
	}
	return p.pin.gitdir, p.pin.common, p.Branch, true
}

// Remove deletes the worktree DIR but keeps the branch (for later review/merge).
func (w *Worktree) Remove() error {
	safegit.Unregister(w.Dir)
	_, err := git(w.Repo, "worktree", "remove", "--force", w.Dir)
	return err
}

// Discard removes the worktree dir AND deletes the branch (a throwaway run).
func (w *Worktree) Discard() error {
	_ = w.Remove()
	_, err := git(w.Repo, "branch", "-D", w.Branch)
	return err
}

func isGitRepo(dir string) bool {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// git runs `git -C dir <args...>` and returns stdout (stderr folded into errs).
// It runs with the inherited GIT_* repo-pointing vars stripped (see
// cleanGitEnv): otherwise, when commandem runs inside a git hook (e.g.
// pre-commit sets GIT_DIR / GIT_INDEX_FILE), those env vars override `-C dir`
// and the command targets the wrong repo ("index file open failed").
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = cleanGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// cleanGitEnv is the process environment with the repo-pointing GIT_* vars
// removed, so each git command targets the repo named by `-C dir` rather than
// an inherited one. Other GIT_* vars (e.g. GIT_AUTHOR_NAME) are kept.
func cleanGitEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, e := range env {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="),
			strings.HasPrefix(e, "GIT_INDEX_FILE="),
			strings.HasPrefix(e, "GIT_WORK_TREE="),
			strings.HasPrefix(e, "GIT_COMMON_DIR="),
			strings.HasPrefix(e, "GIT_OBJECT_DIRECTORY="):
			continue
		}
		out = append(out, e)
	}
	return out
}

// randSuffix is 4 hex chars of crypto randomness for branch uniqueness;
// falls back to a fixed token if the RNG fails (Create then relies on the
// timestamp uniq, the prior behavior).
func randSuffix() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		return "x"
	}
	return hex.EncodeToString(b)
}

// sanitize reduces a label to a safe branch-name fragment.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	out := b.String()
	if out == "" {
		out = "run"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// ErrRefsMoved is kept for callers that test for it: it now only signals an
// anomaly of the run's OWN branch (missing, symbolic or not at the commit
// Commandem recorded). Other refs moving is advisory and never an error.
var ErrRefsMoved = runcapture.ErrRefMoved

// RefChange is one ref that differs between worktree creation and now.
type RefChange struct {
	Name string `json:"name"`
	Old  string `json:"old,omitempty"` // empty: created during the run
	New  string `json:"new,omitempty"` // empty: deleted during the run
}

func (w *Worktree) snapshotRefs() map[string]string {
	out, err := w.pgit("for-each-ref", "--format=%(refname) %(objectname)")
	if err != nil {
		return nil
	}
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		name, sha, ok := strings.Cut(l, " ")
		if !ok || w.ownRef(name) {
			continue
		}
		m[name] = sha
	}
	return m
}

// ownRef: the run's own branch, and the throwaway run branches of sibling runs
// (a fan-out in one repo moves those legitimately; op integration pins their
// tips from recorded results instead).
func (w *Worktree) ownRef(name string) bool {
	return name == "refs/heads/"+w.Branch || strings.HasPrefix(name, "refs/heads/polaris/") ||
		strings.HasPrefix(name, "refs/remotes/") // git fetch moves these legitimately
}

// CheckRefs does two different things.
//
// ADVISORY: it records every ref outside the run's own namespace that differs
// from the creation snapshot (name, old, new) in RefChanges so Debrief can
// show them. It never deletes, restores or fails the run because of them: the
// owner or another lane creating a branch or tag, committing on main or
// resetting a branch during a long run is normal, and Commandem must never
// touch an owner ref. The protection against a run moving main is the kernel
// grant limited to the run's own ref directory (agentproxy.go); for an engine
// with no such sandbox this record is all there is.
//
// CLOSED: the run's own branch is the one thing Commandem created and
// recorded, so it fails the run when it is missing, symbolic, or (after the
// capture) not at the commit Commandem recorded.
func (w *Worktree) CheckRefs() error {
	own := "refs/heads/" + w.Branch
	tip, err := w.pgit("rev-parse", "--verify", own+"^{commit}")
	if err != nil {
		return fmt.Errorf("%w: the run's own branch %s is missing or unreadable", ErrRefsMoved, w.Branch)
	}
	if out, e := w.pgit("symbolic-ref", "-q", own); e == nil && strings.TrimSpace(out) != "" {
		return fmt.Errorf("%w: the run branch became a symbolic ref (to %s)", ErrTampered, strings.TrimSpace(out))
	}
	recorded, have := w.tip, w.tip != ""
	if have && strings.TrimSpace(tip) != recorded {
		return fmt.Errorf("%w: the run branch is at %s, not at the commit Commandem recorded (%s)", ErrRefsMoved, strings.TrimSpace(tip)[:12], recorded[:12])
	}
	if w.refs == nil {
		return nil
	}
	now := w.snapshotRefs()
	if now == nil {
		return nil
	}
	var changes []RefChange
	for name, was := range w.refs {
		if cur, ok := now[name]; !ok {
			changes = append(changes, RefChange{Name: name, Old: was})
		} else if cur != was {
			changes = append(changes, RefChange{Name: name, Old: was, New: cur})
		}
	}
	for name, cur := range now {
		if _, ok := w.refs[name]; !ok {
			changes = append(changes, RefChange{Name: name, New: cur})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })
	w.changes = changes
	return nil
}

// RefChanges returns what CheckRefs last recorded (advisory, never an error).
func (w *Worktree) RefChanges() []RefChange { return w.changes }

// CheckIntegrity runs Verify and CheckRefs and remembers the first failure.
// Callers run it BEFORE they record a run as finished, so a tampered or
// ref-moving run is recorded FAILED with this plain reason instead of done;
// Commit calls it too and keeps refusing afterwards.
func (w *Worktree) CheckIntegrity() error {
	if w.integrity != nil {
		return w.integrity
	}
	if err := w.verifyPlumbing(); err != nil {
		w.integrity = err
		return err
	}
	if err := w.CheckRefs(); err != nil {
		w.integrity = err
		return err
	}
	return nil
}

// IsIntegrityError reports whether err came from CheckIntegrity/Commit.
func IsIntegrityError(err error) bool {
	return errors.Is(err, ErrTampered) || errors.Is(err, ErrRefsMoved)
}

var (
	tipMu sync.Mutex
	tips  = map[string]string{}
	// anchors maps a run branch to its repository anchor (see RecordedAnchor).
	anchors = map[string]runcapture.Anchor{}
)

// RecordedTip returns the commit Commandem recorded for a run branch when it
// finished capturing the run, or false. Operation integration reads this, never
// the ref (a run or a sibling could have repointed it).
func RecordedTip(branch string) (string, bool) {
	tipMu.Lock()
	defer tipMu.Unlock()
	sha, ok := tips[branch]
	return sha, ok
}

// recordTip stores what the verified run branch points at, read through the
// pinned git right after the integrity checks passed.
func (w *Worktree) recordTip() {
	out, err := w.pgit("rev-parse", "--verify", "refs/heads/"+w.Branch+"^{commit}")
	if err != nil {
		return
	}
	w.tip = strings.TrimSpace(out) // this instance's capture result (a Resume starts a new instance)
	tipMu.Lock()
	tips[w.Branch] = w.tip
	tipMu.Unlock()
}

// MarkConfined records that the run in dir executes under a kernel sandbox
// (codex workspace-write, autopilot --sandbox, a confined ACP engine). From
// then on EVERY git command on that tree (the capture commit and the
// between-turn status, diff and checkout calls) runs inside a seatbelt profile
// with the run's writable roots and loopback-only network, so a filter,
// textconv or merge driver that does execute is confined exactly like the
// agent was. On a platform with no seatbelt wrapper the commands run with the
// remaining hardening only (refusing would disable codex runs on Linux).
func MarkConfined(dir string) {
	w, _ := safegit.Lookup(dir).(*Worktree)
	if w == nil {
		return
	}
	first := !w.confined
	w.confined = true
	if first && !confineSupported() {
		fmt.Fprintf(confineNotice, "commandem: this run is sandboxed but its capture is NOT confined on this platform (no seatbelt wrapper): the post-run git commands on %s run as you with the git hardening only.\n", dir)
	}
}

// confineSupported and confineNotice are variables so the statement can be
// tested where the platform does have a seatbelt.
var (
	confineSupported           = func() bool { return runtime.GOOS == "darwin" }
	confineNotice    io.Writer = os.Stderr
)

// ConfineRoots is the writable set for a confined git command: the worktree,
// its gitdir, the shared object store and the run branch's own ref and reflog
// directories. Nil when the run was not sandboxed.
func (w *Worktree) ConfineRoots() []string {
	if !w.confined || !w.pin.recorded {
		return nil
	}
	refDir := filepath.Dir(filepath.FromSlash(w.Branch))
	return []string{
		w.Dir, w.pin.gitdir,
		filepath.Join(w.pin.common, "objects"),
		filepath.Join(w.pin.common, "refs", "heads", refDir),
		filepath.Join(w.pin.common, "logs", "refs", "heads", refDir),
	}
}

// IsConfined reports whether MarkConfined was called for the run tree at dir.
func IsConfined(dir string) bool {
	w, _ := safegit.Lookup(dir).(*Worktree)
	return w != nil && w.confined
}
