// Package account is the optional Commandem account service: social sign-in
// (Google, GitHub, Apple; no passwords), linked identities, and deletion.
// With teams enabled it adds organizations, invites and an OIDC issuer a
// self-hosted team server can trust.
//
// PREVIEW. It is an identity service only. It never receives agent content:
// no prompts, code, transcripts, approvals or policy. It stores an account
// id, the emails a sign-in provider verified, each provider's id for the
// person, and times. It stores no names, no provider tokens and no IP
// addresses.
package account

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	stateSchema       = 1
	maxIdentities     = 5
	maxSessions       = 20
	defaultMaxAccount = 100_000
)

var idShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

// Identity is one sign-in provider's own id for the person. The pair
// (Provider, Subject) is what a sign-in resolves by: an email can be handed
// to someone else, the subject cannot.
type Identity struct {
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
	LinkedAt string `json:"linked_at"`
}

func (i Identity) key() string { return i.Provider + "\x00" + i.Subject }

// Email is an address a provider asserted as verified, and which linked
// identity asserted it.
type Email struct {
	Address  string `json:"address"`
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
	// AssertedAt is when that provider last vouched for the address (a
	// sign-in or link), in Unix milliseconds. Zero (a record from before
	// this field) counts as not recent.
	AssertedAt int64 `json:"asserted_at,omitempty"`
}

// emailFreshFor is how long a provider's word on an address is trusted
// for invites and for the issuer's email claim without a new sign-in.
const emailFreshFor = 30 * 24 * time.Hour

// Session is a sign-in. Only the SHA-256 of its token is stored.
type Session struct {
	Hash string `json:"hash"`
	Kind string `json:"kind"` // "web" (cookie) or "app" (bearer)
	// IssuedAt and Expiry are Unix milliseconds.
	IssuedAt int64 `json:"iat"`
	Expiry   int64 `json:"exp"`
}

// Account is everything stored about one person. One file per account.
type Account struct {
	Schema     int        `json:"schema_version"`
	ID         string     `json:"id"`
	Created    string     `json:"created"`
	Identities []Identity `json:"identities"`
	Emails     []Email    `json:"emails"`
	Sessions   []Session  `json:"sessions,omitempty"`
	// Devices are the device public keys registered for device linking.
	Devices []DeviceKey `json:"devices,omitempty"`
}

func (a *Account) clone() *Account {
	c := *a
	c.Identities = append([]Identity(nil), a.Identities...)
	c.Emails = append([]Email(nil), a.Emails...)
	c.Sessions = append([]Session(nil), a.Sessions...)
	c.Devices = append([]DeviceKey(nil), a.Devices...)
	return &c
}

// PrimaryEmail is the first verified address, the one shown to the person.
func (a *Account) PrimaryEmail() string {
	if len(a.Emails) == 0 {
		return ""
	}
	return a.Emails[0].Address
}

func (a *Account) hasEmail(address string) bool {
	for _, e := range a.Emails {
		if e.Address == address {
			return true
		}
	}
	return false
}

// freshEmail reports whether address is held and a provider vouched for it
// within emailFreshFor.
func (a *Account) freshEmail(address string, now time.Time) bool {
	for _, e := range a.Emails {
		if e.Address == address {
			return e.AssertedAt > 0 && now.UnixMilli()-e.AssertedAt <= emailFreshFor.Milliseconds()
		}
	}
	return false
}

// freshAddress returns the person's most trustworthy current address: the
// preferred one if fresh, else the first fresh one, else "".
func (a *Account) freshAddress(prefer string, now time.Time) string {
	if a.freshEmail(prefer, now) {
		return prefer
	}
	for _, e := range a.Emails {
		if a.freshEmail(e.Address, now) {
			return e.Address
		}
	}
	return ""
}

var (
	errEmailTaken    = errors.New("this email belongs to another account")
	errIdentityTaken = errors.New("this sign-in is linked to another account")
	errTooMany       = errors.New("this account has reached its limit")
	errSignupsPaused = errors.New("sign-ups are paused")
	errHourlyCap     = fmt.Errorf("%w: hourly cap reached", errSignupsPaused)
	errTotalCap      = fmt.Errorf("%w: total cap reached", errSignupsPaused)
	errNoAccount     = errors.New("no such account")
)

// accounts is the account store. The data directory lock makes this process
// the only writer, so the in-memory copy is authoritative; every change is
// written to that account's own file before it becomes current.
type accounts struct {
	mu       sync.RWMutex
	dir      string
	byID     map[string]*Account
	identity map[string]string // Identity.key() -> account id
	email    map[string]string // address -> account id
	session  map[string]string // session hash -> account id
	max      int
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// checkPrivate refuses a state file other users can read. Wrong permissions
// are an operator mistake on a file that may be good, so the server stops
// and says so instead of setting the file aside.
func checkPrivate(path string, info os.FileInfo) error {
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s has mode %04o and must be a regular file with mode 0600; fix it with: chmod 600 %s", path, info.Mode().Perm(), path)
	}
	return nil
}

