package swarmtemplate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Layout constants for the graph a shell draws as one canvas. Go owns every
// coordinate; shells render only.
const (
	GraphNodeW  = 168
	GraphNodeH  = 44
	GraphColGap = 72
	GraphRowGap = 20
	GraphMargin = 16
)

// GraphNode is one worker placed on the grid. Layer is the column (longest
// path over forward edges), Order the row within it (worker order).
type GraphNode struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Role   string `json:"role,omitempty"`
	Leader bool   `json:"leader,omitempty"`
	Layer  int    `json:"layer"`
	Order  int    `json:"order"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
}

// GraphEdge keeps the template edge's exact direction and kind. Implied marks
// a derived leader edge that is not stored in the template.
type GraphEdge struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Kind    string `json:"kind"`
	Label   string `json:"label,omitempty"`
	Implied bool   `json:"implied,omitempty"`
}

// Graph is a template's nodes, effective edges and layout.
type Graph struct {
	Name      string      `json:"name"`
	Direction string      `json:"direction"`
	Width     int         `json:"width"`
	Height    int         `json:"height"`
	Nodes     []GraphNode `json:"nodes"`
	Edges     []GraphEdge `json:"edges"`
}

// Graph computes the diagram for the template: declared edges followed by the
// implied leader edges, with a deterministic layout. Layering is the longest
// path over hands_work and reviews edges (direction from -> to), taken in
// order and skipping any edge that would close a loop; the other kinds do not
// move a node. Rows follow worker order.
func (t *Template) Graph() Graph {
	ids := t.WorkerIDs()
	declared := len(t.Edges)
	eff := t.EffectiveEdges()
	g := Graph{Name: t.Name, Direction: "LR", Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	for i, e := range eff {
		g.Edges = append(g.Edges, GraphEdge{From: e.From, To: e.To, Kind: e.Kind, Label: e.Label, Implied: i >= declared})
	}
	pred := map[string][]string{}
	succ := map[string][]string{}
	reach := func(from, to string) bool {
		seen := map[string]bool{}
		stack := []string{from}
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if n == to {
				return true
			}
			if seen[n] {
				continue
			}
			seen[n] = true
			stack = append(stack, succ[n]...)
		}
		return false
	}
	for _, e := range eff {
		if e.Kind != EdgeHandsWork && e.Kind != EdgeReviews {
			continue
		}
		if reach(e.To, e.From) {
			continue
		}
		succ[e.From] = append(succ[e.From], e.To)
		pred[e.To] = append(pred[e.To], e.From)
	}
	layer := map[string]int{}
	var depth func(id string) int
	depth = func(id string) int {
		if l, ok := layer[id]; ok {
			return l
		}
		l := 0
		for _, p := range pred[id] {
			if d := depth(p) + 1; d > l {
				l = d
			}
		}
		layer[id] = l
		return l
	}
	rows := map[int]int{}
	maxLayer, maxRow := 0, 0
	for i, id := range ids {
		w := t.Workers[i]
		l := depth(id)
		o := rows[l]
		rows[l]++
		label := id
		if w.Role != "" {
			label += " (" + w.Role + ")"
		}
		g.Nodes = append(g.Nodes, GraphNode{
			ID: id, Label: label, Role: w.Role, Leader: w.Leader, Layer: l, Order: o,
			X: GraphMargin + l*(GraphNodeW+GraphColGap), Y: GraphMargin + o*(GraphNodeH+GraphRowGap),
			W: GraphNodeW, H: GraphNodeH,
		})
		if l > maxLayer {
			maxLayer = l
		}
		if o > maxRow {
			maxRow = o
		}
	}
	if len(ids) > 0 {
		g.Width = 2*GraphMargin + (maxLayer+1)*GraphNodeW + maxLayer*GraphColGap
		g.Height = 2*GraphMargin + (maxRow+1)*GraphNodeH + maxRow*GraphRowGap
	}
	return g
}

var mermaidEscRE = regexp.MustCompile(`#(quot|[0-9]+);`)

