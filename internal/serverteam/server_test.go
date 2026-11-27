package serverteam

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

func TestTeamModeRefusesIncompleteConfig(t *testing.T) {
	c := &clock{t: time.Now()}
	issuer := newFakeIssuer(t, c)
	good, _ := baseConfig(t, c, issuer, t.TempDir())
	if srv, err := New(good); err != nil {
		t.Fatalf("complete config refused: %v", err)
	} else {
		srv.Close()
	}
	for name, breakIt := range map[string]func(*Config){
		"no public URL":             func(c *Config) { c.PublicURL = "" },
		"plain HTTP public URL":     func(c *Config) { c.PublicURL = "http://commandem.example.org" },
		"public URL with a path":    func(c *Config) { c.PublicURL = testOrigin + "/app" },
		"no data directory":         func(c *Config) { c.DataDir = "" },
		"no issuer":                 func(c *Config) { c.Issuer = "" },
		"plain HTTP issuer":         func(c *Config) { c.Issuer = "http://issuer.example" },
		"no client ID":              func(c *Config) { c.ClientID = "" },
		"short session key":         func(c *Config) { c.SessionKey = []byte("short") },
		"no domain or group":        func(c *Config) { c.AllowedDomains = nil },
		"wildcard domain":           func(c *Config) { c.AllowedDomains = []string{"*"} },
		"no admin":                  func(c *Config) { c.Admins = nil },
		"admin is not an email":     func(c *Config) { c.Admins = []string{"root"} },
		"proxy without a header":    func(c *Config) { c.BehindProxy = true },
		"header without proxy":      func(c *Config) { c.ProxyIPHeader = "X-Forwarded-For" },
		"session longer than a day": func(c *Config) { c.SessionTTL = 48 * time.Hour },
		"scopes without openid":     func(c *Config) { c.Scopes = "email" },
		"no intake or review store": func(c *Config) { c.Reviews = nil },
	} {
		bad := good
		bad.AllowedDomains = append([]string(nil), good.AllowedDomains...)
		breakIt(&bad)
		if srv, err := New(bad); err == nil {
			srv.Close()
			t.Errorf("%s: started anyway", name)
		}
	}
}

func TestAuthorizationByRoleForEveryEndpoint(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.UserRate, c.IPRate = 10_000, 10_000 })
	admin := e.signIn(adminEmail)
	users := map[Role]*user{
		RoleNone:         e.member(admin, "none@example.org", RoleNone),
		RoleViewer:       e.member(admin, "viewer@example.org", RoleViewer),
		RoleCollaborator: e.member(admin, "collab@example.org", RoleCollaborator),
		RoleApprover:     e.member(admin, "approver@example.org", RoleApprover),
		RoleAdmin:        e.member(admin, "admin2@example.org", RoleAdmin),
	}
	order := []Role{RoleNone, RoleViewer, RoleCollaborator, RoleApprover, RoleAdmin}
	endpoints := []struct {
		method, path, body string
		need               Role
	}{
		{"GET", "/v1/me", "", RoleNone},
		{"GET", "/v1/reviews/pending", "", RoleViewer},
		{"GET", "/v1/reviews/%s", "", RoleViewer},
		{"POST", "/v1/reviews/%s/notes", `{"text":"note"}`, RoleCollaborator},
		{"POST", "/v1/reviews/%s/decision", `{"decision":"dismissed"}`, RoleApprover},
		{"GET", "/v1/admin/grants", "", RoleAdmin},
		{"PUT", "/v1/admin/grants/target@example.org", `{"role":"viewer"}`, RoleAdmin},
		{"DELETE", "/v1/admin/grants/target@example.org", "", RoleAdmin},
		{"GET", "/v1/admin/audit", "", RoleAdmin},
		// Last: signing out ends every session the user holds.
		{"POST", "/auth/logout", "", RoleNone},
	}
	n := 0
	for _, ep := range endpoints {
		// No session at all is 401 everywhere.
		path := ep.path
		if strings.Contains(path, "%s") {
			path = fmt.Sprintf(ep.path, strings.Repeat("0", 32))
		}
		if w := e.do(call{method: ep.method, path: path, body: ep.body}); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", ep.method, ep.path, w.Code)
		}
		for _, role := range order {
			path := ep.path
			if strings.Contains(path, "%s") {
				n++
				path = fmt.Sprintf(ep.path, e.stage(fmt.Sprintf("event-%d", n)))
			}
			w := e.do(call{method: ep.method, path: path, body: ep.body, as: users[role]})
			allowed := w.Code >= 200 && w.Code < 300
			if want := role.atLeast(ep.need); allowed != want || (!want && w.Code != http.StatusForbidden) {
				t.Errorf("%s %s as %q: %d, want allowed=%v", ep.method, ep.path, role, w.Code, want)
			}
		}
	}
	// The matrix must cover every session route the server registers.
	routes := 0
	for _, ep := range endpoints {
		if _, pattern := e.srv.mux.Handler(mustRequest(ep.method, strings.ReplaceAll(ep.path, "%s", strings.Repeat("0", 32)))); pattern != "" {
			routes++
		}
	}
	if routes != len(endpoints) || len(endpoints) != sessionRoutes {
		t.Fatalf("matrix covers %d of %d session routes", routes, sessionRoutes)
	}
}

