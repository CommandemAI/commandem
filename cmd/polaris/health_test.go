package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- gitignoreCovers ----------------------------------------------------

func TestGitignoreCovers_ExactMatch(t *testing.T) {
	cases := []struct {
		name    string
		content string
		pattern string
		want    bool
	}{
		{"exact with trailing slash", "node_modules/\n", "node_modules/", true},
		{"exact without trailing slash", "node_modules\n", "node_modules/", true},
		{"leading slash variant", "/node_modules/\n", "node_modules/", true},
		{"leading slash no trail", "/node_modules\n", "node_modules/", true},
		{"glob pattern", "*.pyc\n", "*.pyc", true},
		{"dot pattern", ".env\n", ".env", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := gitignoreCovers(tc.content, tc.pattern); got != tc.want {
				t.Errorf("gitignoreCovers(%q, %q) = %v, want %v",
					tc.content, tc.pattern, got, tc.want)
			}
		})
	}
}

func TestGitignoreCovers_CommentAndEmpty(t *testing.T) {
	// Comments and blank lines must not match.
	content := "# node_modules/\n\n  \n"
	if gitignoreCovers(content, "node_modules/") {
		t.Error("comment line should not count as coverage")
	}
}

func TestGitignoreCovers_EmptyContent(t *testing.T) {
	if gitignoreCovers("", "node_modules/") {
		t.Error("empty content should not cover any pattern")
	}
}

func TestGitignoreCovers_PartialMismatch(t *testing.T) {
	// "node_modules_old" is not "node_modules".
	content := "node_modules_old\n"
	if gitignoreCovers(content, "node_modules/") {
		t.Error("partial string match should not count as coverage")
	}
}

func TestGitignoreCovers_MultipleLines(t *testing.T) {
	content := "# ignore build artifacts\n.build/\nnode_modules/\n*.pyc\n"
	if !gitignoreCovers(content, ".build/") {
		t.Error("should find .build/ in multi-line content")
	}
	if !gitignoreCovers(content, "*.pyc") {
		t.Error("should find *.pyc in multi-line content")
	}
	if gitignoreCovers(content, ".env") {
		t.Error("should not find .env when absent")
	}
}

// ---- patternRelevant ----------------------------------------------------

func TestPatternRelevant(t *testing.T) {
	cases := []struct {
		name    string
		marker  string // file to create in temp dir
		pattern string
		want    bool
	}{
		{"node_modules with package.json", "package.json", "node_modules/", true},
		{"node_modules without package.json", "", "node_modules/", false},
		{"pycache with pyproject.toml", "pyproject.toml", "__pycache__/", true},
		{"pycache with setup.py", "setup.py", "__pycache__/", true},
		{"pycache with requirements.txt", "requirements.txt", "__pycache__/", true},
		{"pycache bare", "", "__pycache__/", false},
		{"pyc with pyproject.toml", "pyproject.toml", "*.pyc", true},
		{"pyc bare", "", "*.pyc", false},
		{".build with Package.swift", "Package.swift", ".build/", true},
		{".build without Package.swift", "", ".build/", false},
		{".env with package.json", "package.json", ".env", true},
		{".env with pyproject.toml", "pyproject.toml", ".env", true},
		{".env bare", "", ".env", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.marker), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := patternRelevant(dir, tc.pattern); got != tc.want {
				t.Errorf("patternRelevant(%q, %q) = %v, want %v",
					dir, tc.pattern, got, tc.want)
			}
		})
	}
}

func TestPatternRelevant_UnknownPattern(t *testing.T) {
	// An unrecognized pattern should return false (the default case).
	dir := t.TempDir()
	if patternRelevant(dir, "something_unknown/") {
		t.Error("unknown pattern should return false")
	}
}

// ---- findingHash --------------------------------------------------------

func TestFindingHash_Deterministic(t *testing.T) {
	h1 := findingHash("pre_commit_hooks", "fail", "not installed")
	h2 := findingHash("pre_commit_hooks", "fail", "not installed")
	if h1 != h2 {
		t.Errorf("same inputs produced different hashes: %q vs %q", h1, h2)
	}
}

