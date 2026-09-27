package sessiongraph

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseSessionRecordsHistoricalModelAndRuntime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude.jsonl")
	body := `{"type":"user","uuid":"u1","timestamp":"2026-09-26T01:00:00Z","message":{"role":"user","content":"make Matrix useful"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-09-26T01:00:01Z","message":{"role":"assistant","model":"claude-opus-4-8","content":"ok"}}
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sd, err := ParseSession(path, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if sd.Model != "claude-opus-4-8" || sd.Runtime != "claude-code" {
		t.Fatalf("identity = %q/%q", sd.Runtime, sd.Model)
	}
}

func TestNormalizeAndAttachRoadmapRefs(t *testing.T) {
	for _, tc := range []struct {
		ref  string
		want bool
	}{
		{"P#12", true}, {"Other#12", false}, {"P#0", false}, {"P#01", false}, {"P#x", false}, {"#12", false},
	} {
		_, got := NormalizeMissionRef("P", tc.ref)
		if got != tc.want {
			t.Errorf("NormalizeMissionRef(P, %q) ok=%v want %v", tc.ref, got, tc.want)
		}
	}

	g := Graph{Nodes: []Node{
		{ID: "s1", Project: "P", Source: "codex"},
		{ID: "s2", Project: "P", Source: "claude"},
	}}
	AttachRoadmapRefs(&g, []Anchor{
		{Project: "P", Session: "s1", Source: "codex", MissionRef: "P#12"},
		{Project: "P", Session: "s1", Source: "codex", MissionRef: "P#12"},  // append-only duplicate
		{Project: "P", Session: "s1", Source: "claude", MissionRef: "P#13"}, // wrong provider
		{Project: "P", Session: "missing", MissionRef: "P#14"},              // no phantom node
	})
	if len(g.Nodes[0].MissionRefs) != 1 || g.Nodes[0].MissionRefs[0] != "P#12" {
		t.Fatalf("s1 roadmap refs = %v, want [P#12]", g.Nodes[0].MissionRefs)
	}
	if len(g.Nodes[1].MissionRefs) != 0 || len(g.Nodes) != 2 {
		t.Fatalf("anchors crossed source or created a node: %+v", g.Nodes)
	}
}

func TestRoadmapAnchorRoundTrip(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := RecordAnchor(Anchor{Project: "P", Session: "s1", Source: "codex", MissionRef: "P#7"}); err != nil {
		t.Fatal(err)
	}
	if err := RecordAnchor(Anchor{Project: "P", Session: "", MissionRef: "P#8"}); err == nil {
		t.Fatal("empty session should be rejected")
	}
	got, err := LoadAnchors()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].MissionRef != "P#7" || got[0].Session != "s1" || got[0].CreatedAt.IsZero() {
		t.Fatalf("anchors = %+v", got)
	}
}

func TestRoadmapAnchorsRefuseAmbiguousProfiles(t *testing.T) {
	g := Graph{Nodes: []Node{
		{ID: "matrix-a", SessionID: "same", Project: "P", Source: "codex", Account: "personal"},
		{ID: "matrix-b", SessionID: "same", Project: "P", Source: "codex", Account: "work"},
	}}
	AttachRoadmapRefs(&g, []Anchor{
		{Project: "P", Session: "same", Source: "codex", MissionRef: "P#1"},
		{Project: "P", Session: "same", Source: "codex", Account: "work", MissionRef: "P#2"},
	})
	if len(g.Nodes[0].MissionRefs) != 0 || fmt.Sprint(g.Nodes[1].MissionRefs) != "[P#2]" {
		t.Fatalf("ambiguous/profile-aware anchors crossed accounts: %+v", g.Nodes)
	}
}

func TestLegacyPhaseAnchorReadsButCanonicalWriteUsesMissionRef(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(anchorPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := `{"project":"P","session":"s1","source":"codex","phase_ref":"P#7"}` + "\n"
	if err := os.WriteFile(anchorPath(), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	anchors, err := LoadAnchors()
	if err != nil {
		t.Fatal(err)
	}
	if len(anchors) != 1 || anchors[0].MissionRef != "P#7" || anchors[0].LegacyMissionRef != "" {
		t.Fatalf("legacy anchor = %+v, want canonical MissionRef P#7", anchors)
	}
	if err := RecordAnchor(anchors[0]); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(anchorPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"mission_ref":"P#7"`) ||
		strings.Contains(lines[1], `"phase_ref"`) {
		t.Fatalf("canonical anchor write = %q", lines)
	}
}

