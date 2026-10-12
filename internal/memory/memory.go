// Package memory is commandem's cross-project memory (P4 of the conductor
// roadmap): an append-only store of lessons -- decisions, mistakes, patterns,
// fixes -- recorded per project but RETRIEVABLE ACROSS projects. It is the
// moat a single-repo agent structurally can't have: an agent in repo A can't
// know how you solved the same problem in sibling repo B; commandem can, because
// it indexes them all in one store. Retrieval is deliberately lightweight
// (term overlap + a recency boost, no embeddings/graph) -- "start simple, grow
// only if retrieval quality demands it" per the roadmap.
package memory

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Conventional entry kinds (free-form, but these are the documented set).
const (
	KindDecision = "decision"
	KindMistake  = "mistake"
	KindPattern  = "pattern"
	KindFix      = "fix"
	KindNote     = "note"
)

// environmentPreambleMarker is the leading phrase of the standard
// environment/sandbox briefing commandem's own dispatch convention
// prepends to an unattended worker's task prompt (Codex/Claude worker
// boilerplate -- see docs on dispatching unattended agents). It describes
// the SANDBOX a worker is running in, never a causal lesson about a commit
// or run, so it must never become a stored memory entry verbatim.
//
// Root cause (2026-10-09 field incident): `commandem autopilot <project>
// "<goal>"` auto-captures a lesson from its own `goal` argument once the
// verify gate passes (cmd/commandem/memory.go's autoCapture). Several
// dispatches passed a WORKER'S FULL TASK PROMPT -- environment briefing
// included -- as that `goal` string, so the captured "lesson" was really
// just the sandbox briefing restated. 36 such entries (5 projects) were
// found polluting cross-project memory, pushing real lessons out of
// `commandem brief`'s recency-ranked "Lessons from your own history"
// section. autoCapture now strips the briefing and keeps only the TASK
// description when present; this constant backs the backstop check in Add
// itself, so no future caller (any source) can reintroduce the bug.
const environmentPreambleMarker = "ENVIRONMENT (read first)"

// IsEnvironmentPreamble reports whether text is (or leads with) the known
// unattended-worker environment/sandbox briefing boilerplate rather than
// real, run-specific content worth remembering.
func IsEnvironmentPreamble(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), environmentPreambleMarker)
}