func mustRequest(method, path string) *http.Request {
	r, err := http.NewRequest(method, path, nil)
	if err != nil {
		panic(err)
	}
	return r
}

func TestRevocationAppliesToTheNextRequest(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	u := e.member(admin, "approver@example.org", RoleApprover)
	first, second := e.stage("one"), e.stage("two")
	decide := func(id string) int {
		return e.do(call{method: "POST", path: "/v1/reviews/" + id + "/decision", body: `{"decision":"accepted"}`, as: u}).Code
	}
	if code := decide(first); code != http.StatusOK {
		t.Fatalf("approver decision: %d", code)
	}
	if w := e.do(call{method: "DELETE", path: "/v1/admin/grants/approver@example.org", as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	// Same cookie, no new sign-in, no clock movement.
	if code := decide(second); code != http.StatusForbidden {
		t.Fatalf("decision after revocation: %d, want 403", code)
	}
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: u}); w.Code != http.StatusForbidden {
		t.Fatalf("list after revocation: %d, want 403", w.Code)
	}
	// A downgrade applies the same way, and survives a restart.
	e.do(call{method: "PUT", path: "/v1/admin/grants/approver@example.org", body: `{"role":"viewer"}`, as: admin})
	e.restart()
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: u}); w.Code != http.StatusOK {
		t.Fatalf("viewer list after restart: %d", w.Code)
	}
	if code := decide(second); code != http.StatusForbidden {
		t.Fatalf("viewer decision: %d, want 403", code)
	}
}

func TestConfigAdminCannotBeChangedOverHTTP(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	second := e.member(admin, "admin2@example.org", RoleAdmin)
	for _, c := range []call{
		{method: "DELETE", path: "/v1/admin/grants/" + adminEmail, as: second},
		{method: "PUT", path: "/v1/admin/grants/" + adminEmail, body: `{"role":"viewer"}`, as: second},
	} {
		if w := e.do(c); w.Code != http.StatusConflict {
			t.Errorf("%s config admin: %d, want 409", c.method, w.Code)
		}
	}
	for _, body := range []string{`{"role":"owner"}`, `{"role":""}`, `{"role":"admin","extra":1}`, `not json`} {
		if w := e.do(call{method: "PUT", path: "/v1/admin/grants/x@example.org", body: body, as: admin}); w.Code != http.StatusBadRequest {
			t.Errorf("grant body %s: %d, want 400", body, w.Code)
		}
	}
	if w := e.do(call{method: "PUT", path: "/v1/admin/grants/not-an-email", body: `{"role":"viewer"}`, as: admin}); w.Code != http.StatusBadRequest {
		t.Errorf("grant to a non-email: %d", w.Code)
	}
}

