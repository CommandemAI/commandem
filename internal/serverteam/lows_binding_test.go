package serverteam

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// A device confirmed before the subject field existed carries none. When
// its email is already bound at the one-time migration, the bound subject
// is recorded on it.
func TestLegacyDeviceGetsTheBoundSubjectAtLoad(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	e.member(admin, "alice@example.org", RoleCollaborator)
	dev := e.addDeviceDirect("alice@example.org") // no Subject, as an old record
	bound := e.srv.grants.subject("alice@example.org")
	if bound == "" {
		t.Fatal("alice is not bound after signing in: the check cannot fail")
	}
	// Data from before the migration marker existed.
	e.srv.Close()
	path := filepath.Join(e.cfg.DataDir, "team", "grants.json")
	raw, _ := os.ReadFile(path)
	var f map[string]any
	json.Unmarshal(raw, &f)
	delete(f, "device_subjects_backfilled")
	out, _ := json.Marshal(f)
	os.WriteFile(path, out, 0o600)
	e.restart()
	rec, ok := e.srv.objects.device(dev.ID())
	if !ok || rec.Subject != bound {
		t.Fatalf("device subject after load = %q, want the bound %q", rec.Subject, bound)
	}
}

// A device with no subject, whose email gets bound afterwards, is refused
// until it is enrolled again: it cannot be tied to the account.
func TestSubjectlessDeviceNeedsReenrollmentOnceTheEmailIsBound(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	if w := e.do(call{method: "PUT", path: "/v1/admin/grants/alice@example.org", body: `{"role":"collaborator"}`, as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("grant: %d", w.Code)
	}
	dev := e.addDeviceDirect("alice@example.org")
	if got := e.signed(dev, "GET", "/v1/workspaces", "").Code; got != http.StatusOK {
		t.Fatalf("subjectless device before any binding: %d, want 200", got)
	}
	e.signIn("alice@example.org") // binds the email to this account
	if got := e.signed(dev, "GET", "/v1/workspaces", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("subjectless device after the email was bound: %d, want 401", got)
	}
}

// A binding dropped at load (its role is gone: hand edit, restore, or a
// config admin removed from the configuration) ends the email's devices.
func TestDroppedBindingRevokesTheEmailsDevices(t *testing.T) {
	t.Run("grant removed from the file", func(t *testing.T) {
		e := newEnv(t)
		admin := e.signIn(adminEmail)
		alice := e.member(admin, "alice@example.org", RoleCollaborator)
		dev := e.enrollDevice(alice)
		e.srv.Close()
		path := filepath.Join(e.cfg.DataDir, "team", "grants.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var f grantsFile
		json.Unmarshal(raw, &f)
		delete(f.Grants, "alice@example.org")
		out, _ := json.Marshal(f)
		if err := os.WriteFile(path, out, 0o600); err != nil {
			t.Fatal(err)
		}
		e.restart()
		if rec, _ := e.srv.objects.device(dev.ID()); rec.State != deviceRevoked {
			t.Fatalf("device state after its binding was dropped = %q, want revoked", rec.State)
		}
	})
	t.Run("config admin removed from the configuration", func(t *testing.T) {
		e := newEnv(t)
		e.cfg.Admins = []string{adminEmail, "carol@example.org"}
		e.restart()
		carol := e.signIn("carol@example.org")
		dev := e.enrollDevice(carol)
		e.cfg.Admins = []string{adminEmail}
		e.restart()
		if rec, _ := e.srv.objects.device(dev.ID()); rec.State != deviceRevoked {
			t.Fatalf("config admin's device after removal = %q, want revoked", rec.State)
		}
	})
}
