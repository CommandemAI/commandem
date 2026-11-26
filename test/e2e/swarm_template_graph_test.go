package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// graph, Mermaid export and edge import run through the real binary: a built-in
// graphs and exports, an exported file saves back unchanged, an unsupported
// line and a hands_work cycle are refused with their line number.
func TestSwarmTemplateBinaryGraphAndMermaid(t *testing.T) {
	t.Parallel()
	c, env, _, _ := swarmTemplateE2EFixture(t)
	run := func(args ...string) string {
		t.Helper()
		out, se, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("%v code=%d stdout=%s stderr=%s", args, code, out, se)
		}
		return out
	}
	var env1 struct {
		Graph struct {
			Direction string `json:"direction"`
			Width     int    `json:"width"`
			Nodes     []struct {
				ID     string `json:"id"`
				Leader bool   `json:"leader"`
			} `json:"nodes"`
			Edges []struct {
				From, To, Kind string
				Implied        bool
			} `json:"edges"`
		} `json:"graph"`
	}
	if err := json.Unmarshal([]byte(run("swarm", "template", "graph", "dev-team", "--json")), &env1); err != nil {
		t.Fatal(err)
	}
	g := env1.Graph
	if g.Direction != "LR" || g.Width == 0 || len(g.Nodes) != 5 || !g.Nodes[0].Leader || len(g.Edges) != 4 || !g.Edges[0].Implied || g.Edges[0].Kind != "reports_to" || g.Edges[0].To != "w1" {
		t.Fatalf("dev-team graph wrong: %+v", g)
	}
	mm := run("swarm", "template", "export", "dev-team", "--mermaid")
	if !strings.HasPrefix(mm, "flowchart LR\n") || !strings.Contains(mm, "w2 -.->|reports_to| w1") {
		t.Fatalf("mermaid:\n%s", mm)
	}
	if _, se, code := c.runEnv(env, "swarm", "template", "export", "dev-team"); code == 0 || !strings.Contains(se, "--mermaid") {
		t.Fatalf("export without --mermaid must fail: %s", se)
	}

	src := "name='graph-e2e'\n[[worker]]\nid='lead'\nproject='fixture'\ntask='Lead'\nleader=true\n[[worker]]\nid='a'\nproject='fixture'\ntask='A'\n[[worker]]\nid='b'\nproject='fixture'\ntask='B'\n"
	tpl := filepath.Join(c.home, "graph.toml")
	swarmTemplateE2EWrite(t, tpl, src)
	edges := filepath.Join(c.home, "edges.mmd")
	swarmTemplateE2EWrite(t, edges, "flowchart LR\n  a -->|hands_work: slice 1| b\n  a -.->|reports_to| lead\n  b -.->|reports_to| lead\n")
	run("swarm", "template", "save", "graph-e2e", "--file", tpl, "--edges-mermaid", edges)
	got := run("swarm", "template", "export", "graph-e2e", "--mermaid")
	if !strings.Contains(got, "a -->|hands_work: slice 1| b\n") {
		t.Fatalf("saved edges not exported:\n%s", got)
	}
	// Round trip: the export is itself a valid import.
	back := filepath.Join(c.home, "back.mmd")
	swarmTemplateE2EWrite(t, back, got)
	run("swarm", "template", "save", "graph-e2e", "--file", tpl, "--edges-mermaid", back)
	if again := run("swarm", "template", "export", "graph-e2e", "--mermaid"); again != got {
		t.Fatalf("round trip changed:\n%s\nvs\n%s", again, got)
	}

	bad := filepath.Join(c.home, "bad.mmd")
	swarmTemplateE2EWrite(t, bad, "flowchart LR\n  subgraph x\n")
	if _, se, code := c.runEnv(env, "swarm", "template", "save", "graph-e2e", "--file", tpl, "--edges-mermaid", bad); code == 0 || !strings.Contains(se, "line 2: unsupported Mermaid") {
		t.Fatalf("unsupported line: code=%d %s", code, se)
	}
	swarmTemplateE2EWrite(t, bad, "flowchart LR\n  a -->|hands_work| b\n  b -->|hands_work| a\n")
	if _, se, code := c.runEnv(env, "swarm", "template", "save", "graph-e2e", "--file", tpl, "--edges-mermaid", bad); code == 0 || !strings.Contains(se, "line 3") || !strings.Contains(se, "hands_work cycle") {
		t.Fatalf("cycle: code=%d %s", code, se)
	}
	if _, se, code := c.runEnv(env, "swarm", "template", "save", "graph-e2e", "--from", "x", "--edges-mermaid", bad); code == 0 {
		t.Fatalf("--from with --edges-mermaid must fail: %s", se)
	}
	if b, _ := os.ReadFile(tpl); string(b) != src {
		t.Fatal("source file was modified")
	}
}
