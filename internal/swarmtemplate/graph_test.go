package swarmtemplate

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const graphSrc = "name='g'\n[[worker]]\nid='lead'\nproject='a'\ntask='t'\nleader=true\n" +
	"[[worker]]\nid='plan'\nproject='a'\ntask='t'\n[[worker]]\nid='build'\nproject='a'\ntask='t'\n[[worker]]\nid='rev'\nproject='a'\ntask='t'\n" +
	"[[edge]]\nfrom='plan'\nto='build'\nkind='hands_work'\nlabel='plan for \"A\" | #1'\n" +
	"[[edge]]\nfrom='build'\nto='rev'\nkind='reviews'\n"

func mustParse(t *testing.T, src string) *Template {
	t.Helper()
	tpl, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}

// Layering golden: longest path over hands_work and reviews, rows in worker
// order, implied leader edges last and marked.
func TestGraphLayeringGolden(t *testing.T) {
	g := mustParse(t, graphSrc).Graph()
	type pos struct{ L, O int }
	got := map[string]pos{}
	for _, n := range g.Nodes {
		got[n.ID] = pos{n.Layer, n.Order}
	}
	want := map[string]pos{"lead": {0, 0}, "plan": {0, 1}, "build": {1, 0}, "rev": {2, 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("layout %v want %v", got, want)
	}
	// declared 2 + implied for plan? plan, build, rev each report to lead.
	if len(g.Edges) != 5 || g.Edges[0].Implied || !g.Edges[2].Implied || g.Edges[2].Kind != EdgeReportsTo || g.Edges[2].To != "lead" {
		t.Fatalf("edges %+v", g.Edges)
	}
	b := g.Nodes[3]
	if b.X != GraphMargin+2*(GraphNodeW+GraphColGap) || b.Y != GraphMargin || g.Width != 2*GraphMargin+3*GraphNodeW+2*GraphColGap || g.Height != 2*GraphMargin+2*GraphNodeH+GraphRowGap {
		t.Fatalf("coords %+v w=%d h=%d", b, g.Width, g.Height)
	}
}

func TestGraphLayoutDeterministic(t *testing.T) {
	var first []byte
	for i := 0; i < 20; i++ {
		b, _ := json.Marshal(mustParse(t, graphSrc).Graph())
		if first == nil {
			first = b
		} else if string(b) != string(first) {
			t.Fatalf("run %d differs:\n%s\n%s", i, b, first)
		}
	}
}

// A reviews edge that would loop back is skipped for layering, not drawn
// wrong, and still appears as an edge.
func TestGraphReviewLoopDoesNotMoveNodes(t *testing.T) {
	src := "name='g'\n[[worker]]\nid='a'\nproject='p'\ntask='t'\n[[worker]]\nid='b'\nproject='p'\ntask='t'\n[[edge]]\nfrom='a'\nto='b'\nkind='reviews'\n[[edge]]\nfrom='b'\nto='a'\nkind='reviews'\n"
	g := mustParse(t, src).Graph()
	if g.Nodes[0].Layer != 0 || g.Nodes[1].Layer != 1 || len(g.Edges) != 2 {
		t.Fatalf("%+v", g)
	}
}

func TestMermaidRoundTripAllBuiltins(t *testing.T) {
	all, err := Builtins()
	if err != nil || len(all) != 7 {
		t.Fatal(err, len(all))
	}
	for _, b := range all {
		tpl := b.Template
		g := tpl.Graph()
		m, err := g.Mermaid()
		if err != nil {
			t.Fatalf("%s: %v", tpl.Name, err)
		}
		if !strings.HasPrefix(m, "flowchart LR\n") || !strings.Contains(m, "-.->|reports_to|") {
			t.Fatalf("%s: %s", tpl.Name, m)
		}
		edges, err := ImportMermaid(tpl, m)
		if err != nil {
			t.Fatalf("%s: %v\n%s", tpl.Name, err, m)
		}
		if !reflect.DeepEqual(append([]Edge(nil), edges...), append([]Edge(nil), tpl.Edges...)) && !(len(edges) == 0 && len(tpl.Edges) == 0) {
			t.Fatalf("%s: declared edges changed: %v vs %v", tpl.Name, edges, tpl.Edges)
		}
		raw, err := ReplaceEdges(b.Raw, edges)
		if err != nil {
			t.Fatalf("%s: %v", tpl.Name, err)
		}
		back := mustParse(t, string(raw))
		if !reflect.DeepEqual(back.EffectiveEdges(), tpl.EffectiveEdges()) {
			t.Fatalf("%s: effective edges changed", tpl.Name)
		}
		g2, _ := json.Marshal(back.Graph())
		g1, _ := json.Marshal(g)
		if string(g1) != string(g2) {
			t.Fatalf("%s: graph changed through save", tpl.Name)
		}
	}
}

func TestMermaidRoundTripDeclaredEdgesAndEscapes(t *testing.T) {
	tpl := mustParse(t, graphSrc)
	m, err := tpl.Graph().Mermaid()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m, "plan -->|hands_work: plan for #quot;A#quot; #124; #35;1| build") || !strings.Contains(m, "build -->|reviews| rev") {
		t.Fatal(m)
	}
	edges, err := ImportMermaid(tpl, m)
	if err != nil || !reflect.DeepEqual(edges, tpl.Edges) {
		t.Fatalf("%v %v", err, edges)
	}
	raw, err := ReplaceEdges([]byte(graphSrc), edges)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mustParse(t, string(raw)).Edges, tpl.Edges) {
		t.Fatalf("%s", raw)
	}
}