func mermaidEscape(s string) string {
	r := strings.NewReplacer("#", "#35;", `"`, "#quot;", "|", "#124;", "\n", "#10;", "\r", "#13;")
	return r.Replace(s)
}

func mermaidUnescape(s string) string {
	return mermaidEscRE.ReplaceAllStringFunc(s, func(m string) string {
		body := m[1 : len(m)-1]
		if body == "quot" {
			return `"`
		}
		n, err := strconv.Atoi(body)
		if err != nil || n < 0 || n > 0x10FFFF {
			return m
		}
		return string(rune(n))
	})
}

// mermaidReserved are words Mermaid treats as syntax when used as a node id.
var mermaidReserved = map[string]bool{"end": true, "graph": true, "flowchart": true, "subgraph": true, "style": true, "class": true, "click": true, "default": true}

// Mermaid writes the graph as the documented flowchart LR subset: a node line
// per worker, then one line per edge in graph order. A declared edge is
// `from -->|kind| to` (or `|kind: label|`), an implied leader edge is dotted
// (`-.->`). Direction and kind are exact.
func (g Graph) Mermaid() (string, error) {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	for _, n := range g.Nodes {
		if mermaidReserved[n.ID] {
			return "", fmt.Errorf("worker id %q is a Mermaid keyword; rename the worker to export a diagram", n.ID)
		}
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", n.ID, mermaidEscape(n.Label))
	}
	for _, e := range g.Edges {
		arrow, text := "-->", e.Kind
		if e.Implied {
			arrow = "-.->"
		}
		if e.Label != "" {
			text += ": " + e.Label
		}
		fmt.Fprintf(&b, "  %s %s|%s| %s\n", e.From, arrow, mermaidEscape(text), e.To)
	}
	return b.String(), nil
}

