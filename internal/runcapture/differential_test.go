package runcapture

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gitbin"
)

// The differential table (batch-20 re-check 2): for each repository shape, the
// tree the capture commits must equal the tree the owner's own
// `git add -A && git commit` produces in the same worktree, or the capture must
// be refused with a reason, or (one documented shape) the difference must be
// the recorded not-captured path. A silently different tree fails the test.

func dOwnerGit(home, dir string, args ...string) (string, error) {
	// The comparison arm represents the owner's Git, outside the agent shim.
	git, err := gitbin.Path()
	if err != nil {
		return "", err
	}
	c := exec.Command(git, append([]string{"-C", dir, "-c", "user.name=o", "-c", "user.email=o@l", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)...)
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "HOME=") || strings.HasPrefix(e, "GIT_CONFIG_GLOBAL=") || strings.HasPrefix(e, "XDG_CONFIG_HOME=") {
			continue
		}
		env = append(env, e)
	}
	c.Env = append(env, "HOME="+home, "GIT_CONFIG_NOSYSTEM=1")
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func dMust(t *testing.T, home, dir string, args ...string) string {
	t.Helper()
	o, err := dOwnerGit(home, dir, args...)
	if err != nil {
		t.Fatalf("owner git %v: %v\n%s", args, err, o)
	}
	return o
}

// dSettle makes the worktree index non-racy, as a real checkout older than a
// second is (git re-cleans racily-clean entries for the owner too).
func dSettle(t *testing.T, home, tree string) {
	t.Helper()
	idx := dMust(t, home, tree, "rev-parse", "--path-format=absolute", "--git-path", "index")
	ft := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(idx, ft, ft)
}

func dHome(t *testing.T) string {
	h, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", h)
	return h
}

func dWrite(dir, rel, body string) {
	p := filepath.Join(dir, rel)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(body), 0o644)
}

func dIdx(t *testing.T, h, tree string) string {
	return dMust(t, h, tree, "rev-parse", "--path-format=absolute", "--git-path", "index")
}

