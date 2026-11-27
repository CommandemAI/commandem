// Package teamtest is an in-process fake of the team server's device and
// board routes, for tests of the org client. It follows the agreed C2
// contract (device-signed requests bound to the server origin with a replay
// nonce, a one-time browser confirmation, root pin, signed roster, key
// packets, device-signed boards, freeze on removal) and checks what the real
// server checks without ever holding a key.
//
// It stands in for lane C2 until that lane lands; the e2e case should then
// move to the real handler. It also fails the test when any request body
// contains a registered plaintext marker, so a client that leaks a title is
// caught at the wire.
package teamtest

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

type device struct {
	ID        string
	Email     string
	SignPub   []byte
	EncPub    []byte
	Statement string
	Active    bool
}

type pending struct {
	code      string
	email     string
	statement string
	pub       teamkeys.DevicePublic
}

type board struct {
	blob    string
	slot    string
	device  string
	subject string
	seq     uint64
	epoch   uint64
	frozen  bool
}

type workspace struct {
	id      string
	members map[string]bool
	removed map[string]bool
	slots   []string
	root    []byte
	roster  *teamkeys.Roster
	rosterB string
	packets map[uint64]string
	pktVer  map[uint64]uint64
	kit     string
	boards  map[[2]string]*board
	freezes map[[2]string]string
}

// Server is the fake. Create it with New.
type Server struct {
	URL string
	T   testing.TB
	// AutoConfirm confirms an enrollment as soon as it arrives, standing in
	// for the person who opens the browser page and confirms it.
	AutoConfirm bool
	// Markers are plaintext strings no request body may contain.
	Markers []string
	// SwapDevicesFor makes the device list show another key for this email,
	// as a hostile server would.
	SwapDevicesFor string

	srv     *httptest.Server
	mu      sync.Mutex
	devices map[string]*device
	pend    map[string]*pending
	ws      map[string]*workspace
	nonces  map[string]bool
	stored  [][]byte
	n       int
	// Requests counts every request the server saw, by "METHOD path".
	Requests []string
}

