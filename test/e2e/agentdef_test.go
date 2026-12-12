// Agent Builder CLI mode coverage (A4, the agent builder design note (internal) section
// 6.1 + the A4 row in section 8). These drive the REAL shipped binary
// (cmd/commandem/agentsdef.go's cmdAgentsDispatch) through the full
// create-from-template -> compile (dry-run then --apply) -> check -> drift
// lifecycle, plus import/export/convert and the unattended self-gate -- the
// behavior a unit test on agentdef's internal package can't prove (that the
// shipped `commandem agents` verb actually wires these flags end to end).
package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentdefTemplatesListsBuiltins(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("agents", "--templates", "--json")
	if code != 0 {
		t.Fatalf("agents --templates --json exit %d: %s", code, stderr)
	}
	var resp struct {
		Templates []struct {
			Slug        string `json:"slug"`
			Name        string `json:"name"`
			PersonaRole string `json:"persona_role"`
		} `json:"templates"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode --templates --json (want an object under \"templates\"): %v\n%s", err, out)
	}
	if len(resp.Templates) == 0 {
		t.Fatal("expected at least one built-in agent template")
	}
	found := map[string]bool{}
	for _, tpl := range resp.Templates {
		found[tpl.Slug] = true
		if tpl.Name == "" {
			t.Errorf("template %q has an empty display name", tpl.Slug)
		}
	}
	for _, want := range []string{
		"blank", "bug-hunter-auditor", "bug-repro", "commander", "contract-deadline-tracker",
		"data-analyst", "debugger", "deep-researcher", "demo-changelog-video", "developer",
		"docs-issue-responder", "fable", "feedback-triager", "incident-responder",
		"orchestrator", "owners-eye-doctor", "planner", "release-manager", "research-lead",
		"researcher", "reviewer", "spec-extractor", "stack-monitor", "swarm-lead", "tester",
		"upstream-watchlist", "weekly-retro",
	} {
		if !found[want] {
			t.Errorf("--templates is missing template %q: %+v", want, resp.Templates)
		}
	}
	// 14 original T1 templates + the bounded owners-eye-doctor reporter + the
	// five TEAM PERSONAS additions (Mission 778 t-33230cfa): feedback-triager,
	// release-manager, research-lead, and the ported commander/fable.
	// + seven clean persona templates (developer, debugger, planner, tester, orchestrator, reviewer, researcher).
	if len(resp.Templates) != 27 {
		t.Errorf("--templates returned %d templates, want 27: %+v", len(resp.Templates), resp.Templates)
	}
	// Every one of the seven persona role ids is declared by a built-in.
	roles := map[string]string{}
	for _, tpl := range resp.Templates {
		if tpl.PersonaRole != "" {
			if _, dup := roles[tpl.PersonaRole]; !dup {
				roles[tpl.PersonaRole] = tpl.Slug
			}
		}
	}
	for _, r := range []string{"orchestrator", "developer", "debugger", "reviewer", "planner", "tester", "researcher"} {
		if roles[r] == "" {
			t.Errorf("no built-in template declares persona role %q (got %v)", r, roles)
		}
	}
	// --templates needs no project pattern.
	if _, stderr, code := c.run("agents", "--templates"); code != 0 {
		t.Fatalf("agents --templates (text mode, no project) exit %d: %s", code, stderr)
	}
}

// TestAgentdefCreateCompileCheckLifecycle is the main acceptance path from
// the A4 brief: --create --template writes a project definition (+ its
// claude target, legacy --create parity); --compile without --apply writes
// NOTHING (checked RED by asserting the engine files are absent both before
// AND after the dry-run call); --compile --apply writes the marked files; a
// second --apply is idempotent (no file rewritten, every status "current");
// and --check exits 1 only after a file drifts from its own marker.
func TestAgentdefCreateCompileCheckLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-demo")

	if _, stderr, code := c.run("agents", "agentdef-demo", "--create", "Reviewer Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create --template blank: exit %d: %s", code, stderr)
	}

	defPath := filepath.Join(dir, ".commandem", "agents", "reviewer-bot.toml")
	if _, err := os.Stat(defPath); err != nil {
		t.Fatalf("expected a commandem.agent definition at %s: %v", defPath, err)
	}
	claudePath := filepath.Join(dir, ".claude", "agents", "reviewer-bot.md")
	if _, err := os.Stat(claudePath); err != nil {
		t.Fatalf("expected --create to also compile the claude target (legacy parity): %v", err)
	}
	codexPath := filepath.Join(dir, ".codex", "agents", "reviewer-bot.toml")
	geminiPath := filepath.Join(dir, ".gemini", "agents", "reviewer-bot.md")
	antigravityPath := filepath.Join(dir, ".agents", "agents", "reviewer-bot", "agent.md")
	otherTargets := []string{codexPath, geminiPath, antigravityPath}
	for _, p := range otherTargets {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("--create wrote %s; it must only touch the claude target, not every engine", p)
		}
	}

	// RED: a dry-run --compile across every engine must write nothing.
	out, stderr, code := c.run("agents", "agentdef-demo", "--compile", "reviewer-bot", "--engine", "all", "--json")
	if code != 0 {
		t.Fatalf("dry-run compile: exit %d: %s", code, stderr)
	}
	for _, p := range otherTargets {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("a dry-run `--compile` (no --apply) wrote %s; it must write nothing", p)
		}
	}
	var preview struct {
		Compile struct {
			Applied bool `json:"applied"`
			Targets []struct {
				Target string `json:"target"`
				Files  []struct {
					Path   string `json:"path"`
					Status string `json:"status"`
				} `json:"files"`
			} `json:"targets"`
		} `json:"compile"`
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatalf("decode compile preview JSON: %v\n%s", err, out)
	}
	if preview.Compile.Applied {
		t.Fatal("a dry-run --compile reported applied=true")
	}
	if len(preview.Compile.Targets) != 5 {
		t.Fatalf("expected the 5 engine targets (claude/codex/gemini/antigravity/local), got %d: %+v", len(preview.Compile.Targets), preview.Compile.Targets)
	}

	// GREEN: --apply writes the marked (new) files.
	if _, stderr, code := c.run("agents", "agentdef-demo", "--compile", "reviewer-bot", "--engine", "all", "--apply", "--json"); code != 0 {
		t.Fatalf("--compile --apply: exit %d: %s", code, stderr)
	}
	for _, p := range otherTargets {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s to exist after --compile --apply: %v", p, err)
		}
	}

	// A second --apply run is idempotent: nothing is rewritten, every file
	// classifies "current".
	out2, stderr2, code2 := c.run("agents", "agentdef-demo", "--compile", "reviewer-bot", "--engine", "all", "--apply", "--json")
	if code2 != 0 {
		t.Fatalf("second --compile --apply: exit %d: %s", code2, stderr2)
	}
	var second struct {
		Compile struct {
			Targets []struct {
				Files []struct {
					Status  string `json:"status"`
					Written bool   `json:"written"`
				} `json:"files"`
			} `json:"targets"`
		} `json:"compile"`
	}
	if err := json.Unmarshal([]byte(out2), &second); err != nil {
		t.Fatalf("decode second compile JSON: %v\n%s", err, out2)
	}
	for _, tgt := range second.Compile.Targets {
		for _, f := range tgt.Files {
			if f.Written {
				t.Errorf("a second --compile --apply run rewrote a file; not idempotent: %+v", f)
			}
			if f.Status != "current" {
				t.Errorf("expected status \"current\" on an idempotent re-run, got %q", f.Status)
			}
		}
	}

	// --check is clean before any hand edit.
	if _, stderr, code := c.run("agents", "agentdef-demo", "--check"); code != 0 {
		t.Fatalf("--check before any hand edit should be clean (exit 0): got %d: %s", code, stderr)
	}

	// Hand-edit a compiled file without touching its marker line -- the
	// drift --check must catch.
	data, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudePath, append(data, []byte("\nhand edited after compile\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out3, stderr3, code3 := c.run("agents", "agentdef-demo", "--check", "--json")
	if code3 != 1 {
		t.Fatalf("--check after a hand edit should exit 1, got %d: %s", code3, stderr3)
	}
	var checkResp struct {
		Check struct {
			OK    bool `json:"ok"`
			Drift []struct {
				Slug   string `json:"slug"`
				Target string `json:"target"`
				Path   string `json:"path"`
			} `json:"drift"`
		} `json:"check"`
	}
	if err := json.Unmarshal([]byte(out3), &checkResp); err != nil {
		t.Fatalf("decode --check JSON: %v\n%s", err, out3)
	}
	if checkResp.Check.OK || len(checkResp.Check.Drift) == 0 {
		t.Fatalf("expected --check to report drift for the hand-edited claude target: %+v", checkResp.Check)
	}
	foundDrift := false
	for _, d := range checkResp.Check.Drift {
		if d.Slug == "reviewer-bot" && d.Target == "claude" {
			foundDrift = true
		}
	}
	if !foundDrift {
		t.Fatalf("expected the hand-edited claude file to be named in the drift list: %+v", checkResp.Check.Drift)
	}
}

// TestAgentdefCompileRefusesUnmarkedFileWithoutForce confirms A3's
// ClassifyExisting/Writable refusal is actually honored by the --apply
// writer: a hand-authored file at a compile target's path (no commandem
// marker) is refused, and a file left untouched proves nothing was written
// over it.
func TestAgentdefCompileRefusesUnmarkedFileWithoutForce(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-unmarked")
	if _, stderr, code := c.run("agents", "agentdef-unmarked", "--create", "Legacy Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create: exit %d: %s", code, stderr)
	}
	// Hand-author the codex target before any compile ever reaches it.
	codexDir := filepath.Join(dir, ".codex", "agents")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexPath := filepath.Join(codexDir, "legacy-bot.toml")
	handAuthored := "# a hand-written codex agent file, no commandem marker\n"
	if err := os.WriteFile(codexPath, []byte(handAuthored), 0o644); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := c.run("agents", "agentdef-unmarked", "--compile", "legacy-bot", "--engine", "codex", "--apply", "--json")
	if code != 1 {
		t.Fatalf("expected --compile --apply to refuse the unmarked file (exit 1), got %d: %s\n%s", code, stderr, out)
	}
	after, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != handAuthored {
		t.Fatal("the hand-authored codex file was overwritten despite having no commandem marker")
	}

	// --force lifts the refusal.
	if _, stderr, code := c.run("agents", "agentdef-unmarked", "--compile", "legacy-bot", "--engine", "codex", "--apply", "--force"); code != 0 {
		t.Fatalf("--compile --apply --force: exit %d: %s", code, stderr)
	}
	after2, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after2) == handAuthored {
		t.Fatal("--force should have overwritten the hand-authored file")
	}
}

// TestAgentdefSelfGateRefusesApplyAndCreate is the unattended self-gate
// acceptance: COMMANDEM_AGENT_RUN=1 refuses both --compile --apply and
// --create --template, before any write.
func TestAgentdefSelfGateRefusesApplyAndCreate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-gate")
	if _, stderr, code := c.run("agents", "agentdef-gate", "--create", "Gate Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create: exit %d: %s", code, stderr)
	}

	_, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "agentdef-gate", "--compile", "gate-bot", "--engine", "codex", "--apply")
	if code != 1 {
		t.Fatalf("expected the self-gate to refuse --compile --apply under COMMANDEM_AGENT_RUN=1 (exit 1), got %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("expected a refusal message on stderr, got: %s", stderr)
	}
	codexPath := filepath.Join(dir, ".codex", "agents", "gate-bot.toml")
	if _, err := os.Stat(codexPath); err == nil {
		t.Fatal("the self-gate should have refused before any write")
	}

	_, stderr, code = c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "agentdef-gate", "--create", "Other Bot", "--template", "blank")
	if code != 1 {
		t.Fatalf("expected the self-gate to refuse --create --template under COMMANDEM_AGENT_RUN=1 (exit 1), got %d: %s", code, stderr)
	}
	otherPath := filepath.Join(dir, ".commandem", "agents", "other-bot.toml")
	if _, err := os.Stat(otherPath); err == nil {
		t.Fatal("the self-gate should have refused --create --template before any write")
	}
}

// TestAgentdefImportManagedFixtureMapsRows uses the owner fixture A2 ships
// (internal/agentdef/testdata/managed/blank-agent.json) to prove --import
// maps the Managed wire object into preview rows without writing anything,
// then that --apply saves the resulting definition.
func TestAgentdefImportManagedFixtureMapsRows(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-import")
	fixture, err := filepath.Abs(filepath.Join("..", "..", "internal", "agentdef", "testdata", "managed", "blank-agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fixture); err != nil {
		t.Fatalf("owner fixture missing: %v", err)
	}

	out, stderr, code := c.run("agents", "agentdef-import", "--import", fixture, "--json")
	if code != 0 {
		t.Fatalf("import: exit %d: %s", code, stderr)
	}
	var resp struct {
		Import struct {
			Slug    string `json:"slug"`
			Name    string `json:"name"`
			Applied bool   `json:"applied"`
			Mapping []struct {
				Field string `json:"field"`
				Class string `json:"class"`
				Note  string `json:"note"`
			} `json:"mapping"`
		} `json:"import"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode --import --json (want an object under \"import\"): %v\n%s", err, out)
	}
	if resp.Import.Applied {
		t.Fatal("--import without --apply must not have saved anything")
	}
	if len(resp.Import.Mapping) == 0 {
		t.Fatal("expected --import --json to map at least one field row")
	}
	foundName := false
	for _, row := range resp.Import.Mapping {
		if row.Field == "name" {
			foundName = true
			if row.Class == "" || row.Note == "" {
				t.Errorf("mapping row for \"name\" is missing class/note: %+v", row)
			}
		}
	}
	if !foundName {
		t.Fatalf("expected a mapping row for the \"name\" field: %+v", resp.Import.Mapping)
	}
	if _, err := os.Stat(filepath.Join(dir, ".commandem", "agents")); err == nil {
		t.Fatal("--import without --apply must not create .commandem/agents")
	}

	out, stderr, code = c.run("agents", "agentdef-import", "--import", fixture, "--apply", "--json")
	if code != 0 {
		t.Fatalf("import --apply: exit %d: %s", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode --import --apply --json: %v\n%s", err, out)
	}
	if !resp.Import.Applied {
		t.Fatal("expected applied=true after --import --apply")
	}
	saved := filepath.Join(dir, ".commandem", "agents", resp.Import.Slug+".toml")
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("expected a saved definition at %s: %v", saved, err)
	}

	// The self-gate also refuses --import --apply.
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "agentdef-import", "--import", fixture, "--name", "Gated Import", "--apply"); code != 1 {
		t.Fatalf("expected the self-gate to refuse --import --apply, got %d: %s", code, stderr)
	}
}

