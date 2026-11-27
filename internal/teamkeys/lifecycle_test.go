package teamkeys

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestAdmittedDeviceUnwrapsCurrentKey(t *testing.T) {
	w := newWorld(t, "a", "b")
	for _, n := range []string{"a", "b"} {
		got, err := w.devs[n].OpenPacket(w.packets[0])
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if !got.Equal(w.keys[0]) {
			t.Fatalf("%s unwrapped a different key", n)
		}
	}
}

func TestWrongRecipientRefused(t *testing.T) {
	w := newWorld(t, "a", "b")
	outsider := mustDevice(t)
	if _, err := outsider.OpenPacket(w.packets[0]); !errors.Is(err, ErrNoWrap) {
		t.Fatalf("outsider: want ErrNoWrap, got %v", err)
	}
	// B's wrap relabeled with the outsider's id still does not open: the
	// HPKE info binds the device id and the key is sealed to B.
	p := *w.packets[0]
	p.Wraps = append([]Wrap(nil), p.Wraps...)
	for i := range p.Wraps {
		p.Wraps[i].Device = outsider.ID()
	}
	p.Wraps = p.Wraps[:1]
	if _, err := outsider.OpenPacket(&p); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("relabeled wrap: want ErrDecrypt, got %v", err)
	}
	// A wrap for B moved to A's id fails for A too.
	p2 := *w.packets[0]
	bWrap := p2.Wraps[1]
	bWrap.Device = w.devs["a"].ID()
	p2.Wraps = []Wrap{bWrap}
	if _, err := w.devs["a"].OpenPacket(&p2); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("moved wrap: want ErrDecrypt, got %v", err)
	}
	// A wrap made for another epoch or workspace does not open here.
	p3 := *w.packets[0]
	p3.Epoch = 7
	if _, err := w.devs["a"].OpenPacket(&p3); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrap at another epoch: want ErrDecrypt, got %v", err)
	}
}

// A device removed at epoch n, given every server blob from epoch n+1 on,
// opens nothing (brief lane A). It keeps every key it held before.
func TestRemovedDeviceOpensNothingAfterRotation(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	cKeys := w.keyringOf("c") // epoch 0 only
	w.remove("c")             // epoch 1
	b1 := w.board("a", "slot-1", 1, "SECRET-EPOCH-1")
	w.remove("b") // epoch 2
	b2 := w.board("a", "slot-1", 2, "SECRET-EPOCH-2")

	c := w.devs["c"]
	for e := uint64(1); e <= 2; e++ {
		if _, err := c.OpenPacket(w.packets[e]); err == nil {
			t.Fatalf("removed device unwrapped epoch %d", e)
		}
		for _, wr := range w.packets[e].Wraps {
			wr.Device = c.ID()
			if _, err := c.UnwrapSecret(WrapContextWorkspace, wr, wkScope(w.ws, e)...); err == nil {
				t.Fatalf("removed device opened a relabeled wrap at epoch %d", e)
			}
		}
		if _, err := cKeys.Resolve(e, w.packets); err == nil {
			t.Fatalf("removed device's keyring reached epoch %d", e)
		}
	}
	// The newest-key-it-holds, tried as every epoch's key, opens no board.
	held, _ := cKeys.Get(0)
	anyKey := func(string, uint64) (SecretKey, bool) { return held, true }
	for _, b := range []*Signed{b1, b2} {
		ob, err := BoardReader{Keys: WorkspaceKeys(cKeys, w.packets)}.Open(b, w.roster)
		if err != nil {
			t.Fatalf("verification should still pass for a reader without the key: %v", err)
		}
		if len(ob.Sections) != 0 || len(ob.Skipped) != 1 || ob.Skipped[0].Reason != SkipNoKey {
			t.Fatalf("removed device read a section: %+v", ob)
		}
		if _, err := (BoardReader{Keys: anyKey}).Open(b, w.roster); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("old key opened a new board: %v", err)
		}
		if bytes.Contains(b.Body, []byte("SECRET-EPOCH")) {
			t.Fatal("plaintext visible in the board blob")
		}
	}
	// Remaining members read the new boards.
	for _, n := range []string{"a"} {
		ob, err := BoardReader{Keys: WorkspaceKeys(w.keyringOf(n), w.packets)}.Open(b2, w.roster)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := ob.Section(SectionMain); string(got) != "SECRET-EPOCH-2" {
			t.Fatalf("%s: got %q", n, got)
		}
	}
}

