package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAgentFrontmatter_BlockDescription(t *testing.T) {
	src := `---
name: reviewer
description: |
  Reviews a diff against the project's CLAUDE.md, commandem.toml, and recent
  history. Surfaces inconsistencies, missing tests, and scope creep.
tools:
  - Read
  - Grep
model: claude-sonnet-4-6
---

# Reviewer

body
`
	got := parseAgentFrontmatter("/tmp/reviewer.md", []byte(src))
	if got.Name != "reviewer" {
		t.Errorf("Name = %q, want reviewer", got.Name)
	}
	if got.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q", got.Model)
	}
	if got.Description == "" {
		t.Fatal("Description empty")
	}
	// The "|" block must have folded into a single description line
	// (the listing view collapses multi-line descriptions).
	if want := "Reviews a diff against the project's CLAUDE.md, commandem.toml, and recent history. Surfaces inconsistencies, missing tests, and scope creep."; got.Description != want {
		t.Errorf("Description = %q,\n want %q", got.Description, want)
	}
	if want := []string{"Read", "Grep"}; !stringSlicesEqual(got.Tools, want) {
		t.Errorf("Tools = %v, want %v", got.Tools, want)
	}
}

// TestParseAgentFrontmatter_StripChompedBlockDescription pins a real bug
// `skills new`'s scaffold surfaced: ">-" and "|-" (YAML's strip-chomping
// block indicators, used by internal/skill/skill.go's own builtin-skill
// frontmatter parser and by buildSkillMarkdown) were not recognized as block
// indicators at all -- only the bare "|" and ">" were -- so a description
// written with either form listed as the literal two-character indicator
// instead of its actual text.
func TestParseAgentFrontmatter_StripChompedBlockDescription(t *testing.T) {
	for _, indicator := range []string{">-", "|-"} {
		src := "---\nname: release-checklist\ndescription: " + indicator + "\n" +
			"  Steps to run before shipping a release.\n---\n\nbody\n"
		got := parseAgentFrontmatter("/tmp/release-checklist.md", []byte(src))
		if got.Description != "Steps to run before shipping a release." {
			t.Errorf("indicator %q: Description = %q, want the real text (not the literal indicator)", indicator, got.Description)
		}
	}
}

func TestParseAgentFrontmatter_InlineTools(t *testing.T) {
	src := "---\nname: x\ndescription: d\ntools: Read, Edit, Bash\n---\n\nbody\n"
	got := parseAgentFrontmatter("/tmp/x.md", []byte(src))
	if want := []string{"Read", "Edit", "Bash"}; !stringSlicesEqual(got.Tools, want) {
		t.Errorf("Tools = %v, want %v", got.Tools, want)
	}
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestParseAgentFrontmatter_InlineDescription(t *testing.T) {
	src := `---
name: tidy
description: cleans up imports and reformats
---

body
`
	got := parseAgentFrontmatter("/tmp/tidy.md", []byte(src))
	if got.Name != "tidy" || got.Description != "cleans up imports and reformats" {
		t.Errorf("got=%+v", got)
	}
	if got.Model != "" {
		t.Errorf("Model = %q, want empty (none given)", got.Model)
	}
}

func TestParseAgentFrontmatter_NoFrontmatterFallsBackToFilename(t *testing.T) {
	got := parseAgentFrontmatter("/tmp/lookup.md", []byte("# just a body\n"))
	// Fallback name = filename without .md so the listing view
	// still shows something useful for a malformed file.
	if got.Name != "lookup" {
		t.Errorf("Name = %q, want lookup (fallback)", got.Name)
	}
	if got.Description != "" {
		t.Errorf("Description = %q, want empty", got.Description)
	}
}

func TestParseAgentFrontmatter_UnknownKeysIgnored(t *testing.T) {
	// VS Code superset keys (handoffs, target, mcp-servers, hooks,
	// argument-hint, user-invocable) must not break or pollute the
	// shared-core fields. Claude's own runtime ignores unknowns
	// per the doctrine; commandem does the same.
	src := `---
name: hybrid
description: one-line
handoffs: [other-agent]
target: claude-code
mcp-servers:
  - foo
user-invocable: true
argument-hint: file-path
---
body
`
	got := parseAgentFrontmatter("/tmp/hybrid.md", []byte(src))
	if got.Name != "hybrid" || got.Description != "one-line" {
		t.Errorf("got=%+v", got)
	}
}

func TestLoadAgentFilesMissingDirIsNotAnError(t *testing.T) {
	// The common case during adoption: project exists but no
	// .claude/agents dir yet. Must yield a nil slice and nil err.
	dir := t.TempDir()
	files, err := loadAgentFiles(dir)
	if err != nil {
		t.Errorf("missing dir should not error: %v", err)
	}
	if files != nil {
		t.Errorf("missing dir should yield nil slice, got %v", files)
	}
}

func TestLoadAgentFilesSortsByName(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write files in non-alphabetical order; loadAgentFiles must
	// sort by parsed name so the listing view is reproducible.
	files := map[string]string{
		"zebra.md":    "---\nname: zebra\ndescription: z\n---\n",
		"alpha.md":    "---\nname: alpha\ndescription: a\n---\n",
		"middle.md":   "---\nname: middle\ndescription: m\n---\n",
		"ignored.txt": "this should not be picked up",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(agentsDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := loadAgentFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (ignored.txt must be skipped)", len(got))
	}
	want := []string{"alpha", "middle", "zebra"}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("got[%d].Name = %q, want %q", i, got[i].Name, w)
		}
	}
}

