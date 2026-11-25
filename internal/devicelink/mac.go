package devicelink

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	configFile   = "account-link.json"
	requestsFile = "link-requests.json"
	grantsFile   = "device-grants.jsonl"

	fileSchema = 1

	nonceTTL     = 2 * time.Minute
	maxNonces    = 256
	maxNoncesPer = 4 // outstanding challenges per source address
	requestTTL   = 5 * time.Minute
	maxPending   = 5
	keysMaxAge   = time.Hour
	keysMinFetch = time.Minute
	maxKeysBody  = 64 << 10

	ScopeRead     = "read"
	ScopeDispatch = "dispatch"
)

// Config is the Mac's local linking setting. It is written by the app when
// the owner turns the setting on and the Mac is signed in; Enabled defaults
// to false and nothing here is read by the service.
type Config struct {
	Schema      int    `json:"schema_version"`
	Enabled     bool   `json:"enabled"`
	ServiceURL  string `json:"service_url,omitempty"`
	AccountID   string `json:"account_id,omitempty"`
	MacDeviceID string `json:"mac_device_id,omitempty"`
}

// SignedIn reports whether the Mac holds an account to link devices under.
func (c Config) SignedIn() bool {
	return c.ServiceURL != "" && c.AccountID != "" && c.MacDeviceID != ""
}

// Request is one phone waiting for the owner's click.
type Request struct {
	ID          string `json:"id"`
	SecretHash  string `json:"secret_hash"`
	Name        string `json:"name"`
	Thumbprint  string `json:"thumbprint"`
	AccountID   string `json:"account_id"`
	CreatedAt   int64  `json:"created_at"` // Unix seconds
	Status      string `json:"status"`     // pending, allowed, denied, delivered
	Scope       string `json:"scope,omitempty"`
	DecidedAt   int64  `json:"decided_at,omitempty"`
	Fingerprint string `json:"fingerprint"`
	// PublicKey is the phone's device key; every poll must be signed by it.
	PublicKey string `json:"public_key,omitempty"`
	// EPK is the phone's ephemeral X25519 key the token is sealed to.
	EPK string `json:"epk,omitempty"`
	// NameAltered is true when Commandem changed the name the phone sent.
	NameAltered bool `json:"name_altered,omitempty"`
}

type requestFile struct {
	Schema   int       `json:"schema_version"`
	Requests []Request `json:"requests"`
}

// KeySource returns the service's published keys, fetching when it must.
type KeySource func(ctx context.Context, serviceURL, kid string) (KeySet, error)

// Linker is the Mac's side of account device linking.
type Linker struct {
	// Path maps a file name to its place in the support directory.
	Path func(name string) string
	Now  func() time.Time
	Keys KeySource
	// AllowLoopbackHTTP lets a test point the service URL at a plain
	// loopback server. Production leaves it false: https only.
	AllowLoopbackHTTP bool

	mu     sync.Mutex
	nonces map[string]nonceEntry
}

type nonceEntry struct {
	exp  time.Time
	addr string
}

func (l *Linker) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// ValidServiceURL accepts an https origin with no path, query or userinfo.
func ValidServiceURL(raw string, allowLoopbackHTTP bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" && allowLoopbackHTTP {
		ip := net.ParseIP(u.Hostname())
		return ip != nil && ip.IsLoopback()
	}
	return false
}

// LoadConfig reads the setting. A missing file is the default: off.
func (l *Linker) LoadConfig() Config {
	var c Config
	data, err := os.ReadFile(l.Path(configFile))
	if err != nil || json.Unmarshal(data, &c) != nil {
		return Config{Schema: fileSchema}
	}
	return c
}