// A device admitted at epoch n+2 opens a frozen board from epoch n through
// the back links (brief lane A).
func TestLateDeviceReadsFrozenBoardThroughBackLinks(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	frozen := w.board("c", "slot-c", 5, "C-LAST-BOARD") // epoch 0
	w.remove("c")                                       // epoch 1
	freeze, err := w.root.SignFreeze(frozen, t0)
	if err != nil {
		t.Fatal(err)
	}
	w.remove("b") // epoch 2
	w.admit("d")  // admitted at epoch 2

	dKeys := w.keyringOf("d")
	if got := dKeys.Epochs(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("late device holds epochs %v, want [2]", got)
	}
	rec, err := VerifyFreeze(freeze, w.root.Public(), w.ws)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckFrozen(rec, frozen); err != nil {
		t.Fatal(err)
	}
	ob, err := BoardReader{Keys: WorkspaceKeys(dKeys, w.packets)}.Open(frozen, w.roster)
	if err != nil {
		t.Fatal(err)
	}
	if ob.DeviceState != DeviceRemoved {
		t.Fatalf("device state %q, want removed", ob.DeviceState)
	}
	if got, ok := ob.Section(SectionMain); !ok || string(got) != "C-LAST-BOARD" {
		t.Fatalf("frozen board: got %q %v skipped %+v", got, ok, ob.Skipped)
	}
	// Without the epoch 1 packet the walk cannot reach epoch 0.
	partial := map[uint64]*KeyPacket{2: w.packets[2]}
	if _, err := dKeys.Resolve(0, partial); err == nil {
		t.Fatal("walk skipped a missing back link")
	}
}

func TestBackLinkRequiredAfterFirstEpoch(t *testing.T) {
	w := newWorld(t, "a")
	w.roster.Epoch = 1
	w.roster.Version++
	wk, _ := NewSecretKey()
	if _, err := w.root.BuildKeyPacket(w.roster, wk, nil); err == nil {
		t.Fatal("epoch 1 packet built without a back link")
	}
	// A root-signed packet for epoch 1 with the back link stripped is refused.
	prev := w.keys[0]
	s, err := w.root.BuildKeyPacket(w.roster, wk, &prev)
	if err != nil {
		t.Fatal(err)
	}
	body := editBody(t, s.Body, func(m map[string]any) { delete(m, "back_link") })
	stripped := &Signed{SchemaVersion: 1, Body: body, Signature: w.root.signCtx(ctxKeyPacket, body)}
	if _, err := VerifyKeyPacket(stripped, w.root.Public(), w.ws); err == nil {
		t.Fatal("packet without back link accepted")
	}
}

func TestBackLinkChecksCommitments(t *testing.T) {
	w := newWorld(t, "a")
	w.remove("a") // epoch 1, a removed; still fine for testing the link itself
	other, _ := NewSecretKey()
	if _, err := OpenBackLink(w.packets[1], other); !errors.Is(err, ErrCommitMismatch) {
		t.Fatalf("wrong current key: %v", err)
	}
	got, err := OpenBackLink(w.packets[1], w.keys[1])
	if err != nil || !got.Equal(w.keys[0]) {
		t.Fatalf("back link: %v", err)
	}
}

func TestRewrapOnRequest(t *testing.T) {
	w := newWorld(t, "a", "b")
	// e joins the roster, but the owner's packet predates it (owner asleep).
	w.addMember("e")
	w.roster.Version++
	w.signRoster()
	p := w.packets[0]
	if _, err := w.devs["e"].OpenPacket(p); !errors.Is(err, ErrNoWrap) {
		t.Fatalf("precondition: %v", err)
	}
	rw, err := w.devs["b"].RewrapFor(w.roster, p, w.keys[0], w.devs["e"].Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.devs["e"].OpenRewrap(rw, w.roster, p)
	if err != nil || !got.Equal(w.keys[0]) {
		t.Fatalf("rewrap: %v", err)
	}
	// A member cannot hand out a false key: the commitment is the root's.
	fake, _ := NewSecretKey()
	if _, err := w.devs["b"].RewrapFor(w.roster, p, fake, w.devs["e"].Public(), t0); !errors.Is(err, ErrCommitMismatch) {
		t.Fatalf("false key rewrapped: %v", err)
	}
	wr, _ := WrapSecret(WrapContextWorkspace, w.devs["e"].Public(), fake.Bytes(), wkScope(w.ws, 0)...)
	forged, _ := signBody(w.devs["b"].sign, ctxRewrap, &Rewrap{SchemaVersion: 1, Workspace: w.ws, Epoch: 0, By: w.devs["b"].ID(), Created: t0.Unix(), Wrap: wr})
	if _, err := w.devs["e"].OpenRewrap(forged, w.roster, p); !errors.Is(err, ErrCommitMismatch) {
		t.Fatalf("forged rewrap opened: %v", err)
	}
	// A device outside the roster cannot rewrap, and its rewrap is refused.
	outsider := mustDevice(t)
	if _, err := outsider.RewrapFor(w.roster, p, w.keys[0], w.devs["e"].Public(), t0); !errors.Is(err, ErrNotInRoster) {
		t.Fatalf("outsider rewrapped: %v", err)
	}
	// A flipped signature byte is refused.
	bad := cloneSigned(rw)
	bad.Signature[3] ^= 1
	if _, err := w.devs["e"].OpenRewrap(bad, w.roster, p); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered rewrap: %v", err)
	}
}

