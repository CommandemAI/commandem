package account

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/safeerr"
	"github.com/CommandemAI/commandem/internal/serverteam"
)

// teams is organizations, invites and the OIDC issuer a self-hosted team
// server can trust. It exists only with Config.EnableTeams.
type teams struct {
	s     *Server
	orgs  *orgs
	keys  *keyring
	codes onceTable[authCode]
	mail  inviteLimits

	mu     sync.Mutex
	audits map[string]*serverteam.AuditLog // org id -> its own audit file
}

func openTeams(s *Server, mux *http.ServeMux) (*teams, error) {
	t := &teams{s: s, codes: onceTable[authCode]{max: 10_000}, audits: map[string]*serverteam.AuditLog{}}
	t.mail.max = 50_000
	var err error
	if t.orgs, err = openOrgs(filepath.Join(s.c.DataDir, "orgs"), s.c.Log); err != nil {
		return nil, err
	}
	t.keys = s.ring
	mux.HandleFunc("GET /.well-known/openid-configuration", t.discovery)
	mux.HandleFunc("GET /oauth/jwks", t.jwks)
	mux.HandleFunc("GET /oauth/authorize", t.authorize)
	mux.HandleFunc("POST /oauth/token", t.token)
	mux.HandleFunc("GET /v1/orgs", s.signedIn(t.list))
	mux.HandleFunc("POST /v1/orgs", s.signedIn(t.create))
	mux.HandleFunc("GET /v1/invites", s.signedIn(t.myInvites))
	mux.HandleFunc("GET /v1/orgs/{org}", s.signedIn(t.show))
	mux.HandleFunc("DELETE /v1/orgs/{org}", s.signedIn(t.deleteOrg))
	mux.HandleFunc("POST /v1/orgs/{org}/invites", s.signedIn(t.invite))
	mux.HandleFunc("DELETE /v1/orgs/{org}/invites/{invite}", s.signedIn(t.revokeInvite))
	mux.HandleFunc("POST /v1/orgs/{org}/invites/{invite}/accept", s.signedIn(t.acceptInvite))
	mux.HandleFunc("PUT /v1/orgs/{org}/members/{account}", s.signedIn(t.setRole))
	mux.HandleFunc("DELETE /v1/orgs/{org}/members/{account}", s.signedIn(t.removeMember))
	mux.HandleFunc("POST /v1/orgs/{org}/clients", s.signedIn(t.addClient))
	mux.HandleFunc("DELETE /v1/orgs/{org}/clients/{client}", s.signedIn(t.removeClient))
	mux.HandleFunc("GET /v1/orgs/{org}/audit", s.signedIn(t.readAudit))
	return t, nil
}

func (t *teams) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, log := range t.audits {
		log.Close()
		delete(t.audits, id)
	}
}

func (t *teams) auditDir(orgID string) string {
	return filepath.Join(t.s.c.DataDir, "audit", "orgs", orgID)
}

// record appends to one organization's own audit file. Only that
// organization's members can cause a line here, so an outsider cannot bury
// its history.
func (t *teams) record(orgID string, e serverteam.AuditEntry) error {
	t.mu.Lock()
	log := t.audits[orgID]
	if log == nil {
		var err error
		if log, err = serverteam.OpenAuditLog(t.auditDir(orgID)); err != nil {
			t.mu.Unlock()
			return err
		}
		t.audits[orgID] = log
	}
	t.mu.Unlock()
	e.Time = stamp(t.s.c.Now())
	return log.Append(e)
}