func auditLines(t *testing.T, e *env) ([]byte, []AuditEntry) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []AuditEntry
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		var entry AuditEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("audit line is not JSON: %q", line)
		}
		entries = append(entries, entry)
	}
	return data, entries
}

func TestAuditLogRecordsGrantsRevocationsAndReviewActions(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	approver := e.member(admin, "approver@example.org", RoleApprover)
	viewer := e.member(admin, "viewer@example.org", RoleViewer)
	id, other := e.stage("one"), e.stage("two")
	before, _ := auditLines(t, e)

	e.do(call{method: "POST", path: "/v1/reviews/" + id + "/notes", body: `{"text":"secret note text"}`, as: approver})
	e.do(call{method: "POST", path: "/v1/reviews/" + id + "/decision", body: `{"decision":"accepted"}`, as: approver})
	e.do(call{method: "POST", path: "/v1/reviews/" + id + "/decision", body: `{"decision":"dismissed"}`, as: approver})  // already decided
	e.do(call{method: "POST", path: "/v1/reviews/" + other + "/decision", body: `{"decision":"dismissed"}`, as: viewer}) // not allowed
	e.do(call{method: "DELETE", path: "/v1/admin/grants/viewer@example.org", as: admin})

	after, entries := auditLines(t, e)
	if !bytes.HasPrefix(after, before) {
		t.Fatal("earlier audit bytes changed: the log was rewritten")
	}
	want := []AuditEntry{
		{Actor: adminEmail, Role: "admin", Action: "grant.set.approver", Object: "approver@example.org", Outcome: "ok"},
		{Actor: adminEmail, Role: "admin", Action: "grant.set.viewer", Object: "viewer@example.org", Outcome: "ok"},
		{Actor: "approver@example.org", Role: "approver", Action: "review.note", Object: id, Outcome: "ok"},
		{Actor: "approver@example.org", Role: "approver", Action: "review.accepted", Object: id, Outcome: "ok"},
		{Actor: "approver@example.org", Role: "approver", Action: "review.dismissed", Object: id, Outcome: "failed"},
		{Actor: "viewer@example.org", Role: "viewer", Action: "POST /v1/reviews/{id}/decision", Outcome: "denied"},
		{Actor: adminEmail, Role: "admin", Action: "grant.revoke", Object: "viewer@example.org", Outcome: "ok"},
	}
	at := 0
	for _, entry := range entries {
		if entry.Time == "" {
			t.Fatalf("entry without a time: %+v", entry)
		}
		entry.Time = ""
		if at < len(want) && entry == want[at] {
			at++
		}
	}
	if at != len(want) {
		t.Fatalf("audit log lacks, in order, %+v\nfull log:\n%s", want[at], after)
	}
	if bytes.Contains(after, []byte("secret note text")) || bytes.Contains(after, []byte("private fixture")) {
		t.Fatal("audit log holds content")
	}
	info, _ := os.Stat(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("audit log mode %v, want 0600", info.Mode().Perm())
	}
	// A torn last line from a crash is kept, and the next entry starts cleanly.
	e.srv.Close()
	file, _ := os.OpenFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	file.WriteString(`{"time":"torn`)
	file.Close()
	e.srv = nil
	e.restart()
	e.do(call{method: "DELETE", path: "/v1/admin/grants/approver@example.org", as: admin})
	data, _ := os.ReadFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
	if !bytes.HasPrefix(data, after) || !bytes.Contains(data, []byte("{\"time\":\"torn\n{")) || !bytes.HasSuffix(data, []byte("\"outcome\":\"ok\"}\n")) {
		t.Fatalf("torn line not preserved and closed off:\n%s", data[len(after):])
	}
	var page struct {
		Entries []AuditEntry `json:"entries"`
	}
	// The reader returns well-formed entries only, newest last.
	w := e.do(call{method: "GET", path: "/v1/admin/audit?limit=2", as: admin})
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Entries) != 2 || page.Entries[1].Action != "grant.revoke" {
		t.Fatalf("audit read: %d %s", w.Code, w.Body)
	}
}