var (
	mermaidNodeRE = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)\["([^"]*)"\]$`)
	mermaidEdgeRE = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*) (-->|-\.->)\|([^|]*)\| ([a-z0-9][a-z0-9-]*)$`)
)

// ImportMermaid reads the exported subset and returns the declared edge list
// for t. Accepted lines: blank, `%%` comments, the header `flowchart LR`, node
// lines `id["text"]` for a known worker (text is ignored), `a -->|kind| b` or
// `a -->|kind: label| b`, and a dotted `a -.->|reports_to| b` that must match
// an edge derived for the leader. Anything else is refused naming its line.
// Node ids are worker ids; roles and layout are not imported.
func ImportMermaid(t *Template, src string) ([]Edge, error) {
	known := map[string]bool{}
	for _, id := range t.WorkerIDs() {
		known[id] = true
	}
	var declared []Edge
	type dotted struct {
		e    Edge
		line int
	}
	var implied []dotted
	header := false
	for i, raw := range strings.Split(src, "\n") {
		n := i + 1
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !header {
			if line != "flowchart LR" {
				return nil, fmt.Errorf("line %d: unsupported Mermaid %q: the first line must be \"flowchart LR\"", n, line)
			}
			header = true
			continue
		}
		if m := mermaidNodeRE.FindStringSubmatch(line); m != nil {
			if !known[m[1]] {
				return nil, fmt.Errorf("line %d: node %q is not a worker id", n, m[1])
			}
			continue
		}
		m := mermaidEdgeRE.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("line %d: unsupported Mermaid %q: only node lines id[\"text\"] and edge lines a -->|kind| b or a -->|kind: label| b are supported", n, line)
		}
		text := mermaidUnescape(m[3])
		kind, label := text, ""
		if k, l, ok := strings.Cut(text, ":"); ok {
			kind, label = k, strings.TrimPrefix(l, " ")
		}
		kind = strings.TrimSpace(kind)
		e := Edge{From: m[1], To: m[4], Kind: kind, Label: label}
		okKind := false
		for _, k := range EdgeKinds {
			okKind = okKind || k == kind
		}
		switch {
		case !okKind:
			return nil, fmt.Errorf("line %d: kind %q is invalid (want %s)", n, kind, strings.Join(EdgeKinds, ", "))
		case !known[e.From]:
			return nil, fmt.Errorf("line %d: %q is not a worker id", n, e.From)
		case !known[e.To]:
			return nil, fmt.Errorf("line %d: %q is not a worker id", n, e.To)
		case e.From == e.To:
			return nil, fmt.Errorf("line %d: an edge cannot point at its own worker %q", n, e.From)
		case len([]rune(label)) > MaxEdgeLabel:
			return nil, fmt.Errorf("line %d: label exceeds %d characters", n, MaxEdgeLabel)
		}
		if m[2] == "-.->" {
			if kind != EdgeReportsTo || label != "" {
				return nil, fmt.Errorf("line %d: a dotted edge is an implied leader edge: kind reports_to, no label", n)
			}
			implied = append(implied, dotted{e, n})
			continue
		}
		declared = append(declared, e)
		if len(declared) > MaxEdges {
			return nil, fmt.Errorf("line %d: more than %d edges", n, MaxEdges)
		}
		if e.Kind == EdgeHandsWork {
			if err := checkDependencyCycle(t.Workers, declared); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
		}
	}
	if !header {
		return nil, fmt.Errorf("line 1: empty Mermaid file: the first line must be \"flowchart LR\"")
	}
	derived := effectiveEdges(t.Workers, declared)[len(declared):]
	want := map[Edge]int{}
	for _, e := range derived {
		want[e]++
	}
	for _, d := range implied {
		if want[d.e] == 0 {
			return nil, fmt.Errorf("line %d: dotted edge %s -> %s is not an implied leader edge for this template", d.line, d.e.From, d.e.To)
		}
		want[d.e]--
	}
	for _, e := range derived {
		if want[e] > 0 {
			return nil, fmt.Errorf("worker %q: the implied reports_to edge to the leader is missing; it is derived and cannot be removed here (declare a reports_to edge to change it)", e.From)
		}
	}
	return declared, nil
}

// ReplaceEdges returns raw template TOML with its [[edge]] tables replaced by
// edges, leaving every other byte in place. The result is parsed and checked:
// workers and every other field must be unchanged, so an unusual layout that
// the line scan cannot rewrite faithfully is refused rather than guessed.
func ReplaceEdges(raw []byte, edges []Edge) ([]byte, error) {
	before, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	var kept []string
	skipping := false
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[[edge]]") {
			skipping = true
			continue
		}
		if skipping && strings.HasPrefix(trim, "[") {
			skipping = false
		}
		if !skipping {
			kept = append(kept, line)
		}
	}
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n") + "\n"
	for _, e := range edges {
		out += "\n[[edge]]\nfrom = " + tomlString(e.From) + "\nto = " + tomlString(e.To) + "\nkind = " + tomlString(e.Kind) + "\n"
		if e.Label != "" {
			out += "label = " + tomlString(e.Label) + "\n"
		}
	}
	after, err := Parse([]byte(out))
	if err != nil {
		return nil, fmt.Errorf("rewrite edges: %w", err)
	}
	if len(after.Edges) != len(edges) {
		return nil, fmt.Errorf("rewrite edges: the template layout is unusual (edges outside [[edge]] tables); edit the file by hand")
	}
	for i := range edges {
		if after.Edges[i] != edges[i] {
			return nil, fmt.Errorf("rewrite edges: edge %d did not round trip", i+1)
		}
	}
	a, b := *before, *after
	a.Edges, b.Edges, a.source, b.source = nil, nil, nil, nil
	if fmt.Sprintf("%#v", a) != fmt.Sprintf("%#v", b) {
		return nil, fmt.Errorf("rewrite edges: the template layout is unusual (the rewrite changed more than edges); edit the file by hand")
	}
	return []byte(out), nil
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
