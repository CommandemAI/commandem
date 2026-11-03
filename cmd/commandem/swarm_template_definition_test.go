package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const defAuditorTOML = `schema = "commandem.agent"
version = 1
name = "Auditor"
slug = "auditor"
system = "Audit carefully."
skills = ["x"]

[model]
id = "claude-opus-5-5"
effort = "high"

[routing]
engine = "claude"

[permissions]
mode = "edit"
policy = "fleet"
allow_web = true
`

const noDefTemplate = "name='plain'\n[caps]\nmax_turns=3\nmax_budget_usd=0.25\nfanout=2\nverify='true'\n[[worker]]\nproject='Alpha'\ntask='Inspect the thing'\nrole='worker'\nagent='claude'\nmodel='m1'\n[[worker]]\nproject='Beta'\ntask='Inspect the other thing'\n"

func defTemplate(worker string) string {
	return "name='teamed'\n[caps]\nmax_turns=3\nmax_budget_usd=0.25\nfanout=2\nverify='true'\n[[worker]]\nproject='Alpha'\ntask='Audit it'\n" + worker
}

func defGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_SWARM_DEF_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("%s drifted (a template without definition must stay byte-identical)\nwant:\n%s\ngot:\n%s", name, want, got)
	}
}

// A template with no definition keeps today's exact preview bytes.
func TestSwarmRunNoDefinitionGolden(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "plain", noDefTemplate)
	defGolden(t, "swarm_run_nodef.json.golden", templateCLIOK(t, "run", "plain", "--json"))
	defGolden(t, "swarm_run_nodef.txt.golden", templateCLIOK(t, "run", "plain"))
}

func defFixture(t *testing.T, worker string) templateCLIFixture {
	f := templateCLISetup(t)
	templateCLIWrite(t, filepath.Join(f.projects["Alpha"], ".commandem", "agents", "auditor.toml"), defAuditorTOML)
	templateCLISave(t, "teamed", defTemplate(worker))
	return f
}

func defPlan(t *testing.T) map[string]any {
	t.Helper()
	return templateCLIJSON(t, templateCLIOK(t, "run", "teamed", "--json"), "swarm_plan")
}

