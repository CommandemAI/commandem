package expseal

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const maxPatchBytes = 64 << 20

// capturedBytes are the artifacts of one checkout capture. The scan pass
// keeps only their hashes; apply recomputes them and writes the bytes.
type capturedBytes struct {
	local, worktree, untracked []byte
}

type limitBuf struct {
	bytes.Buffer
	max int
}

var errTooBig = errors.New("git output exceeds the capture limit")

func (l *limitBuf) Write(b []byte) (int, error) {
	if l.Len()+len(b) > l.max {
		return 0, errTooBig
	}
	return l.Buffer.Write(b)
}

// git runs a read-only git command with optional locks off, so even a
// probe of a repository that is being inspected cannot rewrite its index.
func git(dir string, max int, args ...string) ([]byte, error) {
	return gitIdx(dir, "", max, args...)
}

// gitIdx is git with GIT_INDEX_FILE pointed at a private copy of the
// checkout's index when idx is set, so nothing git does while probing can
// rewrite the source checkout's own index (measured: a plain `git diff`
// refreshed it even with optional locks off).
func gitIdx(dir, idx string, max int, args ...string) ([]byte, error) {
	full := append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.quotepath=off", "-C", dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat")
	if idx != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+idx)
	}
	out := &limitBuf{max: max}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", args[0], firstLine(msg))
	}
	return out.Bytes(), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (p *plan) probeCheckouts() {
	var wg sync.WaitGroup
	ch := make(chan *checkout)
	for i := 0; i < p.opts.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range ch {
				c.Row, _, _ = p.captureCheckout(c, c.Dropped)
			}
		}()
	}
	for _, c := range p.checks {
		ch <- c
	}
	close(ch)
	wg.Wait()
	sort.Slice(p.checks, func(i, j int) bool { return p.checks[i].Rel < p.checks[j].Rel })
}

func checkoutDirName(rel string) string { return strings.ReplaceAll(rel, "/", "__") }

// hints reads base commit and repo from the unit's own records, falling
// back to the plan cell. Unknown stays empty.
func (p *plan) hints(rel string) (base, baseSrc, repo string) {
	unit := path.Dir(rel)
	for _, name := range []string{"result.json", "sample.json"} {
		b, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(unit), name))
		if err != nil || len(b) > 32<<20 {
			continue
		}
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if base == "" && str(m["base_commit"]) != "" {
			base, baseSrc = str(m["base_commit"]), name
		}
		if repo == "" {
			repo = str(m["repo"])
		}
	}
	for _, c := range p.planCells {
		if c.ID == unit {
			if base == "" && c.BaseCommit != "" {
				base, baseSrc = c.BaseCommit, "plan.json"
			}
			if repo == "" {
				repo = c.Repo
			}
		}
	}
	return
}

func sanitizeURL(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.User != nil && u.Scheme != "" {
		u.User = nil
		return u.String()
	}
	return raw
}

