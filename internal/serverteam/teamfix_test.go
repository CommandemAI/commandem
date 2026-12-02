package serverteam

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Test fixture for the team objects: real teamkeys devices, a root key, a
// roster, a key packet, a slot and boards, all put through the HTTP routes.

const leaverEmail = "leaver@example.org"

// seededDevice is a device whose signing seed the test knows, so it can
// sign envelopes the way another implementation would (contract vectors).
type seededDevice struct {
	*teamkeys.DeviceKeys
	signSeed []byte
}

func newSeededDevice(t *testing.T) seededDevice {
	t.Helper()
	seed, enc := make([]byte, 32), make([]byte, 32)
	rand.Read(seed)
	rand.Read(enc)
	d, err := teamkeys.DeviceFromSeeds(seed, enc)
	if err != nil {
		t.Fatal(err)
	}
	return seededDevice{d, seed}
}

// frame is teamkeys' length-prefixed encoding, rebuilt here from the
// contract so a test can sign as an independent client would.
func frame(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = binary.BigEndian.AppendUint32(out, uint32(len(p)))
		out = append(out, p...)
	}
	return out
}

// signBoardBody signs an envelope body with the device key under the board
// context, as teamkeys does.
func (d seededDevice) signBoardBody(body []byte) *teamkeys.Signed {
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(d.signSeed), frame([]byte("commandem-board-sig-v1"), body))
	return &teamkeys.Signed{SchemaVersion: 1, Body: body, Signature: sig}
}

// signed sends a device-signed request.
func (e *env) signed(d *teamkeys.DeviceKeys, method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.signedAt(d, testOrigin, method, path, body, nil)
}

func (e *env) signedAt(d *teamkeys.DeviceKeys, audience, method, path, body string, extra map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	sig, err := d.SignRequest(audience, method, path, []byte(body), e.clock.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	h := SignedBodyHeaders(sig, []byte(body))
	for k, v := range extra {
		h[k] = v
	}
	return e.do(call{method: method, path: path, body: body, header: h})
}

func wire(t *testing.T, s *teamkeys.Signed) string {
	t.Helper()
	raw, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// statement returns a device's enrollment statement for this server.
func statement(t *testing.T, e *env, d *teamkeys.DeviceKeys) string {
	t.Helper()
	s, err := d.SignStatement(testOrigin, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return wire(t, s)
}

// enrollDevice runs the two enrollment steps: the Mac posts its statement,
// the signed-in person confirms the fingerprint in the browser.
func (e *env) enrollDevice(owner *user) *teamkeys.DeviceKeys {
	e.t.Helper()
	d := newSeededDevice(e.t)
	e.enrollExisting(d.DeviceKeys, owner)
	return d.DeviceKeys
}

func (e *env) enrollExisting(d *teamkeys.DeviceKeys, owner *user) {
	e.t.Helper()
	code := e.startEnroll(d, owner.email)
	if w := e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, code), as: owner}); w.Code != http.StatusCreated {
		e.t.Fatalf("confirm device for %s: %d %s", owner.email, w.Code, w.Body)
	}
}

// startEnroll is the Mac's half: post the statement naming who confirms,
// and get back the confirmation code.
func (e *env) startEnroll(d *teamkeys.DeviceKeys, email string) string {
	e.t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "statement": statement(e.t, e, d)})
	// Each Mac comes from its own address, so a test that starts many
	// enrollments for one email does not meet the per-address bound.
	e.enrolls++
	w := e.do(call{method: "POST", path: "/v1/enroll", body: string(body), remote: fmt.Sprintf("198.51.%d.%d:4000", e.enrolls/250, e.enrolls%250+1)})
	var got struct {
		Code, ConfirmURL, Fingerprint string
	}
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Code == "" {
		e.t.Fatalf("enroll: %d %s", w.Code, w.Body)
	}
	return got.Code
}