// loadDir reads every "<id>.json" in dir through read. A file that does not
// parse is quarantined and skipped (fewer rights, never more); a file from
// a newer schema or with open permissions stops the start.
func loadDir(dir string, log io.Writer, read func(id string, data []byte) (schema int, ok bool)) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id, isJSON := strings.CutSuffix(entry.Name(), ".json")
		if !isJSON || !idShape.MatchString(id) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err := checkPrivate(path, info); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		schema, ok := read(id, data)
		if schema > stateSchema {
			return fmt.Errorf("%s has schema %d, newer than this server understands (%d)", path, schema, stateSchema)
		}
		if !ok {
			moved, qerr := store.QuarantineCorrupt(path)
			if qerr != nil {
				return qerr
			}
			fmt.Fprintf(log, "commandem-server: %s was unreadable and is quarantined at %s\n", path, moved)
		}
	}
	return nil
}

func openAccounts(dir string, max int, log io.Writer) (*accounts, error) {
	if max <= 0 {
		max = defaultMaxAccount
	}
	s := &accounts{dir: dir, byID: map[string]*Account{}, identity: map[string]string{},
		email: map[string]string{}, session: map[string]string{}, max: max}
	err := loadDir(dir, log, func(id string, data []byte) (int, bool) {
		var a Account
		if json.Unmarshal(data, &a) != nil || a.Schema < 1 || a.ID != id {
			return 0, false
		}
		if a.Schema > stateSchema {
			return a.Schema, true
		}
		// A duplicate identity or email across files cannot be written by
		// this code; if one is found the later file loses, loudly.
		for _, i := range a.Identities {
			if _, dup := s.identity[i.key()]; dup {
				return a.Schema, false
			}
		}
		for _, e := range a.Emails {
			if _, dup := s.email[e.Address]; dup {
				return a.Schema, false
			}
		}
		s.index(&a)
		return a.Schema, true
	})
	return s, err
}

func (s *accounts) index(a *Account) {
	s.byID[a.ID] = a
	for _, i := range a.Identities {
		s.identity[i.key()] = a.ID
	}
	for _, e := range a.Emails {
		s.email[e.Address] = a.ID
	}
	for _, sess := range a.Sessions {
		s.session[sess.Hash] = a.ID
	}
}

func (s *accounts) unindex(a *Account) {
	delete(s.byID, a.ID)
	for _, i := range a.Identities {
		delete(s.identity, i.key())
	}
	for _, e := range a.Emails {
		delete(s.email, e.Address)
	}
	for _, sess := range a.Sessions {
		delete(s.session, sess.Hash)
	}
}

// commit writes next to its file and only then makes it current.
func (s *accounts) commit(old, next *Account) error {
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

func (s *accounts) get(id string) *Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.byID[id]; a != nil {
		return a.clone()
	}
	return nil
}

func (s *accounts) count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.byID)
}

// byEmail returns the account that holds the verified address, or nil.
func (s *accounts) byEmail(address string) *Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.byID[s.email[address]]; a != nil {
		return a.clone()
	}
	return nil
}

// setEmail makes address the email asserted by identity i on a: it replaces
// whatever that identity asserted before. It reports errEmailTaken when the
// address belongs to another account.
func (s *accounts) setEmailLocked(a *Account, i Identity, address string, now time.Time) error {
	if owner, taken := s.email[address]; taken && owner != a.ID {
		return errEmailTaken
	}
	kept := a.Emails[:0:0]
	have := false
	for _, e := range a.Emails {
		switch {
		case e.Address == address:
			have = true
			e.AssertedAt = now.UnixMilli() // this sign-in vouched for it just now
			kept = append(kept, e)
		case e.Provider == i.Provider && e.Subject == i.Subject:
			// The provider no longer asserts this address for the person.
		default:
			kept = append(kept, e)
		}
	}
	if !have {
		kept = append(kept, Email{Address: address, Provider: i.Provider, Subject: i.Subject, AssertedAt: now.UnixMilli()})
	}
	a.Emails = kept
	return nil
}

