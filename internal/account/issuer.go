package account

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
	"github.com/CommandemAI/commandem/internal/store"
)

const (
	idTokenTTL    = 5 * time.Minute
	authCodeTTL   = time.Minute
	keyRotateAge  = 90 * 24 * time.Hour
	keyRetireKeep = 24 * time.Hour
	authzCookie   = "__Host-commandem_account_authz"
	maxAuthzQuery = 2048
)

// signingKey is one ES256 key. Retired is zero for the active key; a
// retired key's public half stays published for keyRetireKeep so tokens
// signed just before a rotation still verify.
type signingKey struct {
	Kid     string `json:"kid"`
	Created int64  `json:"created"` // Unix milliseconds
	Retired int64  `json:"retired,omitempty"`
	PKCS8   string `json:"pkcs8"`

	private *ecdsa.PrivateKey
}

type keyFile struct {
	Schema int           `json:"schema_version"`
	Keys   []*signingKey `json:"keys"`
}

// keyring holds the issuer's signing keys in DataDir/keys/signing.json.
type keyring struct {
	mu   sync.Mutex
	path string
	keys []*signingKey
}

func openKeyring(dir string, now time.Time) (*keyring, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	k := &keyring{path: filepath.Join(dir, "signing.json")}
	var err error
	k.keys, err = readSigningKeys(k.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err := k.active(now); err != nil {
		return nil, err
	}
	return k, nil
}

// readSigningKeys validates stored keys without creating or rotating one.
func readSigningKeys(path string) ([]*signingKey, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := checkPrivate(path, info); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file keyFile
	// An unreadable key file stops the start. Quarantining it would
	// silently change the keys every team server trusts.
	if json.Unmarshal(data, &file) != nil || file.Schema < 1 {
		return nil, fmt.Errorf("%s is not a signing key file; restore it from a backup, or move it away to start with new keys (every team server then fetches the new keys)", path)
	}
	if file.Schema > stateSchema {
		return nil, fmt.Errorf("%s has schema %d, newer than this server understands (%d)", path, file.Schema, stateSchema)
	}
	for _, key := range file.Keys {
		if key == nil {
			return nil, fmt.Errorf("%s contains an empty signing key entry", path)
		}
		der, err := base64.StdEncoding.DecodeString(key.PKCS8)
		if err != nil {
			return nil, fmt.Errorf("%s: key %s is damaged", path, key.Kid)
		}
		parsed, err := x509.ParsePKCS8PrivateKey(der)
		private, ok := parsed.(*ecdsa.PrivateKey)
		if err != nil || !ok || private.Curve != elliptic.P256() {
			return nil, fmt.Errorf("%s: key %s is not a P-256 key", path, key.Kid)
		}
		key.private = private
	}
	return file.Keys, nil
}

func (k *keyring) saveLocked(keys []*signingKey) error {
	data, err := json.MarshalIndent(keyFile{Schema: stateSchema, Keys: keys}, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(k.path, data, 0o600); err != nil {
		return err
	}
	k.keys = keys
	return nil
}

// active returns the key to sign with, rotating when there is none or the
// current one has reached keyRotateAge, and dropping keys retired for
// longer than keyRetireKeep.
func (k *keyring) active(now time.Time) (*signingKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var current *signingKey
	for _, key := range k.keys {
		if key.Retired == 0 {
			current = key
		}
	}
	if current != nil && now.UnixMilli()-current.Created < keyRotateAge.Milliseconds() {
		return current, nil
	}
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, err
	}
	fresh := &signingKey{Kid: newID()[:16], Created: now.UnixMilli(), PKCS8: base64.StdEncoding.EncodeToString(der), private: private}
	next := []*signingKey{}
	for _, key := range k.keys {
		copied := *key
		if copied.Retired == 0 {
			copied.Retired = now.UnixMilli()
		}
		if now.UnixMilli()-copied.Retired < keyRetireKeep.Milliseconds() {
			next = append(next, &copied)
		}
	}
	next = append(next, fresh)
	if err := k.saveLocked(next); err != nil {
		return nil, err
	}
	return fresh, nil
}

// jwks is the public key set: the active key and any recently retired one.
func (k *keyring) jwks(now time.Time) map[string]any {
	k.mu.Lock()
	defer k.mu.Unlock()
	keys := []any{}
	for _, key := range k.keys {
		if key.Retired != 0 && now.UnixMilli()-key.Retired >= keyRetireKeep.Milliseconds() {
			continue
		}
		x, y := make([]byte, 32), make([]byte, 32)
		key.private.X.FillBytes(x)
		key.private.Y.FillBytes(y)
		keys = append(keys, map[string]string{"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": key.Kid,
			"x": b64.EncodeToString(x), "y": b64.EncodeToString(y)})
	}
	return map[string]any{"keys": keys}
}

// authCode is a pending authorization: everything the token endpoint must
// match before it signs anything.
type authCode struct {
	client, redirect, challenge, nonce, account, org string
}

func (t *teams) discovery(w http.ResponseWriter, r *http.Request) {
	o := t.s.origin
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": o, "authorization_endpoint": o + "/oauth/authorize", "token_endpoint": o + "/oauth/token", "jwks_uri": o + "/oauth/jwks",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code"},
		"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"ES256"},
		"scopes_supported": []string{"openid", "email"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"client_secret_basic", "client_secret_post"},
		"claims_supported":                               []string{"iss", "sub", "aud", "exp", "iat", "nonce", "email", "email_verified", "org", "groups"},
		"authorization_response_iss_parameter_supported": true,
	})
}

