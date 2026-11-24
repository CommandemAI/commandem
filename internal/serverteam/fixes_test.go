package serverteam

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests reproduce the findings of the 2026-11-24 security review
// (F1 to F9). Each one failed on the code as reviewed.

func auditPage(t *testing.T, e *env, admin *user, query string) (entries []AuditEntry, next int64) {
	t.Helper()
	var page struct {
		Entries []AuditEntry `json:"entries"`
		Next    int64        `json:"next_before"`
	}
	w := e.do(call{method: "GET", path: "/v1/admin/audit" + query, as: admin})
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil {
		t.Fatalf("audit%s: %d %s", query, w.Code, w.Body)
	}
	return page.Entries, page.Next
}

// F1: a role is bound to the issuer account ("sub") that first signs in with
// the email. Another account asserting the same verified email is refused.
func TestRoleIsBoundToTheFirstSubjectForAnEmail(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleApprover)

	// A different issuer account now asserts alice's address (a personal
	// account on a company address, or a reassigned mailbox).
	e.issuer.set(func() { e.issuer.mutate = func(claims map[string]any) { claims["sub"] = "someone-else" } })
	if a := e.trySignIn("alice@example.org"); a.result.Code != http.StatusForbidden || findCookie(a.result, sessionCookie) != nil {
		t.Fatalf("second subject for a bound email: %d, want 403 and no session", a.result.Code)
	}
	if !strings.Contains(e.log.String(), "bound to a different account") {
		t.Fatalf("log does not name the cause: %s", e.log)
	}
	_, entries := auditLines(t, e)
	last := entries[len(entries)-1]
	if last.Actor != "alice@example.org" || last.Action != "session.signin.subject_mismatch" || last.Outcome != "denied" {
		t.Fatalf("refusal not audited: %+v", last)
	}
	// The config admin is bound the same way.
	if a := e.trySignIn(adminEmail); a.result.Code != http.StatusForbidden {
		t.Fatalf("second subject for a config admin: %d, want 403", a.result.Code)
	}
	// The rightful sessions are untouched, and the binding survives a restart.
	e.restart()
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: alice}); w.Code != http.StatusOK {
		t.Fatalf("bound person's own session: %d", w.Code)
	}
	if a := e.trySignIn("alice@example.org"); a.result.Code != http.StatusForbidden {
		t.Fatalf("second subject after a restart: %d, want 403", a.result.Code)
	}
	// Revoking and granting again is how an Admin rebinds an email.
	e.do(call{method: "DELETE", path: "/v1/admin/grants/alice@example.org", as: admin})
	e.do(call{method: "PUT", path: "/v1/admin/grants/alice@example.org", body: `{"role":"viewer"}`, as: admin})
	if a := e.trySignIn("alice@example.org"); a.result.Code != http.StatusSeeOther {
		t.Fatalf("sign-in after revoke and re-grant: %d %s", a.result.Code, e.log)
	}
	// alice's old session belongs to the account that is no longer bound.
	if w := e.do(call{method: "GET", path: "/v1/me", as: alice}); w.Code != http.StatusUnauthorized {
		t.Fatalf("session of an unbound subject: %d, want 401", w.Code)
	}
}

// F2: two servers on one data directory. The second is refused, so a stale
// copy of the grants can never be written back over a revocation.
func TestSecondServerOnTheSameDataDirIsRefused(t *testing.T) {
	e := newEnv(t)
	second, err := New(e.cfg)
	if err == nil {
		second.Close()
		t.Fatal("a second server started on a data directory that is in use")
	}
	if !strings.Contains(err.Error(), "another commandem-server is already running") || !strings.Contains(err.Error(), e.cfg.DataDir) {
		t.Fatalf("refusal does not say why: %v", err)
	}
	e.srv.Close()
	third, err := New(e.cfg)
	if err != nil {
		t.Fatalf("server did not start after the first one stopped: %v", err)
	}
	third.Close()
	e.srv = nil
	e.restart()
}

