package scaffold

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestParseGitHubSpec(t *testing.T) {
	cases := []struct {
		in                       string
		ok                       bool
		owner, repo, subdir, ref string
	}{
		{"withastro/astro", true, "withastro", "astro", "", ""},
		{"withastro/astro/examples/blog", true, "withastro", "astro", "examples/blog", ""},
		{"owner/repo@v2", true, "owner", "repo", "", "v2"},
		{"owner/repo/sub@main", true, "owner", "repo", "sub", "main"},
		{"https://github.com/owner/repo", true, "owner", "repo", "", ""},
		{"https://github.com/owner/repo/tree/dev/pkgs/app", true, "owner", "repo", "pkgs/app", "dev"},
		{"git@github.com:owner/repo.git", true, "owner", "repo", "", ""},
		{"go", false, "", "", "", ""}, // a builtin name (no slash)
		{"", false, "", "", "", ""},
		{"onlyowner", false, "", "", "", ""},
	}
	for _, c := range cases {
		sp, ok := ParseGitHubSpec(c.in)
		if ok != c.ok {
			t.Errorf("ParseGitHubSpec(%q) ok=%v, want %v", c.in, ok, c.ok)
			continue
		}
		if ok && (sp.Owner != c.owner || sp.Repo != c.repo || sp.Subdir != c.subdir || sp.Ref != c.ref) {
			t.Errorf("ParseGitHubSpec(%q) = %+v, want {%s %s %s %s}", c.in, sp, c.owner, c.repo, c.subdir, c.ref)
		}
	}
}

func makeTarball(t *testing.T, prefix string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: prefix + "/" + name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func serveTarball(t *testing.T, data []byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	old := tarballURL
	tarballURL = func(Spec) string { return srv.URL }
	t.Cleanup(func() { tarballURL = old })
}

func TestFetchExtractsWholeAndSubdir(t *testing.T) {
	tb := makeTarball(t, "owner-repo-abc123", map[string]string{
		"README.md":              "# template",
		"src/index.js":           "console.log(1)",
		"examples/blog/pkg.json": "{}",
	})

	// Whole repo.
	serveTarball(t, tb)
	dest := t.TempDir()
	if err := Fetch(context.Background(), Spec{Owner: "owner", Repo: "repo"}, dest, ""); err != nil {
		t.Fatalf("Fetch whole: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "README.md")); err != nil {
		t.Error("README.md not extracted (prefix not stripped?)")
	}
	if _, err := os.Stat(filepath.Join(dest, "src", "index.js")); err != nil {
		t.Error("src/index.js not extracted")
	}
	if _, err := os.Stat(filepath.Join(dest, "owner-repo-abc123")); err == nil {
		t.Error("the top prefix dir must NOT be present")
	}

	// Subdir re-rooted: only examples/blog/pkg.json, landing at dest/pkg.json.
	serveTarball(t, tb)
	dest2 := t.TempDir()
	if err := Fetch(context.Background(), Spec{Owner: "owner", Repo: "repo", Subdir: "examples/blog"}, dest2, ""); err != nil {
		t.Fatalf("Fetch subdir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest2, "pkg.json")); err != nil {
		t.Error("subdir file not re-rooted to dest/pkg.json")
	}
	if _, err := os.Stat(filepath.Join(dest2, "README.md")); err == nil {
		t.Error("subdir fetch must NOT include files outside the subdir")
	}

	// A missing subdir errors clearly.
	serveTarball(t, tb)
	if err := Fetch(context.Background(), Spec{Owner: "owner", Repo: "repo", Subdir: "nope"}, t.TempDir(), ""); err == nil {
		t.Error("a missing subdir should error")
	}
}

func TestFetchRejectsPathTraversal(t *testing.T) {
	// A hostile entry that, after prefix-strip, points outside destDir.
	tb := makeTarball(t, "owner-repo-x", map[string]string{"../escape.txt": "pwned"})
	serveTarball(t, tb)
	dest := t.TempDir()
	if err := Fetch(context.Background(), Spec{Owner: "owner", Repo: "repo"}, dest, ""); err == nil {
		t.Error("path traversal must be rejected")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escape.txt")); err == nil {
		t.Fatal("a traversing entry escaped destDir -- SECURITY")
	}
}

func TestStarterSpec(t *testing.T) {
	if spec, ok := StarterSpec("astro"); !ok || spec != "withastro/astro/examples/basics" {
		t.Errorf("StarterSpec(astro) = %q,%v", spec, ok)
	}
	if _, ok := StarterSpec("nope"); ok {
		t.Error("unknown alias should not resolve")
	}
}