func (t *teams) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNoOrg), errors.Is(err, errNoInvite):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, errForbidden):
		http.Error(w, safeerr.Clean(errForbidden.Error(), "not allowed"), http.StatusForbidden)
	case errors.Is(err, errLastOwner):
		http.Error(w, safeerr.Clean(errLastOwner.Error(), "an organization always has an Owner"), http.StatusConflict)
	case errors.Is(err, errLimit):
		http.Error(w, "limit reached", http.StatusConflict)
	case errors.Is(err, errRate):
		w.Header().Set("Retry-After", "86400")
		http.Error(w, "too many invites; try again tomorrow", http.StatusTooManyRequests)
	case errors.Is(err, errEmailStale):
		http.Error(w, "sign in with your provider again to confirm this address, then accept", http.StatusConflict)
	case errors.Is(err, errInvalid):
		http.Error(w, "invalid request", http.StatusBadRequest)
	default:
		t.s.logf("organizations: %v", err)
		http.Error(w, "could not save the change", http.StatusServiceUnavailable)
	}
}

// org returns the organization in the path if the caller belongs to it. A
// non-member gets the same 404 as for an id that does not exist.
func (t *teams) org(w http.ResponseWriter, r *http.Request) (*Org, Role, bool) {
	id := r.PathValue("org")
	var o *Org
	if idShape.MatchString(id) {
		o = t.orgs.get(id)
	}
	if o == nil || o.role(who(r).account.ID) == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return nil, "", false
	}
	return o, o.role(who(r).account.ID), true
}

type orgView struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Role    Role         `json:"role"`
	Members []Member     `json:"members,omitempty"`
	Invites []inviteView `json:"invites,omitempty"`
	Clients []clientView `json:"clients,omitempty"`
}

type clientView struct {
	ID           string   `json:"client_id"`
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirect_uris"`
	Secret       string   `json:"client_secret,omitempty"` // shown once, at creation
}

func (t *teams) list(w http.ResponseWriter, r *http.Request) {
	me := who(r).account.ID
	out := []orgView{}
	for _, o := range t.orgs.of(me) {
		out = append(out, orgView{ID: o.ID, Name: o.Name, Role: o.role(me)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "orgs": out})
}

func (t *teams) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !readBody(w, r, &in) {
		return
	}
	name, ok := cleanName(in.Name)
	if !ok {
		t.fail(w, errInvalid)
		return
	}
	c := who(r)
	o, err := t.orgs.create(name, c.account, t.s.c.Now())
	if err != nil {
		t.fail(w, err)
		return
	}
	t.record(o.ID, serverteam.AuditEntry{Actor: c.account.ID, Role: string(RoleOwner), Action: "org.create", Outcome: "ok"})
	writeJSON(w, http.StatusCreated, map[string]any{"schema_version": 1, "org": orgView{ID: o.ID, Name: o.Name, Role: RoleOwner}})
}

func (t *teams) show(w http.ResponseWriter, r *http.Request) {
	o, role, ok := t.org(w, r)
	if !ok {
		return
	}
	view := orgView{ID: o.ID, Name: o.Name, Role: role, Members: o.Members}
	if role.atLeast(RoleAdmin) {
		now := t.s.c.Now()
		for _, inv := range o.Invites {
			if inv.Expiry > now.UnixMilli() {
				view.Invites = append(view.Invites, inviteView{Org: o.ID, ID: inv.ID, Email: inv.Email, Role: inv.Role, ExpiresAt: stamp(time.UnixMilli(inv.Expiry))})
			}
		}
		for _, c := range o.Clients {
			view.Clients = append(view.Clients, clientView{ID: c.ID, Name: c.Name, RedirectURIs: c.RedirectURIs})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "org": view})
}

// edit runs one audited change to the organization in the path.
func (t *teams) edit(w http.ResponseWriter, r *http.Request, action, object string, change func(o *Org, role Role) error) (*Org, bool) {
	c := who(r)
	id := r.PathValue("org")
	if !idShape.MatchString(id) {
		t.fail(w, errNoOrg)
		return nil, false
	}
	var role Role
	o, err := t.orgs.change(id, c.account.ID, t.s.c.Now(), func(o *Org, r Role) error {
		role = r
		return change(o, r)
	})
	if err != nil {
		t.fail(w, err)
		return nil, false
	}
	t.record(id, serverteam.AuditEntry{Actor: c.account.ID, Role: string(role), Action: action, Object: object, Outcome: "ok"})
	return o, true
}