// TestGenerateExcludesBoilerplate guards the de-hairballing fix: sessions whose
// summaries recur verbatim (an injected/pasted template, here shared across
// DIFFERENT projects) carry no topic signal and must NOT form similarity edges,
// while two genuinely-related non-template sessions still do. Regression for the
// real-data pathology where one boilerplate first-prompt spanned ~40 sessions
// and produced 600+ max-weight cross-project edges (a graph-wide clique).
func TestGenerateExcludesBoilerplate(t *testing.T) {
	now := time.Now()
	mk := func(id, proj, summ string, u ...string) SessionData {
		ts := make([]time.Time, len(u))
		for i := range ts {
			ts[i] = now
		}
		return SessionData{ID: id, Project: proj, Title: summ, Summary: summ, UUIDs: u, Times: ts}
	}
	// Five sessions across five projects sharing ONE templated prompt.
	const tmpl = "we moved the project can you import data and check the stat output"
	data := []SessionData{
		mk("t1", "A", tmpl, "a1"),
		mk("t2", "B", tmpl, "b1"),
		mk("t3", "C", tmpl, "c1"),
		mk("t4", "D", tmpl, "d1"),
		mk("t5", "E", tmpl, "e1"),
		// Two genuinely-related, non-template sessions in one project.
		mk("r1", "F", "refactor the websocket reconnect backoff handler", "f1"),
		mk("r2", "F", "websocket reconnect backoff jitter handler bug", "f2"),
	}
	g := Generate("", data, nil, nil)
	tmplIDs := map[string]bool{"t1": true, "t2": true, "t3": true, "t4": true, "t5": true}
	realPair := 0
	for _, e := range g.Edges {
		if e.Kind != "similar" {
			continue
		}
		if tmplIDs[e.Parent] || tmplIDs[e.Child] {
			t.Errorf("boilerplate session formed a similar edge: %+v", e)
		}
		if (e.Parent == "r1" && e.Child == "r2") || (e.Parent == "r2" && e.Child == "r1") {
			realPair++
			if e.Weight >= 0.999 {
				t.Errorf("real related pair scored saturated (%.2f); expected a partial score", e.Weight)
			}
		}
	}
	if realPair != 1 {
		t.Errorf("genuine related pair r1~r2 = %d similar edges, want 1", realPair)
	}
}

// TestGenerateInfersBranchAndSimilar is the "process existing sessions ->
// edges" core: a shared UUID prefix becomes a branch edge (parent = earlier
// divergence), and related summaries become a similar edge -- with NO recorded
// lineage and NO embed model (keyword-overlap fallback).
func TestGenerateInfersBranchAndSimilar(t *testing.T) {
	now := time.Now()
	a := SessionData{ID: "aaa", Title: "fix the retry race",
		Summary: "fix the retry race missing mutex stdin queue",
		UUIDs:   []string{"u1", "u2", "u3a"},
		Times:   []time.Time{now, now.Add(time.Minute), now.Add(2 * time.Minute)}}
	b := SessionData{ID: "bbb", Title: "fix the retry race edited",
		Summary: "fix the retry race missing mutex stdin queue edited again",
		UUIDs:   []string{"u1", "u2", "u3b"},
		Times:   []time.Time{now, now.Add(time.Minute), now.Add(5 * time.Minute)}}
	c := SessionData{ID: "ccc", Title: "design the parser",
		Summary: "design the recursive descent parser grammar tokens",
		UUIDs:   []string{"x1", "x2"}, Times: []time.Time{now, now}}

	g := Generate("P", []SessionData{a, b, c}, nil, nil) // nil embed -> keyword overlap
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(g.Nodes))
	}
	branch, similar := 0, 0
	for _, e := range g.Edges {
		switch e.Kind {
		case "branch":
			branch++
			if e.Parent != "aaa" || e.Child != "bbb" || e.BranchPoint != 2 {
				t.Errorf("branch edge = %+v, want aaa->bbb @2 (a diverged earlier)", e)
			}
		case "similar":
			similar++
		}
	}
	if branch != 1 {
		t.Errorf("branch edges = %d, want 1 (the a/b rewind)", branch)
	}
	if similar < 1 {
		t.Errorf("similar edges = %d, want >=1 (a~b share a topic)", similar)
	}
}

