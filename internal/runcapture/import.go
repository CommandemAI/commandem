package runcapture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// importPack runs the trusted import of the captured pack into the quarantine
// and validates the claimed tree. index-pack --strict refuses .git/.GIT and
// friends, bad modes, a symlinked .gitmodules and an option-like url; the
// validator refuses what index-pack accepts: a gitlink the base lacks or
// changed, a .gitmodules differing from the base, case-fold duplicate paths in
// one tree, and a claimed id that is not a tree.
func importPack(ctx context.Context, tq *trusted, in Input, packPath, claimed string) error {
	if !hexID.MatchString(claimed) {
		return fmt.Errorf("%w: the claimed tree id %q is not an object id", ErrInvalidCapture, claimed)
	}
	f, err := os.Open(packPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := tq.run(ctx, f, "index-pack", "--strict", fmt.Sprintf("--max-input-size=%d", in.MaxPackBytes), "--stdin"); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidCapture, plainImportReason(err.Error()))
	}
	return validateTree(ctx, tq, in.Base, claimed, false)
}

// validateTree is the post-index-pack validator. allowGitmodules lifts only the
// .gitmodules rule.
func validateTree(ctx context.Context, tq *trusted, base, tree string, allowGitmodules bool) error {
	if typ, err := tq.line(ctx, "cat-file", "-t", tree); err != nil || typ != "tree" {
		return fmt.Errorf("%w: the claimed id is not a tree (%q %v)", ErrInvalidCapture, typ, err)
	}
	baseLinks := map[string]string{}
	if out, err := tq.run(ctx, nil, "ls-tree", "-r", base); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "160000 ") {
				f := strings.Fields(l[:strings.Index(l, "\t")])
				baseLinks[l[strings.Index(l, "\t")+1:]] = f[2]
			}
		}
	}
	out, err := tq.run(ctx, nil, "ls-tree", "-r", "-t", tree)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
	}
	seen := map[string]string{} // lower-cased full path -> original
	for _, l := range strings.Split(out, "\n") {
		if l == "" {
			continue
		}
		tab := strings.Index(l, "\t")
		f := strings.Fields(l[:tab])
		mode, typ, id, p := f[0], f[1], f[2], l[tab+1:]
		switch mode {
		case "100644", "100755", "120000", "040000":
		case "160000":
			if b, ok := baseLinks[p]; !ok || b != id {
				return fmt.Errorf("%w: gitlink %s is new or changed against the base", ErrInvalidCapture, p)
			}
		default:
			return fmt.Errorf("%w: %s has the disallowed mode %s", ErrInvalidCapture, p, mode)
		}
		_ = typ
		key := strings.ToLower(p)
		if prev, dup := seen[key]; dup && prev != p {
			return fmt.Errorf("%w: %q and %q differ only in case (a collision on a case-insensitive filesystem)", ErrInvalidCapture, prev, p)
		}
		seen[key] = p
	}
	if !allowGitmodules {
		cur, e1 := tq.line(ctx, "rev-parse", "--verify", "-q", tree+":.gitmodules")
		was, e2 := tq.line(ctx, "rev-parse", "--verify", "-q", base+"^{tree}:.gitmodules")
		if (e1 == nil) != (e2 == nil) || (e1 == nil && cur != was) {
			return fmt.Errorf("%w: .gitmodules differs from the base", ErrInvalidCapture)
		}
	}
	return nil
}