// dPatch rewrites the index bytes and fixes (or breaks) the trailing SHA-1.
func dPatch(t *testing.T, idx string, fn func(b []byte) []byte, fixSum bool) {
	t.Helper()
	b, err := os.ReadFile(idx)
	if err != nil {
		t.Fatal(err)
	}
	body := fn(append([]byte{}, b[:len(b)-20]...))
	sum := sha1.Sum(body)
	if !fixSum {
		sum[0] ^= 0xff
	}
	if err := os.WriteFile(idx, append(body, sum[:]...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func dUnmerged(t *testing.T, h string, f *fx) {
	t.Helper()
	hash := func(body string) string {
		p := filepath.Join(filepath.Dir(f.tree), "blob.tmp")
		_ = os.WriteFile(p, []byte(body), 0o644)
		return strings.TrimSpace(dMust(t, h, f.tree, "hash-object", "-w", p))
	}
	info := fmt.Sprintf("100644 %s 1\tc.txt\n100644 %s 2\tc.txt\n100644 %s 3\tc.txt\n", hash("one\n"), hash("two\n"), hash("three\n"))
	c := exec.Command("git", "-C", f.tree, "update-index", "--index-info")
	c.Env = append(os.Environ(), "HOME="+h, "GIT_CONFIG_NOSYSTEM=1")
	c.Stdin = strings.NewReader(info)
	if o, err := c.CombinedOutput(); err != nil {
		t.Fatalf("index-info: %v %s", err, o)
	}
	f.write(t, "c.txt", "<<<<<<< conflict left by the agent\n")
}

// dSparse is a sparse primary (cone or legacy) and a linked run worktree.
func dSparse(t *testing.T, h string, cone bool) *fx { return dSparseX(t, h, cone, false) }

// dSparseX is dSparse, optionally with a sparse INDEX (sparse directory entries).
func dSparseX(t *testing.T, h string, cone, sparseIndex bool) *fx {
	f := newFx(t, func(r string) {
		dWrite(r, "keep/k.txt", "k\n")
		dWrite(r, "other/o.txt", "o\n")
		dWrite(r, "other/p.txt", "p\n")
		g(t, r, "add", "-A")
	})
	if cone {
		args := []string{"sparse-checkout", "set", "--cone"}
		if sparseIndex {
			args = append(args, "--sparse-index")
		}
		dMust(t, h, f.repo, append(args, "keep")...)
	} else {
		dMust(t, h, f.repo, "config", "core.sparseCheckout", "true")
		dWrite(f.repo, ".git/info/sparse-checkout", "/keep/\n/a.txt\n")
		dMust(t, h, f.repo, "read-tree", "-mu", "HEAD")
	}
	tree2 := filepath.Join(filepath.Dir(f.repo), "tree2")
	dMust(t, h, f.repo, "worktree", "add", "-q", "-b", "polaris/s/work", tree2)
	tree2, _ = filepath.EvalSymlinks(tree2)
	f.tree, f.branch = tree2, "polaris/s/work"
	f.in.TreeDir, f.in.Branch = tree2, "polaris/s/work"
	return f
}

// dCrafted builds a worktree whose index has had `from` replaced by `to`.
func dCrafted(from, to string, assumeUnchanged bool) func(t *testing.T, h string) *fx {
	return func(t *testing.T, h string) *fx {
		f := newFx(t, func(r string) { dDirty(r, from); g(t, r, "add", "-A") })
		dWrite(filepath.Dir(f.tree), "evil", "OUTSIDE THE TREE\n")
		if assumeUnchanged {
			dMust(t, h, f.tree, "update-index", "--assume-unchanged", from)
		}
		f.write(t, "n.txt", "n\n")
		dPatch(t, dIdx(t, h, f.tree), func(b []byte) []byte {
			if !bytes.Contains(b, []byte(from)) {
				t.Fatal("path not found in index")
			}
			return bytes.Replace(b, []byte(from), []byte(to), 1)
		}, true)
		return f
	}
}

func dDirty(r, rel string) { dWrite(r, rel, "x\n") }

const (
	wantIdentical = "identical"
	wantRefused   = "refused"
	wantNotCapt   = "not-captured"
	// wantIdenticalNotCapt: the tree is the owner's, and the path is also
	// recorded as not captured (a dirty submodule: the gitlink is the same, the
	// edit inside it is not imported).
	wantIdenticalNotCapt = "identical+not-captured"
)

type shape struct {
	name   string
	want   string
	reason string // for refused: a substring of the reason; for not-captured: the path
	build  func(t *testing.T, h string) *fx
}

// Snapshot the actual worktree before a temporarily accepted policy refusal.
// This checks every path, regular-file byte, symlink target and mode, including
// nested metadata. It runs before the owner's comparison command can change an
// index. Reading a refused result must not silently discard or rewrite work.
type dCaptureRefusalEntry struct {
	mode   os.FileMode
	target string
	digest [sha256.Size]byte
}

func dCaptureRefusalTree(t *testing.T, tree string) map[string]dCaptureRefusalEntry {
	t.Helper()
	state := make(map[string]dCaptureRefusalEntry)
	err := filepath.WalkDir(tree, func(path string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(tree, path)
		if err != nil {
			return err
		}
		entry := dCaptureRefusalEntry{mode: info.Mode()}
		switch {
		case info.IsDir():
		case info.Mode()&os.ModeSymlink != 0:
			entry.target, err = os.Readlink(path)
			if err != nil {
				return err
			}
		case info.Mode().IsRegular():
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			hash := sha256.New()
			_, readErr := io.Copy(hash, file)
			closeErr := file.Close()
			if readErr != nil {
				return readErr
			}
			if closeErr != nil {
				return closeErr
			}
			copy(entry.digest[:], hash.Sum(nil))
		default:
			return fmt.Errorf("unsupported fixture path type for %s: %v", rel, info.Mode())
		}
		state[rel] = entry
		return nil
	})
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: snapshot retained worktree: %v", err)
	}
	return state
}

// dTemporaryChildCauseMatches keeps unrelated refresh failures outside the
// temporary no-child availability exception.
func dTemporaryChildCauseMatches(err error, causes ...string) bool {
	if len(causes) == 0 || !errors.Is(err, ErrInvalidCapture) || !errors.Is(err, ErrCaptureNeedsChildProcess) || strings.Contains(err.Error(), "exit status") {
		return false
	}
	for _, cause := range causes {
		if strings.Contains(err.Error(), cause) {
			return true
		}
	}
	return false
}

// Every LFS row can be refused in either witnessed confined phase: while staging
// (git add) or while refreshing the index (git update-index). Delivered main saw
// both phases for "lfs install --local" in 20 unchanged runs (17 add, 3 refresh);
// the other LFS rows run the same code and may land in either phase too.
const (
	lfsAddCause     = `git add requires the clean filter "lfs" to start another process;`
	lfsRefreshCause = `git update-index requires the clean filter "lfs" to start another process;`
)

// temporaryChildCauses is the set of permitted refusal causes for a fixture row.
func temporaryChildCauses(name, cause string) []string {
	causes := []string{cause}
	if strings.Contains(cause, `filter "lfs"`) {
		for _, c := range []string{lfsAddCause, lfsRefreshCause} {
			if c != cause {
				causes = append(causes, c)
			}
		}
	}
	return causes
}

func dAssertTemporaryChildRefusal(t *testing.T, f *fx, beforeRef string, beforeTree map[string]dCaptureRefusalEntry, res Result, err error, causes ...string) {
	t.Helper()
	if !errors.Is(err, ErrInvalidCapture) || !errors.Is(err, ErrCaptureNeedsChildProcess) {
		t.Fatalf("only the typed child-process policy refusal is temporarily allowed: %v", err)
	}
	msg := err.Error()
	if !dTemporaryChildCauseMatches(err, causes...) {
		t.Fatalf("the temporary refusal must name a permitted phase and exact filter/helper requirement %q: %v", causes, err)
	}
	for _, required := range []string{
		"capture does not allow child processes or alternate executables",
		"Capture refused and worktree kept.",
		"Inspect or commit the worktree changes with your own Git, or bring reviewed changes in by hand",
	} {
		if !strings.Contains(msg, required) {
			t.Fatalf("the policy refusal must explain retained work and manual recovery (%q): %v", required, err)
		}
	}
	if res.Changed || res.Tip != "" {
		t.Fatalf("a refused capture cannot claim a published result: %+v", res)
	}
	if got := f.ref(t); got != beforeRef {
		t.Fatalf("a refused capture moved the branch: %s -> %s", beforeRef, got)
	}
	afterTree := dCaptureRefusalTree(t, f.tree)
	for path, before := range beforeTree {
		if after, ok := afterTree[path]; !ok || after != before {
			t.Fatalf("a refused capture failed to retain worktree path %q unchanged: before=%+v after=%+v present=%v", path, before, after, ok)
		}
	}
	for path := range afterTree {
		if _, ok := beforeTree[path]; !ok {
			t.Fatalf("a refused capture added an unexpected worktree path %q", path)
		}
	}
}

func TestDifferentialCaptureEqualsOwnersGitAdd(t *testing.T) {
	need(t)
	lfsCfg := "[filter \"lfs\"]\n\tclean = git-lfs clean -- %f\n\tsmudge = git-lfs smudge -- %f\n\tprocess = git-lfs filter-process\n\trequired = true\n"
	_, haveLFS := exec.LookPath("git-lfs")
	lfsShape := func(name string, global bool) shape {
		return shape{name, wantIdentical, "", func(t *testing.T, h string) *fx {
			if haveLFS != nil {
				t.Skip("git-lfs is not installed")
			}
			if global {
				_ = os.WriteFile(filepath.Join(h, ".gitconfig"), []byte(lfsCfg), 0o644)
			}
			f := newFx(t, func(r string) {
				if !global {
					dMust(t, h, r, "lfs", "install", "--local")
				}
				dWrite(r, ".gitattributes", "*.bin filter=lfs diff=lfs merge=lfs -text\n")
				dWrite(r, "big.bin", "BIGCONTENT-untouched\n")
				dWrite(r, "mod.bin", "to be modified\n")
				dMust(t, h, r, "add", "-A")
			})
			dWrite(f.tree, "big.bin", "BIGCONTENT-untouched\n")
			dWrite(f.tree, "mod.bin", "to be modified\n")
			dSettle(t, h, f.tree)
			f.write(t, "mod.bin", "modified by the agent, longer\n")
			f.write(t, "new.bin", "new lfs object\n")
			return f
		}}
	}
	ignShape := func(name string, xdg bool, agent func(t *testing.T, f *fx, h string)) shape {
		return shape{name, wantIdentical, "", func(t *testing.T, h string) *fx {
			if xdg {
				dWrite(h, ".config/git/ignore", "*.globalignored\n.DS_Store\n")
			} else {
				dWrite(h, ".gitconfig", "[core]\n\texcludesFile = ~/gi\n")
				dWrite(h, "gi", "*.globalignored\n.DS_Store\n")
			}
			f := newFx(t, func(r string) {
				dWrite(r, ".gitignore", "*.log\nbuild/\n")
				dWrite(r, ".git/info/exclude", "*.infoexcluded\n")
				dWrite(r, "sub/.gitignore", "*.tmp\n!keep.log\n")
				dWrite(r, "tracked.log", "tracked though ignored\n")
				dWrite(r, "sub/s.txt", "s\n")
				g(t, r, "add", "-A")
				g(t, r, "add", "-f", "tracked.log")
			})
			f.in.RunStart = time.Now().Add(-time.Minute)
			for _, n := range []string{"a.globalignored", ".DS_Store", "new.log", "c.infoexcluded", "ok.txt", "sub/x.tmp", "sub/keep.log", "build/out.o", "sub/.DS_Store"} {
				f.write(t, n, "x\n")
			}
			f.write(t, "tracked.log", "tracked, modified by agent\n")
			if agent != nil {
				agent(t, f, h)
			}
			return f
		}}
	}
	sparseShape := func(name string, cone bool) shape {
		return shape{name, wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, "keep/k.txt", "k\n")
				dWrite(r, "other/o.txt", "o\n")
				dWrite(r, "other/p.txt", "p\n")
				g(t, r, "add", "-A")
			})
			if cone {
				dMust(t, h, f.repo, "sparse-checkout", "set", "--cone", "keep")
			} else {
				dMust(t, h, f.repo, "config", "core.sparseCheckout", "true")
				dWrite(f.repo, ".git/info/sparse-checkout", "/keep/\n/a.txt\n")
				dMust(t, h, f.repo, "read-tree", "-mu", "HEAD")
			}
			tree2 := filepath.Join(filepath.Dir(f.repo), "tree2")
			dMust(t, h, f.repo, "worktree", "add", "-q", "-b", "polaris/s/work", tree2)
			tree2, _ = filepath.EvalSymlinks(tree2)
			if _, err := os.Stat(filepath.Join(tree2, "other/o.txt")); err == nil {
				t.Fatal("fixture: the new worktree did not inherit the sparse checkout")
			}
			f.tree, f.branch = tree2, "polaris/s/work"
			f.in.TreeDir, f.in.Branch = tree2, "polaris/s/work"
			f.write(t, "keep/new.txt", "agent\n")
			return f
		}}
	}
	shapes := []shape{
		{"plain + delete + empty dir", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "d/x.txt", "x\n"); dWrite(r, "del.txt", "d\n"); g(t, r, "add", "-A") })
			f.write(t, "a.txt", "edited\n")
			f.write(t, "b.txt", "new\n")
			f.write(t, "d/n/c.txt", "c\n")
			_ = os.Remove(filepath.Join(f.tree, "del.txt"))
			_ = os.MkdirAll(filepath.Join(f.tree, "emptydir"), 0o755)
			return f
		}},
		{"repo-local tr filter, touched + untouched", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := cryptRepo(t, "crypt")
			dSettle(t, h, f.tree)
			f.write(t, "touched.sec", "new content\n")
			f.write(t, "new.sec", "brand new\n")
			return f
		}},
		{"non-deterministic clean filter, untouched file", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				g(t, r, "config", "filter.nd.clean", "cat; echo $$")
				g(t, r, "config", "filter.nd.smudge", "sed '$d'")
				dWrite(r, ".gitattributes", "*.nd filter=nd\n")
				dWrite(r, "u.nd", "hello\n")
				g(t, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"stateful clean filter (key/version change), untouched file", wantIdentical, "", func(t *testing.T, h string) *fx {
			aux, _ := filepath.EvalSymlinks(t.TempDir())
			st := filepath.Join(aux, "state")
			_ = os.WriteFile(st, []byte("v1\n"), 0o644)
			f := newFx(t, func(r string) {
				g(t, r, "config", "filter.st.clean", "cat; cat "+st)
				g(t, r, "config", "filter.st.smudge", "sed '$d'")
				dWrite(r, ".gitattributes", "*.st filter=st\n")
				dWrite(r, "u.st", "hello\n")
				g(t, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			_ = os.WriteFile(st, []byte("v2\n"), 0o644)
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		lfsShape("lfs global config + pre-existing object", true),
		lfsShape("lfs install --local", false),
		{"lfs attribute, no driver anywhere", wantRefused, "lfs", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, ".gitattributes", "*.bin filter=lfs -text\n")
				dWrite(r, "big.bin", "x\n")
				g(t, r, "add", "-A")
			})
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"lfs driver set, its binary missing (not required)", wantRefused, "filter", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, ".gitattributes", "*.bin filter=lfs -text\n")
				dWrite(r, "big.bin", "x\n")
				g(t, r, "add", "-A")
			})
			g(t, f.repo, "config", "filter.lfs.clean", "git-lfs-not-installed clean -- %f")
			dSettle(t, h, f.tree)
			f.write(t, "n.bin", "new one\n")
			return f
		}},
		{"clean filter needs ~ (HOME), not required", wantRefused, "filter", func(t *testing.T, h string) *fx {
			dWrite(h, "bin/myclean", "#!/bin/sh\ntr a-z A-Z\n")
			_ = os.Chmod(filepath.Join(h, "bin/myclean"), 0o755)
			f := newFx(t, func(r string) {
				g(t, r, "config", "filter.hm.clean", "~/bin/myclean")
				dWrite(r, ".gitattributes", "*.hm filter=hm\n")
				dWrite(r, "u.hm", "hello\n")
				dMust(t, h, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			f.write(t, "n.hm", "new one\n")
			return f
		}},
		{"clean filter with a key under a denied dir, not required", wantRefused, "filter", func(t *testing.T, h string) *fx {
			dWrite(h, ".gnupg/key", "K\n")
			f := newFx(t, func(r string) {
				g(t, r, "config", "filter.enc.clean", "sh -c '(cat; cat "+filepath.Join(h, ".gnupg/key")+")'")
				dWrite(r, ".gitattributes", "*.enc filter=enc\n")
				dWrite(r, "u.enc", "hello\n")
				dMust(t, h, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			f.write(t, "n.enc", "new secret\n")
			return f
		}},
		ignShape("ignores: excludesFile, info/exclude, nested, tracked-ignored", false, nil),
		ignShape("ignores: default ~/.config/git/ignore", true, nil),
		ignShape("agent git add -f of an ignored file (staged)", false, func(t *testing.T, f *fx, h string) {
			f.write(t, "forced.log", "forced\n")
			dMust(t, h, f.tree, "add", "-f", "forced.log")
		}),
		ignShape("agent git add -f of an ignored file + commit", false, func(t *testing.T, f *fx, h string) {
			f.write(t, "forced.log", "forced\n")
			dMust(t, h, f.tree, "add", "-f", "forced.log")
			dMust(t, h, f.tree, "commit", "-qm", "agent: add generated file")
		}),
		{"agent git rm --cached + ignore + commit", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "gen.txt", "generated\n"); g(t, r, "add", "-A") })
			f.in.RunStart = time.Now().Add(-time.Minute)
			dWrite(f.tree, ".gitignore", "gen.txt\n")
			dMust(t, h, f.tree, "rm", "-q", "--cached", "gen.txt")
			dMust(t, h, f.tree, "add", ".gitignore")
			dMust(t, h, f.tree, "commit", "-qm", "agent: untrack generated file")
			return f
		}},
		{"case-only rename on the filesystem", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			_ = os.Rename(filepath.Join(f.tree, "a.txt"), filepath.Join(f.tree, "tmp.txt"))
			_ = os.Rename(filepath.Join(f.tree, "tmp.txt"), filepath.Join(f.tree, "A.txt"))
			return f
		}},
		{"case-only rename with git mv (staged)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dMust(t, h, f.tree, "mv", "a.txt", "A.txt")
			return f
		}},
		{"unicode: NFC base, NFD new file", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "café.txt", "nfc\n"); g(t, r, "add", "-A") })
			f.write(t, "naïve.txt", "new NFD-named\n")
			f.write(t, "café.txt", "nfc edited\n")
			return f
		}},
		{"unicode: NFD name in the base tree (precompose=false)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				g(t, r, "config", "core.precomposeunicode", "false")
				dWrite(r, "café.txt", "nfd\n")
				g(t, r, "add", "-A")
			})
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"unicode: NFD base tree, precompose=true now", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				g(t, r, "config", "core.precomposeunicode", "false")
				dWrite(r, "café.txt", "nfd\n")
				g(t, r, "add", "-A")
			})
			g(t, f.repo, "config", "core.precomposeunicode", "true")
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"chmod +x, symlinks, file<->dir, delete", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, "f1", "f1\n")
				dWrite(r, "f2", "f2\n")
				dWrite(r, "d/y", "y\n")
				dWrite(r, "d/z", "z\n")
				dWrite(r, "gone.txt", "g\n")
				g(t, r, "add", "-A")
			})
			_ = os.Chmod(filepath.Join(f.tree, "a.txt"), 0o755)
			_ = os.Symlink("a.txt", filepath.Join(f.tree, "link"))
			_ = os.Symlink("/etc/hosts", filepath.Join(f.tree, "abs"))
			_ = os.Remove(filepath.Join(f.tree, "f1"))
			_ = os.Symlink("a.txt", filepath.Join(f.tree, "f1"))
			_ = os.Remove(filepath.Join(f.tree, "f2"))
			dWrite(f.tree, "f2/x", "x\n")
			_ = os.RemoveAll(filepath.Join(f.tree, "d"))
			dWrite(f.tree, "d", "now a file\n")
			_ = os.Remove(filepath.Join(f.tree, "gone.txt"))
			return f
		}},
		{"core.filemode=false + chmod", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { g(t, r, "config", "core.filemode", "false") })
			_ = os.Chmod(filepath.Join(f.tree, "a.txt"), 0o755)
			dWrite(f.tree, "run.sh", "#!/bin/sh\n")
			_ = os.Chmod(filepath.Join(f.tree, "run.sh"), 0o755)
			return f
		}},
		{"agent update-index --chmod=+x (index only)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dMust(t, h, f.tree, "update-index", "--chmod=+x", "a.txt")
			return f
		}},
		{"core.symlinks=false + new symlink", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { g(t, r, "config", "core.symlinks", "false") })
			_ = os.Symlink("a.txt", filepath.Join(f.tree, "link"))
			return f
		}},
		{"core.autocrlf=true (repo)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				g(t, r, "config", "core.autocrlf", "true")
				dWrite(r, "lf.txt", "one\ntwo\n")
				g(t, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			f.write(t, "new.txt", "crlf\r\nfile\r\n")
			f.write(t, "a.txt", "edited\r\nnow\r\n")
			return f
		}},
		{"core.autocrlf=input (global)", wantIdentical, "", func(t *testing.T, h string) *fx {
			dWrite(h, ".gitconfig", "[core]\n\tautocrlf = input\n")
			f := newFx(t, nil)
			dSettle(t, h, f.tree)
			f.write(t, "new.txt", "crlf\r\nfile\r\n")
			return f
		}},
		{"eol=crlf attribute", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, ".gitattributes", "*.txt text eol=crlf\n*.bin -text\n")
				dWrite(r, "lf.txt", "one\ntwo\n")
				g(t, r, "add", "-A")
			})
			dSettle(t, h, f.tree)
			f.write(t, "new.txt", "crlf\r\nfile\r\n")
			f.write(t, "raw.bin", "crlf\r\nfile\r\n")
			return f
		}},
		{"CRLF blob in the base + `* text`, untouched", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, "legacy.txt", "crlf\r\nin the blob\r\n")
				g(t, r, "add", "-A")
				dWrite(r, ".gitattributes", "* text\n")
				g(t, r, "add", ".gitattributes")
			})
			dSettle(t, h, f.tree)
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"submodule untouched (populated and unpopulated)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f, _ := submoduleFx(t)
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"submodule dirty", wantIdenticalNotCapt, "vend", func(t *testing.T, h string) *fx {
			f, _ := submoduleFx(t)
			dWrite(f.tree, "vend/l", "dirty\n")
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		// The one shape where the tree differs ON PURPOSE: the owner's commit would
		// record the submodule's new gitlink; the capture keeps the base gitlink and
		// records the path as not captured (the run is then failed-for-review with a
		// plain message and its worktree kept).
		{"submodule HEAD moved", wantNotCapt, "vend", func(t *testing.T, h string) *fx {
			f, _ := submoduleFx(t)
			dWrite(f.tree, "vend/l", "moved\n")
			g(t, filepath.Join(f.tree, "vend"), "commit", "-qam", "inner")
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		sparseShape("sparse-checkout (cone) primary", true),
		sparseShape("sparse-checkout (legacy config) primary", false),
		{"skip-worktree entry, file absent", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "local.cfg", "base\n"); g(t, r, "add", "-A") })
			dMust(t, h, f.tree, "update-index", "--skip-worktree", "local.cfg")
			_ = os.Remove(filepath.Join(f.tree, "local.cfg"))
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"assume-unchanged entry, file modified", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "local.cfg", "base\n"); g(t, r, "add", "-A") })
			dMust(t, h, f.tree, "update-index", "--assume-unchanged", "local.cfg")
			f.write(t, "local.cfg", "locally modified, longer\n")
			f.write(t, "ok.txt", "ok\n")
			return f
		}},
		{"tracked .env.example (tree in TMP)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) {
				dWrite(r, ".env.example", "KEY=\n")
				dWrite(r, "cfg/.env.sample", "K=\n")
				dWrite(r, ".env", "SECRET=1\n")
				dWrite(r, ".gitignore", ".env\n")
				g(t, r, "add", "-A")
			})
			f.write(t, ".env.example", "KEY=\nNEW=\n")
			f.write(t, ".env", "AGENT=1\n")
			return f
		}},
		{"tracked .env.example, worktree inside the primary", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, ".env.example", "KEY=\n"); g(t, r, "add", "-A") })
			tree2 := filepath.Join(f.repo, ".worktrees", "w")
			dMust(t, h, f.repo, "worktree", "add", "-q", "-b", "polaris/e/work", tree2)
			tree2, _ = filepath.EvalSymlinks(tree2)
			f.tree, f.branch = tree2, "polaris/e/work"
			f.in.TreeDir, f.in.Branch = tree2, "polaris/e/work"
			f.write(t, ".env.example", "KEY=\nNEW=\n")
			return f
		}},
	}

	forced := func(t *testing.T, h string, f *fx) {
		f.write(t, "x.log", "forced\n")
		dMust(t, h, f.tree, "add", "-f", "x.log")
	}
	logIgnored := func(r string) { dWrite(r, ".gitignore", "*.log\n"); g(t, r, "add", "-A") }
	shapes = append(shapes,
		shape{"sparse: agent widens its own worktree (sparse-checkout add) and edits", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, true)
			dMust(t, h, f.tree, "sparse-checkout", "add", "other")
			f.write(t, "other/o.txt", "EDITED by agent\n")
			f.write(t, "other/new.txt", "new\n")
			return f
		}},
		shape{"sparse: agent disables sparse checkout and edits", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, true)
			dMust(t, h, f.tree, "sparse-checkout", "disable")
			f.write(t, "other/o.txt", "EDITED by agent\n")
			f.write(t, "other/new.txt", "new out of cone\n")
			return f
		}},
		shape{"sparse: legacy primary, agent widens its own worktree", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, false)
			dMust(t, h, f.tree, "sparse-checkout", "disable")
			f.write(t, "other/o.txt", "EDITED by agent\n")
			return f
		}},
		// git add -A skips an out-of-cone path and exits 1: the owner's git is loud
		// here, so the capture records each path as not captured.
		shape{"sparse: agent writes an out-of-cone file", wantIdenticalNotCapt, "other/new.txt", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, true)
			f.write(t, "keep/in.txt", "in\n")
			f.write(t, "other/new.txt", "new\n")
			return f
		}},
		shape{"split index: owner core.splitIndex=true, staged add -f", wantIdentical, "", func(t *testing.T, h string) *fx {
			dWrite(h, ".gitconfig", "[core]\n\tsplitIndex = true\n")
			f := newFx(t, logIgnored)
			forced(t, h, f)
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"split index: agent update-index --split-index, staged add -f", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, logIgnored)
			dMust(t, h, f.tree, "update-index", "--split-index")
			forced(t, h, f)
			return f
		}},
		shape{"split index: agent rm --cached, uncommitted", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "gen.txt", "gen\n"); g(t, r, "add", "-A") })
			dMust(t, h, f.tree, "update-index", "--split-index")
			dMust(t, h, f.tree, "rm", "-q", "--cached", "gen.txt")
			f.write(t, ".gitignore", "gen.txt\n")
			return f
		}},
		shape{"split index + sparse cone primary", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, true)
			dMust(t, h, f.tree, "update-index", "--split-index")
			f.write(t, "keep/new.txt", "agent\n")
			return f
		}},
		shape{"unmerged stages 1-3 (file present)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dUnmerged(t, h, f)
			return f
		}},
		shape{"unmerged stages 1-3 (file absent)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dUnmerged(t, h, f)
			_ = os.Remove(filepath.Join(f.tree, "c.txt"))
			return f
		}},
		shape{"unmerged + staged add -f ignored", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, logIgnored)
			forced(t, h, f)
			dUnmerged(t, h, f)
			return f
		}},
		shape{"unmerged + sparse cone primary", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparse(t, h, true)
			dUnmerged(t, h, f)
			return f
		}},
		shape{"mid-merge state (MERGE_HEAD, CHERRY_PICK_HEAD, rebase-merge)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			gd := filepath.Dir(dIdx(t, h, f.tree))
			_ = os.WriteFile(filepath.Join(gd, "MERGE_HEAD"), []byte(f.base+"\n"), 0o644)
			_ = os.WriteFile(filepath.Join(gd, "CHERRY_PICK_HEAD"), []byte(f.base+"\n"), 0o644)
			_ = os.MkdirAll(filepath.Join(gd, "rebase-merge"), 0o755)
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"new gitlink the agent added", wantNotCapt, "nested", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			n := filepath.Join(f.tree, "nested")
			_ = os.MkdirAll(n, 0o755)
			g(t, n, "init", "-q")
			dWrite(n, "x.txt", "x\n")
			g(t, n, "add", "-A")
			g(t, n, "commit", "-qm", "n")
			dMust(t, h, f.tree, "add", "nested")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"owner-only blob staged by cacheinfo", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dWrite(f.repo, "secret.txt", "OWNER SECRET on another branch\n")
			oid := dMust(t, h, f.repo, "hash-object", "-w", "secret.txt")
			_ = os.Remove(filepath.Join(f.repo, "secret.txt"))
			dMust(t, h, f.tree, "update-index", "--add", "--cacheinfo", "100644,"+oid+",stolen.txt")
			dMust(t, h, f.tree, "update-index", "--skip-worktree", "stolen.txt")
			return f
		}},
		shape{"index version 4", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "d/e/f.txt", "f\n"); g(t, r, "add", "-A") })
			dMust(t, h, f.tree, "update-index", "--index-version", "4")
			f.write(t, "d/e/g.txt", "g\n")
			return f
		}},
		shape{"intent-to-add present and deleted", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			f.write(t, "n1.txt", "n1\n")
			f.write(t, "n2.txt", "n2\n")
			dMust(t, h, f.tree, "add", "-N", "n1.txt", "n2.txt")
			_ = os.Remove(filepath.Join(f.tree, "n2.txt"))
			return f
		}},
		// Refusals: the owner's own git fails (or the index is hostile); the
		// capture refuses with a plain reason, never a fallback.
		shape{"index: missing file", wantRefused, "index", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			f.write(t, "n.txt", "n\n")
			_ = os.Remove(dIdx(t, h, f.tree))
			return f
		}},
		shape{"index: garbage", wantRefused, "cannot read the run worktree's index", func(t *testing.T, h string) *fx {
			f := newFx(t, logIgnored)
			forced(t, h, f)
			_ = os.WriteFile(dIdx(t, h, f.tree), []byte("not an index at all"), 0o644)
			return f
		}},
		shape{"index: symlink to a copy of itself", wantRefused, "index cannot be used", func(t *testing.T, h string) *fx {
			f := newFx(t, logIgnored)
			forced(t, h, f)
			idx := dIdx(t, h, f.tree)
			_ = os.Rename(idx, idx+".real")
			_ = os.Symlink(idx+".real", idx)
			return f
		}},
		shape{"index: unknown required extension", wantRefused, "cannot read the run worktree's index", func(t *testing.T, h string) *fx {
			f := newFx(t, logIgnored)
			forced(t, h, f)
			dPatch(t, dIdx(t, h, f.tree), func(b []byte) []byte { return append(b, []byte("zzzz\x00\x00\x00\x04abcd")...) }, true)
			return f
		}},
		shape{"index: absurd entry count", wantRefused, "cannot read the run worktree's index", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			f.write(t, "n.txt", "n\n")
			dPatch(t, dIdx(t, h, f.tree), func(b []byte) []byte { binary.BigEndian.PutUint32(b[8:], 0xFFFFFFF0); return b }, true)
			return f
		}},
		shape{"index: path inside .git (assume-unchanged)", wantRefused, ".git", dCrafted("+git/hk", ".git/hk", true)},
		shape{"index: path with .. (assume-unchanged)", wantRefused, "..", dCrafted("+./evil", "../evil", true)},
		shape{"index: absolute path (assume-unchanged)", wantRefused, "outside the repository", dCrafted("+abs/x", "/abs/x", true)},
		shape{"index: duplicate entries", wantRefused, "same path twice", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "b1.txt", "1\n"); dWrite(r, "b2.txt", "2\n"); g(t, r, "add", "-A") })
			f.write(t, "n.txt", "n\n")
			dPatch(t, dIdx(t, h, f.tree), func(b []byte) []byte { return bytes.Replace(b, []byte("b1.txt"), []byte("b2.txt"), 1) }, true)
			return f
		}},
		shape{"index: entry whose blob does not exist", wantRefused, "does not exist", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			dMust(t, h, f.tree, "update-index", "--add", "--cacheinfo", "100644,deadbeefdeadbeefdeadbeefdeadbeefdeadbeef,ghost.txt")
			dMust(t, h, f.tree, "update-index", "--skip-worktree", "ghost.txt")
			f.write(t, "n.txt", "n\n")
			return f
		}},
	)

	// worktreeCfg writes the run worktree's own config.worktree (what
	// `git config --worktree` writes when extensions.worktreeConfig is on).
	worktreeCfg := func(t *testing.T, h string, f *fx, kv ...string) {
		for i := 0; i+1 < len(kv); i += 2 {
			dMust(t, h, f.tree, "config", "--worktree", kv[i], kv[i+1])
		}
	}
	extOn := func(t *testing.T, h string, f *fx) {
		dMust(t, h, f.repo, "config", "extensions.worktreeConfig", "true")
	}
	shapes = append(shapes,
		shape{"sparse-index: ordinary in-cone edit", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparseX(t, h, true, true)
			f.write(t, "keep/k.txt", "edited in cone\n")
			return f
		}},
		shape{"sparse-index: agent widens its worktree and edits", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := dSparseX(t, h, true, true)
			dMust(t, h, f.tree, "sparse-checkout", "add", "other")
			f.write(t, "other/o.txt", "EDITED by agent\n")
			f.write(t, "other/new.txt", "new\n")
			return f
		}},
		shape{"sparse-index: agent writes an out-of-cone file", wantIdenticalNotCapt, "other/new.txt", func(t *testing.T, h string) *fx {
			f := dSparseX(t, h, true, true)
			f.write(t, "keep/in.txt", "in\n")
			f.write(t, "other/new.txt", "new\n")
			return f
		}},
		shape{"config.worktree ignored by git (extension unset): agent writes sparseCheckout=true", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, func(r string) { dWrite(r, "keep/k.txt", "k\n"); dWrite(r, "other/o.txt", "o\n"); g(t, r, "add", "-A") })
			gd := dMust(t, h, f.tree, "rev-parse", "--absolute-git-dir")
			_ = os.WriteFile(filepath.Join(gd, "config.worktree"), []byte("[core]\n\tsparseCheckout = true\n"), 0o644)
			_ = os.MkdirAll(filepath.Join(gd, "info"), 0o755)
			_ = os.WriteFile(filepath.Join(gd, "info", "sparse-checkout"), []byte("/keep/\n"), 0o644)
			_ = os.Remove(filepath.Join(f.tree, "other", "o.txt"))
			f.write(t, "keep/k.txt", "edited\n")
			return f
		}},
		shape{"config.worktree: core.filemode=false + chmod", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.filemode", "false")
			_ = os.Chmod(filepath.Join(f.tree, "a.txt"), 0o755)
			dWrite(f.tree, "run.sh", "#!/bin/sh\n")
			_ = os.Chmod(filepath.Join(f.tree, "run.sh"), 0o755)
			return f
		}},
		shape{"config.worktree: core.autocrlf=true + CRLF file", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.autocrlf", "true")
			f.write(t, "new.txt", "crlf\r\nfile\r\n")
			return f
		}},
		shape{"config.worktree: core.ignorecase=false + filesystem case rename (refused by the case-collision check)", wantRefused, "differ only in case", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.ignorecase", "false")
			_ = os.Rename(filepath.Join(f.tree, "a.txt"), filepath.Join(f.tree, "tmp.txt"))
			_ = os.Rename(filepath.Join(f.tree, "tmp.txt"), filepath.Join(f.tree, "A.txt"))
			return f
		}},
		shape{"config.worktree: a setting Commandem does not carry", wantRefused, "does not carry", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.sshCommand", "/tmp/ssh")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: a hooks path (names a program directory)", wantRefused, "core.hookspath", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.hooksPath", "/tmp/evilhooks")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"index: more than 50 shared index files", wantRefused, "update-index --no-split-index", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			gd := dMust(t, h, f.tree, "rev-parse", "--absolute-git-dir")
			for i := 0; i < 51; i++ {
				_ = os.WriteFile(filepath.Join(gd, fmt.Sprintf("sharedindex.%040x", i)), []byte("x"), 0o644)
			}
			f.write(t, "n.txt", "n\n")
			return f
		}},
	)

	// Settings in config.worktree that cannot change what `git add -A` produces
	// are passed through and carry nothing (the capture never fetches, never
	// enables an fsmonitor program, never reads identity).
	shapes = append(shapes,
		shape{"config.worktree: tree-irrelevant keys (identity, gc, branch, remote, advice, color, maintenance, untrackedCache)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "user.name", "someone", "user.email", "someone@example.com", "core.untrackedCache", "true",
				"gc.auto", "0", "maintenance.auto", "false", "branch.main.remote", "origin", "remote.origin.url", "https://example.invalid/x.git",
				"advice.detachedHead", "false", "color.ui", "false")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: core.fsmonitor (carries nothing)", wantIdentical, "", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.fsmonitor", "false")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: a filter driver still refuses", wantRefused, "filter.x.clean", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "filter.x.clean", "cat")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: diff.external still refuses", wantRefused, "diff.external", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "diff.external", "/tmp/x")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: core.attributesFile still refuses", wantRefused, "core.attributesfile", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "core.attributesFile", "/tmp/attrs")
			f.write(t, "n.txt", "n\n")
			return f
		}},
		shape{"config.worktree: include.path still refuses", wantRefused, "include.path", func(t *testing.T, h string) *fx {
			f := newFx(t, nil)
			extOn(t, h, f)
			worktreeCfg(t, h, f, "include.path", "/tmp/other.cfg")
			f.write(t, "n.txt", "n\n")
			return f
		}},
	)
	if os.Getenv("COMMANDEM_CAPTURE_BIG") == "1" {
		big := func(name string, mb int, want, reason string) shape {
			return shape{name, want, reason, func(t *testing.T, h string) *fx {
				f := newFx(t, nil)
				b := make([]byte, mb<<20)
				_, _ = rand.Read(b)
				_ = os.WriteFile(filepath.Join(f.tree, "big.dat"), b, 0o644)
				return f
			}}
		}
		shapes = append(shapes, big("200 MB incompressible file", 200, wantIdentical, ""), big("300 MB incompressible file (over the 256 MB pack cap)", 300, wantRefused, "exceeds"))
	}

	// TEMPORARY availability exceptions for the owner-approved no-children
	// boundary, measured by the unchanged 80-row run on 2026-11-13. Keep every
	// fixture and its original successful-tree expectation. Only these exact
	// names may instead return the typed, exact-cause refusal below. A future
	// protected producer must remove the five filter allowances and restore
	// their original success requirements; these are not fidelity passes.
	temporaryChildRefusals := map[string]string{
		"repo-local tr filter, touched + untouched":                  `git add requires the clean filter "crypt" to start another process;`,
		"non-deterministic clean filter, untouched file":             `git write-tree requires the clean filter "nd" to start another process;`,
		"stateful clean filter (key/version change), untouched file": `git write-tree requires the clean filter "st" to start another process;`,
		"lfs global config + pre-existing object":                    `git add requires the clean filter "lfs" to start another process;`,
		"lfs install --local":                                        `git add requires the clean filter "lfs" to start another process;`,
		"submodule untouched (populated and unpopulated)":            `git add requires the helper "status";`,
		"submodule dirty":                                            `git add requires the helper "status";`,
		"submodule HEAD moved":                                       `git diff-files while inspecting submodules requires the helper "status";`,
		"new gitlink the agent added":                                `git add requires the helper "status";`,
	}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			h := dHome(t)
			f := sh.build(t, h)
			cause, mayRefuseChild := temporaryChildRefusals[sh.name]
			var beforeRef string
			var beforeTree map[string]dCaptureRefusalEntry
			if mayRefuseChild {
				beforeRef, beforeTree = f.ref(t), dCaptureRefusalTree(t, f.tree)
			}
			res, err := Capture(context.Background(), f.in)
			switch sh.want {
			case wantRefused:
				if err == nil {
					t.Fatalf("expected a refusal naming %q, the capture succeeded (tip %s)", sh.reason, res.Tip)
				}
				if !strings.Contains(err.Error(), sh.reason) || strings.Contains(err.Error(), "exit status 128") {
					t.Fatalf("the refusal must be plain and name %q: %v", sh.reason, err)
				}
				return
			}
			childRefused := err != nil && mayRefuseChild
			if err != nil {
				if !childRefused {
					t.Fatalf("capture refused: %v", err)
				}
				// Every LFS row admits either witnessed confined phase (delivered main
				// produced 17 add refusals and 3 refresh refusals in 20 unchanged runs of
				// one row); the exact filter and all safety checks remain.
				dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, temporaryChildCauses(sh.name, cause)...)
			}
			if _, e := dOwnerGit(h, f.tree, "add", "-A"); e != nil && sh.want != wantIdenticalNotCapt {
				// (an out-of-cone write is the one shape where the owner's add exits 1)
				t.Fatalf("owner's git add failed: %v", e)
			}
			want := dMust(t, h, f.tree, "write-tree")
			if childRefused {
				// Stock Git must still build the fixture's reference tree; there
				// is no captured tree to compare after an accepted refusal.
				t.Logf("TEMPORARY_CAPTURE_CHILD_REFUSAL: owner_tree=%s expected_cause=%q actual_refusal=%q; availability reduced, fidelity unmeasured for this result", want, cause, err.Error())
				return
			}
			got := g(t, f.repo, "rev-parse", res.Tip+"^{tree}")
			if sh.want == wantNotCapt {
				if len(res.Skipped) != 1 || res.Skipped[0].Path != sh.reason {
					t.Fatalf("the difference must be exactly the recorded not-captured path %q: %+v", sh.reason, res.Skipped)
				}
				return
			}
			if got != want {
				d, _ := dOwnerGit(h, f.repo, "diff-tree", "-r", "--no-renames", want, got)
				t.Fatalf("the capture tree differs from the owner's git add -A tree (owner -> capture):\n%s", d)
			}
			if sh.want == wantIdenticalNotCapt {
				if len(res.Skipped) != 1 || res.Skipped[0].Path != sh.reason {
					t.Fatalf("the edit inside the submodule must be recorded as not captured: %+v", res.Skipped)
				}
				return
			}
			if len(res.Skipped) != 0 {
				t.Fatalf("nothing should be reported as not captured: %+v", res.Skipped)
			}
		})
	}
}

