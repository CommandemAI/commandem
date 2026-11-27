package teamkeys

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestBoardRoundTripAndPadding(t *testing.T) {
	w := newWorld(t, "a", "b")
	for _, size := range []int{0, 10, MinBucket - 4, MinBucket - 3, 5000} {
		doc := strings.Repeat("x", size)
		b := w.board("a", "slot-1", 1, doc)
		env := BoardEnvelope{}
		if err := decodeBody(b.Body, &env); err != nil {
			t.Fatal(err)
		}
		ct := len(env.Sections[0].Ciphertext) - 16
		want := MinBucket
		for want < size+4 {
			want *= 2
		}
		if ct != want {
			t.Fatalf("size %d: padded to %d, want %d", size, ct, want)
		}
		ob, err := BoardReader{Keys: lookupOnly(w.keys[0])}.Open(b, w.roster)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := ob.Section(SectionMain); string(got) != doc {
			t.Fatalf("size %d: round trip differs", size)
		}
		if len(ob.Skipped) != 0 || len(ob.UnknownFields) != 0 {
			t.Fatalf("unexpected skips %+v %v", ob.Skipped, ob.UnknownFields)
		}
	}
	if _, err := w.devs["a"].SealBoard(w.header("a", "s", 1), w.keys[0], make([]byte, MaxBucket)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize board: %v", err)
	}
	if _, err := w.devs["a"].SealBoard(w.header("b", "s", 1), w.keys[0], nil); err == nil {
		t.Fatal("device sealed a board naming another device")
	}
}

// One changed byte in the ciphertext, the envelope or the signature fails.
func TestBoardTamperRefused(t *testing.T) {
	w := newWorld(t, "a", "b")
	b := w.board("a", "slot-1", 1, "doc")
	reader := BoardReader{Keys: lookupOnly(w.keys[0])}

	sig := cloneSigned(b)
	sig.Signature[10] ^= 0x01
	if _, err := reader.Open(sig, w.roster); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("signature byte: %v", err)
	}
	// Flip one byte of the ciphertext inside the signed body.
	ct := cloneSigned(b)
	ct.Body = editBody(t, ct.Body, func(m map[string]any) {
		sec := m["sections"].([]any)[0].(map[string]any)
		raw, _ := base64.StdEncoding.DecodeString(sec["ciphertext"].(string))
		raw[7] ^= 0x80
		sec["ciphertext"] = base64.StdEncoding.EncodeToString(raw)
	})
	if _, err := reader.Open(ct, w.roster); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("ciphertext byte, unsigned: %v", err)
	}
	// Same flip, re-signed by the device itself: the AEAD still refuses.
	ct.Signature = w.devs["a"].signCtx(ctxBoardSig, ct.Body)
	if _, err := reader.Open(ct, w.roster); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("ciphertext byte, re-signed: %v", err)
	}
	// Every single byte of the body: no flip is accepted.
	for i := range b.Body {
		x := cloneSigned(b)
		x.Body[i] ^= 0x01
		if ob, err := reader.Open(x, w.roster); err == nil {
			t.Fatalf("body byte %d flipped and accepted: %+v", i, ob.Header)
		}
	}
}

