package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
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

// The regex form tolerates spacing/indentation/tab variations the old
// byte-literal `working_dir = "` match would have missed entirely.
func TestReplaceWorkingDir_FormattingVariations(t *testing.T) {
	cases := []string{
		"working_dir=\"/old\"\n",       // no spaces around =
		"working_dir   =   \"/old\"\n", // extra spaces
		"\tworking_dir = \"/old\"\n",   // leading tab (indented table)
		"name = \"x\"\nworking_dir = \"/old\"\nmode = \"check\"\n",
	}
	for _, src := range cases {
		out, ok := replaceWorkingDir([]byte(src), "/new")
		if !ok {
			t.Errorf("no match for %q (regex should tolerate spacing)", src)
			continue
		}
		if !strings.Contains(string(out), "\"/new\"") || strings.Contains(string(out), "/old") {
			t.Errorf("value not replaced in %q -> %q", src, out)
		}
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
		"Demo Bot":              "demo-bot",
		"Sample Portfolio 2026": "sample-portfolio-2026",
		"GameSim":               "gamesim",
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
	t.Setenv("COMMANDEM_PROJECT_PREFIXES", "work-,acme-")
	got := candidateNames("GameSim", "gamesim")
	gotLower := map[string]bool{}
	for _, g := range got {
		gotLower[strings.ToLower(g)] = true
	}
	wantLower := []string{
		"gamesim",
		"work-gamesim",
		"acme-gamesim",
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

// TestClassifyRelativeWorkingDir pins the check that catches a "." (or any
// relative) working_dir -- the class that echoed unrelated commits into the
// feed. os.Stat(".") succeeds, so this must be its OWN case, not "missing".
func TestClassifyRelativeWorkingDir(t *testing.T) {
	for _, wd := range []string{".", "relative/path", "./sub"} {
		p := registry.ProjectConfig{Name: "NoSuchCandidate-9f21", WorkingDir: wd}
		got := classify(p)
		if got == nil {
			t.Fatalf("classify returned nil for a relative working_dir %q", wd)
		}
		if got.Kind != "relative" {
			t.Errorf("wd=%q: Kind = %q, want relative", wd, got.Kind)
		}
	}
}

func TestClassifyHealthyDir(t *testing.T) {
	// A real, existing dir with no in-repo commandem.toml: not stale,
	// just an unmodelled state. classify must return nil (no issue),
	// not flag drift.
	dir := t.TempDir()
	p := registry.ProjectConfig{Name: "Tmp", WorkingDir: dir}
	if got := classify(p); got != nil {
		t.Errorf("healthy dir flagged: %+v", got)
	}
}

func TestClassifyDriftFromInRepoManifest(t *testing.T) {
	// Setup: registry points at dirA, but dirA's commandem.toml says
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

// TestClassifyInRepoRelativeWorkingDirIsNotDrift guards the footgun: an in-repo
// commandem.toml with working_dir = "." means "this dir", so it must resolve to
// the repo path and NOT read as drift -- otherwise `doctor --apply` would set
// the registry back to "." and re-break it.
func TestClassifyInRepoRelativeWorkingDirIsNotDrift(t *testing.T) {
	dir := t.TempDir()
	manifest := []byte("name = \"X\"\nworking_dir = \".\"\n")
	if err := os.WriteFile(
		filepath.Join(dir, registry.ManifestName), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	p := registry.ProjectConfig{Name: "X", WorkingDir: dir}
	if got := classify(p); got != nil {
		t.Errorf("in-repo working_dir=\".\" must not flag an issue, got %+v", got)
	}
}

func TestClassifyStaleInRepoManifest(t *testing.T) {
	// Registry's working_dir is fine; the in-repo commandem.toml's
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

func TestHasPolarisManifest(t *testing.T) {
	t.Run("dir with commandem.toml", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(
			filepath.Join(dir, registry.ManifestName),
			[]byte("name = \"X\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !hasPolarisManifest(dir) {
			t.Error("expected true for dir containing commandem.toml")
		}
	})

	t.Run("dir without commandem.toml", func(t *testing.T) {
		dir := t.TempDir()
		if hasPolarisManifest(dir) {
			t.Error("expected false for empty dir")
		}
	})

	t.Run("nonexistent dir", func(t *testing.T) {
		if hasPolarisManifest("/tmp/polaris-doctor-test-nonexistent-4f3a") {
			t.Error("expected false for nonexistent dir")
		}
	})

	t.Run("commandem.toml is a directory", func(t *testing.T) {
		dir := t.TempDir()
		// Create a directory named commandem.toml (not a file).
		if err := os.Mkdir(filepath.Join(dir, registry.ManifestName), 0o755); err != nil {
			t.Fatal(err)
		}
		if hasPolarisManifest(dir) {
			t.Error("expected false when commandem.toml is a directory")
		}
	})
}

func TestLikelyParents(t *testing.T) {
	parents := likelyParents()
	if len(parents) == 0 {
		t.Fatal("likelyParents returned empty slice")
	}
	// All paths should be absolute.
	for _, p := range parents {
		if !filepath.IsAbs(p) {
			t.Errorf("likelyParents contains relative path: %q", p)
		}
	}
	// Should include ~/Code as the first entry (most likely).
	home, _ := os.UserHomeDir()
	wantFirst := filepath.Join(home, "Code")
	if parents[0] != wantFirst {
		t.Errorf("likelyParents[0] = %q, want %q", parents[0], wantFirst)
	}
}

func TestCandidateNamesDedupesCaseInsensitive(t *testing.T) {
	// When name and slug are the same (already lowercase, no special
	// chars), candidateNames must not produce duplicate entries.
	got := candidateNames("polaris", "polaris")
	seen := map[string]int{}
	for _, g := range got {
		seen[strings.ToLower(g)]++
	}
	for k, v := range seen {
		if v > 1 {
			t.Errorf("duplicate candidate %q (appeared %d times)", k, v)
		}
	}
}

func TestCandidateNamesSlugDiffersFromName(t *testing.T) {
	// Name with spaces/special chars produces a different slug; both
	// should appear in the candidates, along with any configured prefixes.
	t.Setenv("COMMANDEM_PROJECT_PREFIXES", "work-,acme-")
	got := candidateNames("Demo Bot", "demo-bot")
	gotLower := map[string]bool{}
	for _, g := range got {
		gotLower[strings.ToLower(g)] = true
	}
	// Bare name and slug, plus the configured prefixes.
	for _, want := range []string{
		"demo bot",
		"demo-bot",
		"work-demo bot",
		"work-demo-bot",
		"acme-demo bot",
		"acme-demo-bot",
	} {
		if !gotLower[want] {
			t.Errorf("candidateNames missing %q (got %v)", want, got)
		}
	}
}

func TestFindCandidateWithTempDirs(t *testing.T) {
	// Build a fake parent with a project dir containing commandem.toml.
	// findCandidate searches likelyParents() which are real dirs, so
	// we test the core logic by verifying the searching + matching
	// behavior with classify (which calls findCandidate internally).
	// For a direct findCandidate test, the project must live under a
	// likelyParent. Since we can't inject parents, we test the
	// constituent parts instead.

	t.Run("hasPolarisManifest filters correctly", func(t *testing.T) {
		parent := t.TempDir()
		// Create two dirs: one with manifest, one without.
		withManifest := filepath.Join(parent, "my-project")
		withoutManifest := filepath.Join(parent, "other-project")
		if err := os.MkdirAll(withManifest, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(withoutManifest, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(withManifest, registry.ManifestName),
			[]byte("name = \"my-project\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !hasPolarisManifest(withManifest) {
			t.Error("expected manifest found")
		}
		if hasPolarisManifest(withoutManifest) {
			t.Error("expected no manifest")
		}
	})
}

func TestDedupePreservesUnique(t *testing.T) {
	got := dedupe([]string{"/a", "/b", "/c", "/a", "/b"})
	if len(got) != 3 {
		t.Errorf("dedupe len = %d, want 3: %v", len(got), got)
	}
	// dedupe sorts the output.
	want := []string{"/a", "/b", "/c"}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("dedupe[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestDedupeEmpty(t *testing.T) {
	got := dedupe(nil)
	if len(got) != 0 {
		t.Errorf("dedupe(nil) = %v, want empty", got)
	}
}

func TestSlugFromNameEdgeCases(t *testing.T) {
	cases := map[string]string{
		"":                  "",
		"---":               "",
		"a":                 "a",
		"A B C":             "a-b-c",
		"multiple   spaces": "multiple-spaces",
		"trailing-":         "trailing",
		"UPPER":             "upper",
		"123":               "123",
		"mix-123-abc":       "mix-123-abc",
	}
	for in, want := range cases {
		if got := slugFromName(in); got != want {
			t.Errorf("slugFromName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClassifyStaleGlob(t *testing.T) {
	dir := t.TempDir()
	p := registry.ProjectConfig{
		Name:       "WithGlob",
		WorkingDir: dir,
		LogGlob:    "*.nonexistent-log-pattern-xyz",
	}
	got := classify(p)
	if got == nil {
		t.Fatal("classify returned nil for stale glob")
	}
	if got.Kind != "stale-glob" {
		t.Errorf("Kind = %q, want stale-glob", got.Kind)
	}
}

func TestClassifyValidGlob(t *testing.T) {
	dir := t.TempDir()
	// Create a file matching the glob.
	if err := os.WriteFile(filepath.Join(dir, "app.log"), []byte("log"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := registry.ProjectConfig{
		Name:       "WithGlob",
		WorkingDir: dir,
		LogGlob:    "*.log",
	}
	got := classify(p)
	if got != nil {
		t.Errorf("classify flagged a valid glob: %+v", got)
	}
}

func TestClassifyEmptyWorkingDir(t *testing.T) {
	p := registry.ProjectConfig{Name: "Empty", WorkingDir: ""}
	got := classify(p)
	if got == nil {
		t.Fatal("classify returned nil for empty working_dir")
	}
	if got.Kind != "missing" {
		t.Errorf("Kind = %q, want missing", got.Kind)
	}
}

func TestReplaceWorkingDirMultipleLines(t *testing.T) {
	// Only the first working_dir line should be replaced.
	src := []byte(`working_dir = "/first"
# comment
working_dir = "/second"
`)
	out, ok := replaceWorkingDir(src, "/new")
	if !ok {
		t.Fatal("expected change")
	}
	s := string(out)
	if !strings.Contains(s, `working_dir = "/new"`) {
		t.Error("first working_dir not replaced")
	}
	// The second occurrence should still say /second.
	idx := strings.Index(s, `working_dir = "/new"`)
	rest := s[idx+len(`working_dir = "/new"`):]
	if !strings.Contains(rest, `working_dir = "/second"`) {
		t.Errorf("second working_dir was also replaced: %s", s)
	}
}