// TestAgentdefValidateExportConvert rounds out A4's remaining modes:
// --validate on a freshly created definition, --export --to managed-agents
// (raw JSON on stdout, not wrapped in a commandem --json envelope), and
// --convert switching encodings (which must leave exactly one source file
// behind -- never the ambiguous toml+yaml pair section 1.1 refuses).
func TestAgentdefValidateExportConvert(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-vec")
	if _, stderr, code := c.run("agents", "agentdef-vec", "--create", "Valid Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create: exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("agents", "agentdef-vec", "--validate", "valid-bot", "--json")
	if code != 0 {
		t.Fatalf("validate: exit %d: %s", code, stderr)
	}
	var v struct {
		Validate struct {
			Valid bool `json:"valid"`
		} `json:"validate"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("decode --validate --json: %v\n%s", err, out)
	}
	if !v.Validate.Valid {
		t.Fatalf("expected a freshly created agent to validate clean: %s", out)
	}

	// --export overlays CHANGED modeled fields onto the IMPORTED Managed wire
	// object (managed.go's doc comment); a definition with populated
	// Tools.Allow that was never imported has no per-capability toolset
	// config to toggle and is correctly refused ("lacks an explicit modeled
	// configuration") -- an honest A2 boundary, not a bug to route around.
	// So export the round-trip case the feature is actually for: import the
	// owner fixture, then export it unedited.
	fixture, err := filepath.Abs(filepath.Join("..", "..", "internal", "agentdef", "testdata", "managed", "blank-agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := c.run("agents", "agentdef-vec", "--import", fixture, "--apply"); code != 0 {
		t.Fatalf("import for export round-trip: exit %d: %s", code, stderr)
	}
	exported, stderr, code := c.run("agents", "agentdef-vec", "--export", "untitled-agent", "--to", "managed-agents")
	if code != 0 {
		t.Fatalf("export: exit %d: %s", code, stderr)
	}
	var managed map[string]any
	if err := json.Unmarshal([]byte(exported), &managed); err != nil {
		t.Fatalf("--export --to managed-agents did not print raw Managed JSON: %v\n%s", err, exported)
	}
	if managed["name"] != "Untitled agent" {
		t.Fatalf("expected the exported Managed object to carry name \"Untitled agent\", got %v", managed["name"])
	}

	tomlPath := filepath.Join(dir, ".commandem", "agents", "valid-bot.toml")
	yamlPath := filepath.Join(dir, ".commandem", "agents", "valid-bot.yaml")
	if _, stderr, code := c.run("agents", "agentdef-vec", "--convert", "valid-bot", "--to", "yaml", "--json"); code != 0 {
		t.Fatalf("convert: exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(tomlPath); err == nil {
		t.Fatal("--convert should remove the old-encoding source, never leave an ambiguous pair")
	}
	if _, err := os.Stat(yamlPath); err != nil {
		t.Fatalf("expected a new YAML source after --convert: %v", err)
	}
	if _, stderr, code := c.run("agents", "agentdef-vec", "--validate", "valid-bot"); code != 0 {
		t.Fatalf("validate after convert: exit %d: %s", code, stderr)
	}

	if _, stderr, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "agents", "agentdef-vec", "--convert", "valid-bot", "--to", "json"); code != 1 {
		t.Fatalf("expected the self-gate to refuse --convert, got %d: %s", code, stderr)
	}
}

// TestAgentdefSourceShowsRawDefinition drives the Agent Builder U2 Raw-toggle
// backend end to end: `--source <name>` must print the EXACT bytes stored on
// disk (never a re-encode -- Document.Data, not a typed round-trip through
// Encode), in whichever of the three encodings the definition actually
// lives in, and must refuse cleanly for a name with no commandem.agent
// definition at all (a legacy .claude/agents/*.md-only persona, say).
func TestAgentdefSourceShowsRawDefinition(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("agentdef-source")
	if _, stderr, code := c.run("agents", "agentdef-source", "--create", "Raw Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create: exit %d: %s", code, stderr)
	}

	tomlPath := filepath.Join(dir, ".commandem", "agents", "raw-bot.toml")
	want, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("read the definition this test is about to ask the CLI for: %v", err)
	}

	out, stderr, code := c.run("agents", "agentdef-source", "--source", "raw-bot", "--json")
	if code != 0 {
		t.Fatalf("--source --json: exit %d: %s", code, stderr)
	}
	var resp struct {
		Source struct {
			Slug   string `json:"slug"`
			Path   string `json:"path"`
			Format string `json:"format"`
			Data   string `json:"data"`
		} `json:"source"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode --source --json: %v\n%s", err, out)
	}
	if resp.Source.Slug != "raw-bot" {
		t.Errorf("expected slug raw-bot, got %q", resp.Source.Slug)
	}
	if resp.Source.Format != "toml" {
		t.Errorf("expected format toml, got %q", resp.Source.Format)
	}
	if resp.Source.Path != filepath.Join(".commandem", "agents", "raw-bot.toml") {
		t.Errorf("expected a project-relative path, got %q", resp.Source.Path)
	}
	if resp.Source.Data != string(want) {
		t.Fatalf("--source did not print the exact on-disk bytes.\nwant:\n%s\ngot:\n%s", want, resp.Source.Data)
	}

	// Plain (non-JSON) mode prints just the raw bytes to stdout.
	plain, stderr, code := c.run("agents", "agentdef-source", "--source", "raw-bot")
	if code != 0 {
		t.Fatalf("--source (plain): exit %d: %s", code, stderr)
	}
	if plain != string(want) {
		t.Fatalf("plain --source did not print the exact on-disk bytes.\nwant:\n%s\ngot:\n%s", want, plain)
	}

	// A name with no commandem.agent definition (a legacy-only persona, or a
	// typo) refuses cleanly rather than printing something misleading.
	if _, stderr, code := c.run("agents", "agentdef-source", "--source", "no-such-agent", "--json"); code != 1 {
		t.Fatalf("expected --source for an absent definition to exit 1, got %d: %s", code, stderr)
	}

	// --convert to YAML, then --source must report the NEW encoding and the
	// NEW exact bytes -- proving this reads the resolved source, not a
	// cached TOML assumption.
	if _, stderr, code := c.run("agents", "agentdef-source", "--convert", "raw-bot", "--to", "yaml"); code != 0 {
		t.Fatalf("convert to yaml: exit %d: %s", code, stderr)
	}
	yamlPath := filepath.Join(dir, ".commandem", "agents", "raw-bot.yaml")
	wantYAML, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatalf("read the converted yaml definition: %v", err)
	}
	out2, stderr, code := c.run("agents", "agentdef-source", "--source", "raw-bot", "--json")
	if code != 0 {
		t.Fatalf("--source --json after convert: exit %d: %s", code, stderr)
	}
	var resp2 struct {
		Source struct {
			Format string `json:"format"`
			Data   string `json:"data"`
		} `json:"source"`
	}
	if err := json.Unmarshal([]byte(out2), &resp2); err != nil {
		t.Fatalf("decode --source --json after convert: %v\n%s", err, out2)
	}
	if resp2.Source.Format != "yaml" {
		t.Errorf("expected format yaml after convert, got %q", resp2.Source.Format)
	}
	if resp2.Source.Data != string(wantYAML) {
		t.Fatalf("--source after convert did not follow the resolved yaml source")
	}
}

