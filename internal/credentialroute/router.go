// Package credentialroute routes references through exact project grants. It
// stores no credential values and is not an OS boundary against the same user.
package credentialroute

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Grant binds one exact project directory. Agents, ExpiresAt and RunID are
// additive (schema 2): a grant without them keeps its original meaning, any
// agent and no expiry.
type Grant struct {
	Project   string   `json:"project"`
	Root      string   `json:"root"`
	Agents    []string `json:"agents,omitempty"`
	ExpiresAt string   `json:"expires_at,omitempty"`
	RunID     string   `json:"run_id,omitempty"`
}
type Route struct {
	Name      string  `json:"name"`
	Reference string  `json:"reference"`
	Grants    []Grant `json:"grants"`
	// Presence is "" or "required". Required routes are read only through the
	// Touch ID helper and never in an unattended run.
	Presence string `json:"presence,omitempty"`
}
type database struct {
	SchemaVersion int     `json:"schema_version"`
	Routes        []Route `json:"routes"`
}
type Access struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Reference string    `json:"reference"`
	Project   string    `json:"project"`
	Root      string    `json:"working_directory"`
	Status    string    `json:"status"`
	At        time.Time `json:"at"`
	Reason    string    `json:"reason"`
	Agent     string    `json:"agent,omitempty"`
	RunID     string    `json:"run_id,omitempty"`
}

// Store reads and writes the reference store. Every hook is optional; the zero
// value of each uses production behavior.
type Store struct {
	Root string
	Read func(context.Context, string) (string, error)
	// ReadPresence reads a presence-required reference (Touch ID helper).
	ReadPresence func(context.Context, string) (string, error)
	// Now is the clock used for grant expiry; tests inject one.
	Now func() time.Time
	// Unattended overrides the environment check for unattended runs.
	Unattended func() bool
}

const (
	schemaV1       = 1
	schemaV2       = 2
	PresenceNone   = ""
	PresenceNeeded = "required"
)

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// IsUnattended reports whether this process is an unattended agent run or a
// plugin, where a human cannot answer a presence prompt.
func (s Store) IsUnattended() bool {
	if s.Unattended != nil {
		return s.Unattended()
	}
	return os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1"
}

