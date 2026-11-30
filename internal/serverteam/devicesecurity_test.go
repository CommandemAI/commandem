package serverteam

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A device confirmed by the old holder of an email must not outlive the
// binding. An Admin revokes and re-grants to rebind the email to a new
// account; the old device key must stop working at the revoke and stay
// refused after the new holder signs in. (Reviewer probe 1, inverted.)
func TestDeviceDoesNotOutliveAccountRebind(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleCollaborator)
	dev := e.enrollDevice(alice)
	w := e.do(call{method: "POST", path: "/v1/workspaces", body: "{}", as: admin})
	var ws struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &ws) != nil {
		t.Fatalf("create ws: %d %s", w.Code, w.Body)
	}
	if w := e.do(call{method: "PUT", path: "/v1/workspaces/" + ws.ID + "/members/alice@example.org", as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("add member: %d %s", w.Code, w.Body)
	}
	path := "/v1/workspaces/" + ws.ID
	if w := e.signed(dev, "GET", path, ""); w.Code != http.StatusOK {
		t.Fatalf("device before: %d %s", w.Code, w.Body)
	}
	if w := e.do(call{method: "DELETE", path: "/v1/admin/grants/alice@example.org", as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", w.Code)
	}
	if got := e.signed(dev, "GET", path, "").Code; got != http.StatusUnauthorized {
		t.Fatalf("old device right after the grant was revoked: %d, want 401", got)
	}
	e.clock.Advance(time.Minute)
	if w := e.do(call{method: "PUT", path: "/v1/admin/grants/alice@example.org", body: `{"role":"collaborator"}`, as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("regrant: %d", w.Code)
	}
	e.clock.Advance(time.Minute)
	e.issuer.set(func() { e.issuer.mutate = func(c map[string]any) { c["sub"] = "sub-the-new-alice" } })
	e.signIn("alice@example.org")
	e.issuer.set(func() { e.issuer.mutate = nil })
	if got := e.do(call{method: "GET", path: path, as: alice}).Code; got != http.StatusUnauthorized {
		t.Fatalf("old session after rebind: %d, want 401", got)
	}
	if got := e.signed(dev, "GET", path, "").Code; got != http.StatusUnauthorized {
		t.Fatalf("old device after rebind: %d, want 401", got)
	}
}

// The second line of defense: a device whose recorded subject differs from
// the email's bound subject is refused even though it was never revoked
// (for example the grant file was edited by hand, or restored from backup).
func TestDeviceWithAnotherSubjectIsRefused(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleViewer)
	dev := e.enrollDevice(alice)
	rec, ok := e.srv.objects.device(dev.ID())
	if !ok || rec.Subject == "" {
		t.Fatalf("device record carries no issuer subject: %+v", rec)
	}
	if got := e.signed(dev, "GET", "/v1/workspaces", "").Code; got != http.StatusOK {
		t.Fatalf("device with its own subject: %d, want 200", got)
	}
	e.srv.objects.mu.Lock()
	e.srv.objects.devices[dev.ID()].Subject = "sub-someone-else"
	e.srv.objects.mu.Unlock()
	if got := e.signed(dev, "GET", "/v1/workspaces", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("device with another subject: %d, want 401", got)
	}
}

// An unauthenticated caller starts an enrollment naming the Admin. One
// click on a link the Admin opens must not give the caller's key the Admin's
// rights: the page a link opens has no confirm button and does not carry the
// code, and the details page needs the code typed. (Reviewer probe 3, inverted.)
func TestLinkCannotConfirmADevice(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	attacker := newSeededDevice(t).DeviceKeys
	code := e.startEnroll(attacker, adminEmail) // no session, no secret
	page := e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: admin})
	if page.Code != http.StatusOK {
		t.Fatalf("page: %d", page.Code)
	}
	body := page.Body.String()
	if strings.Contains(body, "Confirm this device") || strings.Contains(body, `name="confirm"`) || strings.Contains(body, code) {
		t.Fatalf("a link rendered a confirm button or the code:\n%s", body)
	}
	// What the old page's single button sent: the code and the token, nothing typed.
	click := formPost(e, admin, url.Values{"code": {code}, "csrf_token": {admin.csrf}}, nil)
	if _, ok := e.srv.objects.device(attacker.ID()); ok {
		t.Fatalf("one click confirmed the attacker's device: %d %s", click.Code, click.Body)
	}
	e.clock.Advance(time.Minute)
	if got := e.signed(attacker, "POST", "/v1/workspaces", "{}").Code; got != http.StatusUnauthorized {
		t.Fatalf("attacker key as the Admin: %d, want 401", got)
	}
}

// The confirmation shows where and when the request came from.
func TestConfirmationShowsTheRequestingAddress(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	d := newSeededDevice(t).DeviceKeys
	body, _ := json.Marshal(map[string]string{"email": adminEmail, "statement": statement(t, e, d)})
	w := e.do(call{method: "POST", path: "/v1/enroll", body: string(body), remote: "203.0.113.9:4000"})
	var got struct{ Code string }
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("enroll: %d %s", w.Code, w.Body)
	}
	details := formPost(e, admin, url.Values{"code": {got.Code}, "csrf_token": {admin.csrf}}, nil).Body.String()
	if !strings.Contains(details, "203.0.113.9") || !strings.Contains(details, "2026-11-24") {
		t.Fatalf("details page lacks the requesting address or time:\n%s", details)
	}
}

