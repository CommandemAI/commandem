// Agent Builder editor (Mission m-ad137ec2, round 2): `agents <project> --set
// <name>` is the field-edit backend of the app's editor. Dry-run by default,
// --apply writes through the comment/encoding-preserving writer, and an
// invalid draft is judged by Go and refused on both paths.
package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type setJSON struct {
	Set struct {
		Slug            string   `json:"slug"`
		Applied         bool     `json:"applied"`
		Changed         bool     `json:"changed"`
		Fields          []string `json:"fields"`
		Valid           bool     `json:"valid"`
		Error           string   `json:"error"`
		OutcomeCheck    string   `json:"outcome_check"`
		NextStep        string   `json:"next_step"`
		RecompileNeeded bool     `json:"recompile_needed"`
	} `json:"set"`
}

func TestAgentdefSetDryRunThenApplyKeepsComments(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("set1")
	if _, e, code := c.run("agents", "set1", "--create", "Editor Probe", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	src := filepath.Join(dir, ".commandem", "agents", "editor-probe.toml")
	orig, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	// An owner comment that must survive the save.
	withComment := "# keep me\n" + string(orig)
	if err := os.WriteFile(src, []byte(withComment), 0o600); err != nil {
		t.Fatal(err)
	}
	patch := `{"description":"Edited in the form","persona.role":"reviewer","tools.allow":["read","grep"]}`

	// Dry run: valid, would change, writes nothing.
	out, e, code := runInDirStdin(c, dir, patch, "agents", "set1", "--set", "editor-probe", "--json")
	if code != 0 {
		t.Fatalf("dry run: %d %s%s", code, out, e)
	}
	var r setJSON
	fix1JSON(t, out, &r)
	if !r.Set.Valid || !r.Set.Changed || r.Set.Applied || r.Set.Error != "" {
		t.Fatalf("dry run verdict: %s", out)
	}
	if got, _ := os.ReadFile(src); string(got) != withComment {
		t.Fatal("dry run wrote to the source")
	}

	// Apply: written, comment kept, still validates.
	out, e, code = runInDirStdin(c, dir, patch, "agents", "set1", "--set", "editor-probe", "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply: %d %s%s", code, out, e)
	}
	fix1JSON(t, out, &r)
	if !r.Set.Applied || !r.Set.RecompileNeeded {
		t.Fatalf("apply verdict: %s", out)
	}
	got, _ := os.ReadFile(src)
	if !strings.HasPrefix(string(got), "# keep me\n") || !strings.Contains(string(got), `description = "Edited in the form"`) {
		t.Fatalf("source after apply:\n%s", got)
	}
	if v, e, code := c.run("agents", "set1", "--validate", "editor-probe"); code != 0 {
		t.Fatalf("validate after save: %d %s %s", code, v, e)
	}
}

func TestAgentdefSetRefusesInvalidDraftOnBothPaths(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("set2")
	if _, e, code := c.run("agents", "set2", "--create", "Probe", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	src := filepath.Join(dir, ".commandem", "agents", "probe.toml")
	before, _ := os.ReadFile(src)
	bad := `{"tools.allow":["read","teleport"]}`
	for _, extra := range [][]string{{}, {"--apply"}} {
		args := append([]string{"agents", "set2", "--set", "probe", "--json"}, extra...)
		out, _, code := runInDirStdin(c, dir, bad, args...)
		if code == 0 {
			t.Fatalf("invalid draft accepted with %v: %s", extra, out)
		}
		var r setJSON
		fix1JSON(t, out, &r)
		if r.Set.Valid || r.Set.Applied || !strings.Contains(r.Set.Error, "teleport") {
			t.Fatalf("verdict must name the bad capability: %s", out)
		}
	}
	if after, _ := os.ReadFile(src); string(after) != string(before) {
		t.Fatal("an invalid draft modified the source")
	}
	// A field the editor does not own is refused up front, plainly.
	_, e, code := runInDirStdin(c, dir, `{"managed.raw":"x"}`, "agents", "set2", "--set", "probe")
	if code == 0 || !strings.Contains(e, "not a field the editor can change") {
		t.Fatalf("unknown field: exit %d: %s", code, e)
	}
}

func TestAgentdefSetOutcomeNotSetUpAndUnattendedRefusal(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("set3")
	if _, e, code := c.run("agents", "set3", "--create", "Gated", "--template", "blank"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	patch := `{"properties.outcome.goal":"Findings are cited","properties.outcome.gate":".commandem/gates/gated.json"}`
	out, e, code := runInDirStdin(c, dir, patch, "agents", "set3", "--set", "gated", "--json")
	if code != 0 {
		t.Fatalf("a not-yet-created gate must not be INVALID: %d %s%s", code, out, e)
	}
	var r setJSON
	fix1JSON(t, out, &r)
	if !r.Set.Valid || r.Set.OutcomeCheck != "not_set_up" || r.Set.NextStep == "" {
		t.Fatalf("want not_set_up with a next step: %s", out)
	}
	// Writes are refused inside an unattended run; the dry run is not.
	cmdOut, e2, code := c.runEnvStdin(patch, []string{"COMMANDEM_AGENT_RUN=1"}, "agents", "set3", "--set", "gated", "--apply")
	if code == 0 || !strings.Contains(e2, "unattended") {
		t.Fatalf("unattended --apply must be refused: %d %s %s", code, cmdOut, e2)
	}
}

// The editor reads its starting values from `--source --json` (`fields`), so
// the app never parses TOML/YAML/JSON itself, and they round-trip through
// `--set` (what the form loads is what it can save).
func TestAgentdefSourceExposesEditableFields(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("set4")
	if _, e, code := c.run("agents", "set4", "--create", "Fields Probe", "--template", "deep-researcher"); code != 0 {
		t.Fatalf("create: %d %s", code, e)
	}
	out, e, code := c.run("agents", "set4", "--source", "fields-probe", "--json")
	if code != 0 {
		t.Fatalf("source: %d %s", code, e)
	}
	var r struct {
		Source struct {
			Fields map[string]any `json:"fields"`
		} `json:"source"`
	}
	fix1JSON(t, out, &r)
	f := r.Source.Fields
	for _, key := range []string{"name", "description", "system", "model.id", "model.effort", "routing.engine", "routing.role",
		"persona.role", "tools.allow", "permissions.mode", "permissions.allow_web", "properties.outcome.goal",
		"properties.outcome.gate", "properties.schedule.cron", "properties.schedule.mode", "mcp_servers"} {
		if _, ok := f[key]; !ok {
			t.Errorf("fields missing %q: %s", key, out)
		}
	}
	if f["name"] != "Fields Probe" || f["properties.outcome.goal"] == "" {
		t.Fatalf("fields do not reflect the definition: %s", out)
	}
	// Saving a form with no edits sends an empty patch: a no-op, not a rewrite.
	out, e, code = runInDirStdin(c, dir, `{}`, "agents", "set4", "--set", "fields-probe", "--json")
	if code != 0 {
		t.Fatalf("no-op set: %d %s%s", code, out, e)
	}
	var s setJSON
	fix1JSON(t, out, &s)
	if s.Set.Changed || !s.Set.Valid {
		t.Fatalf("an empty patch must not change the source: %s", out)
	}
}