func (t *teams) jwks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, t.keys.jwks(t.s.c.Now()))
}

var opaqueShape = regexp.MustCompile(`^[\x20-\x7e]{0,512}$`)

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// authorize is the OIDC authorization endpoint. The client and its exact
// redirect URI are checked before anything is sent anywhere: until they
// match a registration, errors are shown here and never redirected.
func (t *teams) authorize(w http.ResponseWriter, r *http.Request) {
	s, q, now := t.s, r.URL.Query(), t.s.c.Now()
	org := t.orgs.byClient(q.Get("client_id"))
	var client *Client
	if org != nil {
		client = org.client(q.Get("client_id"))
	}
	redirect := q.Get("redirect_uri")
	if client == nil || !containsString(client.RedirectURIs, redirect) || len(r.URL.RawQuery) > maxAuthzQuery {
		http.Error(w, "unknown client or redirect URI", http.StatusBadRequest)
		return
	}
	back := func(values url.Values) {
		values.Set("iss", s.origin)
		if state := q.Get("state"); state != "" {
			values.Set("state", state)
		}
		target, _ := withQuery(redirect, values)
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
	switch {
	case q.Get("response_type") != "code", !containsString(strings.Fields(q.Get("scope")), "openid"),
		!opaqueShape.MatchString(q.Get("state")), !opaqueShape.MatchString(q.Get("nonce")):
		back(url.Values{"error": {"invalid_request"}})
		return
	case q.Get("code_challenge_method") != "S256" || !challengeShape.MatchString(q.Get("code_challenge")):
		// PKCE is required of every client, S256 only.
		back(url.Values{"error": {"invalid_request"}, "error_description": {"PKCE with S256 is required"}})
		return
	}
	c, ok := s.authenticate(r)
	if !ok || !c.cookie {
		// Sign in first, then come back to this same request. The request
		// rides in a sealed cookie and is checked again from the top.
		setCookie(w, authzCookie, t.sealAuthz(r.URL.RawQuery, now), loginTTL, http.SameSiteLaxMode)
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	setCookie(w, authzCookie, "", 0, http.SameSiteLaxMode)
	if org.role(c.account.ID) == "" {
		// Not a member: no code. The team server sees access_denied.
		back(url.Values{"error": {"access_denied"}})
		return
	}
	code := randomToken()
	if !t.codes.put(code, authCode{client.ID, redirect, q.Get("code_challenge"), q.Get("nonce"), c.account.ID, org.ID}, now.Add(authCodeTTL).UnixMilli(), now) {
		back(url.Values{"error": {"temporarily_unavailable"}})
		return
	}
	back(url.Values{"code": {code}})
}

type authzState struct {
	Query  string `json:"q"`
	Expiry int64  `json:"exp"`
}

func (t *teams) sealAuthz(query string, now time.Time) string {
	plain, _ := json.Marshal(authzState{query, now.Add(loginTTL).UnixMilli()})
	nonce := make([]byte, t.s.keys.seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b64.EncodeToString(t.s.keys.seal.Seal(nonce, nonce, plain, []byte(authzCookie)))
}

// resume returns where a just-signed-in browser should go: back to the
// authorization request it arrived with, or "".
func (t *teams) resume(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie(authzCookie)
	if err != nil {
		return ""
	}
	setCookie(w, authzCookie, "", 0, http.SameSiteLaxMode)
	seal := t.s.keys.seal
	raw, err := b64.DecodeString(cookie.Value)
	if err != nil || len(raw) < seal.NonceSize() {
		return ""
	}
	plain, err := seal.Open(nil, raw[:seal.NonceSize()], raw[seal.NonceSize():], []byte(authzCookie))
	var state authzState
	if err != nil || json.Unmarshal(plain, &state) != nil || t.s.c.Now().UnixMilli() >= state.Expiry {
		return ""
	}
	// A fixed local path plus the saved query: never a caller-chosen host.
	return "/oauth/authorize?" + state.Query
}

func tokenError(w http.ResponseWriter, status int, code string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="token"`)
	}
	writeJSON(w, status, map[string]string{"error": code})
}

// token is the OIDC token endpoint: one authorization code, once, for the
// client it was issued to, with that client's secret and the PKCE verifier.
func (t *teams) token(w http.ResponseWriter, r *http.Request) {
	s, now := t.s, t.s.c.Now()
	r.Body = http.MaxBytesReader(w, r.Body, maxCallbackBody)
	if !formRequest(r) || r.ParseForm() != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	form := r.PostForm
	clientID, secret := form.Get("client_id"), form.Get("client_secret")
	if id, pass, basic := r.BasicAuth(); basic {
		// RFC 6749 form-encodes both halves before the Basic encoding.
		id, err1 := url.QueryUnescape(id)
		pass, err2 := url.QueryUnescape(pass)
		if err1 != nil || err2 != nil || (clientID != "" && clientID != id) {
			tokenError(w, http.StatusUnauthorized, "invalid_client")
			return
		}
		clientID, secret = id, pass
	}
	org := t.orgs.byClient(clientID)
	var client *Client
	if org != nil {
		client = org.client(clientID)
	}
	if client == nil || secret == "" || !hmac.Equal([]byte(hashToken(secret)), []byte(client.SecretHash)) {
		tokenError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	if form.Get("grant_type") != "authorization_code" {
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type")
		return
	}
	// The code is spent by this attempt whatever comes next.
	pending, ok := t.codes.take(form.Get("code"), now)
	if !ok || pending.client != client.ID || pending.redirect != form.Get("redirect_uri") ||
		!hmac.Equal([]byte(s256(form.Get("code_verifier"))), []byte(pending.challenge)) {
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	// Membership is read again now: a person removed after the code was
	// issued gets no token.
	acct := s.accounts.get(pending.account)
	var member *Member
	if acct != nil {
		member = org.member(acct.ID)
	}
	if member == nil || pending.org != org.ID {
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	// Only an address a provider vouched for recently is claimed as verified.
	email := acct.freshAddress(member.Email, now)
	key, err := t.keys.active(now)
	if err != nil {
		s.logf("signing key: %v", err)
		tokenError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	claims := map[string]any{"iss": s.origin, "sub": acct.ID, "aud": client.ID, "iat": now.Unix(), "exp": now.Add(idTokenTTL).Unix(),
		"org": org.ID, "groups": []string{string(member.Role)}}
	if email != "" {
		claims["email"], claims["email_verified"] = email, true
	} else {
		claims["email_verified"] = false
	}
	if pending.nonce != "" {
		claims["nonce"] = pending.nonce
	}
	idToken, err := signES256(key.private, key.Kid, claims)
	if err != nil {
		tokenError(w, http.StatusServiceUnavailable, "temporarily_unavailable")
		return
	}
	t.record(org.ID, serverteam.AuditEntry{Actor: acct.ID, Role: string(member.Role), Action: "oidc.token", Object: client.ID, Outcome: "ok"})
	// The access token opens nothing: there is no resource endpoint. The
	// field is here because the protocol requires one.
	writeJSON(w, http.StatusOK, map[string]any{"id_token": idToken, "access_token": randomToken(), "token_type": "Bearer", "expires_in": int(idTokenTTL.Seconds())})
}
