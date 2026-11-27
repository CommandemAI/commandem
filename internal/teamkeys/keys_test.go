package teamkeys

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRosterVerifyAndVersionRule(t *testing.T) {
	w := newWorld(t, "a", "b")
	held, err := VerifyRoster(w.signed, w.root.Public(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// Signed by a non-root key: refused.
	impostor, _ := GenerateRoot()
	forged, _ := impostor.SignRoster(w.roster)
	if _, err := VerifyRoster(forged, w.root.Public(), nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("non-root roster: %v", err)
	}
	devSigned := &Signed{SchemaVersion: 1, Body: w.signed.Body, Signature: w.devs["a"].signCtx(ctxRoster, w.signed.Body)}
	if _, err := VerifyRoster(devSigned, w.root.Public(), nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("device-signed roster: %v", err)
	}
	// Same or lower version: refused. Higher: accepted.
	if _, err := VerifyRoster(w.signed, w.root.Public(), held); !errors.Is(err, ErrStale) {
		t.Fatalf("same version: %v", err)
	}
	old := w.signed
	w.roster.Version++
	w.signRoster()
	newer, err := VerifyRoster(w.signed, w.root.Public(), held)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRoster(old, w.root.Public(), newer); !errors.Is(err, ErrStale) {
		t.Fatalf("lower version: %v", err)
	}
	// Epoch going down with a higher version: refused.
	w.roster.Epoch = 3
	w.roster.Version++
	w.signRoster()
	e3, err := VerifyRoster(w.signed, w.root.Public(), newer)
	if err != nil {
		t.Fatal(err)
	}
	w.roster.Epoch = 2
	w.roster.Version++
	w.signRoster()
	if _, err := VerifyRoster(w.signed, w.root.Public(), e3); !errors.Is(err, ErrStale) {
		t.Fatalf("epoch down: %v", err)
	}
	// One flipped byte anywhere in the body or signature: refused.
	for i := range w.signed.Body {
		x := cloneSigned(w.signed)
		x.Body[i] ^= 0x01
		if _, err := VerifyRoster(x, w.root.Public(), nil); err == nil {
			t.Fatalf("roster body byte %d flipped and accepted", i)
		}
	}
	x := cloneSigned(w.signed)
	x.Signature[63] ^= 0x80
	if _, err := VerifyRoster(x, w.root.Public(), nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("roster signature byte: %v", err)
	}
	// Another workspace's roster is refused against the held one.
	other := newWorldIn(t, "ws-other", "z")
	other.root = w.root
	other.roster.Version = 99
	other.signRoster()
	if _, err := VerifyRoster(other.signed, w.root.Public(), newer); !errors.Is(err, ErrWrongWorkspace) {
		t.Fatalf("other workspace: %v", err)
	}
}

func TestRosterStructureRefused(t *testing.T) {
	w := newWorld(t, "a")
	bad := *w.roster
	bad.Members = append([]RosterMember(nil), w.roster.Members...)
	bad.Members[0].Devices = []RosterDevice{{DevicePublic: w.devs["a"].Public(), State: "suspended"}}
	if _, err := w.root.SignRoster(&bad); err == nil {
		t.Fatal("unknown device state signed")
	}
	pub := w.devs["a"].Public()
	pub.EncPub = mustDevice(t).Public().EncPub // substituted key, id unchanged
	bad.Members[0].Devices = []RosterDevice{{DevicePublic: pub, State: DeviceActive}}
	if _, err := w.root.SignRoster(&bad); err == nil {
		t.Fatal("device id that does not match its keys signed")
	}
	bad.Members[0].Devices = []RosterDevice{{DevicePublic: w.devs["a"].Public(), State: DeviceRemoved}}
	if _, err := w.root.SignRoster(&bad); err == nil {
		t.Fatal("removed device without removed_in_epoch signed")
	}
}

func TestRosterNamesSealed(t *testing.T) {
	w := newWorld(t, "a")
	names := RosterNames{WorkspaceName: "Secret Project", Members: map[string]string{"sub-a": "Alice Example"}, Slots: map[string]string{"s1": "backend"}}
	w.roster.Version++
	if err := SealRosterNames(w.roster, w.keys[0], names); err != nil {
		t.Fatal(err)
	}
	w.signRoster()
	if strings.Contains(string(w.signed.Body), "Secret Project") || strings.Contains(string(w.signed.Body), "Alice") {
		t.Fatal("names visible in the signed roster")
	}
	r, err := VerifyRoster(w.signed, w.root.Public(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenRosterNames(r, w.keys[0])
	if err != nil || got.Members["sub-a"] != "Alice Example" || got.WorkspaceName != "Secret Project" {
		t.Fatalf("names: %v %+v", err, got)
	}
	other, _ := NewSecretKey()
	if _, err := OpenRosterNames(r, other); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
	r.Version++ // names bound to their roster version
	if _, err := OpenRosterNames(r, w.keys[0]); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("names moved to another version: %v", err)
	}
}

// A signature made for one context does not verify in another.
func TestSignatureContextsDoNotCross(t *testing.T) {
	w := newWorld(t, "a")
	root := w.root.Public()
	// A root-signed roster presented as a key packet, freeze record or
	// co-owner wrap.
	var p KeyPacket
	if err := openBody(w.signed, root, ctxKeyPacket, &p); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("roster as key packet: %v", err)
	}
	if _, err := VerifyKeyPacket(w.signed, root, w.ws); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("roster as key packet (public verifier): %v", err)
	}
	if _, err := VerifyFreeze(w.signed, root, w.ws); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("roster as freeze record: %v", err)
	}
	// A key packet presented as a roster.
	if _, err := VerifyRoster(w.blobs[0], root, nil); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("packet as roster: %v", err)
	}
	// Device contexts: a board signature is not a statement or request.
	b := w.board("a", "s", 1, "x")
	if verifyMessage(w.devs["a"].Public().SignPub, ctxDeviceStatement, b.Body, b.Signature) {
		t.Fatal("board signature verified as a statement")
	}
	if verifyMessage(w.devs["a"].Public().SignPub, ctxRequest, b.Body, b.Signature) {
		t.Fatal("board signature verified as a request")
	}
	// Every pair of contexts over the same message.
	ctxs := []string{ctxDeviceStatement, ctxRoster, ctxKeyPacket, ctxRewrap, ctxBoardSig, ctxFreeze, ctxRequest, ctxRootWrapObject}
	msg := []byte("same bytes")
	for _, a := range ctxs {
		sig := w.root.signCtx(a, msg)
		for _, c := range ctxs {
			if ok := verifyMessage(root, c, msg, sig); ok != (a == c) {
				t.Fatalf("signed under %s, verify under %s = %v", a, c, ok)
			}
		}
	}
	// Bare Ed25519 over the message, with no context, does not verify.
	if verifyMessage(root, ctxRoster, w.signed.Body, ed25519.Sign(w.root.priv, w.signed.Body)) {
		t.Fatal("context-free signature verified")
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	w := newWorld(t, "a")
	// Outer wrapper newer.
	x := cloneSigned(w.signed)
	x.SchemaVersion = SchemaVersion + 1
	if _, err := VerifyRoster(x, w.root.Public(), nil); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("outer: %v", err)
	}
	raw, _ := x.Marshal()
	if _, err := ParseSigned(raw); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("ParseSigned: %v", err)
	}
	// Inner body newer, correctly signed by the root.
	resign := func(ctx string, s *Signed) *Signed {
		body := editBody(t, s.Body, func(m map[string]any) { m["schema_version"] = SchemaVersion + 1 })
		return &Signed{SchemaVersion: 1, Body: body, Signature: w.root.signCtx(ctx, body)}
	}
	if _, err := VerifyRoster(resign(ctxRoster, w.signed), w.root.Public(), nil); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("roster body: %v", err)
	}
	if _, err := VerifyKeyPacket(resign(ctxKeyPacket, w.blobs[0]), w.root.Public(), w.ws); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("packet body: %v", err)
	}
	b := w.board("a", "s", 1, "x")
	body := editBody(t, b.Body, func(m map[string]any) { m["schema_version"] = SchemaVersion + 1 })
	nb := &Signed{SchemaVersion: 1, Body: body, Signature: w.devs["a"].signCtx(ctxBoardSig, body)}
	if _, err := (BoardReader{Keys: lookupOnly(w.keys[0])}).Open(nb, w.roster); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("board body: %v", err)
	}
	// Files.
	df, _ := w.devs["a"].MarshalFile()
	if _, err := ParseDeviceFile(bumpSchema(t, df)); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("device file: %v", err)
	}
	rf, _ := w.root.MarshalFile(w.ws)
	if _, _, err := ParseRootFile(bumpSchema(t, rf)); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("root file: %v", err)
	}
	kf, _ := w.keyringOf("a").Marshal()
	if _, err := ParseKeyring(bumpSchema(t, kf)); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("keyring: %v", err)
	}
	code, _ := NewRecoveryCode()
	kit, _ := w.root.SealRecoveryKit(w.ws, code)
	kit.SchemaVersion = SchemaVersion + 1
	if _, err := OpenRecoveryKit(kit, code, nil); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("recovery kit: %v", err)
	}
}

