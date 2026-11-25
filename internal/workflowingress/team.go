package workflowingress

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
)

// Review actions exist for team mode only. Local mode never constructs a
// Reviews value, so its endpoints and stored bytes are unchanged.

const (
	// DecisionAccepted and DecisionDismissed are the only decisions. A
	// decision is a stored fact for the owner's own machine to read; the server
	// never dispatches work because of one.
	DecisionAccepted  = "accepted"
	DecisionDismissed = "dismissed"

	maxReviewNotes = 8
	maxNoteBytes   = 1024
	// Notes must always leave room for the decision that follows them.
	decisionReserve = 1024
)

var (
	ErrReviewNotFound = errors.New("review not found")
	ErrReviewDecided  = errors.New("review already decided")
	ErrReviewFull     = errors.New("review cannot hold more notes")
	ErrReviewInput    = errors.New("invalid review input")
)

// ReviewPage is the frozen pending-list shape.
type ReviewPage = reviewPage

type ReviewDecision struct {
	Decision string `json:"decision"`
	By       string `json:"by"`
	At       string `json:"at"`
}

type ReviewNote struct {
	By   string `json:"by"`
	At   string `json:"at"`
	Text string `json:"text"`
}

// ReviewDetail includes the submitted message. It is untrusted text.
type ReviewDetail struct {
	Version    int             `json:"schema_version"`
	ID         string          `json:"receipt_id"`
	Status     string          `json:"status"`
	Project    string          `json:"project"`
	Workflow   string          `json:"workflow"`
	ReceivedAt string          `json:"received_at,omitempty"`
	EventID    string          `json:"event_id"`
	Message    string          `json:"message"`
	Review     *ReviewDecision `json:"review,omitempty"`
	Notes      []ReviewNote    `json:"notes,omitempty"`
}

type indexed struct {
	id      string
	size    int64
	modTime time.Time
}

// Reviews reads and decides stored records by receipt ID.
type Reviews struct {
	c     Config
	mu    sync.Mutex
	byID  map[string]string  // receipt ID -> file name
	files map[string]indexed // file name -> what was indexed
}

// Open is New plus the review store used by team mode.
func Open(c Config) (http.Handler, *Reviews, error) {
	c.capUndecided = true
	handler, bound, err := build(c)
	if err != nil {
		return nil, nil, err
	}
	bound.Secret = nil
	return handler, &Reviews{c: bound, byID: map[string]string{}, files: map[string]indexed{}}, nil
}

// ValidReceiptID reports whether id has the shape of a receipt ID. Callers
// check it before logging an ID a person typed.
func ValidReceiptID(id string) bool { return receiptID.MatchString(id) }

// ParseReviewQuery validates the pending-list query string.
func ParseReviewQuery(raw string) (limit int, cursor string, err error) { return reviewQuery(raw) }

// Pending lists pending-review metadata, never message text.
func (r *Reviews) Pending(limit int, cursor string) (ReviewPage, error) {
	return r.c.pendingReviews(limit, cursor)
}

type fullRecord struct {
	ReceivedAt string          `json:"received_at"`
	Project    string          `json:"project"`
	Workflow   string          `json:"workflow"`
	Event      event           `json:"event"`
	Receipt    receipt         `json:"receipt"`
	Review     *ReviewDecision `json:"review"`
	Notes      []ReviewNote    `json:"notes"`
}

// readFull returns the record both typed and as raw fields, so a rewrite
// keeps any field a newer version added.
func (r *Reviews) readFull(root *os.Root, name string) (map[string]json.RawMessage, fullRecord, error) {
	var rec fullRecord
	info, err := root.Lstat(name)
	if err != nil {
		return nil, rec, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxReviewRecord {
		return nil, rec, errCorrupt
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, rec, recordModeError(r.c.Dir, name, info.Mode())
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, rec, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxReviewRecord+1))
	if err != nil {
		return nil, rec, err
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &rec) != nil ||
		rec.Receipt.Version != 1 || !receiptID.MatchString(rec.Receipt.ID) {
		return nil, rec, errCorrupt
	}
	return raw, rec, nil
}

func (r *Reviews) bound(rec fullRecord) bool {
	return rec.Project == r.c.Project && rec.Workflow == r.c.Workflow && rec.Event.Source == r.c.Source &&
		rec.Receipt.Status == "pending_review"
}