func TestGeneratePreservesCrossProviderHandoff(t *testing.T) {
	data := []SessionData{
		{ID: "claude-parent", Project: "P", Source: "claude", Title: "plan"},
		{ID: "codex-child", Project: "P", Source: "codex", Title: "implement"},
	}
	recorded := []Branch{{
		Project: "P", Parent: "claude-parent", Child: "codex-child", Kind: "handoff",
		ParentSource: "claude", ChildSource: "codex",
	}}
	for _, project := range []string{"P", ""} {
		g := Generate(project, data, recorded, nil)
		if len(g.Edges) != 1 || g.Edges[0].Kind != "handoff" {
			t.Fatalf("Generate(%q) edges = %+v, want one handoff", project, g.Edges)
		}
		wantParent, wantChild := "claude-parent", "codex-child"
		if project == "" {
			wantParent = MatrixNodeID("claude", "", "claude-parent")
			wantChild = MatrixNodeID("codex", "", "codex-child")
		}
		if g.Edges[0].Parent != wantParent || g.Edges[0].Child != wantChild {
			t.Fatalf("Generate(%q) handoff endpoints = %+v", project, g.Edges[0])
		}
	}
}

func TestBuildGraphTreeAndRoots(t *testing.T) {
	branches := []Branch{
		{Project: "P", Parent: "root", Child: "a", BranchPoint: 3},
		{Project: "P", Parent: "a", Child: "b", BranchPoint: 7},
		{Project: "P", Parent: "root", Child: "c", BranchPoint: 5},
		{Project: "Other", Parent: "x", Child: "y", BranchPoint: 1}, // other project: excluded
	}
	g := BuildGraph("P", branches, nil)

	if len(g.Nodes) != 4 { // root, a, b, c
		t.Fatalf("nodes = %d, want 4: %+v", len(g.Nodes), g.Nodes)
	}
	if len(g.Edges) != 3 {
		t.Fatalf("edges = %d, want 3", len(g.Edges))
	}
	roots := 0
	for _, n := range g.Nodes {
		if n.Root {
			roots++
			if n.ID != "root" {
				t.Errorf("unexpected root %q", n.ID)
			}
		}
	}
	if roots != 1 {
		t.Errorf("roots = %d, want 1 (only 'root')", roots)
	}
	txt := Text(g)
	if !strings.Contains(txt, "root") || !strings.Contains(txt, "└─") {
		t.Errorf("Text missing tree structure:\n%s", txt)
	}
}

func TestBuildGraphEmpty(t *testing.T) {
	g := BuildGraph("P", nil, nil)
	if len(g.Nodes) != 0 || len(g.Edges) != 0 {
		t.Error("empty branches -> empty graph")
	}
	if Text(g) != "(no sessions)\n" {
		t.Errorf("empty Text = %q", Text(g))
	}
}