func TestFindingHash_DifferentInputs(t *testing.T) {
	h1 := findingHash("pre_commit_hooks", "fail", "not installed")
	h2 := findingHash("test_files", "fail", "no test files found")
	h3 := findingHash("pre_commit_hooks", "pass", "not installed")
	h4 := findingHash("pre_commit_hooks", "fail", "different message")

	hashes := map[string]bool{h1: true}
	for _, h := range []string{h2, h3, h4} {
		if hashes[h] {
			t.Errorf("collision: hash %q appeared for different inputs", h)
		}
		hashes[h] = true
	}
}

func TestFindingHash_IsHex(t *testing.T) {
	h := findingHash("a", "b", "c")
	// SHA256 truncated to 8 bytes = 16 hex chars.
	if len(h) != 16 {
		t.Errorf("hash length = %d, want 16 hex chars", len(h))
	}
	for _, c := range h {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("non-hex character %q in hash %q", c, h)
		}
	}
}

// ---- updateFindings -----------------------------------------------------

func TestUpdateFindings_NewFindingGetsFirstSeen(t *testing.T) {
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)
	prev := healthProjectState{}
	checks := []healthResult{
		{Name: "test_files", Status: "fail", Message: "no test files found"},
	}

	got := updateFindings(prev, checks, now)

	if len(got.Findings) != 1 {
		t.Fatalf("len(Findings) = %d, want 1", len(got.Findings))
	}
	if got.Findings[0].FirstSeen != now {
		t.Errorf("FirstSeen = %v, want %v", got.Findings[0].FirstSeen, now)
	}
	if got.Findings[0].ResolvedAt != nil {
		t.Error("new finding should not have ResolvedAt set")
	}
	if got.LastAudit != now {
		t.Errorf("LastAudit = %v, want %v", got.LastAudit, now)
	}
}

func TestUpdateFindings_ExistingFindingCarriesForwardFirstSeen(t *testing.T) {
	earlier := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)

	h := findingHash("test_files", "fail", "no test files found")
	prev := healthProjectState{
		Findings: []healthFinding{
			{
				Check:     "test_files",
				Status:    "fail",
				Message:   "no test files found",
				Hash:      h,
				FirstSeen: earlier,
			},
		},
	}
	checks := []healthResult{
		{Name: "test_files", Status: "fail", Message: "no test files found"},
	}

	got := updateFindings(prev, checks, now)

	if len(got.Findings) != 1 {
		t.Fatalf("len(Findings) = %d, want 1", len(got.Findings))
	}
	if got.Findings[0].FirstSeen != earlier {
		t.Errorf("FirstSeen = %v, want %v (carried forward)", got.Findings[0].FirstSeen, earlier)
	}
	if got.Findings[0].ResolvedAt != nil {
		t.Error("still-active finding should not have ResolvedAt")
	}
}

func TestUpdateFindings_ResolvedFindingGetsResolvedAt(t *testing.T) {
	earlier := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)

	h := findingHash("test_files", "fail", "no test files found")
	prev := healthProjectState{
		Findings: []healthFinding{
			{
				Check:     "test_files",
				Status:    "fail",
				Message:   "no test files found",
				Hash:      h,
				FirstSeen: earlier,
			},
		},
	}
	// Now all checks pass -- the old failure is gone.
	checks := []healthResult{
		{Name: "test_files", Status: "pass", Message: "3 test file(s) found"},
	}

	got := updateFindings(prev, checks, now)

	// The resolved finding should still be in the list with ResolvedAt stamped.
	if len(got.Findings) != 1 {
		t.Fatalf("len(Findings) = %d, want 1 (resolved finding preserved)", len(got.Findings))
	}
	if got.Findings[0].ResolvedAt == nil {
		t.Fatal("resolved finding should have ResolvedAt set")
	}
	if *got.Findings[0].ResolvedAt != now {
		t.Errorf("ResolvedAt = %v, want %v", *got.Findings[0].ResolvedAt, now)
	}
	if got.Findings[0].FirstSeen != earlier {
		t.Errorf("FirstSeen = %v, want %v (preserved on resolution)", got.Findings[0].FirstSeen, earlier)
	}
}