// F2, second guard: on a volume where the lock does not hold, a process
// still never writes its stale copy over another writer's file.
func TestStaleGrantsCopyIsNeverWrittenBack(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	dir, now := t.TempDir(), time.Now()
	a, _ := openGrants(dir, []string{"root@example.org"})
	if err := a.set("mallory@example.org", RoleAdmin, "root@example.org", now); err != nil {
		t.Fatal(err)
	}
	b, _ := openGrants(dir, []string{"root@example.org"})
	if _, err := b.revoke("mallory@example.org"); err != nil {
		t.Fatal(err)
	}
	if err := a.endSessions("someone@example.org", now, time.Hour); err == nil {
		t.Error("the stale instance wrote its copy of the grants")
	}
	c, _ := openGrants(dir, []string{"root@example.org"})
	if got := c.role("mallory@example.org"); got != RoleNone {
		t.Fatalf("revoked role is back on disk: %q", got)
	}
}

// F3: a signed-in person with no role cannot bury earlier audit lines, a
// typed record ID never reaches the log, and every line stays readable.
func TestAuditLogCannotBeBuriedAndStaysReadable(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	e.member(admin, "mallory@example.org", RoleAdmin)
	if w := e.do(call{method: "DELETE", path: "/v1/admin/grants/mallory@example.org", as: admin}); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	// At most a few denied lines per person per window reach the log.
	const deniedPerWindow, deniedWindow = 5, 10 * time.Minute
	nobody := e.signIn("nobody@example.org")
	long := strings.Repeat("A", 20000)
	before, _ := auditLines(t, e)
	for i := 0; i < 520; i++ {
		e.clock.Advance(time.Second)
		if w := e.do(call{method: "POST", path: "/v1/reviews/" + long + "/decision", body: `{"decision":"accepted"}`, as: nobody}); w.Code != http.StatusForbidden {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	after, _ := auditLines(t, e)
	if added := bytes.Count(after[len(before):], []byte("\n")); added > deniedPerWindow {
		t.Errorf("520 refused requests in under one window wrote %d audit lines, want at most %d", added, deniedPerWindow)
	}
	entries, _ := auditPage(t, e, admin, "?limit=500")
	seen := map[string]bool{}
	for _, entry := range entries {
		seen[entry.Action] = true
	}
	if !seen["grant.set.admin"] || !seen["grant.revoke"] {
		t.Error("the grant and revocation are no longer on the first audit page")
	}
	// The next window's first line says how many were left out.
	e.clock.Advance(deniedWindow)
	e.do(call{method: "POST", path: "/v1/reviews/" + long + "/decision", body: `{"decision":"accepted"}`, as: nobody})
	raw, _ := auditLines(t, e)
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	var last struct {
		Actor      string `json:"actor"`
		Suppressed int    `json:"suppressed"`
	}
	json.Unmarshal(lines[len(lines)-1], &last)
	if last.Actor != "nobody@example.org" || last.Suppressed != 520-deniedPerWindow {
		t.Errorf("line after the window: %+v, want suppressed=%d", last, 520-deniedPerWindow)
	}

	// A person with the role: an ID that is not a receipt ID is refused
	// before anything is logged.
	collab := e.member(admin, "carol@example.org", RoleCollaborator)
	approver := e.member(admin, "dan@example.org", RoleApprover)
	before, _ = auditLines(t, e)
	for _, c := range []call{
		{method: "POST", path: "/v1/reviews/" + long + "/notes", body: `{"text":"x"}`, as: collab},
		{method: "POST", path: "/v1/reviews/" + long + "/decision", body: `{"decision":"accepted"}`, as: approver},
	} {
		if w := e.do(c); w.Code != http.StatusNotFound {
			t.Errorf("%s with a 20000-byte ID: %d, want 404", c.path[len(c.path)-9:], w.Code)
		}
	}
	if after, _ = auditLines(t, e); len(after) != len(before) {
		t.Errorf("a typed ID grew the audit log by %d bytes", len(after)-len(before))
	}

	// Walking next_before from the newest page reaches the first line.
	onDisk, _ := auditLines(t, e)
	total := bytes.Count(onDisk, []byte("\n"))
	var walked []AuditEntry
	query := "?limit=7"
	for pages := 0; ; pages++ {
		page, next := auditPage(t, e, admin, query)
		walked = append(append([]AuditEntry{}, page...), walked...)
		if next == 0 {
			break
		}
		if pages > total {
			t.Fatal("audit paging does not end")
		}
		query = fmt.Sprintf("?limit=7&before=%d", next)
	}
	if len(walked) != total || walked[0].Action != "session.signin" || walked[0].Actor != adminEmail {
		t.Fatalf("paging read %d of %d lines; first is %+v", len(walked), total, walked[0])
	}
	for _, bad := range []string{"0", "-1", "x", "99999999999"} {
		if w := e.do(call{method: "GET", path: "/v1/admin/audit?before=" + bad, as: admin}); w.Code != http.StatusBadRequest {
			t.Errorf("before=%s: %d, want 400", bad, w.Code)
		}
	}
}

// lockedLog lets concurrent requests write the server log in a test.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// F4: sign-in requests do not queue behind a failing issuer.
func TestFailingIssuerDoesNotQueueSignIns(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.Log = &lockedLog{} })
	hits := 0
	e.issuer.set(func() {
		e.issuer.discovery = func(doc map[string]any) {
			hits++
			time.Sleep(200 * time.Millisecond)
			doc["issuer"] = "https://other.example"
		}
	})
	burst := func() time.Duration {
		start := time.Now()
		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if w := e.do(call{method: "GET", path: "/auth/login", remote: fmt.Sprintf("203.0.113.%d:1", i)}); w.Code != http.StatusServiceUnavailable {
					t.Errorf("login with a failing issuer: %d", w.Code)
				}
			}()
		}
		wg.Wait()
		return time.Since(start)
	}
	count := func() int {
		var n int
		e.issuer.set(func() { n = hits })
		return n
	}
	if took := burst(); took > time.Second || count() != 1 {
		t.Fatalf("10 concurrent logins took %v with %d discovery fetches, want one shared fetch", took.Round(10*time.Millisecond), count())
	}
	if burst(); count() != 1 {
		t.Fatalf("a failure was not remembered: %d discovery fetches", count())
	}
	e.clock.Advance(discoveryRetryForTest)
	if burst(); count() != 2 {
		t.Fatalf("after the retry interval: %d discovery fetches, want 2", count())
	}
	// The issuer recovers and sign-in works again without a restart.
	e.issuer.set(func() { e.issuer.discovery = nil })
	e.clock.Advance(discoveryRetryForTest)
	e.signIn(adminEmail)
}