// TestAgentdefTeamPersonaTemplatesCompileAllEngines drives the real shipped
// binary's `--compile <name> --engine all` dry-run for every TEAM PERSONAS
// template added by Mission 778 task t-33230cfa, the same CLI path
// TestAgentdefCreateCompileCheckLifecycle already proves for blank. It
// closes the loop internal/agentdef/compile's TestAllTemplatesValidateCompileAndGate
// proves at the package level: that compile.CompileMany logic is reachable,
// end to end, through the actual `agents --create --template` / `--compile`
// verb dispatch.
//
// release-manager is routed by role (not a pinned model), so --engine all
// must succeed cleanly on every one of the 5 engine targets -- the design
// doc's own named example ("compile per engine, e.g. Release Manager on
// codex"). fable pins model.id="fable" (the project's own auditor model
// alias, not a claude-prefixed id), so it also compiles cleanly everywhere.
// commander pins model.id="claude-opus-5-5" (ported verbatim from its
// source .claude/agents/commander.md), so --engine all compiles every other
// engine and reports codex as a skipped target; asking for codex alone
// still fails.
func TestAgentdefTeamPersonaTemplatesCompileAllEngines(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("agentdef-personas")

	for _, tc := range []struct {
		template string
		name     string
		wantCode int
	}{
		{"release-manager", "Release Czar", 0},
		{"fable", "Audit Bot", 0},
		{"commander", "Fleet Boss", 0},
	} {
		t.Run(tc.template, func(t *testing.T) {
			if _, stderr, code := c.run("agents", "agentdef-personas", "--create", tc.name, "--template", tc.template); code != 0 {
				t.Fatalf("create --template %s: exit %d: %s", tc.template, code, stderr)
			}
			slug := agentdefNormalizeSlugForTest(tc.name)
			out, stderr, code := c.run("agents", "agentdef-personas", "--compile", slug, "--engine", "all", "--json")
			if code != tc.wantCode {
				t.Fatalf("compile --engine all for %s: exit %d (want %d): stdout=%s stderr=%s", tc.template, code, tc.wantCode, out, stderr)
			}
			if tc.template == "commander" {
				// Fix round 1: "all" skips the incompatible engine with a plain
				// reason; asking for codex explicitly is still refused.
				if !strings.Contains(out, `"skipped": true`) || !strings.Contains(out, "Codex cannot run") {
					t.Fatalf("expected codex to be reported as a skip for %s, got: %s", tc.template, out)
				}
				if _, stderr, code := c.run("agents", "agentdef-personas", "--compile", slug, "--engine", "codex"); code == 0 || !strings.Contains(stderr, "Codex") {
					t.Fatalf("explicit codex must still be refused for %s: exit %d %s", tc.template, code, stderr)
				}
			}
		})
	}
}