func (t *teams) invite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Role  Role   `json:"role"`
	}
	if !readBody(w, r, &in) {
		return
	}
	email, ok := serverteam.NormalizeEmail(in.Email)
	if !ok || roleRank[in.Role] == 0 {
		t.fail(w, errInvalid)
		return
	}
	now, c := t.s.c.Now(), who(r)
	inv := Invite{ID: newID(), Email: email, Role: in.Role, InvitedBy: c.account.ID, Created: stamp(now), Expiry: now.Add(inviteTTL).UnixMilli()}
	notify := false
	o, ok := t.edit(w, r, "invite.create", inv.ID, func(o *Org, role Role) error {
		// Admins invite Members and Admins. Only an Owner offers Owner.
		if !role.atLeast(RoleAdmin) || (in.Role == RoleOwner && role != RoleOwner) {
			return errForbidden
		}
		kept := o.Invites[:0:0]
		live := false
		for _, old := range o.Invites {
			if old.Email != email { // a new invite replaces an older one to the same address
				kept = append(kept, old)
			} else {
				live = true
			}
		}
		if len(kept) >= maxInvites {
			return errLimit
		}
		// Only a new address is counted and told. Offering again to an
		// address with a live invite changes the invite and sends nothing.
		if !live {
			if !t.mail.allow(o.ID, email, now) {
				return errRate
			}
			notify = true
		}
		o.Invites = append(kept, inv)
		return nil
	})
	if !ok {
		return
	}
	if notify && t.s.c.InviteMailer != nil {
		// The message is a notice only. It carries no secret: the invite is
		// claimed by signing in with the invited address.
		t.s.c.InviteMailer(email, o.Name)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"schema_version": 1,
		"invite": inviteView{Org: o.ID, ID: inv.ID, Email: email, Role: in.Role, ExpiresAt: stamp(time.UnixMilli(inv.Expiry))}})
}

func (t *teams) revokeInvite(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("invite")
	if _, ok := t.edit(w, r, "invite.revoke", id, func(o *Org, role Role) error {
		if !role.atLeast(RoleAdmin) {
			return errForbidden
		}
		kept := o.Invites[:0:0]
		for _, inv := range o.Invites {
			if inv.ID != id {
				kept = append(kept, inv)
			}
		}
		if len(kept) == len(o.Invites) {
			return errNoInvite
		}
		o.Invites = kept
		return nil
	}); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (t *teams) myInvites(w http.ResponseWriter, r *http.Request) {
	emails := []string{}
	for _, e := range who(r).account.Emails {
		emails = append(emails, e.Address)
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "invites": t.orgs.invitesFor(emails, t.s.c.Now())})
}

func (t *teams) acceptInvite(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	orgID, inviteID := r.PathValue("org"), r.PathValue("invite")
	if !idShape.MatchString(orgID) || !idShape.MatchString(inviteID) {
		t.fail(w, errNoInvite)
		return
	}
	o, role, err := t.orgs.accept(orgID, inviteID, c.account, t.s.c.Now())
	if err != nil {
		t.fail(w, err)
		return
	}
	t.record(o.ID, serverteam.AuditEntry{Actor: c.account.ID, Role: string(role), Action: "invite.accept", Object: inviteID, Outcome: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "org": orgView{ID: o.ID, Name: o.Name, Role: role}})
}