// SaveConfig writes the setting, refusing a file a newer build wrote.
func (l *Linker) SaveConfig(c Config) error {
	c.ServiceURL = strings.TrimRight(c.ServiceURL, "/")
	if c.ServiceURL != "" && !ValidServiceURL(c.ServiceURL, l.AllowLoopbackHTTP) {
		return errors.New("service URL must be an https origin")
	}
	revoke := false
	err := store.WithLock(l.Path(configFile), func() error {
		var old Config
		if data, err := os.ReadFile(l.Path(configFile)); err == nil {
			if json.Unmarshal(data, &old) == nil && old.Schema > fileSchema {
				return fmt.Errorf("%s was written by a newer commandem; refusing to rewrite it", configFile)
			}
		}
		// Turning linking off, or changing the account, service or Mac id,
		// ends every request that is still waiting or approved but not yet
		// delivered. Turning it back on must not revive an old click.
		revoke = !c.Enabled || old.AccountID != c.AccountID || old.ServiceURL != c.ServiceURL || old.MacDeviceID != c.MacDeviceID
		c.Schema = fileSchema
		data, _ := json.MarshalIndent(c, "", "  ")
		return store.WriteAtomic(l.Path(configFile), append(data, '\n'), 0o600)
	})
	if err == nil && revoke {
		l.mu.Lock()
		l.nonces = nil
		l.mu.Unlock()
		err = l.update(func(f *requestFile) error {
			for i := range f.Requests {
				if r := &f.Requests[i]; r.Status == "pending" || r.Status == "allowed" {
					r.Status, r.DecidedAt = "denied", l.now().Unix()
				}
			}
			return nil
		})
	}
	return err
}

