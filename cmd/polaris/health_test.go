package main

import (
	"os"
	"path/filepath"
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