func TestSwarmRunPreviewShowsDefinition(t *testing.T) {
	defFixture(t, "definition='project:auditor'\n")
	plan := defPlan(t)
	if plan["execution_available"] != false {
		t.Fatalf("execution must be unavailable: %v", plan["execution_available"])
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(plan["plan_revision"].(string)) {
		t.Fatalf("plan_revision: %v", plan["plan_revision"])
	}
	if b, _ := plan["execution_boundary"].(string); !strings.Contains(b, "not built yet") {
		t.Fatalf("boundary must say not built yet: %q", b)
	}
	w := plan["workers"].([]any)[0].(map[string]any)
	d := w["definition"].(map[string]any)
	if d["ref"] != "project:auditor" || d["source"] != "project" || len(d["sha256"].(string)) != 64 {
		t.Fatalf("definition pin: %v", d)
	}
	if a := w["applied"].(map[string]any); a["engine"] != "claude" || a["model"] != "claude-opus-5-5" || a["effort"] != "high" {
		t.Fatalf("applied: %v", a)
	}
	if h, _ := w["honoured"].([]any); len(h) == 0 {
		t.Fatalf("honoured missing: %v", w)
	}
	var safety, quality bool
	for _, u := range w["unhonoured"].([]any) {
		switch u.(map[string]any)["class"] {
		case "safety":
			safety = true
		case "quality":
			quality = true
		}
	}
	if !safety || !quality {
		t.Fatalf("unhonoured classes: %v", w["unhonoured"])
	}
	text := templateCLIOK(t, "run", "teamed")
	for _, want := range []string{"plan_revision:", "project:auditor", "would honour", "would apply (not executable in this release)", "UNHONOURED (SAFETY", "UNHONOURED (quality", "Execution: BLOCKED"} {
		if !strings.Contains(text, want) {
			t.Fatalf("human form lacks %q:\n%s", want, text)
		}
	}
}

func TestSwarmRunRoutingDefaultDefinition(t *testing.T) {
	f := templateCLISetup(t)
	templateCLIWrite(t, filepath.Join(f.projects["Alpha"], ".commandem", "agents", "auditor.toml"), defAuditorTOML)
	templateCLISave(t, "teamed", "name='teamed'\n[caps]\nmax_turns=3\nverify='true'\n[routing]\ndefinition='project:auditor'\n[[worker]]\nproject='Alpha'\ntask='Audit it'\n")
	w := defPlan(t)["workers"].([]any)[0].(map[string]any)
	if w["definition"].(map[string]any)["ref"] != "project:auditor" {
		t.Fatalf("routing default not resolved: %v", w)
	}
}

func TestSwarmRunPlanRevision(t *testing.T) {
	f := defFixture(t, "definition='project:auditor'\n")
	a, b := defPlan(t)["plan_revision"], defPlan(t)["plan_revision"]
	if a != b {
		t.Fatalf("plan_revision unstable: %v vs %v", a, b)
	}
	path := filepath.Join(f.projects["Alpha"], ".commandem", "agents", "auditor.toml")
	raw, _ := os.ReadFile(path)
	templateCLIWrite(t, path, strings.Replace(string(raw), "Audit carefully.", "Audit carefully!", 1))
	if c := defPlan(t)["plan_revision"]; c == a {
		t.Fatal("a 1-byte definition edit did not change plan_revision")
	}
}

func TestSwarmRunPreviewConflictsAndMissing(t *testing.T) {
	defFixture(t, "definition='project:auditor'\nagent='codex'\n")
	if se := templateCLIFail(t, "run", "teamed", "--json"); !strings.Contains(se, "codex") || !strings.Contains(se, "claude") {
		t.Fatalf("conflict must name both engines: %s", se)
	}
	templateCLISave(t, "teamed", defTemplate("definition='project:nope'\n"))
	if se := templateCLIFail(t, "run", "teamed", "--json"); !strings.Contains(se, "project:nope") {
		t.Fatalf("missing ref must be named: %s", se)
	}
}

// The non-negotiable rule: any resolved definition refuses --execute before
// any run record, swarm record, worktree or provider process exists.
func TestSwarmRunExecuteRefusesDefinition(t *testing.T) {
	for name, worker := range map[string]string{
		"worker":          "definition='project:auditor'\n",
		"routing-default": "",
	} {
		t.Run(name, func(t *testing.T) {
			f := defFixture(t, worker)
			if name == "routing-default" {
				templateCLISave(t, "teamed", "name='teamed'\n[caps]\nmax_turns=3\nverify='true'\n[routing]\ndefinition='project:auditor'\n[[worker]]\nproject='Alpha'\ntask='Audit it'\n")
			}
			before := templateCLITree(t, f.root)
			code, out, se := templateCLICommand(t, "run", "teamed", "--execute", "--yes", "--json")
			if code == 0 || out != "" || !strings.Contains(se, "definition execution is not built yet") {
				t.Fatalf("must refuse: exit=%d out=%q err=%q", code, out, se)
			}
			templateCLIUnchanged(t, f, before)
			if _, err := os.Stat(f.marker); err == nil {
				t.Fatal("a provider or check ran")
			}
			for _, rel := range []string{"swarms", "agents.json"} {
				if _, err := os.Stat(filepath.Join(f.support, rel)); err == nil {
					t.Fatalf("%s was created before refusal", rel)
				}
			}
		})
	}
}

var _ = json.Marshal

const defLooseTOML = `schema = "commandem.agent"
version = 1
name = "Loose"
slug = "loose"
system = "x"

[routing]
role = "auditor"
account = "paid-work"

[permissions]
mode = "edit"
policy = "fleet"
`

// Review items 2 and 3: role/account are visible, wording does not imply
// execution exists, and an undetermined engine is never guessed.
func TestSwarmRunPreviewWordingRoleAccountEngine(t *testing.T) {
	f := defFixture(t, "definition='project:loose'\n")
	templateCLIWrite(t, filepath.Join(f.projects["Alpha"], ".commandem", "agents", "loose.toml"), defLooseTOML)
	text := templateCLIOK(t, "run", "teamed")
	for _, bad := range []string{"will proceed", "execution refused"} {
		if strings.Contains(text, bad) {
			t.Fatalf("wording implies execution exists (%q):\n%s", bad, text)
		}
	}
	for _, want := range []string{"engine not determined", "role=auditor", "account=paid-work"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "engine=claude") {
		t.Fatalf("engine was guessed:\n%s", text)
	}
	a := defPlan(t)["workers"].([]any)[0].(map[string]any)["applied"].(map[string]any)
	if a["role"] != "auditor" || a["account"] != "paid-work" || a["engine"] != nil {
		t.Fatalf("applied: %v", a)
	}
	// A worker's own explicit role/account outrank the definition's.
	templateCLISave(t, "teamed", defTemplate("definition='project:loose'\nagent='claude'\nrole='other'\naccount='mine'\n"))
	a = defPlan(t)["workers"].([]any)[0].(map[string]any)["applied"].(map[string]any)
	if a["engine"] != "claude" || a["role"] != "other" || a["account"] != "mine" {
		t.Fatalf("explicit precedence: %v", a)
	}
	h, _ := json.Marshal(defPlan(t)["workers"].([]any)[0].(map[string]any)["honoured"])
	if !strings.Contains(string(h), "routing.account (overridden by worker account)") || strings.Contains(string(h), `"routing.account"`) {
		t.Fatalf("honoured must say the account is overridden: %s", h)
	}
}

// Review blocker 1 at the CLI: an empty parameter must refuse at preview and
// at execute, leaving the tree untouched.
func TestSwarmRunEmptyDefinitionParamRefused(t *testing.T) {
	f := defFixture(t, "definition='{{d}}'\n")
	templateCLISave(t, "teamed", "name='teamed'\n[params]\nd={default=''}\n[caps]\nmax_turns=3\nverify='true'\n[[worker]]\nproject='Alpha'\ntask='Audit it'\ndefinition='{{d}}'\n")
	before := templateCLITree(t, f.root)
	for _, args := range [][]string{{"run", "teamed", "--json"}, {"run", "teamed", "--execute", "--yes", "--json"}} {
		if se := templateCLIFail(t, args...); !strings.Contains(se, "definition slot is empty") {
			t.Fatalf("%v: %s", args, se)
		}
	}
	templateCLIUnchanged(t, f, before)
}
