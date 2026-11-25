package account

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testOrigin     = "https://account.example.test"
	googleClient   = "google-client"
	appleClient    = "ai.commandem.account"
	githubClient   = "github-client"
	appleTeam      = "TEAM123456"
	appleKeyID     = "KEY1234567"
	providerSecret = "provider-secret"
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
	keyOnce  sync.Once
	rsaKey   *rsa.PrivateKey
	appleKey *ecdsa.PrivateKey
	applePEM []byte
)

func testKeys() {
	keyOnce.Do(func() {
		var err error
		if rsaKey, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			panic(err)
		}
		if appleKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			panic(err)
		}
		der, err := x509.MarshalPKCS8PrivateKey(appleKey)
		if err != nil {
			panic(err)
		}
		applePEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	})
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

// person is who the fake provider says is signing in.
type person struct {
	sub, email string
	unverified bool
}

type pendingCode struct {
	challenge, nonce string
	who              person
}

// fakeOIDC is Google or Apple run inside the test: discovery, JWKS and a
// token endpoint that enforces PKCE and the client secret. In Apple mode
// the client secret must be a fresh ES256 token signed by the team's key.
type fakeOIDC struct {
	t        *testing.T
	srv      *httptest.Server
	clock    *clock
	clientID string
	apple    bool
	origin   string // the account service's public origin

	mu     sync.Mutex
	codes  map[string]pendingCode
	mutate func(claims map[string]any)
	key    *rsa.PrivateKey
}

