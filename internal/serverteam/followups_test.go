package serverteam

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// auditOf returns the audit log's entries for the given actions.
func auditOf(t *testing.T, e *env, actions ...string) []AuditEntry {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
	var out []AuditEntry
	for _, line := range bytes.Split(data, []byte("\n")) {
		var a AuditEntry
		if json.Unmarshal(line, &a) != nil {
			continue
		}
		for _, want := range actions {
			if a.Action == want {
				out = append(out, a)
			}
		}
	}
	return out
}

// (a) Member removal and device revocation are audited distinctly, and each
// board either one freezes gets its own board.freeze line.
func TestRemovalAndRevocationAreAuditedDistinctly(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab, approver := m.users[RoleCollaborator], m.users[RoleApprover]
	m.expect(m.publish(ts, collab.email, "c"), http.StatusNoContent, "publish")
	m.expect(m.publish(ts, approver.email, "a"), http.StatusNoContent, "publish")
	cBoard := ts.id + " " + ts.slot + " " + m.devs[collab.email].ID()
	aBoard := ts.id + " " + ts.slot + " " + m.devs[approver.email].ID()
	before := len(auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze"))

	m.expect(e.signed(ts.owner, "DELETE", wsPath(ts, "/members/"+collab.email), ""), http.StatusNoContent, "remove")
	got := auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze")[before:]
	if len(got) != 2 || got[0].Action != "workspace.member.remove" || got[0].Object != ts.id+" "+collab.email ||
		got[1].Action != "board.freeze" || got[1].Object != cBoard || got[1].Actor != adminEmail {
		t.Fatalf("member removal audit: %+v", got)
	}

	before += len(got)
	m.expect(e.do(call{method: "DELETE", path: "/v1/devices/" + m.devs[approver.email].ID(), as: m.root}), http.StatusNoContent, "revoke")
	got = auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze")[before:]
	if len(got) != 2 || got[0].Action != "device.revoke" || got[0].Object != m.devs[approver.email].ID() ||
		got[1].Action != "board.freeze" || got[1].Object != aBoard {
		t.Fatalf("device revocation audit: %+v", got)
	}
	// Storing the owner's freeze record is its own action, not a freeze.
	if lines := auditOf(t, e, "freeze.record.put"); len(lines) == 0 || !strings.Contains(lines[0].Object, ts.slot) {
		t.Errorf("freeze record uploads are not audited as freeze.record.put: %+v", lines)
	}
}

// (b) The recovery code and the co-owner wrap each restore the same pinned
// root, and the server accepts what either signs: the pin never blocks
// recovery.
func TestRecoveryAndCoOwnerRestoreTheSamePinnedRoot(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	var pin struct {
		RootPub []byte `json:"root_pub"`
	}
	json.Unmarshal(e.signed(ts.owner, "GET", wsPath(ts, "/root"), "").Body.Bytes(), &pin)

	// The owner's Mac is lost: a new Mac enrolls, fetches the kit and opens
	// it with the code.
	fresh := m.e.enrollDevice(m.root)
	var kit teamkeys.RecoveryKit
	w := e.signed(fresh, "GET", wsPath(ts, "/recovery-kit"), "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &kit) != nil {
		t.Fatalf("recovery kit: %d %s", w.Code, w.Body)
	}
	recovered, err := teamkeys.OpenRecoveryKit(&kit, ts.code, pin.RootPub)
	if err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	// A co-owner was set up earlier: the root wrapped to a collaborator.
	collab := m.users[RoleCollaborator]
	cd := m.devs[collab.email]
	wrap, err := ts.root.WrapRootKey(ts.id, cd.Public())
	if err != nil {
		t.Fatal(err)
	}
	coOwned, err := cd.UnwrapRootKey(wrap, pin.RootPub, ts.id)
	if err != nil {
		t.Fatalf("co-owner unwrap: %v", err)
	}
	if !bytes.Equal(recovered.Public(), pin.RootPub) || !bytes.Equal(coOwned.Public(), pin.RootPub) {
		t.Fatal("a restored root differs from the pinned one")
	}

	// Each restored key signs the next roster and key packet, put from a
	// device other than the one that pinned the root; the server accepts.
	for _, c := range []struct {
		name string
		root *teamkeys.RootKey
		dev  *teamkeys.DeviceKeys
	}{{"recovery code, new Mac", recovered, fresh}, {"co-owner", coOwned, cd}} {
		ts.roster.Version++
		ts.roster.RootHolders = append(ts.roster.RootHolders, c.dev.ID())
		if c.dev == fresh {
			ts.roster.Members = append(ts.roster.Members, teamkeys.RosterMember{Subject: adminEmail + ".new", Role: "owner",
				Devices: []teamkeys.RosterDevice{{DevicePublic: fresh.Public(), State: teamkeys.DeviceActive}}})
		}
		roster, err := c.root.SignRoster(ts.roster)
		if err != nil {
			t.Fatal(err)
		}
		if w := e.signed(c.dev, "PUT", wsPath(ts, "/roster"), wire(t, roster)); w.Code != http.StatusNoContent {
			t.Fatalf("%s: roster refused: %d %s", c.name, w.Code, w.Body)
		}
		packet, err := c.root.BuildKeyPacket(ts.roster, ts.wk, nil)
		if err != nil {
			t.Fatal(err)
		}
		if w := e.signed(c.dev, "PUT", wsPath(ts, "/keypackets"), wire(t, packet)); w.Code != http.StatusNoContent {
			t.Fatalf("%s: key packet refused: %d %s", c.name, w.Code, w.Body)
		}
	}
	// A wrong code restores nothing.
	if _, err := teamkeys.OpenRecoveryKit(&kit, mustCode(t), pin.RootPub); err == nil {
		t.Fatal("a wrong recovery code opened the kit")
	}
}

// (c) Wrong confirmation codes are limited per person and per address, so
// a code cannot be guessed; a few honest typos still let the right code in.
func TestWrongConfirmationCodesAreRateLimited(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	viewer, admin, approver := m.users[RoleViewer], m.users[RoleAdmin], m.users[RoleApprover]
	confirm := func(u *user, code, remote string) int {
		return e.do(call{method: "POST", path: "/v1/devices", body: `{"code":"` + code + `"}`, as: u, remote: remote}).Code
	}
	// A few typos, then the right code: confirmed.
	code := e.startEnroll(newSeededDevice(t).DeviceKeys, viewer.email)
	for i := 0; i < 3; i++ {
		if c := confirm(viewer, "WRONG-CODE"+string(rune('A'+i)), "192.0.2.1:1"); c != http.StatusNotFound {
			t.Fatalf("typo %d: %d", i, c)
		}
	}
	if c := confirm(viewer, code, "192.0.2.1:1"); c != http.StatusCreated {
		t.Fatalf("right code after typos: %d", c)
	}
	// Per person: past the limit, even a right code waits.
	code = e.startEnroll(newSeededDevice(t).DeviceKeys, admin.email)
	for i := 0; i < maxCodeFailures; i++ {
		confirm(admin, "BADBA-DBAD"+string(rune('A'+i%26)), "192.0.2.2:1")
	}
	if c := confirm(admin, code, "192.0.2.3:1"); c != http.StatusTooManyRequests {
		t.Errorf("person past the limit, from a new address: %d, want 429", c)
	}
	w := e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: admin, remote: "192.0.2.4:1"})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("confirmation page for a person past the limit: %d", w.Code)
	}
	// Per address: guesses spread over people from one address are limited.
	for i := 0; i < maxCodeFailures; i++ {
		u := []*user{viewer, approver}[i%2]
		e.do(call{method: "GET", path: ConfirmPath + "?code=GUESS-" + string(rune('A'+i)), as: u, remote: "198.51.100.7:1"})
	}
	code = e.startEnroll(newSeededDevice(t).DeviceKeys, approver.email)
	if c := confirm(approver, code, "198.51.100.7:2"); c != http.StatusTooManyRequests {
		t.Errorf("address past the limit: %d, want 429", c)
	}
	// The window passes: the right code works again.
	e.clock.Advance(codeFailureWindow + time.Second)
	code = e.startEnroll(newSeededDevice(t).DeviceKeys, admin.email)
	if c := confirm(admin, code, "192.0.2.3:1"); c != http.StatusCreated {
		t.Errorf("after the window: %d", c)
	}
}