func TestCoOwnerRootWrap(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.roster.RootHolders = []string{w.devs["a"].ID(), w.devs["b"].ID()}
	s, err := w.root.WrapRootKey(w.ws, w.devs["b"].Public())
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.devs["b"].UnwrapRootKey(s, w.root.Public(), w.ws)
	if err != nil {
		t.Fatal(err)
	}
	// The co-owner's roster verifies under the same pinned root.
	w.roster.Version++
	rs, err := got.SignRoster(w.roster)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRoster(rs, w.root.Public(), nil); err != nil {
		t.Fatalf("co-owner roster: %v", err)
	}
	if _, err := w.devs["a"].UnwrapRootKey(s, w.root.Public(), w.ws); !errors.Is(err, ErrNoWrap) {
		t.Fatalf("other device opened the co-owner wrap: %v", err)
	}
	// A root wrap is not a workspace-key wrap: same bytes, other context.
	var rw RootWrap
	if err := openBody(s, w.root.Public(), ctxRootWrapObject, &rw); err != nil {
		t.Fatal(err)
	}
	if _, err := w.devs["b"].UnwrapSecret(WrapContextWorkspace, rw.Wrap, []byte(w.ws), w.root.Public()); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("root wrap opened under the workspace context: %v", err)
	}
	other, _ := GenerateRoot()
	if _, err := w.devs["b"].UnwrapRootKey(s, other.Public(), w.ws); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("root wrap accepted under another root: %v", err)
	}
}

func TestRotationPending(t *testing.T) {
	w := newWorld(t, "a", "b")
	if p, _ := w.roster.RotationPending(); p {
		t.Fatal("pending with nobody removed")
	}
	// Removal signed without rotating: pending since removed_at.
	e := w.roster.Epoch
	at := t0.Add(-3 * time.Hour)
	w.roster.Members[1].Devices[0].State = DeviceRemoved
	w.roster.Members[1].Devices[0].RemovedAt = at.Format(time.RFC3339)
	w.roster.Members[1].Devices[0].RemovedInEpoch = &e
	w.roster.Version++
	w.signRoster()
	r, err := VerifyRoster(w.signed, w.root.Public(), nil)
	if err != nil {
		t.Fatal(err)
	}
	p, since := r.RotationPending()
	if !p || !since.Equal(at) {
		t.Fatalf("pending %v since %v", p, since)
	}
	// After rotation it is no longer pending.
	w.roster.Epoch++
	w.roster.Version++
	prev := w.keys[0]
	w.publishKey(&prev)
	if p, _ := w.roster.RotationPending(); p {
		t.Fatal("still pending after rotation")
	}
}

// VerifyRewrap is the check a server (which holds no key) makes on a
// re-wrap: signed by its wrapping device, which is active in the roster.
func TestVerifyRewrapWithoutTheKey(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.addMember("e")
	w.roster.Version++
	w.signRoster()
	p := w.packets[0]
	rw, err := w.devs["b"].RewrapFor(w.roster, p, w.keys[0], w.devs["e"].Public(), t0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyRewrap(rw, w.roster)
	if err != nil || got.By != w.devs["b"].ID() || got.Wrap.Device != w.devs["e"].ID() || got.Epoch != 0 {
		t.Fatalf("valid rewrap: %v %+v", err, got)
	}
	for i := range rw.Body {
		x := cloneSigned(rw)
		x.Body[i] ^= 1
		if _, err := VerifyRewrap(x, w.roster); err == nil {
			t.Fatalf("body byte %d flipped and accepted", i)
		}
	}
	// Claimed by b, signed by a: refused.
	forged := &Signed{SchemaVersion: 1, Body: rw.Body, Signature: w.devs["a"].signCtx(ctxRewrap, rw.Body)}
	if _, err := VerifyRewrap(forged, w.roster); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("rewrap signed by another device: %v", err)
	}
	// A wrapper that is removed, or not in the roster, is refused.
	w.remove("b")
	if _, err := VerifyRewrap(rw, w.roster); !errors.Is(err, ErrNotInRoster) {
		t.Fatalf("rewrap by a removed device: %v", err)
	}
	other := newWorldIn(t, "ws-other", "z")
	if _, err := VerifyRewrap(rw, other.roster); err == nil {
		t.Fatal("rewrap for another workspace's roster accepted")
	}
}