func TestActionIsRefusedWhenTheAuditLogCannotBeWritten(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	id := e.stage("one")
	e.srv.audit.file.Close()
	if w := e.do(call{method: "POST", path: "/v1/reviews/" + id + "/decision", body: `{"decision":"accepted"}`, as: admin}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("decision without an audit log: %d", w.Code)
	}
	if w := e.do(call{method: "PUT", path: "/v1/admin/grants/x@example.org", body: `{"role":"admin"}`, as: admin}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("grant without an audit log: %d", w.Code)
	}
	if e.srv.grants.role("x@example.org") != RoleNone {
		t.Fatal("grant applied without an audit line")
	}
	if got, _ := e.cfg.Reviews.Get(id); got.Review != nil {
		t.Fatal("decision applied without an audit line")
	}
}

func TestCSRFProtectsCookieSessions(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	other := e.signIn(adminEmail)
	path := "/v1/admin/grants/target@example.org"
	for name, header := range map[string]map[string]string{
		"no token":                {"Origin": testOrigin},
		"wrong token":             {"Origin": testOrigin, csrfHeader: "AAAA"},
		"another session's token": {"Origin": testOrigin, csrfHeader: other.csrf},
		"another origin":          {"Origin": "https://evil.example", csrfHeader: admin.csrf},
		"sibling subdomain":       {"Origin": "https://x.commandem.example.org", csrfHeader: admin.csrf},
		"plain HTTP origin":       {"Origin": "http://commandem.example.org", csrfHeader: admin.csrf},
		"cross-site fetch":        {"Sec-Fetch-Site": "cross-site", csrfHeader: admin.csrf},
		"same-site fetch":         {"Sec-Fetch-Site": "same-site", csrfHeader: admin.csrf},
	} {
		w := e.do(call{method: "PUT", path: path, body: `{"role":"admin"}`, as: admin, noCSRF: true, header: header})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, w.Code)
		}
	}
	if e.srv.grants.role("target@example.org") != RoleNone {
		t.Fatal("a forged request granted a role")
	}
	if w := e.do(call{method: "PUT", path: path, body: `{"role":"viewer"}`, as: admin, noCSRF: true,
		header: map[string]string{"Content-Type": "text/plain", "Origin": testOrigin, csrfHeader: admin.csrf}}); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form-style content type: %d, want 415", w.Code)
	}
	if w := e.do(call{method: "PUT", path: path, body: `{"role":"viewer"}`, as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("genuine request: %d %s", w.Code, w.Body)
	}
	// A non-browser client sends no Origin; the token alone is required.
	if w := e.do(call{method: "DELETE", path: path, as: admin, noCSRF: true, header: map[string]string{csrfHeader: admin.csrf}}); w.Code != http.StatusNoContent {
		t.Fatalf("token without Origin: %d", w.Code)
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	for _, c := range []call{
		{method: "GET", path: "/v1/me", as: admin},
		{method: "GET", path: "/v1/me"},
		{method: "GET", path: "/nothing-here"},
		{method: "GET", path: "/healthz"},
		{method: "GET", path: "/auth/login"},
		{method: "POST", path: "/v1/events", body: "{}"},
	} {
		h := e.do(c).Header()
		if h.Get("Strict-Transport-Security") != "max-age=31536000" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") ||
			!strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
			h.Get("Referrer-Policy") != "same-origin" || !strings.Contains(h.Get("Cache-Control"), "no-store") {
			t.Errorf("%s %s lacks security headers: %v", c.method, c.path, h)
		}
	}
}

func TestRateLimitsPerAddressAndPerUser(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.IPRate, c.UserRate = 5, 1000 })
	hit := func(remote string) *int {
		code := e.do(call{method: "GET", path: "/v1/me", remote: remote}).Code
		return &code
	}
	for i := 0; i < 5; i++ {
		if code := *hit("203.0.113.9:1000"); code != http.StatusUnauthorized {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	w := e.do(call{method: "GET", path: "/v1/me", remote: "203.0.113.9:2000"})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("sixth request from one address: %d", w.Code)
	}
	if code := *hit("203.0.113.10:1000"); code != http.StatusUnauthorized {
		t.Fatalf("another address was limited too: %d", code)
	}
	// A forwarded header is not trusted outside proxy mode.
	if w := e.do(call{method: "GET", path: "/v1/me", remote: "203.0.113.9:1", header: map[string]string{"X-Forwarded-For": "198.51.100.1"}}); w.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed X-Forwarded-For dodged the limit: %d", w.Code)
	}
	// One /64 is one client.
	for i := 0; i < 5; i++ {
		hit(fmt.Sprintf("[2001:db8:1:2::%x]:1", i+1))
	}
	if code := *hit("[2001:db8:1:2:ffff::1]:1"); code != http.StatusTooManyRequests {
		t.Fatalf("IPv6 /64 rotation dodged the limit: %d", code)
	}
	e.clock.Advance(time.Minute)
	if code := *hit("203.0.113.9:1000"); code != http.StatusUnauthorized {
		t.Fatalf("limit did not refill: %d", code)
	}

	// Per user: the same user from many addresses shares one allowance.
	e = newEnv(t, func(c *Config) { c.IPRate, c.UserRate = 1000, 4 })
	admin := e.signIn(adminEmail) // signIn spends one request as this user
	other := e.signIn("other@example.org")
	for i := 0; i < 3; i++ {
		if code := e.do(call{method: "GET", path: "/v1/me", as: admin, remote: fmt.Sprintf("203.0.113.%d:1", i+20)}).Code; code != http.StatusOK {
			t.Fatalf("user request %d: %d", i, code)
		}
	}
	w = e.do(call{method: "GET", path: "/v1/me", as: admin, remote: "203.0.113.99:1"})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("user past the limit: %d", w.Code)
	}
	if code := e.do(call{method: "GET", path: "/v1/me", as: other}).Code; code != http.StatusOK {
		t.Fatalf("another user was limited too: %d", code)
	}
}

