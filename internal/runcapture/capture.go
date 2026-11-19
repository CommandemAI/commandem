// Package runcapture is the run capture boundary (docs/architecture/17): a
// run's files are captured by a CONFINED step that can write only its own
// scratch directory (no network, no mach services) and are imported into the
// owner's repository as checked DATA by a trusted step that never opens the
// run's directory.
//
// Every confined Git phase denies child creation and permits exec only into
// its canonical trusted Git binary. This admits sandbox-exec's initial handoff
// and same-PID re-exec into that same binary, not arbitrary helpers. A required
// clean filter or nested helper that needs another process refuses capture;
// there is no unconfined retry or unfiltered-data fallback. The trusted side runs git
// only in the anchored primary common dir, with an absolute git binary and
// hooks off, imports with index-pack --strict into a quarantine, validates the
// claimed tree, creates the capture commit ITSELF and moves the run branch with
// update-ref --no-deref compare-and-swap.
package runcapture

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/support"
)

var (
	// ErrCannotConfine: no kernel sandbox here. No git is started on the tree.
	ErrCannotConfine = errors.New("no kernel sandbox is available on this platform; refusing to capture a run tree unconfined")
	// ErrRefMoved: the run branch is symbolic, or moved since it was read.
	ErrRefMoved = errors.New("the run branch moved or is not a plain ref")
	// ErrInvalidCapture: the claimed data failed validation. Nothing was imported.
	ErrInvalidCapture = errors.New("the captured data failed validation")
	// ErrCaptureNeedsChildProcess names an evidenced child/executable request
	// under the no-children capture policy. Its refusals also wrap ErrInvalidCapture.
	ErrCaptureNeedsChildProcess = errors.New("capture requires a child process or another executable")
)

// Input describes one capture. Everything but TreeDir comes from the run record.
type Input struct {
	TreeDir string
	Base    string
	Branch  string
	Primary Anchor
	Message string
	// KeepHistory keeps agent commits made on the run branch when they are
	// linear from Base and new to every other ref; otherwise the capture is one
	// commit on Base and Result.History says why.
	KeepHistory  bool
	MaxPackBytes int64
	ScratchRoot  string
	// StepTimeout bounds EACH confined and trusted git step; Timeout bounds the
	// whole capture. Defaults 5 and 20 minutes.
	StepTimeout time.Duration
	Timeout     time.Duration
	// RunStart is when the run began. Agent history is kept only when every
	// commit was made at or after it: a commit older than the run existed before
	// it (the owner's dangling or detached commit). Zero skips the date check
	// (a resumed run; reachability still applies).
	RunStart time.Time
	// IndexPath is the run worktree's own index file (recorded at creation). The
	// capture seeds its scratch index from a COPY of it, as the owner's
	// `git add -A` would start from it; empty derives it from the worktree.
	IndexPath string
}

// Skipped is something deliberately not captured.
type Skipped struct{ Path, Reason string }

// HistoryVerdict says whether the agent's own commits were kept.
type HistoryVerdict struct {
	Kept    bool
	Commits int
	Reason  string
}

// Result is the outcome of one capture.
type Result struct {
	Changed bool
	Tip     string // the run branch after the capture (the capture commit when Changed)
	Tree    string // the claimed tree, validated
	Parent  string
	History HistoryVerdict
	Skipped []Skipped
	// Caveats are review notes, not failures: index entries the run marked
	// assume-unchanged or skip-worktree that the owner's own index did not have.
	// The captured tree may differ from the files on disk for those paths (your
	// own git skips them too); the capture does NOT force a re-hash.
	Caveats []string
}

// wrapCapture retains the broad-read/no-child layer for direct kernel controls.
// Production Capture uses its typed narrow scope, unless SetWrapForTest sets
// the explicit full replacement below. No function identity comparison is used.
var wrapCapture = func(name string, args []string, scratch string, deny []string) (string, []string, bool) {
	return sandbox.WrapCaptureNoChildrenDenying(name, args, scratch, deny...)
}

// WrapFunc is the shape of the confinement step.
type WrapFunc = func(name string, args []string, scratch string, deny []string) (string, []string, bool)

// Nil in production. Scoped captures snapshot this explicit test override once.
var captureWrapOverrideForTest WrapFunc

