package serverteam

import (
	"encoding/json"
	"net/http"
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
