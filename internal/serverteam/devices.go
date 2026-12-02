package serverteam

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Devices and device-signed requests (design 3.2, 4.3; lane C5).
//
// The browser is used once: a signed-in person confirms the fingerprint of a
// device their Mac enrolled. From then on every org action from that Mac is
// a request signed by the device key over the audience (this server's
// origin), method, path, body hash, time and a nonce. No bearer token or
// cookie is kept on disk. A device belongs to one person (email) on this
// server; which workspaces it reaches follows that person's membership, and
// the root-signed roster decides which devices receive keys.
//
// The session path and the device path share their rules: roleAllows (the
// role, read from the grant store on every request) and memberOf (the same
// 404 for a non-member as for a missing workspace). dual serves a route
// through either path, so a route cannot be stricter on one than the other.

const (
	headerDevice     = "Commandem-Device"
	headerTime       = "Commandem-Time"
	headerNonce      = "Commandem-Nonce"
	headerSignature  = "Commandem-Signature"
	headerBodyDigest = "Commandem-Body-SHA256"

	// requestSkew is how far a request's timestamp may be from the server
	// clock. The nonce cache remembers each nonce for this long after its
	// timestamp, which is the whole window in which the request verifies.
	requestSkew = 5 * time.Minute

	maxRequestNonces = 200_000
	maxPending       = 1_000
	// maxPendingPerAddr bounds the unconfirmed enrollments one client
	// address can hold for one email; a further one is refused until one
	// expires (it never cancels a code already issued).
	maxPendingPerAddr = 5
	pendingTTL        = 15 * time.Minute
	maxDevices        = 2_000
	maxDevicesPerUse  = 20
	maxEnrollBody     = 16 << 10

	// Wrong confirmation codes allowed per person and per address in one
	// window, before every attempt waits for the window to pass.
	maxCodeFailures   = 10
	codeFailureWindow = 15 * time.Minute
)

// requestNonces is the replay cache for device-signed requests. A nonce is
// claimed only after the signature verifies, so an unauthenticated caller
// cannot fill it. Keys are device id plus nonce; each entry lives until the
// request's timestamp plus the skew, after which the timestamp check alone
// refuses a replay. When full, it drops expired entries and otherwise fails
// closed.
type requestNonces struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (n *requestNonces) claim(device string, nonce []byte, until, now time.Time) bool {
	key := device + "\x00" + string(nonce)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seen == nil {
		n.seen = map[string]time.Time{}
	}
	if exp, ok := n.seen[key]; ok && now.Before(exp) {
		return false
	}
	if len(n.seen) >= maxRequestNonces {
		for k, exp := range n.seen {
			if !now.Before(exp) {
				delete(n.seen, k)
			}
		}
		if len(n.seen) >= maxRequestNonces {
			return false
		}
	}
	n.seen[key] = until
	return true
}

// deviceRecord is one confirmed device. Public keys only (4.7).
type deviceRecord struct {
	Schema int    `json:"schema_version"`
	ID     string `json:"id"`
	Email  string `json:"email"`
	// Subject is the issuer account that confirmed the device. The device
	// stops working if the email is later bound to a different subject
	// (an Admin revoked and re-granted it). Added later: older records
	// carry none and are checked by the revoke-on-regrant rule alone.
	Subject     string `json:"subject,omitempty"`
	SignPub     []byte `json:"sign_pub"`
	EncPub      []byte `json:"enc_pub"`
	State       string `json:"state"` // active or revoked
	ConfirmedAt string `json:"confirmed_at"`
	RevokedAt   string `json:"revoked_at,omitempty"`
	// Statement is the device's self-signed enrollment statement, kept so
	// a workspace owner's Mac can check it before admitting the device.
	Statement string `json:"statement"`
}

const (
	deviceActive  = "active"
	deviceRevoked = "revoked"
)

func (d deviceRecord) public() teamkeys.DevicePublic {
	return teamkeys.DevicePublic{ID: d.ID, SignPub: d.SignPub, EncPub: d.EncPub}
}

type pendingDevice struct {
	statement string
	device    teamkeys.DevicePublic
	email     string // the person the Mac said will confirm it
	code      string
	expires   time.Time
	// addr and requested say where and when the unauthenticated enroll
	// request came from; the confirmation page shows them to the person
	// asked to confirm.
	addr      string
	requested time.Time
}