func (t *teams) setRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role Role `json:"role"`
	}
	if !readBody(w, r, &in) {
		return
	}
	target := r.PathValue("account")
	if roleRank[in.Role] == 0 {
		t.fail(w, errInvalid)
		return
	}
	if _, ok := t.edit(w, r, "member.role", target+" "+string(in.Role), func(o *Org, role Role) error {
		m := o.member(target)
		if m == nil {
			return errNoOrg
		}
		// Admins manage Members and Admins. Anything that touches an Owner,
		// either way, takes an Owner.
		if !role.atLeast(RoleAdmin) || ((m.Role == RoleOwner || in.Role == RoleOwner) && role != RoleOwner) {
			return errForbidden
		}
		if roleRank[in.Role] < roleRank[m.Role] {
			o.dropInvitesBy(target) // a demoted person's offers lapse with the role
		}
		m.Role = in.Role
		return nil
	}); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (t *teams) removeMember(w http.ResponseWriter, r *http.Request) {
	target, me := r.PathValue("account"), who(r).account.ID
	if _, ok := t.edit(w, r, "member.remove", target, func(o *Org, role Role) error {
		m := o.member(target)
		if m == nil {
			return errNoOrg
		}
		// Anyone may leave. Removing someone else takes an Admin, and
		// removing an Owner takes an Owner.
		if target != me && (!role.atLeast(RoleAdmin) || (m.Role == RoleOwner && role != RoleOwner)) {
			return errForbidden
		}
		kept := o.Members[:0:0]
		for _, member := range o.Members {
			if member.Account != target {
				kept = append(kept, member)
			}
		}
		o.Members = kept
		o.dropInvitesBy(target)
		return nil
	}); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

// httpsRedirect accepts an exact https URL with no fragment or credentials.
func httpsRedirect(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 512 && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == "" && u.RawQuery == ""
}

func (t *teams) addClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string   `json:"name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if !readBody(w, r, &in) {
		return
	}
	name, ok := cleanName(in.Name)
	if !ok || len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > maxRedirectURIs {
		t.fail(w, errInvalid)
		return
	}
	for _, uri := range in.RedirectURIs {
		if !httpsRedirect(uri) {
			t.fail(w, errInvalid)
			return
		}
	}
	secret := randomToken()
	client := Client{ID: newID(), Name: name, RedirectURIs: in.RedirectURIs, SecretHash: hashToken(secret),
		Created: stamp(t.s.c.Now()), CreatedBy: who(r).account.ID}
	if _, ok := t.edit(w, r, "client.create", client.ID, func(o *Org, role Role) error {
		if !role.atLeast(RoleAdmin) {
			return errForbidden
		}
		if len(o.Clients) >= maxClients {
			return errLimit
		}
		o.Clients = append(o.Clients, client)
		return nil
	}); ok {
		writeJSON(w, http.StatusCreated, map[string]any{"schema_version": 1, "issuer": t.s.origin, "org": r.PathValue("org"),
			"client": clientView{ID: client.ID, Name: name, RedirectURIs: client.RedirectURIs, Secret: secret}})
	}
}

func (t *teams) removeClient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("client")
	if _, ok := t.edit(w, r, "client.remove", id, func(o *Org, role Role) error {
		if !role.atLeast(RoleAdmin) {
			return errForbidden
		}
		kept := o.Clients[:0:0]
		for _, c := range o.Clients {
			if c.ID != id {
				kept = append(kept, c)
			}
		}
		if len(kept) == len(o.Clients) {
			return errNoOrg
		}
		o.Clients = kept
		return nil
	}); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (t *teams) drop(orgID, actor string) error {
	if err := t.orgs.remove(orgID); err != nil {
		return err
	}
	t.mu.Lock()
	if log := t.audits[orgID]; log != nil {
		log.Close()
		delete(t.audits, orgID)
	}
	t.mu.Unlock()
	// The organization's audit file goes with it. The operator file keeps
	// one content-free line.
	os.RemoveAll(t.auditDir(orgID))
	return t.s.record(actor, "org.delete", orgID, "ok")
}

func (t *teams) deleteOrg(w http.ResponseWriter, r *http.Request) {
	o, role, ok := t.org(w, r)
	if !ok {
		return
	}
	if role != RoleOwner {
		t.fail(w, errForbidden)
		return
	}
	if err := t.drop(o.ID, who(r).account.ID); err != nil {
		t.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (t *teams) readAudit(w http.ResponseWriter, r *http.Request) {
	o, role, ok := t.org(w, r)
	if !ok {
		return
	}
	if !role.atLeast(RoleAdmin) {
		t.fail(w, errForbidden)
		return
	}
	before := int64(-1)
	if raw := r.URL.Query().Get("before"); raw != "" {
		var err error
		if before, err = strconv.ParseInt(raw, 10, 64); err != nil || before < 0 {
			t.fail(w, errInvalid)
			return
		}
	}
	// Reading makes sure the file exists, so a new organization reads as empty.
	if err := t.record(o.ID, serverteam.AuditEntry{Actor: who(r).account.ID, Role: string(role), Action: "audit.read", Outcome: "ok"}); err != nil {
		t.fail(w, err)
		return
	}
	t.mu.Lock()
	log := t.audits[o.ID]
	t.mu.Unlock()
	entries, next, err := log.Page(maxAuditPage, before)
	if err != nil {
		t.fail(w, errInvalid)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "entries": entries, "next_before": next})
}

// leaveRefusal is the one leaveAll failure written for the person (it names
// their own organization); every other leaveAll error is a store failure and
// stays out of the response.
type leaveRefusal struct{ msg string }

func (e *leaveRefusal) Error() string { return e.msg }

// leaveAll takes a person out of every organization before their account
// is deleted. It refuses while they are the only Owner of an organization
// that has other members; an organization they are alone in is deleted.
func (t *teams) leaveAll(a *Account) error {
	mine := t.orgs.of(a.ID)
	for _, o := range mine {
		if o.role(a.ID) == RoleOwner && o.owners() == 1 && len(o.Members) > 1 {
			return &leaveRefusal{"you are the only Owner of " + o.Name + ": make someone else an Owner or delete the organization first"}
		}
	}
	for _, o := range mine {
		if len(o.Members) == 1 {
			if err := t.drop(o.ID, a.ID); err != nil {
				return err
			}
			continue
		}
		if _, err := t.orgs.change(o.ID, a.ID, t.s.c.Now(), func(o *Org, _ Role) error {
			kept := o.Members[:0:0]
			for _, m := range o.Members {
				if m.Account != a.ID {
					kept = append(kept, m)
				}
			}
			o.Members = kept
			o.dropInvitesBy(a.ID)
			return nil
		}); err != nil {
			return err
		}
		t.record(o.ID, serverteam.AuditEntry{Actor: a.ID, Action: "member.remove", Object: a.ID, Outcome: "ok"})
	}
	return nil
}

// dropInvitesBy removes the pending invites a person made.
func (o *Org) dropInvitesBy(account string) {
	kept := o.Invites[:0:0]
	for _, inv := range o.Invites {
		if inv.InvitedBy != account {
			kept = append(kept, inv)
		}
	}
	o.Invites = kept
}

const (
	maxInviteMailPerAddress = 3  // new invites to one address, across every organization, per day
	maxInvitesPerOrgPerDay  = 50 // new invites an organization makes per day
)

// inviteLimits counts new invites per organization and per address over a
// rolling day, in memory. It bounds how much mail the service's own sending
// name can be made to carry.
type inviteLimits struct {
	mu    sync.Mutex
	max   int
	day   time.Time
	count map[string]int
}

// allow counts one new invite and reports false when either limit is spent.
func (l *inviteLimits) allow(org, address string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.count == nil || now.Sub(l.day) >= 24*time.Hour {
		l.day, l.count = now, map[string]int{}
	}
	orgKey, addrKey := "o:"+org, "a:"+address
	if l.count[orgKey] >= maxInvitesPerOrgPerDay || l.count[addrKey] >= maxInviteMailPerAddress {
		return false
	}
	if len(l.count) >= l.max {
		return false // fail closed rather than grow without bound
	}
	l.count[orgKey]++
	l.count[addrKey]++
	return true
}
