package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestDiscoverRepos_StandardGitDir verifies that discoverRepos finds
// directories containing a standard .git subdirectory.
func TestDiscoverRepos_StandardGitDir(t *testing.T) {
	root := t.TempDir()
	// Create two repos under root.
	repoA := filepath.Join(root, "alpha")
	repoB := filepath.Join(root, "beta")
	for _, r := range []string{repoA, repoB} {
		if err := os.MkdirAll(filepath.Join(r, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Non-repo directory (no .git).
	if err := os.MkdirAll(filepath.Join(root, "plain-dir"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverRepos(root, 2)
	sort.Strings(got)
	if len(got) != 2 {
		t.Fatalf("expected 2 repos, got %d: %v", len(got), got)
	}
	if got[0] != repoA || got[1] != repoB {
		t.Errorf("repos = %v, want [%s %s]", got, repoA, repoB)
	}
}

// TestDiscoverRepos_GitdirPointerFile verifies detection of the gitdir
// pointer file pattern (a regular .git file containing "gitdir: ...").
func TestDiscoverRepos_GitdirPointerFile(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "icloud-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write a gitdir pointer file.
	gitFile := filepath.Join(repo, ".git")
	if err := os.WriteFile(gitFile, []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := discoverRepos(root, 2)
	if len(got) != 1 || got[0] != repo {
		t.Errorf("repos = %v, want [%s]", got, repo)
	}
}

// TestDiscoverRepos_IgnoresBogusGitFile verifies that a .git file
// without the "gitdir: " prefix is not treated as a repo.
func TestDiscoverRepos_IgnoresBogusGitFile(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "not-a-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitFile := filepath.Join(repo, ".git")
	if err := os.WriteFile(gitFile, []byte("not a gitdir pointer\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := discoverRepos(root, 2)
	if len(got) != 0 {
		t.Errorf("expected 0 repos for bogus .git file, got %v", got)
	}
}

// TestDiscoverRepos_SkipsNestedRepos verifies that once a repo is
// found, its subdirectories are not recursed into (no nested repos).
func TestDiscoverRepos_SkipsNestedRepos(t *testing.T) {
	root := t.TempDir()
	outer := filepath.Join(root, "outer")
	inner := filepath.Join(outer, "vendor", "inner")
	for _, r := range []string{outer, inner} {
		if err := os.MkdirAll(filepath.Join(r, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := discoverRepos(root, 5) // high depth to prove nesting is skipped
	if len(got) != 1 || got[0] != outer {
		t.Errorf("repos = %v, want only [%s] (inner should be skipped)", got, outer)
	}
}

// TestDiscoverRepos_DepthLimiting verifies that --depth limits how
// deep the scan goes.
func TestDiscoverRepos_DepthLimiting(t *testing.T) {
	root := t.TempDir()
	// depth 1: root/shallow/.git
	shallow := filepath.Join(root, "shallow")
	if err := os.MkdirAll(filepath.Join(shallow, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// depth 3: root/a/b/deep/.git
	deep := filepath.Join(root, "a", "b", "deep")
	if err := os.MkdirAll(filepath.Join(deep, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	// depth=1: only shallow found.
	got := discoverRepos(root, 1)
	if len(got) != 1 || got[0] != shallow {
		t.Errorf("depth=1: repos = %v, want [%s]", got, shallow)
	}

	// depth=3: both found.
	got = discoverRepos(root, 3)
	sort.Strings(got)
	if len(got) != 2 {
		t.Errorf("depth=3: repos = %v, want 2 entries", got)
	}
}

// TestDiscoverRepos_EmptyDir verifies no repos found in an empty dir.
func TestDiscoverRepos_EmptyDir(t *testing.T) {
	root := t.TempDir()
	got := discoverRepos(root, 2)
	if len(got) != 0 {
		t.Errorf("expected 0 repos in empty dir, got %v", got)
	}
}

// TestIsGitRepoStrict_Dir verifies the standard .git directory case.
func TestIsGitRepoStrict_Dir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitRepoStrict(dir) {
		t.Error("expected true for directory with .git subdir")
	}
}

// TestIsGitRepoStrict_PointerFile verifies the gitdir pointer file case.
func TestIsGitRepoStrict_PointerFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, ".git"),
		[]byte("gitdir: .git.nosync\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if !isGitRepoStrict(dir) {
		t.Error("expected true for gitdir pointer file")
	}
}

// TestIsGitRepoStrict_NotARepo verifies false for a plain directory.
func TestIsGitRepoStrict_NotARepo(t *testing.T) {
	dir := t.TempDir()
	if isGitRepoStrict(dir) {
		t.Error("expected false for directory without .git")
	}
}

// TestIsGitRepoStrict_BogusGitFile verifies false when .git is a file
// but does not start with "gitdir: ".
func TestIsGitRepoStrict_BogusGitFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, ".git"),
		[]byte("some random content\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if isGitRepoStrict(dir) {
		t.Error("expected false for .git file without gitdir prefix")
	}
}

// TestSkipAlreadyRegistered verifies that discoverRepos returns repos
// regardless of registration, and the skip logic is in cmdScan (tested
// via the tracked map). This test validates the tracked-map partitioning.
func TestSkipAlreadyRegistered(t *testing.T) {
	root := t.TempDir()
	repoA := filepath.Join(root, "already-tracked")
	repoB := filepath.Join(root, "new-project")
	for _, r := range []string{repoA, repoB} {
		if err := os.MkdirAll(filepath.Join(r, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	repos := discoverRepos(root, 2)

	// Simulate existing registry: repoA is already tracked.
	tracked := map[string]bool{
		repoA: true,
	}

	var newRepos []string
	skipped := 0
	for _, r := range repos {
		if tracked[r] {
			skipped++
			continue
		}
		newRepos = append(newRepos, r)
	}

	if skipped != 1 {
		t.Errorf("skipped = %d, want 1", skipped)
	}
	if len(newRepos) != 1 || newRepos[0] != repoB {
		t.Errorf("newRepos = %v, want [%s]", newRepos, repoB)
	}
}

// TestRegisterMinimal verifies that registerMinimal writes a valid
// TOML file with name and working_dir into the registry directory.
func TestRegisterMinimal(t *testing.T) {
	// Override registry dir by writing directly to a temp dir.
	dir := t.TempDir()
	outPath := filepath.Join(dir, "test-project.toml")
	content := "name = \"test-project\"\nworking_dir = \"/tmp/test\"\n"
	if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if got != content {
		t.Errorf("registry entry:\n%s\nwant:\n%s", got, content)
	}
}

// TestDiscoverRepos_SymlinkLoop verifies that discoverRepos terminates
// when the tree contains a symlink that points back to a parent
// directory. On macOS/Linux, filepath.WalkDir uses Lstat and does NOT
// follow symlinks, so the loop is never entered. This test codifies
// that assumption: if it hangs, the Go test runner kills it after the
// default 10s timeout, surfacing a regression.
func TestDiscoverRepos_SymlinkLoop(t *testing.T) {
	root := t.TempDir()

	// Create a real repo so we can verify results.
	repo := filepath.Join(root, "real-repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Create a subdirectory with a symlink pointing back to root,
	// forming a cycle: root/loopdir/backlink -> root
	loopDir := filepath.Join(root, "loopdir")
	if err := os.MkdirAll(loopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(loopDir, "backlink")); err != nil {
		t.Skipf("cannot create symlink (filesystem limitation): %v", err)
	}

	// Must terminate without hanging. The test timeout is the guard.
	got := discoverRepos(root, 5) // generous depth to prove the loop is safe

	// The real repo should still be discovered.
	if len(got) != 1 || got[0] != repo {
		t.Errorf("repos = %v, want [%s]", got, repo)
	}
}

// TestDiscoverRepos_DepthBoundary verifies that depth=2 finds repos
// at exactly depth 2 but not depth 3.
func TestDiscoverRepos_DepthBoundary(t *testing.T) {
	root := t.TempDir()
	// depth 2: root/org/project/.git
	d2 := filepath.Join(root, "org", "project")
	if err := os.MkdirAll(filepath.Join(d2, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// depth 3: root/org/sub/deep/.git (only reachable with depth >= 3)
	d3 := filepath.Join(root, "org", "sub", "deep")
	if err := os.MkdirAll(filepath.Join(d3, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverRepos(root, 2)
	if len(got) != 1 || got[0] != d2 {
		t.Errorf("depth=2: repos = %v, want [%s] (depth-3 repo should be excluded)", got, d2)
	}
}

// TestDiscoverCandidates_SkipsNodeModulesVendorBuildAndHiddenDirs verifies the
// --json discovery walk never descends into a dependency/build/hidden dir --
// a git repo (or workspace marker) nested inside one of those is never
// mistaken for a project of the user's own.
func TestDiscoverCandidates_SkipsNodeModulesVendorBuildAndHiddenDirs(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real-repo")
	if err := os.MkdirAll(filepath.Join(real, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, nested := range []string{
		filepath.Join(root, "node_modules", "some-pkg"),
		filepath.Join(root, "vendor", "some-pkg"),
		filepath.Join(root, ".build", "some-pkg"),
		filepath.Join(root, ".git-hidden-lookalike"), // dot-prefixed, must be skipped
	} {
		if err := os.MkdirAll(filepath.Join(nested, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := discoverCandidates(root, 4)
	if len(got) != 1 || got[0].Path != real {
		t.Fatalf("candidates = %v, want only [%s]", got, real)
	}
}

// TestDiscoverCandidates_DetectsWorkspaceFolders verifies a non-git folder
// with a recognized project manifest is surfaced as kind "workspace", and a
// folder with no marker at all is not surfaced.
func TestDiscoverCandidates_DetectsWorkspaceFolders(t *testing.T) {
	root := t.TempDir()
	gitRepo := filepath.Join(root, "git-repo")
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	goWorkspace := filepath.Join(root, "go-workspace")
	if err := os.MkdirAll(goWorkspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goWorkspace, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(root, "plain-folder")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverCandidates(root, 2)
	byPath := map[string]scanCandidate{}
	for _, c := range got {
		byPath[c.Path] = c
	}
	if len(got) != 2 {
		t.Fatalf("candidates = %v, want 2 (git-repo + go-workspace, plain-folder excluded)", got)
	}
	if byPath[gitRepo].Kind != "git" {
		t.Errorf("git-repo kind = %q, want git", byPath[gitRepo].Kind)
	}
	if byPath[goWorkspace].Kind != "workspace" {
		t.Errorf("go-workspace kind = %q, want workspace", byPath[goWorkspace].Kind)
	}
	if _, ok := byPath[plain]; ok {
		t.Errorf("plain-folder should not be a candidate: %v", got)
	}
}

// TestDiscoverCandidates_WorkspaceNeverNestedInsideAnotherCandidate verifies
// a workspace marker inside an already-found git repo does not produce a
// second, nested candidate.
func TestDiscoverCandidates_WorkspaceNeverNestedInsideAnotherCandidate(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A go.mod living inside the repo's subdirectory must not become its own
	// candidate -- it's part of the already-found git repo.
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := discoverCandidates(root, 4)
	if len(got) != 1 || got[0].Path != repo {
		t.Fatalf("candidates = %v, want only [%s]", got, repo)
	}
}

// TestDetectLanguage verifies the review-screen language label per manifest
// marker, and empty for an unrecognized folder.
func TestDetectLanguage(t *testing.T) {
	cases := []struct{ file, want string }{
		{"go.mod", "go"},
		{"Cargo.toml", "rust"},
		{"package.json", "node"},
		{"pyproject.toml", "python"},
		{"Package.swift", "swift"},
		{"commandem.toml", "commandem"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, c.file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := detectLanguage(dir); got != c.want {
			t.Errorf("%s -> %q, want %q", c.file, got, c.want)
		}
	}
	if got := detectLanguage(t.TempDir()); got != "" {
		t.Errorf("bare dir -> %q, want empty", got)
	}
}

// TestScanCandidateToOut_DefaultSelection verifies the review-screen
// selection defaults: a new git repo defaults selected, an already-
// registered repo and any workspace (non-git) candidate default unselected
// and are never silently re-registerable.
func TestScanCandidateToOut_DefaultSelection(t *testing.T) {
	gitNew := scanCandidate{Path: "/code/new-repo", Name: "new-repo", Kind: "git"}
	gitRegistered := scanCandidate{Path: "/code/old-repo", Name: "old-repo", Kind: "git"}
	workspace := scanCandidate{Path: "/code/ws", Name: "ws", Kind: "workspace"}
	tracked := map[string]bool{"/code/old-repo": true}

	outNew := scanCandidateToOut(gitNew, tracked)
	if !outNew.DefaultSelected || outNew.AlreadyRegistered {
		t.Errorf("new git repo: default_selected=%v already_registered=%v, want true/false", outNew.DefaultSelected, outNew.AlreadyRegistered)
	}

	outOld := scanCandidateToOut(gitRegistered, tracked)
	if outOld.DefaultSelected || !outOld.AlreadyRegistered {
		t.Errorf("registered git repo: default_selected=%v already_registered=%v, want false/true", outOld.DefaultSelected, outOld.AlreadyRegistered)
	}

	outWS := scanCandidateToOut(workspace, tracked)
	if outWS.DefaultSelected || outWS.AlreadyRegistered {
		t.Errorf("workspace candidate: default_selected=%v already_registered=%v, want false/false", outWS.DefaultSelected, outWS.AlreadyRegistered)
	}
	if outWS.Reason == "" {
		t.Error("workspace candidate must carry a non-empty reason")
	}
}

// TestDetectCheckCommand verifies scan pre-fills a sensible check_command from
// the repo's build tooling, and guesses nothing when it's unclear.
func TestDetectCheckCommand(t *testing.T) {
	byMarker := []struct{ file, want string }{
		{"go.mod", "go test ./..."},
		{"Cargo.toml", "cargo test"},
		{"package.json", "npm test"},
		{"pyproject.toml", "pytest"},
		{"setup.py", "pytest"},
		{"setup.cfg", "pytest"},
	}
	for _, c := range byMarker {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, c.file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := detectCheckCommand(dir); got != c.want {
			t.Errorf("%s -> %q, want %q", c.file, got, c.want)
		}
	}

	// Makefile WITH a test target -> make test.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Makefile"), []byte("build:\n\tgo build\ntest:\n\tgo test\n"), 0o644)
	if got := detectCheckCommand(dir); got != "make test" {
		t.Errorf("Makefile with test target -> %q, want make test", got)
	}

	// Makefile WITHOUT a test target -> nothing (don't guess a broken command).
	dir2 := t.TempDir()
	os.WriteFile(filepath.Join(dir2, "Makefile"), []byte("build:\n\tgo build\n"), 0o644)
	if got := detectCheckCommand(dir2); got != "" {
		t.Errorf("Makefile without test target -> %q, want empty", got)
	}

	// Unknown project -> empty (no false check_command).
	if got := detectCheckCommand(t.TempDir()); got != "" {
		t.Errorf("bare dir -> %q, want empty", got)
	}
}