const discoveryRetryForTest = 31 * time.Second

// F5: a restore verifies the whole archive, and a failed one leaves a
// directory the server refuses to start on.
func TestRestoreVerifiesTheArchiveAndMarksAFailure(t *testing.T) {
	const marker = "RESTORE_INCOMPLETE"
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	e.member(admin, "viewer@example.org", RoleViewer)
	for i := 0; i < 40; i++ {
		e.stage(fmt.Sprintf("event-%d", i))
	}
	good := filepath.Join(t.TempDir(), "good.tar.gz")
	if _, err := Backup(e.cfg.DataDir, good); err != nil {
		t.Fatal(err)
	}
	archive, _ := os.ReadFile(good)

	startOn := func(dir string) error {
		cfg, _ := baseConfig(t, e.clock, e.issuer, dir)
		srv, err := New(cfg)
		if err == nil {
			srv.Close()
		}
		return err
	}
	damaged := map[string][]byte{"cut in half": archive[:len(archive)/2], "wrong checksum": bytes.Clone(archive)}
	for i := len(archive) - 8; i < len(archive); i++ {
		damaged["wrong checksum"][i] ^= 0xff
	}
	for name, data := range damaged {
		in, dir := filepath.Join(t.TempDir(), "bad.tar.gz"), filepath.Join(t.TempDir(), "data")
		os.WriteFile(in, data, 0o600)
		if _, err := Restore(in, dir); err == nil || !strings.Contains(err.Error(), marker) {
			t.Errorf("%s: restore reported %v, want a failure that names %s", name, err, marker)
		}
		if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
			t.Errorf("%s: no %s marker in the partial directory", name, marker)
		}
		if err := startOn(dir); err == nil || !strings.Contains(err.Error(), "unfinished restore") {
			t.Errorf("%s: server start on the partial directory: %v, want a refusal", name, err)
		}
		if _, err := Backup(dir, filepath.Join(t.TempDir(), "again.tar.gz")); err == nil {
			t.Errorf("%s: a partial directory was backed up", name)
		}
	}
	dir := filepath.Join(t.TempDir(), "data")
	if _, err := Restore(good, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
		t.Error("marker left behind by a good restore")
	}
	if _, err := os.Stat(filepath.Join(dir, ".lock")); err == nil {
		t.Error("the instance lock file was backed up")
	}
	if err := startOn(dir); err != nil {
		t.Errorf("server start on a good restore: %v", err)
	}
}