// A ciphertext moved to another slot, subject, sequence, epoch or section
// fails, even when the publishing device re-signs the moved envelope: the
// associated data and key derivation bind every header field.
func TestBoardMoveRefused(t *testing.T) {
	w := newWorld(t, "a", "b")
	w.roster.Members = append(w.roster.Members, RosterMember{Subject: "sub-other", Role: "viewer"})
	b := w.board("a", "slot-1", 4, "doc")
	reader := BoardReader{Keys: lookupOnly(w.keys[0])}
	moves := map[string]func(m map[string]any){
		"slot":    func(m map[string]any) { m["slot"] = "slot-2" },
		"seq":     func(m map[string]any) { m["seq"] = 5 },
		"epoch":   func(m map[string]any) { m["epoch"] = 1 },
		"section": func(m map[string]any) { m["sections"].([]any)[0].(map[string]any)["id"] = "other" },
		"key_ref": func(m map[string]any) { m["sections"].([]any)[0].(map[string]any)["key_ref"] = "wk2" },
	}
	for name, mv := range moves {
		body := editBody(t, b.Body, mv)
		unsigned := &Signed{SchemaVersion: 1, Body: body, Signature: b.Signature}
		if _, err := reader.Open(unsigned, w.roster); err == nil {
			t.Fatalf("%s moved without re-signing and accepted", name)
		}
		resigned := &Signed{SchemaVersion: 1, Body: body, Signature: w.devs["a"].signCtx(ctxBoardSig, body)}
		r := reader
		r.Sections = []string{SectionMain, "other"}
		r.Keys = func(string, uint64) (SecretKey, bool) { return w.keys[0], true }
		ob, err := r.Open(resigned, w.roster)
		if err == nil && len(ob.Sections) > 0 {
			t.Fatalf("%s moved, re-signed, and decrypted", name)
		}
	}
	// Moving to another subject: the device is not that member's, refused.
	body := editBody(t, b.Body, func(m map[string]any) { m["subject"] = "sub-other" })
	resigned := &Signed{SchemaVersion: 1, Body: body, Signature: w.devs["a"].signCtx(ctxBoardSig, body)}
	if _, err := reader.Open(resigned, w.roster); !errors.Is(err, ErrNotInRoster) {
		t.Fatalf("subject move: %v", err)
	}
	// Another member's device cannot claim a's board.
	bb := w.board("b", "slot-1", 4, "doc")
	body = editBody(t, bb.Body, func(m map[string]any) {
		m["device"] = w.devs["a"].ID()
		m["subject"] = w.subject["a"]
	})
	if _, err := reader.Open(&Signed{SchemaVersion: 1, Body: body, Signature: bb.Signature}, w.roster); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("device swap: %v", err)
	}
}

func TestBoardFromOutsiderOrOtherWorkspaceRefused(t *testing.T) {
	w := newWorld(t, "a")
	outsider := mustDevice(t)
	h := w.header("a", "s", 1)
	h.Device = outsider.ID()
	b, err := outsider.SealBoard(h, w.keys[0], []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (BoardReader{Keys: lookupOnly(w.keys[0])}).Open(b, w.roster); !errors.Is(err, ErrNotInRoster) {
		t.Fatalf("outsider board: %v", err)
	}
	other := newWorldIn(t, "ws-other", "z")
	if _, err := (BoardReader{Keys: lookupOnly(w.keys[0])}).Open(w.board("a", "s", 1, "x"), other.roster); !errors.Is(err, ErrWrongWorkspace) {
		t.Fatalf("other workspace roster: %v", err)
	}
}

func TestFrozenBoardMustMatchRecord(t *testing.T) {
	w := newWorld(t, "a", "c")
	last := w.board("c", "slot-c", 9, "last")
	rs, err := w.root.SignFreeze(last, t0)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := VerifyFreeze(rs, w.root.Public(), w.ws)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckFrozen(rec, last); err != nil {
		t.Fatal(err)
	}
	// A different board from the same device, slot and sequence (the
	// removed device key can still sign) is refused.
	substitute := w.board("c", "slot-c", 9, "forged last")
	if err := CheckFrozen(rec, substitute); !errors.Is(err, ErrFrozenMismatch) {
		t.Fatalf("substitute: %v", err)
	}
	older := w.board("c", "slot-c", 8, "older")
	if err := CheckFrozen(rec, older); !errors.Is(err, ErrFrozenMismatch) {
		t.Fatalf("older: %v", err)
	}
	// Same body, different signature bytes is also another blob.
	x := cloneSigned(last)
	x.Signature[0] ^= 1
	if err := CheckFrozen(rec, x); !errors.Is(err, ErrFrozenMismatch) {
		t.Fatalf("signature changed: %v", err)
	}
	bad := cloneSigned(rs)
	bad.Body[len(bad.Body)/2] ^= 1
	if _, err := VerifyFreeze(bad, w.root.Public(), w.ws); err == nil {
		t.Fatal("tampered freeze record accepted")
	}
	devSigned := &Signed{SchemaVersion: 1, Body: rs.Body, Signature: w.devs["a"].signCtx(ctxFreeze, rs.Body)}
	if _, err := VerifyFreeze(devSigned, w.root.Public(), w.ws); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("freeze record signed by a device: %v", err)
	}
}
