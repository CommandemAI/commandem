package sessiongraph

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// MatrixNodeID scopes a provider-owned session id by provider and Profile so
// two accounts can expose the same native id without collapsing graph nodes.
func MatrixNodeID(provider, account, sessionID string) string {
	sum := sha256.Sum256([]byte(provider + "\x00" + account + "\x00" + sessionID))
	return "matrix-" + hex.EncodeToString(sum[:12])
}

// SessionData is the feature vector extracted from one session transcript: the
// ordered message UUIDs + timestamps (for LINEAGE), and a short summary (for
// SIMILARITY). ParseSession stops after parseCapMessages UUID-bearing
// user/assistant records. This is not a bound on total lines, bytes or time;
// title, invalid-JSON and no-UUID records do not consume that record budget.
type SessionData struct {
	ID       string
	Title    string
	Summary  string
	Source   string // "claude" | "codex" | "gemini" -- which agent produced it
	Account  string // named provider profile that owns the transcript
	Project  string // owning project (for a combined cross-project graph; "" = use the Generate arg)
	Model    string // provider-recorded historical model; empty means unknown
	Runtime  string // transcript runtime family (claude-code | codex-cli | gemini-cli)
	CacheHit bool   `json:"-"` // transient build telemetry; never part of graph identity
	UUIDs    []string
	Times    []time.Time
}

const parseCapMessages = 200

// ClaudeFeatureParserRevision identifies the complete-prefix scan admission
// used by both Matrix source inventory and the disposable feature cache.
// It does not change the transcript shape or historical graph projections.
const ClaudeFeatureParserRevision = "claude-v3-complete-prefix"

// ErrIncompleteSessionScan refuses a prefix whose scanner stopped on an error
// before the existing UUID budget. It is categorical: transcript paths, content
// and underlying read errors are not included, and partial features are not
// returned as successful input.
var ErrIncompleteSessionScan = errors.New("sessiongraph: transcript feature scan incomplete")