// pendingDevices holds enrollment statements nobody has confirmed yet, by
// confirmation code. One device has at most one pending code.
type pendingDevices struct {
	mu sync.Mutex
	m  map[string]pendingDevice
}

var codeAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789" // no 0/O, 1/I/L, U

// newConfirmCode is ten characters from a 30-letter alphabet (49 bits),
// shown as XXXXX-XXXXX on the Mac and on the confirmation page.
func newConfirmCode() string {
	out := make([]byte, 0, 11)
	buf := make([]byte, 1)
	for len(out) < 11 {
		if len(out) == 5 {
			out = append(out, '-')
			continue
		}
		if _, err := rand.Read(buf); err != nil {
			panic(err) // crypto/rand does not fail on supported platforms
		}
		// Rejection sampling: 240 is the largest multiple of 30 below 256,
		// so every letter is equally likely.
		if int(buf[0]) < 240 {
			out = append(out, codeAlphabet[int(buf[0])%len(codeAlphabet)])
		}
	}
	return string(out)
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

func (p *pendingDevices) put(d pendingDevice, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = map[string]pendingDevice{}
	}
	for code, old := range p.m {
		if !now.Before(old.expires) {
			delete(p.m, code)
		}
	}
	// One person asking from one address is bounded; someone else behind the
	// same address (an office, a tunnel without --behind-proxy) is not.
	var mine []string
	for code, old := range p.m {
		if d.addr != "" && old.addr == d.addr && old.email == d.email {
			mine = append(mine, code)
		}
	}
	// The email on an enroll is not authenticated, so a request naming the
	// same email from the same address cannot be told from the person's own
	// retry. A full bucket therefore refuses the new request and never
	// cancels a code already issued; the bucket frees as codes expire. The
	// global rule below is the only one that evicts.
	if len(mine) >= maxPendingPerAddr {
		return &statusError{http.StatusTooManyRequests, "too many unconfirmed device requests for this email from this address; confirm or wait for one to expire"}
	}
	// A refused request changes nothing, so a request for the same device
	// replaces its earlier entry only now that it is accepted: a retry from a
	// full address must not destroy a code the person already holds.
	for code, old := range p.m {
		if old.device.ID == d.device.ID {
			delete(p.m, code)
		}
	}
	// A full table makes room by dropping the globally oldest request, so
	// one subscriber spread over many addresses (an IPv6 /56 holds many /64s,
	// and addr is already keyed by /64 through ipKey) cannot block everyone's
	// enrollment.
	for len(p.m) >= maxPending {
		var oldest string
		for code, old := range p.m {
			if oldest == "" || old.requested.Before(p.m[oldest].requested) {
				oldest = code
			}
		}
		delete(p.m, oldest)
	}
	p.m[normalizeCode(d.code)] = d
	return nil
}

// lookup finds the pending device for code, only for the person it names.
// A wrong, expired or someone else's code is the same not-found.
func (p *pendingDevices) lookup(code, email string, now time.Time) (pendingDevice, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.m[normalizeCode(code)]
	return d, ok && now.Before(d.expires) && d.email == email
}

func (p *pendingDevices) drop(code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, normalizeCode(code))
}

// codeFailures counts wrong confirmation codes per person and per address.
// Past maxCodeFailures in a window every attempt waits, so a 49-bit code
// cannot be guessed and a person cannot be locked out from every address
// by someone else spending only their own budget.
type codeFailures struct {
	mu sync.Mutex
	m  map[string]*codeCount
}

type codeCount struct {
	failures int
	until    time.Time
}

const maxCodeKeys = 50_000

// wait reports how many seconds any of keys must wait, or 0.
func (c *codeFailures) wait(now time.Time, keys ...string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	longest := 0
	for _, k := range keys {
		if n := c.m[k]; n != nil && now.Before(n.until) && n.failures >= maxCodeFailures {
			longest = max(longest, int(n.until.Sub(now).Seconds())+1)
		}
	}
	return longest
}

