package serverteam

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// newC2World is a matrix world with workspace w1 set up for team objects,
// its role users as members with devices.
func newC2World(t *testing.T) (*matrixWorld, *teamSpace) {
	t.Helper()
	m := newMatrixWorld(t)
	m.team = map[string]*teamSpace{}
	var members []*user
	for _, u := range m.users {
		members = append(members, u)
	}
	m.team[m.w1] = m.setupTeam(m.w1, members)
	return m, m.team[m.w1]
}

func wsPath(ts *teamSpace, rest string) string { return "/v1/workspaces/" + ts.id + rest }

// --- C5 and the coordinator's red-first list: device-signed requests ---

func TestDeviceSignedRequestRefusals(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab, viewer := m.users[RoleCollaborator], m.users[RoleViewer]
	get := wsPath(ts, "/roster")
	if w := e.signed(m.devs[collab.email], "GET", get, ""); w.Code != http.StatusOK {
		t.Fatalf("baseline: %d %s", w.Code, w.Body)
	}

	// An enrolled but unconfirmed device, and one never seen, are refused.
	pending := newSeededDevice(t).DeviceKeys
	e.startEnroll(pending, collab.email)
	for name, d := range map[string]*teamkeys.DeviceKeys{"unconfirmed": pending, "unknown": newSeededDevice(t).DeviceKeys} {
		if w := e.signed(d, "GET", get, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s device: %d, want 401", name, w.Code)
		}
	}

	// A replayed request is refused; a fresh signature passes.
	d := m.devs[collab.email]
	sig, _ := d.SignRequest(testOrigin, "GET", get, nil, e.clock.Now())
	first := e.do(call{method: "GET", path: get, header: SignedRequestHeaders(sig)})
	again := e.do(call{method: "GET", path: get, header: SignedRequestHeaders(sig)})
	if first.Code != http.StatusOK || again.Code != http.StatusUnauthorized || !strings.Contains(again.Body.String(), "replay") {
		t.Errorf("replay: first %d, again %d %s", first.Code, again.Code, again.Body)
	}

	// Signed for another server's origin: refused.
	if w := e.signedAt(d, "https://other.example.org", "GET", get, "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("other audience: %d, want 401", w.Code)
	}
	// Signed for another path, method or body: refused.
	sig, _ = d.SignRequest(testOrigin, "GET", wsPath(ts, "/keypackets"), nil, e.clock.Now())
	if w := e.do(call{method: "GET", path: get, header: SignedRequestHeaders(sig)}); w.Code != http.StatusUnauthorized {
		t.Errorf("other path: %d", w.Code)
	}
	sig, _ = d.SignRequest(testOrigin, "POST", wsPath(ts, "/slots"), []byte(`{}`), e.clock.Now())
	if w := e.do(call{method: "POST", path: wsPath(ts, "/slots"), body: `{ }`, header: SignedRequestHeaders(sig)}); w.Code != http.StatusUnauthorized {
		t.Errorf("other body: %d", w.Code)
	}
	// Stale: signed, then the clock moves past the window.
	sig, _ = d.SignRequest(testOrigin, "GET", get, nil, e.clock.Now())
	e.clock.Advance(requestSkew + time.Second)
	if w := e.do(call{method: "GET", path: get, header: SignedRequestHeaders(sig)}); w.Code != http.StatusUnauthorized {
		t.Errorf("stale: %d", w.Code)
	}
	// Signed before a restart (the replay cache is gone): refused.
	sig, _ = d.SignRequest(testOrigin, "GET", get, nil, e.clock.Now())
	e.clock.Advance(time.Second)
	e.restart()
	if w := e.do(call{method: "GET", path: get, header: SignedRequestHeaders(sig)}); w.Code != http.StatusUnauthorized {
		t.Errorf("signed before restart: %d", w.Code)
	}
	if w := e.signed(d, "GET", get, ""); w.Code != http.StatusOK {
		t.Fatalf("after restart: %d %s", w.Code, w.Body)
	}

	// A viewer's confirmed device cannot create a workspace, add or remove
	// a member, or create a slot.
	vd := m.devs[viewer.email]
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/v1/workspaces", `{}`},
		{"PUT", wsPath(ts, "/members/x@example.org"), ""},
		{"DELETE", wsPath(ts, "/members/"+collab.email), ""},
		{"POST", wsPath(ts, "/slots"), `{}`},
	} {
		if w := e.signed(vd, c.method, c.path, c.body); w.Code != http.StatusForbidden {
			t.Errorf("viewer device %s %s: %d, want 403", c.method, c.path, w.Code)
		}
	}
	// The admin's device can do all four; removal keeps the last manager.
	od := ts.owner
	w := e.signed(od, "POST", "/v1/workspaces", `{}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("device creates workspace: %d %s", w.Code, w.Body)
	}
	newWS := decodeView(t, w.Body.Bytes()).ID
	if w := e.signed(od, "DELETE", "/v1/workspaces/"+newWS+"/members/"+adminEmail, ""); w.Code != http.StatusConflict {
		t.Errorf("device removes the last manager: %d, want 409", w.Code)
	}

	// A device on a workspace its person is not in: the missing-id 404.
	if w := e.signed(od, "POST", "/v1/workspaces/"+newWS+"/slots", `{}`); w.Code != http.StatusCreated {
		t.Fatalf("slot in new workspace: %d", w.Code)
	}
	if w := e.signed(d, "GET", "/v1/workspaces/"+newWS+"/roster", ""); w.Code != http.StatusNotFound || w.Body.String() != errWorkspaceNotFound.msg+"\n" {
		t.Errorf("non-member device: %d %q", w.Code, w.Body)
	}

	// A browser on another origin, or marked cross-site, is refused even
	// with a valid device signature.
	for _, h := range []map[string]string{{"Origin": "https://evil.example"}, {"Origin": "null"}, {"Sec-Fetch-Site": "cross-site"}} {
		if w := e.signedAt(d, testOrigin, "GET", get, "", h); w.Code != http.StatusForbidden {
			t.Errorf("device request with %v: %d, want 403", h, w.Code)
		}
	}
	// A session cookie does not open a device-only route.
	if w := e.do(call{method: "PUT", path: wsPath(ts, "/roster"), body: m.signedRoster(ts), as: m.root}); w.Code != http.StatusUnauthorized {
		t.Errorf("session on a device-only route: %d, want 401", w.Code)
	}
	// A revoked device is refused at once.
	if w := e.do(call{method: "DELETE", path: "/v1/devices/" + d.ID(), as: m.root}); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", w.Code, w.Body)
	}
	if w := e.signed(d, "GET", get, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("revoked device: %d", w.Code)
	}
}

// The replay cache under concurrency: one signed request sent from many
// goroutines at once is served exactly once (run with -race).
func TestReplayCacheServesASignedRequestOnce(t *testing.T) {
	m, ts := newC2World(t)
	d := m.devs[m.users[RoleCollaborator].email]
	sig, _ := d.SignRequest(testOrigin, "GET", wsPath(ts, "/boards"), nil, m.e.clock.Now())
	var wg sync.WaitGroup
	codes := make(chan int, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("GET", wsPath(ts, "/boards"), nil)
			for k, v := range SignedRequestHeaders(sig) {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			m.e.srv.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == http.StatusOK {
			ok++
		} else if c != http.StatusUnauthorized {
			t.Errorf("unexpected %d", c)
		}
	}
	if ok != 1 {
		t.Fatalf("served %d times, want exactly once", ok)
	}
}

func TestReplayCacheFailsClosedWhenFull(t *testing.T) {
	var n requestNonces
	now := time.Unix(1_000_000, 0)
	for i := 0; i < maxRequestNonces; i++ {
		if !n.claim("d", []byte(fmt.Sprint(i)), now.Add(time.Minute), now) {
			t.Fatalf("claim %d refused early", i)
		}
	}
	if n.claim("d", []byte("one more"), now.Add(time.Minute), now) {
		t.Fatal("a full cache accepted a new nonce")
	}
	// Once entries expire they are dropped and new nonces are accepted, but
	// a replay inside its window is still refused.
	later := now.Add(2 * time.Minute)
	if !n.claim("d", []byte("after expiry"), later.Add(time.Minute), later) {
		t.Fatal("expired entries were not dropped")
	}
	if n.claim("d", []byte("after expiry"), later.Add(time.Minute), later) {
		t.Fatal("replay accepted")
	}
}

func TestEnrollmentNeedsAPersonToConfirm(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	viewer, admin := m.users[RoleViewer], m.users[RoleAdmin]
	d := newSeededDevice(t).DeviceKeys
	// A statement made for another server is refused.
	other, _ := d.SignStatement("https://other.example.org", e.clock.Now())
	body, _ := json.Marshal(map[string]string{"email": viewer.email, "statement": wire(t, other)})
	if w := e.do(call{method: "POST", path: "/v1/enroll", body: string(body)}); w.Code != http.StatusBadRequest {
		t.Fatalf("statement for another origin: %d", w.Code)
	}
	// The Mac gets a code and a stable confirmation address.
	sbody, _ := json.Marshal(map[string]string{"email": viewer.email, "statement": statement(t, e, d)})
	w := e.do(call{method: "POST", path: "/v1/enroll", body: string(sbody)})
	var got struct {
		Code        string `json:"code"`
		ConfirmURL  string `json:"confirm_url"`
		Fingerprint string `json:"fingerprint"`
	}
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("enroll: %d %s", w.Code, w.Body)
	}
	if got.ConfirmURL != testOrigin+ConfirmPath+"?code="+got.Code || got.Fingerprint != d.Public().Fingerprint() || len(got.Code) != 11 {
		t.Fatalf("enroll answer: %+v", got)
	}
	page := func(u *user, code string) *httptest.ResponseRecorder {
		return e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: u})
	}
	confirm := func(u *user, code string) int {
		return e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, code), as: u}).Code
	}
	// The page is session-gated; it asks for the code and does not echo it.
	if w := e.do(call{method: "GET", path: ConfirmPath + "?code=" + got.Code}); w.Code != http.StatusUnauthorized {
		t.Errorf("confirmation page without a session: %d", w.Code)
	}
	if w := page(viewer, strings.ToLower(got.Code)); w.Code != http.StatusOK || strings.Contains(w.Body.String(), got.Code) || !strings.Contains(w.Body.String(), `name="code"`) {
		t.Errorf("confirmation page: %d %s", w.Code, w.Body)
	}
	// Someone else's session: neither the page nor the confirmation.
	if w := page(admin, got.Code); w.Code != http.StatusNotFound {
		t.Errorf("another person's page: %d, want 404", w.Code)
	}
	if c := confirm(admin, got.Code); c != http.StatusNotFound {
		t.Errorf("another person confirms: %d, want 404", c)
	}
	// A wrong code.
	if c := confirm(viewer, "AAAAA-AAAAA"); c != http.StatusNotFound {
		t.Errorf("wrong code: %d, want 404", c)
	}
	// Confirming needs CSRF and a same-origin request.
	if w := e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, got.Code), as: viewer, noCSRF: true}); w.Code != http.StatusForbidden {
		t.Errorf("confirm without CSRF: %d", w.Code)
	}
	if w := e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, got.Code), as: viewer,
		header: map[string]string{"Origin": "https://evil.example"}}); w.Code != http.StatusForbidden {
		t.Errorf("confirm from another origin: %d", w.Code)
	}
	if c := confirm(viewer, got.Code); c != http.StatusCreated {
		t.Fatalf("confirm: %d", c)
	}
	if dev, ok := e.srv.objects.device(d.ID()); !ok || dev.Email != viewer.email {
		t.Fatalf("device bound to %+v", dev)
	}
	if c := confirm(viewer, got.Code); c != http.StatusNotFound {
		t.Errorf("a code confirms twice: %d", c)
	}
	// A person with no role cannot confirm, and a code expires.
	none := m.users[RoleNone]
	code := e.startEnroll(newSeededDevice(t).DeviceKeys, none.email)
	if c := confirm(none, code); c != http.StatusForbidden {
		t.Errorf("no role confirms: %d, want 403", c)
	}
	code = e.startEnroll(newSeededDevice(t).DeviceKeys, viewer.email)
	e.clock.Advance(pendingTTL + time.Second)
	if c := confirm(viewer, code); c != http.StatusNotFound {
		t.Errorf("expired code: %d, want 404", c)
	}
}

// The root holder fetches the exact frozen bytes before signing the freeze
// record (lane D contract point 2).
func TestPendingFreezeFetch(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab := m.users[RoleCollaborator]
	m.expect(m.publish(ts, collab.email, "will freeze"), http.StatusNoContent, "publish")
	m.expect(e.signed(ts.owner, "DELETE", wsPath(ts, "/members/"+collab.email), ""), http.StatusNoContent, "remove")
	path := wsPath(ts, "/freezes/"+ts.slot+"/"+m.devs[collab.email].ID()) + "/pending"
	// A device that is not a root holder is refused, whatever its role.
	if w := e.signed(m.devs[m.users[RoleAdmin].email], "GET", path, ""); w.Code != http.StatusForbidden {
		t.Errorf("non-root device: %d, want 403", w.Code)
	}
	w := e.signed(ts.owner, "GET", path, "")
	var got struct{ State, Board, Digest string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.State != "pending" {
		t.Fatalf("pending fetch: %d %s", w.Code, w.Body)
	}
	if got.Board != wire(t, m.lastBoard) {
		t.Error("pending fetch does not return the stored bytes")
	}
	stored, _ := teamkeys.ParseSigned([]byte(got.Board))
	if fmt.Sprintf("%x", teamkeys.BoardDigest(stored)) != got.Digest {
		t.Error("digest is not teamkeys.BoardDigest of the stored board")
	}
	rec, _ := ts.root.SignFreeze(stored, e.clock.Now())
	m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+m.devs[collab.email].ID()), wire(t, rec)), http.StatusNoContent, "freeze")
	// After the freeze: the record, not a pending fetch.
	var after struct {
		State        string `json:"state"`
		FreezeRecord string `json:"freeze_record"`
		Board        string `json:"board"`
	}
	w = e.signed(ts.owner, "GET", path, "")
	if json.Unmarshal(w.Body.Bytes(), &after) != nil || after.State != "frozen" || after.FreezeRecord != wire(t, rec) || after.Board != "" {
		t.Errorf("after the freeze: %d %s", w.Code, w.Body)
	}
	// A live board has nothing pending.
	if w := e.signed(ts.owner, "GET", wsPath(ts, "/freezes/"+ts.slot+"/"+ts.owner.ID())+"/pending", ""); w.Code != http.StatusNotFound {
		t.Errorf("live board: %d, want 404", w.Code)
	}
}

// --- C6: roster, key packets, recovery kit ---

func TestRosterAndKeyPacketRules(t *testing.T) {
	m, ts := newC2World(t)
	e, od := m.e, ts.owner
	put := func(path, body string) int { return e.signed(od, "PUT", wsPath(ts, path), body).Code }

	// Pinned root: the same key again is fine, another is refused.
	other, _ := teamkeys.GenerateRoot()
	same, _ := json.Marshal(map[string]any{"root_pub": ts.root.Public()})
	diff, _ := json.Marshal(map[string]any{"root_pub": other.Public()})
	if c := put("/root", string(same)); c != http.StatusNoContent {
		t.Errorf("same root again: %d", c)
	}
	if c := put("/root", string(diff)); c != http.StatusConflict {
		t.Errorf("another root: %d, want 409", c)
	}

	// Roster: byte-identical round trip, including whitespace the client chose.
	ts.roster.Version++
	signed, _ := ts.root.SignRoster(ts.roster)
	raw := strings.Replace(wire(t, signed), `,"body"`, `,  "body"`, 1)
	if c := put("/roster", raw); c != http.StatusNoContent {
		t.Fatalf("roster with whitespace: %d", c)
	}
	if got := e.signed(od, "GET", wsPath(ts, "/roster"), "").Body.String(); got != raw {
		t.Fatalf("roster not returned byte-identical:\n%s\n%s", got, raw)
	}
	if c := put("/roster", raw); c != http.StatusNoContent {
		t.Errorf("same roster again: %d", c)
	}
	// Lower or equal version, and a lower epoch, get 409.
	old := *ts.roster
	old.Version--
	if c := put("/roster", wire(t, mustSign(t, ts.root, &old))); c != http.StatusConflict {
		t.Errorf("lower version: %d, want 409", c)
	}
	eq := *ts.roster
	eq.Members = eq.Members[:1]
	if c := put("/roster", wire(t, mustSign(t, ts.root, &eq))); c != http.StatusConflict {
		t.Errorf("equal version, other content: %d, want 409", c)
	}
	ts.roster.Version++
	ts.roster.Epoch = 1
	if c := put("/roster", wire(t, mustSign(t, ts.root, ts.roster))); c != http.StatusNoContent {
		t.Fatal(c)
	}
	low := *ts.roster
	low.Version++
	low.Epoch = 0
	if c := put("/roster", wire(t, mustSign(t, ts.root, &low))); c != http.StatusConflict {
		t.Errorf("epoch down: %d, want 409", c)
	}
	// Signed by another key: refused, nothing stored.
	forged := *ts.roster
	forged.Version += 10
	if c := put("/roster", wire(t, mustSign(t, other, &forged))); c != http.StatusForbidden {
		t.Errorf("non-root roster: %d, want 403", c)
	}

	// Key packets: the latest per epoch. Epoch 0's packet is from setup.
	prev := ts.wk
	ts.wk, _ = teamkeys.NewSecretKey()
	p1 := m.packetFor(ts, &prev)
	if c := put("/keypackets", p1); c != http.StatusNoContent {
		t.Fatalf("epoch 1 packet: %d", c)
	}
	// An admission at epoch 1: new roster version, new packet, same epoch.
	ts.roster.Version++
	m.putRoster(ts)
	p1b := m.packetFor(ts, &prev)
	if c := put("/keypackets", p1b); c != http.StatusNoContent {
		t.Fatalf("epoch 1 packet for the admission: %d", c)
	}
	if got := e.signed(od, "GET", wsPath(ts, "/keypackets/1"), "").Body.String(); got != p1b {
		t.Error("epoch 1 does not serve its latest packet")
	}
	if c := put("/keypackets", p1); c != http.StatusConflict {
		t.Errorf("older packet for the epoch: %d, want 409", c)
	}
	if w := e.signed(od, "GET", wsPath(ts, "/keypackets/0"), ""); w.Code != http.StatusOK {
		t.Errorf("epoch 0 packet no longer served: %d", w.Code)
	}
	var list struct {
		Packets []struct {
			Epoch uint64 `json:"epoch"`
		} `json:"packets"`
	}
	json.Unmarshal(e.signed(od, "GET", wsPath(ts, "/keypackets"), "").Body.Bytes(), &list)
	if len(list.Packets) != 2 {
		t.Errorf("packet list: %+v", list)
	}
	// A packet signed by another key is refused.
	bad, _ := other.BuildKeyPacket(ts.roster, ts.wk, &prev)
	if c := put("/keypackets", wire(t, bad)); c != http.StatusForbidden {
		t.Errorf("non-root packet: %d, want 403", c)
	}

	// Recovery kit: only for the pinned root; read by an Admin only.
	kit, _ := other.SealRecoveryKit(ts.id, mustCode(t))
	kraw, _ := json.Marshal(kit)
	if c := put("/recovery-kit", string(kraw)); c != http.StatusBadRequest {
		t.Errorf("kit for another root: %d, want 400", c)
	}
	if got := e.signed(od, "GET", wsPath(ts, "/recovery-kit"), "").Body.String(); got != ts.kit {
		t.Error("recovery kit not returned byte-identical")
	}
	if w := e.signed(m.devs[m.users[RoleCollaborator].email], "GET", wsPath(ts, "/recovery-kit"), ""); w.Code != http.StatusForbidden {
		t.Errorf("collaborator reads the kit: %d", w.Code)
	}
}

func mustSign(t *testing.T, root *teamkeys.RootKey, r *teamkeys.Roster) *teamkeys.Signed {
	t.Helper()
	s, err := root.SignRoster(r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustCode(t *testing.T) string {
	c, err := teamkeys.NewRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// --- C7: boards ---

func TestBoardRules(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab := m.users[RoleCollaborator]
	d := m.devs[collab.email]
	path := m.boardPath(ts, d)
	if w := m.publish(ts, collab.email, "one"); w.Code != http.StatusNoContent {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	// Lower or equal sequence: 409.
	ts.seq[collab.email] = 0
	if w := m.publish(ts, collab.email, "replayed"); w.Code != http.StatusConflict {
		t.Errorf("lower sequence: %d, want 409", w.Code)
	}
	ts.seq[collab.email] = 1

	// Oversize: 413 and nothing written.
	big := strings.Repeat("x", maxBoardBody+1)
	before := snapshotDir(t, e.cfg.DataDir)
	if w := e.signed(d, "PUT", path, big); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize: %d, want 413", w.Code)
	}
	if after := snapshotDir(t, e.cfg.DataDir); !bytes.Equal(before, after) {
		t.Error("an oversize board changed the data directory")
	}

	// A board with a section the server does not know, and an unknown
	// envelope field, is stored and returned byte for byte (design 9.1).
	sd := newSeededDevice(t)
	m.devs["sd@example.org"] = sd.DeviceKeys
	sdUser := e.member(m.root, "sd@example.org", RoleCollaborator)
	e.enrollExisting(sd.DeviceKeys, sdUser)
	m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/members/sd@example.org"), ""), http.StatusNoContent, "add sd")
	ts.roster.Members = append(ts.roster.Members, teamkeys.RosterMember{Subject: "sd@example.org", Role: "member",
		Devices: []teamkeys.RosterDevice{{DevicePublic: sd.Public(), State: teamkeys.DeviceActive}}})
	m.bumpRoster(ts)
	body, _ := m.boardBody(ts, "sd@example.org", "main")
	parsed, _ := teamkeys.ParseSigned([]byte(body))
	env := map[string]any{}
	json.Unmarshal(parsed.Body, &env)
	env["sections"] = append(env["sections"].([]any), map[string]any{"id": "spend", "key_ref": "aud:test",
		"nonce": base64.StdEncoding.EncodeToString(make([]byte, 12)), "ciphertext": base64.StdEncoding.EncodeToString(make([]byte, 48))})
	env["spend_audience_hint"] = "aud-test"
	envBody, _ := json.Marshal(env)
	reserved := wire(t, sd.signBoardBody(envBody))
	spath := m.boardPath(ts, sd.DeviceKeys)
	if w := e.signed(sd.DeviceKeys, "PUT", spath, reserved); w.Code != http.StatusNoContent {
		t.Fatalf("reserved-section board: %d %s", w.Code, w.Body)
	}
	if got := e.signed(ts.owner, "GET", spath, "").Body.String(); got != reserved {
		t.Error("reserved-section board not returned byte-identical")
	}
	// And a milestone 1 reader still opens main from what the server returned.
	back, _ := teamkeys.ParseSigned([]byte(e.signed(ts.owner, "GET", spath, "").Body.String()))
	kr := teamkeys.NewKeyring(ts.id)
	kr.Add(ts.roster.Epoch, ts.wk)
	if ob, err := (teamkeys.BoardReader{Keys: teamkeys.WorkspaceKeys(kr, nil)}).Open(back, ts.roster); err != nil || len(ob.Skipped) != 1 {
		t.Errorf("milestone 1 reader on the served board: %v %+v", err, ob)
	}

	// Signed by another device than its author: refused.
	h := teamkeys.BoardHeader{Workspace: ts.id, Slot: ts.slot, Subject: collab.email, Device: d.ID(), Seq: 50, Epoch: ts.roster.Epoch}
	parsed2, _ := teamkeys.ParseSigned([]byte(mustSeal(t, d, h, ts.wk)))
	forged := wire(t, sd.signBoardBody(parsed2.Body))
	if w := e.signed(d, "PUT", path, forged); w.Code != http.StatusForbidden {
		t.Errorf("non-author signature: %d, want 403", w.Code)
	}
	// Another subject, or another device's path: refused.
	h.Subject = m.users[RoleAdmin].email
	if w := e.signed(d, "PUT", path, mustSeal(t, d, h, ts.wk)); w.Code != http.StatusBadRequest {
		t.Errorf("board for another subject: %d, want 400", w.Code)
	}
	h.Subject = collab.email
	if w := e.signed(d, "PUT", m.boardPath(ts, ts.owner), mustSeal(t, d, h, ts.wk)); w.Code != http.StatusForbidden {
		t.Errorf("push to another device's board: %d, want 403", w.Code)
	}
	// Epoch other than the roster's: refused.
	h.Epoch = ts.roster.Epoch + 1
	if w := e.signed(d, "PUT", path, mustSeal(t, d, h, ts.wk)); w.Code != http.StatusConflict {
		t.Errorf("board at another epoch: %d, want 409", w.Code)
	}
	// A device the roster marks removed: its board is not accepted (point 6).
	for i := range ts.roster.Members {
		if ts.roster.Members[i].Subject == collab.email {
			e0 := ts.roster.Epoch
			ts.roster.Members[i].Devices[0].State = teamkeys.DeviceRemoved
			ts.roster.Members[i].Devices[0].RemovedAt = e.clock.Now().Format(time.RFC3339)
			ts.roster.Members[i].Devices[0].RemovedInEpoch = &e0
		}
	}
	m.bumpRoster(ts)
	if w := m.publish(ts, collab.email, "after removal in roster"); w.Code != http.StatusForbidden {
		t.Errorf("roster-removed device publishes: %d, want 403", w.Code)
	}
	// A slot that does not exist.
	if w := e.signed(d, "PUT", wsPath(ts, "/boards/"+strings.Repeat("a", 32)+"/"+d.ID()), "{}"); w.Code != http.StatusNotFound {
		t.Errorf("unknown slot: %d", w.Code)
	}
	// The list carries an entity tag; an unchanged list is 304.
	w := e.signed(ts.owner, "GET", wsPath(ts, "/boards"), "")
	tag := w.Header().Get("ETag")
	sig, _ := ts.owner.SignRequest(testOrigin, "GET", wsPath(ts, "/boards"), nil, e.clock.Now())
	hdr := SignedRequestHeaders(sig)
	hdr["If-None-Match"] = tag
	if w := e.do(call{method: "GET", path: wsPath(ts, "/boards"), header: hdr}); tag == "" || w.Code != http.StatusNotModified {
		t.Errorf("entity tag: %q %d", tag, w.Code)
	}
}

func mustSeal(t *testing.T, d *teamkeys.DeviceKeys, h teamkeys.BoardHeader, wk teamkeys.SecretKey) string {
	t.Helper()
	s, err := d.SealBoard(h, wk, []byte("doc"))
	if err != nil {
		t.Fatal(err)
	}
	return wire(t, s)
}

// snapshotDir returns every file's path and bytes under dir.
func snapshotDir(t *testing.T, dir string) []byte {
	t.Helper()
	var out bytes.Buffer
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(path)
		fmt.Fprintf(&out, "%s %d\n", path, len(data))
		out.Write(data)
		return nil
	})
	return out.Bytes()
}

// --- C8: removal freezes; point 6: a frozen board needs its freeze record ---

func TestRemovalFreezesBoardsAndNeverDeletes(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab := m.users[RoleCollaborator]
	d := m.devs[collab.email]
	m.expect(m.publish(ts, collab.email, "before removal"), http.StatusNoContent, "publish")
	board := m.lastBoard
	path := m.boardPath(ts, d)
	m.expect(e.signed(ts.owner, "DELETE", wsPath(ts, "/members/"+collab.email), ""), http.StatusNoContent, "remove")

	// The removed member's next request: the missing-workspace 404.
	if w := e.signed(d, "GET", wsPath(ts, "/boards"), ""); w.Code != http.StatusNotFound {
		t.Errorf("removed member reads: %d, want 404", w.Code)
	}
	if w := m.publish(ts, collab.email, "after removal"); w.Code != http.StatusNotFound {
		t.Errorf("removed member publishes: %d, want 404", w.Code)
	}
	// Still listed, flagged frozen; not served until the freeze record.
	var list struct {
		Boards []boardView `json:"boards"`
	}
	json.Unmarshal(e.signed(ts.owner, "GET", wsPath(ts, "/boards"), "").Body.Bytes(), &list)
	found := false
	for _, b := range list.Boards {
		if b.Device == d.ID() {
			found = b.FrozenAt != "" && !b.FreezeVerified
		}
	}
	if !found {
		t.Fatalf("frozen board not listed as frozen and unverified: %+v", list)
	}
	if w := e.signed(ts.owner, "GET", path, ""); w.Code != http.StatusConflict {
		t.Errorf("frozen board served without a freeze record: %d, want 409", w.Code)
	}
	// A freeze record that does not match, or is not root-signed: refused.
	other, _ := teamkeys.GenerateRoot()
	wrongKey, _ := other.SignFreeze(board, e.clock.Now())
	if w := e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+d.ID()), wire(t, wrongKey)); w.Code != http.StatusForbidden {
		t.Errorf("non-root freeze record: %d, want 403", w.Code)
	}
	m.expect(m.publish(ts, m.root.email, "owner again"), http.StatusNoContent, "owner board")
	wrongBoard, _ := ts.root.SignFreeze(m.lastBoard, e.clock.Now())
	if w := e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+d.ID()), wire(t, wrongBoard)); w.Code != http.StatusNotFound && w.Code != http.StatusConflict {
		t.Errorf("freeze record for another board: %d", w.Code)
	}
	// The removed device's key can still sign: a substitute "last board" at
	// the same slot, device and sequence, pinned by a genuine root-signed
	// record, must not match what the server stored.
	hdr, _ := teamkeys.ReadBoardHeader(board)
	substitute, _ := d.SealBoard(hdr, ts.wk, []byte("forged last board"))
	subRec, _ := ts.root.SignFreeze(substitute, e.clock.Now())
	if w := e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+d.ID()), wire(t, subRec)); w.Code != http.StatusConflict {
		t.Errorf("freeze record for a substitute board: %d, want 409", w.Code)
	}
	rec, _ := ts.root.SignFreeze(board, e.clock.Now())
	if w := e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+d.ID()), wire(t, rec)); w.Code != http.StatusNoContent {
		t.Fatalf("freeze record: %d %s", w.Code, w.Body)
	}
	w := e.signed(ts.owner, "GET", path, "")
	if w.Code != http.StatusOK || w.Body.String() != wire(t, board) || w.Header().Get("Commandem-Board-Frozen-At") == "" {
		t.Fatalf("frozen board after its record: %d frozen-at %q", w.Code, w.Header().Get("Commandem-Board-Frozen-At"))
	}
	// A freeze record for a board that is not frozen: refused.
	live, _ := ts.root.SignFreeze(m.lastBoard, e.clock.Now())
	if w := e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+ts.owner.ID()), wire(t, live)); w.Code != http.StatusConflict {
		t.Errorf("freeze record for a live board: %d, want 409", w.Code)
	}

	// Re-admitted, the same member and key still cannot write or delete it.
	m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/members/"+collab.email), ""), http.StatusNoContent, "re-add")
	if w := m.publish(ts, collab.email, "overwrite frozen"); w.Code != http.StatusConflict {
		t.Errorf("put on a frozen board by its own key: %d, want 409", w.Code)
	}
	if w := e.signed(d, "DELETE", path, ""); w.Code != http.StatusConflict {
		t.Errorf("delete of a frozen board by its own key: %d, want 409", w.Code)
	}
	// Any other key: not its board.
	if w := e.signed(ts.owner, "DELETE", path, ""); w.Code != http.StatusForbidden {
		t.Errorf("delete of a frozen board by another key: %d, want 403", w.Code)
	}
	if w := e.signed(ts.owner, "GET", path, ""); w.Body.String() != wire(t, board) {
		t.Error("frozen board changed")
	}

	// Revoking a device freezes its boards too.
	m.expect(m.publish(ts, m.users[RoleApprover].email, "approver"), http.StatusNoContent, "approver board")
	ad := m.devs[m.users[RoleApprover].email]
	m.expect(e.do(call{method: "DELETE", path: "/v1/devices/" + ad.ID(), as: m.root}), http.StatusNoContent, "revoke")
	if w := e.signed(ts.owner, "GET", m.boardPath(ts, ad), ""); w.Code != http.StatusConflict {
		t.Errorf("revoked device's board: %d, want 409 until its freeze record", w.Code)
	}
}

// --- C9: plaintext absence (lane A review point 3) ---

// markerForms returns a marker and its base64 forms at every alignment, so
// a marker inside a base64-encoded body is found too.
func markerForms(marker string) []string {
	forms := []string{marker}
	for pad := 0; pad < 3; pad++ {
		enc := base64.StdEncoding.EncodeToString(append(bytes.Repeat([]byte{'#'}, pad), marker...))
		// Drop the characters that depend on the padding bytes and on what
		// follows, keeping the stable middle.
		start := (pad*4 + 2) / 3
		forms = append(forms, enc[start+1:len(enc)-4])
	}
	return forms
}

// findMarkers lists every marker form found in any file under dir or in log.
func findMarkers(t *testing.T, dir string, log []byte, markers []string) []string {
	t.Helper()
	var hits []string
	scan := func(where string, data []byte) {
		for _, mk := range markers {
			for _, form := range markerForms(mk) {
				if bytes.Contains(data, []byte(form)) {
					hits = append(hits, fmt.Sprintf("%s holds %q (as %q)", where, mk, form))
				}
			}
		}
	}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			scan(path, data)
		}
		return nil
	})
	scan("server log", log)
	return hits
}

func TestPlaintextNeverReachesTheServer(t *testing.T) {
	markers := []string{"MARKER-TITLE-Quokka", "m-5eaf00d1", "MARKER-SLOT-Wombat", "MARKER-WORKSPACE-Numbat"}
	run := func(t *testing.T, leak bool) []string {
		m, ts := newC2World(t)
		e := m.e
		// Names live only in the roster's sealed section.
		if err := teamkeys.SealRosterNames(ts.roster, ts.wk, teamkeys.RosterNames{WorkspaceName: markers[3],
			Slots: map[string]string{ts.slot: markers[2]}}); err != nil {
			t.Fatal(err)
		}
		m.bumpRoster(ts)
		m.putPacket(ts)
		doc := fmt.Sprintf(`{"missions":[{"id":%q,"title":%q}],"slot":%q}`, markers[1], markers[0], markers[2])
		for _, u := range []*user{m.root, m.users[RoleCollaborator], m.users[RoleApprover]} {
			m.expect(m.publish(ts, u.email, doc), http.StatusNoContent, "publish")
			m.expect(m.publish(ts, u.email, doc), http.StatusNoContent, "publish again")
		}
		if leak {
			// The control: a client that leaks the title into a clear
			// envelope field. The scan must find it, or it proves nothing.
			sd := newSeededDevice(t)
			u := e.member(m.root, "leaky@example.org", RoleCollaborator)
			e.enrollExisting(sd.DeviceKeys, u)
			m.devs[u.email] = sd.DeviceKeys
			m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/members/"+u.email), ""), http.StatusNoContent, "add leaky")
			ts.roster.Members = append(ts.roster.Members, teamkeys.RosterMember{Subject: u.email, Role: "member",
				Devices: []teamkeys.RosterDevice{{DevicePublic: sd.Public(), State: teamkeys.DeviceActive}}})
			m.bumpRoster(ts)
			body, _ := m.boardBody(ts, u.email, "sealed")
			parsed, _ := teamkeys.ParseSigned([]byte(body))
			env := map[string]any{}
			json.Unmarshal(parsed.Body, &env)
			env["debug_title"] = markers[0]
			envBody, _ := json.Marshal(env)
			m.expect(e.signed(sd.DeviceKeys, "PUT", m.boardPath(ts, sd.DeviceKeys), wire(t, sd.signBoardBody(envBody))), http.StatusNoContent, "leaky board")
		}
		// A device admitted while the owner was away gets the key by re-wrap.
		target := m.newcomer(ts)
		m.expect(e.signed(m.devs[m.users[RoleCollaborator].email], "PUT", m.rewrapPath(ts, target),
			m.rewrapBody(ts, m.devs[m.users[RoleCollaborator].email], target)), http.StatusNoContent, "rewrap")
		// Read everything back, remove a member, freeze, back up.
		for _, u := range []*user{m.root, m.users[RoleCollaborator]} {
			e.signed(m.devs[u.email], "GET", wsPath(ts, "/boards"), "")
			e.signed(m.devs[u.email], "GET", m.boardPath(ts, ts.owner), "")
		}
		m.expect(e.signed(ts.owner, "DELETE", wsPath(ts, "/members/"+m.users[RoleApprover].email), ""), http.StatusNoContent, "remove")
		pending := e.signed(ts.owner, "GET", wsPath(ts, "/freezes/"+ts.slot+"/"+m.devs[m.users[RoleApprover].email].ID())+"/pending", "")
		var got struct{ Board string }
		json.Unmarshal(pending.Body.Bytes(), &got)
		frozen, err := teamkeys.ParseSigned([]byte(got.Board))
		if err != nil {
			t.Fatalf("pending fetch: %d %s", pending.Code, pending.Body)
		}
		rec, _ := ts.root.SignFreeze(frozen, e.clock.Now())
		m.expect(e.signed(ts.owner, "PUT", wsPath(ts, "/freezes/"+ts.slot+"/"+m.devs[m.users[RoleApprover].email].ID()), wire(t, rec)), http.StatusNoContent, "freeze")
		code := e.startEnroll(newSeededDevice(t).DeviceKeys, m.users[RoleViewer].email)
		e.do(call{method: "GET", path: ConfirmPath + "?code=" + code, as: m.users[RoleViewer]})
		if _, err := Backup(e.cfg.DataDir, filepath.Join(t.TempDir(), "b.tgz")); err != nil {
			t.Fatal(err)
		}
		return findMarkers(t, e.cfg.DataDir, e.log.Bytes(), markers)
	}
	t.Run("control: a leaking client is caught", func(t *testing.T) {
		if hits := run(t, true); len(hits) == 0 {
			t.Fatal("the scan found nothing in a data directory that holds a leaked title: it cannot discriminate")
		}
	})
	t.Run("no fixture plaintext is stored or logged", func(t *testing.T) {
		if hits := run(t, false); len(hits) != 0 {
			t.Fatalf("plaintext reached the server:\n%s", strings.Join(hits, "\n"))
		}
	})
}

// --- C10: audit and backup ---

func TestPublishAndReadAuditIsCoalesced(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	countLines := func(action string) int {
		data, _ := os.ReadFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
		return bytes.Count(data, []byte(`"action":"`+action+`"`))
	}
	before := countLines("board.publish")
	for i := 0; i < 1000; i++ {
		m.expect(m.publish(ts, m.root.email, "busy"), http.StatusNoContent, "publish")
		e.signed(ts.owner, "GET", m.boardPath(ts, ts.owner), "")
	}
	if got := countLines("board.publish") - before; got > 1 {
		t.Fatalf("1000 publishes in one hour wrote %d publish lines, want at most 1", got)
	}
	if got := countLines("board.read"); got > 2 {
		t.Fatalf("1000 reads wrote %d read lines", got)
	}
	inHour := countLines("board.publish")
	e.clock.Advance(time.Hour)
	m.expect(m.publish(ts, m.root.email, "next hour"), http.StatusNoContent, "publish")
	if got := countLines("board.publish") - inHour; got != 1 {
		t.Fatalf("a new hour should write exactly one new line: %d", got)
	}
	for _, action := range []string{"device.enroll", "root.pin", "roster.put", "keypacket.put", "recoverykit.put", "board.freeze", "freeze.record.put", "workspace.member.remove"} {
		if countLines(action) == 0 {
			t.Errorf("no %s line in the audit log", action)
		}
	}
}

func TestBackupRestoresAWorkspaceWithAFrozenBoard(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	frozenPath := m.boardPath(ts, m.devs[leaverEmail])
	want := e.signed(ts.owner, "GET", frozenPath, "").Body.String()
	if want != wire(t, ts.frozen) {
		t.Fatal("precondition: frozen board not served")
	}
	archive := filepath.Join(t.TempDir(), "team.tgz")
	if _, err := Backup(e.cfg.DataDir, archive); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(archive, restored); err != nil {
		t.Fatal(err)
	}
	e.srv.Close()
	e.srv = nil
	e.cfg.DataDir = restored
	e.restart()
	if w := e.signed(ts.owner, "GET", frozenPath, ""); w.Code != http.StatusOK || w.Body.String() != want || w.Header().Get("Commandem-Board-Frozen-At") == "" {
		t.Fatalf("restored frozen board: %d", w.Code)
	}
	if got := e.signed(ts.owner, "GET", wsPath(ts, "/roster"), "").Body.String(); got != m.signedRoster(ts) {
		t.Error("restored roster differs")
	}
	if m.publish(ts, m.root.email, "after restore").Code != http.StatusNoContent {
		t.Error("cannot publish after restore")
	}
}

func TestCorruptObjectIsQuarantinedAndTheRestStillList(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	m.expect(m.publish(ts, m.users[RoleCollaborator].email, "keep"), http.StatusNoContent, "publish")
	bad := filepath.Join(e.cfg.DataDir, "workspaces", ts.id, "boards", ts.slot, ts.owner.ID()+".json")
	os.WriteFile(bad, []byte("{not json"), 0o600)
	newer := filepath.Join(e.cfg.DataDir, "workspaces", ts.id, "keypackets", "0.json")
	os.WriteFile(newer, []byte(`{"schema_version":99,"blob":"x"}`), 0o600)
	e.restart()
	if _, err := os.Stat(bad + ".corrupt"); err != nil {
		t.Errorf("corrupt board not quarantined: %v", err)
	}
	if data, _ := os.ReadFile(newer); string(data) != `{"schema_version":99,"blob":"x"}` {
		t.Error("newer-schema packet was rewritten")
	}
	var list struct {
		Boards []boardView `json:"boards"`
	}
	json.Unmarshal(e.signed(m.devs[m.users[RoleCollaborator].email], "GET", wsPath(ts, "/boards"), "").Body.Bytes(), &list)
	if len(list.Boards) != 2 { // the collaborator's board and the leaver's frozen one
		t.Errorf("boards after quarantine: %+v", list.Boards)
	}
	if !strings.Contains(e.log.String(), "quarantined") || !strings.Contains(e.log.String(), "newer than this server") {
		t.Errorf("operator log does not say what happened: %s", e.log)
	}
}

// --- lane A review point 4: headers and strict Origin on every new route ---

func TestEveryNewRouteKeepsSameOriginRules(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	for _, rt := range workspaceMatrix {
		if rt.auth == authSession {
			continue // session writes: the CSRF and Origin checks of signedIn (TestEnrollmentNeedsAPersonToConfirm, C1)
		}
		method, pattern, _ := strings.Cut(rt.pattern, " ")
		path := strings.NewReplacer("{ws}", ts.id, "{email}", "x@example.org", "{slot}", ts.slot, "{device}", ts.owner.ID(), "{epoch}", "0").Replace(pattern)
		w := e.signedAt(ts.owner, testOrigin, method, path, "", map[string]string{"Origin": "https://evil.example"})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s with a foreign Origin: %d, want 403", rt.pattern, w.Code)
		}
		if got := w.Header().Get("Referrer-Policy"); got != "same-origin" {
			t.Errorf("%s: Referrer-Policy %q", rt.pattern, got)
		}
	}
	// The reserved audience route stays unregistered.
	for _, p := range m.e.srv.patterns {
		if strings.Contains(p, "audiences") {
			t.Errorf("reserved route registered: %s", p)
		}
	}
	if w := e.signed(ts.owner, "GET", wsPath(ts, "/audiences/x"), ""); w.Code != http.StatusNotFound {
		t.Errorf("audiences: %d", w.Code)
	}
}
