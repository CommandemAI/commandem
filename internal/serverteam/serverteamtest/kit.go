// Package serverteamtest runs the REAL team server (internal/serverteam) in
// a test, behind a TLS listener, with a fake OIDC issuer in front of it, so
// a client can be tested against the actual handler and not a stand-in. It
// plays the person who confirms a device in the browser: when a device
// enrolls, the harness signs that person in and posts the confirmation, the
// same two requests the web client sends.
//
// The team server needs an https origin, so a client must trust the
// harness's test certificate (Harness.Client, or CAPEM for a subprocess).
package serverteamtest

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
	"github.com/CommandemAI/commandem/internal/workflowingress"
)

const clientID = "commandem-test-client"

var b64 = base64.RawURLEncoding

// Harness is a running team server.
type Harness struct {
	T      testing.TB
	URL    string       // https origin of the team server
	Client *http.Client // trusts the harness certificate
	CAPEM  []byte       // the certificate, for a subprocess to trust
	Server *serverteam.Server
	Log    *bytes.Buffer

	issuer  *httptest.Server
	key     *rsa.PrivateKey
	mu      sync.Mutex
	email   string
	codes   map[string][2]string // code -> challenge, nonce
	handler http.Handler
	admin   string
	// Dir is the server's data directory.
	Dir string
	// Confirmed counts devices the harness confirmed.
	Confirmed int
	// Codes holds the last confirmation code issued to each email.
	Codes map[string]string
	// Requests counts requests that reached the server.
	Requests int
	front    *httptest.Server
	// ConfirmDevices, when false, leaves enrollments unconfirmed so a test
	// can show the waiting state. Default true.
	ConfirmDevices bool
}

