// Agent Builder fix round 1 (Mission m-ad137ec2): owner's-eye review findings
// reproduced through the real binary. Each test was written red against the
// pre-fix CLI, then turned green by the fix it names.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fix1Fixture(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "internal", "agentdef", "testdata", "managed", "blank-agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fix1JSON(t *testing.T, out string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(out), into); err != nil {
		t.Fatalf("decode json: %v\n%s", err, out)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Finding 1: --engine all compiles every compatible engine and skips the rest.
func TestAgentdefFix1CompileAllSkipsIncompatible(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx1")
	if _, e, code := c.run("agents", "fx1", "--create", "Boss", "--template", "commander"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	out, e, code := c.run("agents", "fx1", "--compile", "boss", "--json")
	if code != 0 {
		t.Fatalf("compile all must succeed when only one engine is incompatible: exit %d: %s", code, e)
	}
	var r struct {
		Compile struct {
			Targets []struct {
				Target     string `json:"target"`
				Skipped    bool   `json:"skipped"`
				SkipReason string `json:"skip_reason"`
				Files      []struct{ Path string }
			} `json:"targets"`
		} `json:"compile"`
	}
	fix1JSON(t, out, &r)
	var codexSkipped, claudeFiles bool
	for _, tg := range r.Compile.Targets {
		if tg.Target == "codex" && tg.Skipped && strings.Contains(tg.SkipReason, "Codex") && !strings.Contains(tg.SkipReason, "engine mismatch") {
			codexSkipped = true
		}
		if tg.Target == "claude" && len(tg.Files) > 0 && !tg.Skipped {
			claudeFiles = true
		}
	}
	if !codexSkipped || !claudeFiles {
		t.Fatalf("want codex skipped with a plain reason and claude compiled: %s", out)
	}
	// An explicitly requested incompatible engine still errors, in plain words.
	_, e, code = c.run("agents", "fx1", "--compile", "boss", "--engine", "codex")
	if code == 0 || !strings.Contains(e, "Codex") || strings.Contains(e, "engine mismatch") || strings.Contains(e, "claude-") {
		t.Fatalf("explicit codex must fail plainly: exit %d: %s", code, e)
	}
	// --apply writes the compatible files only.
	if _, e, code := c.run("agents", "fx1", "--compile", "boss", "--apply"); code != 0 {
		t.Fatalf("apply: %d %s", code, e)
	}
	if exists(filepath.Join(dir, ".codex", "agents", "boss.toml")) {
		t.Fatal("skipped codex must not write a file")
	}
	// --check passes and names the skip.
	out, e, code = c.run("agents", "fx1", "--check", "--json")
	if code != 0 {
		t.Fatalf("check must pass when the only issue is a skipped engine: exit %d: %s%s", code, out, e)
	}
	var ck struct {
		Check struct {
			OK      bool                                    `json:"ok"`
			Skipped []struct{ Slug, Target, Reason string } `json:"skipped"`
		} `json:"check"`
	}
	fix1JSON(t, out, &ck)
	if !ck.Check.OK || len(ck.Check.Skipped) == 0 || ck.Check.Skipped[0].Target != "codex" || ck.Check.Skipped[0].Reason == "" {
		t.Fatalf("check json must list the skipped engine with a reason: %s", out)
	}
}

func TestAgentdefFix1ImportedConsoleFixtureCompilesAll(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("fx1b")
	if _, e, code := c.run("agents", "fx1b", "--import", fix1Fixture(t), "--apply"); code != 0 {
		t.Fatalf("import: %d %s", code, e)
	}
	if _, e, code := c.run("agents", "fx1b", "--compile", "untitled-agent"); code != 0 {
		t.Fatalf("compile all on imported fixture: %d %s", code, e)
	}
	if out, e, code := c.run("agents", "fx1b", "--check"); code != 0 {
		t.Fatalf("check: %d %s %s", code, out, e)
	}
}

// Finding 2: a declared-but-absent outcome gate is a non-fatal status.
func TestAgentdefFix1ValidateMissingGateIsNotInvalid(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx2")
	if _, e, code := c.run("agents", "fx2", "--create", "Hunter", "--template", "bug-hunter-auditor"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	out, e, code := c.run("agents", "fx2", "--validate", "hunter", "--json")
	if code != 0 {
		t.Fatalf("missing gate must not fail validate: exit %d: %s%s", code, out, e)
	}
	var v struct {
		Validate struct {
			Valid        bool   `json:"valid"`
			OutcomeCheck string `json:"outcome_check"`
			NextStep     string `json:"next_step"`
			Error        string `json:"error"`
		} `json:"validate"`
	}
	fix1JSON(t, out, &v)
	if !v.Validate.Valid || v.Validate.OutcomeCheck != "not_set_up" || !strings.Contains(v.Validate.NextStep, "--to outcome-gate") {
		t.Fatalf("want valid + outcome_check=not_set_up + next_step: %s", out)
	}
	text, _, code := c.run("agents", "fx2", "--validate", "hunter")
	if code != 0 || !strings.Contains(text, "outcome check not set up yet") || strings.Contains(text, "no such file") || strings.Contains(text, "open ") {
		t.Fatalf("text mode must be plain: exit %d: %q", code, text)
	}
	// A present but malformed gate stays invalid.
	gate := filepath.Join(dir, ".commandem", "gates", "bug-hunter-auditor.json")
	if err := os.MkdirAll(filepath.Dir(gate), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, gate, "{not json")
	_, _, code = c.run("agents", "fx2", "--validate", "hunter")
	if code == 0 {
		t.Fatal("a malformed gate file must stay invalid")
	}
}

// Finding 3: import must not silently replace an existing definition.
func TestAgentdefFix1ImportRefusesOverwrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx3")
	if _, e, code := c.run("agents", "fx3", "--create", "Mine", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	src := filepath.Join(dir, ".commandem", "agents", "mine.toml")
	before, _ := os.ReadFile(src)
	_, e, code := c.run("agents", "fx3", "--import", fix1Fixture(t), "--name", "Mine", "--apply")
	if code == 0 || !strings.Contains(e, "already exists") || !strings.Contains(e, "--force") {
		t.Fatalf("import over an existing definition must be refused: exit %d: %s", code, e)
	}
	after, _ := os.ReadFile(src)
	if string(before) != string(after) {
		t.Fatal("refused import must not touch the existing definition")
	}
	if _, e, code := c.run("agents", "fx3", "--import", fix1Fixture(t), "--name", "Mine", "--apply", "--force"); code != 0 {
		t.Fatalf("--force must allow the overwrite: %d %s", code, e)
	}
	// A legacy .claude/agents file of the same slug also blocks it.
	writeF(t, filepath.Join(dir, ".claude", "agents", "legacy.md"), "---\nname: legacy\n---\nbody\n")
	_, e, code = c.run("agents", "fx3", "--import", fix1Fixture(t), "--name", "Legacy", "--apply")
	if code == 0 || !strings.Contains(e, "already exists") {
		t.Fatalf("legacy slug collision must be refused: %d %s", code, e)
	}
}

// Finding 4: rename and delete act on the definition and its compiled files.
func TestAgentdefFix1RenameAndDeleteDefinitionBacked(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx4")
	if _, e, code := c.run("agents", "fx4", "--create", "Worker", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	if _, e, code := c.run("agents", "fx4", "--compile", "worker", "--apply"); code != 0 {
		t.Fatalf("compile: %d %s", code, e)
	}
	def := func(slug string) string { return filepath.Join(dir, ".commandem", "agents", slug+".toml") }
	cl := func(slug string) string { return filepath.Join(dir, ".claude", "agents", slug+".md") }
	cx := func(slug string) string { return filepath.Join(dir, ".codex", "agents", slug+".toml") }
	if !exists(cx("worker")) {
		t.Fatal("precondition: codex file compiled")
	}
	if _, e, code := c.run("agents", "fx4", "--rename", "worker", "--to", "Helper Bot"); code != 0 {
		t.Fatalf("rename: %d %s", code, e)
	}
	for _, p := range []string{def("worker"), cl("worker"), cx("worker")} {
		if exists(p) {
			t.Errorf("old file survived rename: %s", p)
		}
	}
	for _, p := range []string{def("helper-bot"), cl("helper-bot"), cx("helper-bot")} {
		if !exists(p) {
			t.Errorf("new file missing after rename: %s", p)
		}
	}
	if out, e, code := c.run("agents", "fx4", "--validate", "helper-bot"); code != 0 {
		t.Fatalf("renamed definition must validate: %d %s %s", code, out, e)
	}
	if out, e, code := c.run("agents", "fx4", "--check"); code != 0 {
		t.Fatalf("renamed compiled files must carry the new marker (no drift): %d %s %s", code, out, e)
	}
	// A hand-authored file at a compiled path is never touched by delete.
	writeF(t, cx("helper-bot"), "# hand written\nname = \"helper-bot\"\n")
	if _, e, code := c.run("agents", "fx4", "--delete", "helper-bot"); code != 0 {
		t.Fatalf("delete: %d %s", code, e)
	}
	if exists(def("helper-bot")) || exists(cl("helper-bot")) {
		t.Error("definition and marked compiled file must be removed")
	}
	if !exists(cx("helper-bot")) {
		t.Error("hand-authored file must be left alone")
	}
	// The name is reusable.
	if _, e, code := c.run("agents", "fx4", "--create", "Helper Bot", "--template", "blank"); code != 0 {
		t.Fatalf("name must be reusable after delete: %d %s", code, e)
	}
}

func TestAgentdefFix1RenameRefusesHandAuthoredTarget(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx4b")
	if _, e, code := c.run("agents", "fx4b", "--create", "Worker", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	writeF(t, filepath.Join(dir, ".claude", "agents", "other.md"), "---\nname: other\n---\nmine\n")
	_, e, code := c.run("agents", "fx4b", "--rename", "worker", "--to", "other")
	if code == 0 || !strings.Contains(e, "already exists") {
		t.Fatalf("rename onto an existing agent must be refused: %d %s", code, e)
	}
	if !exists(filepath.Join(dir, ".commandem", "agents", "worker.toml")) {
		t.Fatal("refused rename must leave the definition alone")
	}
}

// Finding 5: an engine override that can never compile is refused at create.
func TestAgentdefFix1CreateRefusesEngineModelMismatch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx5")
	_, e, code := c.run("agents", "fx5", "--create", "Boss", "--template", "commander", "--engine", "codex")
	if code == 0 || !strings.Contains(e, "Codex") || strings.Contains(e, "engine mismatch") {
		t.Fatalf("mismatch must be refused plainly: %d %s", code, e)
	}
	if exists(filepath.Join(dir, ".commandem", "agents", "boss.toml")) || exists(filepath.Join(dir, ".claude", "agents", "boss.md")) {
		t.Fatal("a refused create must write nothing")
	}
	// A compatible template still accepts an engine override.
	if _, e, code := c.run("agents", "fx5", "--create", "Plain", "--template", "blank", "--engine", "codex"); code != 0 {
		t.Fatalf("compatible engine override: %d %s", code, e)
	}
}

// Finding 6: collision check normalizes the typed name.
func TestAgentdefFix1NameCheckNormalizes(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("fx6")
	if _, e, code := c.run("agents", "fx6", "--create", "my-reviewer", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	for _, typed := range []string{"My Reviewer", "my-reviewer", " MY_reviewer "} {
		out, e, code := c.run("agents", "fx6", "--check-name", typed, "--json")
		if code != 0 {
			t.Fatalf("check-name %q: %d %s", typed, code, e)
		}
		var r struct {
			NameCheck struct {
				Slug   string `json:"slug"`
				Exists bool   `json:"exists"`
				Valid  bool   `json:"valid"`
			} `json:"name_check"`
		}
		fix1JSON(t, out, &r)
		if r.NameCheck.Slug != "my-reviewer" || !r.NameCheck.Exists || !r.NameCheck.Valid {
			t.Errorf("%q should collide as my-reviewer: %s", typed, out)
		}
	}
	out, _, _ := c.run("agents", "fx6", "--check-name", "Brand New", "--json")
	if !strings.Contains(out, `"exists": false`) && !strings.Contains(out, `"exists":false`) {
		t.Errorf("a new name must not collide: %s", out)
	}
	// Creating with a differently-cased duplicate is refused too.
	if _, _, code := c.run("agents", "fx6", "--create", "My Reviewer", "--template", "blank"); code == 0 {
		t.Error("create with a normalized duplicate must be refused")
	}
	// The legacy .md create path also sees definition-backed names.
	if _, _, code := c.run("agents", "fx6", "--create", "My Reviewer"); code == 0 {
		t.Error("legacy create must refuse a name a definition already owns")
	}
}

// Finding 7: Managed refusals are plain sentences.
func TestAgentdefFix1ManagedRefusalsArePlain(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("fx7")
	if _, e, code := c.run("agents", "fx7", "--create", "Local One", "--template", "data-analyst"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	_, e, code := c.run("agents", "fx7", "--export", "local-one", "--to", "managed-agents")
	if code == 0 || !strings.Contains(e, "imported") || !strings.Contains(e, "--deploy") {
		t.Fatalf("export of a local agent must explain the supported path: %d %s", code, e)
	}
	for _, leak := range []string{"D7", "modeled configuration", "[model] id", "owner decision"} {
		if strings.Contains(e, leak) {
			t.Errorf("internal wording %q leaked: %s", leak, e)
		}
	}
	if _, e2, code := c.run("agents", "fx7", "--create", "Roleful", "--template", "blank"); code != 0 {
		t.Fatalf("create blank: %d %s", code, e2)
	}
	_, e, code = c.run("agents", "fx7", "--export", "roleful", "--to", "managed-agents", "--deploy")
	if code == 0 || strings.Contains(e, "[model] id") || strings.Contains(e, "routing.role") || !strings.Contains(e, "model") {
		t.Fatalf("deploy without a model must be plain: %d %s", code, e)
	}
}

// Finding 8: no lock files are left to show up in git status.
func TestAgentdefFix1LockFilesAreIgnored(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("fx8")
	if _, e, code := c.run("agents", "fx8", "--create", "Locky", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	out, err := gitOut(dir, "status", "--porcelain", "--untracked-files=all", ".commandem")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, ".lck") {
		t.Fatalf("lock files must not appear as untracked: %q", out)
	}
}

// Every built-in template survives the create -> validate -> compile all ->
// check loop in a fresh project.
func TestAgentdefFix1EveryTemplateLoop(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("loop")
	out, e, code := c.run("agents", "--templates", "--json")
	if code != 0 {
		t.Fatalf("templates: %d %s", code, e)
	}
	var tr struct {
		Templates []struct{ Slug string } `json:"templates"`
	}
	fix1JSON(t, out, &tr)
	if len(tr.Templates) < 20 {
		t.Fatalf("expected the built-in templates, got %d", len(tr.Templates))
	}
	for _, tpl := range tr.Templates {
		name := "x-" + tpl.Slug
		if _, e, code := c.run("agents", "loop", "--create", name, "--template", tpl.Slug); code != 0 {
			t.Errorf("%s: create: %d %s", tpl.Slug, code, e)
			continue
		}
		if o, e, code := c.run("agents", "loop", "--validate", name); code != 0 {
			t.Errorf("%s: validate: %d %s %s", tpl.Slug, code, o, e)
		}
		if o, e, code := c.run("agents", "loop", "--compile", name, "--apply"); code != 0 {
			t.Errorf("%s: compile all: %d %s %s", tpl.Slug, code, o, e)
		}
	}
	if o, e, code := c.run("agents", "loop", "--check"); code != 0 {
		t.Errorf("check after compiling every template: %d %s %s", code, o, e)
	}
	t.Logf("loop covered %d templates", len(tr.Templates))
}

func gitOut(dir string, args ...string) (string, error) {
	b, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(b), err
}
