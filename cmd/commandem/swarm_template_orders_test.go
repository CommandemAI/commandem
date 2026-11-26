package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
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
