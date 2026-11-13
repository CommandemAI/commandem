package ownerproof

import (
	"crypto/elliptic"
	"errors"
	"sync"
	"time"
)

func ellipticP256() elliptic.Curve { return elliptic.P256() }

// Named errors. Every verification failure is one of these; there is no
// "could not check, continue" branch.
var (
	ErrNoPin            = errors.New("ownerproof: no key is pinned for this method")
	ErrUnknownKey       = errors.New("ownerproof: key is not a pinned root")
	ErrBadSignature     = errors.New("ownerproof: signature does not verify")
	ErrActionMismatch   = errors.New("ownerproof: token is for a different act")
	ErrExpired          = errors.New("ownerproof: token has expired")
	ErrNotYetValid      = errors.New("ownerproof: token is issued in the future")
	ErrWindowTooLong    = errors.New("ownerproof: token window is too long")
	ErrNonceReused      = errors.New("ownerproof: token was already used")
	ErrCertExpired      = errors.New("ownerproof: session certificate is not valid at the time of issue")
	ErrCertUnknown      = errors.New("ownerproof: no session certificate for this launch")
	ErrCertBadSignature = errors.New("ownerproof: session certificate signature does not verify")
	ErrMethodUnknown    = errors.New("ownerproof: unknown proof method")
)

// Verified is what a successful verification established.
type Verified struct {
	Method, KeyID, LaunchID, Surface string
	At                               time.Time
}

func maxWindow(method string) time.Duration {
	if method == MethodTouchID {
		return MaxWindowTouchID
	}
	return MaxWindow
}

// checkShape validates everything that needs no key: method, window, and the
// action binding. now is nil for a recorded token (read later).
func checkShape(tok Token, act Action, now *time.Time) error {
	switch tok.Method {
	case MethodAppLaunchSecret, MethodTouchID, MethodPairedDevice:
	default:
		return ErrMethodUnknown
	}
	if tok.V != 1 || tok.Nonce == "" || tok.KeyID == "" {
		return ErrBadSignature
	}
	if err := act.Validate(); err != nil {
		return err
	}
	w := tok.Expires.Sub(tok.IssuedAt)
	if w <= 0 || w > maxWindow(tok.Method) {
		return ErrWindowTooLong
	}
	if tok.ActionSHA256 != act.Hash() {
		return ErrActionMismatch
	}
	if now != nil {
		if now.Before(tok.IssuedAt.Add(-Skew)) {
			return ErrNotYetValid
		}
		if now.After(tok.Expires) {
			return ErrExpired
		}
	}
	return nil
}

// checkSignature validates the key chain and the token signature.
func checkSignature(tok Token, roots Roots, cert func(launchID string) (SessionCert, bool)) error {
	switch tok.Method {
	case MethodTouchID:
		return verifyWithPin(tok, roots.TouchID)
	case MethodPairedDevice:
		p, ok := roots.Devices[tok.KeyID]
		if !ok {
			if len(roots.Devices) == 0 {
				return ErrNoPin
			}
			return ErrUnknownKey
		}
		return verifyWithPin(tok, &p)
	}
	// app_launch_secret: the root key vouches for the launch key.
	if roots.App == nil {
		return ErrNoPin
	}
	if tok.KeyID != roots.App.KeyID || KeyIDFor(roots.App.Pub) != roots.App.KeyID {
		return ErrUnknownKey
	}
	if cert == nil || tok.LaunchID == "" {
		return ErrCertUnknown
	}
	c, ok := cert(tok.LaunchID)
	if !ok || c.LaunchID != tok.LaunchID {
		return ErrCertUnknown
	}
	if c.RootKeyID != roots.App.KeyID {
		return ErrUnknownKey
	}
	rootPub, err := parsePub(roots.App.Pub)
	if err != nil {
		return ErrUnknownKey
	}
	if !verifySig(rootPub, c.SigningBytes(), c.Sig) {
		return ErrCertBadSignature
	}
	if tok.IssuedAt.Before(c.NotBefore) || tok.IssuedAt.After(c.NotAfter) || c.NotAfter.Sub(c.NotBefore) > MaxCertLife {
		return ErrCertExpired
	}
	launchPub, err := parsePub(c.LaunchPub)
	if err != nil || !verifySig(launchPub, tok.SigningBytes(), tok.Sig) {
		return ErrBadSignature
	}
	return nil
}