func bumpSchema(t *testing.T, raw []byte) []byte {
	return editBody(t, raw, func(m map[string]any) { m["schema_version"] = SchemaVersion + 1 })
}

func TestKeyFilesRoundTripAndRefuseDamage(t *testing.T) {
	d := mustDevice(t)
	raw, err := d.MarshalFile()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseDeviceFile(raw)
	if err != nil || back.ID() != d.ID() || back.Public().Fingerprint() != d.Public().Fingerprint() {
		t.Fatalf("device round trip: %v", err)
	}
	if _, err := ParseDeviceFile(editBody(t, raw, func(m map[string]any) { m["id"] = "d-00" })); !errors.Is(err, ErrMalformed) {
		t.Fatalf("device id edited: %v", err)
	}
	if _, err := ParseDeviceFile([]byte("{not json")); !errors.Is(err, ErrMalformed) {
		t.Fatalf("corrupt device file: %v", err)
	}
	r, _ := GenerateRoot()
	rraw, _ := r.MarshalFile("ws")
	r2, ws, err := ParseRootFile(rraw)
	if err != nil || ws != "ws" || !ctEqual(r2.Public(), r.Public()) {
		t.Fatalf("root round trip: %v", err)
	}
	other, _ := GenerateRoot()
	if _, _, err := ParseRootFile(editBody(t, rraw, func(m map[string]any) { m["public"] = other.Public() })); !errors.Is(err, ErrMalformed) {
		t.Fatalf("root public swapped: %v", err)
	}
	if _, err := ParseKeyring([]byte(`{"schema_version":1,"workspace":"w","entries":[{"epoch":1}]}`)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("keyring entry without kind: %v", err)
	}
	k := NewKeyring("w")
	a, _ := NewSecretKey()
	b, _ := NewSecretKey()
	_ = k.Add(0, a)
	if err := k.Add(0, b); err == nil {
		t.Fatal("second key for one epoch accepted")
	}
}