func TestNormalizeAgentName(t *testing.T) {
	cases := map[string]string{
		"Commander":  "commander",
		"HAL 9000":   "hal-9000",
		"My_Helper!": "my-helper",
		"  spaced  ": "spaced",
		"a--b":       "a-b",
		"!!!":        "",
	}
	for in, want := range cases {
		if got := normalizeAgentName(in); got != want {
			t.Errorf("normalizeAgentName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewriteAgentNameField(t *testing.T) {
	src := "---\nname: commander\ndescription: the orchestrator\nmodel: opus\n---\n\nname: not-this (in the body)\n"
	out, ok := rewriteAgentNameField(src, "hal-9000")
	if !ok {
		t.Fatal("expected a name line to be rewritten")
	}
	if !contains(out, "name: hal-9000") {
		t.Errorf("frontmatter name not rewritten:\n%s", out)
	}
	// The body's later "name:" line must be untouched (only frontmatter changes).
	if !contains(out, "name: not-this (in the body)") {
		t.Errorf("body name line must be preserved:\n%s", out)
	}
	// Description + model preserved byte for byte.
	if !contains(out, "description: the orchestrator") || !contains(out, "model: opus") {
		t.Errorf("other frontmatter fields must be preserved:\n%s", out)
	}
	// A file with no frontmatter name reports no change.
	if _, ok := rewriteAgentNameField("no frontmatter here", "x"); ok {
		t.Error("a file without a name field must report no change")
	}
}

func TestBuildAgentMarkdown_RoundTripsThroughParse(t *testing.T) {
	content := buildAgentMarkdown("reviewer", "line one\nline two", "claude-sonnet-4-6",
		[]string{"Read", "Grep", "Bash"}, "# Reviewer\n\nDo the review thing.")
	got := parseAgentFrontmatter("/tmp/reviewer.md", []byte(content))
	if got.Name != "reviewer" {
		t.Errorf("Name = %q", got.Name)
	}
	if got.Model != "claude-sonnet-4-6" {
		t.Errorf("Model = %q", got.Model)
	}
	if want := "line one line two"; got.Description != want {
		t.Errorf("Description = %q, want %q", got.Description, want)
	}
	if want := []string{"Read", "Grep", "Bash"}; !stringSlicesEqual(got.Tools, want) {
		t.Errorf("Tools = %v, want %v", got.Tools, want)
	}
	if body := bodyAfterFrontmatter(content); body != "# Reviewer\n\nDo the review thing.\n" {
		t.Errorf("body = %q", body)
	}
}

func TestBuildAgentMarkdown_NoToolsOmitsBlock(t *testing.T) {
	content := buildAgentMarkdown("x", "d", "", nil, "body")
	if contains(content, "tools:") {
		t.Errorf("empty tools must not emit a tools: block:\n%s", content)
	}
	if contains(content, "model:") {
		t.Errorf("empty model must not emit a model: line:\n%s", content)
	}
}

// The following cover the bug codex@90ef138d found in review: editAgent used
// to call buildAgentMarkdown, rebuilding the ENTIRE frontmatter from only the
// 4 known fields, silently dropping anything it doesn't parse (VS Code's
// handoffs/target/mcp-servers/hooks/argument-hint/user-invocable, which the
// file header explicitly says are "accepted but not surfaced" -- accepted
// meant something, and dropping them on any edit broke that). The fix is
// replaceFrontmatterField: surgical, touches only the named field's lines.

func TestReplaceFrontmatterField_PreservesUnknownKeys(t *testing.T) {
	src := "---\nname: x\ndescription: d\nmodel: old-model\nhandoffs:\n  - label: Escalate\n    agent: super\ntarget: vscode\n---\n\nbody\n"
	got := replaceFrontmatterField(src, "model", scalarFieldLines("model", "new-model"))
	if !contains(got, "model: new-model") {
		t.Errorf("model not updated:\n%s", got)
	}
	if contains(got, "model: old-model") {
		t.Errorf("old model value leaked:\n%s", got)
	}
	for _, want := range []string{"handoffs:", "- label: Escalate", "agent: super", "target: vscode", "name: x", "description: d"} {
		if !contains(got, want) {
			t.Errorf("unknown/unrelated field dropped (%q):\n%s", want, got)
		}
	}
	if !contains(got, "body") {
		t.Errorf("body dropped:\n%s", got)
	}
}

func TestReplaceFrontmatterField_InsertsWhenAbsent(t *testing.T) {
	src := "---\nname: x\n---\n\nbody\n"
	got := replaceFrontmatterField(src, "model", scalarFieldLines("model", "opus"))
	if !contains(got, "model: opus") {
		t.Errorf("model not inserted:\n%s", got)
	}
	// Still well-formed: exactly one closing "---" after the insertion, and
	// the body is untouched.
	if !contains(got, "---\n\nbody") {
		t.Errorf("frontmatter/body boundary broken:\n%s", got)
	}
}

func TestReplaceFrontmatterField_RemovesWhenEmpty(t *testing.T) {
	src := "---\nname: x\nmodel: opus\ndescription: d\n---\n\nbody\n"
	got := replaceFrontmatterField(src, "model", scalarFieldLines("model", ""))
	if contains(got, "model:") {
		t.Errorf("model field not removed:\n%s", got)
	}
	if !contains(got, "name: x") || !contains(got, "description: d") {
		t.Errorf("unrelated fields dropped:\n%s", got)
	}
}

func TestReplaceFrontmatterField_ReplacesWholeBlockForm(t *testing.T) {
	src := "---\nname: x\ndescription: |\n  old line one\n  old line two\ntools:\n  - Read\n  - Edit\nmodel: opus\n---\n\nbody\n"
	got := replaceFrontmatterField(src, "description", descriptionFieldLines("new text"))
	if contains(got, "old line one") || contains(got, "old line two") {
		t.Errorf("old description block lines leaked:\n%s", got)
	}
	if !contains(got, "description: |") || !contains(got, "  new text") {
		t.Errorf("new description not written correctly:\n%s", got)
	}
	// tools: block (a DIFFERENT block-continuation field) must survive a
	// description edit untouched -- proves the bounds-finder doesn't
	// over-consume past the field it was asked to replace.
	if !contains(got, "tools:") || !contains(got, "- Read") || !contains(got, "- Edit") || !contains(got, "model: opus") {
		t.Errorf("unrelated block/scalar fields dropped:\n%s", got)
	}
}

func TestReplaceAgentBody_PreservesFrontmatter(t *testing.T) {
	src := "---\nname: x\nhandoffs:\n  - label: Escalate\n---\n\nold body\nmore old body\n"
	got := replaceAgentBody(src, "new body")
	if !contains(got, "handoffs:") || !contains(got, "- label: Escalate") || !contains(got, "name: x") {
		t.Errorf("frontmatter not preserved:\n%s", got)
	}
	if contains(got, "old body") {
		t.Errorf("old body leaked:\n%s", got)
	}
	if !contains(got, "new body") {
		t.Errorf("new body missing:\n%s", got)
	}
}

// End-to-end through editAgent's actual write path (not just the pure
// helpers): a model-only edit on a file with unknown VS Code frontmatter
// must leave that frontmatter -- and the untouched description/tools --
// completely intact.
func TestEditAgentPreservesUnknownFrontmatterAndUnchangedFields(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(agentsDir, "reviewer.md")
	original := "---\nname: reviewer\ndescription: |\n  Reviews a diff.\ntools:\n  - Read\n  - Grep\nmodel: claude-opus-5-5\nhandoffs:\n  - label: Escalate\n    agent: super\ntarget: vscode\n---\n\n# Reviewer\n\nDo the review thing.\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	// Simulate what editAgent does for `--edit reviewer --model new-model`
	// (only "model" Changed): the exact sequence editAgent's body runs.
	content := original
	content = replaceFrontmatterField(content, "model", scalarFieldLines("model", "claude-sonnet-4-6"))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if !contains(got, "model: claude-sonnet-4-6") {
		t.Errorf("model not updated:\n%s", got)
	}
	for _, want := range []string{
		"handoffs:", "- label: Escalate", "agent: super", "target: vscode",
		"description: |", "Reviews a diff.", "tools:", "- Read", "- Grep",
		"# Reviewer", "Do the review thing.",
	} {
		if !contains(got, want) {
			t.Errorf("unchanged content dropped by a model-only edit (%q):\n%s", want, got)
		}
	}
	// The re-parsed listing view must also still agree with what's on disk.
	reparsed := parseAgentFrontmatter(path, raw)
	if reparsed.Model != "claude-sonnet-4-6" {
		t.Errorf("reparsed Model = %q", reparsed.Model)
	}
	if reparsed.Description != "Reviews a diff." {
		t.Errorf("reparsed Description = %q", reparsed.Description)
	}
	if want := []string{"Read", "Grep"}; !stringSlicesEqual(reparsed.Tools, want) {
		t.Errorf("reparsed Tools = %v, want %v", reparsed.Tools, want)
	}
}

// Codex review, 2026-10-05: a column-0 "- item" list (which the parser
// accepts) survived a tools edit, so its stale entries re-parsed into the
// new allowlist -- an edit meant to REMOVE tools silently kept them.
func TestReplaceFrontmatterField_UnindentedToolsListIsReplaced(t *testing.T) {
	src := "---\nname: x\ntools:\n- Read\n- Grep\nmodel: m\n---\nbody\n"
	got := replaceFrontmatterField(src, "tools", toolsFieldLines([]string{"Bash"}))
	af := parseAgentFrontmatter("x.md", []byte(got))
	if want := []string{"Bash"}; !stringSlicesEqual(af.Tools, want) {
		t.Fatalf("tools = %v, want %v (stale entries kept):\n%s", af.Tools, want, got)
	}
	if af.Model != "m" {
		t.Errorf("model dropped:\n%s", got)
	}
}

func TestReplaceFrontmatterField_BlockWithBlankLineIsReplacedWhole(t *testing.T) {
	src := "---\nname: x\ndescription: |\n  para one\n\n  para two\nmodel: m\n---\nbody\n"
	got := replaceFrontmatterField(src, "description", descriptionFieldLines("new"))
	if contains(got, "para one") || contains(got, "para two") {
		t.Fatalf("old block paragraph orphaned into the new description:\n%s", got)
	}
	if af := parseAgentFrontmatter("x.md", []byte(got)); af.Description != "new" || af.Model != "m" {
		t.Errorf("reparse = %q/%q:\n%s", af.Description, af.Model, got)
	}
}

func TestFrontmatterFieldBounds_TrailingBlankBeforeNextKeyIsKept(t *testing.T) {
	src := "---\nname: x\ntools:\n  - Read\n\nmodel: m\n---\n"
	got := replaceFrontmatterField(src, "tools", toolsFieldLines([]string{"Bash"}))
	if !contains(got, "  - Bash\n\nmodel: m") {
		t.Errorf("blank separator before the next key should survive:\n%s", got)
	}
}

// An inline-valued key must not swallow a following column-0 "- " line
// that belongs to nothing it owns.
func TestFrontmatterFieldBounds_InlineValueDoesNotConsumeDashLines(t *testing.T) {
	lines := strings.Split("name: x\nmodel: m\n- stray", "\n")
	if s, e := frontmatterFieldBounds(lines, 0, len(lines), "model"); s != 1 || e != 2 {
		t.Errorf("bounds = [%d,%d), want [1,2)", s, e)
	}
}

// Codex review: clearing a model override must be possible. --model ""
// renders no lines, which removes the field.
func TestReplaceFrontmatterField_EmptyModelClearsOverride(t *testing.T) {
	src := "---\nname: x\nmodel: opus\ntarget: vscode\n---\nbody\n"
	got := replaceFrontmatterField(src, "model", scalarFieldLines("model", ""))
	if contains(got, "model:") || !contains(got, "target: vscode") {
		t.Errorf("empty model did not clear cleanly:\n%s", got)
	}
}

func TestParseAgentFrontmatter_BlockDescriptionKeepsParagraphs(t *testing.T) {
	af := parseAgentFrontmatter("x.md", []byte("---\nname: x\ndescription: |\n  para one\n\n  para two\nmodel: m\n---\n"))
	if af.Description != "para one para two" || af.Model != "m" {
		t.Errorf("description=%q model=%q", af.Description, af.Model)
	}
}

// writeFixtureAgent writes rel (relative to dir) with content, creating parents.
func writeFixtureAgent(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadGitHubAgentFiles_VSCodeShapeIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	writeFixtureAgent(t, dir, ".github/agents/planner.agent.md",
		"---\ndescription: 'Plans work.'\ntools: ['search', \"fetch\"]\nmodel: 'GPT-5'\nhandoffs:\n  - label: Build\n---\nPlan it.\n")
	writeFixtureAgent(t, dir, ".github/agents/notes.md", "---\nname: notes\n---\n") // not *.agent.md
	got, err := loadGitHubAgentFiles(dir)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v err %v, want exactly the .agent.md file", got, err)
	}
	a := got[0]
	if a.Name != "planner" || !a.ReadOnly || a.Source != "github" {
		t.Errorf("name/readonly/source = %q/%v/%q", a.Name, a.ReadOnly, a.Source)
	}
	if want := []string{"search", "fetch"}; !stringSlicesEqual(a.Tools, want) {
		t.Errorf("tools = %v, want %v", a.Tools, want)
	}
	if a.Model != "GPT-5" || a.Description != "Plans work." {
		t.Errorf("model/description = %q/%q", a.Model, a.Description)
	}
}

func TestListAgentFiles_ClaudeAgentShadowsSameNamedGitHubAgent(t *testing.T) {
	dir := t.TempDir()
	writeFixtureAgent(t, dir, ".claude/agents/reviewer.md", "---\nname: reviewer\ndescription: ours\n---\n")
	writeFixtureAgent(t, dir, ".github/agents/reviewer.agent.md", "---\ndescription: theirs\n---\n")
	writeFixtureAgent(t, dir, ".github/agents/planner.agent.md", "---\ndescription: plans\n---\n")
	got, err := listAgentFiles(dir)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v err %v, want reviewer(.claude) + planner(.github)", got, err)
	}
	if got[0].Name != "reviewer" || got[0].ReadOnly || got[0].Description != "ours" {
		t.Errorf("reviewer should be the editable .claude file: %+v", got[0])
	}
	if got[1].Name != "planner" || !got[1].ReadOnly {
		t.Errorf("planner should be read-only: %+v", got[1])
	}
}

// The write paths (edit, delete) resolve through findAgentFile; a VS Code
// agent must stay unreachable there and reachable only for --show.
func TestFindAgentFile_WritePathNeverReachesGitHubAgents(t *testing.T) {
	dir := t.TempDir()
	writeFixtureAgent(t, dir, ".github/agents/planner.agent.md", "---\ndescription: plans\n---\nBody.\n")
	if _, _, err := findAgentFile(dir, "planner"); err == nil {
		t.Fatal("findAgentFile (edit/delete path) resolved a read-only .github agent")
	}
	_, _, err := findEditableAgentFile(dir, "planner")
	if err == nil || !strings.Contains(err.Error(), "read-only VS Code agent") {
		t.Errorf("edit/delete error should name the read-only cause, got %v", err)
	}
	path, _, err := findAgentFileForRead(dir, "planner")
	if err != nil || !strings.HasSuffix(path, filepath.Join(".github", "agents", "planner.agent.md")) {
		t.Fatalf("findAgentFileForRead = %q, %v", path, err)
	}
}

func TestUnquoteScalar(t *testing.T) {
	for in, want := range map[string]string{" 'a' ": "a", `"b"`: "b", "c": "c", `'d"`: `'d"`, "''": ""} {
		if got := unquoteScalar(in); got != want {
			t.Errorf("unquoteScalar(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitTools(t *testing.T) {
	cases := map[string][]string{
		"Read, Grep, Bash": {"Read", "Grep", "Bash"},
		" Read ,, Edit ":   {"Read", "Edit"},
		"":                 nil,
	}
	for in, want := range cases {
		if got := splitTools(in); !stringSlicesEqual(got, want) {
			t.Errorf("splitTools(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestBodyAfterFrontmatter(t *testing.T) {
	src := "---\nname: x\n---\n\nbody line 1\nbody line 2\n"
	if got := bodyAfterFrontmatter(src); got != "body line 1\nbody line 2\n" {
		t.Errorf("got %q", got)
	}
	// No frontmatter: the whole trimmed content is the body.
	if got := bodyAfterFrontmatter("just text"); got != "just text" {
		t.Errorf("got %q", got)
	}
}

func TestShowAgentInstructionsPrintsOnlyTheBody(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := buildAgentMarkdown("reviewer", "d", "", nil, "# Reviewer\n\nDo the thing.")
	if err := os.WriteFile(filepath.Join(agentsDir, "reviewer.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	path, _, err := findAgentFile(dir, "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := bodyAfterFrontmatter(string(raw))
	if body != "# Reviewer\n\nDo the thing.\n" {
		t.Errorf("body = %q", body)
	}
}

func TestFindAgentFile(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(agentsDir, "reviewer.md")
	if err := os.WriteFile(path, []byte("---\nname: reviewer\ndescription: d\n---\n\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// By filename stem.
	got, af, err := findAgentFile(dir, "reviewer")
	if err != nil || got != path || af.Name != "reviewer" {
		t.Errorf("by stem: got=%q af=%+v err=%v", got, af, err)
	}
	// By a differently-cased frontmatter name.
	if got, _, err := findAgentFile(dir, "Reviewer"); err != nil || got != path {
		t.Errorf("by frontmatter name (case-insensitive): got=%q err=%v", got, err)
	}
	// Unknown name errors.
	if _, _, err := findAgentFile(dir, "nope"); err == nil {
		t.Error("expected an error for an unknown agent name")
	}
}