func TestTemporaryLfsChildRefusalCauseClassification(t *testing.T) {
	add := `git add requires the clean filter "lfs" to start another process;`
	refresh := `git update-index requires the clean filter "lfs" to start another process;`
	typed := func(message string) error {
		return fmt.Errorf("%w: %w: %s", ErrInvalidCapture, ErrCaptureNeedsChildProcess, message)
	}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"add_lfs", typed(add), true},
		{"refresh_lfs", typed(refresh), true},
		{"non_filter_refresh_failure", typed("git update-index could not read the index"), false},
		{"ordinary_refresh_error", fmt.Errorf("%w: git update-index failed", ErrInvalidCapture), false},
		{"untyped_filter_text", errors.New(refresh), false},
		{"other_filter", typed(`git update-index requires the clean filter "crypt" to start another process;`), false},
		{"later_phase", typed(`git write-tree requires the clean filter "lfs" to start another process;`), false},
		{"raw_exit_status", typed(refresh + " exit status 128"), false},
		{"no_error", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dTemporaryChildCauseMatches(tc.err, add, refresh); got != tc.want {
				t.Errorf("filter-helper cause admitted=%v, want %v", got, tc.want)
			}
		})
	}
	t.Run("other_rows_keep_exact_phase", func(t *testing.T) {
		if dTemporaryChildCauseMatches(typed(refresh), add) {
			t.Error("another row accepted an unlisted refresh phase")
		}
	})
}

func TestEveryLfsRefusalRowAdmitsBothWitnessedPhases(t *testing.T) {
	for _, name := range []string{"lfs global config + pre-existing object", "lfs install --local", "lfs"} {
		got := temporaryChildCauses(name, lfsAddCause)
		has := func(want string) bool {
			for _, c := range got {
				if c == want {
					return true
				}
			}
			return false
		}
		if !has(lfsAddCause) || !has(lfsRefreshCause) {
			t.Errorf("%q must admit both the add and the refresh phase, got %q", name, got)
		}
	}
	crypt := `git add requires the clean filter "crypt" to start another process;`
	if got := temporaryChildCauses("repo-local tr filter, touched + untouched", crypt); len(got) != 1 || got[0] != crypt {
		t.Errorf("a non-LFS row must keep exactly its own cause, got %q", got)
	}
}
