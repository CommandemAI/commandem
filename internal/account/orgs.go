package account

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Role is a person's standing in an organization. Roles are ordered: each
// one includes everything below it.
type Role string

const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
	RoleOwner  Role = "owner"
)

var roleRank = map[Role]int{RoleMember: 1, RoleAdmin: 2, RoleOwner: 3}

func (r Role) atLeast(want Role) bool { return roleRank[r] >= roleRank[want] }

const (
	maxOrgsPerAccount = 10
	maxMembers        = 500
	maxInvites        = 100
	maxClients        = 10
	maxRedirectURIs   = 5
	inviteTTL         = 7 * 24 * time.Hour
)

// Member ties an account to an organization. Email is the verified address
// the person joined with; it is shown to other members and sent to the
// organization's team servers.
type Member struct {
	Account string `json:"account"`
	Role    Role   `json:"role"`
	Email   string `json:"email"`
	AddedAt string `json:"added_at"`
	AddedBy string `json:"added_by"`
}

// Invite is an offer of a role to an email address. It carries no secret:
// only a signed-in account that holds that verified email can accept it.
type Invite struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Role      Role   `json:"role"`
	InvitedBy string `json:"invited_by"`
	Created   string `json:"created"`
	Expiry    int64  `json:"exp"` // Unix milliseconds
}

// Client is a team server registered to sign people in through this
// service. Only the SHA-256 of its secret is stored.
type Client struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirect_uris"`
	SecretHash   string   `json:"secret_hash"`
	Created      string   `json:"created"`
	CreatedBy    string   `json:"created_by"`
}

// Org is one organization. One file per organization.
type Org struct {
	Schema  int      `json:"schema_version"`
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Created string   `json:"created"`
	Members []Member `json:"members"`
	Invites []Invite `json:"invites,omitempty"`
	Clients []Client `json:"clients,omitempty"`
}

func (o *Org) clone() *Org {
	c := *o
	c.Members = append([]Member(nil), o.Members...)
	c.Invites = append([]Invite(nil), o.Invites...)
	c.Clients = append([]Client(nil), o.Clients...)
	return &c
}

func (o *Org) member(account string) *Member {
	for i := range o.Members {
		if o.Members[i].Account == account {
			return &o.Members[i]
		}
	}
	return nil
}

func (o *Org) role(account string) Role {
	if m := o.member(account); m != nil {
		return m.Role
	}
	return ""
}

func (o *Org) owners() int {
	n := 0
	for _, m := range o.Members {
		if m.Role == RoleOwner {
			n++
		}
	}
	return n
}

func (o *Org) client(id string) *Client {
	for i := range o.Clients {
		if o.Clients[i].ID == id {
			return &o.Clients[i]
		}
	}
	return nil
}

var (
	errNoOrg      = errors.New("no such organization")
	errForbidden  = errors.New("your role does not allow this")
	errLastOwner  = errors.New("an organization always has an Owner: make someone else an Owner first, or delete the organization")
	errLimit      = errors.New("limit reached")
	errInvalid    = errors.New("invalid request")
	errRate       = errors.New("too many invites")
	errEmailStale = errors.New("this address needs a fresh sign-in to confirm")
	errNoInvite   = errors.New("no such invite")
)

// orgs is the organization store: the same single-writer shape as accounts.
type orgs struct {
	mu      sync.RWMutex
	dir     string
	byID    map[string]*Org
	members map[string]map[string]bool // account id -> org ids
	clients map[string]string          // client id -> org id
}

func openOrgs(dir string, log io.Writer) (*orgs, error) {
	s := &orgs{dir: dir, byID: map[string]*Org{}, members: map[string]map[string]bool{}, clients: map[string]string{}}
	err := loadDir(dir, log, func(id string, data []byte) (int, bool) {
		var o Org
		if json.Unmarshal(data, &o) != nil || o.Schema < 1 || o.ID != id {
			return 0, false
		}
		if o.Schema > stateSchema {
			return o.Schema, true
		}
		for _, m := range o.Members {
			if roleRank[m.Role] == 0 {
				return o.Schema, false
			}
		}
		s.index(&o)
		return o.Schema, true
	})
	return s, err
}

func (s *orgs) index(o *Org) {
	s.byID[o.ID] = o
	for _, m := range o.Members {
		if s.members[m.Account] == nil {
			s.members[m.Account] = map[string]bool{}
		}
		s.members[m.Account][o.ID] = true
	}
	for _, c := range o.Clients {
		s.clients[c.ID] = o.ID
	}
}

func (s *orgs) unindex(o *Org) {
	delete(s.byID, o.ID)
	for _, m := range o.Members {
		delete(s.members[m.Account], o.ID)
	}
	for _, c := range o.Clients {
		delete(s.clients, c.ID)
	}
}

func (s *orgs) commit(old, next *Org) error {
	next.Schema = stateSchema
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(filepath.Join(s.dir, next.ID+".json"), data, 0o600); err != nil {
		return err
	}
	if old != nil {
		s.unindex(old)
	}
	s.index(next)
	return nil
}