// chooseParent decides whether the agent's own commits are kept as history.
// Kept only when the branch head descends from Base, every commit in
// Base..head has exactly one parent, NONE of them is reachable from any other
// ref (linear-from-base alone accepted the owner's unmerged branch in the
// probe), and every such commit's tree validates. Otherwise the capture is one
// commit on Base and the verdict says why.
func chooseParent(ctx context.Context, tg *trusted, in Input, head, workDir string) (string, HistoryVerdict) {
	if head == in.Base {
		return in.Base, HistoryVerdict{Reason: "the run branch is at the base"}
	}
	no := func(why string) (string, HistoryVerdict) { return in.Base, HistoryVerdict{Reason: why} }
	if !in.KeepHistory {
		return no("history was not requested")
	}
	if in.RunStart.IsZero() {
		// A resumed run cannot be dated, and earlier captures are older than this
		// session: squash, the always-safe answer.
		return no("a resumed run: its commits cannot be told apart from older ones, so they are squashed onto the base")
	}
	if _, err := tg.run(ctx, nil, "merge-base", "--is-ancestor", in.Base, head); err != nil {
		return no("the branch head does not descend from the recorded base")
	}
	out, err := tg.run(ctx, nil, "rev-list", "--parents", in.Base+".."+head)
	if err != nil {
		return no("cannot list the branch commits")
	}
	var commits []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l == "" {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 2 {
			return no("the branch history is not linear (a commit has " + fmt.Sprint(len(f)-1) + " parents)")
		}
		commits = append(commits, f[0])
	}
	if len(commits) == 0 || len(commits) > 200 {
		return no("no commits, or more than 200")
	}
	// "New" = not reachable from the base or from any ref other than the run
	// branch. Worktree HEADs are deliberately NOT used (rev-list --all includes
	// the linked worktree's own HEAD, which is the run branch).
	refs, err := tg.run(ctx, nil, "for-each-ref", "--format=%(objectname) %(refname)")
	if err != nil {
		return no("cannot list refs")
	}
	var stdin strings.Builder
	stdin.WriteString(head + "\n^" + in.Base + "\n")
	// Also not new: anything another worktree has checked out (a detached HEAD),
	// or any reflog other than the run branch's and the run worktree's own, has
	// held. An owner's commit that is no longer on a ref still shows up there.
	others, ok := otherLogCommits(ctx, tg, in)
	if !ok {
		return no("cannot read the other worktrees' HEADs and the reflogs")
	}
	for _, c := range others {
		stdin.WriteString("^" + c + "\n")
	}
	for _, l := range strings.Split(strings.TrimSpace(refs), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && f[1] != "refs/heads/"+in.Branch {
			stdin.WriteString("^" + f[0] + "\n")
		}
	}
	newOut, err := tg.run(ctx, strings.NewReader(stdin.String()), "rev-list", "--stdin")
	if err != nil {
		return no("cannot check whether the commits are new")
	}
	if n := len(strings.Fields(newOut)); n != len(commits) {
		return no("some commits are already reachable from another ref in your repository")
	}
	// "New" also means made during the run: a commit older than the run existed
	// before it (an owner's dangling or detached commit passes reachability).
	if !in.RunStart.IsZero() {
		dates, derr := tg.run(ctx, nil, "log", "--format=%H %ct", in.Base+".."+head)
		if derr != nil {
			return no("cannot read the commit dates")
		}
		for _, l := range strings.Split(strings.TrimSpace(dates), "\n") {
			f := strings.Fields(l)
			if len(f) != 2 {
				return no("cannot read the commit dates")
			}
			var ts int64
			for _, ch := range f[1] {
				ts = ts*10 + int64(ch-'0')
			}
			if ts < in.RunStart.Unix() {
				return no("a commit is older than the run (it existed before the run started)")
			}
		}
	}
	// Every kept commit's objects go through index-pack --strict (a tree with a
	// .git entry, a bad mode, ... is refused) and the same tree validator as the
	// capture tree.
	if err := fsckRange(ctx, tg, in, head, workDir); err != nil {
		return no("the commits failed fsck: " + err.Error())
	}
	for _, c := range commits {
		tree, err := tg.line(ctx, "rev-parse", "--verify", "-q", c+"^{tree}")
		if err != nil || validateTree(ctx, tg, in.Base, tree, false) != nil {
			return no("a commit's tree failed validation")
		}
	}
	return head, HistoryVerdict{Kept: true, Commits: len(commits), Reason: "linear from the base, all commits new (author identity is the agent's, as written)"}
}

// migrate moves the quarantine's objects into the primary's object store.
func migrate(Q, common string) error {
	objs := filepath.Join(common, "objects")
	packs, _ := filepath.Glob(filepath.Join(Q, "pack", "*"))
	for _, p := range packs {
		if err := os.MkdirAll(filepath.Join(objs, "pack"), 0o755); err != nil {
			return err
		}
		if err := os.Rename(p, filepath.Join(objs, "pack", filepath.Base(p))); err != nil {
			return err
		}
	}
	return filepath.Walk(Q, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(Q, p)
		if strings.HasPrefix(rel, "pack"+string(os.PathSeparator)) || strings.HasPrefix(rel, "info"+string(os.PathSeparator)) {
			return nil
		}
		dst := filepath.Join(objs, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if _, e := os.Stat(dst); e == nil {
			return nil
		}
		return os.Rename(p, dst)
	})
}

