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
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Grant struct {
	Project string `json:"project"`
	Root    string `json:"root"`
}
type Route struct {
	Name      string  `json:"name"`
	Reference string  `json:"reference"`
	Grants    []Grant `json:"grants"`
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
}
type Store struct {
	Root string
	Read func(context.Context, string) (string, error)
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
	decoder := json.NewDecoder(strings.NewReader(string(b)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.SchemaVersion != 1 || len(d.Routes) > 256 {
		return d, errors.New("unsupported or invalid credential reference store")
	}
	seen := map[string]bool{}
	for _, r := range d.Routes {
		if !namePattern.MatchString(r.Name) || ValidateReference(r.Reference) != nil || seen[r.Name] || len(r.Grants) > 256 {
			return d, errors.New("invalid credential route")
		}
		seen[r.Name] = true
	}
	return d, nil
}
func (s Store) save(d database) error {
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
func (s Store) Add(name, ref string) error {
	if !namePattern.MatchString(name) {
		return errors.New("credential name must be a short stable identifier")
	}
	if e := ValidateReference(ref); e != nil {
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
		d.Routes = append(d.Routes, Route{Name: name, Reference: ref, Grants: []Grant{}})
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
	return Grant{project, resolved}, nil
}
func (s Store) Grant(name, project, root string, allow bool) error {
	grant, e := scope(project, root)
	if e != nil {
		return e
	}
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
func (s Store) Check(ctx context.Context, name, project, root string) (Access, error) {
	return s.WithCredential(ctx, name, project, root, nil)
}

// WithCredential is for trusted core consumers. The value is never returned in
// a serializable result. Revoke blocks subsequent resolutions, not an already
// issued in-memory value. Callback diagnostics are deliberately not forwarded.
func (s Store) WithCredential(ctx context.Context, name, project, root string, use func(string) error) (a Access, err error) {
	bytes := make([]byte, 12)
	if _, e := rand.Read(bytes); e != nil {
		return a, errors.New("credential access identity unavailable")
	}
	a = Access{ID: hex.EncodeToString(bytes), Name: name, Project: project, Status: "denied", At: time.Now().UTC()}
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
	allowed := false
	for _, g := range route.Grants {
		if g == grant {
			allowed = true
		}
	}
	if !allowed {
		a.Status = "denied"
		a.Reason = "project_not_granted"
		return a, errors.New("credential reference is not granted to this project and directory")
	}
	a.Status = "unavailable"
	a.Reason = "reader_failed"
	reader := s.Read
	if reader == nil {
		reader = ReadReference
	}
	value, e := reader(ctx, route.Reference)
	if e != nil || len(value) == 0 || len(value) > 64<<10 {
		var classified *ReaderError
		if errors.As(e, &classified) {
			switch classified.Code {
			case "missing_cli", "reader_timeout", "oversized_response", "reader_refused_or_locked", "empty_response":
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
	// Re-check revocation or directory changes while the backend was resolving.
	current, e := s.readDB()
	if e != nil {
		return a, errors.New("credential grant could not be rechecked")
	}
	stillAllowed := false
	for _, r := range current.Routes {
		if r.Name == route.Name && r.Reference == route.Reference {
			for _, g := range r.Grants {
				if g == grant {
					stillAllowed = true
				}
			}
		}
	}
	latest, scopeErr := scope(project, root)
	if scopeErr != nil || latest != grant {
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
