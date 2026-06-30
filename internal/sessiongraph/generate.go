package sessiongraph

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// SessionData is the feature vector extracted from one session transcript: the
// ordered message UUIDs + timestamps (for LINEAGE), and a short summary (for
// SIMILARITY). Bounded -- only the first parseCapMessages are read, so a
// multi-MB transcript can't stall the graph build.
type SessionData struct {
	ID      string
	Title   string
	Summary string
	Source  string // "claude" | "codex" | "gemini" -- which agent produced it
	Project string // owning project (for a combined cross-project graph; "" = use the Generate arg)
	UUIDs   []string
	Times   []time.Time
}

const parseCapMessages = 200

// ParseSession extracts the lineage/similarity features from a session jsonl.
// id is the session id (the filename stem); path is the transcript.
func ParseSession(path, id string) (SessionData, error) {
	f, err := os.Open(path)
	if err != nil {
		return SessionData{}, err
	}
	defer f.Close()
	sd := SessionData{ID: id}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var firstUser string
	for sc.Scan() && len(sd.UUIDs) < parseCapMessages {
		var tl struct {
			Type      string          `json:"type"`
			UUID      string          `json:"uuid"`
			Timestamp string          `json:"timestamp"`
			Title     string          `json:"title"`
			Message   json.RawMessage `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		switch tl.Type {
		case "ai-title":
			if tl.Title != "" {
				sd.Title = tl.Title
			}
		case "user", "assistant":
			if tl.UUID != "" {
				sd.UUIDs = append(sd.UUIDs, tl.UUID)
				t, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
				sd.Times = append(sd.Times, t)
			}
			if firstUser == "" && tl.Type == "user" {
				if mp := MeaningfulPrompt(userText(tl.Message)); mp != "" {
					firstUser = mp // skip injection-only turns; grab the first real prompt
				}
			}
		}
	}
	if sd.Title == "" {
		sd.Title = trunc(firstUser, 60)
	}
	sd.Summary = strings.TrimSpace(sd.Title + " " + trunc(firstUser, 400))
	return sd, nil
}

func userText(raw json.RawMessage) string {
	var env struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(env.Content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(env.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" {
				return b.Text
			}
		}
	}
	return ""
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); n >= 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}

// MeaningfulPrompt strips leading XML-ish context-injection blocks
// (<ide_opened_file>, <session_context>, <local-command-caveat>,
// <system-reminder>, <command-message>, ...) that agents prepend to the first
// user turn, so a session's TITLE is its first real question rather than the
// boilerplate wrapper. Generic: it removes any leading <tag>...</tag> (or a bare
// opening tag) until real text remains. Used by every session parser.
func MeaningfulPrompt(s string) string {
	s = strings.TrimSpace(s)
	for strings.HasPrefix(s, "<") {
		end := strings.IndexByte(s, '>')
		if end < 0 {
			break
		}
		name := strings.TrimSpace(s[1:end])
		if i := strings.IndexAny(name, " \t/\n"); i >= 0 {
			name = name[:i]
		}
		if name == "" {
			break
		}
		if ci := strings.Index(s, "</"+name+">"); ci >= 0 {
			s = strings.TrimSpace(s[ci+len(name)+3:])
		} else {
			s = strings.TrimSpace(s[end+1:]) // no close tag: drop the opener
		}
	}
	return s
}

// Generate builds the session graph by PROCESSING parsed sessions (the GNN-style
// features->edges step), so the graph works for EXISTING sessions, not just ones
// branched after lineage recording began:
//   - branch: two sessions sharing a message-UUID prefix (a rewind/fork) -- the
//     parent is the one whose divergent message is older; BranchPoint = prefix len.
//   - similar: relatedness of the session summaries -- cosine when an embed func
//     is provided, else keyword overlap -- above a threshold.
//
// recorded (authoritative lineage from Record) is merged in and de-duplicated.
func Generate(project string, data []SessionData, recorded []Branch, embed func(string) ([]float32, error)) Graph {
	var g Graph
	for _, sd := range data {
		p := sd.Project // per-session project wins (cross-project graph); else the arg
		if p == "" {
			p = project
		}
		g.Nodes = append(g.Nodes, Node{ID: sd.ID, Project: p, Title: sd.Title, Source: sd.Source})
	}
	hasParent := map[string]bool{}
	seenBranch := map[string]bool{}
	addBranch := func(parent, child string, bp int) {
		if seenBranch[parent+">"+child] || seenBranch[child+">"+parent] {
			return
		}
		seenBranch[parent+">"+child] = true
		hasParent[child] = true
		g.Edges = append(g.Edges, Edge{Parent: parent, Child: child, BranchPoint: bp, Kind: "branch"})
	}

	// 1. Authoritative recorded lineage.
	for _, b := range recorded {
		if b.Project == project {
			addBranch(b.Parent, b.Child, b.BranchPoint)
		}
	}

	// 2. Inferred branch edges (shared UUID prefix), skipping recorded pairs.
	for i := 0; i < len(data); i++ {
		for j := i + 1; j < len(data); j++ {
			a, b := data[i], data[j]
			k := sharedPrefix(a.UUIDs, b.UUIDs)
			// k<2: unrelated. k==len(either): one is a pure continuation, not a
			// branch (no divergence) -- skip; it's the same conversation extended.
			if k < 2 || k == len(a.UUIDs) || k == len(b.UUIDs) {
				continue
			}
			parent, child := a.ID, b.ID
			if k < len(a.Times) && k < len(b.Times) && b.Times[k].Before(a.Times[k]) {
				parent, child = b.ID, a.ID
			}
			addBranch(parent, child, k)
		}
	}

	// 3. Similarity edges (cosine when embed available, else keyword overlap).
	vecs := make([][]float32, len(data))
	useEmbed := embed != nil
	if useEmbed {
		for i := range data {
			v, err := embed(data[i].Summary)
			if err != nil {
				useEmbed = false // a failure disables embeddings for the whole build
				break
			}
			vecs[i] = v
		}
	}
	for i := 0; i < len(data); i++ {
		for j := i + 1; j < len(data); j++ {
			var w float64
			if useEmbed && len(vecs[i]) > 0 && len(vecs[j]) > 0 {
				if w = cosine(vecs[i], vecs[j]); w < 0.55 {
					continue
				}
			} else {
				if w = overlap(data[i].Summary, data[j].Summary); w < 0.18 {
					continue
				}
			}
			g.Edges = append(g.Edges, Edge{Parent: data[i].ID, Child: data[j].ID, Kind: "similar", Weight: round2(w)})
		}
	}

	for i := range g.Nodes {
		g.Nodes[i].Root = !hasParent[g.Nodes[i].ID]
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	return g
}

func sharedPrefix(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// overlap is a Jaccard-ish keyword similarity over two summaries (the no-embed
// fallback): |shared distinct words| / |distinct words in the smaller set|.
func overlap(a, b string) float64 {
	sa, sb := wordSet(a), wordSet(b)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	small, big := sa, sb
	if len(sb) < len(sa) {
		small, big = sb, sa
	}
	shared := 0
	for w := range small {
		if big[w] {
			shared++
		}
	}
	return float64(shared) / float64(len(small))
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(w) >= 3 && !sessionStop[w] {
			out[w] = true
		}
	}
	return out
}

var sessionStop = map[string]bool{
	"the": true, "and": true, "for": true, "you": true, "this": true, "that": true,
	"with": true, "have": true, "how": true, "can": true, "what": true, "are": true,
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