func TestBuildGraphCarriesHandoffSources(t *testing.T) {
	g := BuildGraph("P", []Branch{{
		Project: "P", Parent: "a", Child: "b", Kind: "handoff",
		ParentSource: "claude", ChildSource: "codex",
	}}, nil)
	if len(g.Edges) != 1 || g.Edges[0].Kind != "handoff" {
		t.Fatalf("edges = %+v, want handoff", g.Edges)
	}
	sources := map[string]string{}
	for _, n := range g.Nodes {
		sources[n.ID] = n.Source
	}
	if sources["a"] != "claude" || sources["b"] != "codex" {
		t.Fatalf("node sources = %+v", sources)
	}
}

func TestDOTValid(t *testing.T) {
	g := BuildGraph("P", []Branch{{Project: "P", Parent: "root", Child: "a", BranchPoint: 2}}, nil)
	dot := DOT(g)
	if !strings.Contains(dot, "digraph sessions") || !strings.Contains(dot, `"root" -> "a"`) {
		t.Errorf("DOT invalid:\n%s", dot)
	}
}

// TestAnnotateDegreeAndCommunities builds a small hand-made graph and asserts
// the classic-graph insights: correct undirected degrees, the right hub
// (max-degree node), and weakly-connected community ids including a fully
// disconnected node getting its own community.
//
// Shape (undirected for degree/connectivity):
//
//	hub -- a, hub -- b, hub -- c   (hub degree 3; a/b/c degree 1)
//	x -- y                          (a second component; x/y degree 1)
//	lone                            (isolated; degree 0, its own community)
func TestAnnotateDegreeAndCommunities(t *testing.T) {
	g := Graph{
		Nodes: []Node{
			{ID: "hub"}, {ID: "a"}, {ID: "b"}, {ID: "c"},
			{ID: "x"}, {ID: "y"}, {ID: "lone"},
		},
		Edges: []Edge{
			{Parent: "hub", Child: "a", Kind: "branch"},
			{Parent: "hub", Child: "b", Kind: "branch"},
			{Parent: "hub", Child: "c", Kind: "similar", Weight: 0.7},
			{Parent: "x", Child: "y", Kind: "similar", Weight: 0.6},
		},
	}
	Annotate(&g)

	byID := map[string]Node{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}

	wantDeg := map[string]int{"hub": 3, "a": 1, "b": 1, "c": 1, "x": 1, "y": 1, "lone": 0}
	for id, d := range wantDeg {
		if got := byID[id].Degree; got != d {
			t.Errorf("degree[%s] = %d, want %d", id, got, d)
		}
	}

	// Hub: only the max-degree node (hub, degree 3).
	for _, n := range g.Nodes {
		wantHub := n.ID == "hub"
		if n.Hub != wantHub {
			t.Errorf("hub[%s] = %v, want %v", n.ID, n.Hub, wantHub)
		}
	}

	// Communities: {hub,a,b,c} together, {x,y} together, {lone} alone. Three
	// distinct ids; members of a component share one.
	for _, grp := range [][]string{{"hub", "a", "b", "c"}, {"x", "y"}} {
		c0 := byID[grp[0]].Community
		for _, id := range grp[1:] {
			if byID[id].Community != c0 {
				t.Errorf("community[%s]=%d != community[%s]=%d (same component)",
					id, byID[id].Community, grp[0], c0)
			}
		}
	}
	seen := map[int]bool{}
	for _, n := range g.Nodes {
		seen[n.Community] = true
	}
	if len(seen) != 3 {
		t.Errorf("distinct communities = %d, want 3 (hub-group, x-y, lone)", len(seen))
	}
	if byID["lone"].Community == byID["hub"].Community || byID["lone"].Community == byID["x"].Community {
		t.Errorf("disconnected 'lone' shares a community: %d", byID["lone"].Community)
	}
}