func Default() Store { return Store{Root: support.Path("credential-routes"), Read: ReadReference} }

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var uuidPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func ValidateReference(ref string) error {
	invalid := errors.New("use a Keychain account, exact Bitwarden item UUID, or op://vault/item/field reference; never a secret value")
	redacted, _ := secrets.Redact(ref)
	if len(ref) > 512 || strings.ContainsAny(ref, "\x00\r\n") || redacted != ref {
		return invalid
	}
	switch {
	case strings.HasPrefix(ref, "keychain:"):
		item := strings.TrimPrefix(ref, "keychain:")
		if strings.TrimSpace(item) == "" || strings.HasPrefix(item, "-") {
			return invalid
		}
	case strings.HasPrefix(ref, "bitwarden:"):
		if !uuidPattern.MatchString(strings.TrimPrefix(ref, "bitwarden:")) {
			return invalid
		}
	case strings.HasPrefix(ref, "op://"):
		u, e := url.Parse(ref)
		if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return invalid
		}
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		if len(parts) < 2 || len(parts) > 3 {
			return invalid
		}
		for _, p := range parts {
			if p == "" || p == "." || p == ".." {
				return invalid
			}
		}
	default:
		return invalid
	}
	return nil
}
func (s Store) readDB() (database, error) {
	d := database{SchemaVersion: 1, Routes: []Route{}}
	p := filepath.Join(s.Root, "routes.json")
	st, e := os.Lstat(p)
	if errors.Is(e, os.ErrNotExist) {
		return d, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > 1<<20 {
		return d, errors.New("credential reference store unavailable")
	}
	f, e := os.Open(p)
	if e != nil {
		return d, errors.New("credential reference store unavailable")
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return d, errors.New("credential store changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return d, errors.New("credential reference store exceeds bound")
	}
	// A file stamped newer than this build knows is refused before any parse
	// of its fields, so no writer can rewrite it and drop what it cannot see.
	var stamp struct {
		SchemaVersion int `json:"schema_version"`
	}
	if json.Unmarshal(b, &stamp) == nil && stamp.SchemaVersion > schemaV2 {
		return d, errors.New("credential reference store was written by a newer Commandem; update before changing it")
	}
	decoder := json.NewDecoder(strings.NewReader(string(b)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || (d.SchemaVersion != schemaV1 && d.SchemaVersion != schemaV2) || len(d.Routes) > 256 {
		return d, errors.New("unsupported or invalid credential reference store")
	}
	seen := map[string]bool{}
	for _, r := range d.Routes {
		if !namePattern.MatchString(r.Name) || ValidateReference(r.Reference) != nil || seen[r.Name] || len(r.Grants) > 256 || validPresence(r) != nil {
			return d, errors.New("invalid credential route")
		}
		for _, g := range r.Grants {
			if validGrantFields(g) != nil {
				return d, errors.New("invalid credential route")
			}
		}
		seen[r.Name] = true
	}
	return d, nil
}
func (s Store) save(d database) error {
	// Stay on schema 1 until a route uses an additive field, so an older build
	// keeps reading files that never needed the new fields.
	d.SchemaVersion = schemaV1
	for _, r := range d.Routes {
		if r.Presence != "" {
			d.SchemaVersion = schemaV2
		}
		for _, g := range r.Grants {
			if len(g.Agents) > 0 || g.ExpiresAt != "" || g.RunID != "" {
				d.SchemaVersion = schemaV2
			}
		}
	}
	b, e := json.MarshalIndent(d, "", "  ")
	if e != nil || len(b) > 1<<20 {
		return errors.New("credential reference store exceeds bound")
	}
	return store.WriteAtomic(filepath.Join(s.Root, "routes.json"), b, 0600)
}
func (s Store) List() ([]Route, error) {
	d, e := s.readDB()
	if e != nil {
		return nil, e
	}
	return d.Routes, nil
}
func (s Store) mutate(fn func(*database) error) error {
	if e := os.MkdirAll(s.Root, 0700); e != nil {
		return errors.New("credential state unavailable")
	}
	info, e := os.Lstat(s.Root)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("credential state must be a private real directory")
	}
	release, e := store.Lock(filepath.Join(s.Root, "routes.json"))
	if e != nil {
		return errors.New("credential reference store busy")
	}
	defer release()
	d, e := s.readDB()
	if e != nil {
		return e
	}
	if e = fn(&d); e != nil {
		return e
	}
	return s.save(d)
}
func (s Store) Add(name, ref string) error { return s.AddRoute(name, ref, PresenceNone) }

// AddRoute is Add with an optional presence requirement.
func (s Store) AddRoute(name, ref, presence string) error {
	if !namePattern.MatchString(name) {
		return errors.New("credential name must be a short stable identifier")
	}
	if e := ValidateReference(ref); e != nil {
		return e
	}
	if e := validPresence(Route{Reference: ref, Presence: presence}); e != nil {
		return e
	}
	return s.mutate(func(d *database) error {
		if len(d.Routes) >= 256 {
			return errors.New("credential reference limit reached")
		}
		for _, r := range d.Routes {
			if r.Name == name {
				return errors.New("credential name already exists; revoke/remove explicitly before replacement")
			}
		}
		d.Routes = append(d.Routes, Route{Name: name, Reference: ref, Grants: []Grant{}, Presence: presence})
		return nil
	})
}
func scope(project, root string) (Grant, error) {
	if project == "" || project == "*" || strings.ContainsAny(project, "\x00\r\n") {
		return Grant{}, errors.New("credential grant needs one exact project")
	}
	absolute, e := filepath.Abs(root)
	if e != nil {
		return Grant{}, errors.New("credential project directory unavailable")
	}
	resolved, e := filepath.EvalSymlinks(absolute)
	if e != nil {
		return Grant{}, errors.New("credential project directory unavailable")
	}
	st, e := os.Stat(resolved)
	if e != nil || !st.IsDir() {
		return Grant{}, errors.New("credential project directory unavailable")
	}
	return Grant{Project: project, Root: resolved}, nil
}

var knownAgents = map[string]bool{"claude": true, "codex": true, "gemini": true, "antigravity": true, "grok": true, "muse": true, "local": true}
var acpAgentPattern = regexp.MustCompile(`^acp:[a-z0-9][a-z0-9_.-]{0,62}$`)
var runIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)
var callerAgentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9:_.-]{0,63}$`)

// ValidAgent reports whether name can appear in a grant's agent list.
func ValidAgent(name string) bool { return knownAgents[name] || acpAgentPattern.MatchString(name) }

func validPresence(r Route) error {
	switch r.Presence {
	case PresenceNone:
		return nil
	case PresenceNeeded:
		if strings.HasPrefix(r.Reference, "keychain:") {
			return nil
		}
	}
	return errors.New("presence: required works only for keychain: references")
}

func validGrantFields(g Grant) error {
	if len(g.Agents) > 16 {
		return errors.New("too many agents")
	}
	for _, a := range g.Agents {
		if !ValidAgent(a) {
			return errors.New("unknown agent")
		}
	}
	if g.ExpiresAt != "" {
		if _, e := time.Parse(time.RFC3339, g.ExpiresAt); e != nil {
			return errors.New("invalid expiry")
		}
	}
	if g.RunID != "" && !runIDPattern.MatchString(g.RunID) {
		return errors.New("invalid run id")
	}
	return nil
}

// GrantSpec is one project grant. Empty Agents means any agent; a zero
// ExpiresAt means no time limit; RunID binds the grant to one run.
type GrantSpec struct {
	Project, Root string
	Agents        []string
	ExpiresAt     time.Time
	RunID         string
}

func (s Store) Grant(name, project, root string, allow bool) error {
	return s.GrantWith(name, GrantSpec{Project: project, Root: root}, allow)
}

// GrantWith adds (or, with allow false, revokes) the project's grant. A project
// has one grant; a new one replaces the old.
func (s Store) GrantWith(name string, spec GrantSpec, allow bool) error {
	grant, e := scope(spec.Project, spec.Root)
	if e != nil {
		return e
	}
	if allow {
		seen := map[string]bool{}
		for _, a := range spec.Agents {
			a = strings.ToLower(strings.TrimSpace(a))
			if !ValidAgent(a) {
				return errors.New("unknown agent; use claude, codex, gemini, antigravity, grok, muse, local or acp:<name>")
			}
			if !seen[a] {
				seen[a] = true
				grant.Agents = append(grant.Agents, a)
			}
		}
		sort.Strings(grant.Agents)
		if !spec.ExpiresAt.IsZero() {
			if !spec.ExpiresAt.After(s.now()) {
				return errors.New("grant expiry must be in the future")
			}
			grant.ExpiresAt = spec.ExpiresAt.UTC().Format(time.RFC3339)
		}
		if spec.RunID != "" {
			if !runIDPattern.MatchString(spec.RunID) {
				return errors.New("invalid run id")
			}
			grant.RunID = spec.RunID
		}
	}
	project := spec.Project
	return s.mutate(func(d *database) error {
		for i := range d.Routes {
			r := &d.Routes[i]
			if r.Name != name {
				continue
			}
			next := []Grant{}
			for _, g := range r.Grants {
				if g.Project != project {
					next = append(next, g)
				}
			}
			if allow {
				next = append(next, grant)
			}
			r.Grants = next
			return nil
		}
		return errors.New("credential reference not found")
	})
}
func (s Store) Remove(name string) error {
	return s.mutate(func(d *database) error {
		for i, r := range d.Routes {
			if r.Name == name {
				if len(r.Grants) != 0 {
					return errors.New("revoke project grants before removing a reference")
				}
				d.Routes = append(d.Routes[:i], d.Routes[i+1:]...)
				return nil
			}
		}
		return errors.New("credential reference not found")
	})
}

// Request names one read. Agent and RunID come from the caller's own launch
// context, never from the model; an empty Agent is an owner check.
type Request struct {
	Name, Project, Root, Agent, RunID string
	// Unattended forces the unattended rule (the environment also does).
	Unattended bool
}

func (s Store) Check(ctx context.Context, name, project, root string) (Access, error) {
	return s.WithCredentialFor(ctx, Request{Name: name, Project: project, Root: root}, nil)
}

// WithCredential reads for an owner check (no agent identity).
func (s Store) WithCredential(ctx context.Context, name, project, root string, use func(string) error) (Access, error) {
	return s.WithCredentialFor(ctx, Request{Name: name, Project: project, Root: root}, use)
}

// refusal returns the reason a grant does not allow this read, or "".
func (s Store) refusal(g Grant, agent, runID string) string {
	if len(g.Agents) > 0 {
		ok := false
		for _, a := range g.Agents {
			if a == agent {
				ok = true
			}
		}
		if !ok {
			return "agent_not_granted"
		}
	}
	if g.ExpiresAt != "" {
		t, e := time.Parse(time.RFC3339, g.ExpiresAt)
		if e != nil || !s.now().Before(t) {
			return "grant_expired"
		}
	}
	if g.RunID != "" && g.RunID != runID {
		return "grant_expired"
	}
	return ""
}

// findGrant returns the exact-scope grant on a route, if any.
func findGrant(r Route, scoped Grant) (Grant, bool) {
	for _, g := range r.Grants {
		if g.Project == scoped.Project && g.Root == scoped.Root {
			return g, true
		}
	}
	return Grant{}, false
}

// HasConfiguredGrant checks the stored route and grant metadata without reading
// the referenced item or creating a credential access receipt.
func (s Store) HasConfiguredGrant(route Route, req Request) bool {
	scoped, err := scope(req.Project, req.Root)
	if err != nil || !callerAgentPattern.MatchString(req.Agent) {
		return false
	}
	grant, ok := findGrant(route, scoped)
	return ok && s.refusal(grant, req.Agent, req.RunID) == "" &&
		(route.Presence != PresenceNeeded || !(req.Unattended || s.IsUnattended()))
}

var refusalErrors = map[string]string{
	"agent_not_granted": "credential reference is not granted to this agent",
	"grant_expired":     "credential grant has expired",
}

// WithCredentialFor is for trusted core consumers. The value is never returned
// in a serializable result. Revoke blocks subsequent resolutions, not an
// already issued in-memory value. Callback diagnostics are deliberately not
// forwarded. Nothing is read from a backend unless the project, agent, expiry
// and presence rules all pass first.
func (s Store) WithCredentialFor(ctx context.Context, req Request, use func(string) error) (a Access, err error) {
	name, project, root := req.Name, req.Project, req.Root
	bytes := make([]byte, 12)
	if _, e := rand.Read(bytes); e != nil {
		return a, errors.New("credential access identity unavailable")
	}
	agent := strings.ToLower(strings.TrimSpace(req.Agent))
	a = Access{ID: hex.EncodeToString(bytes), Name: name, Project: project, Status: "denied", At: s.now(), Agent: agent}
	if agent != "" && !callerAgentPattern.MatchString(agent) {
		a.Agent = "invalid"
		return a, errors.New("invalid agent name")
	}
	if req.RunID != "" && runIDPattern.MatchString(req.RunID) {
		a.RunID = req.RunID
	}
	if !namePattern.MatchString(name) {
		return a, errors.New("invalid credential name")
	}
	grant, e := scope(project, root)
	if e != nil {
		return a, e
	}
	a.Root = grant.Root
	d, e := s.readDB()
	if e != nil {
		return a, e
	}
	var route *Route
	for i := range d.Routes {
		if d.Routes[i].Name == name {
			route = &d.Routes[i]
			break
		}
	}
	if route == nil {
		return a, errors.New("credential reference not found")
	}
	a.Reference = route.Reference
	a.Status = "pending"
	a.Reason = "requested"
	// Reserve a private receipt before any backend call. A full store refuses;
	// access history is never evicted to make another request look available.
	dir := filepath.Join(s.Root, "access")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return a, errors.New("credential access history unavailable")
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return a, errors.New("credential access history is not private")
	}
	files, e := os.ReadDir(dir)
	if e != nil || len(files) >= 4096 {
		return a, errors.New("credential access history unavailable or full; history retained")
	}
	path := filepath.Join(dir, a.ID+".json")
	persist := func() error {
		b, _ := json.Marshal(a)
		if store.WriteAtomic(path, b, 0600) != nil {
			return errors.New("credential access receipt unavailable")
		}
		return nil
	}
	if e = persist(); e != nil {
		return a, e
	}
	defer func() {
		if e := persist(); e != nil {
			a.Status = "unavailable"
			a.Reason = "receipt_write_failed"
			err = e
		}
	}()
	found, allowed := findGrant(*route, grant)
	if !allowed {
		a.Status = "denied"
		a.Reason = "project_not_granted"
		return a, errors.New("credential reference is not granted to this project and directory")
	}
	if reason := s.refusal(found, agent, req.RunID); reason != "" {
		a.Status = "denied"
		a.Reason = reason
		return a, errors.New(refusalErrors[reason])
	}
	reader := s.Read
	if reader == nil {
		reader = ReadReference
	}
	if route.Presence == PresenceNeeded {
		if req.Unattended || s.IsUnattended() {
			a.Status = "denied"
			a.Reason = "presence_required_unattended"
			return a, errors.New("credential requires a human present; refused in an unattended run")
		}
		reader = s.ReadPresence
		if reader == nil {
			reader = ReadPresence
		}
	}
	a.Status = "unavailable"
	a.Reason = "reader_failed"
	value, e := reader(ctx, route.Reference)
	if e != nil || len(value) == 0 || len(value) > 64<<10 {
		var classified *ReaderError
		if errors.As(e, &classified) {
			switch classified.Code {
			case "missing_cli", "reader_timeout", "oversized_response", "reader_refused_or_locked", "empty_response", "presence_helper_missing", "presence_denied":
				a.Reason = classified.Code
			}
		}
		if e == nil {
			if len(value) == 0 {
				a.Reason = "empty_response"
			} else {
				a.Reason = "oversized_response"
			}
		}
		return a, errors.New("credential backend unavailable, locked, empty or oversized; no value disclosed")
	}
	// Re-check revocation, expiry or directory changes while the backend was
	// resolving (a Touch ID prompt can take a while).
	current, e := s.readDB()
	if e != nil {
		return a, errors.New("credential grant could not be rechecked")
	}
	stillAllowed := false
	for _, r := range current.Routes {
		if r.Name == route.Name && r.Reference == route.Reference && r.Presence == route.Presence {
			if g, ok := findGrant(r, grant); ok && s.refusal(g, agent, req.RunID) == "" {
				stillAllowed = true
			}
		}
	}
	latest, scopeErr := scope(project, root)
	if scopeErr != nil || latest.Project != grant.Project || latest.Root != grant.Root {
		stillAllowed = false
	}
	if !stillAllowed {
		a.Status = "denied"
		a.Reason = "grant_changed"
		return a, errors.New("credential grant changed during resolution")
	}
	a.Status = "resolved"
	a.Reason = "access_resolved"
	if e = persist(); e != nil {
		return a, e
	}
	if use != nil {
		if use(value) != nil {
			a.Status = "consumer_failed"
			a.Reason = "consumer_failed"
			return a, errors.New("credentialed consumer failed; value and consumer diagnostic withheld")
		}
	}
	return a, nil
}