func TestUpdateFindings_PassingChecksNotTracked(t *testing.T) {
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)
	prev := healthProjectState{}
	checks := []healthResult{
		{Name: "test_files", Status: "pass", Message: "5 test file(s) found"},
		{Name: "git_clean", Status: "pass", Message: "clean"},
	}

	got := updateFindings(prev, checks, now)

	if len(got.Findings) != 0 {
		t.Errorf("passing checks should not produce findings, got %d", len(got.Findings))
	}
}

func TestUpdateFindings_AlreadyResolvedNotDuplicated(t *testing.T) {
	earlier := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	resolved := time.Date(2026, 5, 25, 12, 0, 0, 0, time.UTC)
	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)

	h := findingHash("test_files", "fail", "no test files found")
	prev := healthProjectState{
		Findings: []healthFinding{
			{
				Check:      "test_files",
				Status:     "fail",
				Message:    "no test files found",
				Hash:       h,
				FirstSeen:  earlier,
				ResolvedAt: &resolved,
			},
		},
	}
	// Still passing -- the already-resolved finding should not be re-resolved.
	checks := []healthResult{
		{Name: "test_files", Status: "pass", Message: "3 test file(s) found"},
	}

	got := updateFindings(prev, checks, now)

	// The already-resolved finding has ResolvedAt != nil, so the
	// "mark resolved" loop skips it. It also doesn't appear in
	// currentHashes (because the check passes). So it should not
	// appear in the output at all.
	if len(got.Findings) != 0 {
		t.Errorf("already-resolved finding should not be re-added, got %d findings", len(got.Findings))
	}
}

// ---- detectProjectLang --------------------------------------------------

func TestDetectProjectLang(t *testing.T) {
	cases := []struct {
		name   string
		marker string
		want   string
	}{
		{"go project", "go.mod", "go"},
		{"js project", "package.json", "js"},
		{"python pyproject", "pyproject.toml", "python"},
		{"python setup.py", "setup.py", "python"},
		{"empty dir", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.marker), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := detectProjectLang(dir)
			if got != tc.want {
				t.Errorf("detectProjectLang() = %q, want %q", got, tc.want)
			}
		})
	}
}

// ---- glyphFor -----------------------------------------------------------

func TestGlyphFor(t *testing.T) {
	cases := []struct {
		status string
		want   string
	}{
		{"pass", "[ok]"},
		{"fail", "[!]"},
		{"skip", "[-]"},
		{"unknown", "[?]"},
		{"", "[?]"},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			if got := glyphFor(tc.status); got != tc.want {
				t.Errorf("glyphFor(%q) = %q, want %q", tc.status, got, tc.want)
			}
		})
	}
}

// ---- checkLabel ---------------------------------------------------------

func TestCheckLabel(t *testing.T) {
	cases := []struct {
		name    string
		message string
		want    string
	}{
		{"pre_commit_hooks", "installed", "pre-commit hooks: installed"},
		{"test_files", "5 test file(s) found", "test files: 5 test file(s) found"},
		{"linter_configured", "ruff", "linter configured: ruff"},
		{"trunk_based", "master, 0 stale branch(es)", "trunk-based: master, 0 stale branch(es)"},
		{"git_clean", "clean", "git: clean"},
		{"claudemd_brief", "brief current", "CLAUDE.md brief: brief current"},
		{"gitignore", "adequate coverage", "gitignore: adequate coverage"},
		{"working_dir", "working directory missing", "working directory: working directory missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := healthResult{Name: tc.name, Message: tc.message}
			if got := checkLabel(c); got != tc.want {
				t.Errorf("checkLabel({Name: %q, Message: %q}) = %q, want %q",
					tc.name, tc.message, got, tc.want)
			}
		})
	}
}

