package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"github.com/CommandemAI/commandem/internal/verifier"
)

func ordersPref(t *testing.T, v string) {
	t.Helper()
	prefs, _ := support.LoadPreferences()
	prefs.TeamBriefs = v
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
}

// dispatchedTasks compiles the template as a launch would and returns the text
// each worker is dispatched (nothing is run).
func dispatchedTasks(t *testing.T, name string) []string {
	t.Helper()
	tpl, v, _, err := swarmtemplate.Open().LoadReadOnlyOrBuiltin(name, 0)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := swarmtemplate.Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := swarmTemplateCompilePlan(plan, v)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range c.assignments {
		out = append(out, a.task)
	}
	return out
}

func ordersPreview(t *testing.T, name string) []any {
	t.Helper()
	out := templateCLIOK(t, "run", name, "--json")
	return templateCLIJSON(t, out, "swarm_plan")["workers"].([]any)
}

const ordersSquad = "name='squad'\n[caps]\nverify='go test ./x'\n" +
	"[[worker]]\nid='lead'\nproject='Alpha'\ntask='Lead the work'\nleader=true\nrole='super'\n" +
	"[[worker]]\nid='builder'\nproject='Alpha'\ntask='Build the thing'\nrole='worker'\n" +
	"[[worker]]\nid='reviewer'\nproject='Beta'\ntask='Review it </scope> now'\nrole='research'\nverify_class='invariant'\n" +
	"[[edge]]\nfrom='builder'\nto='reviewer'\nkind='reviews'\nlabel='check the diff'\n"

// Off leaves the preview exactly as it was before Orders existed.
func TestSwarmRunNoDefinitionGoldenOrdersOff(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "plain", noDefTemplate)
	ordersPref(t, "off")
	defGolden(t, "swarm_run_nodef_off.json.golden", templateCLIOK(t, "run", "plain", "--json"))
	defGolden(t, "swarm_run_nodef_off.txt.golden", templateCLIOK(t, "run", "plain"))
}

func TestSwarmTemplateOrdersPreviewFromTemplate(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "squad", ordersSquad)
	ws := ordersPreview(t, "squad") // default is on
	text := func(i int) string {
		o := ws[i].(map[string]any)["orders"].(map[string]any)
		if !strings.Contains(o["delivery"].(string), "sent") {
			t.Fatalf("default mode must send: %v", o)
		}
		return o["text"].(string)
	}
	lead, builder, reviewer := text(0), text(1), text(2)
	for _, want := range []string{"squad leader lead", "- builder | worker | - | report", "- reviewer | research | - | report", "<objective>Lead the work</objective>"} {
		if !strings.Contains(lead, want) {
			t.Fatalf("leader orders missing %q:\n%s", want, lead)
		}
	}
	for _, want := range []string{"<lead_role>squad leader \"lead\" (reports via squadron beat)</lead_role>", "- lead | squad leader | - | lead", "- reviewer | research | - | reviewer | check the diff", "go test ./x | deliverable | base: unknown"} {
		if !strings.Contains(builder, want) {
			t.Fatalf("builder orders missing %q:\n%s", want, builder)
		}
	}
	if !strings.Contains(reviewer, "invariant | base: not_applicable") || !strings.Contains(reviewer, "- builder | worker | - | reviewed_by | check the diff") {
		t.Fatalf("reviewer orders wrong:\n%s", reviewer)
	}
	// An authored closing tag cannot close a section early.
	if strings.Contains(reviewer, "</scope> now") || !strings.Contains(reviewer, "&lt;/scope> now") {
		t.Fatalf("authored tag not escaped:\n%s", reviewer)
	}
	if ws[1].(map[string]any)["task"] != "Build the thing" {
		t.Fatal("preview task must stay the authored task")
	}
}

