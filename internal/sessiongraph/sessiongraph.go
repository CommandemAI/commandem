// Package sessiongraph records and reconstructs conversation lineage. Rewinds
// and forks create a new session from an earlier Claude turn; provider handoffs
// create a fresh destination session from a bounded, visible context capsule.
// Providers keep no shared cross-session link, so commandem persists those
// parent->child edges locally. That turns a project's conversations into a
// graph (a "Loom"): sessions as nodes, lineage and relatedness as edges.
//
// Append-only + best-effort, the same discipline as internal/memory and the
// history log: a write failure never blocks the branch itself, and a torn
// trailing line is skipped on read.
package sessiongraph

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// Branch is one recorded parent->child lineage edge (a rewind/fork/handoff).
type Branch struct {
	Project      string    `json:"project"`
	Parent       string    `json:"parent"`       // the session branched FROM
	Child        string    `json:"child"`        // the new session created
	BranchPoint  int       `json:"branch_point"` // user-message index the child diverged before
	Kind         string    `json:"kind,omitempty"`
	ParentSource string    `json:"parent_source,omitempty"`
	ChildSource  string    `json:"child_source,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Anchor associates a durable provider session with a roadmap Mission. It is
// recorded only after the annotated turn succeeds, so abandoned drafts and
// failed turns never create phantom graph metadata.
type Anchor struct {
	Project          string    `json:"project"`
	Session          string    `json:"session"`
	Source           string    `json:"source,omitempty"`
	Account          string    `json:"account,omitempty"`
	MissionRef       string    `json:"mission_ref"`
	LegacyMissionRef string    `json:"phase_ref,omitempty"` // deprecated read alias
	CreatedAt        time.Time `json:"created_at"`
}

func path() string { return support.Path("session_lineage.jsonl") }

func anchorPath() string { return support.Path("session_anchors.jsonl") }

// Record appends a branch edge. Best-effort: assigns CreatedAt if unset.
func Record(b Branch) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if b.Kind == "" {
		b.Kind = "rewind"
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return store.AppendLine(path(), data, 0o644)
}

// Load reads every recorded branch (oldest first). A missing file is empty, not
// an error; torn/corrupt lines are skipped.
func Load() ([]Branch, error) {
	f, err := os.Open(path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Branch
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var b Branch
		if json.Unmarshal(line, &b) != nil {
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

// NormalizeMissionRef accepts only this project's durable Project@m-xxxxxxxx or legacy Project#N identity.
// The metadata is local and non-executable, but strict validation keeps stale
// or cross-project references from silently attaching to the wrong graph.
func NormalizeMissionRef(project, ref string) (string, bool) {
	project = strings.TrimSpace(project)
	ref = strings.TrimSpace(ref)
	parsed, ok := roadmap.ParseRef(ref)
	if !ok || project == "" || parsed.Project != project || parsed.String() != ref {
		return "", false
	}
	return parsed.String(), true
}

// canonicalMissionRef upgrades a valid positional alias before it reaches the
// append-only anchor ledger. A missing registry/manifest is deliberately a
// compatibility fallback: callers recording an otherwise valid external or
// fixture project must not lose graph metadata merely because it is untracked.
func canonicalMissionRef(project, ref string) string {
	configs, err := registry.Load()
	if err != nil {
		return ref
	}
	for _, config := range configs {
		if config.Name != project {
			continue
		}
		manifest, err := registry.LoadManifest(config.WorkingDir)
		if err != nil {
			return ref
		}
		if canonical, ok := roadmap.CanonicalizeRef(project, ref, manifest.Missions); ok {
			return canonical.String()
		}
		return ref
	}
	return ref
}

// RecordAnchor appends one successful Mission-to-session association.
func RecordAnchor(a Anchor) error {
	a.Project = strings.TrimSpace(a.Project)
	a.Session = strings.TrimSpace(a.Session)
	a.Source = strings.TrimSpace(a.Source)
	if a.MissionRef == "" {
		a.MissionRef = a.LegacyMissionRef
	}
	a.LegacyMissionRef = ""
	ref, ok := NormalizeMissionRef(a.Project, a.MissionRef)
	if !ok || a.Session == "" {
		return fmt.Errorf("invalid session roadmap anchor")
	}
	a.MissionRef = canonicalMissionRef(a.Project, ref)
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// Use the store lock even though this ledger is uncapped: doctor --missions
	// performs an explicit read-modify-rewrite migration under the same lock.
	return store.AppendLineCapped(anchorPath(), data, 0o644, 0)
}

// LoadAnchors reads the append-only session anchor ledger. Corrupt trailing
// lines are skipped, matching lineage's best-effort history discipline.
func LoadAnchors() ([]Anchor, error) {
	f, err := os.Open(anchorPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Anchor
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var a Anchor
		if json.Unmarshal(sc.Bytes(), &a) == nil {
			if a.MissionRef == "" {
				a.MissionRef = a.LegacyMissionRef
			}
			a.LegacyMissionRef = ""
			out = append(out, a)
		}
	}
	return out, sc.Err()
}

// Node is one session in the branch graph.
type Node struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id,omitempty"` // provider-owned id when ID is Matrix-scoped
	Project   string `json:"project"`
	Title     string `json:"title,omitempty"`
	Source    string `json:"source,omitempty"`  // "claude" | "codex" | "gemini"
	Account   string `json:"account,omitempty"` // provider profile that owns the transcript
	Model     string `json:"model,omitempty"`   // recorded historical model; absent means unknown
	Runtime   string `json:"runtime,omitempty"` // provider runtime that owns the session
	Root      bool   `json:"root"`              // appears only as a parent (no recorded parent of its own)
	// Classic graph-algorithm insights (deterministic, computed by Annotate).
	Degree      int      `json:"degree"`        // undirected multigraph incidence; parallel edges count separately
	Hub         bool     `json:"hub,omitempty"` // true for the highest-degree node(s); ties all true
	Community   int      `json:"community"`     // 0-based weakly-connected component id (first-appearance order)
	MissionRefs []string `json:"roadmap_refs,omitempty"`
}

