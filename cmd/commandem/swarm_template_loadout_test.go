package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

// writeTestLoadouts writes the file the app exports, into a support dir.
func writeTestLoadouts(t *testing.T, supportDir string, ls ...loadout.Loadout) {
	t.Helper()
	raw, err := json.Marshal(loadout.File{SchemaVersion: loadout.CurrentSchemaVersion, Loadouts: ls})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(supportDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(supportDir, loadout.FileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadoutPreview(t *testing.T, f templateCLIFixture, name, tmpl string) swarmTemplatePreview {
	t.Helper()
	templateCLISave(t, name, tmpl)
	out := templateCLIOK(t, "run", name, "--json")
	var env struct {
		Plan swarmTemplatePreview `json:"swarm_plan"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err, out)
	}
	return env.Plan
}

const loadoutRosterTmpl = "name='%s'\n[routing]\nloadout='review-loadout'\n" +
	"[[worker]]\nproject='Alpha'\ntask='one'\n" + // takes the squadron-wide Loadout
	"[[worker]]\nproject='Beta'\ntask='two'\nloadout='authored-loadout'\n" + // its own Loadout
	"[[worker]]\nproject='Alpha'\ntask='three'\nloadout='review-loadout'\nmodel='explicit-model'\neffort='low'\n" // explicit overrides

func TestSwarmTemplateLoadoutResolution(t *testing.T) {
	f := templateCLISetup(t)
	plan := loadoutPreview(t, f, "ro", strings.Replace(loadoutRosterTmpl, "%s", "ro", 1))
	if len(plan.Workers) != 3 || !plan.ExecutionAvailable {
		t.Fatalf("%+v", plan)
	}
	w1, w2, w3 := plan.Workers[0], plan.Workers[1], plan.Workers[2]
	if w1.Routing.Agent != "codex" || w1.Routing.Effort != "high" || w1.Routing.Model != "" ||
		w1.LoadoutApplied == nil || w1.LoadoutApplied.Source != "routing" || strings.Join(w1.LoadoutApplied.FromLoadout, ",") != "agent,effort" {
		t.Fatalf("squadron-wide Loadout: %+v / %+v", w1.Routing, w1.LoadoutApplied)
	}
	if w2.Routing.Agent != "claude" || w2.LoadoutApplied.Source != "worker" || w2.LoadoutApplied.Name != "authored-loadout" {
		t.Fatalf("per-worker Loadout: %+v / %+v", w2.Routing, w2.LoadoutApplied)
	}
	if w3.Routing.Agent != "codex" || w3.Routing.Model != "explicit-model" || w3.Routing.Effort != "low" ||
		strings.Join(w3.LoadoutApplied.FromLoadout, ",") != "agent" {
		t.Fatalf("explicit fields must override: %+v / %+v", w3.Routing, w3.LoadoutApplied)
	}
}

func TestSwarmTemplateLoadoutOtherAgentDropsProviderFields(t *testing.T) {
	f := templateCLISetup(t)
	plan := loadoutPreview(t, f, "other", "name='other'\n[routing]\nloadout='review-loadout'\n[[worker]]\nproject='Alpha'\ntask='x'\nagent='claude'\n")
	w := plan.Workers[0]
	if w.Routing.Agent != "claude" || w.Routing.Effort != "" || w.LoadoutApplied.Skipped == "" {
		t.Fatalf("%+v / %+v", w.Routing, w.LoadoutApplied)
	}
}

func TestSwarmTemplateUnknownLoadoutRefusedAtPreview(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "bad", "name='bad'\n[[worker]]\nproject='Alpha'\ntask='x'\nloadout='nope'\n")
	if se := templateCLIFail(t, "run", "bad", "--json"); !strings.Contains(se, "unknown Loadout") {
		t.Fatal(se)
	}
	templateCLISave(t, "bad2", "name='bad2'\n[targets]\nprojects=['Alpha']\n[task]\ntext='x'\n[routing]\nloadout='nope'\n")
	if se := templateCLIFail(t, "run", "bad2", "--json"); !strings.Contains(se, "unknown Loadout") {
		t.Fatal(se)
	}
}

func TestSwarmTemplateLoadoutNewerSchemaRefused(t *testing.T) {
	f := templateCLISetup(t)
	templateCLIWrite(t, filepath.Join(f.support, loadout.FileName), `{"schema_version":99,"loadouts":[]}`)
	templateCLISave(t, "newer", "name='newer'\n[targets]\nprojects=['Alpha']\n[task]\ntext='x'\n[routing]\nloadout='review-loadout'\n")
	if se := templateCLIFail(t, "run", "newer", "--json"); !strings.Contains(se, "newer schema") {
		t.Fatal(se)
	}
}

func TestSwarmTemplateLoadoutModes(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support,
		loadout.Loadout{ID: "a", Name: "full", Agent: "claude", PermissionMode: "bypassPermissions"},
		loadout.Loadout{ID: "b", Name: "plan-only", Agent: "claude", PermissionMode: "plan"},
		loadout.Loadout{ID: "c", Name: "strict-priv", Agent: "claude", PermissionMode: "bypassPermissions", PrivacyMode: "strict"},
		loadout.Loadout{ID: "d", Name: "odd", Agent: "claude", PermissionMode: "godMode"})
	plan := loadoutPreview(t, f, "modes", "name='modes'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='full'\n[[worker]]\nproject='Alpha'\ntask='2'\nloadout='plan-only'\n")
	full, ro := plan.Workers[0].LoadoutApplied, plan.Workers[1].LoadoutApplied
	if full.ReadOnly || !strings.Contains(full.ModeNote, "tool floor stays") || !ro.ReadOnly || len(plan.LoadoutBlockers) != 0 {
		t.Fatalf("%+v %+v %v", full, ro, plan.LoadoutBlockers)
	}
	// A bypass Loadout produces exactly the dispatch a Loadout-free worker
	// gets: same route options, nothing lifted (the floor is not an option).
	base, err := initialAssignmentOptions(acrossRunOpts{}, &initialWorkerRoute{agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	withLoadout, err := initialAssignmentOptions(acrossRunOpts{}, &initialWorkerRoute{agent: "claude", loadout: "full", readOnly: false})
	if err != nil {
		t.Fatal(err)
	}
	withLoadout.loadout = ""
	if base.allowWeb != withLoadout.allowWeb || len(base.allow) != len(withLoadout.allow) || base.readOnly != withLoadout.readOnly {
		t.Fatalf("bypass Loadout changed dispatch options: %+v vs %+v", base, withLoadout)
	}
	// Unsupported privacy / mode: preview reports, execute refuses.
	bad := loadoutPreview(t, f, "badmodes", "name='badmodes'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='strict-priv'\n[[worker]]\nproject='Alpha'\ntask='2'\nloadout='odd'\n")
	if len(bad.LoadoutBlockers) != 2 {
		t.Fatalf("blockers: %v", bad.LoadoutBlockers)
	}
	if se := templateCLIFail(t, "run", "badmodes", "--execute", "--yes", "--json"); !strings.Contains(se, "cannot be honored") {
		t.Fatal(se)
	}
}

func TestSwarmTemplateLoadoutExecuteRefusedInAgentRun(t *testing.T) {
	f := templateCLISetup(t)
	loadoutPreview(t, f, "agentrun", "name='agentrun'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='review-loadout'\n")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if se := templateCLIFail(t, "run", "agentrun", "--execute", "--yes", "--json"); se == "" {
		t.Fatal("must be refused with a message")
	}
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Fatal("provider invoked")
	}
}

func TestSwarmTemplateCaptureCarriesWorkerLoadout(t *testing.T) {
	f := templateCLISetup(t)
	s := templateCLIFromSwarm()
	s.Workers[0].Loadout = "review-loadout"
	templateCLIFromRecord(t, f, s)
	templateCLIOK(t, "template", "save", "cap-lo", "--from", s.ID, "--json")
	tmpl, _, _, err := swarmtemplateOpenForTest("cap-lo")
	if err != nil || tmpl.Workers[0].Loadout != "review-loadout" {
		t.Fatalf("loadout label not carried: %+v %v", tmpl, err)
	}
}

func swarmtemplateOpenForTest(name string) (*swarmtemplate.Template, swarmtemplate.Version, []byte, error) {
	return swarmtemplate.Open().LoadReadOnly(name, 0)
}

// A Loadout on a template worker reaches the real dispatch path: its model is
// what the worker's agent receives, a plan-mode Loadout runs read-only, and
// the swarm member row records the Loadout name.
func TestSwarmTemplateExecuteLoadoutDelivery(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	writeTestLoadouts(t, os.Getenv("COMMANDEM_HOME"),
		loadout.Loadout{ID: "x1", Name: "exec-lo", Agent: "claude", Model: "lo-model", Account: "initial-one", PermissionMode: "bypassPermissions"},
		loadout.Loadout{ID: "x2", Name: "exec-plan", Agent: "claude", Account: "initial-two", PermissionMode: "plan"})
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "agent=\"claude\"\naccount=\"initial-one\"\nmodel=\"model-0\"\neffort=\"low\"", "loadout=\"exec-lo\"", 1)
	text = strings.Replace(text, "agent=\"claude\"\naccount=\"initial-two\"\nmodel=\"model-1\"\neffort=\"high\"", "loadout=\"exec-plan\"", 1)
	if text == string(raw) || strings.Count(text, "loadout=") != 2 {
		t.Fatal("INVALID_FIXTURE_REWRITE")
	}
	if _, err = swarmtemplate.Open().Save("foreground", []byte(text)); err != nil {
		t.Fatal(err)
	}
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	if !strings.Contains(se, "Loadout \"exec-lo\"") || !strings.Contains(se, "tool floor stays") || !strings.Contains(se, "NOT engine-enforced") {
		t.Fatalf("Loadout effects not disclosed at spawn: %q", se)
	}
	var sawModel, sawReadOnly bool
	for _, w := range f.witnesses(t) {
		if strings.Contains(w.Prompt, f.tasks[0]) {
			sawModel = strings.Contains(strings.Join(w.Args, "\n"), "lo-model") && !strings.Contains(w.Prompt, "inspection-only")
		}
		if strings.Contains(w.Prompt, f.tasks[1]) {
			sawReadOnly = strings.Contains(w.Prompt, "inspection-only")
		}
	}
	if !sawModel || !sawReadOnly {
		t.Fatalf("Loadout not delivered: model=%v readOnly=%v", sawModel, sawReadOnly)
	}
	ex := executionEnvelope(t, out)
	s, err := swarm.Open().LoadReadOnly(ex.SwarmID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Workers[0].Loadout != "exec-lo" || s.Workers[1].Loadout != "exec-plan" || s.Workers[2].Loadout != "" {
		t.Fatalf("member rows: %+v", s.Workers)
	}
	sqs, err := squadron.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, sq := range sqs {
		for _, m := range sq.Members {
			if m.Loadout != "" {
				found[m.Loadout] = true
			}
		}
	}
	if !found["exec-lo"] || !found["exec-plan"] {
		t.Fatalf("squadron member rows do not carry the Loadout: %v", found)
	}
}

// F1: a Loadout's read-only never substitutes for the verifier of a
// non-Claude worker. Same refusal with and without the Loadout.
func TestSwarmTemplateLoadoutReadOnlyDoesNotWaiveVerify(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	writeTestLoadouts(t, os.Getenv("COMMANDEM_HOME"),
		loadout.Loadout{ID: "g", Name: "gem-default", Agent: "gemini", PermissionMode: "default"})
	_, _, raw, err := swarmtemplate.Open().LoadReadOnly("foreground", 0)
	if err != nil {
		t.Fatal(err)
	}
	strip := func(text string) string {
		// third worker is gemini; drop its verify line
		i := strings.LastIndex(text, "verify=")
		j := strings.Index(text[i:], "\n")
		return text[:i] + text[i+j+1:]
	}
	control := strip(string(raw))
	if _, err = swarmtemplate.Open().Save("foreground", []byte(control)); err != nil {
		t.Fatal(err)
	}
	// Control: the first two workers keep verify; only gemini lacks it.
	code, out, ctlErr := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code == 0 || !strings.Contains(ctlErr, "--verify is required") {
		t.Fatal("control must be refused for the missing verify", code, out, ctlErr)
	}
	withLoadout := strings.Replace(control, "agent=\"gemini\"", "loadout=\"gem-default\"\nagent=\"gemini\"", 1)
	if withLoadout == control {
		t.Fatal("INVALID_FIXTURE")
	}
	if _, err = swarmtemplate.Open().Save("foreground", []byte(withLoadout)); err != nil {
		t.Fatal(err)
	}
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code == 0 || !strings.Contains(se, "--verify is required") || len(f.witnesses(t)) != 0 {
		t.Fatalf("a Loadout's read-only waived the verifier: code=%d out=%s err=%s", code, out, se)
	}
}

// F3: preview never moves a corrupt app file, even inside an agent run.
func TestSwarmTemplateLoadoutPreviewDoesNotQuarantine(t *testing.T) {
	f := templateCLISetup(t)
	path := filepath.Join(f.support, loadout.FileName)
	templateCLIWrite(t, path, "{corrupt")
	templateCLISave(t, "corrupt", "name='corrupt'\n[targets]\nprojects=['Alpha']\n[task]\ntext='x'\n[routing]\nloadout='review-loadout'\n")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if se := templateCLIFail(t, "run", "corrupt", "--json"); !strings.Contains(se, "unreadable") {
		t.Fatal(se)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("preview moved the app's file", err)
	}
	if _, err := os.Stat(path + ".corrupt"); err == nil {
		t.Fatal("preview quarantined")
	}
}

// F2, F4, F5, F8 in one preview.
func TestSwarmTemplateLoadoutDisclosureAndAvailability(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support,
		loadout.Loadout{ID: "p", Name: "planner", Agent: "claude", PermissionMode: "plan", Integrations: []string{"gh"}},
		loadout.Loadout{ID: "n", Name: "noagent", Model: "opus", Account: "claude-work", PermissionMode: "bypassPermissions"},
		loadout.Loadout{ID: "s", Name: "strict", Agent: "claude", PermissionMode: "bypassPermissions", PrivacyMode: "strict"})
	plan := loadoutPreview(t, f, "disc", "name='disc'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='planner'\n[[worker]]\nproject='Alpha'\ntask='2'\nagent='codex'\nloadout='noagent'\n")
	a, b := plan.Workers[0].LoadoutApplied, plan.Workers[1]
	if !strings.Contains(a.ModeNote, "NOT engine-enforced") || strings.Contains(a.ModeNote, "inspection run") {
		t.Fatalf("overclaiming note: %s", a.ModeNote)
	}
	joined := strings.Join(a.NotApplied, "|")
	if !strings.Contains(joined, "persona") || !strings.Contains(joined, "integrations (1 listed)") {
		t.Fatalf("dropped fields not disclosed: %v", a.NotApplied)
	}
	if b.Routing.Agent != "codex" || b.Routing.Account != "" || b.Routing.Model != "" || b.LoadoutApplied.Skipped == "" {
		t.Fatalf("agent-less Loadout leaked provider fields: %+v / %+v", b.Routing, b.LoadoutApplied)
	}
	if !plan.ExecutionAvailable {
		t.Fatal("no blockers: execution should be available")
	}
	blocked := loadoutPreview(t, f, "blk", "name='blk'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='strict'\n")
	if blocked.ExecutionAvailable || len(blocked.LoadoutBlockers) == 0 {
		t.Fatalf("blockers must make execution unavailable: %+v", blocked)
	}
}

// F6: a worker's own Loadout must not shadow the squadron-wide Loadout's
// mode or privacy, and an unknown squadron-wide Loadout is refused even when
// every worker names its own.
func TestSwarmTemplateWorkerLoadoutKeepsSquadronWideLimits(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support,
		loadout.Loadout{ID: "w", Name: "wide-plan", Agent: "claude", PermissionMode: "plan"},
		loadout.Loadout{ID: "s", Name: "wide-strict", Agent: "claude", PermissionMode: "bypassPermissions", PrivacyMode: "strict"},
		loadout.Loadout{ID: "o", Name: "own-full", Agent: "claude", PermissionMode: "bypassPermissions"})
	plan := loadoutPreview(t, f, "shadow", "name='shadow'\n[routing]\nloadout='wide-plan'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='own-full'\n")
	if !plan.Workers[0].LoadoutApplied.ReadOnly {
		t.Fatalf("worker Loadout shadowed the squadron-wide read-only mode: %+v", plan.Workers[0].LoadoutApplied)
	}
	bad := loadoutPreview(t, f, "shadow2", "name='shadow2'\n[routing]\nloadout='wide-strict'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='own-full'\n")
	if len(bad.LoadoutBlockers) != 1 {
		t.Fatalf("squadron-wide strict privacy was shadowed: %v", bad.LoadoutBlockers)
	}
	templateCLISave(t, "shadow3", "name='shadow3'\n[routing]\nloadout='nope'\n[[worker]]\nproject='Alpha'\ntask='1'\nloadout='own-full'\n")
	if se := templateCLIFail(t, "run", "shadow3", "--json"); !strings.Contains(se, "unknown Loadout") {
		t.Fatal(se)
	}
}
