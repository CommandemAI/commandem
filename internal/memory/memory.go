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
	"math"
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
	// KindCorrection is an owner correction shared with live chats
	// (`commandem remember --correction`).
	KindCorrection = "correction"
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
	// Additive provenance for owner corrections (kind=correction). Agent and
	// Account name the chat that was corrected; BaseProject is the registered
	// BASE project (a workbench folds into its base); Scope is "project",
	// "fleet" or "private". All omitempty, so legacy lines are unchanged.
	Agent       string `json:"agent,omitempty"`
	Account     string `json:"account,omitempty"`
	BaseProject string `json:"base_project,omitempty"`
	Scope       string `json:"scope,omitempty"`
	// Embedding is the optional semantic vector for this entry (present only
	// when an embedding model was configured at Add time, or after Reindex).
	// omitempty keeps the JSONL identical for the term-overlap-only case.
	Embedding []float32 `json:"embedding,omitempty"`
	// EmbeddingSpace binds a successfully generated vector to its configured
	// backend/model namespace and observed dimensions. Legacy vectors remain
	// unbound until an explicit Reindex; dimensions alone are not compatibility.
	EmbeddingSpace *EmbeddingSpace `json:"embedding_space,omitempty"`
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
	// Caller-supplied vectors may be retained as unbound data, but Add never
	// certifies their namespace without an actual successful embedding call.
	e.EmbeddingSpace = nil
	if ValidateVector(e.Embedding, 0) != nil {
		e.Embedding = nil
	}
	if EmbedAvailable() {
		if v, space, err := EmbedWithSpace(context.Background(), e.Text); err == nil {
			e.Embedding = v
			e.EmbeddingSpace = &space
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

// Scope controls how far a recall reaches across the registered fleet (D10,
// 2026-10-15 owner decision: (owner request)). See
// CLAUDE.md's "How commandem recall scope works" and
// the retrieval quality note (internal) for the full precedence chain (an explicit
// per-call override, e.g. `recall --scope`, beats an agent-definition's
// declared project scope, which beats the recall_scope preference, which
// defaults to ScopeFleet).
type Scope string

const (
	// ScopeFleet searches every project's lessons -- today's only behavior
	// before D10, and still the default (the cross-project moat).
	ScopeFleet Scope = "fleet"
	// ScopeProject restricts to exactly the caller's own project.
	ScopeProject Scope = "project"
	// ScopeProjectGeneral restricts to the caller's own project PLUS
	// untagged ("general") lessons -- entries with no Project at all, never
	// scoped to one repo. This generalizes the project-restricted MCP
	// allowlist clamp (mcpClampRecallResults) that already applied this
	// exact rule to a single agent surface before D10 named it a scope.
	ScopeProjectGeneral Scope = "project+general"
	// ScopeTheater restricts to an explicit cross-project THEATER
	// (registry.Campaign.Theater; "theater synergy" #4,
	// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 4):
	// every project with at least one Campaign in the resolved theater(s).
	// This package has no registry access by design (see SearchScoped's doc
	// comment), so it never computes the theater -> project set itself --
	// the cmd layer resolves it (resolveRecallScope, which knows how to turn
	// a bare "theater" or an explicit "theater:<name>" value into a project
	// allowlist via internal/registry) and calls SearchScopedInSet with the
	// resolved set.
	ScopeTheater Scope = "theater"
)

// Scopes lists every valid Scope value, for validation and help text.
func Scopes() []Scope {
	return []Scope{ScopeFleet, ScopeProject, ScopeProjectGeneral, ScopeTheater}
}

// ParseScope normalizes a raw scope string, defaulting empty to ScopeFleet --
// the long-standing cross-project behavior, and still the documented default
// after D10. An unrecognized value is an error rather than a silent
// fallback, so a typo in settings.toml or `--scope` surfaces instead of
// quietly narrowing or widening what an agent can recall.
//
// ParseScope accepts the bare "theater" literal but not "theater:<name>" --
// a value that CARRIES a theater name has a second return value to report,
// which ParseScope's single-Scope signature cannot express. Use
// ParseScopeValue for input that may name a specific theater (every caller
// in this codebase does, since a bare "theater" and a named "theater:X" are
// both legal `--scope`/`recall_scope` values).
func ParseScope(raw string) (Scope, error) {
	s := Scope(strings.ToLower(strings.TrimSpace(raw)))
	if s == "" {
		return ScopeFleet, nil
	}
	for _, v := range Scopes() {
		if v == s {
			return v, nil
		}
	}
	return "", fmt.Errorf("memory: invalid recall scope %q (want fleet, project, project+general, theater, or theater:<name>)", raw)
}

// theaterScopePrefix is the "theater:<name>" syntax ParseScopeValue
// recognizes in addition to the bare ScopeTheater literal.
const theaterScopePrefix = string(ScopeTheater) + ":"

// ParseScopeValue is ParseScope generalized to also recognize an explicit
// named theater ("theater:<name>"), returning the resolved Scope plus the
// named theater when one was given (empty when not -- including for every
// non-theater scope, and for a bare "theater" with no name, which asks the
// caller to derive the theater from its OWN project membership instead; see
// resolveRecallScope). "theater:" with nothing after the colon is a parse
// error (an empty name is never a valid theater), the same "a typo in a
// value you just typed should be loud" treatment ParseScope already gives
// an unrecognized scope word.
func ParseScopeValue(raw string) (Scope, string, error) {
	trimmed := strings.TrimSpace(raw)
	if lower := strings.ToLower(trimmed); strings.HasPrefix(lower, theaterScopePrefix) {
		name := strings.TrimSpace(trimmed[len(theaterScopePrefix):])
		if name == "" {
			return "", "", fmt.Errorf("memory: invalid recall scope %q (theater: needs a name, e.g. theater:web-presence)", raw)
		}
		return ScopeTheater, name, nil
	}
	scope, err := ParseScope(trimmed)
	return scope, "", err
}

// Search ranks entries by relevance to query, optionally scoped to one project
// ("" = every project, the cross-project case). Returns up to limit results,
// highest score first; entries with zero term overlap are dropped.
func Search(query, project string, limit int) ([]Scored, error) {
	all, err := Active()
	if err != nil {
		return nil, err
	}
	return searchPool(query, filterPoolByProject(all, project), limit)
}

// SearchLocal is Search restricted to the term-overlap ranker. It never
// embeds the query, so it makes no network call and starts no helper process
// even when an embedding backend is configured. Callers acting for a remote
// party use it so the owner's embedding key and endpoint are never spent on,
// and never receive, that party's query.
func SearchLocal(query, project string, limit int) ([]Scored, error) {
	all, err := Active()
	if err != nil {
		return nil, err
	}
	return searchPoolTerms(query, filterPoolByProject(all, project), limit, time.Now()), nil
}

// SearchScoped is Search generalized across a recall Scope -- the shared
// primitive behind `commandem recall`, buildMemorySeed (autopilot --seed),
// and the MCP recall tool, so the documented scopes behave identically
// everywhere recall runs (D10).
//
// callerProject is the CALLER's own project; it is ignored by ScopeFleet and
// REQUIRED (by the caller, not enforced here) for ScopeProject/
// ScopeProjectGeneral to mean anything -- a caller that can't determine its
// own project should degrade to ScopeFleet itself rather than call this with
// an empty callerProject under a narrower scope (see cmd/commandem's
// resolveRecallScope, which does exactly that and explains why in its
// Reason). ScopeTheater additionally needs an allowed-project set this
// function can't compute itself (no registry access) -- call
// SearchScopedInSet for that scope; this wrapper passes nil, which
// filterPoolByProjectSet treats as "match nothing" rather than "no filter".
//
// excluded is the set of OTHER projects' lowercased names that opted out of
// being recalled by anyone else (commandem.toml `[memory] share = false` --
// internal/registry.MemorySharedOrDefault computes it). The caller's own
// project is NEVER excluded by its own opt-out (opting out hides a project
// from others, never from itself); an empty/nil excluded set is a no-op, so
// existing Search callers are unaffected.
func SearchScoped(query, callerProject string, scope Scope, excluded map[string]bool, limit int) ([]Scored, error) {
	results, _, err := SearchScopedWithTrace(query, callerProject, scope, excluded, limit)
	return results, err
}

// SearchScopedWithTrace returns SearchScoped's results together with the
// provenance captured at its actual query-embedding and fallback branch. It
// is SearchScopedInSetWithTrace with no allowed-project set -- the shape
// every caller used before ScopeTheater existed, unchanged: ScopeFleet,
// ScopeProject and ScopeProjectGeneral never consult allowedProjects, so
// passing nil here is exactly today's behavior, zero call-site churn.
func SearchScopedWithTrace(query, callerProject string, scope Scope, excluded map[string]bool, limit int) ([]Scored, SearchTrace, error) {
	return SearchScopedInSetWithTrace(query, callerProject, scope, nil, excluded, limit)
}

// SearchScopedInSet generalizes SearchScoped with an explicit allowed-project
// set, for ScopeTheater (and any future scope needing a caller-resolved
// project allowlist rather than an exact-match-on-callerProject filter).
// allowedProjects keys are lowercased project names (the same convention
// excluded already uses); it is consulted ONLY when scope == ScopeTheater,
// so every existing caller passing scope in {fleet, project, project+general}
// is unaffected regardless of what it passes here.
func SearchScopedInSet(query, callerProject string, scope Scope, allowedProjects, excluded map[string]bool, limit int) ([]Scored, error) {
	results, _, err := SearchScopedInSetWithTrace(query, callerProject, scope, allowedProjects, excluded, limit)
	return results, err
}

// SearchScopedInSetWithTrace is SearchScopedInSet with the ranking
// provenance; the core both SearchScopedWithTrace and SearchScopedInSet
// delegate to.
func SearchScopedInSetWithTrace(query, callerProject string, scope Scope, allowedProjects, excluded map[string]bool, limit int) ([]Scored, SearchTrace, error) {
	all, err := Active()
	if err != nil {
		return nil, newSearchTrace(), err
	}
	var pool []Entry
	switch scope {
	case ScopeProject:
		pool = filterPoolByProject(all, callerProject)
	case ScopeProjectGeneral:
		pool = filterPoolByProjectOrGeneral(all, callerProject)
	case ScopeTheater:
		pool = filterPoolByProjectSet(all, allowedProjects)
	default: // ScopeFleet, and any unrecognized value degrades to fleet-wide
		pool = all
	}
	pool = excludeUnshared(pool, callerProject, excluded)
	// Rank the FULL pool (limit 0) so sameProjectBoost can move a near-tied
	// home-project result up before truncation -- otherwise an entry sitting
	// just outside the caller's requested limit could never surface even
	// though the boost would have put it ahead of a cross-project entry
	// inside the limit.
	results, trace, err := searchPoolWithTrace(query, pool, 0)
	if err != nil {
		return nil, trace, err
	}
	if callerProject != "" {
		results = sameProjectBoost(results, callerProject)
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, trace, nil
}

// sameProjectBoostAmount is a modest, additive re-rank boost for a fleet-wide
// or project+general result whose Project matches the caller's own project.
//
// MEASURED (D10 part 2, 2026-10-15): the main retrieval-quality corpus
// (TestRetrievalQualityBaseline) has no caller-project dimension -- several
// of its labelled "relevant" sets are deliberately cross-project, testing
// the moat itself -- so it cannot answer "does fleet-wide ranking need a
// same-project tiebreak". A separate, small, hand-labelled corpus built
// specifically to isolate that question
// (internal/ctxeval/same_project_boost_experiment_test.go) found: two
// lessons on nearly the same topic in different projects, tied on term
// relevance, resolved AGAINST the caller's own project 3/3 times without a
// boost (a stable-sort insertion-order artifact adversarially exposed by
// the fixture's deliberate ordering -- see that file's header for why the
// ordering matters), and WITH this exact boost amount resolved correctly
// 3/3 times. Sized smaller than a typical multi-term relevance gap (idf
// weighting, see score()'s doc comment) so it breaks a near-tie toward
// "home" without overriding a genuinely stronger cross-project match -- an
// entry matching on several rare terms still outranks a same-project entry
// matching on none. TestRetrievalQualityBaseline is unaffected by this
// change: it calls the older, project-agnostic Search, not SearchScoped.
const sameProjectBoostAmount = 0.75

// sameProjectBoost re-sorts results so an entry from callerProject ranks
// as if it scored sameProjectBoostAmount higher, breaking near-ties toward
// "home" without disturbing the order among entries that are ALL from the
// same project (ScopeProject's pool, for instance, gets a uniform addition
// that a stable sort leaves unchanged relative to itself).
func sameProjectBoost(results []Scored, callerProject string) []Scored {
	out := make([]Scored, len(results))
	copy(out, results)
	for i := range out {
		if strings.EqualFold(out[i].Project, callerProject) {
			out[i].Score += sameProjectBoostAmount
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// filterPoolByProject is Search's project filter, extracted so SearchScoped
// can reuse it for ScopeProject without duplicating the exact-match logic.
func filterPoolByProject(all []Entry, project string) []Entry {
	if project == "" {
		return all
	}
	var pool []Entry
	for _, e := range all {
		if strings.EqualFold(e.Project, project) {
			pool = append(pool, e)
		}
	}
	return pool
}

// filterPoolByProjectSet is ScopeTheater's filter: an entry whose Project is
// in the caller-resolved allowlist (lowercased names, the registry-derived
// "which projects belong to this theater" set -- this package has no
// registry access, so the set is always resolved by the caller; see
// SearchScopedInSet). A nil/empty allowlist matches nothing, same as
// filterPoolByProjectOrGeneral's "no caller project" would if it had an
// equivalent empty-input case -- an unresolved theater must never silently
// widen to "every entry."
func filterPoolByProjectSet(all []Entry, allowedProjects map[string]bool) []Entry {
	if len(allowedProjects) == 0 {
		return nil
	}
	var pool []Entry
	for _, e := range all {
		if e.Project != "" && allowedProjects[strings.ToLower(e.Project)] {
			pool = append(pool, e)
		}
	}
	return pool
}

// filterPoolByProjectOrGeneral is ScopeProjectGeneral's filter: the caller's
// own project plus every untagged ("general") lesson.
func filterPoolByProjectOrGeneral(all []Entry, project string) []Entry {
	var pool []Entry
	for _, e := range all {
		if e.Project == "" || strings.EqualFold(e.Project, project) {
			pool = append(pool, e)
		}
	}
	return pool
}

// excludeUnshared drops entries from any OTHER project (not callerProject)
// that opted out of being recalled ([memory] share = false). callerProject is
// never excluded by its own opt-out. A nil/empty excluded set, or an empty
// callerProject (no caller identity could be determined -- e.g. a direct,
// unscoped `commandem recall` run outside any registered project), is a
// no-op: the exclusion is a project-to-project visibility rule, not an
// owner-facing redaction, so it only ever applies once a caller identity is
// known.
func excludeUnshared(pool []Entry, callerProject string, excluded map[string]bool) []Entry {
	if len(excluded) == 0 || callerProject == "" {
		return pool
	}
	out := make([]Entry, 0, len(pool))
	for _, e := range pool {
		if e.Project != "" && excluded[strings.ToLower(e.Project)] && !strings.EqualFold(e.Project, callerProject) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// searchPool is Search's ranking core (term-overlap or semantic), extracted
// so SearchScoped can rank a differently-filtered pool without duplicating
// the scoring logic.
func searchPool(query string, pool []Entry, limit int) ([]Scored, error) {
	results, _, err := searchPoolWithTrace(query, pool, limit)
	return results, err
}

func searchPoolWithTrace(query string, pool []Entry, limit int) ([]Scored, SearchTrace, error) {
	now := time.Now()
	trace := newSearchTrace()
	trace.EffectiveRanker = "term-overlap"

	// SEMANTIC mode: when embeddings are configured AND the query embeds, rank
	// by cosine similarity (rankSemantic). A query-embed failure (server down)
	// falls through to term-overlap -- never an error to the caller.
	if embedBackend() != "" {
		trace.Attempted = true
		qv, space, eerr := EmbedWithSpace(context.Background(), query)
		if eerr == nil {
			trace.EffectiveRanker = "embedding"
			trace.FallbackReason = embeddingPoolFallbackReason(pool, space)
			if trace.FallbackReason != "" {
				trace.RebuildCommand = "commandem recall --reindex"
			}
			return rankSemanticWithAdmission(pool, qv, tokenize(query), now, limit, func(e Entry) bool {
				return embeddingEntryFallbackReason(e, space) == ""
			}), trace, nil
		}
		switch {
		case errors.Is(eerr, ErrEmbeddingEmptyVector):
			trace.FallbackReason = "empty_query_embedding"
		case errors.Is(eerr, ErrEmbeddingInvalidVector):
			trace.FallbackReason = "invalid_query_embedding"
		case errors.Is(eerr, ErrEmbeddingConfigurationChanged):
			trace.FallbackReason = "embedding_configuration_changed"
		default:
			trace.FallbackReason = "query_embedding_failed"
		}
	} else if trace.ConfiguredBackend != "none" {
		trace.FallbackReason = "embedding_unavailable"
	}

	// TERM-OVERLAP mode (the default, no-dependency path).
	return searchPoolTerms(query, pool, limit, now), trace, nil
}

// searchPoolTerms is the term-overlap ranker, shared by the default path and
// SearchLocal. It performs no I/O beyond reading pool.
func searchPoolTerms(query string, pool []Entry, limit int, now time.Time) []Scored {
	terms := tokenize(query)
	if len(terms) == 0 {
		return nil
	}
	// idf is computed once per search, over THIS pool (not the whole store --
	// a scoped pool under ScopeProject/ScopeProjectGeneral gets its own
	// rarity weighting, which is the correct frame of reference for "rare
	// within what I'm actually searching"). See score's doc comment for why.
	idf := buildIDF(pool, terms)
	var scored []Scored
	for _, e := range pool {
		if s := score(e, terms, now, idf); s > 0 {
			scored = append(scored, Scored{Entry: e, Score: s})
		}
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if limit > 0 && len(scored) > limit {
		scored = scored[:limit]
	}
	return scored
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

// Reindex incrementally refreshes missing, unbound, incompatible or malformed
// vectors in the configured namespace. Valid current-namespace rows are a no-op.
// The namespace describes configuration, not an attested remote model revision.
// Per-entry failures retain the old evidence without certifying it for retrieval.
// The whole rewrite runs under the store flock so a concurrent Add can't interleave.
func Reindex(ctx context.Context) (int, error) {
	return reindex(ctx, false)
}

// Rebuild observes the current dimensions with one fixed synthetic probe, then
// refreshes only missing, unbound, incompatible or malformed stored vectors.
// The owner's recall --reindex action uses this to repair dimension changes
// without regenerating already compatible lessons. The probe does not attest
// remote weights or automatically activate any model.
func Rebuild(ctx context.Context) (int, error) {
	return reindex(ctx, true)
}

const embeddingDimensionProbeText = "commandem embedding dimension probe v1"

func reindex(ctx context.Context, observeDimensions bool) (int, error) {
	if !EmbedAvailable() {
		return 0, nil
	}
	configured, err := CurrentEmbeddingSpace()
	if err != nil {
		return 0, nil
	}
	embed := EmbedForSpace(configured)
	n := 0
	err = store.WithLock(path(), func() error {
		all, err := All()
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return nil
		}
		if observeDimensions {
			probe, probeErr := embed(ctx, embeddingDimensionProbeText)
			if probeErr != nil {
				return fmt.Errorf("memory: embedding dimension probe failed: %w", probeErr)
			}
			observed, spaceErr := configured.WithDimensions(len(probe))
			if spaceErr != nil {
				return fmt.Errorf("memory: embedding dimension probe failed: %w", spaceErr)
			}
			configured = observed
			embed = EmbedForSpace(configured)
		}
		for i := range all {
			if all[i].EmbeddingSpace != nil && all[i].EmbeddingSpace.Compatible(*all[i].EmbeddingSpace) &&
				configured.SameConfiguration(*all[i].EmbeddingSpace) &&
				(!observeDimensions || configured.Compatible(*all[i].EmbeddingSpace)) &&
				ValidateVector(all[i].Embedding, all[i].EmbeddingSpace.Dimensions) == nil {
				continue
			}
			v, eerr := embed(ctx, all[i].Text)
			if eerr != nil {
				continue // best-effort
			}
			space, serr := configured.WithDimensions(len(v))
			if serr != nil {
				continue
			}
			all[i].Embedding = v
			all[i].EmbeddingSpace = &space
			n++
		}
		if n == 0 {
			return nil
		}
		var buf bytes.Buffer
		for _, e := range all {
			b, merr := json.Marshal(e)
			if merr != nil {
				return fmt.Errorf("memory: encode reindexed entry: %w", merr)
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		return store.WriteAtomic(path(), buf.Bytes(), 0o644)
	})
	return n, err
}

// score is IDF-weighted query-term overlap with a mild recency boost, so an
// equally-relevant recent lesson outranks a stale one (relevance stays
// primary; recency is the tiebreaker).
//
// MEASURED CHANGE (D10 part 2, 2026-10-15): term weighting used to be a raw
// hit count (every matching term worth exactly 1), which let a COMMON,
// non-discriminating token -- esp. a shared Entry.Kind label like "fix",
// present on several entries regardless of topic -- count for as much as a
// RARE, genuinely topical term. On the labelled retrieval-quality corpus
// this measurably dragged an off-topic entry (matching only on "fix")
// ahead of a truly relevant one (matching on the rare topical term
// "deadlock") for one query. Weighting each hit by its inverse document
// frequency within the searched pool (classic BM25-style idf, floored at
// 0.1 so an only-moderately-common term still contributes something) fixes
// that mechanism directly: precision@3 0.5333->0.5667, nDCG@3
// 0.9226->0.9533, MRR unchanged at 1.0 (no query regressed) -- see
// the retrieval quality note (internal) for the full before/after table and
// internal/ctxeval's TestRetrievalQualityBaseline for the regression gate.
// A companion recency-decay experiment (removing or steepening the
// tiebreaker) was tried and NOT adopted: its apparent improvement on the
// same corpus traced to a stable-sort TIE broken by fixture insertion order,
// not a real ranking signal -- recorded as a null result, not silently
// dropped (see the retrieval quality note (internal)).
func score(e Entry, terms []string, now time.Time, idf map[string]float64) float64 {
	hay := tokenSet(e.Text + " " + strings.Join(e.Tags, " ") + " " + e.Kind)
	var weighted float64
	for _, t := range terms {
		if hay[t] {
			weighted += idf[t]
		}
	}
	if weighted == 0 {
		return 0
	}
	ageDays := now.Sub(e.CreatedAt).Hours() / 24
	recency := 0.5 * (1 - ageDays/90) // +0.5 fresh, decaying to 0 by ~90 days
	if recency < 0 {
		recency = 0
	}
	return weighted + recency
}

// buildIDF computes each query term's inverse document frequency over pool:
// rarer terms (present in fewer entries) weight higher, so a term shared by
// nearly every entry (e.g. a common Kind label) can no longer drag an
// off-topic entry above a genuinely relevant one that matches on a rarer,
// more topical term. Only the query's own terms are computed (not the whole
// corpus vocabulary), keeping this O(|pool| * |terms|) per search -- cheap
// at the scale a local memory.jsonl store actually reaches. Floored at 0.1
// (never exactly 0 for a present term) so an only-moderately-common term
// still contributes rather than vanishing on a small corpus.
func buildIDF(pool []Entry, terms []string) map[string]float64 {
	df := make(map[string]int, len(terms))
	for _, t := range terms {
		df[t] = 0
	}
	for _, e := range pool {
		hay := tokenSet(e.Text + " " + strings.Join(e.Tags, " ") + " " + e.Kind)
		for _, t := range terms {
			if hay[t] {
				df[t]++
			}
		}
	}
	n := float64(len(pool))
	idf := make(map[string]float64, len(terms))
	for _, t := range terms {
		d := df[t]
		if d == 0 {
			idf[t] = 0
			continue
		}
		v := math.Log(1 + n/float64(d))
		if v < 0.1 {
			v = 0.1
		}
		idf[t] = v
	}
	return idf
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
