package swarmtemplate

import (
	"fmt"
	"strconv"
	"strings"
)

// Edge kinds a template may declare between two workers.
const (
	EdgeHandsWork   = "hands_work"
	EdgeReviews     = "reviews"
	EdgeReportsTo   = "reports_to"
	EdgeAsks        = "asks"
	MaxEdges        = 64
	MaxEdgeLabel    = 80
	VerifyDeliver   = "deliverable"
	VerifyInvariant = "invariant"
)

// EdgeKinds lists the valid kinds in a stable order.
var EdgeKinds = []string{EdgeHandsWork, EdgeReviews, EdgeReportsTo, EdgeAsks}

// Edge is one declared relation between two worker ids. Direction is explicit
// (From, To). hands_work means From hands work to To, so To depends on From;
// reports_to means From reports to To; for reviews, From is the reviewed
// worker and To the reviewer; asks means From asks To. Implicit leader edges are derived
// by EffectiveEdges and are never stored.
type Edge struct {
	From  string `toml:"from" json:"from"`
	To    string `toml:"to" json:"to"`
	Kind  string `toml:"kind" json:"kind"`
	Label string `toml:"label,omitempty" json:"label,omitempty"`
}

// WorkerID returns worker i's id: its own, else "w<i+1>".
func (t *Template) WorkerID(i int) string { return workerID(t.Workers, i) }

func workerID(ws []Worker, i int) string {
	if i < 0 || i >= len(ws) {
		return ""
	}
	if ws[i].ID != "" {
		return ws[i].ID
	}
	return "w" + strconv.Itoa(i+1)
}

// WorkerIDs returns every effective worker id in worker order.
func (t *Template) WorkerIDs() []string { return workerIDs(t.Workers) }

func workerIDs(ws []Worker) []string {
	ids := make([]string, len(ws))
	for i := range ws {
		ids[i] = workerID(ws, i)
	}
	return ids
}

// EffectiveEdges returns the declared edges followed by an implicit
// "worker -> leader reports_to" edge for each non-leader worker that declares
// no reports_to edge of its own, so templates written before edges existed
// keep their meaning. Without a leader nothing is derived.
func (t *Template) EffectiveEdges() []Edge { return effectiveEdges(t.Workers, t.Edges) }

// EffectiveEdges is the same derivation for a rendered plan.
func (p *Plan) EffectiveEdges() []Edge { return effectiveEdges(p.Workers, p.Edges) }

func effectiveEdges(ws []Worker, declared []Edge) []Edge {
	out := append([]Edge(nil), declared...)
	leader := -1
	for i, w := range ws {
		if w.Leader {
			leader = i
			break
		}
	}
	if leader < 0 {
		return out
	}
	has := map[string]bool{}
	for _, e := range declared {
		if e.Kind == EdgeReportsTo {
			has[e.From] = true
		}
	}
	lid := workerID(ws, leader)
	for i, w := range ws {
		id := workerID(ws, i)
		if w.Leader || has[id] {
			continue
		}
		out = append(out, Edge{From: id, To: lid, Kind: EdgeReportsTo})
	}
	return out
}

// EffectiveVerifyClass returns worker i's gate class: its own verify_class,
// else invariant for a leader or a worker whose task declares it is
// read-only (what every built-in read-only worker says), else deliverable.
func (t *Template) EffectiveVerifyClass(i int) string { return verifyClass(t.Workers, i) }

// EffectiveVerifyClass is the same for a rendered plan.
func (p *Plan) EffectiveVerifyClass(i int) string { return verifyClass(p.Workers, i) }

func verifyClass(ws []Worker, i int) string {
	if i < 0 || i >= len(ws) {
		return ""
	}
	w := ws[i]
	if w.VerifyClass != "" {
		return w.VerifyClass
	}
	if w.Leader || strings.Contains(strings.ToLower(w.Task), "you are read-only") {
		return VerifyInvariant
	}
	return VerifyDeliver
}

func validateEdges(ws []Worker, edges []Edge) error {
	seen := map[string]int{}
	for i, w := range ws {
		if w.ID != "" && !nameRE.MatchString(w.ID) {
			return fmt.Errorf("worker %d: id %q is invalid: use 1-64 lowercase letters, digits or hyphens, starting with a letter or digit", i+1, w.ID)
		}
		id := workerID(ws, i)
		if j, dup := seen[id]; dup {
			return fmt.Errorf("worker %d: id %q duplicates worker %d", i+1, id, j)
		}
		seen[id] = i + 1
		if c := w.VerifyClass; c != "" && c != VerifyDeliver && c != VerifyInvariant {
			return fmt.Errorf("worker %d: verify_class %q is invalid (want %s or %s)", i+1, c, VerifyDeliver, VerifyInvariant)
		}
	}
	if len(edges) == 0 {
		return nil
	}
	if len(ws) == 0 {
		return fmt.Errorf("edge 1: edges need worker tables")
	}
	if len(edges) > MaxEdges {
		return fmt.Errorf("template has %d edges; at most %d", len(edges), MaxEdges)
	}
	for i, e := range edges {
		n := i + 1
		for _, f := range []struct{ name, id string }{{"from", e.From}, {"to", e.To}} {
			if f.id == "" {
				return fmt.Errorf("edge %d: %s is required", n, f.name)
			}
			if _, ok := seen[f.id]; !ok {
				return fmt.Errorf("edge %d: %s %q is not a worker id", n, f.name, f.id)
			}
		}
		if e.From == e.To {
			return fmt.Errorf("edge %d: from and to are both %q; an edge cannot point at its own worker", n, e.From)
		}
		ok := false
		for _, k := range EdgeKinds {
			ok = ok || e.Kind == k
		}
		if !ok {
			return fmt.Errorf("edge %d: kind %q is invalid (want %s)", n, e.Kind, strings.Join(EdgeKinds, ", "))
		}
		if len([]rune(e.Label)) > MaxEdgeLabel {
			return fmt.Errorf("edge %d: label exceeds %d characters", n, MaxEdgeLabel)
		}
	}
	return checkDependencyCycle(ws, edges)
}

// checkDependencyCycle refuses a loop among hands_work edges. A hands_work
// edge (from -> to) reads "from hands work to to": to depends on from, so a
// later scheduler can start a member once the members it depends on report
// done. The other kinds (reports_to, reviews, asks) are not dependencies and
// may loop. Deterministic: ids are visited in worker order, edges in file order.
func checkDependencyCycle(ws []Worker, edges []Edge) error {
	next := map[string][]string{}
	for _, e := range edges {
		if e.Kind == EdgeHandsWork {
			next[e.From] = append(next[e.From], e.To)
		}
	}
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var path []string
	var visit func(id string) []string
	visit = func(id string) []string {
		state[id] = visiting
		path = append(path, id)
		for _, to := range next[id] {
			switch state[to] {
			case visiting:
				for i, p := range path {
					if p == to {
						return append(append([]string(nil), path[i:]...), to)
					}
				}
			case 0:
				if c := visit(to); c != nil {
					return c
				}
			}
		}
		path = path[:len(path)-1]
		state[id] = done
		return nil
	}
	for _, id := range workerIDs(ws) {
		if state[id] == 0 {
			if c := visit(id); c != nil {
				return fmt.Errorf("edges: hands_work cycle %s; work cannot depend on itself", strings.Join(c, " -> "))
			}
		}
	}
	return nil
}
