package e2e

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const swarmDefE2EAuditor = "schema = \"commandem.agent\"\nversion = 1\nname = \"Auditor\"\nslug = \"auditor\"\nsystem = \"Audit carefully.\"\n\n[model]\nid = \"claude-opus-5-5\"\neffort = \"high\"\n\n[routing]\nengine = \"claude\"\n\n[permissions]\nmode = \"edit\"\npolicy = \"fleet\"\nallow_web = true\n"

// Preview resolves a definition without spawning any provider (tripwire fake
// CLIs fail loudly), its plan_revision is stable and tracks a 1-byte edit, and
// --execute refuses before any run record, swarm record or worktree exists.
func TestSwarmTemplateDefinitionPreviewAndExecuteRefusal(t *testing.T) {
	t.Parallel()
	c, env, support, marker := swarmTemplateE2EFixture(t)
	defPath := filepath.Join(c.home, "project", ".commandem", "agents", "auditor.toml")
	swarmTemplateE2EWrite(t, defPath, swarmDefE2EAuditor)
	src := filepath.Join(c.home, "team.toml")
	swarmTemplateE2EWrite(t, src, "name='team'\n[caps]\nmax_turns=1\nfanout=1\nmax_budget_usd=1\nverify='true'\n[[worker]]\nproject='Fixture'\ntask='Audit it'\ndefinition='project:auditor'\n")
	run := func(args ...string) (string, string, int) {
		t.Helper()
		return c.runEnv(env, append([]string{"swarm"}, args...)...)
	}
	if out, se, code := run("template", "save", "team", "--file", src, "--json"); code != 0 {
		t.Fatal(code, out, se)
	}
	plan := func() map[string]any {
		t.Helper()
		out, se, code := run("run", "team", "--json")
		if code != 0 || se != "" {
			t.Fatal(code, out, se)
		}
		return swarmTemplateE2EEnvelope(t, out, "swarm_plan")
	}
	before := swarmTemplateE2ETree(t, c.home)
	p1, p2 := plan(), plan()
	rev := p1["plan_revision"]
	if s, _ := rev.(string); len(s) != 64 || rev != p2["plan_revision"] {
		t.Fatalf("plan_revision not stable: %v vs %v", rev, p2["plan_revision"])
	}
	if p1["execution_available"] != false {
		t.Fatal("execution must be unavailable", p1)
	}
	w := p1["workers"].([]any)[0].(map[string]any)
	if w["definition"].(map[string]any)["ref"] != "project:auditor" || w["applied"] == nil || w["unhonoured"] == nil {
		t.Fatal("definition block missing", w)
	}
	text, se, code := run("run", "team")
	if code != 0 || se != "" || !strings.Contains(text, "UNHONOURED (SAFETY") || !strings.Contains(text, "plan_revision: "+rev.(string)) {
		t.Fatal(code, text, se)
	}
	if after := swarmTemplateE2ETree(t, c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("preview mutated the tree")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("preview spawned a provider or check")
	}
	swarmTemplateE2EWrite(t, defPath, strings.Replace(swarmDefE2EAuditor, "Audit carefully.", "Audit carefully!", 1))
	if plan()["plan_revision"] == rev {
		t.Fatal("a 1-byte definition edit did not change plan_revision")
	}
	before = swarmTemplateE2ETree(t, c.home)
	out, se, code := run("run", "team", "--execute", "--yes", "--json")
	if code == 0 || out != "" || !strings.Contains(se, "definition execution is not built yet") {
		t.Fatalf("execute must refuse: code=%d out=%q err=%q", code, out, se)
	}
	if after := swarmTemplateE2ETree(t, c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("refused execute left run records or worktrees")
	}
	for _, rel := range []string{"swarms", "agents.json"} {
		if _, err := os.Stat(filepath.Join(support, rel)); err == nil {
			t.Fatalf("%s exists after refusal", rel)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("refused execute spawned a provider or check")
	}
}

// Review blocker: an empty parameter used to turn a declared definition into
// "no definition" and --execute started the worker. It must refuse at preview
// and execute, leaving no run record, swarm record or worktree.
func TestSwarmTemplateEmptyDefinitionParamRefusedE2E(t *testing.T) {
	t.Parallel()
	c, env, support, marker := swarmTemplateE2EFixture(t)
	src := filepath.Join(c.home, "empty.toml")
	swarmTemplateE2EWrite(t, src, "name='empty'\n[params]\nd={default=''}\n[caps]\nmax_turns=1\nfanout=1\nmax_budget_usd=1\nverify='true'\n[[worker]]\nproject='Fixture'\ntask='Audit it'\ndefinition='{{d}}'\n")
	run := func(args ...string) (string, string, int) {
		return c.runEnv(env, append([]string{"swarm"}, args...)...)
	}
	if out, se, code := run("template", "save", "empty", "--file", src, "--json"); code != 0 {
		t.Fatal(code, out, se)
	}
	before := swarmTemplateE2ETree(t, c.home)
	for _, args := range [][]string{{"run", "empty", "--json"}, {"run", "empty", "--execute", "--yes", "--json"}} {
		out, se, code := run(args...)
		if code == 0 || out != "" || !strings.Contains(se, "definition slot is empty") {
			t.Fatalf("%v must refuse: code=%d out=%q err=%q", args, code, out, se)
		}
	}
	if after := swarmTemplateE2ETree(t, c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("refusal left state behind")
	}
	for _, rel := range []string{"swarms", "agents.json"} {
		if _, err := os.Stat(filepath.Join(support, rel)); err == nil {
			t.Fatalf("%s exists after refusal", rel)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a provider or check ran")
	}
}
