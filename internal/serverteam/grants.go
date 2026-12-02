package serverteam

import (
	"bytes"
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
	// Subjects is additive: the issuer's "sub" for each email that holds a
	// role, recorded at that person's first sign-in. An email is a name the
	// issuer can hand to someone else; the subject is the account itself.
	Subjects map[string]string `json:"subjects,omitempty"`
	// DeviceSubjectsBackfilled is additive: set once the one-time migration
	// that ties devices confirmed before devices carried a subject has run.
	// Absent means it has not; a file stamped with a newer schema is never
	// rewritten, so a downgrade cannot lose it.
	DeviceSubjectsBackfilled bool `json:"device_subjects_backfilled,omitempty"`
}

// grantStore holds explicit role grants keyed by lowercase email. It is the
// only writer of its file, so the in-memory copy is authoritative and every
// request reads the current role from it.
type grantStore struct {
	mu     sync.RWMutex
	path   string
	admins map[string]bool // from configuration; not editable over HTTP
	data   grantsFile
	// disk is the file content this process last read or wrote (nil: no
	// file). save refuses when the file no longer matches, which means
	// another process wrote it: the single-instance lock is the main guard,
	// and this catches a volume where that lock does not work.
	disk []byte
	// dropped lists the emails whose subject binding was discarded at load
	// because the role it protected is gone. Devices confirmed under such a
	// binding must end with it (see New).
	dropped []string
}

var errConfigAdmin = errors.New("this admin is set in the server configuration and can only be changed there")

// errGrantsChanged is returned instead of overwriting another writer's file.
var errGrantsChanged = errors.New("role grants file changed on disk since this server read it: another instance is writing the same data directory. Nothing was written; run one instance and restart this one")

// errSubject marks a sign-in by a different issuer account than the one the
// role is bound to.
var errSubject = errors.New("this email's role is bound to a different account at the issuer")

func openGrants(dir string, admins []string) (*grantStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	g := &grantStore{path: filepath.Join(dir, "grants.json"), admins: map[string]bool{},
		data: grantsFile{Schema: grantsSchema, Grants: map[string]Grant{}, SessionFloor: map[string]int64{}, Subjects: map[string]string{}}}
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
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		// Wrong permissions are an operator mistake on a file that may be
		// perfectly good, so the server stops and says so. Quarantining here
		// would silently drop every role and every sign-out.
		return nil, fmt.Errorf("%s has mode %04o and must be a regular file with mode 0600; fix it with: chmod 600 %s (and chmod 700 its directory). Refusing to start rather than set every granted role aside",
			g.path, info.Mode().Perm(), g.path)
	}
	if json.Unmarshal(data, &loaded) != nil || loaded.Schema < 1 {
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
	for email, subject := range loaded.Subjects {
		// A binding lives only as long as the role it protects.
		if _, granted := g.data.Grants[email]; (granted || g.admins[email]) && subject != "" {
			g.data.Subjects[email] = subject
		} else if subject != "" {
			g.dropped = append(g.dropped, email)
		}
	}
	g.data.DeviceSubjectsBackfilled = loaded.DeviceSubjectsBackfilled
	g.disk = data
	return g, nil
}

// deviceBackfillDone reports whether the device-subject migration has run.
func (g *grantStore) deviceBackfillDone() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.data.DeviceSubjectsBackfilled
}

// markDeviceBackfill records that the migration ran.
func (g *grantStore) markDeviceBackfill() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	next := g.copyLocked()
	next.DeviceSubjectsBackfilled = true
	return g.save(next)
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
	current, err := os.ReadFile(g.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !bytes.Equal(current, g.disk) || (err == nil) != (g.disk != nil) {
		return errGrantsChanged
	}
	if err := store.WriteAtomic(g.path, data, 0o600); err != nil {
		return err
	}
	g.data, g.disk = next, data
	return nil
}

func (g *grantStore) copyLocked() grantsFile {
	next := grantsFile{Schema: grantsSchema, Grants: map[string]Grant{}, SessionFloor: map[string]int64{}, Subjects: map[string]string{},
		DeviceSubjectsBackfilled: g.data.DeviceSubjectsBackfilled}
	for k, v := range g.data.Subjects {
		next.Subjects[k] = v
	}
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
	if _, had := next.Grants[email]; !had {
		// A session that predates the grant never proved which account holds
		// the address, so it is refused and its owner signs in again, which
		// binds the role to that account.
		if at.UnixMilli() > next.SessionFloor[email] {
			next.SessionFloor[email] = at.UnixMilli()
		}
	}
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
	// The binding goes with the grant, so a later grant to this email binds
	// to whoever signs in first after it. That is how an Admin resets one.
	delete(next.Subjects, email)
	return true, g.save(next)
}

// subject returns the issuer account email's role is bound to, or "".
func (g *grantStore) subject(email string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.data.Subjects[email]
}

// bindSubject is called at sign-in. An email that holds a role is bound to
// the first subject that signs in with it; a later sign-in with another
// subject gets errSubject. An email with no role is not recorded.
func (g *grantStore) bindSubject(email, subject string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if bound := g.data.Subjects[email]; bound != "" {
		if bound != subject {
			return errSubject
		}
		return nil
	}
	if _, granted := g.data.Grants[email]; !granted && !g.admins[email] {
		return nil
	}
	next := g.copyLocked()
	next.Subjects[email] = subject
	return g.save(next)
}

// bindSession is the use-time half of bindSubject: it checks and, for an
// email that holds a role and is not yet bound, records the session's subject.
func (g *grantStore) bindSession(email, subject string) error {
	g.mu.RLock()
	bound, granted := g.data.Subjects[email], g.admins[email]
	if _, ok := g.data.Grants[email]; ok {
		granted = true
	}
	g.mu.RUnlock()
	switch {
	case bound != "" && bound != subject:
		return errSubject
	case bound != "" || !granted:
		return nil
	}
	return g.bindSubject(email, subject)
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
