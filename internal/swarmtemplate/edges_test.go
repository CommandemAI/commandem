package swarmtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

const noEdgeSrc = "name='plain'\n[params]\ng={default='x'}\n[caps]\nmax_turns=3\n[[worker]]\nproject='a'\ntask='lead {{g}}'\nleader=true\n[[worker]]\nproject='a'\ntask='build'\nverify='true'\n"

// Pinned from the encoder before ids and edges existed: a template without
// ids or edges must render byte-identically.
const noEdgeGolden = `{"name":"plain","caps":{"max_turns":3,"max_budget_usd":0,"fanout":0},"targets":{},"task":{},"routing":{},"workers":[{"project":"a","task":"lead x","leader":true},{"project":"a","task":"build","verify":"true"}],"params":{"g":"x"}}`

func TestNoEdgeTemplateRendersByteIdentical(t *testing.T) {
	tpl, err := Parse([]byte(noEdgeSrc))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	if string(b) != noEdgeGolden {
		t.Fatalf("plan json drifted:\n%s\nwant\n%s", b, noEdgeGolden)
	}
}

func parseErr(t *testing.T, workers, edges string) error {
	t.Helper()
	_, err := Parse([]byte("name='x'\n" + workers + edges))
	return err
}

const twoWorkers = "[[worker]]\nid='lead'\nproject='a'\ntask='t'\nleader=true\n[[worker]]\nid='b1'\nproject='a'\ntask='t'\n"

func TestEdgeToUnknownIDRefused(t *testing.T) {
	err := parseErr(t, twoWorkers, "[[edge]]\nfrom='b1'\nto='ghost'\nkind='asks'\n")
	if err == nil || !strings.Contains(err.Error(), `edge 1: to "ghost" is not a worker id`) {
		t.Fatalf("err=%v", err)
	}
}

func TestDuplicateIDRefused(t *testing.T) {
	err := parseErr(t, "[[worker]]\nid='a'\nproject='p'\ntask='t'\n[[worker]]\nid='a'\nproject='p'\ntask='t'\n", "")
	if err == nil || !strings.Contains(err.Error(), `worker 2: id "a" duplicates worker 1`) {
		t.Fatalf("err=%v", err)
	}
	// An explicit id may not collide with another worker's default id.
	err = parseErr(t, "[[worker]]\nid='w2'\nproject='p'\ntask='t'\n[[worker]]\nproject='p'\ntask='t'\n", "")
	if err == nil || !strings.Contains(err.Error(), `worker 2: id "w2" duplicates worker 1`) {
		t.Fatalf("default collision err=%v", err)
	}
}

func TestEdgeValidationNamesField(t *testing.T) {
	long := strings.Repeat("x", 81)
	cases := []struct{ edges, want string }{
		{"[[edge]]\nfrom='b1'\nto='b1'\nkind='asks'\n", "edge 1: from and to"},
		{"[[edge]]\nfrom='b1'\nto='lead'\nkind='nope'\n", `edge 1: kind "nope"`},
		{"[[edge]]\nfrom='b1'\nto='lead'\nkind='asks'\nlabel='" + long + "'\n", "edge 1: label exceeds 80"},
		{"[[edge]]\nfrom='zz'\nto='lead'\nkind='asks'\n", `edge 1: from "zz"`},
		{"[[edge]]\nto='lead'\nkind='asks'\n", "edge 1: from is required"},
		{strings.Repeat("[[edge]]\nfrom='b1'\nto='lead'\nkind='asks'\n", 65), "65 edges; at most 64"},
	}
	for _, c := range cases {
		err := parseErr(t, twoWorkers, c.edges)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, err=%v", c.want, err)
		}
	}
	if err := parseErr(t, "[[worker]]\nid='Bad Id'\nproject='p'\ntask='t'\n", ""); err == nil || !strings.Contains(err.Error(), "worker 1: id") {
		t.Errorf("bad id err=%v", err)
	}
	if err := parseErr(t, "[[worker]]\nproject='p'\ntask='t'\nverify_class='maybe'\n", ""); err == nil || !strings.Contains(err.Error(), "worker 1: verify_class") {
		t.Errorf("verify_class err=%v", err)
	}
	if _, err := Parse([]byte("name='x'\n[task]\ntext='t'\n[targets]\nprojects=['a']\n[[edge]]\nfrom='a'\nto='b'\nkind='asks'\n")); err == nil || !strings.Contains(err.Error(), "edge 1") {
		t.Errorf("edges without workers err=%v", err)
	}
}

