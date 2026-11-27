package teamkeys

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

// The forward-compatibility reservation of brief 4.9 and 9.1. Milestone 1
// never writes a spend section or an audience key; these tests prove a
// later writer can, and that a milestone 1 reader sees less, never more.

const testAudience = KeyRefAudiencePre + "test"

// newWriterBoard is the test-only "new writer": main under the workspace
// key, spend under an audience key, and optionally an envelope field this
// version does not know.
func newWriterBoard(t *testing.T, d *DeviceKeys, h BoardHeader, wk, aud SecretKey, main, spend string, extraField bool, nonce func() ([]byte, error)) *Signed {
	t.Helper()
	s, err := d.sealSections(h, []sectionInput{
		{id: SectionMain, keyRef: KeyRefWorkspace, key: wk, plain: []byte(main)},
		{id: SectionSpend, keyRef: testAudience, key: aud, plain: []byte(spend)},
	}, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if !extraField {
		return s
	}
	body := editBody(t, s.Body, func(m map[string]any) {
		m["spend_audience_hint"] = "aud-test"
	})
	return &Signed{SchemaVersion: SchemaVersion, Body: body, Signature: d.signCtx(ctxBoardSig, body)}
}

func audienceLookup(wk, aud SecretKey) KeyLookup {
	return func(ref string, _ uint64) (SecretKey, bool) {
		switch ref {
		case KeyRefWorkspace:
			return wk, true
		case testAudience:
			return aud, true
		}
		return SecretKey{}, false
	}
}

func TestOldReaderSkipsReservedSpendSection(t *testing.T) {
	w := newWorld(t, "a", "b")
	aud, _ := NewSecretKey()
	b := newWriterBoard(t, w.devs["a"], w.header("a", "s", 1), w.keys[0], aud, "MAIN", "SPEND", true, randomNonce)

	ob, err := BoardReader{Keys: lookupOnly(w.keys[0])}.Open(b, w.roster)
	if err != nil {
		t.Fatalf("milestone 1 reader failed on a newer board: %v", err)
	}
	if got, _ := ob.Section(SectionMain); string(got) != "MAIN" {
		t.Fatalf("main: %q", got)
	}
	if _, ok := ob.Section(SectionSpend); ok {
		t.Fatal("milestone 1 reader opened spend")
	}
	if len(ob.Skipped) != 1 || ob.Skipped[0].ID != SectionSpend || ob.Skipped[0].KeyRef != testAudience {
		t.Fatalf("skipped: %+v", ob.Skipped)
	}
	if len(ob.UnknownFields) != 1 || ob.UnknownFields[0] != "spend_audience_hint" {
		t.Fatalf("unknown fields: %v", ob.UnknownFields)
	}
	// Even a milestone 1 reader handed the audience key does not interpret
	// a section id it does not know.
	ob, err = BoardReader{Keys: audienceLookup(w.keys[0], aud)}.Open(b, w.roster)
	if err != nil || len(ob.Sections) != 1 || ob.Skipped[0].Reason != SkipUnknownSection {
		t.Fatalf("m1 reader with aud key: %v %+v", err, ob)
	}
}

func TestNewWriterAudienceKeyFillsSpend(t *testing.T) {
	w := newWorld(t, "a", "b", "c")
	// The member's Mac makes an audience key and wraps it to the chosen
	// teammate (b only) with the shared wrap function.
	aud, _ := NewSecretKey()
	scope := [][]byte{[]byte(w.ws), []byte("aud-test"), u64(1)}
	wrapB, err := WrapSecret(WrapContextAudience, w.devs["b"].Public(), aud.Bytes(), scope...)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := w.devs["b"].UnwrapSecret(WrapContextAudience, wrapB, scope...)
	if err != nil {
		t.Fatal(err)
	}
	audB, _ := SecretKeyFromBytes(raw)
	// The audience wrap is not a workspace-key wrap.
	if _, err := w.devs["b"].UnwrapSecret(WrapContextWorkspace, wrapB, scope...); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("audience wrap opened as a workspace wrap: %v", err)
	}

	b := newWriterBoard(t, w.devs["a"], w.header("a", "s", 1), w.keys[0], aud, "MAIN", "SPEND", false, randomNonce)
	newReader := BoardReader{Sections: []string{SectionMain, SectionSpend}}

	newReader.Keys = audienceLookup(w.keys[0], audB)
	ob, err := newReader.Open(b, w.roster)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ob.Section(SectionSpend); string(got) != "SPEND" {
		t.Fatalf("chosen teammate: spend %q", got)
	}
	// c is not in the audience: verifies, reads main, skips spend.
	newReader.Keys = lookupOnly(w.keys[0])
	ob, err = newReader.Open(b, w.roster)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ob.Section(SectionSpend); ok || len(ob.Skipped) != 1 || ob.Skipped[0].Reason != SkipNoKey {
		t.Fatalf("teammate outside the audience: %+v", ob)
	}
}

