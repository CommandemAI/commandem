package swarmtemplate

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/teambrief"
)

func ordersPlan(t *testing.T, raw string) *Plan {
	t.Helper()
	tpl, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOrdersTeamFromEdges(t *testing.T) {
	p := ordersPlan(t, "name='x'\n[[worker]]\nid='lead'\nproject='P'\ntask='lead'\nleader=true\n[[worker]]\nid='a'\nproject='P'\ntask='a'\n[[worker]]\nid='b'\nproject='P'\ntask='b'\n[[edge]]\nfrom='a'\nto='b'\nkind='hands_work'\nlabel='plan'\n")
	b := p.Orders(1, "a", OrdersInput{})
	got := map[string]string{}
	for _, m := range b.Team {
		got[m.ID] = m.Relation
	}
	// a hands work to b (b is fed by a); the implied edge makes lead a's lead.
	if got["b"] != "fed_by" || got["lead"] != "lead" || b.Identity.Lead == nil || b.Identity.Lead.ID != "lead" || b.Comms.To != "lead" {
		t.Fatalf("team/lead from edges: %+v %+v", b.Team, b.Identity.Lead)
	}
	b2 := p.Orders(2, "b", OrdersInput{})
	if len(b2.Team) < 2 || b2.Team[0].Relation == "" {
		t.Fatalf("b team: %+v", b2.Team)
	}
	var feeds bool
	for _, m := range b2.Team {
		feeds = feeds || (m.ID == "a" && m.Relation == "feeds" && m.Ask == "plan")
	}
	if !feeds {
		t.Fatalf("b must see a as feeding it: %+v", b2.Team)
	}
	// The leader sees every member and has no lead of its own.
	bl := p.Orders(0, "lead", OrdersInput{})
	if bl.Identity.Lead != nil || len(bl.Team) != 2 {
		t.Fatalf("leader: %+v", bl)
	}
}

func TestOrdersGatesAndScope(t *testing.T) {
	p := ordersPlan(t, "name='x'\n[[worker]]\nproject='P'\ntask='edit'\n[[worker]]\nproject='P'\ntask='look. You are read-only.'\n")
	g := p.Orders(0, "edit", OrdersInput{Verify: "make test", VerifySource: "caps_verify"}).Gates
	if len(g) != 1 || g[0].Class != "deliverable" || g[0].BaseFail != "unknown" || g[0].Source != "caps_verify" {
		t.Fatalf("deliverable gate: %+v", g)
	}
	g = p.Orders(1, "look", OrdersInput{Verify: "true", VerifySource: "worker_verify"}).Gates
	if len(g) != 1 || g[0].Class != "invariant" || g[0].BaseFail != "not_applicable" {
		t.Fatalf("invariant gate: %+v", g)
	}
	if n := len(p.Orders(0, "edit", OrdersInput{}).Gates); n != 0 {
		t.Fatalf("no verify means no gate, got %d", n)
	}
	if !p.Orders(0, "edit", OrdersInput{ReadOnly: true}).Scope.ReadOnly {
		t.Fatal("read-only comes from the input")
	}
}

func TestOrdersSplitsLongTaskLosslessly(t *testing.T) {
	first := strings.Repeat("a", 500)
	rest := strings.Repeat("b", 900)
	p := ordersPlan(t, "name='x'\n[[worker]]\nproject='P'\ntask='t'\n")
	b := p.Orders(0, first+"\n\n"+rest, OrdersInput{})
	if b.Objective != first || b.Details.Context != rest {
		t.Fatal("long task must split at the first blank line without loss")
	}
	if _, err := teambrief.Render(b, teambrief.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	// One unbroken 700-character task cannot fit the objective: refused by name.
	b = p.Orders(0, strings.Repeat("c", 700), OrdersInput{})
	if _, err := teambrief.Render(b, teambrief.RenderOptions{}); err == nil || !strings.Contains(err.Error(), "objective") {
		t.Fatalf("over-cap objective must be refused by name: %v", err)
	}
}

// Every shipped template must produce renderable Orders for every worker, so
// the default-on launch never silently falls back for a built-in.
func TestOrdersBuiltinsAllRender(t *testing.T) {
	bs, err := Builtins()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		params := map[string]string{}
		for k, pr := range b.Template.Params {
			if pr.Required {
				params[k] = "value-" + k
			}
		}
		p, err := Render(b.Template, params)
		if err != nil {
			t.Fatalf("%s: %v", b.Template.Name, err)
		}
		for i, w := range p.Workers {
			br := p.Orders(i, w.Task, OrdersInput{Verify: w.Verify, VerifySource: "worker_verify"})
			if _, err := teambrief.Render(br, teambrief.RenderOptions{}); err != nil {
				t.Errorf("%s worker %d: %v", b.Template.Name, i+1, err)
			}
		}
	}
}
