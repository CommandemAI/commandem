package e2e

// Mission 67: the SiteDocs Go tests passed on a tree with 39 drifted handbook
// files, so only scripts/verify_docs_freshness.py guarded drift. This case runs
// that verifier from the e2e suite: green on the real tree (control), and red
// on scratch copies that carry one deliberate drift each. The real docs are
// never edited. No browser is launched.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func freshnessRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func runFreshness(t *testing.T, dir string) (string, int) {
	t.Helper()
	cmd := exec.Command("python3", "scripts/verify_docs_freshness.py")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	}
	t.Fatalf("could not run the freshness verifier: %v", err)
	return "", -1
}

// freshnessScratch copies everything the verifier reads into a temp repo that
// shares the real object store, so the reviewed source commit stays an
// ancestor of its HEAD.
func freshnessScratch(t *testing.T, root string) string {
	t.Helper()
	scratch := filepath.Join(t.TempDir(), "repo")
	if out, err := exec.Command("git", "clone", "--quiet", "--shared", "--no-checkout", root, scratch).CombinedOutput(); err != nil {
		t.Fatalf("scratch clone: %v\n%s", err, out)
	}
	want, _ := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	got, _ := exec.Command("git", "-C", scratch, "rev-parse", "HEAD").Output()
	if len(want) == 0 || string(want) != string(got) {
		t.Fatalf("scratch HEAD %q differs from the repository HEAD %q", got, want)
	}
	list := exec.Command("python3", "-c", "import sys;sys.path.insert(0,'scripts');import verify_docs_freshness as v;print('\\n'.join(v.REVIEW_FILES+('gallery/docs-review.json','gallery/docs.html')))")
	list.Dir = root
	out, err := list.Output()
	if err != nil {
		t.Fatalf("listing reviewed files: %v", err)
	}
	files := strings.Fields(string(out))
	scripts, _ := filepath.Glob(filepath.Join(root, "scripts", "*.py"))
	for _, s := range scripts {
		rel, _ := filepath.Rel(root, s)
		files = append(files, rel)
	}
	for _, rel := range files {
		body, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("reading %s: %v", rel, err)
		}
		dst := filepath.Join(scratch, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return scratch
}

func TestSiteDocsFreshnessDetectsDrift(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	root := freshnessRoot(t)

	// Control 1: the real tree is in sync.
	if out, code := runFreshness(t, root); code != 0 {
		t.Fatalf("the real tree has handbook drift (exit %d); review and re-pin docs-review.json:\n%s", code, out)
	}

	// Control 2: an unmodified scratch copy passes, so the scratch mechanism
	// itself cannot be what makes the cases below red.
	base := freshnessScratch(t, root)
	if out, code := runFreshness(t, base); code != 0 {
		t.Fatalf("an unmodified scratch copy must pass (exit %d):\n%s", code, out)
	}

	drift := []struct {
		name   string
		file   string
		mutate func(string) string
		want   string
	}{
		{"doc-text-changed", "gallery/reference-project.html", func(s string) string { return s + "\n<!-- drift -->\n" },
			"reviewed file changed: gallery/reference-project.html"},
		{"pinned-source-code-changed", "cmd/commandem/prefs.go", func(s string) string { return s + "\n// drift\n" },
			"reviewed file changed: cmd/commandem/prefs.go"},
		{"metadata-source-changed", "gallery/guide-accounts.html",
			func(s string) string {
				return strings.Replace(s, `name="commandem-content-source" content="`, `name="commandem-content-source" content="0000000`, 1)
			},
			"content metadata differs from review manifest: guide-accounts/source"},
	}
	for _, d := range drift {
		t.Run(d.name, func(t *testing.T) {
			scratch := freshnessScratch(t, root)
			path := filepath.Join(scratch, d.file)
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			mutated := d.mutate(string(body))
			if mutated == string(body) {
				t.Fatalf("INVALID: the drift was not applied to %s", d.file)
			}
			if err := os.WriteFile(path, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			out, code := runFreshness(t, scratch)
			if code == 0 || !strings.Contains(out, d.want) {
				t.Fatalf("drift must fail the verifier naming %q; got exit %d:\n%s", d.want, code, out)
			}
		})
	}
}