func TestDeviceStatementAndFingerprints(t *testing.T) {
	d := mustDevice(t)
	s, err := d.SignStatement("ws", t0)
	if err != nil {
		t.Fatal(err)
	}
	st, err := VerifyStatement(s, "ws")
	if err != nil || st.Device.ID != d.ID() {
		t.Fatalf("statement: %v", err)
	}
	if _, err := VerifyStatement(s, "other"); !errors.Is(err, ErrWrongWorkspace) {
		t.Fatalf("statement for another workspace: %v", err)
	}
	// The server substitutes the encryption key: the id no longer matches.
	sub := mustDevice(t)
	body := editBody(t, s.Body, func(m map[string]any) {
		m["device"].(map[string]any)["enc_pub"] = sub.Public().EncPub
	})
	if _, err := VerifyStatement(&Signed{SchemaVersion: 1, Body: body, Signature: s.Signature}, "ws"); err == nil {
		t.Fatal("substituted encryption key accepted")
	}
	// A whole substituted device verifies (self-signed) but shows another
	// fingerprint: that is what the owner's comparison catches.
	fp := d.Public().Fingerprint()
	if FingerprintsEqual(fp, sub.Public().Fingerprint()) {
		t.Fatal("two devices share a fingerprint")
	}
	if !FingerprintsEqual(fp, strings.ToLower(strings.ReplaceAll(fp, " ", "-"))) {
		t.Fatal("typed fingerprint not normalized")
	}
	if FingerprintsEqual(fp, fp[:len(fp)-1]) || FingerprintsEqual("", "") {
		t.Fatal("short fingerprint matched")
	}
	if len(strings.ReplaceAll(fp, " ", "")) != 32 || strings.Count(fp, " ") != 7 {
		t.Fatalf("fingerprint shape %q", fp)
	}
	r, _ := GenerateRoot()
	if RootFingerprint(r.Public()) == fingerprint(ctxFingerprintDev, r.Public()) {
		t.Fatal("root and device fingerprints share a context")
	}
}

