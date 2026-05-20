package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/registry"
)

func TestReplaceWorkingDir_PreservesOtherLines(t *testing.T) {
	src := []byte(`name = "Foo"
working_dir = "/old/path"
icon_emoji = "📦"
check_command = "./check.sh"
`)
	out, ok := replaceWorkingDir(src, "/new/path")
	if !ok {
		t.Fatal("replaceWorkingDir reported no change but the line exists")
	}
	// The single line is rewritten; everything else byte-for-byte same.
	want := `name = "Foo"
working_dir = "/new/path"
icon_emoji = "📦"
check_command = "./check.sh"
`
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestReplaceWorkingDir_NoMatch(t *testing.T) {
	src := []byte("name = \"Foo\"\n")
	out, ok := replaceWorkingDir(src, "/x")
	if ok {
		t.Error("replaceWorkingDir reported change on a file without working_dir")
	}
	if string(out) != string(src) {
		t.Error("data mutated on no-match")
	}
}

func TestReplaceWorkingDir_PathWithSpaces(t *testing.T) {
	// iCloud paths contain spaces (~/Library/Mobile Documents/...).
	// Spaces in the replacement value must land verbatim.
	src := []byte(`working_dir = "/a/b"`)
	out, _ := replaceWorkingDir(src,
		"/Users/x/Library/Mobile Documents/com~apple~CloudDocs/Code/foo")
	if !strings.Contains(string(out), "Mobile Documents") {
		t.Errorf("space-bearing path mangled: %s", out)
	}
}

func TestSlugFromName(t *testing.T) {
	// Mirrors registry.slug; if these drift the doctor will write
	// back to the wrong file. Keep them in sync (the registry's
	// `slug` is unexported, so this is a hand-pinned mirror).
	cases := map[string]string{
		"Polaris":               "polaris",
		"Berkeley Bot":          "berkeley-bot",
		"a tester Portfolio 2026": "tester-portfolio-2026",
		"HearthSim":             "hearthsim",
		"  trim me  ":           "trim-me",
		"a/b.c":                 "a-b-c",
	}
	for in, want := range cases {
		if got := slugFromName(in); got != want {
			t.Errorf("slugFromName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCandidateNamesCoversRenamePrefixes(t *testing.T) {
	// candidateNames dedupes case-insensitively (findCandidate's
	// match is case-insensitive too), so the assertion is on
	// lowercase coverage -- one entry per logically distinct token,
	// regardless of casing.
	got := candidateNames("HearthSim", "hearthsim")
	gotLower := map[string]bool{}
	for _, g := range got {
		gotLower[strings.ToLower(g)] = true
	}
	wantLower := []string{
		"hearthsim",
		"scarcrux-hearthsim",
		"<redacted>-hearthsim",
	}
	for _, w := range wantLower {
		if !gotLower[w] {
			t.Errorf("candidateNames missing case-insensitive %q (got %v)", w, got)
		}
	}
}

// TestClassifyMissingWithNoCandidate covers the unfixable-missing
// path: the registered working_dir is gone and no candidate
// directory exists anywhere likely. The classifier must return a
// missing-issue with an empty Suggested so the doctor escalates
// rather than guessing.
func TestClassifyMissingWithNoCandidate(t *testing.T) {
	p := registry.ProjectConfig{
		Name: "DefinitelyDoesNotExist-3ae2",
		// A path that surely does not exist.
		WorkingDir: filepath.Join(os.TempDir(), "polaris-doctor-test-missing-3ae2"),
	}
	got := classify(p)
	if got == nil {
		t.Fatal("classify returned nil for a missing dir")
	}
	if got.Kind != "missing" {
		t.Errorf("Kind = %q, want missing", got.Kind)
	}
	if got.Suggested != "" {
		t.Errorf("Suggested = %q, want empty (no candidates expected)", got.Suggested)
	}
}

func TestClassifyHealthyDir(t *testing.T) {
	// A real, existing dir with no in-repo polaris.toml: not stale,
	// just an unmodelled state. classify must return nil (no issue),
	// not flag drift.
	dir := t.TempDir()
	p := registry.ProjectConfig{Name: "Tmp", WorkingDir: dir}
	if got := classify(p); got != nil {
		t.Errorf("healthy dir flagged: %+v", got)
	}
}

func TestClassifyDriftFromInRepoManifest(t *testing.T) {
	// Setup: registry points at dirA, but dirA's polaris.toml says
	// working_dir = dirB. dirB exists. Doctor must propose moving the
	// registry to dirB (the in-repo manifest is the SPEC source of
	// truth).
	dirA := t.TempDir()
	dirB := t.TempDir()
	manifest := []byte("name = \"X\"\nworking_dir = \"" + dirB + "\"\n")
	if err := os.WriteFile(
		filepath.Join(dirA, registry.ManifestName), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	p := registry.ProjectConfig{Name: "X", WorkingDir: dirA}
	got := classify(p)
	if got == nil {
		t.Fatal("classify returned nil on drift")
	}
	if got.Kind != "drift" {
		t.Errorf("Kind = %q, want drift", got.Kind)
	}
	if got.Suggested != dirB {
		t.Errorf("Suggested = %q, want %q", got.Suggested, dirB)
	}
}

func TestClassifyStaleInRepoManifest(t *testing.T) {
	// Registry's working_dir is fine; the in-repo polaris.toml's
	// working_dir points elsewhere AND that elsewhere is gone.
	// classify must NOT propose a drift fix (that'd swap a working
	// path for a broken one) but must surface the issue as
	// stale-manifest with empty Suggested -- not auto-fixable,
	// because doctor never writes to user repos, but worth telling
	// the user about so they edit it themselves.
	dirA := t.TempDir()
	bogus := filepath.Join(os.TempDir(), "polaris-doctor-test-bogus-991f")
	manifest := []byte("name = \"X\"\nworking_dir = \"" + bogus + "\"\n")
	if err := os.WriteFile(
		filepath.Join(dirA, registry.ManifestName), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	p := registry.ProjectConfig{Name: "X", WorkingDir: dirA}
	got := classify(p)
	if got == nil {
		t.Fatal("classify returned nil; expected stale-manifest")
	}
	if got.Kind != "stale-manifest" {
		t.Errorf("Kind = %q, want stale-manifest", got.Kind)
	}
	if got.Suggested != "" {
		t.Errorf("Suggested = %q, want empty (manifest fix is not auto-applicable)",
			got.Suggested)
	}
	if got.InRepoWD != bogus {
		t.Errorf("InRepoWD = %q, want %q (the stale path the manifest points at)",
			got.InRepoWD, bogus)
	}
}

func TestPatchWorkingDirWritesAndRereads(t *testing.T) {
	// End-to-end: patchWorkingDir writes via store.WriteAtomic; a
	// re-read picks up the new value. Confirms the doctor's apply
	// path actually persists.
	dir := t.TempDir()
	path := filepath.Join(dir, "x.toml")
	original := []byte("name = \"X\"\nworking_dir = \"/old\"\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := patchWorkingDir(path, "/new"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), `working_dir = "/new"`) {
		t.Errorf("apply did not persist: %s", got)
	}
}
