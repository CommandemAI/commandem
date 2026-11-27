package serverteam

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Shared workspaces on the team server. The server keeps routing metadata
// only (design 4.7): random workspace and slot ids, member emails, and who
// added what when. Workspace and slot names live encrypted in the roster
// (a later part), so nothing here can hold one. Rosters, key packets and
// boards are opaque blobs the server never reads beyond their envelopes.

const (
	workspaceSchema = 1
	workspaceFile   = "workspace.json"
	maxWorkspaces   = 200
	maxMembers      = 100
	maxSlots        = 100
)

// workspaceID and slotID are 32 lowercase hex characters (16 random bytes).
// The shape is checked before an id reaches the file system.
var workspaceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type workspaceMember struct {
	AddedBy string `json:"added_by"`
	AddedAt string `json:"added_at"`
}

type workspaceSlot struct {
	ID        string `json:"id"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
}

// workspaceRecord is the one file per workspace. Fields are additive; a
// reader keeps what it knows and a writer refuses a newer schema.
type workspaceRecord struct {
	Schema    int                        `json:"schema_version"`
	ID        string                     `json:"id"`
	CreatedBy string                     `json:"created_by"`
	CreatedAt string                     `json:"created_at"`
	Members   map[string]workspaceMember `json:"members"`
	Slots     []workspaceSlot            `json:"slots"`
	// Removed holds each removed member's email and removal time. Removal
	// also freezes the member's boards in the workspace (objects.go).
	Removed map[string]string `json:"removed,omitempty"`
}

func (r workspaceRecord) clone() workspaceRecord {
	c := r
	c.Members = make(map[string]workspaceMember, len(r.Members))
	for k, v := range r.Members {
		c.Members[k] = v
	}
	c.Slots = append([]workspaceSlot(nil), r.Slots...)
	if r.Removed != nil {
		c.Removed = make(map[string]string, len(r.Removed))
		for k, v := range r.Removed {
			c.Removed[k] = v
		}
	}
	return c
}

var (
	errWorkspaceNotFound = &statusError{http.StatusNotFound, "workspace not found"}
	errWorkspaceFull     = &statusError{http.StatusInsufficientStorage, "workspace limit reached"}
	errLastManager       = &statusError{http.StatusConflict, "a workspace must keep at least one member who can manage it"}
)

// statusError is a refusal with the HTTP status it maps to.
type statusError struct {
	status int
	msg    string
}

func (e *statusError) Error() string { return e.msg }

type workspaceStore struct {
	mu   sync.RWMutex
	dir  string
	recs map[string]*workspaceRecord
}

// openWorkspaces loads every workspace under dir. A file that does not parse
// is quarantined and that workspace reads as absent; a file stamped with a
// newer schema is left untouched and not served. Either way the others load,
// and each problem is returned in notes for the operator log.
func openWorkspaces(dir string) (*workspaceStore, []string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	w := &workspaceStore{dir: dir, recs: map[string]*workspaceRecord{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var notes []string
	for _, entry := range entries {
		if !entry.IsDir() || !workspaceID.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name(), workspaceFile)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		var rec workspaceRecord
		if json.Unmarshal(data, &rec) != nil || rec.Schema < 1 || rec.ID != entry.Name() {
			moved, qerr := store.QuarantineCorrupt(path)
			if qerr != nil {
				return nil, nil, qerr
			}
			notes = append(notes, fmt.Sprintf("workspace file for %s was unreadable and is quarantined at %s; it is not served", entry.Name(), moved))
			continue
		}
		if rec.Schema > workspaceSchema {
			notes = append(notes, fmt.Sprintf("workspace %s has schema %d, newer than this server understands (%d); it is left untouched and not served", entry.Name(), rec.Schema, workspaceSchema))
			continue
		}
		if rec.Members == nil {
			rec.Members = map[string]workspaceMember{}
		}
		w.recs[rec.ID] = &rec
	}
	return w, notes, nil
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

// save writes rec; the caller holds mu.
func (w *workspaceStore) save(rec *workspaceRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(w.dir, rec.ID), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(w.dir, rec.ID, workspaceFile), append(data, '\n'), 0o600)
}

// mutate applies change to a copy of the record and keeps it only if the
// write succeeds, so memory never runs ahead of disk.
func (w *workspaceStore) mutate(id string, change func(*workspaceRecord) error) (workspaceRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cur, ok := w.recs[id]
	if !ok {
		return workspaceRecord{}, errWorkspaceNotFound
	}
	next := cur.clone()
	if err := change(&next); err != nil {
		return workspaceRecord{}, err
	}
	if err := w.save(&next); err != nil {
		return workspaceRecord{}, err
	}
	w.recs[id] = &next
	return next.clone(), nil
}

func (w *workspaceStore) create(by string, now time.Time) (workspaceRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.recs) >= maxWorkspaces {
		return workspaceRecord{}, errWorkspaceFull
	}
	rec := &workspaceRecord{Schema: workspaceSchema, ID: newID(), CreatedBy: by, CreatedAt: stamp(now),
		Members: map[string]workspaceMember{by: {AddedBy: by, AddedAt: stamp(now)}}, Slots: []workspaceSlot{}}
	if err := w.save(rec); err != nil {
		return workspaceRecord{}, err
	}
	w.recs[rec.ID] = rec
	return rec.clone(), nil
}

// get returns the workspace only to one of its members; a missing id and a
// workspace the caller is not in are the same error.
func (w *workspaceStore) get(id, email string) (workspaceRecord, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	rec, ok := w.recs[id]
	if !ok {
		return workspaceRecord{}, errWorkspaceNotFound
	}
	if _, member := rec.Members[email]; !member {
		return workspaceRecord{}, errWorkspaceNotFound
	}
	return rec.clone(), nil
}

func (w *workspaceStore) listFor(email string) []workspaceRecord {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := []workspaceRecord{}
	for _, rec := range w.recs {
		if _, member := rec.Members[email]; member {
			out = append(out, rec.clone())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (w *workspaceStore) addMember(id, email, by string, now time.Time) (workspaceRecord, error) {
	return w.mutate(id, func(rec *workspaceRecord) error {
		if _, ok := rec.Members[email]; ok {
			return nil
		}
		if len(rec.Members) >= maxMembers {
			return errWorkspaceFull
		}
		rec.Members[email] = workspaceMember{AddedBy: by, AddedAt: stamp(now)}
		delete(rec.Removed, email)
		return nil
	})
}

// removeMember refuses to remove the last member who can manage the
// workspace (manages reports the server role the route needs), so no
// workspace is left that nobody can change.
func (w *workspaceStore) removeMember(id, email string, now time.Time, manages func(string) bool) (workspaceRecord, error) {
	return w.mutate(id, func(rec *workspaceRecord) error {
		if _, ok := rec.Members[email]; !ok {
			return nil
		}
		if manages(email) {
			others := false
			for other := range rec.Members {
				others = others || (other != email && manages(other))
			}
			if !others {
				return errLastManager
			}
		}
		delete(rec.Members, email)
		if rec.Removed == nil {
			rec.Removed = map[string]string{}
		}
		rec.Removed[email] = stamp(now)
		return nil
	})
}

func (w *workspaceStore) addSlot(id, by string, now time.Time) (workspaceSlot, error) {
	var slot workspaceSlot
	_, err := w.mutate(id, func(rec *workspaceRecord) error {
		if len(rec.Slots) >= maxSlots {
			return errWorkspaceFull
		}
		slot = workspaceSlot{ID: newID(), CreatedBy: by, CreatedAt: stamp(now)}
		rec.Slots = append(rec.Slots, slot)
		return nil
	})
	return slot, err
}

// workspaceView is what a member sees. No names: the server does not have any.
type workspaceView struct {
	ID        string          `json:"id"`
	CreatedAt string          `json:"created_at"`
	Members   []string        `json:"members"`
	Slots     []workspaceSlot `json:"slots"`
	Removed   []removedMember `json:"removed,omitempty"`
}

type removedMember struct {
	Email     string `json:"email"`
	RemovedAt string `json:"removed_at"`
}

func viewOf(rec workspaceRecord) workspaceView {
	v := workspaceView{ID: rec.ID, CreatedAt: rec.CreatedAt, Members: []string{}, Slots: rec.Slots}
	if v.Slots == nil {
		v.Slots = []workspaceSlot{}
	}
	for email := range rec.Members {
		v.Members = append(v.Members, email)
	}
	sort.Strings(v.Members)
	for email, at := range rec.Removed {
		v.Removed = append(v.Removed, removedMember{email, at})
	}
	sort.Slice(v.Removed, func(i, j int) bool { return v.Removed[i].Email < v.Removed[j].Email })
	return v
}

// memberOf is the membership rule shared by the session and device paths
// (dual, deviceSigned): the workspace must exist and email be
// a member, and every other case is the same missing-workspace error.
func (s *Server) memberOf(route, id, email string) (workspaceRecord, error) {
	switch {
	case !workspaceID.MatchString(id):
		return workspaceRecord{}, errWorkspaceNotFound
	case s.dropMembershipCheck == route:
		// Test-only: the matrix test proves it notices a missing check.
		s.workspaces.mu.RLock()
		defer s.workspaces.mu.RUnlock()
		if cur, ok := s.workspaces.recs[id]; ok {
			return cur.clone(), nil
		}
		return workspaceRecord{}, errWorkspaceNotFound
	default:
		return s.workspaces.get(id, email)
	}
}

func workspaceError(w http.ResponseWriter, err error) {
	var se *statusError
	if errors.As(err, &se) {
		http.Error(w, se.msg, se.status)
		return
	}
	http.Error(w, "could not update the workspace", http.StatusServiceUnavailable)
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct{}
	if !readBody(w, r, &body) {
		return
	}
	var rec workspaceRecord
	if s.audited(w, r, "workspace.create", "", func() (err error) {
		rec, err = s.workspaces.create(who(r).session.Email, s.c.Now())
		return err
	}) {
		writeJSON(w, http.StatusCreated, viewOf(rec))
	}
}

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	views := []workspaceView{}
	for _, rec := range s.workspaces.listFor(who(r).session.Email) {
		views = append(views, viewOf(rec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": views})
}

func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request, rec workspaceRecord) {
	writeJSON(w, http.StatusOK, viewOf(rec))
}

func (s *Server) addWorkspaceMember(w http.ResponseWriter, r *http.Request, rec workspaceRecord) {
	email, ok := NormalizeEmail(r.PathValue("email"))
	if !ok {
		http.Error(w, "expected an email", http.StatusBadRequest)
		return
	}
	if r.ContentLength != 0 {
		io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxActionBody))
	}
	if s.audited(w, r, "workspace.member.add", rec.ID+" "+email, func() error {
		_, err := s.workspaces.addMember(rec.ID, email, who(r).session.Email, s.c.Now())
		return err
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) removeWorkspaceMember(w http.ResponseWriter, r *http.Request, rec workspaceRecord) {
	email, ok := NormalizeEmail(r.PathValue("email"))
	if !ok {
		http.Error(w, "expected an email", http.StatusBadRequest)
		return
	}
	var frozen []frozenBoard
	ok = s.audited(w, r, "workspace.member.remove", rec.ID+" "+email, func() error {
		now := s.c.Now()
		if _, err := s.workspaces.removeMember(rec.ID, email, now, func(m string) bool { return s.grants.role(m).atLeast(RoleAdmin) }); err != nil {
			return err
		}
		// Their boards here freeze: kept, never deleted (design 3.4, Q5).
		// Their devices stop reaching this workspace through the membership
		// rule; the devices themselves may still serve other workspaces.
		var err error
		frozen, err = s.objects.freezeMember(rec.ID, email, now)
		return err
	})
	s.auditFrozen(r, frozen)
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) createSlot(w http.ResponseWriter, r *http.Request, rec workspaceRecord) {
	var body struct{}
	if !readBody(w, r, &body) {
		return
	}
	var slot workspaceSlot
	if s.audited(w, r, "slot.create", rec.ID, func() (err error) {
		slot, err = s.workspaces.addSlot(rec.ID, who(r).session.Email, s.c.Now())
		return err
	}) {
		writeJSON(w, http.StatusCreated, slot)
	}
}