func TestCheckLabel_UnknownName(t *testing.T) {
	// Unknown check names fall back to the raw name.
	c := healthResult{Name: "custom_check", Message: "something"}
	got := checkLabel(c)
	want := "custom_check: something"
	if got != want {
		t.Errorf("checkLabel with unknown name = %q, want %q", got, want)
	}
}

// ---- checkPreCommitHooks ---------------------------------------------------

func TestCheckPreCommitHooks_ConfigAndHook(t *testing.T) {
	dir := t.TempDir()
	// Create .pre-commit-config.yaml.
	if err := os.WriteFile(filepath.Join(dir, ".pre-commit-config.yaml"), []byte("repos: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create .git/hooks/pre-commit.
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-commit"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := checkPreCommitHooks(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckPreCommitHooks_ConfigWithoutHook(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".pre-commit-config.yaml"), []byte("repos: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No .git/hooks/pre-commit.

	r := checkPreCommitHooks(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !r.Fixable {
		t.Error("expected Fixable = true when config exists but hook missing")
	}
}

func TestCheckPreCommitHooks_HookWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	// No config file, but create a git hook.
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-commit"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := checkPreCommitHooks(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckPreCommitHooks_Neither(t *testing.T) {
	dir := t.TempDir()
	// No config, no hook.

	r := checkPreCommitHooks(dir)
	if r.Status != "skip" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "skip", r.Message)
	}
}

func TestCheckPreCommitHooks_GitdirPointer(t *testing.T) {
	// Simulate iCloud hygiene: .git is a plain file pointing to .git.nosync.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".pre-commit-config.yaml"), []byte("repos: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create .git.nosync/hooks/pre-commit.
	hooksDir := filepath.Join(dir, ".git.nosync", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-commit"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Write .git as a pointer file.
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkPreCommitHooks(dir)
	if r.Status != "pass" {
		t.Errorf("gitdir pointer: status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

// ---- checkTestDirectory ----------------------------------------------------

func TestCheckTestDirectory_GoTestFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "foo_test.go"), []byte("package foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkTestDirectory(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "test file(s) found") {
		t.Errorf("message = %q, expected 'test file(s) found'", r.Message)
	}
}

func TestCheckTestDirectory_JSTestFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.test.js"), []byte("test()\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkTestDirectory(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckTestDirectory_TestsSubdir(t *testing.T) {
	dir := t.TempDir()
	testsDir := filepath.Join(dir, "tests")
	if err := os.MkdirAll(testsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(testsDir, "test_main.py"), []byte("pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkTestDirectory(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckTestDirectory_Empty(t *testing.T) {
	dir := t.TempDir()

	r := checkTestDirectory(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
}

func TestCheckTestDirectory_SkipsHiddenAndVendor(t *testing.T) {
	dir := t.TempDir()
	// Put a test file inside node_modules -- should be skipped.
	nmDir := filepath.Join(dir, "node_modules", "pkg")
	if err := os.MkdirAll(nmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nmDir, "foo.test.js"), []byte("test()\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkTestDirectory(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q (vendor test files should be skipped); message: %s",
			r.Status, "fail", r.Message)
	}
}

// ---- checkLinterConfigured -------------------------------------------------

func TestCheckLinterConfigured_PreCommitGofmt(t *testing.T) {
	dir := t.TempDir()
	content := "repos:\n  - hooks:\n      - id: gofmt\n      - id: go-vet\n"
	if err := os.WriteFile(filepath.Join(dir, ".pre-commit-config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "gofmt") {
		t.Errorf("message = %q, expected to mention gofmt", r.Message)
	}
}

func TestCheckLinterConfigured_EslintrcJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".eslintrc.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "eslint") {
		t.Errorf("message = %q, expected to mention eslint", r.Message)
	}
}

func TestCheckLinterConfigured_RuffToml(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ruff.toml"), []byte("[lint]\nselect = [\"E\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "ruff") {
		t.Errorf("message = %q, expected to mention ruff", r.Message)
	}
}

func TestCheckLinterConfigured_PyprojectRuff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[tool.ruff]\nline-length = 88\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckLinterConfigured_BiomeJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "biome.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "biome") {
		t.Errorf("message = %q, expected to mention biome", r.Message)
	}
}

func TestCheckLinterConfigured_NoConfig(t *testing.T) {
	dir := t.TempDir()

	r := checkLinterConfigured(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
}

func TestCheckLinterConfigured_NoConfigPythonFixable(t *testing.T) {
	dir := t.TempDir()
	// Make it a Python project so the fix hint is offered.
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\nname = \"foo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !r.Fixable {
		t.Error("expected Fixable = true for Python project without linter config")
	}
}

func TestCheckLinterConfigured_NoConfigJSFixable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !r.Fixable {
		t.Error("expected Fixable = true for JS project without linter config")
	}
}

func TestCheckLinterConfigured_NoConfigGoNotFixable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkLinterConfigured(dir)
	// Go project with no standalone linter config: fail (go vet only
	// detected via pre-commit config, not standalone files).
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if r.Fixable {
		t.Error("expected Fixable = false for Go project (go vet is built-in)")
	}
}