// SetWrapForTest replaces the confinement wrapper and returns the restore
// function. It exists so a test in another package can run the control arm of a
// confinement gate (the same hostile tree, unconfined) through the real caller;
// production code never calls it.
func SetWrapForTest(f WrapFunc) (restore func()) {
	old, oldOverride := wrapCapture, captureWrapOverrideForTest
	wrapCapture, captureWrapOverrideForTest = f, f
	return func() { wrapCapture, captureWrapOverrideForTest = old, oldOverride }
}

// testHookBeforeCAS lets a test move the branch between the read and the swap.
var testHookBeforeCAS func()

func (in *Input) defaults() {
	if in.StepTimeout <= 0 {
		in.StepTimeout = 5 * time.Minute
	}
	if in.Timeout <= 0 {
		in.Timeout = 20 * time.Minute
	}
	if in.MaxPackBytes <= 0 {
		in.MaxPackBytes = 256 << 20
	}
	if in.Message == "" {
		in.Message = "commandem capture"
	}
	if in.ScratchRoot == "" {
		in.ScratchRoot = support.Path("captures")
	}
}

func randID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Capture runs the whole boundary for one run tree.
func Capture(ctx context.Context, in Input) (Result, error) {
	in.defaults()
	ctx, cancelAll := context.WithTimeout(ctx, in.Timeout)
	defer cancelAll()
	if !sandbox.Available() {
		return Result{}, ErrCannotConfine
	}
	if err := in.Primary.Verify(); err != nil {
		return Result{}, err
	}
	tg, err := newTrusted(in.Primary)
	if err != nil {
		return Result{}, err
	}
	// Qualify once before any capture Git runs. Both trusted operations and
	// every confined phase use this same canonical native executable.
	tg.bin, err = captureExecutable(tg.bin, in)
	if err != nil {
		return Result{}, err
	}
	ref := "refs/heads/" + in.Branch
	if out, e := tg.run(ctx, nil, "symbolic-ref", "-q", ref); e == nil && strings.TrimSpace(out) != "" {
		return Result{}, fmt.Errorf("%w: %s is a symbolic ref (to %s)", ErrRefMoved, in.Branch, strings.TrimSpace(out))
	}
	expected, err := tg.line(ctx, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if err != nil {
		return Result{}, fmt.Errorf("%w: the run branch %s is missing: %v", ErrRefMoved, in.Branch, err)
	}

	id := randID()
	if err := os.MkdirAll(in.ScratchRoot, 0o700); err != nil {
		return Result{}, err
	}
	S, err := os.MkdirTemp(in.ScratchRoot, "c-"+id+"-")
	if err != nil {
		return Result{}, err
	}
	if rp, e := filepath.EvalSymlinks(S); e == nil {
		S = rp
	}
	defer os.RemoveAll(S)

	// O holds what the confined step hands back. It is a SIBLING of S that the
	// profile cannot write, and the trusted side opens its files itself and
	// passes them as the child's stdout: it never trusts a path inside S.
	O := S + ".out" // a sibling the profile can READ (the snapshot listing) but never write
	if err := os.Mkdir(O, 0o700); err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(O)
	cr, err := confinedCapture(ctx, tg, in, S, O)
	if err != nil {
		return Result{Skipped: cr.skipped}, err
	}
	claimed, packPath := cr.tree, cr.pack
	res := Result{Skipped: cr.skipped, Tree: claimed, Caveats: cr.caveats}

	// History: decided in the trusted side from object ids.
	parent, verdict := chooseParent(ctx, tg, in, expected, O)
	res.History, res.Parent = verdict, parent

	// Trusted import into a quarantine inside the primary's common dir.
	Q := filepath.Join(in.Primary.CommonDir, "commandem-quarantine", id)
	if err := os.MkdirAll(filepath.Join(Q, "pack"), 0o700); err != nil {
		return res, err
	}
	defer os.RemoveAll(Q)
	tq := *tg
	tq.objDir = Q
	if err := importPack(ctx, &tq, in, packPath, claimed); err != nil {
		return res, err
	}
	if err := verifySnapshot(ctx, &tq, cr.snapList, claimed, cr.baseLinks); err != nil {
		return res, err
	}
	if err := cr.oc.checkFilters(ctx, &tq, claimed); err != nil {
		return res, err
	}

	parentTree, err := tq.line(ctx, "rev-parse", "--verify", "-q", parent+"^{tree}")
	if err != nil {
		return res, fmt.Errorf("%w: cannot read the parent tree: %v", ErrInvalidCapture, err)
	}
	if parentTree == claimed {
		res.Changed, res.Tip = false, expected
		if !verdict.Kept && expected != in.Base {
			// History refused: the run ref must not stay on the commit it was
			// pointed at (an owner's unmerged branch). Reset it to the base by CAS.
			if _, err := tg.run(ctx, nil, "update-ref", "--no-deref", "-m", "commandem capture: history refused", ref, in.Base, expected); err != nil {
				return res, fmt.Errorf("%w: resetting %s to the base failed: %v", ErrRefMoved, in.Branch, err)
			}
			res.Tip = in.Base
		}
		importLFS(S, in.Primary.CommonDir)
		return res, nil
	}
	if !verdict.Kept && expected != in.Base {
		// The branch already sits on a single commit on the base with exactly this
		// tree (an earlier capture of the same content): nothing to capture.
		et, _ := tq.line(ctx, "rev-parse", "--verify", "-q", expected+"^{tree}")
		ep, _ := tq.line(ctx, "rev-parse", "--verify", "-q", expected+"^")
		if et == claimed && ep == in.Base {
			importLFS(S, in.Primary.CommonDir)
			res.Changed, res.Tip = false, expected
			return res, nil
		}
	}
	newTip, err := tq.line(ctx, "commit-tree", "--no-gpg-sign", claimed, "-p", parent, "-m", in.Message)
	if err != nil {
		return res, fmt.Errorf("%w: commit-tree: %v", ErrInvalidCapture, err)
	}
	if err := migrate(Q, in.Primary.CommonDir); err != nil {
		return res, err
	}
	importLFS(S, in.Primary.CommonDir)
	if testHookBeforeCAS != nil {
		testHookBeforeCAS()
	}
	if _, err := tg.run(ctx, nil, "update-ref", "--no-deref", "-m", "commandem capture", ref, newTip, expected); err != nil {
		return res, fmt.Errorf("%w: compare-and-swap of %s failed: %v", ErrRefMoved, in.Branch, err)
	}
	res.Changed, res.Tip = true, newTip
	return res, nil
}

// confinedResult is what the confined sequence hands back. snap is the index
// the trusted side copied after add exited (see verifySnapshot). It establishes
// consistency with that protected copy, not atomic provenance at add-exit; an
// independently granted same-scratch writer remains outside the no-child rule.
type confinedResult struct {
	tree, pack, snap string
	oc               *ownerConfig
	snapList         string // `ls-files -s -z` of the snapshot, produced INSIDE the confinement
	caveats          []string
	baseLinks        map[string]string
	skipped          []Skipped
}

// confinedCapture runs the capture sequence under the deny-default profile.
func confinedCapture(ctx context.Context, tg *trusted, in Input, S, O string) (res confinedResult, err error) {
	bin := tg.bin // canonical native executable already qualified by Capture
	// The trusted side authors the capture gitdir: no agent config in it, only
	// what it reads from the OWNER's repository and global config.
	gitdir := filepath.Join(S, "git")
	if err := os.MkdirAll(filepath.Join(gitdir, "objects", "info"), 0o700); err != nil {
		return res, err
	}
	for _, d := range []string{"refs", "tmp", "home"} {
		_ = os.MkdirAll(filepath.Join(S, d), 0o700)
	}
	_ = os.MkdirAll(filepath.Join(gitdir, "refs"), 0o700)
	_ = os.MkdirAll(filepath.Join(gitdir, "info"), 0o700)
	_ = os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/capture\n"), 0o600)
	_ = os.WriteFile(filepath.Join(gitdir, "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n"), 0o600)
	_ = os.WriteFile(filepath.Join(gitdir, "objects", "info", "alternates"), []byte(filepath.Join(in.Primary.CommonDir, "objects")+"\n"), 0o600)
	// The run worktree's own index: required. If the capture cannot use it exactly
	// as the owner's git would, it refuses (and the worktree is kept); there is no
	// fallback, because a different starting point would silently change the tree.
	idxPath := indexPathFor(in)
	if idxPath == "" {
		return res, fmt.Errorf("%w: the run worktree's index could not be located inside your repository, so the capture is refused and the worktree kept", ErrInvalidCapture)
	}
	oc, err := writeOwnerConfig(ctx, tg, in, gitdir, filepath.Dir(idxPath))
	if err != nil {
		return res, err
	}
	res.oc = oc
	cfgBytes, _ := os.ReadFile(filepath.Join(gitdir, "config")) // trusted-authored, kept for the snapshot check
	env := confinedEnv(S, in.TreeDir, gitdir)
	deny := denyPaths(in)
	if err := checkPlacement(in, deny); err != nil {
		return res, err
	}
	// Carry one immutable trusted read tuple through every actual cg launch.
	// Default scope formatting is narrow; only an explicit test replacement
	// can remove that kernel boundary.
	readScope, err := newCaptureReadScope(in, bin, S, O, nil, deny)
	if err != nil {
		return res, err
	}

	var lastStderr string // stderr of the most recent step, also when it succeeded
	curEnv := env
	cg := func(stdin io.Reader, stdout io.Writer, args ...string) (string, error) {
		full := append([]string{"-C", in.TreeDir}, args...)
		name, wrapped, wrapErr := readScope.wrapCommand(full)
		if wrapErr != nil {
			return "", wrapErr
		}
		stepCtx, cancel := context.WithTimeout(ctx, in.StepTimeout)
		defer cancel()
		lastStderr = ""
		cmd := exec.CommandContext(stepCtx, name, wrapped...)
		cmd.Env = curEnv
		cmd.Stdin = stdin
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // the whole group, not just sandbox-exec
		cmd.WaitDelay = 2 * time.Second
		var out, errb bytes.Buffer
		if stdout != nil {
			cmd.Stdout = stdout
		} else {
			cmd.Stdout = &out
		}
		cmd.Stderr = &errb
		err := cmd.Start()
		if err == nil {
			pgid := cmd.Process.Pid
			err = cmd.Wait()
			// Retain group cleanup as a backstop. Child creation is denied
			// by the profile; group signalling alone would not close a
			// detached child or an independently granted scratch writer.
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
		lastStderr = errb.String()
		if stepCtx.Err() == context.DeadlineExceeded {
			return errb.String(), fmt.Errorf("%w: git %s timed out after %v", ErrInvalidCapture, args[0], in.StepTimeout)
		}
		// Inspect even successful stderr: an optional helper may otherwise
		// hide its failed child request behind an in-process fallback. Such
		// availability exceptions require separate proof, not a silent retry.
		if refusal := captureProcessRefusal(args[0], lastStderr, err != nil); refusal != nil {
			return errb.String(), refusal
		}
		if refusal := captureReadResourceRefusal(args[0], lastStderr); refusal != nil {
			return errb.String(), refusal
		}
		if err != nil {
			if cmd.Process == nil || strings.HasPrefix(strings.TrimSpace(lastStderr), "sandbox-exec:") {
				return errb.String(), fmt.Errorf("%w: selected Git executable %q could not start confined git %s; capture refused and worktree kept (%s)", ErrInvalidCapture, bin, args[0], shortMsg(err.Error(), 120))
			}
			msg := strings.TrimSpace(errb.String())
			if len(msg) > 400 {
				msg = msg[:400]
			}
			if msg == "" {
				msg = err.Error()
			}
			return errb.String(), fmt.Errorf("git %s: %s", args[0], msg)
		}
		if stdout == nil {
			return out.String(), nil
		}
		return errb.String(), nil
	}

	// plain turns a raw git failure after the add step into a reason a person can
	// read, naming what was wrong when it can be told.
	plain := func(err error) error {
		if err == nil || errors.Is(err, ErrInvalidCapture) {
			return err
		}
		return fmt.Errorf("%w: %s", ErrInvalidCapture, plainGitReason(err.Error()))
	}

	// Seed the scratch index from a COPY of the run worktree's own index, so the
	// capture starts where the owner's own `git add -A` would: stat data (a
	// stat-clean entry is not re-cleaned), skip-worktree and assume-unchanged
	// bits, split-index state, and whatever the agent staged or removed. The file
	// is agent-written data: the trusted side only copies it (regular file, no
	// symlink, capped, mtime kept so racy-clean detection behaves) and ONLY the
	// confined git parses it.
	if err := copyIndex(idxPath, filepath.Join(S, "index")); err != nil {
		return res, fmt.Errorf("%w: the run worktree's index cannot be used (%v), so the capture is refused and the worktree kept; run `git reset` in it, or commit it yourself", ErrInvalidCapture, err)
	}
	if err := copySharedIndexes(ctx, filepath.Dir(idxPath), gitdir); err != nil {
		return res, fmt.Errorf("%w: the run worktree uses a split index whose shared part cannot be used (%v), so the capture is refused and the worktree kept", ErrInvalidCapture, err)
	}
	// --unmerged: stages 1-3 make a plain refresh exit 1; that is not a read failure.
	if _, rerr := cg(nil, nil, "update-index", "-q", "--unmerged", "--refresh"); rerr != nil {
		if errors.Is(rerr, ErrInvalidCapture) {
			return res, rerr // timeout or named confinement refusal
		}
		return res, fmt.Errorf("%w: git cannot read the run worktree's index (%s), so the capture is refused and the worktree kept", ErrInvalidCapture, shortMsg(rerr.Error(), 240))
	}
	_, aerr := cg(nil, nil, "add", "-A", "--ignore-errors")
	addErr := lastStderr
	if aerr != nil && errors.Is(aerr, ErrInvalidCapture) {
		return res, aerr
	}
	// Copy the index after add. The claimed tree is checked against this
	// protected copy, not against later changes to the live scratch index.
	// This consistency check cannot prove absence of an independently granted
	// writer before the copy; denying Git children closes that narrower cause.
	snap, snapGit, err := snapshotAll(ctx, S, O)
	if err != nil {
		return res, err
	}
	res.snap = snap
	list, flagged, err := listSnapshot(ctx, cg, func() string { return lastStderr }, &curEnv, env, S, snapGit, snap, cfgBytes, in)
	if err != nil {
		return res, plain(err)
	}
	res.snapList = list
	res.caveats = caveatsFor(ctx, tg, flagged)
	var skipped []Skipped
	var failed []string
	inSparse := false
	for _, raw := range strings.Split(addErr, "\n") {
		l := strings.TrimSpace(raw)
		// git's sparse notice: the paths it names exist outside the sparse-checkout
		// definition and were NOT added (your own git add -A exits 1 there).
		if strings.Contains(l, "updated in the index:") {
			inSparse = true
			continue
		}
		if inSparse {
			if l == "" || strings.HasPrefix(l, "hint:") || strings.HasPrefix(l, "error:") || strings.HasPrefix(l, "fatal:") {
				inSparse = false
			} else {
				skipped = append(skipped, Skipped{Path: l, Reason: "outside the sparse-checkout definition: git add skips it, so it is not captured"})
				continue
			}
		}
		switch {
		case strings.Contains(l, "does not have a commit checked out"), isNestedDirError(l):
			// a nested repository with no commit (git refuses to index a
			// directory it treats as a repository): not captured.
			if m := quotedDir.FindStringSubmatch(l); m != nil {
				skipped = append(skipped, Skipped{Path: m[1], Reason: "nested repository: not captured"})
			}
		case strings.HasPrefix(l, "error:") || strings.HasPrefix(l, "fatal:"):
			if strings.Contains(l, "adding files failed") {
				continue // the summary line of the errors above
			}
			failed = append(failed, l)
		}
	}
	if len(failed) > 0 {
		return res, fmt.Errorf("%w: paths could not be added: %s. A clean filter that cannot run inside the confinement (it needs your home directory, a key under a protected location such as ~/.gnupg, or a program under ~/bin) refuses the capture instead of storing the file unfiltered; a path the step cannot read does too", ErrInvalidCapture, strings.Join(failed, "; "))
	}
	// Nested repositories are never captured. A gitlink the base lacks is
	// dropped. A base gitlink is carried over silently when the submodule is
	// untouched (same commit, clean tree, or never populated); it is reported
	// only when its HEAD moved or its working tree is dirty, and then restored
	// to the base's commit.
	baseLinks, err := gitlinks(ctx, cg, in.Base)
	if err != nil {
		return res, plain(err)
	}
	res.baseLinks = baseLinks
	idx, err := cg(nil, nil, "ls-files", "-s")
	if err != nil {
		return res, plain(err)
	}
	var linkPaths []string
	moved := map[string]bool{}
	for _, l := range strings.Split(idx, "\n") {
		if !strings.HasPrefix(l, "160000 ") {
			continue
		}
		path := l[strings.Index(l, "\t")+1:]
		linkPaths = append(linkPaths, path)
		f := strings.Fields(l[:strings.Index(l, "\t")])
		if sha, ok := baseLinks[path]; ok && len(f) >= 2 && f[1] != sha {
			moved[path] = true
		}
	}
	dirty := map[string]bool{}
	if len(linkPaths) > 0 {
		out, derr := cg(nil, nil, "diff-files", "-z", "--name-only", "--ignore-submodules=none")
		if derr != nil {
			return res, plain(derr)
		}
		for _, p := range strings.Split(out, "\x00") {
			if p != "" {
				dirty[p] = true
			}
		}
	}
	for _, path := range linkPaths {
		sha, inBase := baseLinks[path]
		switch {
		case inBase && moved[path]:
			if _, err := cg(nil, nil, "update-index", "--cacheinfo", "160000,"+sha+","+path); err != nil {
				return res, plain(err)
			}
			skipped = append(skipped, Skipped{Path: path, Reason: "the submodule moved to another commit; its content is never captured, the base gitlink is kept"})
		case inBase && dirty[path]:
			skipped = append(skipped, Skipped{Path: path, Reason: "the submodule has changes inside it; its content is never captured, the base gitlink is kept"})
		case inBase:
			// untouched: carried over from the base, nothing to report
		default:
			if _, err := cg(nil, nil, "update-index", "--force-remove", "--", path); err != nil {
				return res, plain(err)
			}
			skipped = append(skipped, Skipped{Path: path, Reason: "nested repository: not captured"})
		}
	}
	treeOut, err := cg(nil, nil, "write-tree")
	if err != nil {
		return res, plain(err)
	}
	tree := strings.TrimSpace(treeOut)
	commit, err := cg(nil, nil, "commit-tree", tree, "-p", in.Base, "-m", "capture")
	if err != nil {
		return res, plain(err)
	}
	commit = strings.TrimSpace(commit)
	packPath := filepath.Join(O, "out.pack")
	pf, err := os.OpenFile(packPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // O_EXCL: never an existing path
	if err != nil {
		return res, plain(err)
	}
	capped := &capWriter{w: pf, max: in.MaxPackBytes}
	_, perr := cg(strings.NewReader(commit+"\n^"+in.Base+"\n"), capped, "pack-objects", "--revs", "--stdout", "-q")
	_ = pf.Close()
	if capped.over {
		return res, fmt.Errorf("%w: the captured pack exceeds %d bytes", ErrInvalidCapture, in.MaxPackBytes)
	}
	if perr != nil {
		return res, plain(perr)
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Path < skipped[j].Path })
	res.tree, res.pack, res.skipped = tree, packPath, skipped
	return res, nil
}

var quotedDir = regexp.MustCompile(`'([^']+)/'`)

// isNestedDirError: `error: unable to index file 'dir/'` names a DIRECTORY
// (trailing slash) git treats as a repository.
func isNestedDirError(l string) bool {
	return strings.Contains(l, "unable to index file") && quotedDir.MatchString(l)
}

func gitlinks(ctx context.Context, cg func(io.Reader, io.Writer, ...string) (string, error), rev string) (map[string]string, error) {
	out, err := cg(nil, nil, "ls-tree", "-r", rev)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "160000 ") {
			f := strings.Fields(l[:strings.Index(l, "\t")])
			m[l[strings.Index(l, "\t")+1:]] = f[2]
		}
	}
	return m, nil
}

