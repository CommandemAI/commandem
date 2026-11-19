package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestSkillTitleCase(t *testing.T) {
	cases := map[string]string{
		"my-skill-name": "My Skill Name",
		"deploy":        "Deploy",
		"a--b":          "A  B", // a doubled hyphen yields an empty middle part, left as-is
	}
	for in, want := range cases {
		if got := skillTitleCase(in); got != want {
			t.Errorf("skillTitleCase(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestBuildSkillMarkdownRoundTripsThroughFrontmatterParser proves the
// scaffold's own output is correctly re-read by the same parser `commandem
// skills` uses to list it -- this is the regression for the real bug this
// task surfaced: parseAgentFrontmatter did not recognize the YAML
// strip-chomping indicators (">-"/"|-") buildSkillMarkdown emits, so a
// scaffolded skill's description listed as the literal "-" indicator instead
// of its text.
func TestBuildSkillMarkdownRoundTripsThroughFrontmatterParser(t *testing.T) {
	content := buildSkillMarkdown("release-checklist", "Steps to run before shipping a release.")
	af := parseAgentFrontmatter("/tmp/does-not-matter/SKILL.md", []byte(content))
	if af.Name != "release-checklist" {
		t.Errorf("Name = %q, want %q", af.Name, "release-checklist")
	}
	if af.Description != "Steps to run before shipping a release." {
		t.Errorf("Description = %q, want the real description (not the literal block indicator)", af.Description)
	}
	if !strings.Contains(content, "# Release Checklist") {
		t.Errorf("missing title heading:\n%s", content)
	}
}

// TestBuildSkillEvalTOMLLoadsThroughTheMeasureHarness proves the scaffolded
// eval.toml is immediately usable by `commandem measure --skill` (not just
// publish-ready) -- the roadmap acceptance criterion this unit exists for.
func TestBuildSkillEvalTOMLLoadsThroughTheMeasureHarness(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "release-checklist")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	md := buildSkillMarkdown("release-checklist", "Steps to run before shipping a release.")
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	evalTOML := buildSkillEvalTOML("release-checklist")
	if err := os.WriteFile(filepath.Join(skillDir, "eval.toml"), []byte(evalTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	tasks, err := ctxeval.LoadSkillTasks(skillDir)
	if err != nil {
		t.Fatalf("LoadSkillTasks: %v (a scaffolded skill should be measure-ready from creation)", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(tasks))
	}
	if tasks[0].Artifact != "skill:release-checklist" {
		t.Errorf("Artifact = %q", tasks[0].Artifact)
	}
	if !tasks[0].Check("the release-checklist skill says to check everything") {
		t.Error("starter case's own check should pass against a response naming the skill (a trivially-passing starter, by design)")
	}
}

// skillsNewFixture registers a project under an isolated COMMANDEM_HOME, the
// same pattern notes_test.go's privateNotesFixture uses for a cobra-dispatched
// verb test (as opposed to calling an internal helper directly).
func skillsNewFixture(t *testing.T) (project, workingDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	workingDir = t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "Skill Target", WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	return "Skill Target", workingDir
}

func TestCmdSkillsNewDryRunWritesNothing(t *testing.T) {
	_, workingDir := skillsNewFixture(t)
	code, out := execVerb(t, "skills", "new", "release-checklist", "Skill Target")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !strings.Contains(out, "DRY RUN") || !strings.Contains(out, "release-checklist") {
		t.Errorf("dry-run output missing expected markers:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(workingDir, ".claude", "skills", "release-checklist")); !os.IsNotExist(err) {
		t.Fatalf("dry run must not write files, stat err = %v", err)
	}
}

func TestCmdSkillsNewApplyWritesAndListsImmediately(t *testing.T) {
	_, workingDir := skillsNewFixture(t)
	code, out := execVerb(t, "skills", "new", "release-checklist", "Skill Target", "--apply")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	skillMD := filepath.Join(workingDir, ".claude", "skills", "release-checklist", "SKILL.md")
	evalTOML := filepath.Join(workingDir, ".claude", "skills", "release-checklist", "eval.toml")
	if _, err := os.Stat(skillMD); err != nil {
		t.Fatalf("SKILL.md not written: %v", err)
	}
	if _, err := os.Stat(evalTOML); err != nil {
		t.Fatalf("eval.toml not written: %v", err)
	}
	// Acceptance: `commandem skills` immediately lists the new skill.
	code, out = execVerb(t, "skills", "Skill Target")
	if code != 0 || !strings.Contains(out, "release-checklist") {
		t.Fatalf("new skill not listed (code %d):\n%s", code, out)
	}
}

func TestCmdSkillsNewRefusesToOverwrite(t *testing.T) {
	skillsNewFixture(t)
	if code, out := execVerb(t, "skills", "new", "release-checklist", "Skill Target", "--apply"); code != 0 {
		t.Fatalf("first apply exit %d: %s", code, out)
	}
	code, out := execVerb(t, "skills", "new", "release-checklist", "Skill Target", "--apply")
	if code == 0 {
		t.Fatalf("second apply should refuse to overwrite; got exit 0: %s", out)
	}
	if !strings.Contains(out, "already exists") {
		t.Errorf("refusal message missing 'already exists':\n%s", out)
	}
}

func TestCmdSkillsNewValidatesName(t *testing.T) {
	skillsNewFixture(t)
	code, out := execVerb(t, "skills", "new", "Not Valid!", "Skill Target")
	if code == 0 {
		t.Fatalf("invalid name should be refused; got exit 0: %s", out)
	}
	if !strings.Contains(out, "not a valid skill name") {
		t.Errorf("error message missing validation reason:\n%s", out)
	}
}

func TestCmdSkillsNewUserLevel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	code, out := execVerb(t, "skills", "new", "user-skill", "--user", "--apply")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(fakeHome, ".claude", "skills", "user-skill", "SKILL.md")); err != nil {
		t.Fatalf("user-level SKILL.md not written: %v", err)
	}
}

func TestCmdSkillsNewJSONOutput(t *testing.T) {
	_, _ = skillsNewFixture(t)
	code, out := execVerb(t, "skills", "new", "release-checklist", "Skill Target", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, want := range []string{`"schema_version": 1`, `"name": "release-checklist"`, `"applied": false`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output missing %q:\n%s", want, out)
		}
	}
}