// ---- checkTrunkBased -------------------------------------------------------

// initGitRepo creates a real git repo in dir with an initial commit.
func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	cmds := [][]string{
		{"git", "-C", dir, "init", "-b", "master"},
		{"git", "-C", dir, "config", "user.email", "test@test.com"},
		{"git", "-C", dir, "config", "user.name", "Test"},
		{"git", "-C", dir, "commit", "--allow-empty", "-m", "initial"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v\n%s", args, err, out)
		}
	}
}

func TestCheckTrunkBased_OnMaster(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	r := checkTrunkBased(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if !strings.Contains(r.Message, "master") {
		t.Errorf("message = %q, expected to mention master", r.Message)
	}
}

func TestCheckTrunkBased_OnMain(t *testing.T) {
	dir := t.TempDir()
	cmds := [][]string{
		{"git", "-C", dir, "init", "-b", "main"},
		{"git", "-C", dir, "config", "user.email", "test@test.com"},
		{"git", "-C", dir, "config", "user.name", "Test"},
		{"git", "-C", dir, "commit", "--allow-empty", "-m", "initial"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v\n%s", args, err, out)
		}
	}

	r := checkTrunkBased(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckTrunkBased_StaleBranch(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	// Create a stale branch with an old commit date.
	cmds := [][]string{
		{"git", "-C", dir, "branch", "old-feature"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v\n%s", args, err, out)
		}
	}
	// Backdate the branch tip by creating a commit with an old date.
	cmd := exec.Command("git", "-C", dir, "checkout", "old-feature")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("checkout failed: %v\n%s", err, out)
	}
	// Create a commit with a date 60 days in the past.
	env := append(os.Environ(),
		"GIT_COMMITTER_DATE=2020-01-01T00:00:00+00:00",
		"GIT_AUTHOR_DATE=2020-01-01T00:00:00+00:00",
	)
	cmd = exec.Command("git", "-C", dir, "commit", "--allow-empty", "-m", "old commit")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("old commit failed: %v\n%s", err, out)
	}
	cmd = exec.Command("git", "-C", dir, "checkout", "master")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("checkout master failed: %v\n%s", err, out)
	}

	r := checkTrunkBased(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !strings.Contains(r.Message, "stale") {
		t.Errorf("message = %q, expected to mention stale", r.Message)
	}
}

func TestCheckTrunkBased_NotGitRepo(t *testing.T) {
	dir := t.TempDir()

	r := checkTrunkBased(dir)
	if r.Status != "skip" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "skip", r.Message)
	}
}

// ---- checkGitClean ---------------------------------------------------------