func TestBehindProxyRefusesPlainHTTPAndTrustsOneHeader(t *testing.T) {
	// The test peer (192.0.2.1) stands for a platform proxy on another host,
	// so it is named in TrustedProxies; loopback would need no entry.
	e := newEnv(t, func(c *Config) {
		c.BehindProxy, c.ProxyIPHeader, c.TrustedProxies, c.IPRate = true, "Fly-Client-IP", []string{"192.0.2.0/24"}, 3
	})
	for name, proto := range map[string]string{"no header": "", "http": "http", "list": "https, http"} {
		if w := e.do(call{method: "GET", path: "/v1/me", header: map[string]string{"X-Forwarded-Proto": proto}}); w.Code != http.StatusForbidden {
			t.Errorf("X-Forwarded-Proto %s: %d, want 403", name, w.Code)
		}
	}
	if w := e.do(call{method: "GET", path: "/healthz", header: map[string]string{"X-Forwarded-Proto": ""}}); w.Code != http.StatusOK {
		t.Errorf("health check: %d", w.Code)
	}
	from := func(header, value string) int {
		return e.do(call{method: "GET", path: "/v1/me", header: map[string]string{header: value}}).Code
	}
	// All requests share one peer (the proxy). The configured header separates clients.
	for i := 0; i < 3; i++ {
		from("Fly-Client-IP", "198.51.100.7")
	}
	if code := from("Fly-Client-IP", "198.51.100.7"); code != http.StatusTooManyRequests {
		t.Fatalf("client past the limit: %d", code)
	}
	if code := from("Fly-Client-IP", "198.51.100.8"); code != http.StatusUnauthorized {
		t.Fatalf("another client: %d", code)
	}
	// A client-supplied prefix cannot pick the key. Since the shared rule
	// (internal/proxyaddr, as the account service) the header must hold
	// exactly one address, so a list is refused outright rather than keyed
	// on its last entry: stricter, and it fails closed.
	if code := from("Fly-Client-IP", "10.9.9.9, 198.51.100.7"); code != http.StatusForbidden {
		t.Fatalf("forged prefix: %d, want 403", code)
	}
	// Any other forwarding header is ignored. Without the configured header
	// there is no trusted client address, so the request is refused rather
	// than counted against the proxy's own address (it used to share the
	// proxy's bucket).
	for i := 0; i < 3; i++ {
		if code := from("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", 50+i)); code != http.StatusForbidden {
			t.Fatalf("an unconfigured header was trusted: %d, want 403", code)
		}
	}
}

