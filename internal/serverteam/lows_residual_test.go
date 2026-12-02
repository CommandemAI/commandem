package serverteam

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stalledBody blocks on its first Read, so a request stays inside its
// handler (past the session and role check) until the test releases it.
type stalledBody struct {
	r       io.Reader
	started chan struct{}
	release chan struct{}
	once    bool
}

func (g *stalledBody) Read(p []byte) (int, error) {
	if !g.once {
		g.once = true
		close(g.started)
		<-g.release
	}
	return g.r.Read(p)
}

// A confirm whose role check passed but whose body stalls past an Admin
// revoking the person's grant must not leave an active device: the grant is
// re-checked where the device is added, under the objects lock.
func TestConfirmStalledPastGrantRevokeAddsNoDevice(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleCollaborator)
	d := newSeededDevice(t).DeviceKeys
	code := e.startEnroll(d, "alice@example.org")
	g := &stalledBody{r: strings.NewReader(fmt.Sprintf(`{"code":%q}`, code)), started: make(chan struct{}), release: make(chan struct{})}
	r := httptest.NewRequest("POST", "/v1/devices", g)
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(alice.cookie)
	r.Header.Set(csrfHeader, alice.csrf)
	r.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { e.srv.ServeHTTP(w, r); close(done) }()
	<-g.started
	if rv := e.do(call{method: "DELETE", path: "/v1/admin/grants/alice@example.org", as: admin}); rv.Code != 204 {
		t.Fatalf("revoke grant: %d %s", rv.Code, rv.Body)
	}
	close(g.release)
	<-done
	if rec, ok := e.srv.objects.device(d.ID()); ok && rec.State == deviceActive {
		t.Fatalf("a confirm that stalled past the grant revoke produced an active device (status %d)", w.Code)
	}
	if w.Code == 201 {
		t.Fatalf("the stalled confirm answered 201 for a person with no grant")
	}
}

// A device that carries no subject (confirmed before devices were tied to
// accounts) is tied to the bound account once, at the migration. After a
// rebind to a different account it stays refused across restarts: a restart
// must not tie it to whoever is bound now.
func TestSubjectlessDeviceStaysRefusedAfterRestart(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	e.member(admin, "alice@example.org", RoleCollaborator)
	e.srv.Close()
	p := filepath.Join(e.cfg.DataDir, "team", "grants.json")
	raw, _ := os.ReadFile(p)
	var f map[string]any
	json.Unmarshal(raw, &f)
	delete(f["subjects"].(map[string]any), "alice@example.org")
	out, _ := json.Marshal(f)
	os.WriteFile(p, out, 0o600)
	e.restart()
	legacy := e.addDeviceDirect("alice@example.org")
	e.issuer.set(func() { e.issuer.mutate = func(c map[string]any) { c["sub"] = "sub-the-new-alice" } })
	e.signIn("alice@example.org")
	e.issuer.set(func() { e.issuer.mutate = nil })
	e.clock.Advance(2 * time.Second)
	if code := e.signed(legacy, "GET", "/v1/workspaces", "").Code; code != 401 {
		t.Fatalf("subjectless device before restart: %d, want 401", code)
	}
	e.restart()
	e.clock.Advance(2 * time.Second)
	if code := e.signed(legacy, "GET", "/v1/workspaces", "").Code; code != 401 {
		rec, _ := e.srv.objects.device(legacy.ID())
		t.Fatalf("subjectless device after restart: %d, want 401 (subject now %q)", code, rec.Subject)
	}
}

// The migration itself still runs once: a pre-binding device is tied to the
// account bound at the first start that sees it.
func TestSubjectBackfillRunsOnce(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	alice := e.member(admin, "alice@example.org", RoleCollaborator)
	_ = alice
	// Pretend the data predates the marker.
	e.srv.Close()
	p := filepath.Join(e.cfg.DataDir, "team", "grants.json")
	raw, _ := os.ReadFile(p)
	var f map[string]any
	json.Unmarshal(raw, &f)
	delete(f, "device_subjects_backfilled")
	out, _ := json.Marshal(f)
	os.WriteFile(p, out, 0o600)
	e.restart()
	legacy := e.addDeviceDirect("alice@example.org")
	e.restart() // marker already set by the first start of this process lifetime
	rec, _ := e.srv.objects.device(legacy.ID())
	if rec.Subject != "" {
		t.Fatalf("device added after the migration was tied at a later start: %q", rec.Subject)
	}
}

// Another person's code must survive unauthenticated enrolls that name the
// same email from the same address: the email field is not authenticated, so
// a request cannot tell the victim's retry from an attacker's.
func TestSameAddressSameEmailDoesNotCancelPendingCode(t *testing.T) {
	var p pendingDevices
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	victim := pendingFor(t, 0, "victim@example.org", "192.0.2.1", now)
	if err := p.put(victim, now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxPendingPerAddr+3; i++ {
		at := now.Add(time.Duration(i) * time.Second)
		p.put(pendingFor(t, i, "victim@example.org", "192.0.2.1", at), at)
	}
	if _, ok := p.lookup(victim.code, victim.email, now.Add(10*time.Second)); !ok {
		t.Fatal("enrolls naming the same email from the same address cancelled the pending code")
	}
	n := 0
	for _, d := range p.m {
		if d.email == "victim@example.org" {
			n++
		}
	}
	if n > maxPendingPerAddr {
		t.Fatalf("one email from one address holds %d entries, want at most %d", n, maxPendingPerAddr)
	}
}