// New starts a fake server and registers its cleanup.
func New(t testing.TB) *Server {
	s := &Server{T: t, devices: map[string]*device{}, pend: map[string]*pending{}, ws: map[string]*workspace{}, nonces: map[string]bool{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// Confirm confirms the pending device with code, as the browser step does.
func (s *Server) Confirm(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.confirmLocked(code)
}

func (s *Server) confirmLocked(code string) bool {
	norm := strings.ToUpper(strings.ReplaceAll(code, "-", ""))
	for c, p := range s.pend {
		if c == norm {
			s.devices[p.pub.ID] = &device{ID: p.pub.ID, Email: p.email, SignPub: p.pub.SignPub, EncPub: p.pub.EncPub, Statement: p.statement, Active: true}
			delete(s.pend, c)
			return true
		}
	}
	return false
}

// PendingCodes lists codes waiting for confirmation.
func (s *Server) PendingCodes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for c := range s.pend {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// StoredBytes returns every request body the server received, joined.
func (s *Server) StoredBytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Join(s.stored, []byte("\n"))
}

// RequestCount is how many requests arrived.
func (s *Server) RequestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Requests)
}

// BoardSeq returns the stored sequence of a board, 0 when absent.
func (s *Server) BoardSeq(wsID, slot, dev string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.ws[wsID]; w != nil {
		if b := w.boards[[2]string{slot, dev}]; b != nil {
			return b.seq
		}
	}
	return 0
}

func (s *Server) fail(w http.ResponseWriter, code int, msg string) {
	http.Error(w, msg, code)
}

func (s *Server) json(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests = append(s.Requests, r.Method+" "+r.URL.Path)
	s.stored = append(s.stored, body)
	for _, m := range s.Markers {
		if m != "" && bytes.Contains(body, []byte(m)) {
			s.T.Errorf("fake team server received plaintext marker %q in %s %s", m, r.Method, r.URL.Path)
		}
	}
	if r.Method == "POST" && r.URL.Path == "/v1/enroll" {
		s.enroll(w, body)
		return
	}
	dev, ok := s.authenticate(w, r, body)
	if !ok {
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// /v1/workspaces ...
	if len(parts) < 2 || parts[0] != "v1" || parts[1] != "workspaces" {
		s.fail(w, 404, "not found")
		return
	}
	if len(parts) == 2 {
		switch r.Method {
		case "POST":
			s.createWorkspace(w, dev)
		case "GET":
			var views []any
			for _, id := range sortedWS(s.ws) {
				if s.ws[id].members[dev.Email] {
					views = append(views, s.view(s.ws[id]))
				}
			}
			s.json(w, 200, map[string]any{"workspaces": views})
		default:
			s.fail(w, 405, "method")
		}
		return
	}
	wsr := s.ws[parts[2]]
	if wsr == nil || !wsr.members[dev.Email] {
		s.fail(w, 404, "workspace not found")
		return
	}
	rest := parts[3:]
	s.workspaceRoute(w, r, body, dev, wsr, rest)
}

func sortedWS(m map[string]*workspace) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Server) view(w *workspace) map[string]any {
	var members []string
	for m := range w.members {
		members = append(members, m)
	}
	sort.Strings(members)
	slots := []map[string]string{}
	for _, sl := range w.slots {
		slots = append(slots, map[string]string{"id": sl})
	}
	return map[string]any{"id": w.id, "members": members, "slots": slots}
}

func (s *Server) enroll(w http.ResponseWriter, body []byte) {
	var in struct{ Email, Statement string }
	if json.Unmarshal(body, &in) != nil {
		s.fail(w, 400, "expected email and statement")
		return
	}
	signed, err := teamkeys.ParseSigned([]byte(in.Statement))
	if err != nil {
		s.fail(w, 400, "bad statement")
		return
	}
	st, err := teamkeys.VerifyStatement(signed, s.URL)
	if err != nil {
		s.fail(w, 400, "device statement does not verify, or was not made for "+s.URL)
		return
	}
	s.n++
	code := fmt.Sprintf("FAKE%06d", s.n)
	s.pend[code] = &pending{code: code, email: strings.ToLower(in.Email), statement: in.Statement, pub: st.Device}
	pretty := code[:5] + "-" + code[5:]
	if s.AutoConfirm {
		s.confirmLocked(code)
	}
	s.json(w, 202, map[string]any{"schema_version": 1, "device": st.Device.ID, "fingerprint": st.Device.Fingerprint(),
		"code": pretty, "confirm_url": s.URL + "/devices/confirm?code=" + pretty})
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, body []byte) (*device, bool) {
	id := r.Header.Get(headerDevice)
	ts, _ := strconv.ParseInt(r.Header.Get(headerTime), 10, 64)
	nonce, err1 := base64.StdEncoding.DecodeString(r.Header.Get(headerNonce))
	sig, err2 := base64.StdEncoding.DecodeString(r.Header.Get(headerSignature))
	if id == "" || err1 != nil || err2 != nil || len(sig) != ed25519.SignatureSize {
		s.fail(w, 401, "sign the request with your device key")
		return nil, false
	}
	d := s.devices[id]
	if d == nil || !d.Active {
		s.fail(w, 401, "this device is not confirmed on this server, or was revoked")
		return nil, false
	}
	pub := teamkeys.DevicePublic{ID: d.ID, SignPub: d.SignPub, EncPub: d.EncPub}
	rs := teamkeys.RequestSignature{Device: id, Timestamp: ts, Nonce: nonce, Signature: sig}
	if err := teamkeys.VerifyRequest(pub, s.URL, r.Method, r.URL.RequestURI(), body, rs, time.Now(), 5*time.Minute); err != nil {
		s.fail(w, 401, "device signature does not verify for this server")
		return nil, false
	}
	key := id + "\x00" + string(nonce)
	if s.nonces[key] {
		s.fail(w, 401, "request was already used (replay)")
		return nil, false
	}
	s.nonces[key] = true
	return d, true
}

func (s *Server) createWorkspace(w http.ResponseWriter, dev *device) {
	s.n++
	id := fmt.Sprintf("%032x", s.n)
	s.ws[id] = &workspace{id: id, members: map[string]bool{dev.Email: true}, removed: map[string]bool{},
		packets: map[uint64]string{}, pktVer: map[uint64]uint64{}, boards: map[[2]string]*board{}, freezes: map[[2]string]string{}}
	s.json(w, 201, s.view(s.ws[id]))
}

func (s *Server) workspaceRoute(w http.ResponseWriter, r *http.Request, body []byte, dev *device, ws *workspace, rest []string) {
	m := r.Method
	switch {
	case len(rest) == 0 && m == "GET":
		s.json(w, 200, s.view(ws))
	case len(rest) == 2 && rest[0] == "members" && m == "PUT":
		ws.members[strings.ToLower(rest[1])] = true
		delete(ws.removed, strings.ToLower(rest[1]))
		w.WriteHeader(204)
	case len(rest) == 2 && rest[0] == "members" && m == "DELETE":
		email := strings.ToLower(rest[1])
		delete(ws.members, email)
		ws.removed[email] = true
		for _, b := range ws.boards {
			if b.subject == email {
				b.frozen = true
			}
		}
		w.WriteHeader(204)
	case len(rest) == 1 && rest[0] == "slots" && m == "POST":
		s.n++
		id := fmt.Sprintf("%032x", 1000+s.n)
		ws.slots = append(ws.slots, id)
		s.json(w, 201, map[string]string{"id": id})
	case len(rest) == 1 && rest[0] == "devices" && m == "GET":
		var out []map[string]any
		for _, id := range sortedDev(s.devices) {
			d := s.devices[id]
			if !ws.members[d.Email] {
				continue
			}
			sp, ep := d.SignPub, d.EncPub
			if s.SwapDevicesFor != "" && d.Email == s.SwapDevicesFor {
				other, _ := teamkeys.GenerateDevice()
				sp, ep = other.Public().SignPub, other.Public().EncPub
			}
			out = append(out, map[string]any{"id": d.ID, "email": d.Email, "sign_pub": sp, "enc_pub": ep,
				"fingerprint": teamkeys.DevicePublic{ID: d.ID, SignPub: sp, EncPub: ep}.Fingerprint(),
				"state":       map[bool]string{true: "active", false: "revoked"}[d.Active], "statement": d.Statement})
		}
		s.json(w, 200, map[string]any{"schema_version": 1, "devices": out})
	case len(rest) == 1 && rest[0] == "root" && m == "PUT":
		var in struct {
			RootPub []byte `json:"root_pub"`
		}
		if json.Unmarshal(body, &in) != nil || len(in.RootPub) != ed25519.PublicKeySize {
			s.fail(w, 400, "expected root_pub")
			return
		}
		if ws.root != nil && !bytes.Equal(ws.root, in.RootPub) {
			s.fail(w, 409, "this workspace already has a different root key")
			return
		}
		ws.root = in.RootPub
		w.WriteHeader(204)
	case len(rest) == 1 && rest[0] == "root" && m == "GET":
		if ws.root == nil {
			s.fail(w, 404, "not stored")
			return
		}
		s.json(w, 200, map[string]any{"schema_version": 1, "root_pub": ws.root})
	case len(rest) == 1 && rest[0] == "roster" && m == "PUT":
		s.putRoster(w, ws, body)
	case len(rest) == 1 && rest[0] == "roster" && m == "GET":
		if ws.rosterB == "" {
			s.fail(w, 404, "not stored")
			return
		}
		w.Write([]byte(ws.rosterB))
	case len(rest) == 1 && rest[0] == "keypackets" && m == "PUT":
		s.putPacket(w, ws, body)
	case len(rest) == 1 && rest[0] == "keypackets" && m == "GET":
		type item struct {
			Epoch         uint64 `json:"epoch"`
			RosterVersion uint64 `json:"roster_version"`
		}
		out := []item{}
		for e, v := range ws.pktVer {
			out = append(out, item{e, v})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Epoch < out[j].Epoch })
		s.json(w, 200, map[string]any{"schema_version": 1, "packets": out})
	case len(rest) == 2 && rest[0] == "keypackets" && m == "GET":
		e, _ := strconv.ParseUint(rest[1], 10, 64)
		b, ok := ws.packets[e]
		if !ok {
			s.fail(w, 404, "not stored")
			return
		}
		w.Write([]byte(b))
	case len(rest) == 1 && rest[0] == "recovery-kit" && m == "PUT":
		var kit teamkeys.RecoveryKit
		if json.Unmarshal(body, &kit) != nil || !bytes.Equal(kit.RootPub, ws.root) {
			s.fail(w, 400, "recovery kit is for another workspace or root key")
			return
		}
		ws.kit = string(body)
		w.WriteHeader(204)
	case len(rest) == 1 && rest[0] == "recovery-kit" && m == "GET":
		if ws.kit == "" {
			s.fail(w, 404, "not stored")
			return
		}
		w.Write([]byte(ws.kit))
	case len(rest) == 1 && rest[0] == "boards" && m == "GET":
		type bv struct {
			Slot           string `json:"slot"`
			Device         string `json:"device"`
			Subject        string `json:"subject"`
			Seq            uint64 `json:"seq"`
			Epoch          uint64 `json:"epoch"`
			PublishedAt    string `json:"published_at"`
			FrozenAt       string `json:"frozen_at,omitempty"`
			FreezeVerified bool   `json:"freeze_verified,omitempty"`
		}
		out := []bv{}
		for k, b := range ws.boards {
			v := bv{b.slot, b.device, b.subject, b.seq, b.epoch, time.Now().UTC().Format(time.RFC3339), "", false}
			if b.frozen {
				v.FrozenAt = time.Now().UTC().Format(time.RFC3339)
				v.FreezeVerified = ws.freezes[k] != ""
			}
			out = append(out, v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Slot+out[i].Device < out[j].Slot+out[j].Device })
		s.json(w, 200, map[string]any{"schema_version": 1, "boards": out})
	case len(rest) == 3 && rest[0] == "boards":
		s.boardRoute(w, m, body, dev, ws, [2]string{rest[1], rest[2]})
	case len(rest) == 3 && rest[0] == "freezes" && m == "GET":
		if f, ok := ws.freezes[[2]string{rest[1], rest[2]}]; ok {
			w.Write([]byte(f))
			return
		}
		s.fail(w, 404, "not stored")
	case len(rest) == 3 && rest[0] == "freezes" && m == "PUT":
		key := [2]string{rest[1], rest[2]}
		b := ws.boards[key]
		signed, err := teamkeys.ParseSigned(body)
		if b == nil || !b.frozen || err != nil {
			s.fail(w, 409, "not frozen")
			return
		}
		fr, err := teamkeys.VerifyFreeze(signed, ws.root, ws.id)
		stored, _ := teamkeys.ParseSigned([]byte(b.blob))
		if err != nil || teamkeys.CheckFrozen(fr, stored) != nil {
			s.fail(w, 409, "freeze record does not match the stored board")
			return
		}
		ws.freezes[key] = string(body)
		w.WriteHeader(204)
	case len(rest) == 4 && rest[0] == "freezes" && rest[3] == "pending" && m == "GET":
		key := [2]string{rest[1], rest[2]}
		b := ws.boards[key]
		holder := false
		if ws.roster != nil {
			for _, id := range ws.roster.RootHolders {
				holder = holder || id == dev.ID
			}
		}
		if !holder {
			s.fail(w, 403, "only a root holder may fetch a board pending freeze")
			return
		}
		if b == nil || !b.frozen {
			s.fail(w, 404, "no frozen board")
			return
		}
		if f, ok := ws.freezes[key]; ok {
			s.json(w, 200, map[string]any{"schema_version": 1, "state": "frozen", "freeze_record": f})
			return
		}
		signed, _ := teamkeys.ParseSigned([]byte(b.blob))
		s.json(w, 200, map[string]any{"schema_version": 1, "state": "pending", "board": b.blob, "digest": hex.EncodeToString(teamkeys.BoardDigest(signed))})
	default:
		s.fail(w, 404, "not found")
	}
}