// capWriter stops a runaway pack at the cap instead of filling the disk.
type capWriter struct {
	w    io.Writer
	max  int64
	n    int64
	over bool
}

func (c *capWriter) Write(b []byte) (int, error) {
	if c.n+int64(len(b)) > c.max {
		c.over = true
		return 0, fmt.Errorf("pack exceeds %d bytes", c.max)
	}
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}

// confinedEnv is the MINIMAL environment of the confined step: PATH, a HOME
// inside scratch (so no ~/.gitconfig or ~/.netrc of the owner is read), LANG,
// TMPDIR and the few GIT_ variables Commandem
// sets. Never the parent's environment: an API key in it must not reach code the
// run planted.
func confinedEnv(S, treeDir, gitdir string) []string {
	return []string{
		"PATH=" + cleanPATH(), "LANG=C", "LC_ALL=C",
		"HOME=" + filepath.Join(S, "home"),
		"TMPDIR=" + filepath.Join(S, "tmp"),
		"GIT_DIR=" + gitdir, "GIT_WORK_TREE=" + treeDir, "GIT_INDEX_FILE=" + filepath.Join(S, "index"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=capture", "GIT_AUTHOR_EMAIL=capture@localhost",
		"GIT_COMMITTER_NAME=capture", "GIT_COMMITTER_EMAIL=capture@localhost",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=/dev/null",
		"GIT_CONFIG_KEY_2=protocol.file.allow", "GIT_CONFIG_VALUE_2=never",
	}
}

// cleanPATH is the owner's PATH without any directory under the support
// directory (the stash-guard wrapper lives there and is denied to the step).
func cleanPATH() string {
	sup := filepath.Clean(support.Dir())
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		if sup != "." && (filepath.Clean(d) == sup || strings.HasPrefix(filepath.Clean(d), sup+string(os.PathSeparator))) {
			continue
		}
		keep = append(keep, d)
	}
	if len(keep) == 0 {
		return "/usr/bin:/bin"
	}
	return strings.Join(keep, ":")
}