func TestKeyMaterialNeverPrints(t *testing.T) {
	w := newWorld(t, "a")
	d := w.devs["a"]
	secrets := []string{
		hex.EncodeToString(d.sign.Seed()), hex.EncodeToString(d.enc.Bytes()),
		hex.EncodeToString(w.root.priv.Seed()), hex.EncodeToString(w.keys[0].Bytes()),
	}
	kr := w.keyringOf("a")
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%q"} {
		for _, v := range []any{d, w.root, w.keys[0], kr, *d, *w.root, *kr} {
			out := strings.ToLower(fmt.Sprintf(verb, v))
			for _, s := range secrets {
				if strings.Contains(out, s[:16]) {
					t.Fatalf("%s of %T printed key material", verb, v)
				}
			}
		}
	}
}

func TestRecoveryKit(t *testing.T) {
	root, _ := GenerateRoot()
	code, err := NewRecoveryCode()
	if err != nil {
		t.Fatal(err)
	}
	kit, err := root.SealRecoveryKit("ws", code)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenRecoveryKit(kit, code, root.Public())
	if err != nil || !ctEqual(got.Public(), root.Public()) || !ctEqual(got.priv.Seed(), root.priv.Seed()) {
		t.Fatalf("right code: %v", err)
	}
	if _, err := OpenRecoveryKit(kit, strings.ToLower(strings.ReplaceAll(code, "-", " ")), root.Public()); err != nil {
		t.Fatalf("typed code with spaces: %v", err)
	}
	wrong, _ := NewRecoveryCode()
	if _, err := OpenRecoveryKit(kit, wrong, root.Public()); !errors.Is(err, ErrRecoveryRefused) {
		t.Fatalf("wrong code: %v", err)
	}
	for _, c := range []string{"", "AAAA", code[:len(code)-2], code + "AA"} {
		if _, err := OpenRecoveryKit(kit, c, nil); !errors.Is(err, ErrRecoveryRefused) {
			t.Fatalf("malformed code %q: %v", c, err)
		}
	}
	bad := *kit
	bad.Ciphertext = append([]byte(nil), kit.Ciphertext...)
	bad.Ciphertext[0] ^= 1
	if _, err := OpenRecoveryKit(&bad, code, nil); !errors.Is(err, ErrRecoveryRefused) {
		t.Fatalf("tampered kit: %v", err)
	}
	moved := *kit
	moved.Workspace = "ws2"
	if _, err := OpenRecoveryKit(&moved, code, nil); !errors.Is(err, ErrRecoveryRefused) {
		t.Fatalf("kit moved to another workspace: %v", err)
	}
	other, _ := GenerateRoot()
	if _, err := OpenRecoveryKit(kit, code, other.Public()); !errors.Is(err, ErrRecoveryRefused) {
		t.Fatalf("kit for another pinned root: %v", err)
	}
}