func newFakeOIDC(t *testing.T, c *clock, clientID string, apple bool) *fakeOIDC {
	testKeys()
	f := &fakeOIDC{t: t, clock: c, clientID: clientID, apple: apple, origin: testOrigin, codes: map[string]pendingCode{}, key: rsaKey}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize",
			"token_endpoint": f.srv.URL + "/token", "jwks_uri": f.srv.URL + "/jwks"})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "key-1",
			"n": b64.EncodeToString(rsaKey.N.Bytes()), "e": b64.EncodeToString([]byte{1, 0, 1})}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r.ParseForm()
		code, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		if !ok || r.PostForm.Get("grant_type") != "authorization_code" || s256(r.PostForm.Get("code_verifier")) != code.challenge ||
			r.PostForm.Get("client_id") != f.clientID || !f.secretOK(r.PostForm.Get("client_secret")) ||
			!strings.HasPrefix(r.PostForm.Get("redirect_uri"), f.origin+"/auth/callback/") || r.Header.Get("Authorization") != "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		now := f.clock.Now()
		claims := map[string]any{"iss": f.srv.URL, "aud": f.clientID, "sub": code.who.sub, "email": code.who.email,
			"email_verified": !code.who.unverified, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "nonce": code.nonce}
		if f.apple {
			// Apple sends email_verified as a string.
			claims["email_verified"] = map[bool]string{true: "true", false: "false"}[!code.who.unverified]
			claims["is_private_email"] = "true"
		}
		if f.mutate != nil {
			f.mutate(claims)
		}
		json.NewEncoder(w).Encode(map[string]any{"id_token": signRS256(f.key, "key-1", claims), "token_type": "Bearer", "access_token": "unused"})
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOIDC) secretOK(secret string) bool {
	if !f.apple {
		return secret == providerSecret
	}
	parts := strings.Split(secret, ".")
	if len(parts) != 3 {
		return false
	}
	sig, _ := b64.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	var header struct{ Alg, Kid string }
	var claims struct {
		Iss, Aud, Sub string
		Exp           int64
	}
	headerJSON, _ := b64.DecodeString(parts[0])
	payload, _ := b64.DecodeString(parts[1])
	json.Unmarshal(headerJSON, &header)
	json.Unmarshal(payload, &claims)
	now := f.clock.Now().Unix()
	return len(sig) == 64 && header.Alg == "ES256" && header.Kid == appleKeyID && claims.Iss == appleTeam && claims.Aud == f.srv.URL &&
		claims.Sub == f.clientID && claims.Exp > now && claims.Exp <= now+600 &&
		ecdsa.Verify(&appleKey.PublicKey, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func (f *fakeOIDC) authorize(challenge, nonce string, who person) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := randomToken()
	f.codes[code] = pendingCode{challenge, nonce, who}
	return code
}

func (f *fakeOIDC) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

type githubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// fakeGitHub is GitHub's OAuth2 endpoints and the two API calls sign-in
// makes. A person's sub is their numeric id.
type fakeGitHub struct {
	srv    *httptest.Server
	origin string

	mu     sync.Mutex
	codes  map[string]pendingCode
	tokens map[string]person
	// emails overrides the address list for the next sign-in.
	emails []githubEmail
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{origin: testOrigin, codes: map[string]pendingCode{}, tokens: map[string]person{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r.ParseForm()
		code, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		if !ok || s256(r.PostForm.Get("code_verifier")) != code.challenge || r.PostForm.Get("client_id") != githubClient ||
			r.PostForm.Get("client_secret") != providerSecret || r.PostForm.Get("redirect_uri") != f.origin+"/auth/callback/github" {
			// GitHub answers 200 with an error field.
			json.NewEncoder(w).Encode(map[string]any{"error": "bad_verification_code"})
			return
		}
		token := randomToken()
		f.tokens[token] = code.who
		json.NewEncoder(w).Encode(map[string]any{"access_token": token, "token_type": "bearer", "scope": "user:email"})
	})
	user := func(w http.ResponseWriter, r *http.Request) (person, bool) {
		f.mu.Lock()
		defer f.mu.Unlock()
		who, ok := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		}
		return who, ok
	}
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if who, ok := user(w, r); ok {
			io.WriteString(w, `{"login":"someone","name":"A Real Name","id":`+who.sub+`}`)
		}
	})
	mux.HandleFunc("/user/emails", func(w http.ResponseWriter, r *http.Request) {
		who, ok := user(w, r)
		if !ok {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.emails != nil {
			json.NewEncoder(w).Encode(f.emails)
			return
		}
		json.NewEncoder(w).Encode([]githubEmail{{"other-" + who.email, false, true}, {who.email, true, !who.unverified}})
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

type env struct {
	t      *testing.T
	srv    *Server
	cfg    Config
	clock  *clock
	google *fakeOIDC
	apple  *fakeOIDC
	github *fakeGitHub
	log    *bytes.Buffer
}

func newEnv(t *testing.T, changes ...func(*Config)) *env {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	c := &clock{t: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}
	e := &env{t: t, clock: c, log: &bytes.Buffer{}, google: newFakeOIDC(t, c, googleClient, false),
		apple: newFakeOIDC(t, c, appleClient, true), github: newFakeGitHub(t)}
	client := e.google.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	e.cfg = Config{PublicURL: testOrigin, DataDir: t.TempDir(), SessionKey: bytes.Repeat([]byte("s"), 32),
		Google:     &OIDCProvider{Issuer: e.google.srv.URL, ClientID: googleClient, ClientSecret: []byte(providerSecret)},
		Apple:      &OIDCProvider{Issuer: e.apple.srv.URL, ClientID: appleClient, AppleTeamID: appleTeam, AppleKeyID: appleKeyID, AppleKeyPEM: applePEM},
		GitHub:     &GitHubProvider{ClientID: githubClient, ClientSecret: []byte(providerSecret), WebURL: e.github.srv.URL, APIURL: e.github.srv.URL},
		HTTPClient: client, Now: c.Now, Log: e.log}
	for _, change := range changes {
		change(&e.cfg)
	}
	e.google.origin, e.apple.origin, e.github.origin = e.cfg.PublicURL, e.cfg.PublicURL, e.cfg.PublicURL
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
	cookie *http.Cookie
	csrf   string
	id     string
	bearer string
}

type call struct {
	method, path, body string
	form               url.Values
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
	if c.form != nil {
		body = strings.NewReader(c.form.Encode())
	}
	r := httptest.NewRequest(c.method, c.path, body)
	if c.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if c.remote != "" {
		r.RemoteAddr = c.remote
	}
	if c.as != nil && c.as.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.as.bearer)
	} else if c.as != nil {
		r.AddCookie(c.as.cookie)
		if c.method != http.MethodGet && !c.noCSRF {
			r.Header.Set(csrfHeader, c.as.csrf)
			r.Header.Set("Origin", e.cfg.PublicURL)
		}
	}
	for _, cookie := range c.cookies {
		r.AddCookie(cookie)
	}
	for k, v := range c.header {
		r.Header.Set(k, v)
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

// attempt is one sign-in in flight.
type attempt struct {
	provider string
	login    *http.Cookie
	query    url.Values // what the server asked the provider for
	code     string
	result   *httptest.ResponseRecorder
}

// begin starts a sign-in (start is the response that redirects to the
// provider) and gets a code from the fake provider for who.
func (e *env) begin(provider string, start *httptest.ResponseRecorder, who person) *attempt {
	e.t.Helper()
	if start.Code != http.StatusSeeOther {
		e.t.Fatalf("%s login: %d %s", provider, start.Code, start.Body)
	}
	target, err := url.Parse(start.Header().Get("Location"))
	if err != nil {
		e.t.Fatal(err)
	}
	a := &attempt{provider: provider, login: findCookie(start, loginCookie), query: target.Query()}
	q := a.query
	if a.login == nil || q.Get("code_challenge_method") != "S256" || len(q.Get("state")) < 32 ||
		q.Get("redirect_uri") != e.cfg.PublicURL+"/auth/callback/"+provider {
		e.t.Fatalf("authorization request is wrong: %s", target)
	}
	switch provider {
	case ProviderGoogle:
		a.code = e.google.authorize(q.Get("code_challenge"), q.Get("nonce"), who)
	case ProviderApple:
		a.code = e.apple.authorize(q.Get("code_challenge"), q.Get("nonce"), who)
	case ProviderGitHub:
		e.github.mu.Lock()
		a.code = randomToken()
		e.github.codes[a.code] = pendingCode{q.Get("code_challenge"), "", who}
		e.github.mu.Unlock()
	}
	return a
}

// finish returns to the callback the way the provider would: a GET with a
// query, or for Apple a cross-site POST that carries no Lax cookie.
func (e *env) finish(a *attempt) *httptest.ResponseRecorder {
	answer := url.Values{"code": {a.code}, "state": {a.query.Get("state")}}
	if a.provider == ProviderApple {
		answer.Set("user", `{"name":{"firstName":"A Real","lastName":"Name"}}`)
		a.result = e.do(call{method: "POST", path: "/auth/callback/apple", form: answer, cookies: []*http.Cookie{a.login},
			header: map[string]string{"Origin": "https://appleid.apple.com", "Sec-Fetch-Site": "cross-site"}})
	} else {
		a.result = e.do(call{method: "GET", path: "/auth/callback/" + a.provider + "?" + answer.Encode(), cookies: []*http.Cookie{a.login}})
	}
	return a.result
}

func (e *env) try(provider string, who person) *attempt {
	e.t.Helper()
	a := e.begin(provider, e.do(call{method: "GET", path: "/auth/login/" + provider}), who)
	e.finish(a)
	return a
}

type meView struct {
	Account   accountView `json:"account"`
	CSRF      string      `json:"csrf_token"`
	Providers []string    `json:"providers"`
	Session   struct {
		Kind string `json:"kind"`
	} `json:"session"`
}

func (e *env) me(u *user) (meView, int) {
	var me meView
	w := e.do(call{method: "GET", path: "/v1/me", as: u})
	json.Unmarshal(w.Body.Bytes(), &me)
	return me, w.Code
}

func (e *env) signIn(provider string, who person) *user {
	e.t.Helper()
	a := e.try(provider, who)
	cookie := findCookie(a.result, sessionCookie)
	if a.result.Code != http.StatusSeeOther || cookie == nil {
		e.t.Fatalf("%s sign-in for %s: %d %s (log: %s)", provider, who.email, a.result.Code, a.result.Body, e.log)
	}
	u := &user{cookie: cookie}
	me, code := e.me(u)
	if code != http.StatusOK || me.CSRF == "" {
		e.t.Fatalf("me: %d", code)
	}
	u.csrf, u.id = me.CSRF, me.Account.ID
	return u
}

func refused(t *testing.T, a *attempt, wantBody string) {
	t.Helper()
	if a.result.Code != http.StatusBadRequest || findCookie(a.result, sessionCookie) != nil {
		t.Fatalf("want a refused sign-in, got %d %s", a.result.Code, a.result.Body)
	}
	if wantBody != "" && !strings.Contains(a.result.Body.String(), wantBody) {
		t.Fatalf("refusal says %q, want it to mention %q", a.result.Body, wantBody)
	}
}