func TestRelabeledSectionFailsAuthentication(t *testing.T) {
	w := newWorld(t, "a")
	aud, _ := NewSecretKey()
	b := newWriterBoard(t, w.devs["a"], w.header("a", "s", 1), w.keys[0], aud, "MAIN", "SPEND", false, randomNonce)
	reader := BoardReader{Sections: []string{SectionMain, SectionSpend}, Keys: audienceLookup(w.keys[0], aud)}

	relabel := func(edit func(secs []any) []any) *Signed {
		body := editBody(t, b.Body, func(m map[string]any) { m["sections"] = edit(m["sections"].([]any)) })
		// Re-signed by the device: this isolates the AEAD binding.
		return &Signed{SchemaVersion: 1, Body: body, Signature: w.devs["a"].signCtx(ctxBoardSig, body)}
	}
	// spend ciphertext presented as main (keeping its key_ref).
	spendAsMain := relabel(func(secs []any) []any {
		secs[0], secs[1] = secs[1], secs[0]
		secs[0].(map[string]any)["id"] = SectionMain
		secs[1].(map[string]any)["id"] = SectionSpend
		return secs
	})
	if _, err := reader.Open(spendAsMain, w.roster); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("spend relabeled as main: %v", err)
	}
	// main section presented under the audience key_ref.
	mainUnderAud := relabel(func(secs []any) []any {
		secs[0].(map[string]any)["key_ref"] = testAudience
		return secs[:1]
	})
	if _, err := reader.Open(mainUnderAud, w.roster); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("main under an audience key_ref: %v", err)
	}
	// Without re-signing, the device signature refuses either relabel.
	unsigned := &Signed{SchemaVersion: 1, Body: spendAsMain.Body, Signature: b.Signature}
	if _, err := reader.Open(unsigned, w.roster); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("unsigned relabel: %v", err)
	}
}

func TestKeyringPreservesUnknownKindBytes(t *testing.T) {
	audEntry := `{ "kind" : "aud",  "id":"aud-test", "owner_subject":"sub-a", "version": 3, "key":"AAAA", "future": {"x": [1, 2]} }`
	file := `{"schema_version":1,"workspace":"ws-test","entries":[` + audEntry + `,{"kind":"wk","epoch":0,"key":"` +
		"AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=" + `"}]}`
	kr, err := ParseKeyring([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	k1, _ := NewSecretKey()
	if err := kr.Add(1, k1); err != nil {
		t.Fatal(err)
	}
	out, err := kr.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(audEntry)) {
		t.Fatalf("unknown entry not preserved byte for byte:\n%s", out)
	}
	again, err := ParseKeyring(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Epochs(); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("epochs after rewrite: %v", got)
	}
	if k, _ := again.Get(1); !k.Equal(k1) {
		t.Fatal("added key lost")
	}
	out2, _ := again.Marshal()
	if !bytes.Equal(out, out2) {
		t.Fatal("rewrite of an unchanged keyring changed its bytes")
	}
	var probe map[string]any
	if err := json.Unmarshal(out, &probe); err != nil {
		t.Fatalf("rewritten keyring is not JSON: %v", err)
	}
}

// Every skip path is reported to the caller, never silent: a section with
// an unknown id (even one the reader has a key for), a known section with
// no key, an unknown envelope field and an unknown section header field.
func TestEverySkipIsReported(t *testing.T) {
	w := newWorld(t, "a")
	aud, _ := NewSecretKey()
	s, err := w.devs["a"].sealSections(w.header("a", "s", 1), []sectionInput{
		{id: SectionMain, keyRef: KeyRefWorkspace, key: w.keys[0], plain: []byte("MAIN")},
		{id: SectionSpend, keyRef: testAudience, key: aud, plain: []byte("SPEND")},
		{id: "extra", keyRef: KeyRefWorkspace, key: w.keys[0], plain: []byte("EXTRA")},
	}, randomNonce)
	if err != nil {
		t.Fatal(err)
	}
	body := editBody(t, s.Body, func(m map[string]any) {
		m["spend_audience_hint"] = "aud-test"
		m["sections"].([]any)[0].(map[string]any)["hint"] = "x"
	})
	b := &Signed{SchemaVersion: 1, Body: body, Signature: w.devs["a"].signCtx(ctxBoardSig, body)}

	ob, err := BoardReader{Sections: []string{SectionMain, SectionSpend}, Keys: lookupOnly(w.keys[0])}.Open(b, w.roster)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, sk := range ob.Skipped {
		got[sk.ID] = sk.Reason
	}
	want := map[string]string{SectionSpend: SkipNoKey, "extra": SkipUnknownSection}
	if len(got) != len(want) || got[SectionSpend] != want[SectionSpend] || got["extra"] != want["extra"] {
		t.Fatalf("skipped %+v, want %v", ob.Skipped, want)
	}
	if len(ob.Sections) != 1 || ob.Sections[0].ID != SectionMain {
		t.Fatalf("opened %+v", ob.Sections)
	}
	if len(ob.Sections)+len(ob.Skipped) != 3 {
		t.Fatal("a section was neither opened nor reported")
	}
	wantFields := []string{"sections.main.hint", "spend_audience_hint"}
	if len(ob.UnknownFields) != 2 || ob.UnknownFields[0] != wantFields[0] || ob.UnknownFields[1] != wantFields[1] {
		t.Fatalf("unknown fields %v, want %v", ob.UnknownFields, wantFields)
	}
}
