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
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/safegit"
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

	// integrity is the first integrity failure CheckIntegrity saw. It is sticky:
	// a later Commit must keep refusing even after CheckRefs restored the refs.
	integrity error
}

type pins struct {
	gitFile   string // exact content of <Dir>/.git
	gitdir    string // absolute per-worktree git dir
	common    string // absolute shared git dir
	commondir string // exact content of <gitdir>/commondir
	head      string // exact content of <gitdir>/HEAD (symbolic ref to Branch)
	hadWTCfg  bool   // <gitdir>/config.worktree existed at creation
	recorded  bool
}

// Base is the immutable commit from which this isolated branch was created.
func (w *Worktree) Base() string { return w.base }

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
	dir, err := os.MkdirTemp("", "polaris-wt-")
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
	dir, err := os.MkdirTemp("", "polaris-wt-")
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
func Resume(repoDir, branch string) (*Worktree, error) {
	branch = strings.TrimSpace(branch)
	if !isGitRepo(repoDir) || branch == "" {
		return nil, errors.New("resume worktree requires a repository and branch")
	}
	if _, err := git(repoDir, "check-ref-format", "--branch", branch); err != nil {
		return nil, fmt.Errorf("invalid worktree branch: %w", err)
	}
	if _, err := git(repoDir, "rev-parse", "--verify", "refs/heads/"+branch); err != nil {
		return nil, fmt.Errorf("worktree branch no longer exists: %w", err)
	}
	base, err := git(repoDir, "merge-base", "HEAD", branch)
	if err != nil {
		return nil, fmt.Errorf("worktree branch has no merge base: %w", err)
	}
	dir, err := os.MkdirTemp("", "polaris-wt-")
	if err != nil {
		return nil, err
	}
	if _, err := git(repoDir, "worktree", "add", dir, branch); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("git worktree add existing branch: %w", err)
	}
	return finishCreate(repoDir, dir, branch, strings.TrimSpace(base))
}

// Commit stages everything the agent changed and commits it on the branch, so
// the branch is a self-contained, reviewable unit. Returns false (no error) if
// the agent changed nothing. Uses an explicit commandem identity so it works even
// in a repo with no configured user.
//
// This runs OUTSIDE the agent's sandbox on a tree the agent wrote, so it is
// hardened: the git plumbing is verified against what was recorded at creation
// (Verify), git is pinned to those dirs, and hooks and the fsmonitor are off.
// Disabling hooks is deliberate and correct here: this is the tool's own capture
// commit of agent output, not a developer commit, and a hook (or a pre-commit
// config the agent edited) would execute agent-chosen code as the owner.
func (w *Worktree) Commit(message string) (changed bool, err error) {
	if err := w.CheckIntegrity(); err != nil {
		return false, err
	}
	defer func() {
		if err == nil {
			w.recordTip() // the verified capture result, not a ref re-read later
		}
	}()
	if _, err := w.pgit("add", "-A"); err != nil {
		return false, err
	}
	// `diff --cached --quiet` exits non-zero (err != nil) when something is
	// staged; exits 0 (err == nil) when the index matches HEAD == no change.
	if _, e := w.pgit("diff", "--cached", "--quiet", "--no-ext-diff"); e == nil {
		return false, nil
	}
	// Plumbing, not `git commit`: porcelain follows HEAD -> branch -> any symref
	// the run planted in its own ref file and would advance THAT ref. commit-tree
	// writes only an object, and update-ref --no-deref moves exactly the run's
	// branch, compare-and-swap against the value we just verified.
	tree, err := w.pgit("write-tree")
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	old, err := w.pgit("rev-parse", "--verify", "refs/heads/"+w.Branch)
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	old = strings.TrimSpace(old)
	newSHA, err := w.pgit("-c", "user.name=polaris", "-c", "user.email=polaris@localhost",
		"commit-tree", strings.TrimSpace(tree), "-p", old, "-m", message)
	if err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	newSHA = strings.TrimSpace(newSHA)
	if _, err := w.pgit("update-ref", "--no-deref", "-m", "commandem capture", "refs/heads/"+w.Branch, newSHA, old); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	// Nothing may have moved except the run's own branch; re-check after the
	// commit as well as before it.
	if err := w.CheckIntegrity(); err != nil {
		return false, err
	}
	return true, nil
}

// HasCommits reports whether the branch has moved past its base -- work the
// agent committed ITSELF, which Commit's clean-index check cannot see (a clean
// index after `add -A` means "nothing uncommitted", not "nothing done").
func (w *Worktree) HasCommits() (bool, error) {
	if err := w.Verify(); err != nil {
		return false, err
	}
	head, err := w.pgit("rev-parse", "HEAD")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(head) != w.base, nil
}

// Diff returns the unified diff of the branch vs its base (what the agent did).
func (w *Worktree) Diff() (string, error) {
	if err := w.Verify(); err != nil {
		return "", err
	}
	return w.pgit("diff", "--no-ext-diff", "--no-textconv", w.base, "HEAD")
}

// Stat returns a short diffstat summary (files changed, +ins, -dels), trimmed.
func (w *Worktree) Stat() (string, error) {
	if err := w.Verify(); err != nil {
		return "", err
	}
	out, err := w.pgit("diff", "--no-ext-diff", "--no-textconv", "--shortstat", w.base, "HEAD")
	return strings.TrimSpace(out), err
}

// ErrTampered means the worktree's git plumbing changed after creation. An
// agent granted its own gitdir can repoint commondir or the .git file at a
// directory it controls; any later git would then run its config and hooks.
var ErrTampered = safegit.ErrTampered

