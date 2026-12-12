package e2e

// Mission 67: the SiteDocs Go tests passed on a tree with 39 drifted handbook
// files, so only scripts/verify_docs_freshness.py guarded drift. This case runs
// that verifier from the e2e suite on scratch copies of the committed tree.
// Each scratch is restamped (review date today, source its own HEAD, every
// hash recomputed), so the check never depends on how fresh the real pins are
// or on the 30-day window; `make site-verify` stays the real-tree gate. One
// unmodified scratch must pass (control) and each deliberate drift must fail.
// The real docs are never edited. No browser is launched.
// COMMANDEM_TEST_FRESHNESS_VERIFIER swaps the verifier (red control only).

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
	script := "scripts/verify_docs_freshness.py"
	if v := os.Getenv("COMMANDEM_TEST_FRESHNESS_VERIFIER"); v != "" {
		script = v
	}
	cmd := exec.Command("python3", script)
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
	for _, rel := range files {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Skipf("reviewed file %s is withheld from the public export; this gate needs the full source tree", rel)
		}
	}
	tracked, err := exec.Command("git", "-C", root, "ls-files", "scripts").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range strings.Fields(string(tracked)) {
		if strings.HasSuffix(rel, ".py") && !strings.Contains(strings.TrimPrefix(rel, "scripts/"), "/") {
			files = append(files, rel)
		}
	}
	for _, rel := range files {
		// The committed bytes, so uncommitted edits in a workbench cannot
		// disagree with the scratch repo's HEAD.
		body, err := exec.Command("git", "-C", root, "show", "HEAD:"+rel).Output()
		if err != nil {
			t.Fatalf("reading HEAD:%s: %v", rel, err)
		}
		dst := filepath.Join(scratch, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	restamp := exec.Command("python3", "-c", freshnessRestamp)
	restamp.Dir = scratch
	if out, err := restamp.CombinedOutput(); err != nil {
		t.Fatalf("restamping the scratch review: %v\n%s", err, out)
	}
	return scratch
}

// freshnessRestamp makes the scratch tree self-consistent: today's review
// date, the scratch HEAD as source, and fresh hashes. It runs only in the
// scratch copy, never in the real tree.
const freshnessRestamp = `
import sys, json, re, hashlib, subprocess, datetime, pathlib
sys.path.insert(0, "scripts")
import verify_docs_freshness as v
head = subprocess.check_output(["git", "rev-parse", "HEAD"]).decode().strip()
today = datetime.date.today().isoformat()
def sub(path, pairs):
    p = pathlib.Path(path); s = p.read_text(encoding="utf-8")
    for pat, rep in pairs:
        s = re.sub(pat, rep, s)
    p.write_text(s, encoding="utf-8")
meta = [(r'(commandem-(?:content|docs)-source" content=")[0-9a-f]+', r"\g<1>" + head),
        (r'(commandem-(?:content|docs)-reviewed" content=")[0-9-]+', r"\g<1>" + today)]
for slug in v.CONTENT_PAGES + v.ARTICLE_PAGES:
    sub("gallery/" + slug + ".html", meta)
sub("gallery/docs.html", meta)
sub("gallery/reference-coverage.json", [(r'("source": ")[0-9a-f]+', r"\g<1>" + head), (r'("reviewed": ")[0-9-]+', r"\g<1>" + today)])
m = json.load(open("gallery/docs-review.json"))
m["source"], m["reviewed"] = head, today
for path in v.REVIEW_FILES:
    m["sha256"][path] = hashlib.sha256(open(path, "rb").read()).hexdigest()
json.dump(m, open("gallery/docs-review.json", "w"), indent=2, sort_keys=True)
`

func TestSiteDocsFreshnessDetectsDrift(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	root := freshnessRoot(t)

	// Control: an unmodified scratch copy passes, so the scratch mechanism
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