func (s *orgs) get(id string) *Org {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if o := s.byID[id]; o != nil {
		return o.clone()
	}
	return nil
}

// of returns the organizations account belongs to, by name.
func (s *orgs) of(account string) []*Org {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []*Org{}
	for id := range s.members[account] {
		out = append(out, s.byID[id].clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name+out[i].ID < out[j].Name+out[j].ID })
	return out
}

// byClient returns the organization a client is registered to.
func (s *orgs) byClient(clientID string) *Org {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if o := s.byID[s.clients[clientID]]; o != nil {
		return o.clone()
	}
	return nil
}

// invitesFor lists the live invites addressed to any of the emails.
func (s *orgs) invitesFor(emails []string, now time.Time) []inviteView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []inviteView{}
	for _, o := range s.byID {
		for _, inv := range o.Invites {
			for _, email := range emails {
				if inv.Email == email && inv.Expiry > now.UnixMilli() {
					out = append(out, inviteView{Org: o.ID, OrgName: o.Name, ID: inv.ID, Email: inv.Email, Role: inv.Role, ExpiresAt: stamp(time.UnixMilli(inv.Expiry))})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type inviteView struct {
	Org       string `json:"org"`
	OrgName   string `json:"org_name,omitempty"`
	ID        string `json:"id"`
	Email     string `json:"email"`
	Role      Role   `json:"role"`
	ExpiresAt string `json:"expires_at"`
}

func cleanName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return name, name != "" && len(name) <= 80
}

func (s *orgs) create(name string, owner *Account, now time.Time) (*Org, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.members[owner.ID]) >= maxOrgsPerAccount {
		return nil, errLimit
	}
	next := &Org{ID: newID(), Name: name, Created: stamp(now),
		Members: []Member{{Account: owner.ID, Role: RoleOwner, Email: owner.PrimaryEmail(), AddedAt: stamp(now), AddedBy: owner.ID}}}
	if err := s.commit(nil, next); err != nil {
		return nil, err
	}
	return next.clone(), nil
}

// change applies edit to a copy of the organization and commits it. edit
// sees the caller's current role, read under the same lock as the write, so
// a role check and the change it guards cannot be split by a removal.
func (s *orgs) change(orgID, actor string, now time.Time, edit func(o *Org, role Role) error) (*Org, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[orgID]
	if existing == nil || existing.role(actor) == "" {
		// A non-member learns nothing: the same answer as a missing id.
		return nil, errNoOrg
	}
	next := existing.clone()
	live := next.Invites[:0]
	for _, inv := range next.Invites {
		if inv.Expiry > now.UnixMilli() {
			live = append(live, inv)
		}
	}
	next.Invites = live
	if err := edit(next, existing.role(actor)); err != nil {
		return nil, err
	}
	if next.owners() == 0 {
		return nil, errLastOwner
	}
	if err := s.commit(existing, next); err != nil {
		return nil, err
	}
	return next.clone(), nil
}

// accept turns an invite into a membership. It is the one change a
// non-member makes, and only for an email their account holds.
func (s *orgs) accept(orgID, inviteID string, a *Account, now time.Time) (*Org, Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[orgID]
	if existing == nil {
		return nil, "", errNoInvite
	}
	next := existing.clone()
	var found *Invite
	kept := next.Invites[:0:0]
	for i, inv := range next.Invites {
		if inv.ID == inviteID && inv.Expiry > now.UnixMilli() && a.hasEmail(inv.Email) {
			found = &existing.Invites[i]
			continue
		}
		kept = append(kept, inv)
	}
	if found == nil {
		// Wrong email, expired, revoked and unknown all read the same.
		return nil, "", errNoInvite
	}
	// The invite stands only while the person who made it could still make
	// it: removing or demoting an inviter must not leave a way back in.
	if inviter := existing.role(found.InvitedBy); !inviter.atLeast(RoleAdmin) || (found.Role == RoleOwner && inviter != RoleOwner) {
		return nil, "", errNoInvite
	}
	// A provider must have vouched for the address recently, not just once.
	if !a.freshEmail(found.Email, now) {
		return nil, "", errEmailStale
	}
	next.Invites = kept
	if m := next.member(a.ID); m != nil {
		// Already a member: the invite is used up and never lowers a role.
		if !m.Role.atLeast(found.Role) {
			m.Role = found.Role
		}
	} else {
		if len(next.Members) >= maxMembers || len(s.members[a.ID]) >= maxOrgsPerAccount {
			return nil, "", errLimit
		}
		next.Members = append(next.Members, Member{Account: a.ID, Role: found.Role, Email: found.Email, AddedAt: stamp(now), AddedBy: found.InvitedBy})
	}
	if err := s.commit(existing, next); err != nil {
		return nil, "", err
	}
	return next.clone(), next.role(a.ID), nil
}

func (s *orgs) remove(orgID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[orgID]
	if existing == nil {
		return errNoOrg
	}
	if err := os.Remove(filepath.Join(s.dir, orgID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.unindex(existing)
	return nil
}
