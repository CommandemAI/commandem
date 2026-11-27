package teamkeys

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

// world is a workspace with an owner (root plus device A), members B and C,
// and a keyring per device. It lets tests run the lifecycle end to end.
type world struct {
	t       *testing.T
	ws      string
	root    *RootKey
	devs    map[string]*DeviceKeys // by name: "a", "b", ...
	subject map[string]string      // name -> subject
	roster  *Roster
	signed  *Signed // signed roster
	keys    map[uint64]SecretKey
	packets map[uint64]*KeyPacket
	blobs   map[uint64]*Signed // signed packet per epoch (latest)
}

func mustDevice(t *testing.T) *DeviceKeys {
	t.Helper()
	d, err := GenerateDevice()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func newWorld(t *testing.T, names ...string) *world {
	t.Helper()
	return newWorldIn(t, "ws-test", names...)
}

func newWorldIn(t *testing.T, ws string, names ...string) *world {
	t.Helper()
	root, err := GenerateRoot()
	if err != nil {
		t.Fatal(err)
	}
	w := &world{
		t: t, ws: ws, root: root,
		devs: map[string]*DeviceKeys{}, subject: map[string]string{},
		keys: map[uint64]SecretKey{}, packets: map[uint64]*KeyPacket{}, blobs: map[uint64]*Signed{},
	}
	w.roster = &Roster{Workspace: w.ws, Version: 1, Epoch: 0}
	for _, n := range names {
		w.addMember(n)
	}
	w.publishKey(nil)
	return w
}

func (w *world) addMember(name string) {
	d := mustDevice(w.t)
	w.devs[name] = d
	w.subject[name] = "sub-" + name
	w.roster.Members = append(w.roster.Members, RosterMember{
		Subject: "sub-" + name, Role: "collaborator",
		Devices: []RosterDevice{{DevicePublic: d.Public(), State: DeviceActive}},
	})
}

// admit adds a member at the current epoch: new roster version, new packet.
func (w *world) admit(name string) {
	w.t.Helper()
	w.addMember(name)
	w.roster.Version++
	w.signRoster()
	prev := w.prevKey()
	w.packet(w.keys[w.roster.Epoch], prev)
}

func (w *world) prevKey() *SecretKey {
	if w.roster.Epoch == 0 {
		return nil
	}
	k := w.keys[w.roster.Epoch-1]
	return &k
}

func (w *world) signRoster() {
	w.t.Helper()
	s, err := w.root.SignRoster(w.roster)
	if err != nil {
		w.t.Fatal(err)
	}
	w.signed = s
}

// publishKey makes a new key for the roster's epoch and its packet.
func (w *world) publishKey(prev *SecretKey) {
	w.t.Helper()
	wk, err := NewSecretKey()
	if err != nil {
		w.t.Fatal(err)
	}
	w.keys[w.roster.Epoch] = wk
	w.signRoster()
	w.packet(wk, prev)
}

func (w *world) packet(wk SecretKey, prev *SecretKey) {
	w.t.Helper()
	s, err := w.root.BuildKeyPacket(w.roster, wk, prev)
	if err != nil {
		w.t.Fatal(err)
	}
	p, err := VerifyKeyPacket(s, w.root.Public(), w.ws)
	if err != nil {
		w.t.Fatal(err)
	}
	w.packets[w.roster.Epoch] = p
	w.blobs[w.roster.Epoch] = s
}

// remove marks name's devices removed and rotates the key in the same
// roster version, as the owner's Mac does (brief 4.4).
func (w *world) remove(name string) {
	w.t.Helper()
	epoch := w.roster.Epoch
	for i := range w.roster.Members {
		if w.roster.Members[i].Subject != w.subject[name] {
			continue
		}
		for j := range w.roster.Members[i].Devices {
			e := epoch
			w.roster.Members[i].Devices[j].State = DeviceRemoved
			w.roster.Members[i].Devices[j].RemovedAt = t0.Format(time.RFC3339)
			w.roster.Members[i].Devices[j].RemovedInEpoch = &e
		}
	}
	w.roster.Version++
	w.roster.Epoch++
	prev := w.keys[epoch]
	w.publishKey(&prev)
}

// keyringOf returns the keyring a device would hold: every epoch whose
// packet wraps to it.
func (w *world) keyringOf(name string) *Keyring {
	w.t.Helper()
	kr := NewKeyring(w.ws)
	for e, p := range w.packets {
		k, err := w.devs[name].OpenPacket(p)
		if err != nil {
			continue
		}
		if err := kr.Add(e, k); err != nil {
			w.t.Fatal(err)
		}
	}
	return kr
}

func (w *world) header(name, slot string, seq uint64) BoardHeader {
	return BoardHeader{Workspace: w.ws, Slot: slot, Subject: w.subject[name], Device: w.devs[name].ID(), Seq: seq, Epoch: w.roster.Epoch}
}

func (w *world) board(name, slot string, seq uint64, doc string) *Signed {
	w.t.Helper()
	s, err := w.devs[name].SealBoard(w.header(name, slot, seq), w.keys[w.roster.Epoch], []byte(doc))
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// cloneSigned deep-copies a signed object.
func cloneSigned(s *Signed) *Signed {
	return &Signed{SchemaVersion: s.SchemaVersion, Body: bytes.Clone(s.Body), Signature: bytes.Clone(s.Signature)}
}

// editBody decodes a signed body into a generic map, applies edit, and
// returns the new body bytes (unsigned).
func editBody(t *testing.T, body []byte, edit func(map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func lookupOnly(wk SecretKey) KeyLookup {
	return func(ref string, _ uint64) (SecretKey, bool) { return wk, ref == KeyRefWorkspace }
}
