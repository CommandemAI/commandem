package claudemdaudit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFixtureRepo creates a tiny repo tree under t.TempDir() with the given
// files (relative path -> content) so path/link existence checks have
// something real to resolve against.
func writeFixtureRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return dir
}

// managedBlock is defined in corpus.go (a non-test file, since the
// precision corpus needs it too).

// ---- empty / sparse: must grade F -----------------------------------

func TestAudit_OneLineDoc_GradesF(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	content := "# TODO\n"
	rep := Audit(dir, content)
	if rep.Grade != GradeF {
		t.Errorf("grade = %s, want F (score %d, findings %+v)", rep.Grade, rep.Score, rep.Findings)
	}
	gaps := rep.TopGaps(2)
	if len(gaps) == 0 {
		t.Fatal("expected at least one top gap for a near-empty doc")
	}
	var sawCommands, sawSections bool
	for _, f := range rep.Findings {
		if f.Check == "commands" {
			sawCommands = true
		}
		if f.Check == "missing_section" {
			sawSections = true
		}
	}
	if !sawCommands {
		t.Error("expected a 'commands' finding naming the missing build/test commands")
	}
	if !sawSections {
		t.Error("expected a 'missing_section' finding naming missing architecture/sections")
	}
}

func TestAudit_EmptyDoc_GradesF(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	rep := Audit(dir, "")
	if rep.Grade != GradeF {
		t.Errorf("grade = %s, want F for a totally empty file", rep.Grade)
	}
}

// ---- rich, current doc: must grade A --------------------------------

func richDocContent() string {
	var b strings.Builder
	b.WriteString("# Example Project\n\n")
	b.WriteString("## Build and test\n\n")
	b.WriteString("Build everything with `go build ./...` and run the suite with\n")
	b.WriteString("`go test ./...` before you push.\n\n")
	b.WriteString("## Architecture\n\n")
	b.WriteString("See `docs/ARCHITECTURE.md` for the full directory layout. The entry\n")
	b.WriteString("point lives at `cmd/app/main.go` and the core logic is under\n")
	b.WriteString("`internal/foo/foo.go`. Read more in [the architecture doc](docs/ARCHITECTURE.md).\n\n")
	b.WriteString("## Conventions\n\n")
	b.WriteString("Follow Conventional Commits for every commit message; `gofmt` and\n")
	b.WriteString("`go vet` run in CI before merge.\n\n")
	b.WriteString(managedBlock("Never commit directly to `main` without an approved review."))
	return b.String()
}

func TestAudit_RichCurrentDoc_GradesA(t *testing.T) {
	dir := writeFixtureRepo(t, map[string]string{
		"go.mod":               "module example\n",
		"cmd/app/main.go":      "package main\n\nfunc main() {}\n",
		"internal/foo/foo.go":  "package foo\n",
		"docs/ARCHITECTURE.md": "# Architecture\n",
	})
	rep := Audit(dir, richDocContent())
	if rep.Grade != GradeA {
		t.Errorf("grade = %s, want A (score %d, findings %+v)", rep.Grade, rep.Score, rep.Findings)
	}
	if rep.Score < 90 {
		t.Errorf("score = %d, want >= 90", rep.Score)
	}
	if !rep.HasManagedBlock {
		t.Error("expected HasManagedBlock = true")
	}
}

// ---- Python stdlib unittest / pip-install command recognition ---------
//
// Trigger: a freshly scaffolded `commandem new --template python` project
// graded C/78 on its own CLAUDE.md -- the exact content
// cmd/commandem/new.go's pythonBuildSection/pythonTestSection generate.
// Traced via Audit() against that real generated content: the "commands"
// finding fired for a MISSING BUILD command (`pip install -e .` was not
// recognized by buildCmdRe), not a missing test command -- the stdlib
// `python3 -m unittest discover ...` test command happened to be rescued
// only because the generated prose parenthetically also names `pytest` in
// its own backtick span, which testCmdRe already recognized. That rescue
// is incidental: drop the "(`pytest` also discovers these tests...)" aside
// and test-command recognition breaks outright, since bare `unittest` was
// never in testCmdRe. Both gaps are fixed below.