func (c *codeFailures) fail(now time.Time, keys ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*codeCount{}
	}
	if len(c.m) >= maxCodeKeys {
		for k, n := range c.m {
			if !now.Before(n.until) {
				delete(c.m, k)
			}
		}
	}
	for _, k := range keys {
		n := c.m[k]
		if n == nil || !now.Before(n.until) {
			if n == nil && len(c.m) >= maxCodeKeys {
				continue // full of live entries: the per-IP limiter still applies
			}
			n = &codeCount{until: now.Add(codeFailureWindow)}
			c.m[k] = n
		}
		n.failures++
	}
}

// lookupCode is every confirmation-code check: the per-person and
// per-address limit first, then the lookup, counting a miss against both.
// It writes the refusal itself and reports whether to go on.
func (s *Server) lookupCode(w http.ResponseWriter, r *http.Request, code string) (pendingDevice, bool) {
	now := s.c.Now()
	email := who(r).session.Email
	keys := []string{"person " + email, "address " + ipKey(s.clientAddr(r))}
	if wait := s.codeGuesses.wait(now, keys...); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		http.Error(w, "too many wrong confirmation codes; wait and try again", http.StatusTooManyRequests)
		return pendingDevice{}, false
	}
	p, ok := s.enrolling.lookup(code, email, now)
	if !ok {
		s.codeGuesses.fail(now, keys...)
		workspaceError(w, errNoPending)
		return pendingDevice{}, false
	}
	return p, true
}

type deviceKey struct{}

// strictOrigin refuses a request a browser marked as coming from another
// site. Device clients send neither header; a page on another origin cannot
// avoid sending them.
func (s *Server) strictOrigin(r *http.Request) string {
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		return "cross-origin request refused"
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return "cross-site request refused"
	}
	return ""
}

type deviceHandler func(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte)

// deviceSigned serves a route to device-signed requests. In order: strict
// origin; the request must name a confirmed, active device (401); the
// signature, made over the body's SHA-256, must verify for this server's
// origin with the timestamp in the window (401). When the request declares
// that digest in the optional headerBodyDigest this happens before any body
// byte is read, so a forged request is never a 413 and never costs a read,
// and the body read under its cap (413 when over) must then hash to the
// digest (401). Without the header (a legacy client) the body is read first
// and the signature verified over it. Then the timestamp
// must not be before this process started and the nonce must be new (401);
// then the per-user limit, the
// shared role rule (403) and, for a workspace route, the shared membership
// rule (the missing-workspace 404). The body is handed on and also restored
// to r.Body, so a handler written for the session path reads it unchanged.
func (s *Server) deviceSigned(route string, need Role, maxBody int64, scoped bool, next deviceHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := s.c.Now()
		if reason := s.strictOrigin(r); reason != "" {
			http.Error(w, reason, http.StatusForbidden)
			return
		}
		sig, ok := parseRequestSignature(r)
		if !ok {
			http.Error(w, "sign the request with your device key ("+headerDevice+", "+headerTime+", "+headerNonce+", "+headerSignature+")", http.StatusUnauthorized)
			return
		}
		dev, ok := s.objects.device(sig.Device)
		if !ok || dev.State != deviceActive {
			http.Error(w, "this device is not confirmed on this server, or was revoked", http.StatusUnauthorized)
			return
		}
		// The signature covers the SHA-256 of the body, not the body. A
		// client that declares that digest in headerBodyDigest is verified
		// against it before a byte of the body is read, so a forger is
		// refused 401 at no cost; the body is then read under its cap and
		// must hash to the digest. A legacy client that sends no digest
		// keeps the old order: capped read, then verify over the body.
		digest, declared, ok := declaredBodyDigest(r)
		if !ok {
			http.Error(w, "the "+headerBodyDigest+" header must be the base64 SHA-256 of the body", http.StatusUnauthorized)
			return
		}
		verify := func(sum [sha256.Size]byte) bool {
			if err := teamkeys.VerifyRequestDigest(dev.public(), s.origin, r.Method, r.URL.RequestURI(), sum, sig, now, requestSkew); err != nil {
				if errors.Is(err, teamkeys.ErrRequestExpired) {
					http.Error(w, "request time is outside the allowed window; check this Mac's clock", http.StatusUnauthorized)
				} else {
					http.Error(w, "device signature does not verify for this server", http.StatusUnauthorized)
				}
				return false
			}
			return true
		}
		if declared && !verify(digest) {
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, fmt.Sprintf("request body is over the %d byte limit", maxBody), http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "could not read the request body", http.StatusBadRequest)
			return
		}
		if declared {
			if sha256.Sum256(body) != digest {
				http.Error(w, "request body does not match the digest the signature covers", http.StatusUnauthorized)
				return
			}
		} else if !verify(sha256.Sum256(body)) {
			return
		}
		if time.Unix(sig.Timestamp, 0).Before(s.started.Truncate(time.Second)) {
			// The nonce cache is memory only: a request signed before this
			// process started could be in a cache that no longer exists.
			http.Error(w, "request was signed before the server restarted; sign it again", http.StatusUnauthorized)
			return
		}
		if !s.reqNonces.claim(dev.ID, sig.Nonce, time.Unix(sig.Timestamp, 0).Add(requestSkew), now) {
			http.Error(w, "request was already used (replay); sign a new one", http.StatusUnauthorized)
			return
		}
		if allowed, wait := s.perUser.allow(dev.Email, now); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			http.Error(w, "rate limit exceeded for this user", http.StatusTooManyRequests)
			return
		}
		if bound := s.grants.subject(dev.Email); bound != "" && dev.Subject != bound {
			// A different account, or none recorded (a device confirmed before
			// its email was bound): it cannot be tied to this account.
			http.Error(w, "this device was confirmed by a different account for that address; enroll it again", http.StatusUnauthorized)
			return
		}
		role := s.grants.role(dev.Email)
		if !s.roleAllows(w, r, dev.Email, role, need, now) {
			return
		}
		var rec workspaceRecord
		if scoped {
			if rec, err = s.memberOf(route, r.PathValue("ws"), dev.Email); err != nil {
				workspaceError(w, err)
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		ctx := context.WithValue(r.Context(), callerKey{}, caller{session{Email: dev.Email}, role})
		ctx = context.WithValue(ctx, deviceKey{}, dev)
		next(w, r.WithContext(ctx), rec, dev, body)
	}
}