func sortedDev(m map[string]*device) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Server) putRoster(w http.ResponseWriter, ws *workspace, body []byte) {
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || ws.root == nil {
		s.fail(w, 400, "bad roster or no root pinned")
		return
	}
	if ws.rosterB == string(body) {
		w.WriteHeader(204)
		return
	}
	ro, err := teamkeys.VerifyRoster(signed, ws.root, ws.roster)
	if err != nil {
		s.fail(w, 409, "roster does not verify or does not advance")
		return
	}
	ws.roster, ws.rosterB = ro, string(body)
	w.WriteHeader(204)
}

func (s *Server) putPacket(w http.ResponseWriter, ws *workspace, body []byte) {
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || ws.root == nil || ws.roster == nil {
		s.fail(w, 409, "bad key packet, no root or no roster")
		return
	}
	p, err := teamkeys.VerifyKeyPacket(signed, ws.root, ws.id)
	if err != nil {
		s.fail(w, 403, "key packet does not verify")
		return
	}
	if p.Epoch != ws.roster.Epoch || p.RosterVersion != ws.roster.Version {
		s.fail(w, 409, "key packet does not belong to the current roster")
		return
	}
	ws.packets[p.Epoch], ws.pktVer[p.Epoch] = string(body), p.RosterVersion
	w.WriteHeader(204)
}

