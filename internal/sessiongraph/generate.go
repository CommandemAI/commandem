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

	// For the keyword fallback, precompute each summary's meaningful-word set
	// ONCE, then derive two corpus-aware corrections that the raw pairwise
	// metric can't make on its own:
	//   - boilerplate exclusion: a summary whose word set recurs verbatim across
	//     many sessions (a templated/injected first prompt like "we moved the
	//     project; can you import data...") carries no topic signal. Identical
	//     sets score 1.0 under ANY overlap metric, so such sessions must be
	//     dropped from similarity outright -- else they form a max-weight clique
	//     spanning every project (the hairball that made this feature useless).
	//   - IDF weighting: a word in most summaries ("parser" in a parser repo)
	//     discriminates less than a rare one, so shared rare words count more.
	sets := make([]map[string]bool, len(data))
	sigCount := map[string]int{}
	df := map[string]int{}
	if !useEmbed {
		for i := range data {
			s := wordSet(data[i].Summary)
			sets[i] = s
			sigCount[signature(s)]++
			for w := range s {
				df[w]++
			}
		}
	}
	idf := func(w string) float64 { return math.Log(float64(len(data)+1) / float64(df[w]+1)) }
	boilerplate := func(i int) bool { return sigCount[signature(sets[i])] >= boilerplateMin }

	for i := 0; i < len(data); i++ {
		for j := i + 1; j < len(data); j++ {
			var w float64
			if useEmbed && len(vecs[i]) > 0 && len(vecs[j]) > 0 {
				if w = cosine(vecs[i], vecs[j]); w < 0.55 {
					continue
				}
			} else {
				if boilerplate(i) || boilerplate(j) {
					continue // recurring template: no discriminating topic signal
				}
				if w = weightedJaccard(sets[i], sets[j], idf); w < 0.18 {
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
	Annotate(&g)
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

// overlap is a true JACCARD keyword similarity over two summaries (the no-embed
// fallback): |shared distinct words| / |union of distinct words|.
//
// It was previously the OVERLAP COEFFICIENT (÷ the smaller set), which
// saturated at 1.0 whenever one short summary's few meaningful words all
// appeared in another -- extremely common here, because summaries are tiny
// (title + first prompt) and share generic coding words. The result was a graph
// whose similar-edge weights had a MEDIAN of 1.00: a max-confidence hairball,
// not a map. Jaccard divides by the UNION, so a subset scores 0.5, not 1.0, and
// only genuinely-overlapping conversations approach 1.0. minMeaningfulWords
// (below) additionally drops summaries too thin to compare, so a one-word title
// can't perfect-match everything.
func overlap(a, b string) float64 {
	sa, sb := wordSet(a), wordSet(b)
	if len(sa) < minMeaningfulWords || len(sb) < minMeaningfulWords {
		return 0
	}
	shared := 0
	for w := range sa {
		if sb[w] {
			shared++
		}
	}
	union := len(sa) + len(sb) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

// minMeaningfulWords is the floor of distinct non-stopword tokens a summary
// needs before it can form a similarity edge. Below it, keyword similarity is
// noise (a 1-2 word title trivially matches many others), so such a session is
// simply left unconnected in the no-embed fallback rather than over-linked.
const minMeaningfulWords = 3

// boilerplateMin is how many sessions must share the SAME meaningful-word set
// before it's treated as a recurring template (an injected/pasted first prompt)
// and excluded from similarity. 3+ verbatim repeats is not a coincidence of
// topic; it's boilerplate.
const boilerplateMin = 3

// signature is a stable key for a word set (sorted, joined), so identical sets
// collide regardless of insertion order -- used to count verbatim repeats.
func signature(s map[string]bool) string {
	if len(s) < minMeaningfulWords {
		return "" // too thin to be a meaningful signature; not counted as boilerplate
	}
	ws := make([]string, 0, len(s))
	for w := range s {
		ws = append(ws, w)
	}
	sort.Strings(ws)
	return strings.Join(ws, " ")
}

// weightedJaccard is IDF-weighted Jaccard over two word sets: shared words
// contribute their idf to the numerator, the union to the denominator, so a
// rare shared word counts for more than a corpus-common one. Falls back to a
// zero score when either set is too thin (minMeaningfulWords).
func weightedJaccard(a, b map[string]bool, idf func(string) float64) float64 {
	if len(a) < minMeaningfulWords || len(b) < minMeaningfulWords {
		return 0
	}
	var num, den float64
	for w := range a {
		den += idf(w)
	}
	for w := range b {
		if a[w] {
			num += idf(w) // shared: already counted in a's loop for den
		} else {
			den += idf(w) // only in b: extend the union
		}
	}
	if den == 0 {
		return 0
	}
	return num / den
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
	// Grammatical filler.
	"the": true, "and": true, "for": true, "you": true, "this": true, "that": true,
	"with": true, "have": true, "how": true, "can": true, "what": true,
	"are": true, "was": true, "were": true, "not": true, "but": true, "our": true,
	"its": true, "they": true, "them": true, "then": true, "than": true, "into": true,
	"from": true, "your": true, "get": true, "got": true, "out": true, "off": true,
	// Generic coding-request verbs/nouns: present in nearly every session summary,
	// so they carry no discriminating signal and otherwise inflate the overlap.
	"add": true, "fix": true, "fixed": true, "update": true, "updated": true,
	"change": true, "changed": true, "make": true, "made": true, "need": true,
	"want": true, "help": true, "use": true, "using": true, "run": true, "running": true,
	"code": true, "file": true, "files": true, "test": true, "tests": true,
	"error": true, "errors": true, "issue": true, "issues": true, "work": true,
	"working": true, "project": true, "check": true, "new": true, "set": true,
	"see": true, "now": true, "just": true, "why": true, "when": true, "should": true,
	"could": true, "would": true, "app": true, "let": true, "line": true, "some": true,
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