// Entry is one recorded lesson.
type Entry struct {
	ID         string    `json:"id"`
	Project    string    `json:"project"`
	Kind       string    `json:"kind"`
	Text       string    `json:"text"`
	Tags       []string  `json:"tags,omitempty"`
	Source     string    `json:"source,omitempty"` // manual | commit:<sha> | run:<id> | session:<id>
	Provider   string    `json:"provider,omitempty"`
	Profile    string    `json:"profile,omitempty"`
	SessionID  string    `json:"session_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	Supersedes []string  `json:"supersedes,omitempty"`
	// Embedding is the optional semantic vector for this entry (present only
	// when an embedding model was configured at Add time, or after Reindex).
	// omitempty keeps the JSONL identical for the term-overlap-only case.
	Embedding []float32 `json:"embedding,omitempty"`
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
	// Backstop: reject known unattended-worker sandbox-briefing boilerplate
	// outright, regardless of which caller assembled it (see
	// environmentPreambleMarker). This is deliberately a hard reject, not a
	// silent truncation -- a caller that hits this should fix how it built
	// the lesson text, not have it land half-stored.
	if IsEnvironmentPreamble(e.Text) {
		return Entry{}, errors.New("memory: refusing to store environment/sandbox briefing boilerplate as a lesson")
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
	// Best-effort semantic embedding when configured: a failure (server down,
	// timeout) must never block recording a lesson -- the entry just stays
	// term-overlap-only until a later Reindex.
	if EmbedAvailable() {
		if v, err := Embed(context.Background(), e.Text); err == nil {
			e.Embedding = v
		}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	if err := store.WithLock(path(), func() error {
		all, err := All()
		if err != nil {
			return err
		}
		byID := map[string]Entry{}
		for _, old := range all {
			byID[old.ID] = old
		}
		if _, exists := byID[e.ID]; exists {
			return fmt.Errorf("memory: ID %s already exists", e.ID)
		}
		for _, id := range e.Supersedes {
			old, exists := byID[id]
			if !exists || !strings.EqualFold(old.Project, e.Project) {
				return fmt.Errorf("memory: superseded ID %s must exist in the same project", id)
			}
		}
		return store.AppendLine(path(), b, 0o644)
	}); err != nil {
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
	return out, sc.Err()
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
	all, err := Active()
	if err != nil {
		return nil, err
	}
	var pool []Entry
	for _, e := range all {
		if project != "" && !strings.EqualFold(e.Project, project) {
			continue
		}
		pool = append(pool, e)
	}
	now := time.Now()

	// SEMANTIC mode: when embeddings are configured AND the query embeds, rank
	// by cosine similarity (rankSemantic). A query-embed failure (server down)
	// falls through to term-overlap -- never an error to the caller.
	if EmbedAvailable() {
		if qv, eerr := Embed(context.Background(), query); eerr == nil && len(qv) > 0 {
			return rankSemantic(pool, qv, tokenize(query), now, limit), nil
		}
	}

	// TERM-OVERLAP mode (the default, no-dependency path).
	terms := tokenize(query)
	if len(terms) == 0 {
		return nil, nil
	}
	var scored []Scored
	for _, e := range pool {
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

// TopForProject returns up to limit of a project's OWN lessons, newest
// first -- the retrieval behind the managed CLAUDE.md block's per-project
// "Lessons from your own history" section (brief C1). It is the no-query
// analog of Search's ranking: at `brief` time there is no goal to score
// term overlap against, so the recency signal score() uses as its
// tiebreaker is the whole ranking. Deterministic given the store state,
// so brief's re-derived render stays idempotent between memory changes.
func TopForProject(project string, limit int) ([]Entry, error) {
	all, err := Active()
	if err != nil {
		return nil, err
	}
	var pool []Entry
	for _, e := range all {
		if strings.EqualFold(e.Project, project) {
			pool = append(pool, e)
		}
	}
	sort.SliceStable(pool, func(i, j int) bool {
		return pool[i].CreatedAt.After(pool[j].CreatedAt)
	})
	if limit > 0 && len(pool) > limit {
		pool = pool[:limit]
	}
	return pool, nil
}

// Recent returns up to limit lessons across EVERY project, newest first --
// the no-query cross-project listing behind the home "recent lessons" section
// (phase 184 S4). It is the fleet-wide analog of TopForProject: at home there
// is no goal to score term overlap against, so recency is the whole ordering.
// A missing store is empty, not an error.
func Recent(limit int) ([]Entry, error) {
	all, err := Active()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].CreatedAt.After(all[j].CreatedAt)
	})
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// Reindex computes + persists embeddings for every entry that lacks one (e.g.
// entries recorded before embeddings were configured), upgrading them from the
// keyword fallback to true semantic ranking. Returns how many were embedded; a
// no-op (0) when embeddings aren't configured or nothing is missing. Per-entry
// embed failures are skipped (best-effort). The whole rewrite runs under the
// store flock so a concurrent Add can't interleave.
func Reindex(ctx context.Context) (int, error) {
	if !EmbedAvailable() {
		return 0, nil
	}
	n := 0
	err := store.WithLock(path(), func() error {
		all, err := All()
		if err != nil {
			return err
		}
		for i := range all {
			if len(all[i].Embedding) > 0 {
				continue
			}
			v, eerr := Embed(ctx, all[i].Text)
			if eerr != nil {
				continue // best-effort
			}
			all[i].Embedding = v
			n++
		}
		if n == 0 {
			return nil
		}
		var buf bytes.Buffer
		for _, e := range all {
			b, merr := json.Marshal(e)
			if merr != nil {
				continue
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		return store.WriteAtomic(path(), buf.Bytes(), 0o644)
	})
	return n, err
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

// Active excludes explicitly replaced records and re-imports of their text.
// All remains the append-only audit/export surface. Replacement records can
// intentionally restore a prior decision; unlinked historical imports cannot.
func Active() ([]Entry, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	byID := map[string]Entry{}
	for _, e := range all {
		byID[e.ID] = e
	}
	replaced := map[string]bool{}
	texts := map[string]bool{}
	key := func(e Entry) string {
		return strings.ToLower(e.Project) + "\x00" + strings.Join(strings.Fields(e.Text), " ")
	}
	for _, e := range all {
		for _, id := range e.Supersedes {
			old, ok := byID[id]
			if ok && id != e.ID && strings.EqualFold(old.Project, e.Project) {
				replaced[id] = true
				texts[key(old)] = true
			}
		}
	}
	var out []Entry
	for _, e := range all {
		if replaced[e.ID] || (len(e.Supersedes) == 0 && texts[key(e)]) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