// dual serves a route to a device-signed request when it carries the device
// header, and otherwise to a signed-in session with its CSRF check. Both
// paths apply the same role and membership rules. Writes from the session
// path read their body from r.Body; deviceHandler's body argument is nil
// there.
func (s *Server) dual(route string, need Role, maxBody int64, scoped bool, next deviceHandler) http.HandlerFunc {
	device := s.deviceSigned(route, need, maxBody, scoped, next)
	session := s.signedIn(need, func(w http.ResponseWriter, r *http.Request) {
		var rec workspaceRecord
		if scoped {
			var err error
			if rec, err = s.memberOf(route, r.PathValue("ws"), who(r).session.Email); err != nil {
				workspaceError(w, err)
				return
			}
		}
		next(w, r, rec, deviceRecord{}, nil)
	})
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerDevice) != "" {
			device(w, r)
			return
		}
		session(w, r)
	}
}

// deviceOnly serves a route to device-signed requests only: the action
// needs a key the browser does not hold (a signed blob from the Mac).
func (s *Server) deviceOnly(route string, need Role, maxBody int64, next deviceHandler) http.HandlerFunc {
	return s.deviceSigned(route, need, maxBody, true, next)
}

// asDevice adapts a session-path handler (it reads r.Body) to dual.
func asDevice(h func(http.ResponseWriter, *http.Request, workspaceRecord)) deviceHandler {
	return func(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
		h(w, r, rec)
	}
}

var b64std = base64.StdEncoding

func parseRequestSignature(r *http.Request) (teamkeys.RequestSignature, bool) {
	dev, ts, nonce, sig := r.Header.Get(headerDevice), r.Header.Get(headerTime), r.Header.Get(headerNonce), r.Header.Get(headerSignature)
	if dev == "" || ts == "" || nonce == "" || sig == "" || len(dev) > 64 {
		return teamkeys.RequestSignature{}, false
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return teamkeys.RequestSignature{}, false
	}
	n, err1 := b64std.DecodeString(nonce)
	s, err2 := b64std.DecodeString(sig)
	if err1 != nil || err2 != nil || len(n) < 16 || len(n) > 64 || len(s) != ed25519.SignatureSize {
		return teamkeys.RequestSignature{}, false
	}
	return teamkeys.RequestSignature{Device: dev, Timestamp: t, Nonce: n, Signature: s}, true
}