func (n Node) ProviderSessionID() string {
	if n.SessionID != "" {
		return n.SessionID
	}
	return n.ID
}

// Edge connects two sessions. Kind is "branch" (a rewind/fork: directed
// parent->child, BranchPoint set), "handoff" (fresh provider session seeded by
// an editable capsule), "similar" (semantic/keyword relatedness), or
// "shared-file" (shared recorded file evidence). Weight carries the relationship
// strength (cosine, overlap count) for the non-lineage kinds.
type Edge struct {
	Parent         string  `json:"parent"`
	Child          string  `json:"child"`
	BranchPoint    int     `json:"branch_point,omitempty"`
	Kind           string  `json:"kind,omitempty"`
	Weight         float64 `json:"weight,omitempty"`
	BaselineWeight float64 `json:"baseline_weight,omitempty"`
	ScoreSource    string  `json:"score_source,omitempty"` // deterministic | learned:<version>
}

// EvidenceEdge connects a session to a causal artifact without forcing
// heterogeneous artifact nodes into the visual session map. ID is a stable,
// content-free reference; Label is bounded display metadata, never transcript
// content. Confidence is "observed" or "inferred".
type EvidenceEdge struct {
	Session    string    `json:"session"`
	Kind       string    `json:"kind"` // run | receipt | context | file | mission
	ID         string    `json:"id"`
	Label      string    `json:"label,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
	Confidence string    `json:"confidence"`
}

// MarshalJSON omits ObservedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (e EvidenceEdge) MarshalJSON() ([]byte, error) {
	type wire EvidenceEdge
	return json.Marshal(struct {
		wire
		ObservedAt *time.Time `json:"observed_at,omitempty"`
	}{
		wire:       wire(e),
		ObservedAt: wiretime.Ptr(e.ObservedAt),
	})
}

// ReviewPair is a measured relationship candidate that did not become a
// similarity edge. It is transient training-review evidence only: keeping the
// pre-threshold score (rounded like graph edges) lets an operator label false negatives without
// changing retrieval, degree, communities, or the serialized Matrix.
type ReviewPair struct {
	From       string
	To         string
	Similarity float64
}

// Graph is the branch graph for one project.
type Graph struct {
	Nodes       []Node            `json:"nodes"`
	Edges       []Edge            `json:"edges"`
	Evidence    []EvidenceEdge    `json:"evidence_edges,omitempty"`
	Stats       *BuildStats       `json:"build_stats,omitempty"`
	Scorer      *ScorerProvenance `json:"scorer,omitempty"`
	ReviewPairs []ReviewPair      `json:"-"`
}

type BuildStats struct {
	DurationMS           int64               `json:"duration_ms"` // end-to-end inventory + graph + evidence
	GenerationMS         int64               `json:"generation_ms"`
	GraphUS              int64               `json:"graph_us"` // Generate only; generation_ms also includes embedding cache I/O
	RegistryUS           int64               `json:"registry_us"`
	InventoryUS          int64               `json:"inventory_us"` // provider calls excluding measured feature work
	FeaturesUS           int64               `json:"features_us"`  // cache lookup, parse, and cache I/O
	DedupUS              int64               `json:"dedup_us"`     // identity census; does not alter graph input
	EvidenceUS           int64               `json:"evidence_us"`
	LearningUS           int64               `json:"learning_us"`
	SerializationUS      int64               `json:"serialization_us"` // timed encoding probe before final JSON
	RootsScanned         int                 `json:"roots_scanned"`    // provider root visits, including repeats
	FilesScanned         int                 `json:"files_scanned"`    // transcript candidates, including repeats
	SessionsFound        int                 `json:"sessions_found"`   // graph inputs after the node cap
	UniqueSessions       int                 `json:"unique_sessions"`  // distinct provider/account/session identities
	DuplicateDiscoveries int                 `json:"duplicate_discoveries"`
	Profiles             []ProfileBuildStats `json:"profiles,omitempty"`
	EmbeddingHits        int                 `json:"embedding_cache_hits"`
	EmbeddingMisses      int                 `json:"embedding_cache_misses"`
	// Cache load/admission observations, not graph quality or disk publication.
	EmbeddingCache  *EmbeddingCacheObservation `json:"embedding_cache,omitempty"`
	FeatureHits     int                        `json:"feature_cache_hits"`
	FeatureMisses   int                        `json:"feature_cache_misses"`
	IndexHits       int                        `json:"index_hits"`
	IndexMisses     int                        `json:"index_misses"`
	IndexEntries    int                        `json:"index_entries"`
	IndexDeletes    int                        `json:"index_deletes"`
	IndexTombstones int                        `json:"index_tombstones"`
	IndexState      string                     `json:"index_state"` // fresh | cached | stale
	IndexReason     string                     `json:"index_reason,omitempty"`
	IndexUpdatedAt  time.Time                  `json:"index_updated_at,omitempty"`
	// IndexAgeSeconds and IndexMissingRoots are additive reader evidence: how
	// old the served index is, and which current projects or account roots it
	// has never scanned ("project/<name>", "<provider>/<account>").
	// IndexPublished is true when this run wrote a new inventory even though
	// IndexState is not fresh (some roots failed and served retained entries).
	IndexPublished    bool     `json:"-"`
	IndexAgeSeconds   int64    `json:"index_age_seconds,omitempty"`
	IndexMissingRoots []string `json:"index_missing_roots,omitempty"`
	IndexLoadUS       int64    `json:"index_load_us"`
	IndexSaveUS       int64    `json:"index_save_us"`
	TranscriptParses  int      `json:"transcript_parses"`
}

// InventoryMetrics is collected at the provider reader boundary. FeatureUS
// includes cache lookup/parse and cache load/save; callers subtract it from
// the wall time of that reader to attribute inventory separately.
type InventoryMetrics struct {
	RootsScanned int
	FilesScanned int
	FeatureUS    int64
}

type ProfileBuildStats struct {
	Provider      string `json:"provider"`
	Account       string `json:"account"`
	InventoryUS   int64  `json:"inventory_us"`
	FeaturesUS    int64  `json:"features_us"`
	RootsScanned  int    `json:"roots_scanned"`
	FilesScanned  int    `json:"files_scanned"`
	SessionsFound int    `json:"sessions_found"`
	// RootState is ok | inaccessible | unavailable | scan_failed. A root that
	// is not ok served its previous entries.
	RootState string `json:"root_state,omitempty"`
}

// AttachRoadmapRefs folds the local anchor ledger into existing graph nodes.
// It never creates nodes: a provider session must still exist in the normal
// transcript inventory. Duplicate append-only records collapse deterministically.
func AttachRoadmapRefs(g *Graph, anchors []Anchor) {
	if g == nil {
		return
	}
	for _, a := range anchors {
		match := -1
		for i := range g.Nodes {
			n := &g.Nodes[i]
			if a.Project != n.Project || a.Session != n.ProviderSessionID() ||
				(a.Source != "" && a.Source != n.Source) ||
				(a.Account != "" && a.Account != n.Account) {
				continue
			}
			if match >= 0 {
				match = -1 // legacy account-less identity is ambiguous; attach nowhere
				break
			}
			match = i
		}
		if match < 0 {
			continue
		}
		ref, ok := NormalizeMissionRef(a.Project, a.MissionRef)
		if !ok {
			continue
		}
		n := &g.Nodes[match]
		seen := false
		for _, existing := range n.MissionRefs {
			seen = seen || existing == ref
		}
		if !seen {
			n.MissionRefs = append(n.MissionRefs, ref)
		}
	}
}

// BuildGraph reconstructs the branch graph for `project` from its recorded
// branches. Every session that appears as a parent OR child is a node; a node
// with no incoming branch edge is a root. titleOf (optional, nil-safe) labels
// nodes with their session titles.
func BuildGraph(project string, branches []Branch, titleOf func(id string) string) Graph {
	hasParent := map[string]bool{}
	seen := map[string]bool{}
	var g Graph
	add := func(id, source string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		n := Node{ID: id, Project: project, Source: source}
		if titleOf != nil {
			n.Title = titleOf(id)
		}
		g.Nodes = append(g.Nodes, n)
	}
	for _, b := range branches {
		if b.Project != project {
			continue
		}
		add(b.Parent, b.ParentSource)
		add(b.Child, b.ChildSource)
		hasParent[b.Child] = true
		g.Edges = append(g.Edges, Edge{Parent: b.Parent, Child: b.Child, BranchPoint: b.BranchPoint, Kind: lineageKind(b.Kind)})
	}
	for i := range g.Nodes {
		g.Nodes[i].Root = !hasParent[g.Nodes[i].ID]
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	Annotate(&g)
	return g
}

func lineageKind(kind string) string {
	if kind == "handoff" {
		return "handoff"
	}
	return "branch"
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func label(n Node) string {
	if n.Title != "" {
		return short(n.ID) + " " + n.Title
	}
	return short(n.ID)
}

// Text renders the branch graph as an indented tree from each root, then lists
// the similarity ("related") edges separately (they aren't part of the tree).
func Text(g Graph) string {
	children := map[string][]Edge{}
	var similar []Edge
	for _, e := range g.Edges {
		if e.Kind == "similar" {
			similar = append(similar, e)
		} else {
			children[e.Parent] = append(children[e.Parent], e)
		}
	}
	byID := map[string]Node{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}
	var b strings.Builder
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		n := byID[id]
		b.WriteString(strings.Repeat("  ", depth))
		if depth > 0 {
			b.WriteString("└─ ")
		}
		b.WriteString(label(n))
		b.WriteByte('\n')
		kids := children[id]
		sort.SliceStable(kids, func(i, j int) bool { return kids[i].BranchPoint < kids[j].BranchPoint })
		for _, e := range kids {
			walk(e.Child, depth+1)
		}
	}
	for _, n := range g.Nodes {
		if n.Root {
			walk(n.ID, 0)
		}
	}
	if b.Len() == 0 {
		b.WriteString("(no sessions)\n")
	}
	if len(similar) > 0 {
		sort.SliceStable(similar, func(i, j int) bool { return similar[i].Weight > similar[j].Weight })
		b.WriteString("\nRelated (similar conversations):\n")
		for _, e := range similar {
			b.WriteString("  " + short(e.Parent) + " ~ " + short(e.Child) +
				"  (" + strconv.FormatFloat(e.Weight, 'f', 2, 64) + ")\n")
		}
	}
	return b.String()
}

// DOT renders the branch graph as graphviz (visualize:
// `... --graph --dot | dot -Tpng > sessions.png`).
func DOT(g Graph) string {
	var b strings.Builder
	b.WriteString("digraph sessions {\n  rankdir=LR;\n  node [shape=box, style=rounded, fontsize=10];\n")
	for _, n := range g.Nodes {
		shape := ""
		if n.Root {
			shape = ", style=\"rounded,bold\""
		}
		b.WriteString("  \"" + n.ID + "\" [label=\"" + escapeDOT(label(n)) + "\"" + shape + "];\n")
	}
	for _, e := range g.Edges {
		if e.Kind == "similar" {
			b.WriteString("  \"" + e.Parent + "\" -> \"" + e.Child +
				"\" [dir=none, style=dashed, color=gray, label=\"" + strconv.FormatFloat(e.Weight, 'f', 2, 64) + "\"];\n")
		} else {
			b.WriteString("  \"" + e.Parent + "\" -> \"" + e.Child + "\" [label=\"@" + strconv.Itoa(e.BranchPoint) + "\"];\n")
		}
	}
	b.WriteString("}\n")
	return b.String()
}

func escapeDOT(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	if r := []rune(s); len(r) > 48 {
		s = string(r[:48]) + "…"
	}
	return s
}