func TestMermaidImportRefusesNamingTheLine(t *testing.T) {
	tpl := mustParse(t, graphSrc)
	head := "flowchart LR\n"
	cases := []struct{ src, want string }{
		{"graph TD\n", `line 1: unsupported Mermaid "graph TD"`},
		{head + "\n  subgraph x\n", "line 3: unsupported Mermaid"},
		{head + "  plan ==> build\n", "line 2: unsupported Mermaid"},
		{head + "  plan -->|asks| ghost\n", `line 2: "ghost" is not a worker id`},
		{head + "  plan -->|nope| build\n", `line 2: kind "nope"`},
		{head + "  plan -->|asks| plan\n", "line 2: an edge cannot point"},
		{head + "%% c\n  plan -->|asks: " + strings.Repeat("x", 81) + "| build\n", "line 3: label exceeds 80"},
		{head + "  ghost[\"x\"]\n", `line 2: node "ghost"`},
		{head + "  plan -.->|asks| build\n", "line 2: a dotted edge"},
		{head + "  plan -.->|reports_to| build\n", "line 2: dotted edge plan -> build is not an implied"},
		{head + "  plan -->|asks| build\n", "implied reports_to edge to the leader is missing"},
	}
	for _, c := range cases {
		_, err := ImportMermaid(tpl, c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("src %q: want %q, err=%v", c.src, c.want, err)
		}
	}
}

func TestMermaidImportRefusesHandsWorkCycle(t *testing.T) {
	tpl := mustParse(t, "name='x'\n"+twoWorkers)
	src := "flowchart LR\n  lead[\"lead\"]\n  b1[\"b1\"]\n  lead -->|hands_work| b1\n  b1 -->|hands_work| lead\n  b1 -.->|reports_to| lead\n"
	_, err := ImportMermaid(tpl, src)
	if err == nil || !strings.Contains(err.Error(), "line 5: edges: hands_work cycle") {
		t.Fatalf("err=%v", err)
	}
}

func TestReplaceEdgesKeepsEverythingElse(t *testing.T) {
	src := "# keep me\n" + graphSrc + "\n[caps]\nmax_turns=3\n"
	// caps after edges: the old edge tables must go and the caps must stay.
	raw, err := ReplaceEdges([]byte(src), []Edge{{From: "plan", To: "rev", Kind: EdgeAsks}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.HasPrefix(s, "# keep me\n") || strings.Contains(s, "hands_work") || !strings.Contains(s, "max_turns=3") || !strings.Contains(s, `kind = "asks"`) {
		t.Fatal(s)
	}
	if _, err := ReplaceEdges([]byte(src), []Edge{{From: "ghost", To: "rev", Kind: EdgeAsks}}); err == nil {
		t.Fatal("unknown id accepted")
	}
}