// ParseSession extracts the lineage/similarity features from a session jsonl.
// id is the session id (the filename stem); path is the transcript. The scan
// accepts EOF or the existing UUID-count prefix, not a complete-transcript claim.
// Scanner tokens are limited to 8 MiB, while buffered reads can read ahead.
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
	// Check the record budget before the next Scan: an oversized token after
	// the accepted prefix must not make that healthy prefix a parse failure.
	for len(sd.UUIDs) < parseCapMessages && sc.Scan() {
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
			if sd.Runtime == "" {
				sd.Runtime = "claude-code"
			}
			if tl.Type == "assistant" {
				var env struct {
					Model string `json:"model"`
				}
				if json.Unmarshal(tl.Message, &env) == nil && env.Model != "" {
					sd.Model = env.Model
				}
			}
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
	if sc.Err() != nil {
		return SessionData{}, ErrIncompleteSessionScan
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

// Generate builds the deterministic session graph by processing parsed session
// features into edges, so the graph works for EXISTING sessions, not just ones
// branched after lineage recording began:
//   - branch: two sessions sharing a message-UUID prefix (a rewind/fork) -- the
//     parent is the one whose divergent message is older; BranchPoint = prefix len.
//   - similar: relatedness of the session summaries -- cosine when an embed func
//     is provided, else keyword overlap -- above a threshold.
//
// recorded (authoritative lineage from Record) is merged in and de-duplicated.
func Generate(project string, data []SessionData, recorded []Branch, embed func(string) ([]float32, error)) Graph {
	return generate(project, data, recorded, embed, nil)
}

// GenerateWithOptions adds explicit build provenance. Generate retains its
// historical JSON shape; both entry points use the same scoring decisions.
func GenerateWithOptions(project string, data []SessionData, recorded []Branch,
	embed func(string) ([]float32, error), options GenerateOptions) Graph {
	return generate(project, data, recorded, embed, newScorerProvenance(embed != nil, options))
}

func generate(project string, data []SessionData, recorded []Branch,
	embed func(string) ([]float32, error), scorer *ScorerProvenance) Graph {
	g := Graph{Scorer: scorer, Nodes: []Node{}, Edges: []Edge{}}
	data = firstPerNodeID(project, data)
	nodeKeys := make([]string, len(data))
	for i, sd := range data {
		p := sd.Project // per-session project wins (cross-project graph); else the arg
		if p == "" {
			p = project
		}
		id := sd.ID
		sessionID := ""
		if project == "" && (sd.Source != "" || sd.Account != "") {
			id = MatrixNodeID(sd.Source, sd.Account, sd.ID)
			sessionID = sd.ID
		}
		nodeKeys[i] = id
		g.Nodes = append(g.Nodes, Node{ID: id, SessionID: sessionID, Project: p, Title: sd.Title,
			Source: sd.Source, Account: sd.Account, Model: sd.Model, Runtime: sd.Runtime})
	}
	hasParent := map[string]bool{}
	seenBranch := map[string]bool{}
	nodeIDs := map[string]bool{}
	for _, node := range g.Nodes {
		nodeIDs[node.ID] = true
	}
	addBranch := func(parent, child string, bp int, kind string) {
		// Recorded lineage can outlive a provider's local transcript. Keep the
		// append-only audit record, but don't draw an edge to a missing node.
		if !nodeIDs[parent] || !nodeIDs[child] {
			return
		}
		if seenBranch[parent+">"+child] || seenBranch[child+">"+parent] {
			return
		}
		seenBranch[parent+">"+child] = true
		hasParent[child] = true
		g.Edges = append(g.Edges, Edge{Parent: parent, Child: child, BranchPoint: bp, Kind: lineageKind(kind)})
	}

	// 1. Authoritative recorded lineage.
	resolveRecorded := func(sessionID, source string) string {
		match := ""
		for i, sd := range data {
			if sd.ID != sessionID || (source != "" && sd.Source != "" && source != sd.Source) {
				continue
			}
			if match != "" {
				return "" // provider/account identity is ambiguous; do not fabricate lineage
			}
			match = nodeKeys[i]
		}
		return match
	}
	for _, b := range recorded {
		if project == "" || b.Project == project {
			addBranch(resolveRecorded(b.Parent, b.ParentSource), resolveRecorded(b.Child, b.ChildSource), b.BranchPoint, b.Kind)
		}
	}

	// 2. Inferred branch edges (shared UUID prefix), skipping recorded pairs.
	for i := 0; i < len(data); i++ {
		for j := i + 1; j < len(data); j++ {
			a, b := data[i], data[j]
			if a.Source != b.Source || a.Account != b.Account {
				continue
			}
			k := sharedPrefix(a.UUIDs, b.UUIDs)
			// k<2: unrelated. k==len(either): one is a pure continuation, not a
			// branch (no divergence) -- skip; it's the same conversation extended.
			if k < 2 || k == len(a.UUIDs) || k == len(b.UUIDs) {
				continue
			}
			parent, child := nodeKeys[i], nodeKeys[j]
			if k < len(a.Times) && k < len(b.Times) && b.Times[k].Before(a.Times[k]) {
				parent, child = nodeKeys[j], nodeKeys[i]
			}
			addBranch(parent, child, k, "branch")
		}
	}

	// 3. Similarity edges (cosine when embed available, else keyword overlap).
	vecs := make([][]float32, len(data))
	if embed != nil {
		for i := range data {
			if scorer != nil {
				scorer.EmbeddingCallbackAttempts++
			}
			v, err := embed(data[i].Summary)
			cause := ""
			if err != nil {
				cause = "embedding_error"
			} else {
				cause = validateEmbeddingVector(v)
			}
			if cause != "" {
				if scorer != nil {
					scorer.ItemFailureCauses[cause]++
				}
				continue // Only pairs touching this item need lexical fallback.
			}
			vecs[i] = v
			if scorer != nil {
				scorer.UsableEmbeddings++
			}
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
	for i := range data {
		s := wordSet(data[i].Summary)
		sets[i] = s
		sigCount[signature(s)]++
		for w := range s {
			df[w]++
		}
	}
	if scorer != nil {
		scorer.LexicalSummaryCoverage = observeLexicalSummaryCoverage(sets, sigCount)
	}
	idf := func(w string) float64 { return math.Log(float64(len(data)+1) / float64(df[w]+1)) }
	boilerplate := func(i int) bool { return sigCount[signature(sets[i])] >= boilerplateMin }
	reviewEligible := func(i int) bool { return len(sets[i]) >= 3 && !boilerplate(i) }

	for i := 0; i < len(data); i++ {
		for j := i + 1; j < len(data); j++ {
			var w float64
			threshold := 0.18
			if len(vecs[i]) > 0 && len(vecs[i]) == len(vecs[j]) {
				threshold = 0.55
				w = cosine(vecs[i], vecs[j])
				if scorer != nil {
					scorer.CosinePairs++
				}
			} else {
				if boilerplate(i) || boilerplate(j) {
					if scorer != nil {
						scorer.SkippedLexicalPairs++
					}
					continue // recurring template: no discriminating topic signal
				}
				w = weightedJaccard(sets[i], sets[j], idf)
				if scorer != nil {
					scorer.LexicalPairs++
					if embed != nil {
						cause := "unusable_embedding"
						if len(vecs[i]) > 0 && len(vecs[j]) > 0 {
							cause = "dimension_mismatch"
						}
						scorer.FallbackPairs++
						scorer.PairFallbackCauses[cause]++
					}
				}
			}
			if w < threshold {
				// Cross-provider coverage cannot be learned solely from links that
				// the current scorer already retained. Preserve the measured score
				// for human review without serializing or drawing an edge. Thin and
				// recurring-template sessions still provide no discriminating topic
				// signal, even when an embedding happens to be available.
				if reviewEligible(i) && reviewEligible(j) &&
					data[i].Source != "" && data[j].Source != "" && data[i].Source != data[j].Source {
					g.ReviewPairs = append(g.ReviewPairs, ReviewPair{
						From: nodeKeys[i], To: nodeKeys[j], Similarity: round2(math.Max(0, math.Min(1, w))),
					})
				}
				continue
			}
			g.Edges = append(g.Edges, Edge{Parent: nodeKeys[i], Child: nodeKeys[j], Kind: "similar", Weight: round2(w)})
		}
	}
	sort.SliceStable(g.ReviewPairs, func(i, j int) bool {
		if g.ReviewPairs[i].From != g.ReviewPairs[j].From {
			return g.ReviewPairs[i].From < g.ReviewPairs[j].From
		}
		return g.ReviewPairs[i].To < g.ReviewPairs[j].To
	})

	for i := range g.Nodes {
		g.Nodes[i].Root = !hasParent[g.Nodes[i].ID]
	}
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	Annotate(&g)
	if scorer != nil {
		scorer.finalize()
	}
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

// firstPerNodeID keeps the first session for each node id. The same provider
// session can be discovered under two accounts; in a per-project graph the node
// id is the raw session id, so both copies would emit one id twice and the app
// graph view would trap building its id index (crash report
// Commandem-2026-12-11-133231.ips). Input order (newest first) decides.
func firstPerNodeID(project string, data []SessionData) []SessionData {
	seen := make(map[string]bool, len(data))
	out := make([]SessionData, 0, len(data))
	for _, sd := range data {
		id := sd.ID
		if project == "" && (sd.Source != "" || sd.Account != "") {
			id = MatrixNodeID(sd.Source, sd.Account, sd.ID)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, sd)
	}
	return out
}