// SignedRequestHeaders returns the headers a device client sets for a
// request signed by teamkeys.DeviceKeys.SignRequest with this server's
// origin as the audience and the request URI (path and query) as the path.
func SignedRequestHeaders(sig teamkeys.RequestSignature) map[string]string {
	return map[string]string{
		headerDevice:    sig.Device,
		headerTime:      strconv.FormatInt(sig.Timestamp, 10),
		headerNonce:     b64std.EncodeToString(sig.Nonce),
		headerSignature: b64std.EncodeToString(sig.Signature),
	}
}

// SignedBodyHeaders is SignedRequestHeaders plus the body digest the
// signature covers; a request that carries a body must send both.
func SignedBodyHeaders(sig teamkeys.RequestSignature, body []byte) map[string]string {
	h := SignedRequestHeaders(sig)
	h[headerBodyDigest] = BodyDigestHeader(body)
	return h
}

// declaredBodyDigest is the body hash a device-signed request declares in
// its optional header. declared is false when the header is absent (a legacy
// client); ok is false when it is present but malformed.
func declaredBodyDigest(r *http.Request) (sum [sha256.Size]byte, declared, ok bool) {
	v := r.Header.Get(headerBodyDigest)
	if v == "" {
		return sum, false, true
	}
	raw, err := b64std.DecodeString(v)
	if err != nil || len(raw) != sha256.Size {
		return sum, true, false
	}
	return [sha256.Size]byte(raw), true, true
}

// BodyDigestHeader is the value of the body-digest header for a body.
func BodyDigestHeader(body []byte) string {
	sum := sha256.Sum256(body)
	return b64std.EncodeToString(sum[:])
}

// ConfirmPath is the stable browser address the Mac opens for the one
// browser step: GET ConfirmPath?code=<code>.
const ConfirmPath = "/devices/confirm"

var errNoPending = &statusError{http.StatusNotFound, "no device is waiting with that code for you; run enroll again on the Mac"}

// enroll takes a device's self-signed statement, made for this server's
// origin, with the email of the person who will confirm it, and returns a
// confirmation code and the address to confirm it at. The answer is the
// same whatever the email: it does not say who has an account.
func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	if reason := s.strictOrigin(r); reason != "" {
		http.Error(w, reason, http.StatusForbidden)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEnrollBody))
	if err != nil {
		http.Error(w, "enrollment request is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var in struct {
		Email     string `json:"email"`
		Statement string `json:"statement"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	email, emailOK := "", false
	if d.Decode(&in) == nil {
		email, emailOK = NormalizeEmail(in.Email)
	}
	signed, err := teamkeys.ParseSigned([]byte(in.Statement))
	if !emailOK || err != nil || !utf8.ValidString(in.Statement) {
		http.Error(w, `expected {"email": "<who confirms>", "statement": "<signed device statement>"}`, http.StatusBadRequest)
		return
	}
	st, err := teamkeys.VerifyStatement(signed, s.origin)
	if err != nil {
		http.Error(w, "device statement does not verify, or was not made for "+s.origin, http.StatusBadRequest)
		return
	}
	now := s.c.Now()
	code := newConfirmCode()
	if err := s.enrolling.put(pendingDevice{statement: in.Statement, device: st.Device, email: email, code: code, expires: now.Add(pendingTTL),
		addr: ipKey(s.clientAddr(r)), requested: now}, now); err != nil {
		workspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"schema_version": 1, "device": st.Device.ID,
		"fingerprint": st.Device.Fingerprint(), "code": code, "expires_at": stamp(now.Add(pendingTTL)),
		"confirm_url": s.origin + ConfirmPath + "?code=" + code})
}

// confirmPageCSP is the default policy with one change, for this page only:
// its single form may submit to this origin.
const confirmPageCSP = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// The confirmation is two typed steps so that a link cannot confirm
// anything: the page a link opens only asks for the code the Mac shows, and
// the page with the confirm button exists only as the answer to a typed code.
var confirmEntryHTML = template.Must(template.New("confirm-entry").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Confirm a device</title></head>
<body>
<h1>Confirm a new device for {{.Email}}</h1>
<p>Type the code your Mac shows. Do not confirm a device you did not start enrolling yourself.</p>
<form method="post" action="` + ConfirmPath + `"><label>Code <input type="text" name="code" autocomplete="off" autocapitalize="characters" required></label><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button type="submit">Look up this device</button></form>
</body></html>
`))