func TestAudit_PythonStdlibUnittestAndPipInstall_RecognizedAsCommands(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	var b strings.Builder
	b.WriteString("# Example Python Project\n\n")
	b.WriteString("## Build & Run\n\n")
	b.WriteString("No separate build step. Package it with `pip install -e .` once you add a real entry point.\n\n")
	b.WriteString("## Testing\n\n")
	// Deliberately WITHOUT the incidental `pytest` mention, so this test
	// exercises stdlib unittest recognition on its own merit, not rescued
	// by a second, unrelated tool name landing in the same check.
	b.WriteString("`python3 -m unittest discover -s tests -p \"*_test.py\"` before you push.\n\n")
	b.WriteString("## Architecture\n\nEverything lives at the project root today.\n\n")
	b.WriteString("## Code style\n\n`ruff check .` and `ruff format .`.\n")
	rep := Audit(dir, b.String())
	for _, f := range rep.Findings {
		if f.Check == "commands" {
			t.Errorf("unexpected commands finding: %+v (pip install / stdlib unittest should both be recognized)", f)
		}
	}
	if rep.Grade != GradeA {
		t.Errorf("grade = %s, want A once pip install + unittest are both recognized (score %d, findings %+v)", rep.Grade, rep.Score, rep.Findings)
	}
}

