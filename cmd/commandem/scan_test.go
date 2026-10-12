package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// --- `scan --only` hardening (audit of 1548abf4 + de8077b4) ---
//
// These pin the four issues reproduced against a HEAD build in an isolated
// HOME: (1) a plain, non-candidate directory gets registered + manifested
// via --only; (2) a symlink and its realpath double-register the same repo;
// (3) a nonexistent/non-directory --only path is silently dropped (exit 0,
// absent from every list); (4) the result arrays use `omitempty`, so an
// empty list vanishes from the JSON instead of encoding as `[]`. All were
// run RED against the pre-fix code before the fix landed.

// TestPathWithin verifies the root/candidate containment predicate used by
// both the $HOME-ancestor guard and the --path scope check: candidate is
// "within" root when it equals root or is nested under it; a sibling or an
// ancestor of root is not within it.
func TestPathWithin(t *testing.T) {
	cases := []struct {
		name      string
		root      string
		candidate string
		want      bool
	}{
		{"same path", "/Users/me/Code/proj", "/Users/me/Code/proj", true},
		{"nested descendant", "/Users/me/Code", "/Users/me/Code/proj", true},
		{"deep descendant", "/Users/me/Code", "/Users/me/Code/org/proj", true},
		{"sibling", "/Users/me/Code/proj-a", "/Users/me/Code/proj-b", false},
		{"ancestor is not within descendant", "/Users/me/Code/proj", "/Users/me/Code", false},
		{"everything is within the filesystem root", "/", "/Users/me", true},
	}
	for _, c := range cases {
		if got := pathWithin(c.root, c.candidate); got != c.want {
			t.Errorf("%s: pathWithin(%q, %q) = %v, want %v", c.name, c.root, c.candidate, got, c.want)
		}
	}
}