// find maps a receipt ID to its record file. Record files are named by event
// key, so the map is built by reading each new or changed file once.
func (r *Reviews) find(root *os.Root, id string) (string, error) {
	if !receiptID.MatchString(id) {
		return "", ErrReviewNotFound
	}
	var corrupt []string
	// Quarantine takes the record lock, which with() holds while it takes
	// r.mu, so it must run after r.mu is released.
	defer func() {
		for _, name := range corrupt {
			r.c.quarantine(root, name)
		}
	}()
	r.mu.Lock()
	defer r.mu.Unlock()
	if name, ok := r.byID[id]; ok {
		return name, nil
	}
	dir, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !eventRecord.MatchString(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if seen, ok := r.files[name]; ok && seen.size == info.Size() && seen.modTime.Equal(info.ModTime()) {
			continue
		}
		_, rec, err := r.readFull(root, name)
		if errors.Is(err, errCorrupt) {
			corrupt = append(corrupt, name)
			continue
		}
		if errors.Is(err, errRecordMode) {
			return "", err
		}
		if err != nil {
			continue
		}
		if old, ok := r.files[name]; ok && r.byID[old.id] == name {
			delete(r.byID, old.id)
		}
		r.files[name] = indexed{id: rec.Receipt.ID, size: info.Size(), modTime: info.ModTime()}
		r.byID[rec.Receipt.ID] = name
	}
	if name, ok := r.byID[id]; ok {
		return name, nil
	}
	return "", ErrReviewNotFound
}

func detail(rec fullRecord) ReviewDetail {
	d := ReviewDetail{Version: 1, ID: rec.Receipt.ID, Status: rec.Receipt.Status, Project: rec.Project,
		Workflow: rec.Workflow, ReceivedAt: rec.ReceivedAt, EventID: rec.Event.ID,
		Message: rec.Event.Payload.Message, Review: rec.Review, Notes: rec.Notes}
	if rec.Review != nil {
		d.Status = rec.Review.Decision
	}
	return d
}

// Get returns one review including its message.
func (r *Reviews) Get(id string) (ReviewDetail, error) {
	var out ReviewDetail
	err := r.with(id, func(string, map[string]json.RawMessage, fullRecord) error { return nil }, &out)
	return out, err
}

// with locks the record for id, re-reads it under the lock and runs change.
// A nil error from change leaves out holding the record as last read.
func (r *Reviews) with(id string, change func(path string, raw map[string]json.RawMessage, rec fullRecord) error, out *ReviewDetail) error {
	root, err := os.OpenRoot(r.c.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	name, err := r.find(root, id)
	if err != nil {
		return err
	}
	path := filepath.Join(r.c.Dir, name)
	unlock, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	raw, rec, err := r.readFull(root, name)
	if err != nil || rec.Receipt.ID != id || !r.bound(rec) {
		// Quarantined, replaced, or bound elsewhere since it was indexed.
		r.mu.Lock()
		if r.byID[id] == name {
			delete(r.byID, id)
			delete(r.files, name)
		}
		r.mu.Unlock()
		if err != nil && !errors.Is(err, errCorrupt) && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return ErrReviewNotFound
	}
	if err := change(path, raw, rec); err != nil {
		return err
	}
	if out != nil {
		if _, rec, err = r.readFull(root, name); err != nil {
			return err
		}
		*out = detail(rec)
	}
	return nil
}

func rewrite(path string, raw map[string]json.RawMessage, key string, value any, reserve int) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	raw[key] = encoded
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	if len(data) > maxReviewRecord-reserve {
		return ErrReviewFull
	}
	return store.WriteAtomic(path, data, 0o600)
}

// Decide records one decision. A decided review cannot be decided again.
func (r *Reviews) Decide(id, decision, by string, at time.Time) (ReviewDetail, error) {
	var out ReviewDetail
	if decision != DecisionAccepted && decision != DecisionDismissed || by == "" {
		return out, ErrReviewInput
	}
	err := r.with(id, func(path string, raw map[string]json.RawMessage, rec fullRecord) error {
		if rec.Review != nil {
			return ErrReviewDecided
		}
		return rewrite(path, raw, "review", ReviewDecision{Decision: decision, By: by, At: at.UTC().Format(time.RFC3339)}, 0)
	}, &out)
	return out, err
}

// AddNote appends a bounded note to a pending review.
func (r *Reviews) AddNote(id, text, by string, at time.Time) (ReviewDetail, error) {
	var out ReviewDetail
	if text == "" || len(text) > maxNoteBytes || !utf8.ValidString(text) || by == "" {
		return out, ErrReviewInput
	}
	err := r.with(id, func(path string, raw map[string]json.RawMessage, rec fullRecord) error {
		if rec.Review != nil {
			return ErrReviewDecided
		}
		if len(rec.Notes) >= maxReviewNotes {
			return ErrReviewFull
		}
		notes := append(rec.Notes, ReviewNote{By: by, At: at.UTC().Format(time.RFC3339), Text: text})
		return rewrite(path, raw, "notes", notes, decisionReserve)
	}, &out)
	return out, err
}