// agentdefNormalizeSlugForTest mirrors agentdef.NormalizeSlug without
// importing the internal package from an e2e test that otherwise only
// drives the compiled binary.
func agentdefNormalizeSlugForTest(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// TestAgentsListExposesPersonaRole: `agents <project> --json` carries the
// declared persona.role both on the portable definition row and on the
// compiled engine file it produced (the data the operator-note cards read).
func TestAgentsListExposesPersonaRole(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("persona-demo")
	if _, stderr, code := c.run("agents", "persona-demo", "--create", "Dev Lane", "--template", "developer"); code != 0 {
		t.Fatalf("create --template developer: exit %d: %s", code, stderr)
	}
	if _, stderr, code := c.run("agents", "persona-demo", "--create", "Plain Lane", "--template", "blank"); code != 0 {
		t.Fatalf("create --template blank: exit %d: %s", code, stderr)
	}
	out, stderr, code := c.run("agents", "persona-demo", "--json")
	if code != 0 {
		t.Fatalf("agents --json exit %d: %s", code, stderr)
	}
	var rows []struct {
		Agents []struct {
			Path        string `json:"path"`
			PersonaRole string `json:"persona_role"`
		} `json:"agents"`
		Definitions []struct {
			Slug        string `json:"slug"`
			PersonaRole string `json:"persona_role"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("decode agents --json: %v\n%s", err, out)
	}
	defRole := map[string]string{}
	for _, d := range rows[0].Definitions {
		defRole[d.Slug] = d.PersonaRole
	}
	if defRole["dev-lane"] != "developer" || defRole["plain-lane"] != "" || len(defRole) != 2 {
		t.Errorf("definition roles = %v, want dev-lane=developer, plain-lane unset", defRole)
	}
	fileRole := map[string]string{}
	for _, a := range rows[0].Agents {
		fileRole[filepath.Base(a.Path)] = a.PersonaRole
	}
	if fileRole["dev-lane.md"] != "developer" || fileRole["plain-lane.md"] != "" {
		t.Errorf("engine file roles = %v", fileRole)
	}
}

// TestPersonaTemplatesValidateAndCompileAll: for each of the seven role
// personas, a fresh temp project must pass `--validate` immediately after
// `--create --template` (no dangling gate reference) and `--compile --engine
// all` must succeed for every engine (no engine-pinned model), and the
// created definition must carry the role through `agents <project> --json`.
func TestPersonaTemplatesValidateAndCompileAll(t *testing.T) {
	t.Parallel()
	personas := map[string]string{
		"orchestrator": "orchestrator", "developer": "developer", "debugger": "debugger",
		"reviewer": "reviewer", "planner": "planner", "tester": "tester", "researcher": "researcher",
	}
	for role, slug := range personas {
		role, slug := role, slug
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			c := newCLI(t)
			proj := "persona-" + role
			c.gitRepo(proj)
			if _, stderr, code := c.run("agents", proj, "--create", "Lane", "--template", slug); code != 0 {
				t.Fatalf("create: exit %d: %s", code, stderr)
			}
			out, stderr, code := c.run("agents", proj, "--validate", "lane", "--json")
			if code != 0 || !strings.Contains(out, `"valid": true`) && !strings.Contains(out, `"valid":true`) {
				t.Fatalf("validate right after create: exit %d: %s\n%s", code, stderr, out)
			}
			if out, stderr, code := c.run("agents", proj, "--compile", "lane", "--engine", "all", "--json"); code != 0 {
				t.Fatalf("compile --engine all: exit %d: %s\n%s", code, stderr, out)
			}
			listing, _, _ := c.run("agents", proj, "--json")
			if !strings.Contains(listing, `"persona_role": "`+role+`"`) && !strings.Contains(listing, `"persona_role":"`+role+`"`) {
				t.Errorf("agents --json does not report persona_role %q:\n%s", role, listing)
			}
		})
	}
}
