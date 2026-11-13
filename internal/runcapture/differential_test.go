package runcapture

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The differential table (batch-20 re-check 2): for each repository shape, the
// tree the capture commits must equal the tree the owner's own
// `git add -A && git commit` produces in the same worktree, or the capture must
// be refused with a reason, or (one documented shape) the difference must be
// the recorded not-captured path. A silently different tree fails the test.

func dOwnerGit(home, dir string, args ...string) (string, error) {
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=o", "-c", "user.email=o@l", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)...)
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

	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			h := dHome(t)
			f := sh.build(t, h)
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
			if err != nil {
				t.Fatalf("capture refused: %v", err)
			}
			if _, e := dOwnerGit(h, f.tree, "add", "-A"); e != nil {
				t.Fatalf("owner's git add failed: %v", e)
			}
			want := dMust(t, h, f.tree, "write-tree")
			got := g(t, f.repo, "rev-parse", res.Tip+"^{tree}")
			if sh.want == wantNotCapt {
				if len(res.Skipped) != 1 || res.Skipped[0].Path != sh.reason {
					t.Fatalf("the difference must be exactly the recorded not-captured path %q: %+v", sh.reason, res.Skipped)
				}
				return
			}
			if got != want {
				d, _ := dOwnerGit(h, f.repo, "diff-tree", "-r", "--no-renames", want, got)
				t.Fatalf("the capture tree differs from the owner's git add -A tree (owner -> capture):\n%s\nseeded from: %s", d, res.SeededFrom)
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
