// Package recipehub is the recipe REGISTRY: a small, self-hostable service that
// holds PUBLIC, community-submitted recipes (prompt templates) -- never a user's
// private project data. It is the deliberate, recorded crossing of the
// "no backend" line (see CLAUDE.md's scope evolution): commandem runs a canonical
// public instance, and anyone can `commandem registry serve` their own. The core
// invariant of local-first is UNTOUCHED -- the registry stores recipes people
// choose to publish, not repos/sessions/status.
//
// Security is load-bearing because recipes are prompts that drive coding agents:
// every submission lands PENDING in a moderation queue and is installable only
// once an admin approves it. Provenance (submitter) travels with the entry; the
// client confirms before install; and the agent RiskyToolDenylist remains the
// runtime backstop.
//
// Storage is a single flock-guarded index.json under a dir, via the existing
// store primitives -- no new DB dep. Low write volume, read-heavy; a real DB is
// the documented scale path, not a day-one need.
package recipehub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// Status is a submission's moderation state.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

// Entry is one submitted recipe plus registry metadata.
type Entry struct {
	Slug      string        `json:"slug"` // unique id (the recipe name)
	Recipe    recipe.Recipe `json:"recipe"`
	Raw       string        `json:"raw"` // the original .md, served on install
	Submitter string        `json:"submitter,omitempty"`
	// SubmitterVerified is true when Submitter is a GitHub login the registry
	// authenticated server-side (via the device-flow token), not a self-claimed
	// string -- real provenance for moderation.
	SubmitterVerified bool      `json:"submitter_verified,omitempty"`
	Status            Status    `json:"status"`
	SubmittedAt       time.Time `json:"submitted_at"`
	ModeratedAt       time.Time `json:"moderated_at,omitempty"`
	Downloads         int       `json:"downloads"`
	RejectNote        string    `json:"reject_note,omitempty"`
}

// MarshalJSON omits ModeratedAt when zero (a pending entry has not been
// moderated yet) -- the struct tag already said `,omitempty`, which never
// fires for a plain time.Time field.
func (e Entry) MarshalJSON() ([]byte, error) {
	type wire Entry
	return json.Marshal(struct {
		wire
		ModeratedAt *time.Time `json:"moderated_at,omitempty"`
	}{
		wire:        wire(e),
		ModeratedAt: wiretime.Ptr(e.ModeratedAt),
	})
}

// Store is a file-backed recipe registry.
type Store struct{ dir string }

// Open returns a Store rooted at dir (created if missing).
func Open(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("recipehub: empty dir")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) indexPath() string { return filepath.Join(s.dir, "index.json") }

// SanitizeSlug is the exported form: callers validate that a server-returned
// slug is exactly what they'd sanitize (SanitizeSlug(s) == s) before using it
// in a filesystem path -- a compromised registry must not be able to return a
// path-traversing slug.
func SanitizeSlug(name string) string { return sanitizeSlug(name) }

// slugRe-ish: keep slugs to a safe, filename-friendly, URL-friendly charset.
func sanitizeSlug(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.' || r == '/':
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// load reads the index (empty on missing; quarantines a corrupt file rather
// than returning it, consistent with the rest of the state layer).
func (s *Store) load() (map[string]Entry, error) {
	data, err := os.ReadFile(s.indexPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Entry{}, nil
		}
		return nil, err
	}
	var m map[string]Entry
	if err := json.Unmarshal(data, &m); err != nil {
		if q, qerr := store.QuarantineCorrupt(s.indexPath()); qerr == nil {
			_ = q
			return map[string]Entry{}, nil
		}
		return nil, fmt.Errorf("recipehub: parse index: %w", err)
	}
	if m == nil {
		m = map[string]Entry{}
	}
	return m, nil
}

func (s *Store) save(m map[string]Entry) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.indexPath(), data, 0o644)
}

// mutate runs fn against the freshly-loaded index under an exclusive lock, then
// persists it -- so a concurrent submit/moderate can't lose an update.
func (s *Store) mutate(fn func(m map[string]Entry) error) error {
	return store.WithLock(s.indexPath(), func() error {
		m, err := s.load()
		if err != nil {
			return err
		}
		if err := fn(m); err != nil {
			return err
		}
		return s.save(m)
	})
}

// Submit records a new submission (or re-submits an existing slug back into the
// queue). It parses the .md server-side, refuses a name that shadows a builtin,
// and always lands PENDING -- never auto-published. now is injected for testing.
// Submit records an UNVERIFIED submission (self-claimed submitter).
func (s *Store) Submit(name, raw, submitter string, now time.Time) (Entry, error) {
	return s.SubmitVerified(name, raw, submitter, false, now)
}

// SubmitVerified records a submission, marking whether the submitter is a
// GitHub-verified login (the server resolved it from the device-flow token).
func (s *Store) SubmitVerified(name, raw, submitter string, verified bool, now time.Time) (Entry, error) {
	slug := sanitizeSlug(name)
	if slug == "" {
		return Entry{}, errors.New("recipe name is required")
	}
	if strings.TrimSpace(raw) == "" {
		return Entry{}, errors.New("recipe body is required")
	}
	if recipe.BuiltinNames()[slug] {
		return Entry{}, fmt.Errorf("%q shadows a builtin recipe; pick another name", slug)
	}
	var out Entry
	err := s.mutate(func(m map[string]Entry) error {
		e := Entry{
			Slug:              slug,
			Recipe:            recipe.ParseMarkdown(slug, raw),
			Raw:               raw,
			Submitter:         strings.TrimSpace(submitter),
			SubmitterVerified: verified,
			Status:            StatusPending,
			SubmittedAt:       now,
		}
		// Preserve prior download count on a re-submit; reset moderation.
		if prev, ok := m[slug]; ok {
			e.Downloads = prev.Downloads
		}
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// Moderate approves or rejects a pending submission. now is injected for tests.
func (s *Store) Moderate(slug string, approve bool, note string, now time.Time) (Entry, error) {
	var out Entry
	err := s.mutate(func(m map[string]Entry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no submission %q", slug)
		}
		if approve {
			e.Status = StatusApproved
			e.RejectNote = ""
		} else {
			e.Status = StatusRejected
			e.RejectNote = strings.TrimSpace(note)
		}
		e.ModeratedAt = now
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// Get returns one entry.
func (s *Store) Get(slug string) (Entry, bool, error) {
	m, err := s.load()
	if err != nil {
		return Entry{}, false, err
	}
	e, ok := m[slug]
	return e, ok, nil
}

// List returns entries filtered by status (empty = any) and a free-text query
// (matches name/description/tags/template), sorted most-downloaded then name.
func (s *Store) List(status Status, query string) ([]Entry, error) {
	m, err := s.load()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []Entry
	for _, e := range m {
		if status != "" && e.Status != status {
			continue
		}
		if q != "" && !matches(e, q) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Downloads != out[j].Downloads {
			return out[i].Downloads > out[j].Downloads
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

func matches(e Entry, q string) bool {
	if strings.Contains(strings.ToLower(e.Slug), q) ||
		strings.Contains(strings.ToLower(e.Recipe.Description), q) ||
		strings.Contains(strings.ToLower(e.Recipe.Template), q) {
		return true
	}
	for _, t := range e.Recipe.Tags {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

// IncDownload bumps an approved entry's download counter and returns its raw .md.
func (s *Store) IncDownload(slug string) (Entry, error) {
	var out Entry
	err := s.mutate(func(m map[string]Entry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no recipe %q", slug)
		}
		if e.Status != StatusApproved {
			return fmt.Errorf("recipe %q is not published", slug)
		}
		e.Downloads++
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}
