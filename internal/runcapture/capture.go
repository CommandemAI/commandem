// Package runcapture is the run capture boundary (docs/architecture/17): a
// run's files are captured by a CONFINED step that can write only its own
// scratch directory (no network, no mach services) and are imported into the
// owner's repository as checked DATA by a trusted step that never opens the
// run's directory.
//
// Whatever executes while the tree is read (a nested repository's clean filter
// or fsmonitor, the tree's attributes) executes inside the deny-default
// profile and can only shape the bytes it emits. The trusted side runs git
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

	"github.com/CommandemAI/commandem/internal/gitbin"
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
}

// wrapCapture is the confinement step, a variable so a test can run the
// unconfined control arm (and prove the suite goes red without confinement).
var wrapCapture = sandbox.WrapCapture

// testHookBeforeCAS lets a test move the branch between the read and the swap.
var testHookBeforeCAS func()

func (in *Input) defaults() {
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
	O, err := os.MkdirTemp(in.ScratchRoot, "o-"+id+"-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(O)
	claimed, packPath, skipped, err := confinedCapture(ctx, in, S, O)
	if err != nil {
		return Result{Skipped: skipped}, err
	}
	res := Result{Skipped: skipped, Tree: claimed}

	// History: decided in the trusted side from object ids.
	parent, verdict := chooseParent(ctx, tg, in, expected)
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

	parentTree, err := tq.line(ctx, "rev-parse", "--verify", "-q", parent+"^{tree}")
	if err != nil {
		return res, fmt.Errorf("%w: cannot read the parent tree: %v", ErrInvalidCapture, err)
	}
	if parentTree == claimed {
		res.Changed, res.Tip = false, expected
		if verdict.Kept {
			res.Tip = expected
		}
		importLFS(S, in.Primary.CommonDir)
		return res, nil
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

// confinedCapture runs the capture sequence under the deny-default profile and
// returns the claimed tree id, the pack path and what was skipped.
func confinedCapture(ctx context.Context, in Input, S, O string) (tree, packPath string, skipped []Skipped, err error) {
	bin, err := gitbin.Path()
	if err != nil {
		return "", "", nil, err
	}
	// The trusted side authors the capture gitdir: no agent config in it.
	gitdir := filepath.Join(S, "git")
	if err := os.MkdirAll(filepath.Join(gitdir, "objects", "info"), 0o700); err != nil {
		return "", "", nil, err
	}
	for _, d := range []string{"refs", "tmp"} {
		_ = os.MkdirAll(filepath.Join(S, d), 0o700)
	}
	_ = os.MkdirAll(filepath.Join(gitdir, "refs"), 0o700)
	_ = os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/capture\n"), 0o600)
	_ = os.WriteFile(filepath.Join(gitdir, "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tbare = false\n"), 0o600)
	_ = os.WriteFile(filepath.Join(gitdir, "objects", "info", "alternates"), []byte(filepath.Join(in.Primary.CommonDir, "objects")+"\n"), 0o600)

	env := append(scrubbedEnv(),
		"GIT_DIR="+gitdir, "GIT_WORK_TREE="+in.TreeDir, "GIT_INDEX_FILE="+filepath.Join(S, "index"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "TMPDIR="+filepath.Join(S, "tmp"),
		"GIT_AUTHOR_NAME=capture", "GIT_AUTHOR_EMAIL=capture@localhost",
		"GIT_COMMITTER_NAME=capture", "GIT_COMMITTER_EMAIL=capture@localhost",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=/dev/null",
		"GIT_CONFIG_KEY_2=protocol.file.allow", "GIT_CONFIG_VALUE_2=never",
	)
	cg := func(stdin io.Reader, stdout io.Writer, args ...string) (string, error) {
		full := append([]string{"-C", in.TreeDir}, args...)
		name, wrapped, ok := wrapCapture(bin, full, S)
		if !ok {
			return "", ErrCannotConfine
		}
		cmd := exec.CommandContext(ctx, name, wrapped...)
		cmd.Env = env
		cmd.Stdin = stdin
		var out, errb bytes.Buffer
		if stdout != nil {
			cmd.Stdout = stdout
		} else {
			cmd.Stdout = &out
		}
		cmd.Stderr = &errb
		err := cmd.Run()
		if err != nil {
			return errb.String(), fmt.Errorf("git %s: %v", strings.Join(args, " "), err)
		}
		if stdout == nil {
			return out.String(), nil
		}
		return errb.String(), nil
	}

	// Seed the index from the base: an EMPTY index would record every
	// unpopulated base submodule as deleted.
	if _, err := cg(nil, nil, "read-tree", in.Base); err != nil {
		return "", "", nil, err
	}
	_, _ = cg(nil, nil, "update-index", "-q", "--refresh") // before add: otherwise add rewrites every object
	addErr, aerr := cg(nil, nil, "add", "-A", "--ignore-errors")
	var failed []string
	for _, l := range strings.Split(addErr, "\n") {
		l = strings.TrimSpace(l)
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
		return "", "", nil, fmt.Errorf("%w: paths could not be added (a filter failed or a path was unreadable): %s", ErrInvalidCapture, strings.Join(failed, "; "))
	}
	if aerr != nil && len(failed) == 0 {
		// --ignore-errors can exit non-zero; any real error line was handled above.
		_ = aerr
	}
	// Nested repositories: never captured. A gitlink the base lacks is dropped; a
	// base gitlink is restored to the base's commit.
	baseLinks, err := gitlinks(ctx, cg, in.Base)
	if err != nil {
		return "", "", nil, err
	}
	idx, err := cg(nil, nil, "ls-files", "-s")
	if err != nil {
		return "", "", nil, err
	}
	for _, l := range strings.Split(idx, "\n") {
		if !strings.HasPrefix(l, "160000 ") {
			continue
		}
		path := l[strings.Index(l, "\t")+1:]
		if sha, ok := baseLinks[path]; ok {
			if _, err := cg(nil, nil, "update-index", "--cacheinfo", "160000,"+sha+","+path); err != nil {
				return "", "", nil, err
			}
			skipped = append(skipped, Skipped{Path: path, Reason: "nested repository content is never captured; the base gitlink is kept"})
			continue
		}
		if _, err := cg(nil, nil, "update-index", "--force-remove", "--", path); err != nil {
			return "", "", nil, err
		}
		skipped = append(skipped, Skipped{Path: path, Reason: "nested repository: not captured"})
	}
	treeOut, err := cg(nil, nil, "write-tree")
	if err != nil {
		return "", "", skipped, err
	}
	tree = strings.TrimSpace(treeOut)
	commit, err := cg(nil, nil, "commit-tree", tree, "-p", in.Base, "-m", "capture")
	if err != nil {
		return "", "", skipped, err
	}
	commit = strings.TrimSpace(commit)
	packPath = filepath.Join(O, "out.pack")
	pf, err := os.OpenFile(packPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // O_EXCL: never an existing path
	if err != nil {
		return "", "", skipped, err
	}
	capped := &capWriter{w: pf, max: in.MaxPackBytes}
	_, perr := cg(strings.NewReader(commit+"\n^"+in.Base+"\n"), capped, "pack-objects", "--revs", "--stdout", "-q")
	_ = pf.Close()
	if capped.over {
		return "", "", skipped, fmt.Errorf("%w: the captured pack exceeds %d bytes", ErrInvalidCapture, in.MaxPackBytes)
	}
	if perr != nil {
		return "", "", skipped, perr
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Path < skipped[j].Path })
	return tree, packPath, skipped, nil
}

var quotedDir = regexp.MustCompile(`'([^']+)/'`)

// isNestedDirError: `error: unable to index file 'dir/'` names a DIRECTORY
// (trailing slash) git treats as a repository.
func isNestedDirError(l string) bool {
	return strings.Contains(l, "unable to index file") && quotedDir.MatchString(l)
}

func scrubbedEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "GIT_") || strings.HasPrefix(e, "COMMANDEM_") {
			continue
		}
		env = append(env, e)
	}
	return env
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