func verifyWithPin(tok Token, pin *Pin) error {
	if pin == nil {
		return ErrNoPin
	}
	if tok.KeyID != pin.KeyID || KeyIDFor(pin.Pub) != pin.KeyID {
		return ErrUnknownKey
	}
	pub, err := parsePub(pin.Pub)
	if err != nil {
		return ErrUnknownKey
	}
	if !verifySig(pub, tok.SigningBytes(), tok.Sig) {
		return ErrBadSignature
	}
	return nil
}

// Verify checks a token against the act the verifying side is about to record.
// Order: shape (method, window, action binding, expiry), key chain and
// signature, then the nonce. A forged token therefore never burns a nonce.
// Read-only: the caller records the nonce under its own lock (see
// MemoryLedger.VerifyOnce).
func Verify(tok Token, act Action, roots Roots, cert func(launchID string) (SessionCert, bool),
	nonceSeen func(string) bool, now time.Time) (Verified, error) {
	if err := checkShape(tok, act, &now); err != nil {
		return Verified{}, err
	}
	if err := checkSignature(tok, roots, cert); err != nil {
		return Verified{}, err
	}
	if nonceSeen == nil {
		return Verified{}, ErrNonceReused // no ledger: refuse, never skip the check
	}
	if nonceSeen(tok.Nonce) {
		return Verified{}, ErrNonceReused
	}
	return Verified{Method: tok.Method, KeyID: tok.KeyID, LaunchID: tok.LaunchID, Surface: tok.Surface, At: tok.IssuedAt}, nil
}

// Recorded is a proof as read back from a journal line: the act the line's own
// type, subject and payload describe, the token it carries, and the line's
// timestamp.
type Recorded struct {
	Action    Action
	Token     Token
	EventTime time.Time
}

// VerifyRecorded is the read side. It recomputes the action hash from the
// line's own content, checks the key chain and signature, requires the line's
// timestamp to lie in [IssuedAt - Skew, Expires + Skew], and counts a second
// line with a seen nonce as not confirmed. It does not check expiry against
// the present: a recorded proof stays valid.
func VerifyRecorded(rec Recorded, roots Roots, cert func(launchID string) (SessionCert, bool), firstUseOfNonce bool) (Verified, error) {
	if err := checkShape(rec.Token, rec.Action, nil); err != nil {
		return Verified{}, err
	}
	if err := checkSignature(rec.Token, roots, cert); err != nil {
		return Verified{}, err
	}
	if rec.EventTime.Before(rec.Token.IssuedAt.Add(-Skew)) || rec.EventTime.After(rec.Token.Expires.Add(Skew)) {
		return Verified{}, ErrExpired
	}
	if !firstUseOfNonce {
		return Verified{}, ErrNonceReused
	}
	t := rec.Token
	return Verified{Method: t.Method, KeyID: t.KeyID, LaunchID: t.LaunchID, Surface: t.Surface, At: t.IssuedAt}, nil
}

// MemoryLedger is the reference nonce ledger: it makes check-and-record atomic,
// which is what the journal lock does in production.
type MemoryLedger struct {
	mu   sync.Mutex
	seen map[string]bool
}

// Seen reports whether a nonce was recorded.
func (l *MemoryLedger) Seen(nonce string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen[nonce]
}

// VerifyOnce verifies and, on success, records the nonce, all under one lock,
// so two concurrent uses of one token cannot both succeed.
func (l *MemoryLedger) VerifyOnce(tok Token, act Action, roots Roots, cert func(string) (SessionCert, bool), now time.Time) (Verified, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v, err := Verify(tok, act, roots, cert, func(n string) bool { return l.seen[n] }, now)
	if err != nil {
		return Verified{}, err
	}
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	l.seen[tok.Nonce] = true
	return v, nil
}
