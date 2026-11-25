package serverteam

import (
	"github.com/CommandemAI/commandem/internal/workflowingress"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func (e *env) asSubject(sub string, f func()) {
	e.issuer.set(func() { e.issuer.mutate = func(c map[string]any) { c["sub"] = sub } })
	defer e.issuer.set(func() { e.issuer.mutate = nil })
	f()
}

// N1: a session issued before the grant, by another account at the issuer
// that asserts the same email, must not carry the role.
func TestPreGrantSessionFromAnotherAccountDoesNotCarryTheRole(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	id := e.stage("evt-1")
	var mallory *user
	e.asSubject("mallory-account", func() { mallory = e.signIn("alice@example.org") })
	e.clock.Advance(time.Second)
	if w := e.do(call{method: "PUT", path: "/v1/admin/grants/alice@example.org", body: `{"role":"approver"}`, as: admin}); w.Code != 204 {
		t.Fatalf("grant: %d", w.Code)
	}
	w := e.do(call{method: "POST", path: "/v1/reviews/" + id + "/decision", body: `{"decision":"dismissed"}`, as: mallory})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("pre-grant session from another account used the role: %d", w.Code)
	}
	// The real person signs in after the grant, binds, and works.
	alice := e.signIn("alice@example.org")
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: alice}); w.Code != 200 {
		t.Fatalf("real account after the grant: %d", w.Code)
	}
	if w := e.do(call{method: "GET", path: "/v1/me", as: mallory}); w.Code != http.StatusUnauthorized {
		t.Fatalf("mallory after binding: %d", w.Code)
	}
}

// N1: an email that gains a role through configuration binds at first use,
// so a second account cannot take the binding at its own sign-in.
func TestRoleBindsAtFirstUseOfAnExistingSession(t *testing.T) {
	e := newEnv(t)
	carol := e.signIn("carol@example.org")
	e.cfg.Admins = append(e.cfg.Admins, "carol@example.org")
	e.restart()
	if w := e.do(call{method: "GET", path: "/v1/admin/grants", as: carol}); w.Code != 200 {
		t.Fatalf("carol's session after she became an admin: %d", w.Code)
	}
	var other attempt
	e.asSubject("other-account", func() { other = e.trySignIn("carol@example.org") })
	if other.result.Code == http.StatusSeeOther {
		t.Fatalf("a second account signed in and took the admin binding: %d", other.result.Code)
	}
}

// N3: a slow key set must not hold up /auth/login.
func TestSlowKeySetDoesNotStallLogin(t *testing.T) {
	e := newEnv(t)
	e.signIn(adminEmail)
	e.clock.Advance(2 * time.Minute)
	rotated := testKey(t, 1)
	e.issuer.set(func() {
		e.issuer.key, e.issuer.kid = rotated, "key-2"
		e.issuer.jwks = func() any {
			time.Sleep(1500 * time.Millisecond)
			return map[string]any{"keys": []any{rsaJWK("key-2", &rotated.PublicKey)}}
		}
	})
	a := e.begin(adminEmail)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		e.do(call{method: "GET", path: a.callback, cookies: []*http.Cookie{a.login}, remote: "198.51.100.1:1"})
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	w := e.do(call{method: "GET", path: "/auth/login", remote: "198.51.100.2:1"})
	took := time.Since(start)
	wg.Wait()
	if w.Code != http.StatusFound || took > 500*time.Millisecond {
		t.Fatalf("/auth/login during a slow key fetch: %d after %v", w.Code, took)
	}
}

// N3: with no keys cached, a failing key endpoint is asked at most once a
// minute, not once per callback.
func TestFailingKeySetIsNotRefetchedPerCallback(t *testing.T) {
	e := newEnv(t)
	e.issuer.set(func() { e.issuer.jwks = func() any { return "not a key set" } })
	for i := 0; i < 3; i++ {
		if a := e.trySignIn(adminEmail); a.result.Code == http.StatusSeeOther {
			t.Fatal("signed in without keys")
		}
	}
	if e.issuer.jwksHits != 1 {
		t.Fatalf("key set fetched %d times in 3 callbacks, want 1", e.issuer.jwksHits)
	}
	// Recovery after the minute.
	e.issuer.set(func() { e.issuer.jwks = nil })
	e.clock.Advance(jwksMinRefetch + time.Second)
	e.signIn(adminEmail)
}

// N4: lowering --session-ttl across a restart must not revive a signed-out cookie.
func TestLoweringTTLDoesNotReviveSignedOutCookie(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.SessionTTL = 24 * time.Hour })
	admin := e.signIn(adminEmail)
	bob := e.member(admin, "bob@example.org", RoleViewer)
	stolen := *bob.cookie
	if w := e.do(call{method: "POST", path: "/auth/logout", as: bob}); w.Code != 204 {
		t.Fatalf("logout %d", w.Code)
	}
	e.cfg.SessionTTL = time.Hour
	e.restart()
	e.clock.Advance(2 * time.Hour)
	other := e.signIn("carol@example.org")
	e.do(call{method: "POST", path: "/auth/logout", as: other})
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", cookies: []*http.Cookie{&stolen}}); w.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out cookie after the TTL was lowered: %d", w.Code)
	}
}

// N5: a record with group bits is an operator error, not corruption: the
// server stops at start, and while running it says so and keeps the file.
func TestRecordWithGroupBitsIsNotQuarantined(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	viewer := e.member(admin, "v@example.org", RoleViewer)
	e.stage("evt-a")
	names, _ := filepath.Glob(filepath.Join(e.cfg.DataDir, "records", "*.json"))
	if len(names) != 1 {
		t.Fatalf("records: %v", names)
	}
	if err := os.Chmod(names[0], 0o660); err != nil {
		t.Fatal(err)
	}
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: viewer}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("pending with a bad-mode record while running: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(e.log.String(), "chmod 600") {
		t.Fatalf("the log does not say how to fix it: %s", e.log)
	}
	if _, err := os.Stat(names[0]); err != nil {
		t.Fatalf("the record was moved: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(e.cfg.DataDir, "records", "*.corrupt*")); len(left) != 0 {
		t.Fatalf("quarantined for permissions alone: %v", left)
	}
	// Startup refuses, naming the fix.
	if _, _, err := workflowingress.Open(e.ingress); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("start over a bad-mode record: %v", err)
	}
}

// N2: a domain list alone on a non-Google issuer draws a warning.
func TestDomainListAloneOnABrokerWarns(t *testing.T) {
	e := newEnv(t)
	if !strings.Contains(e.log.String(), "warning") {
		t.Fatalf("no warning: %q", e.log)
	}
	g := newEnv(t, func(c *Config) { c.AllowedGroups = []string{"staff"} })
	if strings.Contains(g.log.String(), "warning") {
		t.Fatalf("warned although groups are required: %q", g.log)
	}
}