// TestAnnotateHubTies verifies that when several nodes share the max degree,
// ALL of them are flagged as hubs (the documented tie behavior).
func TestAnnotateHubTies(t *testing.T) {
	// A simple triangle: every node has degree 2.
	g := Graph{
		Nodes: []Node{{ID: "p"}, {ID: "q"}, {ID: "r"}},
		Edges: []Edge{
			{Parent: "p", Child: "q", Kind: "similar", Weight: 0.5},
			{Parent: "q", Child: "r", Kind: "similar", Weight: 0.5},
			{Parent: "r", Child: "p", Kind: "similar", Weight: 0.5},
		},
	}
	Annotate(&g)
	for _, n := range g.Nodes {
		if n.Degree != 2 {
			t.Errorf("degree[%s] = %d, want 2", n.ID, n.Degree)
		}
		if !n.Hub {
			t.Errorf("hub[%s] = false, want true (all tied at max degree)", n.ID)
		}
	}
}

// TestAnnotateNoEdges confirms an edgeless graph flags no hub (an isolated set
// has no center) and gives every node its own community.
func TestAnnotateNoEdges(t *testing.T) {
	g := Graph{Nodes: []Node{{ID: "one"}, {ID: "two"}}}
	Annotate(&g)
	seen := map[int]bool{}
	for _, n := range g.Nodes {
		if n.Degree != 0 || n.Hub {
			t.Errorf("node %s: degree=%d hub=%v, want 0/false", n.ID, n.Degree, n.Hub)
		}
		seen[n.Community] = true
	}
	if len(seen) != 2 {
		t.Errorf("distinct communities = %d, want 2 (each isolated node its own)", len(seen))
	}
}

func TestTitleOfLabels(t *testing.T) {
	titleOf := func(id string) string {
		if id == "root" {
			return "the original chat"
		}
		return ""
	}
	g := BuildGraph("P", []Branch{{Project: "P", Parent: "root", Child: "a", BranchPoint: 1}}, titleOf)
	if !strings.Contains(Text(g), "the original chat") {
		t.Errorf("title not applied to node label:\n%s", Text(g))
	}
}

func TestMissionRefIDAnchor(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	const ref = "P@m-0123abcd"
	if got, ok := NormalizeMissionRef(" P ", " "+ref+" "); !ok || got != ref {
		t.Fatalf("normalize = %q, %v", got, ok)
	}
	for _, bad := range []string{"Other@m-0123abcd", "P@m-0123ABCD", "P@m-0123abc"} {
		if _, ok := NormalizeMissionRef("P", bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := RecordAnchor(Anchor{Project: "P", Session: "s", MissionRef: ref}); err != nil {
		t.Fatal(err)
	}
	anchors, err := LoadAnchors()
	if err != nil || len(anchors) != 1 || anchors[0].MissionRef != ref {
		t.Fatalf("anchors = %+v, %v", anchors, err)
	}
	g := Graph{Nodes: []Node{{ID: "s", Project: "P"}}}
	AttachRoadmapRefs(&g, anchors)
	if len(g.Nodes[0].MissionRefs) != 1 || g.Nodes[0].MissionRefs[0] != ref {
		t.Fatalf("graph = %+v", g)
	}
}

func TestRecordAnchorUpgradesLegacyRefWhenRoadmapIsKnown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	projectRoot := filepath.Join(home, "project")
	if err := os.MkdirAll(filepath.Join(home, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	registration := fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", projectRoot)
	if err := os.WriteFile(filepath.Join(home, "projects", "p.toml"), []byte(registration), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n\n[[mission]]\nid = \"m-12abcdef\"\ntitle = \"Target\"\nstatus = \"now\"\n", "P", projectRoot)
	if err := os.WriteFile(filepath.Join(projectRoot, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RecordAnchor(Anchor{Project: "P", Session: "s", MissionRef: "P#1"}); err != nil {
		t.Fatal(err)
	}
	anchors, err := LoadAnchors()
	if err != nil || len(anchors) != 1 || anchors[0].MissionRef != "P@m-12abcdef" {
		t.Fatalf("anchors = %+v, err=%v", anchors, err)
	}
}
