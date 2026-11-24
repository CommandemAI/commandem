package serverteam

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Role is a person's standing on this deployment. Roles are ordered: each
// one includes everything below it.
type Role string

const (
	RoleNone         Role = ""
	RoleViewer       Role = "viewer"
	RoleCollaborator Role = "collaborator"
	RoleApprover     Role = "approver"
	RoleAdmin        Role = "admin"
)

var rank = map[Role]int{RoleNone: 0, RoleViewer: 1, RoleCollaborator: 2, RoleApprover: 3, RoleAdmin: 4}

func (r Role) atLeast(want Role) bool { return rank[r] >= rank[want] }

func validRole(r Role) bool { return r != RoleNone && rank[r] != 0 }

const grantsSchema = 1

type Grant struct {
	Role      Role   `json:"role"`
	GrantedBy string `json:"granted_by"`
	GrantedAt string `json:"granted_at"`
}

type grantsFile struct {
	Schema int              `json:"schema_version"`
	Grants map[string]Grant `json:"grants"`
	// SessionFloor is additive: sessions for the user issued before this
	// time (Unix milliseconds) are refused. Sign-out sets it.
	SessionFloor map[string]int64 `json:"session_floor,omitempty"`
}

// grantStore holds explicit role grants keyed by lowercase email. It is the
// only writer of its file, so the in-memory copy is authoritative and every
// request reads the current role from it.
type grantStore struct {
	mu     sync.RWMutex
	path   string
	admins map[string]bool // from configuration; not editable over HTTP
	data   grantsFile
}

var errConfigAdmin = errors.New("this admin is set in the server configuration and can only be changed there")

func openGrants(dir string, admins []string) (*grantStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	g := &grantStore{path: filepath.Join(dir, "grants.json"), admins: map[string]bool{},
		data: grantsFile{Schema: grantsSchema, Grants: map[string]Grant{}, SessionFloor: map[string]int64{}}}
	for _, a := range admins {
		g.admins[a] = true
	}
	info, err := os.Lstat(g.path)
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	var loaded grantsFile
	data, err := os.ReadFile(g.path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || json.Unmarshal(data, &loaded) != nil || loaded.Schema < 1 {
		// Quarantined and read as empty: every granted role is gone until an
		// admin restores or re-grants. Fewer rights, never more.
		moved, qerr := store.QuarantineCorrupt(g.path)
		if qerr != nil {
			return nil, qerr
		}
		fmt.Fprintf(os.Stderr, "commandem-server: role grants file was unreadable and is quarantined at %s; no granted roles are in effect\n", moved)
		return g, nil
	}
	if loaded.Schema > grantsSchema {
		return nil, fmt.Errorf("role grants file has schema %d, newer than this server understands (%d)", loaded.Schema, grantsSchema)
	}
	for email, grant := range loaded.Grants {
		if validRole(grant.Role) {
			g.data.Grants[email] = grant
		}
	}
	for email, floor := range loaded.SessionFloor {
		g.data.SessionFloor[email] = floor
	}
	return g, nil
}

func (g *grantStore) role(email string) Role {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.admins[email] {
		return RoleAdmin
	}
	return g.data.Grants[email].Role
}

func (g *grantStore) sessionFloor(email string) int64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.data.SessionFloor[email]
}

// save writes next to disk and only then makes it current.
func (g *grantStore) save(next grantsFile) error {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(g.path, data, 0o600); err != nil {
		return err
	}
	g.data = next
	return nil
}

func (g *grantStore) copyLocked() grantsFile {
	next := grantsFile{Schema: grantsSchema, Grants: map[string]Grant{}, SessionFloor: map[string]int64{}}
	for k, v := range g.data.Grants {
		next.Grants[k] = v
	}
	for k, v := range g.data.SessionFloor {
		next.SessionFloor[k] = v
	}
	return next
}

func (g *grantStore) set(email string, role Role, by string, at time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.admins[email] {
		return errConfigAdmin
	}
	next := g.copyLocked()
	next.Grants[email] = Grant{Role: role, GrantedBy: by, GrantedAt: stamp(at)}
	return g.save(next)
}

// revoke removes the grant. It reports whether one existed.
func (g *grantStore) revoke(email string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.admins[email] {
		return false, errConfigAdmin
	}
	if _, ok := g.data.Grants[email]; !ok {
		return false, nil
	}
	next := g.copyLocked()
	delete(next.Grants, email)
	return true, g.save(next)
}

// endSessions refuses every session for email issued before now. Floors
// older than the longest session are dropped, so the map stays bounded.
func (g *grantStore) endSessions(email string, now time.Time, ttl time.Duration) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	next := g.copyLocked()
	for user, floor := range next.SessionFloor {
		if floor < now.Add(-ttl).UnixMilli() {
			delete(next.SessionFloor, user)
		}
	}
	next.SessionFloor[email] = now.UnixMilli()
	return g.save(next)
}

type grantRow struct {
	Email     string `json:"email"`
	Role      Role   `json:"role"`
	GrantedBy string `json:"granted_by,omitempty"`
	GrantedAt string `json:"granted_at,omitempty"`
	Source    string `json:"source"`
}

func (g *grantStore) list() []grantRow {
	g.mu.RLock()
	defer g.mu.RUnlock()
	rows := []grantRow{}
	for email := range g.admins {
		rows = append(rows, grantRow{Email: email, Role: RoleAdmin, Source: "config"})
	}
	for email, grant := range g.data.Grants {
		if !g.admins[email] {
			rows = append(rows, grantRow{Email: email, Role: grant.Role, GrantedBy: grant.GrantedBy, GrantedAt: grant.GrantedAt, Source: "grant"})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Email < rows[j].Email })
	return rows
}