// signIn resolves a verified provider identity to an account, creating one
// when the identity is new. allowCreate is false when sign-ups are paused.
//
// It never merges by email: a new identity whose verified email already
// belongs to an account is refused with errEmailTaken. The person signs in
// the way they did before and links the new provider from there.
func (s *accounts) signIn(provider, subject, address string, now time.Time, allowCreate bool) (a *Account, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := Identity{Provider: provider, Subject: subject, LinkedAt: stamp(now)}
	if existing := s.byID[s.identity[id.key()]]; existing != nil {
		next := existing.clone()
		if err := s.setEmailLocked(next, id, address, now); err != nil {
			// The provider now asserts an address someone else holds. The
			// identity is still this person; the address is not added.
			return existing.clone(), false, nil
		}
		if !sameEmails(existing.Emails, next.Emails) {
			if err := s.commit(existing, next); err != nil {
				return nil, false, err
			}
		}
		return next.clone(), false, nil
	}
	if _, taken := s.email[address]; taken {
		return nil, false, errEmailTaken
	}
	if len(s.byID) >= s.max {
		return nil, false, errTotalCap
	}
	if !allowCreate {
		return nil, false, errHourlyCap
	}
	next := &Account{ID: newID(), Created: stamp(now), Identities: []Identity{id},
		Emails: []Email{{Address: address, Provider: provider, Subject: subject, AssertedAt: now.UnixMilli()}}}
	if err := s.commit(nil, next); err != nil {
		return nil, false, err
	}
	return next.clone(), true, nil
}

func sameEmails(a, b []Email) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// link adds a provider identity to an existing account.
func (s *accounts) link(accountID, provider, subject, address string, now time.Time) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[accountID]
	if existing == nil {
		return nil, errNoAccount
	}
	id := Identity{Provider: provider, Subject: subject, LinkedAt: stamp(now)}
	if owner, linked := s.identity[id.key()]; linked {
		if owner != accountID {
			return nil, errIdentityTaken
		}
		return existing.clone(), nil
	}
	if len(existing.Identities) >= maxIdentities {
		return nil, errTooMany
	}
	next := existing.clone()
	next.Identities = append(next.Identities, id)
	if err := s.setEmailLocked(next, id, address, now); err != nil {
		return nil, err
	}
	if err := s.commit(existing, next); err != nil {
		return nil, err
	}
	return next.clone(), nil
}

// newSession records a session for the account and returns its token. The
// oldest sessions are dropped past the per-account limit, and expired ones
// are dropped on the way.
func (s *accounts) newSession(accountID, kind string, now time.Time, ttl time.Duration) (string, Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[accountID]
	if existing == nil {
		return "", Session{}, errNoAccount
	}
	token := randomToken()
	sess := Session{Hash: hashToken(token), Kind: kind, IssuedAt: now.UnixMilli(), Expiry: now.Add(ttl).UnixMilli()}
	next := existing.clone()
	live := next.Sessions[:0]
	for _, old := range next.Sessions {
		if old.Expiry > now.UnixMilli() {
			live = append(live, old)
		}
	}
	sort.SliceStable(live, func(i, j int) bool { return live[i].IssuedAt < live[j].IssuedAt })
	if over := len(live) + 1 - maxSessions; over > 0 {
		live = live[over:]
	}
	next.Sessions = append(live, sess)
	if err := s.commit(existing, next); err != nil {
		return "", Session{}, err
	}
	return token, sess, nil
}

// lookup returns the account and session for a token, or nil.
func (s *accounts) lookup(token string, now time.Time) (*Account, Session, bool) {
	return s.lookupHash(hashToken(token), now)
}

func (s *accounts) lookupHash(hash string, now time.Time) (*Account, Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.byID[s.session[hash]]
	if a == nil {
		return nil, Session{}, false
	}
	for _, sess := range a.Sessions {
		if sess.Hash == hash && sess.Expiry > now.UnixMilli() {
			return a.clone(), sess, true
		}
	}
	return nil, Session{}, false
}

// endSession removes one session. The server then refuses every copy of
// its token, wherever it is.
func (s *accounts) endSession(accountID, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[accountID]
	if existing == nil {
		return nil
	}
	next := existing.clone()
	next.Sessions = next.Sessions[:0]
	for _, sess := range existing.Sessions {
		if sess.Hash != hash {
			next.Sessions = append(next.Sessions, sess)
		}
	}
	return s.commit(existing, next)
}

// remove deletes the account: its file, emails, identities and sessions.
func (s *accounts) remove(accountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[accountID]
	if existing == nil {
		return errNoAccount
	}
	if err := os.Remove(filepath.Join(s.dir, accountID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.unindex(existing)
	return nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// mutate runs fn on a copy of the account and commits it when fn returns nil.
func (s *accounts) mutate(accountID string, fn func(next *Account) error) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := s.byID[accountID]
	if existing == nil {
		return nil, errNoAccount
	}
	next := existing.clone()
	if err := fn(next); err != nil {
		return nil, err
	}
	if err := s.commit(existing, next); err != nil {
		return nil, err
	}
	return next.clone(), nil
}