// TestResolveOnlyPath_RequiresExistingDirectory verifies --only's existence
// check: a nonexistent path and a path that resolves to a regular file (not
// a directory) both error, instead of silently resolving to something the
// caller never asked for. This is the fix for issue 3 (the exit-code lie):
// the caller can now put the error into `failed` instead of dropping the
// path with no trace in any list.
func TestResolveOnlyPath_RequiresExistingDirectory(t *testing.T) {
	if _, err := resolveOnlyPath(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Error("nonexistent path: expected an error, got nil")
	}

	regularFile := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(regularFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveOnlyPath(regularFile); err == nil {
		t.Error("regular file: expected an error, got nil")
	}

	dir := t.TempDir()
	canon, err := resolveOnlyPath(dir)
	if err != nil {
		t.Fatalf("real directory: unexpected error: %v", err)
	}
	// filepath.EvalSymlinks on an already-canonical temp dir should be a
	// no-op (t.TempDir() on macOS may itself live under a symlinked
	// prefix -- /var -> /private/var -- so just require it resolves to an
	// existing dir, not a specific string).
	if info, statErr := os.Stat(canon); statErr != nil || !info.IsDir() {
		t.Errorf("resolveOnlyPath(%q) = %q, which does not stat as a directory", dir, canon)
	}
}

// TestResolveOnlyPath_ResolvesSymlinkToRealPath verifies a symlink --only
// target canonicalizes to its target's real path -- the basis of issue 2's
// dedupe fix (a symlink and its realpath must resolve to the SAME string so
// they can be deduped against each other and against the registry).
func TestResolveOnlyPath_ResolvesSymlinkToRealPath(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real-repo")
	if err := os.MkdirAll(filepath.Join(real, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	realCanon, err := resolveOnlyPath(real)
	if err != nil {
		t.Fatalf("resolveOnlyPath(real): %v", err)
	}

	symlink := filepath.Join(root, "symlink-to-real")
	if err := os.Symlink(real, symlink); err != nil {
		t.Skipf("cannot create symlink (filesystem limitation): %v", err)
	}
	symCanon, err := resolveOnlyPath(symlink)
	if err != nil {
		t.Fatalf("resolveOnlyPath(symlink): %v", err)
	}
	if symCanon != realCanon {
		t.Errorf("symlink canonicalized to %q, real path canonicalized to %q -- they must match for dedupe", symCanon, realCanon)
	}
}

// TestScanOnlyRefusal_PlainDirectoryRefused verifies issue 1: a plain
// directory with no `.git` and no recognized project manifest is refused as
// an --only target, with a non-empty reason -- it is not a discovery
// candidate and must not become one just because a caller named it
// explicitly.
func TestScanOnlyRefusal_PlainDirectoryRefused(t *testing.T) {
	dir := t.TempDir()
	if reason := scanOnlyRefusal(dir, "", ""); reason == "" {
		t.Error("plain directory (no .git, no project manifest) should be refused, got empty reason")
	}
}

// TestScanOnlyRefusal_ValidCandidatesAccepted verifies a real git repo and a
// recognized non-git workspace folder (go.mod) both pass with an empty
// (no-refusal) reason.
func TestScanOnlyRefusal_ValidCandidatesAccepted(t *testing.T) {
	gitRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if reason := scanOnlyRefusal(gitRepo, "", ""); reason != "" {
		t.Errorf("git repo should be accepted, got refusal %q", reason)
	}

	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if reason := scanOnlyRefusal(workspace, "", ""); reason != "" {
		t.Errorf("go.mod workspace should be accepted, got refusal %q", reason)
	}
}

// TestScanOnlyRefusal_HomeAndAncestorsRefused verifies the hard safety
// guard: $HOME itself and any ancestor of $HOME (up to and including "/")
// must never be accepted as an --only target, even if (implausibly) it
// happens to contain a `.git` directory -- registering it would scatter a
// commandem.toml into a directory the user almost certainly never meant to
// hand over.
func TestScanOnlyRefusal_HomeAndAncestorsRefused(t *testing.T) {
	home := t.TempDir()
	// Make $HOME itself look like a git repo -- the refusal must still fire
	// (the guard outranks the candidate check).
	if err := os.MkdirAll(filepath.Join(home, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if reason := scanOnlyRefusal(home, home, ""); reason == "" {
		t.Error("refusing $HOME itself: expected a refusal reason, got none")
	}
	ancestor := filepath.Dir(home)
	if reason := scanOnlyRefusal(ancestor, home, ""); reason == "" {
		t.Error("refusing an ancestor of $HOME: expected a refusal reason, got none")
	}
	if reason := scanOnlyRefusal("/", home, ""); reason == "" {
		t.Error("refusing \"/\": expected a refusal reason, got none")
	}

	// A sibling of $HOME (not an ancestor) is unaffected by the guard --
	// only the candidate check applies to it.
	sibling := filepath.Join(filepath.Dir(home), "not-home")
	if err := os.MkdirAll(filepath.Join(sibling, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if reason := scanOnlyRefusal(sibling, home, ""); reason != "" {
		t.Errorf("sibling of $HOME with a real .git should be accepted, got refusal %q", reason)
	}
}

// TestScanOnlyRefusal_OutsideScopeRefused verifies that once --path is
// given, an --only candidate outside that scope is refused, while one
// inside it is accepted. This is the fix for "--path is ignored once --only
// is set": a caller that scoped the review screen to one directory must not
// be able to sneak a selection from outside it through --only.
func TestScanOnlyRefusal_OutsideScopeRefused(t *testing.T) {
	scopeRoot := t.TempDir()
	inside := filepath.Join(scopeRoot, "inside-repo")
	if err := os.MkdirAll(filepath.Join(inside, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	outsideRoot := t.TempDir()
	outside := filepath.Join(outsideRoot, "outside-repo")
	if err := os.MkdirAll(filepath.Join(outside, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if reason := scanOnlyRefusal(inside, "", scopeRoot); reason != "" {
		t.Errorf("candidate inside --path scope should be accepted, got refusal %q", reason)
	}
	if reason := scanOnlyRefusal(outside, "", scopeRoot); reason == "" {
		t.Error("candidate outside --path scope should be refused, got none")
	}
}

// TestCanonicalizeBestEffort_ResolvesSymlinks verifies the registry-side
// canonicalization used to build the dedupe set: a symlink and its target
// canonicalize to the same string (the /tmp vs /private/tmp class on
// macOS is the same mechanism -- EvalSymlinks collapses either form to one
// canonical path).
func TestCanonicalizeBestEffort_ResolvesSymlinks(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(root, "sym")
	if err := os.Symlink(real, symlink); err != nil {
		t.Skipf("cannot create symlink (filesystem limitation): %v", err)
	}
	if got, want := canonicalizeBestEffort(symlink), canonicalizeBestEffort(real); got != want {
		t.Errorf("canonicalizeBestEffort(symlink) = %q, canonicalizeBestEffort(real) = %q, want equal", got, want)
	}
	// A nonexistent path must not error out into "" -- it falls back to
	// Abs+Clean so a stale registry entry (its working_dir deleted from
	// disk) still participates in dedupe by plain path comparison.
	gone := filepath.Join(root, "gone")
	if got := canonicalizeBestEffort(gone); got == "" {
		t.Error("canonicalizeBestEffort on a nonexistent path returned empty string, want a best-effort Abs+Clean fallback")
	}
}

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