// captureCheckout describes one checkout. When full is false it only reads
// identity (head, remote, base); when true it captures the three kinds of
// state a drop would lose: base..HEAD commits, tracked worktree changes and
// untracked files. Any state it cannot capture sets Row.Problem and the
// caller refuses the seal; there is no partial capture.
func (p *plan) captureCheckout(c *checkout, full bool) (CheckoutRow, *capturedBytes, error) {
	dir := filepath.Join(p.root, filepath.FromSlash(c.Rel))
	row := CheckoutRow{Path: c.Rel, Bytes: c.Bytes, Files: c.Files, KeptWhole: !c.Dropped}
	fail := func(f string, a ...any) (CheckoutRow, *capturedBytes, error) {
		row.Problem = fmt.Sprintf(f, a...)
		return row, nil, errors.New(row.Problem)
	}
	tmp, err := os.MkdirTemp("", "expseal-idx-")
	if err != nil {
		return fail("cannot create a private index directory: %v", err)
	}
	defer os.RemoveAll(tmp)
	idx := filepath.Join(tmp, "index")
	if ip, e := git(dir, 1<<12, "rev-parse", "--git-path", "index"); e == nil {
		src := strings.TrimSpace(string(ip))
		if !filepath.IsAbs(src) {
			src = filepath.Join(dir, src)
		}
		if data, e := os.ReadFile(src); e == nil {
			_ = os.WriteFile(idx, data, 0o600)
		} else {
			return fail("cannot read the checkout index: %v", e)
		}
	}
	g := func(max int, args ...string) ([]byte, error) { return gitIdx(dir, idx, max, args...) }
	headB, err := g(1<<10, "rev-parse", "HEAD")
	if err != nil {
		return fail("cannot read HEAD: %v", err)
	}
	row.HeadCommit = strings.TrimSpace(string(headB))
	if t, err := g(1<<10, "rev-parse", "HEAD^{tree}"); err == nil {
		row.HeadTree = strings.TrimSpace(string(t))
	}
	if s, err := g(1<<10, "rev-parse", "--is-shallow-repository"); err == nil {
		row.Shallow = strings.TrimSpace(string(s)) == "true"
	}
	base, baseSrc, repo := p.hints(c.Rel)
	if u, err := g(1<<12, "config", "--get", "remote.origin.url"); err == nil && strings.TrimSpace(string(u)) != "" {
		row.Remote = &RemoteInfo{URL: sanitizeURL(strings.TrimSpace(string(u))), Source: "checkout origin"}
	} else if repo != "" {
		if strings.Contains(repo, "://") {
			row.Remote = &RemoteInfo{URL: sanitizeURL(repo), Source: "unit record: repo"}
		} else if strings.Count(repo, "/") == 1 {
			row.Remote = &RemoteInfo{URL: "https://github.com/" + repo, Source: "unit record: repo (github assumed)"}
		}
	}
	if !full {
		row.BaseCommit, row.BaseSource = base, baseSrc
		return row, nil, nil
	}
	if row.Remote == nil {
		return fail("no remote URL: the checkout has no origin and no unit record names a repo")
	}
	if base == "" {
		if out, err := g(1<<16, "branch", "-r", "--contains", "HEAD"); err == nil && strings.TrimSpace(string(out)) != "" {
			base, baseSrc = row.HeadCommit, "HEAD is contained in a remote-tracking ref"
		} else {
			return fail("base commit unknown and HEAD is not on any remote-tracking ref: local commits cannot be separated from upstream")
		}
	}
	row.BaseCommit, row.BaseSource = base, baseSrc

	cap := &capturedBytes{}
	row.Local = &PatchInfo{}
	if base != row.HeadCommit {
		if _, err := g(1<<10, "cat-file", "-e", base+"^{commit}"); err != nil {
			return fail("base commit %s is not present in the checkout, so base..HEAD cannot be captured", short(base))
		}
		patch, err := g(maxPatchBytes, "diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", base, row.HeadCommit)
		if err != nil {
			return fail("cannot capture base..HEAD: %v", err)
		}
		cap.local = patch
		row.Local = &PatchInfo{Count: -1, Bytes: len(patch), SHA256: sha(patch)}
		if n, err := g(1<<10, "rev-list", "--count", base+".."+row.HeadCommit); err == nil {
			row.Local.Count, _ = strconv.Atoi(strings.TrimSpace(string(n)))
		}
		if len(patch) > 0 {
			row.Local.Patch = "kept/_checkouts/" + checkoutDirName(c.Rel) + "/local.patch"
		}
		if lg, err := g(1<<16, "log", "--format=%H %s", "-n", "20", base+".."+row.HeadCommit); err == nil {
			row.LocalLog = strings.Split(strings.TrimSpace(string(lg)), "\n")
		}
	}

	wt, err := g(maxPatchBytes, "diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "HEAD")
	if err != nil {
		return fail("cannot capture the worktree diff: %v", err)
	}
	cap.worktree = wt
	row.Worktree = &PatchInfo{Bytes: len(wt)}
	if len(wt) > 0 {
		row.Worktree.Count = 1
		row.Worktree.SHA256 = sha(wt)
		row.Worktree.Patch = "kept/_checkouts/" + checkoutDirName(c.Rel) + "/worktree.patch"
	}

	listing, err := g(1<<26, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return fail("cannot list untracked files: %v", err)
	}
	var names []string
	for _, n := range strings.Split(string(listing), "\x00") {
		if n != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	row.Untracked = &ArchiveInfo{Count: len(names)}
	var untrackedList strings.Builder
	if len(names) > 0 {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		var total int64
		for _, n := range names {
			if strings.HasSuffix(n, "/") {
				return fail("untracked nested repository %s cannot be captured", n)
			}
			for _, part := range strings.Split(n, "/") {
				if IsCredentialShaped(part) {
					return fail("untracked credential-shaped path %s is never copied, so the checkout cannot be captured", n)
				}
			}
			abs := filepath.Join(dir, filepath.FromSlash(n))
			fi, err := os.Lstat(abs)
			if err != nil {
				return fail("untracked file %s: %v", n, err)
			}
			hdr := &tar.Header{Name: n, Mode: int64(fi.Mode().Perm())}
			switch {
			case fi.Mode().IsRegular():
				total += fi.Size()
				if total > p.opts.UntrackedCap {
					return fail("untracked files exceed the %s cap (no override)", human(p.opts.UntrackedCap))
				}
				data, err := os.ReadFile(abs)
				if err != nil {
					return fail("untracked file %s: %v", n, err)
				}
				hdr.Size, hdr.Typeflag = int64(len(data)), tar.TypeReg
				if tw.WriteHeader(hdr) != nil {
					return fail("tar header for %s", n)
				}
				_, _ = tw.Write(data)
				fmt.Fprintf(&untrackedList, "%s\t%s\n", n, sha(data))
			case fi.Mode()&os.ModeSymlink != 0:
				target, err := os.Readlink(abs)
				if err != nil {
					return fail("untracked symlink %s: %v", n, err)
				}
				hdr.Typeflag, hdr.Linkname = tar.TypeSymlink, target
				if tw.WriteHeader(hdr) != nil {
					return fail("tar header for %s", n)
				}
				fmt.Fprintf(&untrackedList, "%s\t->%s\n", n, target)
			default:
				return fail("untracked %s is not a regular file", n)
			}
		}
		if tw.Close() != nil || gz.Close() != nil {
			return fail("cannot finish the untracked archive")
		}
		cap.untracked = buf.Bytes()
		row.Untracked.Bytes = total
		row.Untracked.SHA256 = sha(cap.untracked)
		row.Untracked.Archive = "kept/_checkouts/" + checkoutDirName(c.Rel) + "/untracked.tar.gz"
	}
	ig := 0
	if out, err := g(1<<26, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory"); err == nil {
		ig = strings.Count(string(out), "\x00")
	}
	row.Ignored = &IgnoredInfo{Entries: ig, Captured: false}
	row.StateSHA256 = sha([]byte(row.HeadCommit + "\n" + sha(cap.worktree) + "\n" + sha([]byte(untrackedList.String()))))
	return row, cap, nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