// credentialPaths are locations the confined step must not read. This is a
// defense deny list within the separate positive capture read scope. Absence
// from this list never grants read access. Child creation and file reads are
// separate kernel boundaries. Run branches still require review before pushing.
func credentialPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	p := []string{
		// credentials and tokens
		".ssh", ".aws", ".azure", ".config/anthropic", ".config/gh", ".config/gcloud", ".codex", ".claude", ".claude.json",
		".gemini", ".antigravity", ".cursor", ".gnupg", "Library/Keychains", ".netrc", ".docker/config.json",
		".kube/config", ".npmrc", ".pypirc", ".cache/huggingface", ".huggingface",
		// shell and tool histories
		".zsh_history", ".bash_history", ".zhistory", ".history", ".sh_history", ".zsh_sessions", ".python_history",
		".node_repl_history", ".psql_history", ".mysql_history", ".sqlite_history", ".lesshst", ".local/share/fish/fish_history",
		// browsers, mail and messages
		"Library/Application Support/Google/Chrome", "Library/Application Support/Chromium",
		"Library/Application Support/Firefox", "Library/Application Support/Arc",
		"Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge",
		"Library/Application Support/Vivaldi", "Library/Safari", "Library/Containers/com.apple.Safari",
		"Library/Cookies", "Library/Mail", "Library/Messages",
	}
	var out []string
	for _, r := range p {
		out = append(out, filepath.Join(home, r))
	}
	// Commandem's own state (run records, chat logs, tokens). Scratch is
	// re-allowed after the deny.
	if sup := support.Dir(); sup != "" {
		out = append(out, sup)
	}
	return out
}

