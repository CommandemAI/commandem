package serverteam

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

const (
	testClient = "commandem-test-client"
	testOrigin = "https://commandem.example.org"
	adminEmail = "root@example.org"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

var (
	keyOnce    sync.Once
	sharedKeys [3]*rsa.PrivateKey
)

// testKey returns one of a few RSA keys generated once per test run.
func testKey(t *testing.T, i int) *rsa.PrivateKey {
	t.Helper()
	keyOnce.Do(func() {
		for n := range sharedKeys {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			if err != nil {
				panic(err)
			}
			sharedKeys[n] = key
		}
	})
	return sharedKeys[i]
}

func jsonB64(v any) string {
	data, _ := json.Marshal(v)
	return b64.EncodeToString(data)
}

func signRS256(key *rsa.PrivateKey, kid string, claims map[string]any) string {
	body := jsonB64(map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"}) + "." + jsonB64(claims)
	digest := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return body + "." + b64.EncodeToString(sig)
}

type pendingCode struct{ challenge, nonce string }

// fakeIssuer is an OIDC issuer run inside the test: discovery, JWKS and a
// token endpoint that enforces PKCE. Tests change what it mints.
type fakeIssuer struct {
	t     *testing.T
	srv   *httptest.Server
	clock *clock

	mu        sync.Mutex
	key       *rsa.PrivateKey
	kid       string
	jwks      func() any
	codes     map[string]pendingCode
	reuse     bool                               // allow a code to be redeemed twice
	email     string                             // identity for the next token
	mutate    func(claims map[string]any)        // edit claims before signing
	mint      func(claims map[string]any) string // replace signing entirely
	jwksHits  int
	tokenAuth string
	discovery func(doc map[string]any)
}

func newFakeIssuer(t *testing.T, c *clock) *fakeIssuer {
	f := &fakeIssuer{t: t, clock: c, key: testKey(t, 0), kid: "key-1", codes: map[string]pendingCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		doc := map[string]any{"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize",
			"token_endpoint": f.srv.URL + "/token", "jwks_uri": f.srv.URL + "/jwks"}
		f.mu.Lock()
		if f.discovery != nil {
			f.discovery(doc)
		}
		f.mu.Unlock()
		json.NewEncoder(w).Encode(doc)
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.jwksHits++
		if f.jwks != nil {
			json.NewEncoder(w).Encode(f.jwks())
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{rsaJWK(f.kid, &f.key.PublicKey)}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r.ParseForm()
		f.tokenAuth = r.Header.Get("Authorization")
		code, ok := f.codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || r.PostForm.Get("grant_type") != "authorization_code" || b64.EncodeToString(sum[:]) != code.challenge ||
			r.PostForm.Get("redirect_uri") != testOrigin+"/auth/callback" || r.PostForm.Get("client_id") != testClient {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		if !f.reuse {
			delete(f.codes, r.PostForm.Get("code"))
		}
		now := f.clock.Now()
		claims := map[string]any{"iss": f.srv.URL, "aud": testClient, "sub": "sub-" + f.email, "email": f.email,
			"email_verified": true, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "nonce": code.nonce}
		if f.mutate != nil {
			f.mutate(claims)
		}
		token := ""
		if f.mint != nil {
			token = f.mint(claims)
		} else {
			token = signRS256(f.key, f.kid, claims)
		}
		json.NewEncoder(w).Encode(map[string]any{"id_token": token, "token_type": "Bearer", "access_token": "unused"})
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func rsaJWK(kid string, key *rsa.PublicKey) map[string]any {
	return map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
		"n": b64.EncodeToString(key.N.Bytes()), "e": b64.EncodeToString([]byte{1, 0, 1})}
}

// authorize plays the browser at the issuer: it records the PKCE challenge
// and nonce and hands back a one-time code.
func (f *fakeIssuer) authorize(challenge, nonce string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := randomToken()
	f.codes[code] = pendingCode{challenge, nonce}
	return code
}

func (f *fakeIssuer) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

type env struct {
	enrolls int
	t       *testing.T
	srv     *Server
	cfg     Config
	issuer  *fakeIssuer
	clock   *clock
	ingress workflowingress.Config
	log     *bytes.Buffer
}

func baseConfig(t *testing.T, c *clock, issuer *fakeIssuer, dataDir string) (Config, workflowingress.Config) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	ic := workflowingress.Config{Dir: filepath.Join(dataDir, "records"), Source: "website", Project: "fixture-project",
		Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32)}
	handler, reviews, err := workflowingress.Open(ic)
	if err != nil {
		t.Fatal(err)
	}
	client := issuer.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return Config{PublicURL: testOrigin, DataDir: dataDir, Issuer: issuer.srv.URL, ClientID: testClient,
		ClientSecret: []byte("client-secret"), SessionKey: bytes.Repeat([]byte("s"), 32),
		AllowedDomains: []string{"example.org"}, Admins: []string{adminEmail},
		Ingress: handler, Reviews: reviews, HTTPClient: client, Now: c.Now}, ic
}

func newEnv(t *testing.T, changes ...func(*Config)) *env {
	t.Helper()
	c := &clock{t: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}
	issuer := newFakeIssuer(t, c)
	cfg, ic := baseConfig(t, c, issuer, t.TempDir())
	e := &env{t: t, cfg: cfg, issuer: issuer, clock: c, ingress: ic, log: &bytes.Buffer{}}
	e.cfg.Log = e.log
	for _, change := range changes {
		change(&e.cfg)
	}
	e.restart()
	return e
}

// restart builds a new Server over the same data directory.
func (e *env) restart() {
	e.t.Helper()
	if e.srv != nil {
		e.srv.Close()
	}
	srv, err := New(e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.srv = srv
	e.t.Cleanup(func() { srv.Close() })
}

type user struct {
	email  string
	cookie *http.Cookie
	csrf   string
}

type call struct {
	method, path, body string
	as                 *user
	cookies            []*http.Cookie
	header             map[string]string
	remote             string
	noCSRF             bool
}

func (e *env) do(c call) *httptest.ResponseRecorder {
	var body io.Reader
	if c.body != "" {
		body = strings.NewReader(c.body)
	}
	r := httptest.NewRequest(c.method, c.path, body)
	if c.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.remote != "" {
		r.RemoteAddr = c.remote
	}
	if e.cfg.BehindProxy {
		r.Header.Set("X-Forwarded-Proto", "https")
	}
	if c.as != nil {
		r.AddCookie(c.as.cookie)
		if c.method != http.MethodGet && !c.noCSRF {
			r.Header.Set(csrfHeader, c.as.csrf)
			r.Header.Set("Origin", testOrigin)
		}
	}
	for _, cookie := range c.cookies {
		r.AddCookie(cookie)
	}
	for k, v := range c.header {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	return w
}

func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	return nil
}

type attempt struct {
	login    *http.Cookie
	callback string // path and query for /auth/callback
	result   *httptest.ResponseRecorder
}

// trySignIn runs the whole authorization code flow for email and returns the
// callback response, whatever it was.
func (e *env) trySignIn(email string) attempt {
	e.t.Helper()
	a := e.begin(email)
	a.result = e.do(call{method: "GET", path: a.callback, cookies: []*http.Cookie{a.login}})
	return a
}

// begin starts a sign-in and gets a code from the issuer, but does not
// return to the callback.
func (e *env) begin(email string) attempt {
	e.t.Helper()
	start := e.do(call{method: "GET", path: "/auth/login"})
	if start.Code != http.StatusFound {
		e.t.Fatalf("login: %d %s", start.Code, start.Body)
	}
	target, err := url.Parse(start.Header().Get("Location"))
	if err != nil {
		e.t.Fatal(err)
	}
	q := target.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("client_id") != testClient ||
		q.Get("redirect_uri") != testOrigin+"/auth/callback" || len(q.Get("state")) < 32 || len(q.Get("nonce")) < 32 {
		e.t.Fatalf("authorization request is wrong: %s", target)
	}
	a := attempt{login: findCookie(start, loginCookie)}
	if a.login == nil {
		e.t.Fatal("no sign-in cookie")
	}
	e.issuer.set(func() { e.issuer.email = email })
	code := e.issuer.authorize(q.Get("code_challenge"), q.Get("nonce"))
	a.callback = "/auth/callback?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(q.Get("state"))
	return a
}

func (e *env) signIn(email string) *user {
	e.t.Helper()
	a := e.trySignIn(email)
	cookie := findCookie(a.result, sessionCookie)
	if a.result.Code != http.StatusSeeOther || cookie == nil {
		e.t.Fatalf("sign-in for %s: %d %s (log: %s)", email, a.result.Code, a.result.Body, e.log)
	}
	u := &user{email: email, cookie: cookie}
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	w := e.do(call{method: "GET", path: "/v1/me", as: u})
	if json.Unmarshal(w.Body.Bytes(), &me) != nil || me.CSRF == "" {
		e.t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	u.csrf = me.CSRF
	return u
}

// member signs in email after the admin grants it role.
func (e *env) member(admin *user, email string, role Role) *user {
	e.t.Helper()
	if role != RoleNone {
		w := e.do(call{method: "PUT", path: "/v1/admin/grants/" + email, body: fmt.Sprintf(`{"role":%q}`, role), as: admin})
		if w.Code != http.StatusNoContent {
			e.t.Fatalf("grant %s to %s: %d %s", role, email, w.Code, w.Body)
		}
	}
	return e.signIn(email)
}

// stage submits one signed feedback event and returns its receipt ID.
func (e *env) stage(id string) string {
	e.t.Helper()
	body := fmt.Sprintf(`{"schema_version":1,"id":%q,"source":%q,"type":"feedback","payload":{"message":"private fixture"}}`, id, e.ingress.Source)
	mac := hmac.New(sha256.New, e.ingress.Secret)
	io.WriteString(mac, body)
	w := e.do(call{method: "POST", path: "/v1/events", body: body,
		header: map[string]string{"X-Commandem-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil))}})
	var got struct {
		ID string `json:"receipt_id"`
	}
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		e.t.Fatalf("stage %s: %d %s", id, w.Code, w.Body)
	}
	return got.ID
}