func TestRequestSignature(t *testing.T) {
	d := mustDevice(t)
	pub := d.Public()
	const aud = "https://team.example"
	body := []byte(`{"x":1}`)
	sig, err := d.SignRequest(aud, "post", "/v1/workspaces/w/boards/s", body, t0)
	if err != nil {
		t.Fatal(err)
	}
	ok := func(a, m, p string, b []byte, s RequestSignature, now time.Time) error {
		return VerifyRequest(pub, a, m, p, b, s, now, 5*time.Minute)
	}
	if err := ok(aud, "POST", "/v1/workspaces/w/boards/s", body, sig, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	cases := map[string]error{
		"body":     ok(aud, "POST", "/v1/workspaces/w/boards/s", []byte(`{"x":2}`), sig, t0),
		"path":     ok(aud, "POST", "/v1/workspaces/w/boards/t", body, sig, t0),
		"method":   ok(aud, "PUT", "/v1/workspaces/w/boards/s", body, sig, t0),
		"audience": ok("https://other.example", "POST", "/v1/workspaces/w/boards/s", body, sig, t0),
		"late":     ok(aud, "POST", "/v1/workspaces/w/boards/s", body, sig, t0.Add(6*time.Minute)),
		"early":    ok(aud, "POST", "/v1/workspaces/w/boards/s", body, sig, t0.Add(-6*time.Minute)),
	}
	for name, err := range cases {
		if err == nil {
			t.Fatalf("%s change accepted", name)
		}
	}
	if !errors.Is(cases["late"], ErrRequestExpired) {
		t.Fatalf("late: %v", cases["late"])
	}
	x := sig
	x.Timestamp++
	if ok(aud, "POST", "/v1/workspaces/w/boards/s", body, x, t0) == nil {
		t.Fatal("timestamp change accepted")
	}
	x = sig
	x.Nonce = append([]byte(nil), sig.Nonce...)
	x.Nonce[0] ^= 1
	if ok(aud, "POST", "/v1/workspaces/w/boards/s", body, x, t0) == nil {
		t.Fatal("nonce change accepted")
	}
	if VerifyRequest(mustDevice(t).Public(), aud, "POST", "/v1/workspaces/w/boards/s", body, sig, t0, time.Minute) == nil {
		t.Fatal("another device's key accepted")
	}
}

// The recovery kit is unsigned, so it must be AEAD-sealed under the
// code-derived key: any changed byte fails authentication loudly, a wrong
// code fails, and a kit that opens is still checked against the pinned root.
func TestRecoveryKitTamperFailsAuthentication(t *testing.T) {
	root, _ := GenerateRoot()
	code, _ := NewRecoveryCode()
	kit, err := root.SealRecoveryKit("ws", code)
	if err != nil {
		t.Fatal(err)
	}
	refusedAs := func(name string, k *RecoveryKit, c string, pinned []byte, want error) {
		t.Helper()
		got, err := OpenRecoveryKit(k, c, pinned)
		if got != nil || !errors.Is(err, ErrRecoveryRefused) || !errors.Is(err, want) {
			t.Fatalf("%s: got key %v, err %v; want %v", name, got != nil, err, want)
		}
	}
	clone := func() *RecoveryKit {
		c := *kit
		c.Nonce = append([]byte(nil), kit.Nonce...)
		c.Ciphertext = append([]byte(nil), kit.Ciphertext...)
		c.RootPub = append([]byte(nil), kit.RootPub...)
		return &c
	}
	for i := range kit.Ciphertext {
		k := clone()
		k.Ciphertext[i] ^= 0x01
		refusedAs("ciphertext byte", k, code, nil, ErrDecrypt)
	}
	for i := range kit.Nonce {
		k := clone()
		k.Nonce[i] ^= 0x01
		refusedAs("nonce byte", k, code, nil, ErrDecrypt)
	}
	for i := range kit.RootPub {
		k := clone()
		k.RootPub[i] ^= 0x01
		refusedAs("root_pub byte", k, code, nil, ErrDecrypt)
	}
	k := clone()
	k.Workspace = "wt"
	refusedAs("workspace", k, code, nil, ErrDecrypt)
	wrong, _ := NewRecoveryCode()
	refusedAs("wrong code", kit, wrong, root.Public(), ErrDecrypt)
	// A genuine kit for another root opens, then fails the pinned check.
	other, _ := GenerateRoot()
	otherKit, _ := other.SealRecoveryKit("ws", code)
	refusedAs("kit for another root", otherKit, code, root.Public(), ErrCommitMismatch)
	// The right code and the pinned root restore the same key.
	got, err := OpenRecoveryKit(kit, code, root.Public())
	if err != nil || !ctEqual(got.Public(), root.Public()) {
		t.Fatalf("right code: %v", err)
	}
}