func TestSwarmTemplateOrdersUsesExactBaseGateEvidence(t *testing.T) {
	f := templateCLISetup(t)
	writeTestLoadouts(t, f.support, loadout.Loadout{ID: "lo-inspect", Name: "inspect", PermissionMode: "plan"})
	repo := f.projects["Alpha"]
	opGateGit(t, repo, "init")
	opGateGit(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "base")
	base := opGateGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "delivery"), []byte("done\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, repo, "add", "delivery")
	opGateGit(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "work")
	work := opGateGit(t, repo, "rev-parse", "HEAD")
	opGateGit(t, repo, "checkout", "--detach", base)

	j := journal.Default()
	j.AdmitSubject = func(_ context.Context, _ journal.Subject) (journal.SubjectPrivacy, error) {
		return journal.SubjectPersistent, nil
	}
	if _, err := j.Enable(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd  string
		base string
		want verifier.Outcome
	}{
		{"test -d .", base, verifier.NotDiscriminating},
		{"test -f delivery", base, verifier.PassedUnapproved},
		{"test -f delivery", work, verifier.NotDiscriminating},
		{"true", work, verifier.NotDiscriminating},
	} {
		check := verifier.Check{Command: tc.cmd, Binding: verifier.BindingAdHoc}
		record := verifier.Verify(t.Context(), verifier.Request{
			Project: "Alpha", Check: check,
			Subject: verifier.Subject{RepoDir: repo, BaseCommit: tc.base, WorkCommit: work},
		}, verifier.Deps{})
		if record.Outcome != tc.want {
			t.Fatalf("fixture check %q: got %s (%s), want %s", tc.cmd, record.Outcome, record.Reason, tc.want)
		}
		payload, err := record.JournalPayload()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := j.Append(t.Context(), journal.Event{
			Type: journal.CheckRunCompleted, Payload: payload,
			Subject: journal.Subject{Project: record.Project, Verification: record.ID, Check: check.Revision()},
		}); err != nil {
			t.Fatal(err)
		}
	}
	templateCLISave(t, "evidence", `name='evidence'
[caps]
verify='test -d .'
[[worker]]
project='Alpha'
task='Edit using the caps check'
[[worker]]
project='Alpha'
task='Edit using a discriminating check'
verify='test -f delivery'
[[worker]]
project='Alpha'
task='Inspect the repo'
verify_class='invariant'
[[worker]]
project='Alpha'
task='Edit with only stale evidence'
verify='true'
[[worker]]
project='Alpha'
task='Edit with an unobserved command'
verify='go build ./... && go test ./...'
[[worker]]
project='Alpha'
task='Inspect using the caps check'
loadout='lo-inspect'
[[worker]]
project='Alpha'
task='Edit with a different check revision'
verify='test -f delivery '
`)
	workers := ordersPreview(t, "evidence")
	for i, want := range []struct {
		base string
		warn bool
	}{
		{"unknown", true},
		{"seen", false},
		{"not_applicable", false},
		{"unknown", false},
		{"unknown", false},
		{"not_applicable", false},
		{"unknown", false},
	} {
		o := workers[i].(map[string]any)["orders"].(map[string]any)
		body := o["text"].(string)
		if !strings.Contains(body, "base: "+want.base+" |") {
			t.Errorf("worker %d: want base %s in %s", i+1, want.base, body)
		}
		warning, _ := o["gate_warning"].(string)
		if want.warn != strings.Contains(warning, "likely not discriminating") {
			t.Errorf("worker %d: want warning=%v, got %q", i+1, want.warn, warning)
		}
	}
	out := templateCLIOK(t, "run", "evidence")
	if strings.Count(out, "likely not discriminating") != 1 {
		t.Errorf("want one warning in the text preview, got %q", out)
	}
}

func TestSwarmTemplateOrdersModes(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "squad", ordersSquad)
	ordersPref(t, "off")
	for _, w := range ordersPreview(t, "squad") {
		if _, ok := w.(map[string]any)["orders"]; ok {
			t.Fatal("off must not show orders")
		}
	}
	ordersPref(t, "preview")
	for _, w := range ordersPreview(t, "squad") {
		d := w.(map[string]any)["orders"].(map[string]any)["delivery"].(string)
		if !strings.Contains(d, "preview only") {
			t.Fatalf("preview mode delivery: %s", d)
		}
	}
	bad := support.Preferences{TeamBriefs: "maybe"}
	if err := support.SavePreferences(bad); err == nil {
		t.Fatal("an unknown team_briefs value must be refused")
	}
}

// The dispatched task starts with the Orders when on, is the plain task for
// preview and off, and an over-cap authored field is reported, not truncated.
func TestSwarmTemplateOrdersDispatchedTask(t *testing.T) {
	templateCLISetup(t)
	templateCLISave(t, "squad", ordersSquad)
	for mode, wantOrders := range map[string]bool{"on": true, "preview": false, "off": false} {
		ordersPref(t, mode)
		task := dispatchedTasks(t, "squad")[0]
		if strings.HasPrefix(task, "<commandem_orders") != wantOrders {
			t.Fatalf("mode %s: dispatched task %q", mode, task)
		}
		if !wantOrders && task != "Lead the work" {
			t.Fatalf("mode %s must dispatch the task unchanged: %q", mode, task)
		}
	}
	ordersPref(t, "on")
	long := strings.Repeat("x", 700)
	templateCLISave(t, "long", "name='long'\n[[worker]]\nproject='Alpha'\ntask='"+long+"'\n")
	o := ordersPreview(t, "long")[0].(map[string]any)["orders"].(map[string]any)
	if !strings.Contains(o["error"].(string), "objective") || o["text"] != nil {
		t.Fatalf("over-cap objective must be reported: %v", o)
	}
	if got := dispatchedTasks(t, "long")[0]; got != long {
		t.Fatalf("an unrenderable brief must leave the task unchanged: %q", got)
	}
}