// denyPaths is the read-deny list for one capture: the fixed locations plus any
// .env* file in the primary working tree (found by name, up to three levels
// deep; ignored or not, the confined step never needs the primary's copy).
func denyPaths(in Input) []string {
	d := credentialPaths()
	top := filepath.Dir(in.Primary.CommonDir)
	if filepath.Base(in.Primary.CommonDir) != ".git" {
		return d
	}
	base := strings.Count(top, string(os.PathSeparator))
	_ = filepath.WalkDir(top, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			switch e.Name() {
			case ".git", "node_modules", "vendor", ".venv", "target":
				return filepath.SkipDir
			}
			if strings.Count(p, string(os.PathSeparator))-base >= 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(e.Name(), ".env") && !underDir(p, in.TreeDir) {
			d = append(d, p) // the run tree's own copy (a worktree inside the primary) is the run's data
		}
		return nil
	})
	return d
}

// checkPlacement refuses, with a plain message, a run tree or repository that
// lives under a location the confined step cannot read: git would fail with
// "read-tree: exit status 128" otherwise.
func checkPlacement(in Input, deny []string) error {
	for _, p := range []string{in.TreeDir, in.Primary.CommonDir} {
		rp, err := filepath.EvalSymlinks(p)
		if err != nil {
			rp = p
		}
		for _, d := range deny {
			rd, err := filepath.EvalSymlinks(d)
			if err != nil {
				rd = d
			}
			if rp == rd || strings.HasPrefix(rp, rd+string(os.PathSeparator)) {
				return fmt.Errorf("%w: %s is inside %s, which the confined capture is not allowed to read (credentials or private data); move the repository or worktree out of it", ErrInvalidCapture, p, d)
			}
		}
	}
	return nil
}

func underDir(p, dir string) bool {
	if dir == "" {
		return false
	}
	if rp, err := filepath.EvalSymlinks(dir); err == nil {
		dir = rp
	}
	if rp, err := filepath.EvalSymlinks(p); err == nil {
		p = rp
	}
	return p == dir || strings.HasPrefix(p, dir+string(os.PathSeparator))
}