func (s *Server) boardRoute(w http.ResponseWriter, m string, body []byte, dev *device, ws *workspace, key [2]string) {
	switch m {
	case "GET":
		b := ws.boards[key]
		if b == nil {
			s.fail(w, 404, "not stored")
			return
		}
		if b.frozen && ws.freezes[key] == "" {
			s.fail(w, 409, "frozen and waiting for the owner's freeze record")
			return
		}
		w.Write([]byte(b.blob))
	case "PUT":
		if key[1] != dev.ID {
			s.fail(w, 403, "a device publishes only its own board")
			return
		}
		known := false
		for _, sl := range ws.slots {
			known = known || sl == key[0]
		}
		signed, err := teamkeys.ParseSigned(body)
		if !known || err != nil || ws.roster == nil {
			s.fail(w, 404, "not stored")
			return
		}
		h, err := teamkeys.ReadBoardHeader(signed)
		if err != nil || h.Workspace != ws.id || h.Slot != key[0] || h.Device != dev.ID || h.Subject != dev.Email {
			s.fail(w, 400, "board envelope must name this workspace, slot, device and its member")
			return
		}
		rd, member, ok := ws.roster.Device(dev.ID)
		if !ok || member.Subject != dev.Email || rd.State != teamkeys.DeviceActive {
			s.fail(w, 403, "this device is not admitted in the workspace roster")
			return
		}
		if _, err := (teamkeys.BoardReader{}).Open(signed, ws.roster); err != nil {
			s.fail(w, 403, "board is not signed by its author device")
			return
		}
		if h.Epoch != ws.roster.Epoch {
			s.fail(w, 409, "board epoch is not the roster's; republish under the current workspace key")
			return
		}
		old := ws.boards[key]
		if old != nil && old.frozen {
			s.fail(w, 409, "this board is frozen")
			return
		}
		if old != nil && h.Seq <= old.seq {
			s.fail(w, 409, "board sequence must be above the stored one")
			return
		}
		ws.boards[key] = &board{blob: string(body), slot: key[0], device: key[1], subject: h.Subject, seq: h.Seq, epoch: h.Epoch}
		w.WriteHeader(204)
	case "DELETE":
		b := ws.boards[key]
		if key[1] != dev.ID || b == nil || b.frozen {
			s.fail(w, 409, "cannot delete")
			return
		}
		delete(ws.boards, key)
		w.WriteHeader(204)
	default:
		s.fail(w, 405, "method")
	}
}

// Header names, kept in step with the client and the C2 contract.
const (
	headerDevice    = "Commandem-Device"
	headerTime      = "Commandem-Time"
	headerNonce     = "Commandem-Nonce"
	headerSignature = "Commandem-Signature"
)

// Close stops the server, standing in for a network outage.
func (s *Server) Close() { s.srv.Close() }