var confirmDetailsHTML = template.Must(template.New("confirm-details").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Confirm a device</title></head>
<body>
<h1>Confirm a new device for {{.Email}}</h1>
<p>Fingerprint: <code>{{.Fingerprint}}</code></p>
<p>Device: <code>{{.Device}}</code>.</p>
<p>The request to enroll it came from address <code>{{.Addr}}</code> at {{.Requested}}. This request expires at {{.Expires}}.</p>
<p>Confirm only if the fingerprint matches what your Mac shows and you started this yourself. A confirmed device keeps your role until you or an Admin revoke it.</p>
<form method="post" action="` + ConfirmPath + `"><input type="hidden" name="code" value="{{.Code}}"><input type="hidden" name="confirm" value="1"><input type="hidden" name="csrf_token" value="{{.CSRF}}"><button type="submit">Confirm this device</button></form>
</body></html>
`))

var confirmedHTML = template.Must(template.New("confirmed").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Device confirmed</title></head>
<body><h1>Device confirmed</h1><p>Device <code>{{.Device}}</code> is confirmed for {{.Email}}. You can close this page and return to your Mac.</p></body></html>
`))

// confirmPage is the one browser step's page: the code and fingerprint to
// match against the Mac, and one same-origin confirm button. A web client
// asking for JSON gets the same facts as JSON.
func (s *Server) confirmPage(w http.ResponseWriter, r *http.Request) {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		// Another site made the browser send this GET (the session cookie is
		// SameSite=Lax). It gets the entry form, no lookup, so it cannot
		// spend the person's wrong-code budget and lock out their real code.
		w.Header().Set("Content-Security-Policy", confirmPageCSP)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		confirmEntryHTML.Execute(w, map[string]string{"Email": who(r).session.Email, "CSRF": s.keys.csrfToken(who(r).session)})
		return
	}
	p, ok := s.lookupCode(w, r, r.URL.Query().Get("code"))
	if !ok {
		return
	}
	if accept := r.Header.Get("Accept"); strings.Contains(accept, "application/json") {
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "code": p.code, "device": p.device.ID,
			"fingerprint": p.device.Fingerprint(), "email": p.email, "expires_at": stamp(p.expires),
			"requested_from": p.addr, "requested_at": stamp(p.requested),
			"confirm": "POST /v1/devices with {\"code\": \"" + p.code + "\"}"})
		return
	}
	w.Header().Set("Content-Security-Policy", confirmPageCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// A link must never carry the code onward or offer the button: the code
	// is typed by the person, from their own Mac's screen.
	confirmEntryHTML.Execute(w, map[string]string{"Email": p.email, "CSRF": s.keys.csrfToken(who(r).session)})
}

// formCSRF is the CSRF check for the confirmation form: a browser form
// cannot set the API's header, so the token comes in a form field, and the
// Origin header must be present and exactly this server ("null" and a
// missing Origin are refused).
func (s *Server) formCSRF(r *http.Request, sess session) string {
	if r.Header.Get("Origin") != s.origin {
		return "the confirmation form must be sent from " + s.origin
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return "cross-site request refused"
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/x-www-form-urlencoded" {
		return "expected the confirmation form"
	}
	r.Body = http.MaxBytesReader(nil, r.Body, 4<<10)
	if r.ParseForm() != nil || !hmac.Equal([]byte(r.PostForm.Get("csrf_token")), []byte(s.keys.csrfToken(sess))) {
		return "missing or wrong csrf_token; reload the confirmation page"
	}
	return ""
}

// confirmForm is the confirm button's target.
func (s *Server) confirmForm(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lookupCode(w, r, r.PostForm.Get("code"))
	if !ok {
		return
	}
	if r.PostForm.Get("confirm") != "1" {
		// A typed code only earns the details and the confirm button.
		w.Header().Set("Content-Security-Policy", confirmPageCSP)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		confirmDetailsHTML.Execute(w, map[string]string{"Email": p.email, "Code": p.code, "Fingerprint": p.device.Fingerprint(),
			"Device": p.device.ID, "Addr": p.addr, "Requested": stamp(p.requested), "Expires": stamp(p.expires),
			"CSRF": s.keys.csrfToken(who(r).session)})
		return
	}
	if s.confirmPending(w, r, p) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		confirmedHTML.Execute(w, map[string]string{"Device": p.device.ID, "Email": p.email})
	}
}