// TestAudit_UnittestMentionedInProseOnly_StillFlagged is the matcher's
// negative control: a prose sentence that merely mentions "unittest" with
// no backticked command at all must NOT satisfy the test-command check --
// collectCodeSpans only ever feeds scoreCommands backticked content, so a
// naive word-list expansion that somehow scanned prose too would be caught
// here.
func TestAudit_UnittestMentionedInProseOnly_StillFlagged(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	var b strings.Builder
	b.WriteString("# Example Python Project\n\n")
	b.WriteString("## Build & Run\n\n`pip install -e .`\n\n")
	b.WriteString("## Testing\n\n")
	b.WriteString("We rely on Python's unittest module for our test suite; no command is documented here.\n\n")
	b.WriteString("## Architecture\n\nEverything lives at the project root today.\n\n")
	b.WriteString("## Code style\n\n`ruff check .` and `ruff format .`.\n")
	rep := Audit(dir, b.String())
	var found *Finding
	for i, f := range rep.Findings {
		if f.Check == "commands" {
			found = &rep.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("expected a commands finding: a prose-only mention of 'unittest' must not satisfy the test-command check; findings=%+v", rep.Findings)
	}
	if !strings.Contains(found.Message, "test") {
		t.Errorf("commands finding should name the missing test command, got %q", found.Message)
	}
}

// ---- stale path reference --------------------------------------------

// stale_path is Informational (demoted after measuring 0% real-world
// precision, the claudemd quality precision note (internal)): a genuine hit still
// surfaces as a finding, but -- unlike before that demotion -- it must NOT
// move Score/Grade, since the same heuristic fires just as readily on a
// Go symbol reference or an API route as on an actually-moved file.
func TestAudit_StalePathReference_Flagged(t *testing.T) {
	dir := writeFixtureRepo(t, map[string]string{
		"go.mod": "module example\n",
	})
	content := richDocContentWithPath("internal/gone/gone.go")
	rep := Audit(dir, content)
	var found *Finding
	for i, f := range rep.Findings {
		if f.Check == "stale_path" && strings.Contains(f.Message, "internal/gone/gone.go") {
			found = &rep.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("expected a stale_path finding naming internal/gone/gone.go; findings=%+v", rep.Findings)
	}
	if !found.Informational {
		t.Error("stale_path finding must be Informational (not counted in the grade)")
	}
	if rep.Grade != GradeA {
		t.Errorf("grade = %s, want A -- an Informational finding must not degrade the grade (score %d)", rep.Grade, rep.Score)
	}
}

func richDocContentWithPath(path string) string {
	var b strings.Builder
	b.WriteString("# Example Project\n\n")
	b.WriteString("## Build and test\n\n")
	b.WriteString("Build with `go build ./...` and test with `go test ./...`.\n\n")
	b.WriteString("## Architecture\n\n")
	b.WriteString("Core logic lives at `" + path + "`.\n\n")
	b.WriteString("## Conventions\n\nFollow Conventional Commits; `gofmt` runs in CI.\n\n")
	return b.String()
}

// Control: an external Go import path (contains a dot before the first
// slash) must NOT be flagged as a stale repo-relative path.
func TestAudit_ExternalImportPath_NotFlaggedStale(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	content := "# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n" +
		"## Architecture\n\nUses `golang.org/x/sync/errgroup` for fan-out.\n\n" +
		"## Conventions\n\nConventional Commits; `gofmt` runs in CI.\n"
	rep := Audit(dir, content)
	for _, f := range rep.Findings {
		if f.Check == "stale_path" {
			t.Errorf("external import path wrongly flagged as stale: %+v", f)
		}
	}
}

// Control: a glob pattern must not be flagged as a stale path.
func TestAudit_GlobPattern_NotFlaggedStale(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	content := "# P\n\n## Build and test\n\n`go build ./...` and `go test ./...` cover `internal/*/foo_test.go`.\n\n" +
		"## Architecture\n\nSee the layout.\n\n## Conventions\n\nConventional Commits; `gofmt`.\n"
	rep := Audit(dir, content)
	for _, f := range rep.Findings {
		if f.Check == "stale_path" {
			t.Errorf("glob pattern wrongly flagged as stale: %+v", f)
		}
	}
}

// ---- dead markdown link ------------------------------------------------

func TestAudit_DeadMarkdownLink_Flagged(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	content := "# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n" +
		"## Architecture\n\nSee [the design doc](docs/DESIGN.md) for details.\n\n" +
		"## Conventions\n\nConventional Commits; `gofmt`.\n"
	rep := Audit(dir, content)
	var found *Finding
	for i, f := range rep.Findings {
		if f.Check == "dead_link" && strings.Contains(f.Message, "docs/DESIGN.md") {
			found = &rep.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("expected a dead_link finding naming docs/DESIGN.md; findings=%+v", rep.Findings)
	}
	if !found.Informational {
		t.Error("dead_link finding must be Informational (not counted in the grade; see docs/claudemd-quality-precision.md)")
	}
}

func TestAudit_ExternalLink_NotFlaggedDead(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	content := "# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n" +
		"## Architecture\n\nSee [upstream docs](https://example.com/docs) and [the anchor](#conventions).\n\n" +
		"## Conventions\n\nConventional Commits; `gofmt`.\n"
	rep := Audit(dir, content)
	for _, f := range rep.Findings {
		if f.Check == "dead_link" {
			t.Errorf("external/anchor link wrongly flagged as dead: %+v", f)
		}
	}
}

// ---- secrets ------------------------------------------------------------

func TestAudit_Secret_ForcesF(t *testing.T) {
	dir := writeFixtureRepo(t, map[string]string{
		"go.mod":               "module example\n",
		"cmd/app/main.go":      "package main\n",
		"internal/foo/foo.go":  "package foo\n",
		"docs/ARCHITECTURE.md": "# Architecture\n",
	})
	content := richDocContent() + "\nDeploy key: `sk-ant-abcdefghijklmnopqrstuvwxyz0123456789`\n"
	rep := Audit(dir, content)
	if rep.Grade != GradeF {
		t.Errorf("grade = %s, want F when a secret is present (score %d)", rep.Grade, rep.Score)
	}
	var found bool
	for _, f := range rep.Findings {
		if f.Check == "secret" {
			found = true
		}
	}
	if !found {
		t.Error("expected a secret finding")
	}
}

// ---- contradiction with the managed block ------------------------------

func TestAudit_ContradictionWithManagedBlock_Flagged(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	managed := managedBlock("Never run `git stash` in a workbench: stashes are shared across " +
		"every worktree of the repository and a pop can apply another lane's changes.")
	content := "# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n" +
		"## Architecture\n\nSee the layout.\n\n## Conventions\n\n" +
		"If you need to set work aside quickly, run `git stash` and restore it when you are ready.\n\n" +
		managed
	rep := Audit(dir, content)
	var found *Finding
	for i, f := range rep.Findings {
		if f.Check == "contradiction" {
			found = &rep.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("expected a contradiction finding; findings=%+v", rep.Findings)
	}
	if !found.Informational {
		t.Error("contradiction finding must be Informational (not counted in the grade; see docs/claudemd-quality-precision.md)")
	}
}

// Control: an unrelated, low-overlap mention of the same word ("stash")
// must NOT be flagged as a contradiction.
func TestAudit_UnrelatedMention_NotFlaggedContradiction(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	managed := managedBlock("Never run `git stash` in a workbench: stashes are shared across " +
		"every worktree of the repository and a pop can apply another lane's changes.")
	content := "# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n" +
		"## Architecture\n\nA stash of notes from past incidents lives under memory/ for later reference.\n\n" +
		"## Conventions\n\nConventional Commits; `gofmt`.\n\n" +
		managed
	rep := Audit(dir, content)
	for _, f := range rep.Findings {
		if f.Check == "contradiction" {
			t.Errorf("unrelated 'stash' mention wrongly flagged as contradiction: %+v", f)
		}
	}
}

// ---- oversized content --------------------------------------------------

func TestAudit_OversizedContent_Degraded(t *testing.T) {
	dir := writeFixtureRepo(t, nil)
	var b strings.Builder
	b.WriteString("# P\n\n## Build and test\n\n`go build ./...` / `go test ./...`.\n\n")
	b.WriteString("## Architecture\n\nConventional Commits; `gofmt`.\n\n## Conventions\n\n")
	for i := 0; i < 9000; i++ {
		b.WriteString("word ")
	}
	rep := Audit(dir, b.String())
	if rep.Grade == GradeA {
		t.Errorf("grade = A, want an oversized doc degraded (score %d)", rep.Score)
	}
	var found bool
	for _, f := range rep.Findings {
		if f.Check == "size_budget" {
			found = true
		}
	}
	if !found {
		t.Error("expected a size_budget finding for an oversized doc")
	}
}

// ---- no managed block at all: must not crash / must not force F --------

func TestAudit_NoManagedBlock_StillScoresOnMerit(t *testing.T) {
	dir := writeFixtureRepo(t, map[string]string{
		"go.mod":               "module example\n",
		"cmd/app/main.go":      "package main\n",
		"internal/foo/foo.go":  "package foo\n",
		"docs/ARCHITECTURE.md": "# Architecture\n",
	})
	rep := Audit(dir, richDocContent0())
	if rep.HasManagedBlock {
		t.Error("expected HasManagedBlock = false")
	}
	if rep.Grade != GradeA {
		t.Errorf("grade = %s, want A for a good doc with no managed block (score %d)", rep.Grade, rep.Score)
	}
}

func richDocContent0() string {
	var b strings.Builder
	b.WriteString("# Example Project\n\n")
	b.WriteString("## Build and test\n\n")
	b.WriteString("Build everything with `go build ./...` and run the suite with\n")
	b.WriteString("`go test ./...` before you push.\n\n")
	b.WriteString("## Architecture\n\n")
	b.WriteString("See `docs/ARCHITECTURE.md` for the full directory layout. The entry\n")
	b.WriteString("point lives at `cmd/app/main.go` and the core logic is under\n")
	b.WriteString("`internal/foo/foo.go`.\n\n")
	b.WriteString("## Conventions\n\n")
	b.WriteString("Follow Conventional Commits for every commit message; `gofmt` and\n")
	b.WriteString("`go vet` run in CI before merge.\n")
	return b.String()
}