func (l *Linker) gate() (Config, error) {
	c := l.LoadConfig()
	switch {
	case !c.Enabled:
		return c, ErrNotEnabled
	case !c.SignedIn():
		return c, ErrSignedOut
	}
	return c, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Challenge issues a single-use nonce for the phone to sign.
// addr is the caller's source address (an IPv6 address counts as its /64);
// each address may hold only a few outstanding nonces so one host cannot
// use them all up for everyone.
func (l *Linker) Challenge(addr string) (nonce string, ttl time.Duration, err error) {
	addr = addrKey(addr)
	if _, err := l.gate(); err != nil {
		return "", 0, err
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.nonces == nil {
		l.nonces = map[string]nonceEntry{}
	}
	mine := 0
	for n, e := range l.nonces {
		if !now.Before(e.exp) {
			delete(l.nonces, n)
		} else if e.addr == addr {
			mine++
		}
	}
	if mine >= maxNoncesPer || len(l.nonces) >= maxNonces {
		return "", 0, ErrTooManyChallenges
	}
	nonce = randHex(16)
	l.nonces[nonce] = nonceEntry{exp: now.Add(nonceTTL), addr: addr}
	return nonce, nonceTTL, nil
}

// spend uses a nonce up. It is spent even when the request then fails, so a
// captured nonce cannot be retried with a different assertion.
func (l *Linker) spend(nonce string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.nonces[nonce]
	delete(l.nonces, nonce)
	return ok && l.now().Before(e.exp)
}

// RequestInput is what a phone presents.
type RequestInput struct {
	Assertion string `json:"assertion"`
	PublicKey string `json:"public_key"` // base64url raw Ed25519
	Nonce     string `json:"nonce"`
	Proof     string `json:"proof"` // base64url Ed25519 signature over ProofMessage
	EPK       string `json:"epk"`   // base64url X25519 public key the token is sealed to
}

// Submit verifies a phone's presentation and, when everything holds, records
// a pending request for the owner. It never grants anything itself. The
// returned secret is the phone's poll credential; only its hash is stored.
func (l *Linker) Submit(ctx context.Context, in RequestInput) (id, secret string, err error) {
	cfg, err := l.gate()
	if err != nil {
		return "", "", err
	}
	if !l.spend(in.Nonce) {
		return "", "", ErrReplayedNonce
	}
	pub, err := ParsePublicKey(in.PublicKey)
	if err != nil {
		return "", "", ErrWrongKey
	}
	if err := CheckEPK(in.EPK); err != nil {
		return "", "", ErrMalformed
	}
	keys, err := l.Keys(ctx, cfg.ServiceURL, KeyID(in.Assertion))
	if err != nil {
		return "", "", fmt.Errorf("could not read the account service keys: %w", err)
	}
	claims, err := VerifyAssertion(in.Assertion, keys, Expect{Issuer: cfg.ServiceURL, Account: cfg.AccountID, Audience: cfg.MacDeviceID}, l.now())
	if err != nil {
		return "", "", err
	}
	thumb := Thumbprint(pub)
	if subtle.ConstantTimeCompare([]byte(thumb), []byte(claims.Thumbprint)) != 1 {
		return "", "", ErrWrongKey
	}
	sig, err := b64.DecodeString(in.Proof)
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, ProofMessage(in.Nonce, thumb, cfg.MacDeviceID, in.EPK), sig) {
		return "", "", ErrBadProof
	}
	name, altered := SanitizeName(claims.Name)
	if name == "" {
		return "", "", ErrMalformed
	}
	id, secret = randHex(8), randHex(32)
	req := Request{ID: id, SecretHash: hashSecret(secret), Name: name, Thumbprint: thumb, Fingerprint: Fingerprint(thumb),
		AccountID: cfg.AccountID, CreatedAt: l.now().Unix(), Status: "pending", PublicKey: in.PublicKey, EPK: in.EPK, NameAltered: altered}
	err = l.update(func(f *requestFile) error {
		kept := f.Requests[:0]
		pending := 0
		now := l.now().Unix()
		for _, r := range f.Requests {
			// An unanswered card past its life no longer counts.
			if r.Status == "pending" && now-r.CreatedAt >= int64(requestTTL.Seconds()) {
				r.Status, r.DecidedAt = "denied", now
			}
			// A second request from the same key replaces the first card.
			if r.Thumbprint == thumb && r.Status == "pending" {
				continue
			}
			if r.Status == "pending" {
				pending++
			}
			kept = append(kept, r)
		}
		if pending >= maxPending {
			f.Requests = kept
			return ErrTooManyPending
		}
		f.Requests = append(kept, req)
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return id, secret, nil
}

func hashSecret(s string) string { return hex.EncodeToString(sha256Sum(s)) }

// update runs fn on the request file under its lock, dropping requests past
// their life first. A newer-schema file is never rewritten.
func (l *Linker) update(fn func(*requestFile) error) error {
	path := l.Path(requestsFile)
	return store.WithLock(path, func() error {
		f := requestFile{Schema: fileSchema}
		if data, err := os.ReadFile(path); err == nil {
			if json.Unmarshal(data, &f) != nil {
				store.QuarantineCorrupt(path)
				f = requestFile{Schema: fileSchema}
			}
		}
		if f.Schema > fileSchema {
			return fmt.Errorf("%s was written by a newer commandem; refusing to rewrite it", requestsFile)
		}
		now := l.now().Unix()
		live := f.Requests[:0]
		for _, r := range f.Requests {
			if now-r.CreatedAt < int64((requestTTL + time.Hour).Seconds()) {
				live = append(live, r)
			}
		}
		f.Requests, f.Schema = live, fileSchema
		ferr := fn(&f)
		data, _ := json.MarshalIndent(f, "", "  ")
		if werr := store.WriteAtomic(path, append(data, '\n'), 0o600); werr != nil && ferr == nil {
			return werr
		}
		return ferr
	})
}

// Pending lists requests still waiting for the owner.
func (l *Linker) Pending() []Request {
	var out []Request
	data, err := os.ReadFile(l.Path(requestsFile))
	if err != nil {
		return out
	}
	var f requestFile
	if json.Unmarshal(data, &f) != nil {
		return out
	}
	now := l.now().Unix()
	for _, r := range f.Requests {
		if r.Status == "pending" && now-r.CreatedAt < int64(requestTTL.Seconds()) {
			r.SecretHash = ""
			out = append(out, r)
		}
	}
	return out
}

// Decide records the owner's click. Allow needs the setting still on and the
// Mac still signed in to the request's account, and a valid scope.
func (l *Linker) Decide(id string, allow bool, scope string) (Request, error) {
	if allow {
		cfg, err := l.gate()
		if err != nil {
			return Request{}, err
		}
		if scope == "" {
			scope = ScopeRead
		}
		if scope != ScopeRead && scope != ScopeDispatch {
			return Request{}, errors.New("scope must be read or dispatch")
		}
		_ = cfg
	}
	var out Request
	err := l.update(func(f *requestFile) error {
		for i := range f.Requests {
			r := &f.Requests[i]
			if r.ID != id {
				continue
			}
			if r.Status != "pending" || l.now().Unix()-r.CreatedAt >= int64(requestTTL.Seconds()) {
				return errors.New("that link request is no longer waiting")
			}
			if allow && r.AccountID != l.LoadConfig().AccountID {
				return ErrWrongAccount
			}
			r.Status, r.DecidedAt = "denied", l.now().Unix()
			if allow {
				r.Status, r.Scope = "allowed", scope
			}
			out = *r
			return nil
		}
		return errors.New("no such link request")
	})
	if err == nil && allow {
		line, _ := json.Marshal(map[string]string{"ts": l.now().UTC().Format(time.RFC3339), "device": out.Name, "kind": "account-link",
			"scope": out.Scope, "fingerprint": out.Fingerprint, "request_id": out.ID})
		_ = store.AppendLineCapped(l.Path(grantsFile), line, 0o600, 2000)
	}
	out.SecretHash = ""
	return out, err
}

// PollResult is what a phone learns about its request.
type PollResult struct {
	Status      string // pending, allowed, denied, expired
	SealedToken string // set exactly once, with allowed; only the phone's ephemeral key opens it
	Name        string
	Scope       string
}

// PollInput is a phone's poll: the secret from the request response, the
// request id, and a signature by the phone's device key over PollMessage.
// The secret alone never gets anything.
type PollInput struct {
	Secret    string
	RequestID string
	Timestamp int64
	Signature string
}

// pollSkew is how far a poll's timestamp may be from the Mac's clock.
const pollSkew = 60 * time.Second

// Poll answers the phone holding the secret and the device key. On the first
// poll after the owner allowed, mint creates the device and its token is
// returned once, sealed to the phone's ephemeral key from the request. The
// setting is re-checked first: turning linking off or signing out in the
// meantime refuses, and an approval nobody collected within requestTTL lapses.
func (l *Linker) Poll(in PollInput, mint func(name, scope string) (token, finalName string, err error)) (PollResult, error) {
	var res PollResult
	hash := hashSecret(in.Secret)
	err := l.update(func(f *requestFile) error {
		for i := range f.Requests {
			r := &f.Requests[i]
			if subtle.ConstantTimeCompare([]byte(r.SecretHash), []byte(hash)) != 1 {
				continue
			}
			// Prove the device key before anything is revealed or changed.
			pub, perr := ParsePublicKey(r.PublicKey)
			sig, serr := b64.DecodeString(in.Signature)
			skew := l.now().Sub(time.Unix(in.Timestamp, 0))
			if perr != nil || serr != nil || in.RequestID != r.ID || skew > pollSkew || -skew > pollSkew ||
				len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, PollMessage(r.ID, in.Timestamp), sig) {
				res.Status = "denied"
				return nil
			}
			now := l.now().Unix()
			switch {
			case r.Status == "pending" && now-r.CreatedAt >= int64(requestTTL.Seconds()):
				r.Status = "denied"
				res.Status = "expired"
			case r.Status == "pending":
				res.Status = "pending"
			case r.Status == "denied":
				res.Status = "denied"
			case r.Status == "delivered":
				res.Status = "denied" // a second poll never gets a second token
			case r.Status == "allowed":
				if cfg := l.LoadConfig(); !cfg.Enabled || !cfg.SignedIn() || cfg.AccountID != r.AccountID {
					r.Status, res.Status = "denied", "denied"
					return nil
				}
				if now-r.DecidedAt >= int64(requestTTL.Seconds()) {
					r.Status, res.Status = "denied", "expired"
					return nil
				}
				token, name, err := mint(r.Name, r.Scope)
				if err != nil {
					return err
				}
				sealed, err := SealToken(r.EPK, r.ID, token)
				if err != nil {
					return err
				}
				r.Status = "delivered"
				res = PollResult{Status: "allowed", SealedToken: sealed, Name: name, Scope: r.Scope}
			}
			return nil
		}
		res.Status = "denied"
		return nil
	})
	return res, err
}

// HTTPKeys returns a KeySource that fetches GET <service>/v1/device-assertion/jwks
// over the given client, caching for an hour and refetching for an unknown
// key id at most once a minute.
func HTTPKeys(client *http.Client, now func() time.Time) KeySource {
	type entry struct {
		keys    KeySet
		fetched time.Time
	}
	var mu sync.Mutex
	cache := map[string]entry{}
	return func(ctx context.Context, serviceURL, kid string) (KeySet, error) {
		mu.Lock()
		defer mu.Unlock()
		e := cache[serviceURL]
		age := now().Sub(e.fetched)
		if e.keys != nil && age < keysMaxAge && (e.keys[kid] != nil || age < keysMinFetch) {
			return e.keys, nil
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, serviceURL+"/v1/device-assertion/jwks", nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("key endpoint answered %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxKeysBody))
		if err != nil {
			return nil, err
		}
		keys, err := ParseJWKS(body)
		if err != nil || len(keys) == 0 {
			return nil, errors.New("key endpoint returned no usable keys")
		}
		cache[serviceURL] = entry{keys: keys, fetched: now()}
		return keys, nil
	}
}

// StrictClient is an HTTP client with a short timeout that follows no
// redirect, for the key fetch.
func StrictClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