func TestSessionExpiryTamperingAndSignOut(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(adminEmail)
	me := func(cookie *http.Cookie) int {
		return e.do(call{method: "GET", path: "/v1/me", cookies: []*http.Cookie{cookie}}).Code
	}
	if me(u.cookie) != http.StatusOK {
		t.Fatal("fresh session refused")
	}
	parts := strings.Split(u.cookie.Value, ".")
	forged := jsonB64(session{ID: "x", Email: adminEmail, Subject: "x", IssuedAt: e.clock.Now().UnixMilli(), Expiry: e.clock.Now().Add(time.Hour).UnixMilli()})
	otherKeys, _ := deriveKeys(bytes.Repeat([]byte("z"), 32))
	for name, value := range map[string]string{
		"payload swapped":       "v1." + forged + "." + parts[2],
		"signature cut":         parts[0] + "." + parts[1] + ".",
		"signed by another key": otherKeys.signSession(session{ID: "x", Email: adminEmail, IssuedAt: e.clock.Now().UnixMilli(), Expiry: e.clock.Now().Add(time.Hour).UnixMilli()}),
		"empty":                 "",
		"a sign-in cookie":      e.keysLogin(),
	} {
		if code := me(&http.Cookie{Name: sessionCookie, Value: value}); code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, code)
		}
	}
	// Sign-out ends every copy of the session, not just this browser's.
	second := e.signIn(adminEmail)
	e.clock.Advance(time.Second)
	if w := e.do(call{method: "POST", path: "/auth/logout", as: second}); w.Code != http.StatusNoContent {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if me(second.cookie) != http.StatusUnauthorized || me(u.cookie) != http.StatusUnauthorized {
		t.Fatal("a signed-out session still works")
	}
	e.clock.Advance(time.Second)
	third := e.signIn(adminEmail)
	e.clock.Advance(defaultSessionTTL - time.Second)
	if me(third.cookie) != http.StatusOK {
		t.Fatal("session refused before its expiry")
	}
	e.clock.Advance(2 * time.Second)
	if me(third.cookie) != http.StatusUnauthorized {
		t.Fatal("session accepted after its expiry")
	}
}

func (e *env) keysLogin() string {
	return e.srv.keys.sealLogin(loginState{State: "s", Nonce: "n", Verifier: "v", Expiry: e.clock.Now().Add(time.Hour).UnixMilli()})
}

func TestCorruptGrantsFileIsQuarantinedAndGrantsNothing(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	viewer := e.member(admin, "viewer@example.org", RoleViewer)
	path := filepath.Join(e.cfg.DataDir, "team", "grants.json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("grants file: %v %v", info, err)
	}
	os.WriteFile(path, []byte(`{"schema_version":1,"grants":{"viewer@exa`), 0o600)
	e.restart()
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt grants file was not quarantined: %v", err)
	}
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: viewer}); w.Code != http.StatusForbidden {
		t.Fatalf("viewer after a lost grants file: %d, want 403", w.Code)
	}
	if w := e.do(call{method: "GET", path: "/v1/admin/grants", as: admin}); w.Code != http.StatusOK {
		t.Fatalf("config admin after a lost grants file: %d", w.Code)
	}
	// A file from a newer server is never rewritten by this one.
	os.WriteFile(path, []byte(`{"schema_version":99,"grants":{}}`), 0o600)
	e.srv.Close()
	if srv, err := New(e.cfg); err == nil {
		srv.Close()
		t.Fatal("started over a grants file with a newer schema")
	}
	os.Remove(path)
}