const defaultCSP = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// formPost sends the confirmation form the way a browser does.
func formPost(e *env, u *user, fields url.Values, header map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": testOrigin, csrfHeader: ""}
	for k, v := range header {
		h[k] = v
	}
	return e.do(call{method: "POST", path: ConfirmPath, body: fields.Encode(), as: u, header: h})
}

// (d) The page a link opens asks for the typed code; only a typed code earns
// the one same-origin confirm button.
func TestConfirmationPageHasOneSameOriginButton(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	viewer, admin := m.users[RoleViewer], m.users[RoleAdmin]
	d := newSeededDevice(t).DeviceKeys
	code := e.startEnroll(d, viewer.email)

	page := e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: viewer})
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") ||
		strings.Count(body, "<form") != 1 || !strings.Contains(body, `<form method="post" action="/devices/confirm">`) ||
		!strings.Contains(body, `name="csrf_token" value="`+viewer.csrf+`"`) || !strings.Contains(body, `name="code"`) ||
		strings.Contains(body, code) || strings.Contains(body, "Confirm this device") || strings.Contains(body, `name="confirm"`) {
		t.Fatalf("confirmation page does not render the form: %d %s\n%s", page.Code, page.Header(), body)
	}
	if got := page.Header().Get("Content-Security-Policy"); got != "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'" {
		t.Errorf("confirmation page CSP: %q", got)
	}
	// Every other answer keeps the default policy: no form may submit.
	for _, w := range []*httptest.ResponseRecorder{
		e.do(call{method: "GET", path: "/v1/me", as: viewer}),
		e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: viewer, header: map[string]string{"Accept": "application/json"}}),
		e.do(call{method: "GET", path: ConfirmPath + "?code=AAAAA-AAAAA", as: viewer}),
		e.do(call{method: "GET", path: "/healthz"}),
	} {
		if got := w.Header().Get("Content-Security-Policy"); got != defaultCSP {
			t.Errorf("another page's CSP changed: %q", got)
		}
	}

	good := url.Values{"code": {code}, "csrf_token": {viewer.csrf}, "confirm": {"1"}}
	refused := map[string]*httptest.ResponseRecorder{
		"cross-origin": formPost(e, viewer, good, map[string]string{"Origin": "https://evil.example"}),
		"null origin":  formPost(e, viewer, good, map[string]string{"Origin": "null"}),
		"no origin":    formPost(e, viewer, good, map[string]string{"Origin": ""}),
		"cross-site":   formPost(e, viewer, good, map[string]string{"Sec-Fetch-Site": "cross-site"}),
		"wrong token":  formPost(e, viewer, url.Values{"code": {code}, "csrf_token": {admin.csrf}}, nil),
		"no token":     formPost(e, viewer, url.Values{"code": {code}}, nil),
	}
	for name, w := range refused {
		if w.Code != http.StatusForbidden {
			t.Errorf("%s form POST: %d, want 403", name, w.Code)
		}
	}
	if _, ok := e.srv.objects.device(d.ID()); ok {
		t.Fatal("a refused POST confirmed the device")
	}
	// Wrong, someone else's and expired codes: the same 404 as the JSON path.
	jsonMiss := e.do(call{method: "POST", path: "/v1/devices", body: `{"code":"AAAAA-AAAAA"}`, as: viewer})
	for name, w := range map[string]*httptest.ResponseRecorder{
		"wrong code":   formPost(e, viewer, url.Values{"code": {"AAAAA-AAAAA"}, "csrf_token": {viewer.csrf}}, nil),
		"foreign code": formPost(e, admin, url.Values{"code": {code}, "csrf_token": {admin.csrf}}, nil),
	} {
		if w.Code != http.StatusNotFound || w.Body.String() != jsonMiss.Body.String() {
			t.Errorf("%s: %d %q, want the JSON path's %d %q", name, w.Code, w.Body, jsonMiss.Code, jsonMiss.Body)
		}
	}
	// A typed code alone earns the details and the button, and confirms nothing.
	typed := formPost(e, viewer, url.Values{"code": {code}, "csrf_token": {viewer.csrf}}, nil)
	details := typed.Body.String()
	if typed.Code != http.StatusOK || strings.Count(details, "<form") != 1 || !strings.Contains(details, "Confirm this device") ||
		!strings.Contains(details, d.Public().Fingerprint()) || !strings.Contains(details, "address <code>") {
		t.Fatalf("typed code page: %d %s", typed.Code, details)
	}
	if _, ok := e.srv.objects.device(d.ID()); ok {
		t.Fatal("a typed code alone confirmed the device")
	}
	// The real button press.
	if w := formPost(e, viewer, good, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "confirmed") {
		t.Fatalf("form confirm: %d %s", w.Code, w.Body)
	}
	if dev, ok := e.srv.objects.device(d.ID()); !ok || dev.Email != viewer.email {
		t.Fatalf("device not confirmed for the viewer: %+v", dev)
	}
	late := e.startEnroll(newSeededDevice(t).DeviceKeys, viewer.email)
	e.clock.Advance(pendingTTL + time.Second)
	if w := formPost(e, viewer, url.Values{"code": {late}, "csrf_token": {viewer.csrf}}, nil); w.Code != http.StatusNotFound || w.Body.String() != jsonMiss.Body.String() {
		t.Errorf("expired code: %d %q", w.Code, w.Body)
	}
}