// A person can list their own devices and end one; nobody else's.
func TestPersonListsAndRevokesOwnDevices(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleViewer)
	bob := e.member(admin, "bob@example.org", RoleViewer)
	mine, theirs := e.enrollDevice(alice), e.enrollDevice(bob)
	w := e.do(call{method: "GET", path: "/v1/me/devices", as: alice})
	var list struct {
		Devices []struct {
			ID, State string
		}
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Devices) != 1 ||
		list.Devices[0].ID != mine.ID() || list.Devices[0].State != deviceActive {
		t.Fatalf("alice's devices: %d %s", w.Code, w.Body)
	}
	if got := e.do(call{method: "DELETE", path: "/v1/me/devices/" + theirs.ID(), as: alice}).Code; got != http.StatusNotFound {
		t.Fatalf("revoking someone else's device: %d, want 404", got)
	}
	if got := e.signed(theirs, "GET", "/v1/workspaces", "").Code; got != http.StatusOK {
		t.Fatalf("bob's device after alice's attempt: %d", got)
	}
	if got := e.do(call{method: "DELETE", path: "/v1/me/devices/" + mine.ID(), as: alice}).Code; got != http.StatusNoContent {
		t.Fatalf("self revoke: %d, want 204", got)
	}
	if got := e.signed(mine, "GET", "/v1/workspaces", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("revoked device: %d, want 401", got)
	}
}

// One unauthenticated address must not fill the pending-enrollment table
// and lock everyone else out. (Reviewer probe 2, inverted.)
func TestOneAddressCannotFillPendingEnrollments(t *testing.T) {
	const perAddr = 5
	e := newEnv(t)
	enroll := func(email, remote string) (int, string) {
		d := newSeededDevice(t).DeviceKeys
		body, _ := json.Marshal(map[string]string{"email": email, "statement": statement(t, e, d)})
		w := e.do(call{method: "POST", path: "/v1/enroll", body: string(body), remote: remote})
		var got struct{ Code string }
		json.Unmarshal(w.Body.Bytes(), &got)
		return w.Code, got.Code
	}
	var first string
	for i := 0; i < maxPending; i++ {
		code, c := enroll(fmt.Sprintf("x%d@nowhere.invalid", i), "203.0.113.9:4000")
		if code != http.StatusAccepted {
			t.Fatalf("flood %d: %d", i, code)
		}
		if i == 0 {
			first = c
		}
		e.clock.Advance(200 * time.Millisecond)
	}
	if got, _ := enroll(adminEmail, "198.51.100.7:5000"); got != http.StatusAccepted {
		t.Fatalf("a real enrollment from another address: %d, want 202", got)
	}
	e.srv.enrolling.mu.Lock()
	held := len(e.srv.enrolling.m)
	_, stale := e.srv.enrolling.m[normalizeCode(first)]
	e.srv.enrolling.mu.Unlock()
	if held > perAddr+1 || stale {
		t.Fatalf("pending held = %d (want at most %d from the flood plus 1), oldest still pending = %v", held, perAddr, stale)
	}
}

// Text a caller typed in a path must not reach the audit log: ids are
// checked for shape before the audit line is written. (Reviewer probe 4,
// inverted, for the rewrap, board delete, freeze and device revoke routes.)
func TestCallerTextInPathsStaysOutOfTheAuditLog(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleCollaborator)
	dev := e.enrollDevice(alice)
	w := e.do(call{method: "POST", path: "/v1/workspaces", body: "{}", as: admin})
	var ws struct {
		ID string `json:"id"`
	}
	json.Unmarshal(w.Body.Bytes(), &ws)
	e.do(call{method: "PUT", path: "/v1/workspaces/" + ws.ID + "/members/alice@example.org", as: admin})
	marker := "CALLER-TYPED-" + strings.Repeat("A", 4000)
	base := "/v1/workspaces/" + ws.ID
	stmt := statement(t, e, dev)
	attempts := []*httptest.ResponseRecorder{
		e.signed(dev, "PUT", base+"/rewraps/"+marker, stmt),
		e.signed(dev, "DELETE", base+"/boards/"+marker+"/"+dev.ID(), ""),
		e.signed(dev, "PUT", base+"/freezes/"+marker+"/"+dev.ID(), stmt),
		e.do(call{method: "DELETE", path: "/v1/devices/" + marker, as: admin}),
	}
	for i, a := range attempts {
		if a.Code < 400 || a.Code >= 500 {
			t.Errorf("attempt %d: %d, want a 4xx refusal", i, a.Code)
		}
	}
	var log []byte
	matches, _ := filepath.Glob(filepath.Join(e.cfg.DataDir, "audit", "*"))
	for _, m := range matches {
		b, _ := os.ReadFile(m)
		log = append(log, b...)
	}
	if len(log) == 0 {
		t.Fatal("no audit log was read: the check cannot fail")
	}
	if n := strings.Count(string(log), "CALLER-TYPED-"); n != 0 {
		t.Fatalf("caller-typed text reached the audit log %d times", n)
	}
}