// addDeviceDirect confirms a device for email without the HTTP steps, for
// a person with no role (who cannot confirm one): it stands for a device
// confirmed while they held a role.
func (e *env) addDeviceDirect(email string) *teamkeys.DeviceKeys {
	e.t.Helper()
	d := newSeededDevice(e.t).DeviceKeys
	p := d.Public()
	if err := e.srv.objects.addDevice(deviceRecord{Schema: 1, ID: p.ID, Email: email, SignPub: p.SignPub, EncPub: p.EncPub,
		State: deviceActive, ConfirmedAt: stamp(e.clock.Now()), Statement: statement(e.t, e, d)}); err != nil {
		e.t.Fatal(err)
	}
	return d
}

// teamSpace is one workspace with its keys, as the owner's Mac holds them.
type teamSpace struct {
	id     string
	root   *teamkeys.RootKey
	wk     teamkeys.SecretKey
	roster *teamkeys.Roster
	slot   string
	owner  *teamkeys.DeviceKeys
	seq    map[string]uint64
	kit    string
	code   string           // the recovery code shown once at org create
	frozen *teamkeys.Signed // the leaver's frozen board
	freeze string           // its freeze record
}

func (m *matrixWorld) expect(w *httptest.ResponseRecorder, code int, what string) {
	m.e.t.Helper()
	if w.Code != code {
		m.e.t.Fatalf("%s: %d %s, want %d", what, w.Code, w.Body, code)
	}
}

// deviceOf returns email's device, confirming one the first time.
func (m *matrixWorld) deviceOf(u *user) *teamkeys.DeviceKeys {
	m.e.t.Helper()
	if m.devs == nil {
		m.devs = map[string]*teamkeys.DeviceKeys{}
	}
	if d := m.devs[u.email]; d != nil {
		return d
	}
	if m.e.srv.grants.role(u.email).atLeast(RoleViewer) {
		m.devs[u.email] = m.e.enrollDevice(u)
	} else {
		m.devs[u.email] = m.e.addDeviceDirect(u.email)
	}
	return m.devs[u.email]
}

// setupTeam fills workspace ws: pinned root, a roster of the given members'
// devices, a key packet, a slot, the owner's board, a recovery kit, and the
// frozen board of a member who was removed, with its freeze record.
func (m *matrixWorld) setupTeam(ws string, members []*user) *teamSpace {
	e, t := m.e, m.e.t
	t.Helper()
	ts := &teamSpace{id: ws, seq: map[string]uint64{}}
	var err error
	if ts.root, err = teamkeys.GenerateRoot(); err != nil {
		t.Fatal(err)
	}
	if ts.wk, err = teamkeys.NewSecretKey(); err != nil {
		t.Fatal(err)
	}
	ts.owner = m.deviceOf(m.root)
	if m.leaver == nil {
		m.leaver = e.member(m.root, leaverEmail, RoleCollaborator)
	}
	m.expect(e.signed(ts.owner, "PUT", "/v1/workspaces/"+ws+"/members/"+leaverEmail, ""), http.StatusNoContent, "add leaver")
	all := append([]*user{m.root, m.leaver}, members...)

	pin, _ := json.Marshal(map[string]any{"root_pub": ts.root.Public()})
	m.expect(e.signed(ts.owner, "PUT", "/v1/workspaces/"+ws+"/root", string(pin)), http.StatusNoContent, "pin root")
	ts.roster = &teamkeys.Roster{Workspace: ws, Version: 1, Epoch: 0, RootHolders: []string{ts.owner.ID()}}
	for _, u := range all {
		ts.roster.Members = append(ts.roster.Members, teamkeys.RosterMember{Subject: u.email, Role: "member",
			Devices: []teamkeys.RosterDevice{{DevicePublic: m.deviceOf(u).Public(), State: teamkeys.DeviceActive}}})
	}
	m.putRoster(ts)
	m.putPacket(ts)
	w := e.signed(ts.owner, "POST", "/v1/workspaces/"+ws+"/slots", `{}`)
	var slot workspaceSlot
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &slot) != nil {
		t.Fatalf("slot: %d %s", w.Code, w.Body)
	}
	ts.slot = slot.ID
	m.expect(m.publish(ts, m.root.email, "owner board"), http.StatusNoContent, "owner board")
	code, err := teamkeys.NewRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	ts.code = code
	kit, err := ts.root.SealRecoveryKit(ws, code)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(kit)
	ts.kit = string(raw)
	m.expect(e.signed(ts.owner, "PUT", "/v1/workspaces/"+ws+"/recovery-kit", ts.kit), http.StatusNoContent, "recovery kit")

	// The leaver publishes, is removed (the board freezes), and the owner's
	// Mac stores the freeze record.
	m.expect(m.publish(ts, leaverEmail, "leaver board"), http.StatusNoContent, "leaver board")
	ts.frozen = m.lastBoard
	m.expect(e.signed(ts.owner, "DELETE", "/v1/workspaces/"+ws+"/members/"+leaverEmail, ""), http.StatusNoContent, "remove leaver")
	// The owner's Mac fetches the exact stored bytes before signing.
	stored := m.fetchPending(ts, "pending")
	rec, err := ts.root.SignFreeze(stored, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts.freeze = wire(t, rec)
	m.expect(e.signed(ts.owner, "PUT", m.freezePath(ts), ts.freeze), http.StatusNoContent, "freeze record")
	return ts
}