// finishCreate records the pins and refuses a worktree whose plumbing could not
// be recorded: an unpinned worktree would verify trivially, which is fail-open.
func finishCreate(repo, dir, branch, base string) (*Worktree, error) {
	w := newWorktree(repo, dir, branch, base)
	if w.pin.recorded {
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
	_, werr := os.Stat(filepath.Join(gd, "config.worktree"))
	p.hadWTCfg = werr == nil
	p.recorded = true
	return p
}

// ToolOwned declares this a scratch checkout the tool itself moves HEAD in.
func (w *Worktree) ToolOwned() *Worktree { w.toolOwned = true; return w }

// Verify checks that the .git pointer file and <gitdir>/commondir are byte-equal
// to what creation recorded. A worktree built without pins (never from Create,
// CreateAt or Resume) verifies trivially.
func (w *Worktree) Verify() error {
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

func (w *Worktree) verifyConfigWorktree() error {
	if _, err := os.Stat(filepath.Join(w.pin.gitdir, "config.worktree")); (err == nil) != w.pin.hadWTCfg {
		return fmt.Errorf("%w: config.worktree appeared", ErrTampered)
	}
	return nil
}

// pgit runs git in the worktree with the verified git dirs pinned and the two
// config-driven code-execution paths (fsmonitor, hooks) switched off.
func (w *Worktree) pgit(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", w.Dir}, args...)...)
	cmd.Env = append(append(safegit.CleanEnv(), safegit.OverrideEnv(false)...), w.PinEnv()...)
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

// ErrRefsMoved means the run repointed a ref other than its own branch.
var ErrRefsMoved = errors.New("run moved a ref outside its own branch")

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

// CheckRefs compares every ref outside the run's own namespace (heads, tags,
// replace, stash, notes) with the creation snapshot, by exact value.
//   - A ref the run pointed at its own commits (HEAD or an ancestor) is restored
//     with compare-and-swap and reported: that is the attack, and the restore
//     cannot clobber anything else.
//   - A ref that moved to a commit another existing ref already contains is a
//     lane landing and is left alone.
//   - Anything else (moved elsewhere, deleted, newly created) FAILS the run
//     needing review and is NOT restored: the owner committing on main during a
//     long run looks identical, and an owner's work must never be overwritten.
func (w *Worktree) CheckRefs() error {
	if w.refs == nil {
		return nil
	}
	now := w.snapshotRefs()
	if now == nil {
		return nil
	}
	head, err := w.pgit("rev-parse", "HEAD")
	if err != nil {
		return nil
	}
	head = strings.TrimSpace(head)
	names := map[string]bool{}
	for n := range w.refs {
		names[n] = true
	}
	for n := range now {
		names[n] = true
	}
	var report []string
	for name := range names {
		was, hadBefore := w.refs[name]
		cur, hasNow := now[name]
		if hadBefore && hasNow && cur == was {
			continue
		}
		short := func(x string) string { return x[:min(len(x), 12)] }
		switch {
		case hasNow && w.intoRunHistory(cur, head):
			if !hadBefore {
				if _, e := w.pgit("update-ref", "-d", name, cur); e == nil {
					report = append(report, name+" (created by the run; removed)")
				} else {
					report = append(report, name+" (created by the run; REMOVAL FAILED)")
				}
			} else if _, e := w.pgit("update-ref", name, was, cur); e == nil {
				report = append(report, name+" (restored to "+short(was)+")")
			} else {
				report = append(report, name+" (restore FAILED; repoint it by hand to "+was+")")
			}
		case hasNow && hadBefore && w.containedElsewhere(name, cur, now):
			// a lane landing: another ref already contains the new commit
		case hasNow && !hadBefore:
			report = append(report, name+" (new ref, needs review, left in place)")
		case !hasNow:
			report = append(report, name+" (deleted, needs review; it was "+short(was)+")")
		default:
			report = append(report, name+" (moved "+short(was)+" -> "+short(cur)+", needs review, left in place)")
		}
	}
	if len(report) > 0 {
		sort.Strings(report)
		return fmt.Errorf("%w: %s", ErrRefsMoved, strings.Join(report, ", "))
	}
	return nil
}

func (w *Worktree) intoRunHistory(cur, head string) bool {
	if cur == head {
		return true
	}
	_, err := w.pgit("merge-base", "--is-ancestor", cur, head)
	return err == nil
}

// containedElsewhere reports whether some OTHER ref already contains commit.
func (w *Worktree) containedElsewhere(self, commit string, now map[string]string) bool {
	out, err := w.pgit("for-each-ref", "--contains", commit, "--format=%(refname)")
	if err != nil {
		return false
	}
	for _, r := range strings.Split(strings.TrimSpace(out), "\n") {
		if r != "" && r != self && r != "refs/heads/"+w.Branch {
			return true
		}
	}
	return false
}

// CheckIntegrity runs Verify and CheckRefs and remembers the first failure.
// Callers run it BEFORE they record a run as finished, so a tampered or
// ref-moving run is recorded FAILED with this plain reason instead of done;
// Commit calls it too and keeps refusing afterwards.
func (w *Worktree) CheckIntegrity() error {
	if w.integrity != nil {
		return w.integrity
	}
	if err := w.Verify(); err != nil {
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
	tipMu.Lock()
	tips[w.Branch] = strings.TrimSpace(out)
	tipMu.Unlock()
}