func TestBackupAndRestoreRoundTrip(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	viewer := e.member(admin, "viewer@example.org", RoleViewer)
	kept, decided := e.stage("kept"), e.stage("decided")
	e.do(call{method: "POST", path: "/v1/reviews/" + decided + "/decision", body: `{"decision":"accepted"}`, as: admin})
	// A quarantined record travels with the backup as evidence.
	os.WriteFile(filepath.Join(e.cfg.DataDir, "records", strings.Repeat("a", 64)+".json.corrupt"), []byte("{torn"), 0o600)
	os.Symlink("/etc/hosts", filepath.Join(e.cfg.DataDir, "records", "link"))

	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	files, err := Backup(e.cfg.DataDir, archive)
	if err != nil || files < 5 {
		t.Fatalf("backup: %d files, %v", files, err)
	}
	if info, _ := os.Stat(archive); info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode %v, want 0600", info.Mode().Perm())
	}
	if _, err := Backup(e.cfg.DataDir, archive); err == nil {
		t.Fatal("backup overwrote an existing archive")
	}
	if _, err := Backup(e.cfg.DataDir, filepath.Join(e.cfg.DataDir, "inside.tar.gz")); err == nil {
		t.Fatal("backup wrote inside the data directory")
	}
	if _, err := Restore(archive, e.cfg.DataDir); err == nil {
		t.Fatal("restore wrote into a directory that already holds state")
	}

	restored := filepath.Join(t.TempDir(), "restored")
	if n, err := Restore(archive, restored); err != nil || n != files {
		t.Fatalf("restore: %d of %d files, %v", n, files, err)
	}
	// Every state file is byte-identical, private, and nothing else came along.
	compared := 0
	filepath.WalkDir(e.cfg.DataDir, func(path string, d os.DirEntry, _ error) error {
		rel, _ := filepath.Rel(e.cfg.DataDir, path)
		if d.IsDir() || skipInBackup(d.Name()) || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		want, _ := os.ReadFile(path)
		got, err := os.ReadFile(filepath.Join(restored, rel))
		info, _ := os.Stat(filepath.Join(restored, rel))
		if err != nil || !bytes.Equal(want, got) || info.Mode().Perm() != 0o600 {
			t.Errorf("%s differs after restore (%v)", rel, err)
		}
		compared++
		return nil
	})
	if compared != files {
		t.Fatalf("compared %d files, backup held %d", compared, files)
	}
	if _, err := os.Lstat(filepath.Join(restored, "records", "link")); err == nil {
		t.Fatal("a symlink was restored")
	}

	// A server over the restored directory behaves as the original did.
	e.srv.Close()
	e.cfg.DataDir = restored
	e.cfg, e.ingress = rebind(t, e, restored)
	e.srv = nil
	e.restart()
	if again := e.stage("kept"); again != kept {
		t.Fatalf("retry after restore returned receipt %q, want the original %q", again, kept)
	}
	var page struct {
		Reviews []struct {
			ID string `json:"receipt_id"`
		} `json:"reviews"`
	}
	w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: viewer})
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Reviews) != 1 || page.Reviews[0].ID != kept {
		t.Fatalf("pending after restore: %d %s", w.Code, w.Body)
	}
	if w := e.do(call{method: "GET", path: "/v1/reviews/" + decided, as: viewer}); !strings.Contains(w.Body.String(), `"status":"accepted"`) {
		t.Fatalf("decision lost in restore: %s", w.Body)
	}
}

func rebind(t *testing.T, e *env, dataDir string) (Config, workflowingress.Config) {
	t.Helper()
	cfg, ic := baseConfig(t, e.clock, e.issuer, dataDir)
	cfg.Log = e.log
	return cfg, ic
}