// confirmDevice binds a pending device to the signed-in person who was
// named at enroll, by the code both sides showed (the API path).
func (s *Server) confirmDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if !readBody(w, r, &body) {
		return
	}
	p, ok := s.lookupCode(w, r, body.Code)
	if !ok {
		return
	}
	if s.confirmPending(w, r, p) {
		writeJSON(w, http.StatusCreated, map[string]any{"schema_version": 1, "device": p.device.ID, "email": p.email,
			"fingerprint": p.device.Fingerprint()})
	}
}

// confirmPending stores the device for the signed-in person, audited.
func (s *Server) confirmPending(w http.ResponseWriter, r *http.Request, p pendingDevice) bool {
	sess := who(r).session
	email := sess.Email
	return s.audited(w, r, "device.enroll", p.device.ID, func() error {
		rec := deviceRecord{Schema: 1, ID: p.device.ID, Email: email, Subject: sess.Subject, SignPub: p.device.SignPub,
			EncPub: p.device.EncPub, State: deviceActive, ConfirmedAt: stamp(s.c.Now()), Statement: p.statement}
		// The role check ran before the body was read. Check the grant again
		// where the device is added, under the objects lock that a grant
		// revoke also holds while it ends the person's devices.
		if err := s.objects.addDeviceIf(rec, func() error { return s.grantStillHolds(sess) }); err != nil {
			return err
		}
		s.enrolling.drop(p.code)
		return nil
	})
}

var errGrantGone = &statusError{http.StatusForbidden, "your role was revoked or changed while this request was running; sign in again"}

// grantStillHolds reports whether sess still stands on a granted role: the
// role exists, the session was not ended since, and the role is still bound
// to this issuer account (a revoke clears the binding, so a re-grant is a
// different standing from the one the session was checked against).
func (s *Server) grantStillHolds(sess session) error {
	if !s.grants.role(sess.Email).atLeast(RoleViewer) || sess.IssuedAt < s.grants.sessionFloor(sess.Email) ||
		s.grants.subject(sess.Email) != sess.Subject || sess.Subject == "" {
		return errGrantGone
	}
	return nil
}

// listDevices names the devices of the workspace's current members, with
// their statements, for the owner's Mac to check before admitting them.
func (s *Server) listDevices(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "devices": s.objects.devicesOf(rec.Members)})
}

// myDevices lists the signed-in person's own devices, so one they no longer
// use or did not mean to confirm can be found and ended.
func (s *Server) myDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "devices": s.objects.devicesOfPerson(who(r).session.Email)})
}

// revokeMyDevice lets a person end one of their own devices. Anyone else's
// device is the same 404 as a missing one.
func (s *Server) revokeMyDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("device")
	if dev, ok := s.objects.device(id); !ok || dev.Email != who(r).session.Email {
		workspaceError(w, errNoDevice)
		return
	}
	var frozen []frozenBoard
	ok := s.audited(w, r, "device.revoke.self", id, func() (err error) {
		frozen, err = s.objects.revoke(id, s.c.Now())
		return err
	})
	s.auditFrozen(r, frozen)
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

var errNoDevice = &statusError{http.StatusNotFound, "device not found"}

// revokeDevice ends a device everywhere and freezes its boards.
func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("device")
	if !deviceIDShape.MatchString(id) {
		workspaceError(w, errNoDevice)
		return
	}
	var frozen []frozenBoard
	ok := s.audited(w, r, "device.revoke", id, func() (err error) {
		frozen, err = s.objects.revoke(id, s.c.Now())
		return err
	})
	s.auditFrozen(r, frozen)
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

// auditFrozen writes one board.freeze line per board a removal or
// revocation froze, by the person who caused it (design 3.5).
func (s *Server) auditFrozen(r *http.Request, frozen []frozenBoard) {
	c := who(r)
	for _, f := range frozen {
		s.audit.append(AuditEntry{Time: stamp(s.c.Now()), Actor: c.session.Email, Role: string(c.role),
			Action: "board.freeze", Object: f.object(), Outcome: "ok"})
	}
}
