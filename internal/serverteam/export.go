package serverteam

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"time"
)

// This file is the small exported seam other server packages build on, so
// they use the reviewed checks in this package instead of a second copy:
// ID token verification, the one-instance lock, the audit log and the
// request limiter. It adds no behavior of its own.

// IDVerifier verifies ID tokens from one OIDC issuer for one client. It is
// the same discovery, key cache and claim checks team mode signs in with.
type IDVerifier struct{ p *oidcProvider }

// IDClaims are the verified claims a caller decides on.
type IDClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	// Raw is every claim in the token, for a caller's own required-claim checks.
	Raw map[string]json.RawMessage
}

// NewIDVerifier refuses an issuer that is not an https URL. A nil client
// selects the strict default (10 second timeout, no redirects).
func NewIDVerifier(issuer, clientID string, client *http.Client, now func() time.Time) (*IDVerifier, error) {
	if !httpsURL(issuer) || clientID == "" {
		return nil, errors.New("an OIDC issuer (an https URL) and a client id are required")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if now == nil {
		now = time.Now
	}
	return &IDVerifier{&oidcProvider{issuer: issuer, clientID: clientID, client: client, now: now}}, nil
}

// Endpoints returns the issuer's authorization and token endpoints from its
// discovery document (cached; https only; the issuer string must match).
func (v *IDVerifier) Endpoints(ctx context.Context) (authorization, token string, err error) {
	doc, err := v.p.discover(ctx)
	if err != nil {
		return "", "", err
	}
	return doc.Authorization, doc.Token, nil
}

// Verify checks the token's signature and its iss, aud, azp, exp, iat, nbf,
// nonce and sub claims. refused reports that the token itself was rejected,
// as opposed to the issuer being unreachable.
func (v *IDVerifier) Verify(ctx context.Context, token, nonce string) (claims IDClaims, refused bool, err error) {
	c, raw, err := v.p.verifyIDToken(ctx, token, nonce)
	if err != nil {
		var signIn *signInError
		return IDClaims{}, errors.As(err, &signIn), err
	}
	return IDClaims{Subject: c.Subject, Email: c.Email, EmailVerified: bool(c.EmailVerified), Raw: raw}, false, nil
}

// LockDataDir takes the exclusive lock that makes this process the only
// server on dir. Close the file to release it.
func LockDataDir(dir string) (*os.File, error) { return lockDataDir(dir) }

// AuditLog is the append-only, content-free audit file.
type AuditLog struct{ a *auditLog }

// OpenAuditLog opens dir/audit.jsonl, creating it 0600.
func OpenAuditLog(dir string) (*AuditLog, error) {
	a, err := openAudit(dir)
	if err != nil {
		return nil, err
	}
	return &AuditLog{a}, nil
}

func (l *AuditLog) Append(e AuditEntry) error { return l.a.append(e) }

// Page returns up to limit entries that end before byte offset before
// (negative: the end of the log), oldest first, and the offset for the page
// before these (0: none).
func (l *AuditLog) Page(limit int, before int64) ([]json.RawMessage, int64, error) {
	return l.a.page(limit, before)
}

func (l *AuditLog) Close() error { return l.a.file.Close() }

// Limiter is the bounded token-bucket limiter: when its table is full of
// active keys a new key is refused, never admitted unlimited.
type Limiter struct{ l *limiter }

func NewLimiter(perMinute, maxKeys int) *Limiter { return &Limiter{newLimiter(perMinute, maxKeys)} }

// Allow takes one token for key, or returns the seconds until one is free.
func (l *Limiter) Allow(key string, now time.Time) (bool, int) { return l.l.allow(key, now) }

// IPKey is the limiter key for an address (an IPv6 address by its /64).
func IPKey(addr netip.Addr) string { return ipKey(addr) }
