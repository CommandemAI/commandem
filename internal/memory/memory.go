// Package memory is polaris's cross-project memory (P4 of the conductor
// roadmap): an append-only store of lessons -- decisions, mistakes, patterns,
// fixes -- recorded per project but RETRIEVABLE ACROSS projects. It is the
// moat a single-repo agent structurally can't have: an agent in repo A can't
// know how you solved the same problem in sibling repo B; polaris can, because
// it indexes them all in one store. Retrieval is deliberately lightweight
// (term overlap + a recency boost, no embeddings/graph) -- "start simple, grow
// only if retrieval quality demands it" per the roadmap.
package memory

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// Conventional entry kinds (free-form, but these are the documented set).
const (
	KindDecision = "decision"
	KindMistake  = "mistake"
	KindPattern  = "pattern"
	KindFix      = "fix"
	KindNote     = "note"
)

// Entry is one recorded lesson.
type Entry struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Kind      string    `json:"kind"`
	Text      string    `json:"text"`
	Tags      []string  `json:"tags,omitempty"`
	Source    string    `json:"source,omitempty"` // manual | commit:<sha> | run:<id>
	CreatedAt time.Time `json:"created_at"`
}

// path is the single cross-project JSONL store -- one file so retrieval scans
// every project at once. Entries are sparse, so a full read stays cheap.
func path() string { return support.Path("memory.jsonl") }

// Add validates + appends an entry (assigning ID/timestamp/defaults if unset)
// and returns the stored value.
func Add(e Entry) (Entry, error) {
	e.Text = strings.TrimSpace(e.Text)
	if e.Text == "" {
		return Entry{}, errors.New("memory: empty text")
	}
	if e.Kind == "" {
		e.Kind = KindNote
	}
	if e.ID == "" {
		e.ID = newID()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Source == "" {
		e.Source = "manual"
	}
	b, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	if err := store.AppendLine(path(), b, 0o644); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// All reads every entry (oldest first). A missing file is empty, not an error;
// torn/corrupt lines are skipped (append-only store, like history.jsonl).
func All() ([]Entry, error) {
	f, err := os.Open(path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// Scored is an Entry with its relevance score for a query.
type Scored struct {
	Entry
	Score float64 `json:"score"`
}

// Search ranks entries by relevance to query, optionally scoped to one project
// ("" = every project, the cross-project case). Returns up to limit results,
// highest score first; entries with zero term overlap are dropped.
func Search(query, project string, limit int) ([]Scored, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	terms := tokenize(query)
	if len(terms) == 0 {
		return nil, nil
	}
	now := time.Now()
	var scored []Scored
	for _, e := range all {
		if project != "" && !strings.EqualFold(e.Project, project) {
			continue
		}
		if s := score(e, terms, now); s > 0 {
			scored = append(scored, Scored{Entry: e, Score: s})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if limit > 0 && len(scored) > limit {
		scored = scored[:limit]
	}
	return scored, nil
}

// score is distinct-query-term overlap with a mild recency boost, so an
// equally-relevant recent lesson outranks a stale one (relevance stays
// primary; recency is the tiebreaker).
func score(e Entry, terms []string, now time.Time) float64 {
	hay := tokenSet(e.Text + " " + strings.Join(e.Tags, " ") + " " + e.Kind)
	var hits float64
	for _, t := range terms {
		if hay[t] {
			hits++
		}
	}
	if hits == 0 {
		return 0
	}
	ageDays := now.Sub(e.CreatedAt).Hours() / 24
	recency := 0.5 * (1 - ageDays/90) // +0.5 fresh, decaying to 0 by ~90 days
	if recency < 0 {
		recency = 0
	}
	return hits + recency
}

var stopwords = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true, "to": true,
	"of": true, "in": true, "on": true, "for": true, "is": true, "it": true,
	"this": true, "that": true, "with": true, "as": true, "at": true, "by": true,
}

// tokenize returns the distinct, non-stopword query terms.
func tokenize(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range splitWords(s) {
		if stopwords[w] || len(w) < 2 || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

func tokenSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range splitWords(s) {
		out[w] = true
	}
	return out
}

func splitWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "mem-" + time.Now().Format("20060102150405")
	}
	return "mem-" + hex.EncodeToString(b)
}