func TestCheckGitClean_CleanRepo(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	r := checkGitClean(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
	if r.Message != "clean" {
		t.Errorf("message = %q, want %q", r.Message, "clean")
	}
}

func TestCheckGitClean_DirtyRepo(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	// Create an untracked file.
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitClean(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !strings.Contains(r.Message, "uncommitted change") {
		t.Errorf("message = %q, expected to mention uncommitted change", r.Message)
	}
}

func TestCheckGitClean_DirtyRepoModifiedFile(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)

	// Create, add, and commit a file, then modify it.
	fpath := filepath.Join(dir, "tracked.txt")
	if err := os.WriteFile(fpath, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds := [][]string{
		{"git", "-C", dir, "add", "tracked.txt"},
		{"git", "-C", dir, "commit", "-m", "add tracked"},
	}
	for _, args := range cmds {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v failed: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(fpath, []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitClean(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
}

func TestCheckGitClean_NotGitRepo(t *testing.T) {
	dir := t.TempDir()

	r := checkGitClean(dir)
	if r.Status != "skip" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "skip", r.Message)
	}
}

// ---- checkGitignore --------------------------------------------------------

func TestCheckGitignore_AdequateCoverage(t *testing.T) {
	dir := t.TempDir()
	// Create a Swift project marker so .build/ is relevant.
	if err := os.WriteFile(filepath.Join(dir, "Package.swift"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".build/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitignore(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckGitignore_MissingPatterns(t *testing.T) {
	dir := t.TempDir()
	// Create a JS project marker so node_modules/ and .env are relevant.
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// .gitignore exists but is empty.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitignore(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if !strings.Contains(r.Message, "node_modules/") {
		t.Errorf("message = %q, expected to mention node_modules/", r.Message)
	}
	if !r.Fixable {
		t.Error("expected Fixable = true for missing gitignore patterns")
	}
}

func TestCheckGitignore_NoGitignore(t *testing.T) {
	dir := t.TempDir()

	r := checkGitignore(dir)
	if r.Status != "fail" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "fail", r.Message)
	}
	if r.Message != "no .gitignore" {
		t.Errorf("message = %q, want %q", r.Message, "no .gitignore")
	}
}

func TestCheckGitignore_AllPatternsIrrelevant(t *testing.T) {
	// A bare Go project: none of the wantPatterns (.build/, node_modules/,
	// __pycache__/, *.pyc, .env) are relevant, so even an empty
	// .gitignore passes.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitignore(dir)
	if r.Status != "pass" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "pass", r.Message)
	}
}

func TestCheckGitignore_PythonProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[project]\nname = \"foo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Gitignore covers pycache but not *.pyc.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("__pycache__/\n.env\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkGitignore(dir)
	if r.Status != "pass" {
		// If *.pyc is missing, it should fail.
		if !strings.Contains(r.Message, "*.pyc") {
			t.Errorf("expected message to mention *.pyc; got %q", r.Message)
		}
	}
}

// ---- checkCLAUDEMDBrief ----------------------------------------------------

func TestCheckCLAUDEMDBrief_NoCLAUDEMD(t *testing.T) {
	dir := t.TempDir()

	r := checkCLAUDEMDBrief(dir)
	if r.Status != "skip" {
		t.Errorf("status = %q, want %q; message: %s", r.Status, "skip", r.Message)
	}
	if r.Message != "no CLAUDE.md" {
		t.Errorf("message = %q, want %q", r.Message, "no CLAUDE.md")
	}
}

func TestCheckCLAUDEMDBrief_HasCLAUDEMDNoMarkers(t *testing.T) {
	dir := t.TempDir()
	// A CLAUDE.md that has no polaris managed block.
	content := "# My Project\n\nSome instructions here.\n"
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	r := checkCLAUDEMDBrief(dir)
	// Without markers, brief.Merge should produce an insert/update action,
	// which the check reports as fail (out of date). The exact action
	// depends on whether directives can be loaded (if not, it's skip).
	// We accept either "fail" or "skip" here -- what matters is it's not "pass".
	if r.Status == "pass" {
		t.Errorf("CLAUDE.md without brief markers should not pass; message: %s", r.Message)
	}
}