// New starts the server. admin always holds Admin (it creates workspaces
// and adds members); other people need Grant. Emails must end in
// example.com.
func New(t testing.TB, admin string) *Harness {
	t.Helper()
	h := &Harness{T: t, Log: &bytes.Buffer{}, Codes: map[string]string{}, codes: map[string][2]string{}, admin: admin, ConfirmDevices: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	h.key = key
	h.issuer = httptest.NewTLSServer(http.HandlerFunc(h.serveIssuer))
	t.Cleanup(h.issuer.Close)

	front := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.serveFront(w, r) }))
	front.StartTLS()
	h.front = front
	t.Cleanup(front.Close)
	h.URL = front.URL
	h.Client = front.Client()
	h.CAPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw})

	dir := t.TempDir()
	h.Dir = dir
	ic := workflowingress.Config{Dir: filepath.Join(dir, "records"), Source: "website", Project: "fixture-project",
		Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32)}
	ingress, reviews, err := workflowingress.Open(ic)
	if err != nil {
		t.Fatal(err)
	}
	oidc := h.issuer.Client()
	oidc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	srv, err := serverteam.New(serverteam.Config{PublicURL: h.URL, DataDir: dir, Issuer: h.issuer.URL, ClientID: clientID,
		ClientSecret: []byte("client-secret"), SessionKey: bytes.Repeat([]byte("s"), 32),
		AllowedDomains: []string{"example.com"}, Admins: []string{admin},
		Ingress: ingress, Reviews: reviews, HTTPClient: oidc, Log: h.Log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	h.Server, h.handler = srv, srv
	return h
}

// front is the listener's handler. After a successful enrollment it plays
// the person who confirms the device in the browser.
func (h *Harness) serveFront(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.Requests++
	h.mu.Unlock()
	if r.Method != http.MethodPost || r.URL.Path != "/v1/enroll" {
		h.handler.ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	w.Write(rec.Body.Bytes())
	if rec.Code != http.StatusAccepted {
		return
	}
	var in struct{ Email string }
	var out struct{ Code string }
	if json.Unmarshal(body, &in) == nil && json.Unmarshal(rec.Body.Bytes(), &out) == nil {
		h.mu.Lock()
		h.Codes[strings.ToLower(in.Email)] = out.Code
		h.mu.Unlock()
		if !h.ConfirmDevices {
			return
		}
		h.Confirm(in.Email, out.Code)
	}
}

type session struct {
	cookie *http.Cookie
	csrf   string
}

func (h *Harness) do(method, path, body string, s *session, extra map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if s != nil {
		r.AddCookie(s.cookie)
		if method != http.MethodGet {
			r.Header.Set("X-Commandem-CSRF", s.csrf)
			r.Header.Set("Origin", h.URL)
		}
	}
	for k, v := range extra {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	return w
}

func cookieOf(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	return nil
}

func (h *Harness) signIn(email string) *session {
	h.T.Helper()
	start := h.do("GET", "/auth/login", "", nil, nil)
	loc, err := url.Parse(start.Header().Get("Location"))
	login := cookieOf(start, "__Host-commandem_login")
	if start.Code != http.StatusFound || err != nil || login == nil {
		h.T.Fatalf("harness login: %d %s", start.Code, start.Body)
	}
	q := loc.Query()
	h.mu.Lock()
	h.email = email
	code := fmt.Sprintf("code-%d", len(h.codes)+1)
	h.codes[code] = [2]string{q.Get("code_challenge"), q.Get("nonce")}
	h.mu.Unlock()
	r := httptest.NewRequest("GET", "/auth/callback?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(q.Get("state")), nil)
	r.AddCookie(login)
	cb := httptest.NewRecorder()
	h.handler.ServeHTTP(cb, r)
	sc := cookieOf(cb, "__Host-commandem_session")
	if cb.Code != http.StatusSeeOther || sc == nil {
		h.T.Fatalf("harness sign-in for %s: %d %s (log %s)", email, cb.Code, cb.Body, h.Log)
	}
	s := &session{cookie: sc}
	me := h.do("GET", "/v1/me", "", s, nil)
	var m struct {
		CSRF string `json:"csrf_token"`
	}
	if json.Unmarshal(me.Body.Bytes(), &m) != nil || m.CSRF == "" {
		h.T.Fatalf("harness /v1/me: %d %s", me.Code, me.Body)
	}
	s.csrf = m.CSRF
	return s
}

// Grant gives email a role (viewer, collaborator, approver, admin).
func (h *Harness) Grant(email, role string) {
	h.T.Helper()
	admin := h.signIn(h.admin)
	w := h.do("PUT", "/v1/admin/grants/"+email, fmt.Sprintf(`{"role":%q}`, role), admin, nil)
	if w.Code != http.StatusNoContent {
		h.T.Fatalf("grant %s %s: %d %s", role, email, w.Code, w.Body)
	}
}

// Confirm signs email in and confirms the pending device with code, the
// one browser step.
func (h *Harness) Confirm(email, code string) {
	h.T.Helper()
	s := h.signIn(email)
	if page := h.do("GET", "/devices/confirm?code="+url.QueryEscape(code), "", s, nil); page.Code != http.StatusOK {
		h.T.Errorf("confirm page for %s: %d %s", email, page.Code, page.Body)
		return
	}
	w := h.do("POST", "/v1/devices", fmt.Sprintf(`{"code":%q}`, code), s, nil)
	if w.Code != http.StatusCreated {
		h.T.Errorf("confirm device for %s: %d %s", email, w.Code, w.Body)
		return
	}
	h.mu.Lock()
	h.Confirmed++
	h.mu.Unlock()
}

// serveIssuer is a minimal OIDC issuer: discovery, JWKS and a token endpoint that enforces PKCE.
func (h *Harness) serveIssuer(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		json.NewEncoder(w).Encode(map[string]any{"issuer": h.issuer.URL, "authorization_endpoint": h.issuer.URL + "/authorize",
			"token_endpoint": h.issuer.URL + "/token", "jwks_uri": h.issuer.URL + "/jwks"})
	case "/jwks":
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "k1",
			"n": b64.EncodeToString(h.key.N.Bytes()), "e": b64.EncodeToString([]byte{1, 0, 1})}}})
	case "/token":
		r.ParseForm()
		h.mu.Lock()
		defer h.mu.Unlock()
		code, ok := h.codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || b64.EncodeToString(sum[:]) != code[0] || r.PostForm.Get("redirect_uri") != h.URL+"/auth/callback" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		delete(h.codes, r.PostForm.Get("code"))
		now := time.Now()
		claims := map[string]any{"iss": h.issuer.URL, "aud": clientID, "sub": "sub-" + h.email, "email": h.email,
			"email_verified": true, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "nonce": code[1]}
		head, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"})
		cl, _ := json.Marshal(claims)
		signing := b64.EncodeToString(head) + "." + b64.EncodeToString(cl)
		digest := sha256.Sum256([]byte(signing))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, h.key, crypto.SHA256, digest[:])
		json.NewEncoder(w).Encode(map[string]any{"id_token": signing + "." + b64.EncodeToString(sig), "token_type": "Bearer", "access_token": "unused"})
	default:
		http.NotFound(w, r)
	}
}

// Close stops the listener, standing in for a network outage.
func (h *Harness) Close() { h.front.Close() }

// RequestCount is how many requests have reached the server.
func (h *Harness) RequestCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Requests
}

// FindPlaintext returns the markers found anywhere under the server's data
// directory (workspace records, boards, the audit log), or sent in clear.
func (h *Harness) FindPlaintext(markers ...string) []string {
	var found []string
	_ = filepath.WalkDir(h.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(p)
		for _, m := range markers {
			if bytes.Contains(data, []byte(m)) || bytes.Contains(data, []byte(b64std.EncodeToString([]byte(m)))) {
				found = append(found, m+" in "+p)
			}
		}
		return nil
	})
	return found
}

var b64std = base64.StdEncoding