// (e) Re-wrap on request (design 4.3): a member device wraps the current
// workspace key for a device the roster admitted while the owner's Mac was
// away; the newcomer fetches it and opens it against the root's commitment.
func TestRewrapOnRequestRoutes(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab := m.users[RoleCollaborator]
	cd := m.devs[collab.email]
	target := m.newcomer(ts)
	// The newcomer's own person confirms the device on the server.
	nu := e.member(m.root, "newcomer1@example.org", RoleViewer)
	e.enrollExisting(target, nu)
	m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/members/newcomer1@example.org"), ""), http.StatusNoContent, "add newcomer")

	body := m.rewrapBody(ts, cd, target)
	if w := e.signed(cd, "PUT", m.rewrapPath(ts, target), body); w.Code != http.StatusNoContent {
		t.Fatalf("rewrap: %d %s", w.Code, w.Body)
	}
	// The newcomer gets exactly its re-wrap and opens the key.
	var got struct {
		Rewraps []struct {
			Epoch  uint64 `json:"epoch"`
			Rewrap string `json:"rewrap"`
		} `json:"rewraps"`
	}
	w := e.signed(target, "GET", wsPath(ts, "/rewraps"), "")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Rewraps) != 1 || got.Rewraps[0].Rewrap != body {
		t.Fatalf("newcomer's rewraps: %d %s", w.Code, w.Body)
	}
	signed, _ := teamkeys.ParseSigned([]byte(got.Rewraps[0].Rewrap))
	key, err := target.OpenRewrap(signed, ts.roster, m.latestPacket(ts))
	if err != nil || !key.Equal(ts.wk) {
		t.Fatalf("newcomer opens the rewrap: %v", err)
	}
	// Another device sees none of it.
	w = e.signed(cd, "GET", wsPath(ts, "/rewraps"), "")
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Rewraps) != 0 {
		t.Errorf("another device sees the newcomer's rewrap: %s", w.Body)
	}

	put := func(d *teamkeys.DeviceKeys, path, body string) int { return e.signed(d, "PUT", path, body).Code }
	// A wrapper the roster does not list (a member of the server workspace
	// whose device the owner never admitted): refused.
	stranger := m.e.enrollDevice(m.users[RoleAdmin])
	if c := put(stranger, m.rewrapPath(ts, target), body); c != http.StatusForbidden {
		t.Errorf("rewrap sent by a device that did not wrap it: %d, want 403", c)
	}
	// Signed by one device, claimed by another.
	parsed, _ := teamkeys.ParseSigned([]byte(body))
	forged := wire(t, newSeededDevice(t).signBoardBody(parsed.Body))
	if c := put(cd, m.rewrapPath(ts, target), forged); c != http.StatusForbidden {
		t.Errorf("forged rewrap signature: %d, want 403", c)
	}
	// A target that already has a wrap in the current packet: 409.
	if c := put(cd, m.rewrapPath(ts, ts.owner), m.rewrapBody(ts, cd, ts.owner)); c != http.StatusConflict {
		t.Errorf("rewrap for a device that has a wrap: %d, want 409", c)
	}
	// A target outside the roster: refused.
	outsider := newSeededDevice(t).DeviceKeys
	if c := put(cd, m.rewrapPath(ts, outsider), body); c != http.StatusBadRequest && c != http.StatusForbidden {
		t.Errorf("rewrap for a device outside the roster: %d", c)
	}
	// The path names another target than the wrap: refused.
	other := m.newcomer(ts)
	if c := put(cd, m.rewrapPath(ts, other), body); c != http.StatusBadRequest {
		t.Errorf("rewrap under another target's path: %d, want 400", c)
	}
	// After a rotation, a rewrap for the old epoch is stale: 409.
	stale := m.rewrapBody(ts, cd, other)
	prev := ts.wk
	ts.wk, _ = teamkeys.NewSecretKey()
	ts.roster.Version++
	ts.roster.Epoch++
	m.putRoster(ts)
	m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/keypackets"), m.packetFor(ts, &prev)), http.StatusNoContent, "rotate")
	if c := put(cd, m.rewrapPath(ts, other), stale); c != http.StatusConflict {
		t.Errorf("stale-epoch rewrap: %d, want 409", c)
	}
	// And the newcomer's old-epoch rewrap is no longer listed.
	w = e.signed(target, "GET", wsPath(ts, "/rewraps"), "")
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Rewraps) != 0 {
		t.Errorf("old-epoch rewrap still listed: %s", w.Body)
	}
	// A viewer's device cannot put one.
	if c := put(m.devs[m.users[RoleViewer].email], m.rewrapPath(ts, other), m.rewrapBody(ts, m.devs[m.users[RoleViewer].email], other)); c != http.StatusForbidden {
		t.Errorf("viewer rewraps: %d, want 403", c)
	}
}