func TestImplicitLeaderEdges(t *testing.T) {
	tpl, err := Parse([]byte("name='x'\n" + twoWorkers + "[[worker]]\nid='rev'\nproject='a'\ntask='t'\n[[edge]]\nfrom='b1'\nto='rev'\nkind='hands_work'\n[[edge]]\nfrom='rev'\nto='b1'\nkind='reports_to'\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := tpl.EffectiveEdges()
	// declared first; b1 has no reports_to so it gains one; rev declared its own.
	want := []Edge{{"b1", "rev", "hands_work", ""}, {"rev", "b1", "reports_to", ""}, {"b1", "lead", "reports_to", ""}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("edge %d = %+v want %+v", i, got[i], want[i])
		}
	}
	if len(tpl.Edges) != 2 {
		t.Fatalf("implicit edges must not be stored: %+v", tpl.Edges)
	}
}

func TestDefaultIDsAndNoLeader(t *testing.T) {
	tpl, err := Parse([]byte("name='x'\n[[worker]]\nproject='a'\ntask='t'\n[[worker]]\nproject='a'\ntask='t'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ids := strings.Join(tpl.WorkerIDs(), ","); ids != "w1,w2" {
		t.Fatalf("ids=%s", ids)
	}
	if e := tpl.EffectiveEdges(); len(e) != 0 {
		t.Fatalf("no leader, no implicit edges: %+v", e)
	}
	tpl2, err := Parse([]byte("name='x'\n[[worker]]\nproject='a'\ntask='t'\nleader=true\n[[worker]]\nproject='a'\ntask='t'\n[[edge]]\nfrom='w2'\nto='w1'\nkind='asks'\n"))
	if err != nil {
		t.Fatalf("default ids usable in edges: %v", err)
	}
	if n := len(tpl2.EffectiveEdges()); n != 2 {
		t.Fatalf("edges=%d", n)
	}
}

func TestVerifyClassDefaults(t *testing.T) {
	tpl, err := Parse([]byte("name='x'\n[[worker]]\nproject='a'\ntask='t'\nleader=true\n[[worker]]\nproject='a'\ntask='edit'\n[[worker]]\nproject='a'\ntask='You are read-only: do not edit.'\n[[worker]]\nproject='a'\ntask='edit'\nverify_class='invariant'\n[[worker]]\nproject='a'\ntask='You are read-only.'\nverify_class='deliverable'\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"invariant", "deliverable", "invariant", "invariant", "deliverable"}
	for i, w := range want {
		if g := tpl.EffectiveVerifyClass(i); g != w {
			t.Errorf("worker %d class=%s want %s", i+1, g, w)
		}
	}
}

func TestBuiltinsRoundTripWithEdges(t *testing.T) {
	b, err := Builtins()
	if err != nil || len(b) != 7 {
		t.Fatalf("%v %d", err, len(b))
	}
	for _, x := range b {
		tpl := x.Template
		if len(tpl.Edges) != 0 {
			t.Errorf("%s: built-in declares edges", tpl.Name)
		}
		ids := tpl.WorkerIDs()
		eff := tpl.EffectiveEdges()
		if len(eff) != len(ids)-1 {
			t.Errorf("%s: %d implicit edges for %d workers", tpl.Name, len(eff), len(ids))
		}
		for _, e := range eff {
			if e.Kind != EdgeReportsTo || e.To != ids[0] || e.From == ids[0] {
				t.Errorf("%s: unexpected edge %+v", tpl.Name, e)
			}
		}
		// Raw bytes parse, and the encoded plan carries no new keys.
		if _, err := Parse(x.Raw); err != nil {
			t.Errorf("%s: %v", tpl.Name, err)
		}
		for i, w := range tpl.Workers {
			want := "deliverable"
			if w.Leader || strings.Contains(w.Task, "You are read-only") {
				want = "invariant"
			}
			if g := tpl.EffectiveVerifyClass(i); g != want {
				t.Errorf("%s worker %d class=%s want %s", tpl.Name, i+1, g, want)
			}
		}
		params := map[string]string{}
		for k, p := range tpl.Params {
			if p.Required {
				params[k] = "v"
			}
		}
		plan, err := Render(tpl, params)
		if err != nil {
			t.Errorf("%s render: %v", tpl.Name, err)
			continue
		}
		j, _ := json.Marshal(plan)
		if strings.Contains(string(j), `"edges"`) || strings.Contains(string(j), `"id"`) || strings.Contains(string(j), "verify_class") {
			t.Errorf("%s: plan json gained fields: %s", tpl.Name, j)
		}
	}
}

func TestHandsWorkCycleRefusedAndNamed(t *testing.T) {
	ws := "[[worker]]\nid='lead'\nproject='a'\ntask='t'\nleader=true\n[[worker]]\nid='a1'\nproject='a'\ntask='t'\n[[worker]]\nid='b1'\nproject='a'\ntask='t'\n[[worker]]\nid='c1'\nproject='a'\ntask='t'\n"
	e := func(f, to, k string) string { return "[[edge]]\nfrom='" + f + "'\nto='" + to + "'\nkind='" + k + "'\n" }
	err := parseErr(t, ws, e("a1", "b1", "hands_work")+e("b1", "c1", "hands_work")+e("c1", "a1", "hands_work"))
	if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "a1 -> b1 -> c1 -> a1") {
		t.Fatalf("err=%v", err)
	}
	// reports_to, reviews and asks may loop back without being a dependency cycle.
	if err := parseErr(t, ws, e("a1", "b1", "hands_work")+e("b1", "a1", "reviews")+e("b1", "a1", "asks")+e("a1", "lead", "reports_to")+e("lead", "a1", "reports_to")); err != nil {
		t.Fatalf("non-dependency loop refused: %v", err)
	}
	// A chain is fine.
	if err := parseErr(t, ws, e("a1", "b1", "hands_work")+e("b1", "c1", "hands_work")+e("a1", "c1", "hands_work")); err != nil {
		t.Fatalf("dag refused: %v", err)
	}
}