// importLFS copies the LFS objects the confined capture produced into the
// primary's lfs store. The scratch dir is attacker-influenced, so nothing in it
// is trusted: entries are found without following symlinks, each is opened
// O_NOFOLLOW|O_NONBLOCK (a FIFO cannot block the open), must be a regular file
// on the scratch dir's device and under the size cap, is named by the sha256 of
// its content, and is read through the descriptor that was checked. Best
// effort: a pointer without its object is the same state as one never pushed.
func importLFS(S, common string) {
	root := filepath.Join(S, "git", "lfs", "objects")
	rst, err := os.Lstat(root)
	if err != nil || !rst.IsDir() {
		return
	}
	dev := devOf(rst)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() { // symlinks, FIFOs, devices: skipped, never opened
			return nil
		}
		oid := d.Name()
		if len(oid) != 64 {
			return nil
		}
		f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return nil
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() > maxLFSObject || devOf(st) != dev {
			return nil
		}
		h := sha256.New()
		if _, e := io.Copy(h, io.LimitReader(f, maxLFSObject+1)); e != nil || hex.EncodeToString(h.Sum(nil)) != oid {
			return nil
		}
		dst := filepath.Join(common, "lfs", "objects", oid[:2], oid[2:4], oid)
		if _, e := os.Stat(dst); e == nil {
			return nil
		}
		if e := os.MkdirAll(filepath.Dir(dst), 0o755); e != nil {
			return nil
		}
		if _, e := f.Seek(0, io.SeekStart); e != nil {
			return nil
		}
		out, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if e != nil {
			return nil
		}
		_, _ = io.Copy(out, io.LimitReader(f, maxLFSObject))
		_ = out.Close()
		return nil
	})
}

const maxLFSObject = 2 << 30

func devOf(st os.FileInfo) uint64 {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(sys.Dev)
	}
	return 0
}

// fsckRange packs the objects of base..head and runs them through index-pack
// --strict into a throwaway quarantine, so kept agent history is checked as
// strictly as the captured tree.
func fsckRange(ctx context.Context, tg *trusted, in Input, head, workDir string) error {
	list, err := tg.run(ctx, nil, "rev-list", "--objects", head, "^"+in.Base)
	if err != nil {
		return err
	}
	var ids strings.Builder
	for _, l := range strings.Split(strings.TrimSpace(list), "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			ids.WriteString(f[0] + "\n")
		}
	}
	pack, err := tg.run(ctx, strings.NewReader(ids.String()), "pack-objects", "--stdout", "-q")
	if err != nil {
		return err
	}
	Q, err := os.MkdirTemp(workDir, "fsck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(Q)
	_ = os.MkdirAll(filepath.Join(Q, "pack"), 0o700)
	tq := *tg
	tq.objDir = Q
	if _, err := tq.run(ctx, strings.NewReader(pack), "index-pack", "--strict", "--stdin"); err != nil {
		return err
	}
	return nil
}

var hexID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

var hex40 = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// otherLogCommits returns the existing commits recorded as the HEAD of another
// worktree or in any reflog other than the run branch's and the run worktree's
// own HEAD log. ok=false means the set could not be established (too many
// entries or an unreadable layout); the caller then squashes.
func otherLogCommits(ctx context.Context, tg *trusted, in Input) ([]string, bool) {
	common := in.Primary.CommonDir
	set := map[string]bool{}
	addLog := func(path string) {
		b, ok := readBig(path, 8<<20)
		if !ok {
			return
		}
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			for _, h := range f[:2] {
				if hex40.MatchString(h) && strings.Trim(h, "0") != "" {
					set[h] = true
				}
			}
		}
	}
	runRef := "refs/heads/" + in.Branch
	// worktree HEADs
	out, err := tg.run(ctx, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, false
	}
	var head, branch string
	flush := func() {
		if head != "" && branch != runRef {
			set[head] = true
		}
		head, branch = "", ""
	}
	for _, l := range strings.Split(out, "\n") {
		switch {
		case l == "":
			flush()
		case strings.HasPrefix(l, "HEAD "):
			head = strings.TrimPrefix(l, "HEAD ")
		case strings.HasPrefix(l, "branch "):
			branch = strings.TrimPrefix(l, "branch ")
		}
	}
	flush()
	// reflogs: the primary's HEAD, every ref except the run branch, every other worktree's HEAD
	addLog(filepath.Join(common, "logs", "HEAD"))
	_ = filepath.WalkDir(filepath.Join(common, "logs", "refs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if rel, _ := filepath.Rel(filepath.Join(common, "logs"), p); filepath.ToSlash(rel) != runRef {
			addLog(p)
		}
		return nil
	})
	wts, _ := filepath.Glob(filepath.Join(common, "worktrees", "*"))
	for _, w := range wts {
		if hb, ok := readBig(filepath.Join(w, "HEAD"), 4096); ok && strings.TrimSpace(string(hb)) == "ref: "+runRef {
			continue // the run's own worktree
		}
		addLog(filepath.Join(w, "logs", "HEAD"))
	}
	if len(set) > 20000 {
		return nil, false
	}
	var in2 strings.Builder
	for h := range set {
		in2.WriteString(h + "\n")
	}
	chk, err := tg.run(ctx, strings.NewReader(in2.String()), "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return nil, false
	}
	var res []string
	for _, l := range strings.Split(chk, "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[1] == "commit" {
			res = append(res, f[0])
		}
	}
	return res, true
}

// readBig reads a regular file by path without following a final symlink.
func readBig(path string, max int64) ([]byte, bool) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	return b, err == nil
}