func TestRestoreRefusesHostileArchives(t *testing.T) {
	build := func(entries ...tar.Header) string {
		path := filepath.Join(t.TempDir(), "hostile.tar.gz")
		file, _ := os.Create(path)
		zip := gzip.NewWriter(file)
		archive := tar.NewWriter(zip)
		for _, h := range entries {
			h := h
			if h.Typeflag == tar.TypeReg {
				h.Size = 4
			}
			archive.WriteHeader(&h)
			if h.Typeflag == tar.TypeReg {
				archive.Write([]byte("evil"))
			}
		}
		archive.Close()
		zip.Close()
		file.Close()
		return path
	}
	outside := filepath.Join(t.TempDir(), "outside")
	for name, archive := range map[string]string{
		"parent traversal": build(tar.Header{Typeflag: tar.TypeReg, Name: "../outside"}),
		"absolute path":    build(tar.Header{Typeflag: tar.TypeReg, Name: outside}),
		"symlink":          build(tar.Header{Typeflag: tar.TypeSymlink, Name: "records", Linkname: filepath.Dir(outside)}),
		"hard link":        build(tar.Header{Typeflag: tar.TypeLink, Name: "x", Linkname: "/etc/hosts"}),
		"device":           build(tar.Header{Typeflag: tar.TypeChar, Name: "dev"}),
		"same file twice":  build(tar.Header{Typeflag: tar.TypeReg, Name: "a"}, tar.Header{Typeflag: tar.TypeReg, Name: "a"}),
	} {
		target := filepath.Join(t.TempDir(), "data")
		if _, err := Restore(archive, target); err == nil {
			t.Errorf("%s: restored", name)
		}
		if _, err := os.Stat(outside); err == nil {
			t.Fatalf("%s: wrote outside the data directory", name)
		}
	}
	if _, err := Restore(filepath.Join(t.TempDir(), "missing"), t.TempDir()); err == nil {
		t.Error("restored from a missing archive")
	}
	notGzip := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(notGzip, []byte("not an archive"), 0o600)
	if _, err := Restore(notGzip, filepath.Join(t.TempDir(), "d")); err == nil {
		t.Error("restored from a file that is not an archive")
	}
}

// Under Referrer-Policy no-referrer a browser sends "Origin: null" on every
// non-GET request, which broke sign-out. same-origin keeps the real Origin on
// same-origin posts and still sends none to other sites.
func TestSameOriginFormPostCarriesRealOrigin(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	if got := e.do(call{method: "GET", path: "/v1/me", as: admin}).Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("Referrer-Policy = %q, want same-origin so same-origin posts carry their real Origin", got)
	}
	put := func(origin string) int {
		return e.do(call{method: "PUT", path: "/v1/admin/grants/target@example.org", body: `{"role":"viewer"}`,
			as: admin, header: map[string]string{"Origin": origin}}).Code
	}
	if code := put(testOrigin); code != http.StatusNoContent {
		t.Errorf("same-origin post: %d, want 204", code)
	}
	for _, origin := range []string{"null", "https://evil.example", "http://commandem.example.org", testOrigin + ".evil.test"} {
		if code := put(origin); code != http.StatusForbidden {
			t.Errorf("Origin %q: %d, want 403", origin, code)
		}
	}
}

func TestExactEmailListAdmitsOnlyListedAddresses(t *testing.T) {
	e := newEnv(t, func(c *Config) {
		c.AllowedDomains = nil
		c.AllowedEmails = []string{"Root@Example.org", "pat@example.org"}
	})
	e.signIn(adminEmail)
	e.signIn("pat@example.org")
	a := e.trySignIn("lee@example.org")
	if a.result.Code == http.StatusSeeOther || findCookie(a.result, sessionCookie) != nil {
		t.Fatalf("unlisted address on the same domain signed in: %d", a.result.Code)
	}
	if !strings.Contains(e.log.String(), "email is not on the allow list") {
		t.Errorf("log does not name the cause: %s", e.log)
	}
}

func TestExactEmailListValidation(t *testing.T) {
	c := &clock{t: time.Now()}
	issuer := newFakeIssuer(t, c)
	cfg, _ := baseConfig(t, c, issuer, t.TempDir())
	cfg.AllowedEmails = []string{"not-an-email"}
	if srv, err := New(cfg); err == nil {
		srv.Close()
		t.Error("malformed allowed email accepted")
	}
	cfg.AllowedEmails, cfg.AllowedDomains = nil, nil
	if srv, err := New(cfg); err == nil {
		srv.Close()
		t.Error("no domain, group or email list still started")
	}
}