// F6: cached signing keys are not trusted for ever while the key set
// endpoint fails.
func TestCachedSigningKeysExpireWhenTheKeySetCannotBeRead(t *testing.T) {
	e := newEnv(t)
	e.signIn(adminEmail)
	e.issuer.set(func() { e.issuer.jwks = func() any { return make(chan int) } }) // unparsable body
	// A short outage is ridden out on the cached keys.
	e.clock.Advance(2 * time.Hour)
	if a := e.trySignIn(adminEmail); a.result.Code != http.StatusSeeOther {
		t.Fatalf("sign-in two hours into a key set outage: %d %s", a.result.Code, e.log)
	}
	e.clock.Advance(23 * time.Hour)
	if a := e.trySignIn(adminEmail); a.result.Code == http.StatusSeeOther || findCookie(a.result, sessionCookie) != nil {
		t.Fatalf("a key last confirmed 25 hours ago still signs people in: %d", a.result.Code)
	}
	if !strings.Contains(e.log.String(), "older than 24h") {
		t.Fatalf("log does not name the cause: %s", e.log)
	}
	e.issuer.set(func() { e.issuer.jwks = nil })
	e.clock.Advance(2 * time.Minute)
	e.signIn(adminEmail)
}

// F7: an address with a non-ASCII letter never folds onto an ASCII grant.
func TestNonASCIIEmailsAreRefused(t *testing.T) {
	for _, raw := range []string{"miKe@example.org", "admİn@example.org", "röot@example.org", "root@exämple.org"} {
		if got, ok := NormalizeEmail(raw); ok {
			t.Errorf("NormalizeEmail(%+q) = %q, want refusal", raw, got)
		}
	}
	if got, ok := NormalizeEmail("  Root@Example.ORG "); !ok || got != "root@example.org" {
		t.Errorf("plain address: %q %v", got, ok)
	}
	e := newEnv(t)
	e.issuer.set(func() { e.issuer.mutate = func(claims map[string]any) { claims["email"] = "roKt@example.org" } })
	if a := e.trySignIn("ignored@example.org"); a.result.Code != http.StatusForbidden {
		t.Fatalf("sign-in with a non-ASCII email: %d, want 403", a.result.Code)
	}
}

// F9: wrong permissions on the grants file stop the server with a message.
// They no longer quarantine the file, which dropped every role and every
// sign-out floor without a word.
func TestGrantsFileWithWrongPermissionsStopsTheServer(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	viewer := e.member(admin, "viewer@example.org", RoleViewer)
	path := filepath.Join(e.cfg.DataDir, "team", "grants.json")
	e.srv.Close()
	e.srv = nil
	os.Chmod(path, 0o660)
	srv, err := New(e.cfg)
	if err == nil {
		srv.Close()
		t.Error("server started over a group-writable grants file")
	} else if !strings.Contains(err.Error(), "mode 0660") || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("refusal does not say what to fix: %v", err)
	}
	if _, err := os.Stat(path + ".corrupt"); err == nil {
		t.Fatal("grants file was quarantined for its permissions")
	}
	os.Chmod(path, 0o600)
	e.restart()
	if w := e.do(call{method: "GET", path: "/v1/reviews/pending", as: viewer}); w.Code != http.StatusOK {
		t.Fatalf("viewer after the permissions were fixed: %d", w.Code)
	}
}