// fetchPending reads the leaver's board through the pending-freeze route
// as the owner and checks its state and digest.
func (m *matrixWorld) fetchPending(ts *teamSpace, wantState string) *teamkeys.Signed {
	m.e.t.Helper()
	w := m.e.signed(ts.owner, "GET", m.freezePath(ts)+"/pending", "")
	var got struct {
		State, Board, Digest string
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.State != wantState {
		m.e.t.Fatalf("pending freeze fetch: %d %s, want state %s", w.Code, w.Body, wantState)
	}
	if wantState != "pending" {
		return nil
	}
	s, err := teamkeys.ParseSigned([]byte(got.Board))
	if err != nil || hex.EncodeToString(teamkeys.BoardDigest(s)) != got.Digest {
		m.e.t.Fatalf("pending board digest does not match teamkeys.BoardDigest: %v", err)
	}
	return s
}

func (m *matrixWorld) freezePath(ts *teamSpace) string {
	return "/v1/workspaces/" + ts.id + "/freezes/" + ts.slot + "/" + m.devs[leaverEmail].ID()
}

func (m *matrixWorld) signedRoster(ts *teamSpace) string {
	m.e.t.Helper()
	s, err := ts.root.SignRoster(ts.roster)
	if err != nil {
		m.e.t.Fatal(err)
	}
	return wire(m.e.t, s)
}

func (m *matrixWorld) putRoster(ts *teamSpace) {
	m.e.t.Helper()
	m.expect(m.e.signed(ts.owner, "PUT", "/v1/workspaces/"+ts.id+"/roster", m.signedRoster(ts)), http.StatusNoContent, "roster")
}

// bumpRoster puts the next roster version; the key packet for it follows.
func (m *matrixWorld) bumpRoster(ts *teamSpace) {
	ts.roster.Version++
	m.putRoster(ts)
}

func (m *matrixWorld) packetFor(ts *teamSpace, prev *teamkeys.SecretKey) string {
	m.e.t.Helper()
	s, err := ts.root.BuildKeyPacket(ts.roster, ts.wk, prev)
	if err != nil {
		m.e.t.Fatal(err)
	}
	return wire(m.e.t, s)
}

func (m *matrixWorld) putPacket(ts *teamSpace) {
	m.e.t.Helper()
	m.expect(m.e.signed(ts.owner, "PUT", "/v1/workspaces/"+ts.id+"/keypackets", m.packetFor(ts, nil)), http.StatusNoContent, "key packet")
}

// boardBody seals the next board of email's device in ts.
func (m *matrixWorld) boardBody(ts *teamSpace, email, doc string) (string, *teamkeys.DeviceKeys) {
	m.e.t.Helper()
	d := m.devs[email]
	ts.seq[email]++
	h := teamkeys.BoardHeader{Workspace: ts.id, Slot: ts.slot, Subject: email, Device: d.ID(), Seq: ts.seq[email], Epoch: ts.roster.Epoch}
	s, err := d.SealBoard(h, ts.wk, []byte(doc))
	if err != nil {
		m.e.t.Fatal(err)
	}
	m.lastBoard = s
	return wire(m.e.t, s), d
}

func (m *matrixWorld) boardPath(ts *teamSpace, d *teamkeys.DeviceKeys) string {
	return "/v1/workspaces/" + ts.id + "/boards/" + ts.slot + "/" + d.ID()
}

func (m *matrixWorld) publish(ts *teamSpace, email, doc string) *httptest.ResponseRecorder {
	body, d := m.boardBody(ts, email, doc)
	return m.e.signed(d, "PUT", m.boardPath(ts, d), body)
}

// latestPacket reads and verifies the stored key packet of the roster epoch.
func (m *matrixWorld) latestPacket(ts *teamSpace) *teamkeys.KeyPacket {
	m.e.t.Helper()
	w := m.e.signed(ts.owner, "GET", fmt.Sprintf("/v1/workspaces/%s/keypackets/%d", ts.id, ts.roster.Epoch), "")
	s, err := teamkeys.ParseSigned(w.Body.Bytes())
	if err != nil {
		m.e.t.Fatalf("key packet: %d %s", w.Code, w.Body)
	}
	p, err := teamkeys.VerifyKeyPacket(s, ts.root.Public(), ts.id)
	if err != nil {
		m.e.t.Fatal(err)
	}
	return p
}

// newcomer admits a fresh device to the roster without a key packet for
// it, as when the owner's Mac is asleep, and returns it.
func (m *matrixWorld) newcomer(ts *teamSpace) *teamkeys.DeviceKeys {
	m.e.t.Helper()
	m.newcomers++
	d := newSeededDevice(m.e.t).DeviceKeys
	ts.roster.Members = append(ts.roster.Members, teamkeys.RosterMember{Subject: fmt.Sprintf("newcomer%d@example.org", m.newcomers), Role: "member",
		Devices: []teamkeys.RosterDevice{{DevicePublic: d.Public(), State: teamkeys.DeviceActive}}})
	m.bumpRoster(ts)
	return d
}

// rewrapBody is actor's re-wrap of the workspace key to target, or an empty
// object when actor cannot make one (not in that roster).
func (m *matrixWorld) rewrapBody(ts *teamSpace, actor *teamkeys.DeviceKeys, target *teamkeys.DeviceKeys) string {
	m.e.t.Helper()
	s, err := actor.RewrapFor(ts.roster, m.latestPacket(ts), ts.wk, target.Public(), m.e.clock.Now())
	if err != nil {
		return "{}"
	}
	return wire(m.e.t, s)
}

func (m *matrixWorld) rewrapPath(ts *teamSpace, target *teamkeys.DeviceKeys) string {
	return "/v1/workspaces/" + ts.id + "/rewraps/" + target.ID()
}

// startEnrollVia is startEnroll for a device behind a tunnel.
func (e *env) startEnrollVia(email, client string) string {
	e.t.Helper()
	d := newSeededDevice(e.t).DeviceKeys
	body, _ := json.Marshal(map[string]string{"email": email, "statement": statement(e.t, e, d)})
	w := e.do(call{method: "POST", path: "/v1/enroll", body: string(body), remote: "127.0.0.1:5000",
		header: map[string]string{"CF-Connecting-IP": client}})
	var got struct{ Code string }
	if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		e.t.Fatalf("enroll via tunnel: %d %s", w.Code, w.Body)
	}
	return got.Code
}
