package ownerproof

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

const nonceA = "9b1d00000000000000000000000000000000000000000000000000000000aaaa"

func TestVerifyAcceptsGoodToken(t *testing.T) {
	w := newWorld(t)
	v, err := Verify(w.appToken(t, goodAction, nonceA), goodAction, w.roots, w.lookup, never, t0.Add(time.Second))
	if err != nil || v.Method != MethodAppLaunchSecret || v.LaunchID != w.cert.LaunchID || v.Surface != "app" {
		t.Fatalf("positive control failed: %+v %v", v, err)
	}
	// Touch ID: signed directly by the pinned key, 120 s window allowed.
	tt := Token{V: 1, Method: MethodTouchID, KeyID: w.touch.id, Nonce: nonceA, ActionSHA256: goodAction.Hash(),
		IssuedAt: t0, Expires: t0.Add(120 * time.Second), Surface: "cli"}
	tt.Sig = w.touch.sign(t, tt.SigningBytes())
	if _, err := Verify(tt, goodAction, w.roots, nil, never, t0.Add(time.Second)); err != nil {
		t.Fatalf("touchid control: %v", err)
	}
	// Paired device.
	dev := newKey(t)
	roots := w.roots
	roots.Devices = map[string]Pin{dev.id: *dev.pin()}
	dt := Token{V: 1, Method: MethodPairedDevice, KeyID: dev.id, Nonce: nonceA, ActionSHA256: goodAction.Hash(),
		IssuedAt: t0, Expires: t0.Add(30 * time.Second), Surface: "ios"}
	dt.Sig = dev.sign(t, dt.SigningBytes())
	if _, err := Verify(dt, goodAction, roots, nil, never, t0.Add(time.Second)); err != nil {
		t.Fatalf("device control: %v", err)
	}
}

func TestForgeryTable(t *testing.T) {
	w := newWorld(t)
	now := t0.Add(time.Second)
	other := goodAction
	other.Mission = "m-other"
	attacker := newWorld(t) // own root, own launch key, own cert
	self := attacker.appToken(t, goodAction, nonceA)
	// Claims the REAL root key id but is certified and signed by the attacker.
	claimsReal := attacker.appToken(t, goodAction, nonceA)
	claimsReal.KeyID = w.root.id
	claimsReal.Sig = attacker.launch.sign(t, claimsReal.SigningBytes())
	// Real certificate, token signed by a key that is not the certified launch key.
	wrongLaunch := w.appToken(t, goodAction, nonceA)
	wrongLaunch.Sig = attacker.launch.sign(t, wrongLaunch.SigningBytes())
	garbage := w.appToken(t, goodAction, nonceA)
	garbage.Sig = "3045022100deadbeef"
	flipped := w.appToken(t, goodAction, nonceA)
	flipped.Surface = "cli" // a signed field changed after signing
	tooLong := w.appToken(t, goodAction, nonceA)
	tooLong.Expires = tooLong.IssuedAt.Add(61 * time.Second)
	tooLong.Sig = w.launch.sign(t, tooLong.SigningBytes())
	touchLong := Token{V: 1, Method: MethodTouchID, KeyID: w.touch.id, Nonce: nonceA, ActionSHA256: goodAction.Hash(),
		IssuedAt: t0, Expires: t0.Add(121 * time.Second), Surface: "cli"}
	touchLong.Sig = w.touch.sign(t, touchLong.SigningBytes())
	unknownMethod := w.appToken(t, goodAction, nonceA)
	unknownMethod.Method = "tty"
	noCert := w.appToken(t, goodAction, nonceA)
	noCert.LaunchID = "l-ffffffffffffffff"
	noCert.Sig = w.launch.sign(t, noCert.SigningBytes())
	staleCertWorld := newWorld(t)
	staleCertWorld.cert.NotAfter = t0.Add(-time.Minute)
	staleCertWorld.cert.Sig = staleCertWorld.root.sign(t, staleCertWorld.cert.SigningBytes())
	longCertWorld := newWorld(t)
	longCertWorld.cert.NotAfter = t0.Add(13 * time.Hour)
	longCertWorld.cert.Sig = longCertWorld.root.sign(t, longCertWorld.cert.SigningBytes())
	forgedCertWorld := newWorld(t)
	forgedCertWorld.cert.LaunchPub = attacker.launch.pub // changed after signing
	realRootAttackerCert := newWorld(t)
	realRootAttackerCert.cert.RootKeyID = w.root.id // claims the real root, signed by the attacker
	realRootAttackerCert.cert.Sig = realRootAttackerCert.root.sign(t, realRootAttackerCert.cert.SigningBytes())
	claimsRealCert := realRootAttackerCert.appToken(t, goodAction, nonceA)
	claimsRealCert.KeyID = w.root.id
	claimsRealCert.Sig = realRootAttackerCert.launch.sign(t, claimsRealCert.SigningBytes())
	touchNoPin := Roots{App: w.roots.App}
	touchTok := Token{V: 1, Method: MethodTouchID, KeyID: w.touch.id, Nonce: nonceA, ActionSHA256: goodAction.Hash(),
		IssuedAt: t0, Expires: t0.Add(60 * time.Second), Surface: "cli"}
	touchTok.Sig = w.touch.sign(t, touchTok.SigningBytes())
	noNonce := w.appToken(t, goodAction, "")

	rows := []struct {
		name  string
		tok   Token
		act   Action
		roots Roots
		cert  func(string) (SessionCert, bool)
		now   time.Time
		want  error
	}{
		{"token for another act", w.appToken(t, goodAction, nonceA), other, w.roots, w.lookup, now, ErrActionMismatch},
		{"expired (F4, 61 s later)", w.appToken(t, goodAction, nonceA), goodAction, w.roots, w.lookup, t0.Add(61 * time.Second), ErrExpired},
		{"issued in the future (R5)", w.appToken(t, goodAction, nonceA), goodAction, w.roots, w.lookup, t0.Add(-time.Minute), ErrNotYetValid},
		{"self-made key and certificate (F5)", self, goodAction, w.roots, attacker.lookup, now, ErrUnknownKey},
		{"claims the real key id, certificate names the attacker root", claimsReal, goodAction, w.roots, attacker.lookup, now, ErrUnknownKey},
		{"claims the real root in the certificate, attacker signature", claimsRealCert, goodAction, w.roots, realRootAttackerCert.lookup, now, ErrCertBadSignature},
		{"token signed by a key the certificate does not name", wrongLaunch, goodAction, w.roots, w.lookup, now, ErrBadSignature},
		{"random signature (F2)", garbage, goodAction, w.roots, w.lookup, now, ErrBadSignature},
		{"signed field changed after signing", flipped, goodAction, w.roots, w.lookup, now, ErrBadSignature},
		{"window too long", tooLong, goodAction, w.roots, w.lookup, now, ErrWindowTooLong},
		{"touchid window too long", touchLong, goodAction, w.roots, nil, now, ErrWindowTooLong},
		{"unknown method (a terminal is not a method)", unknownMethod, goodAction, w.roots, w.lookup, now, ErrMethodUnknown},
		{"no certificate for the launch", noCert, goodAction, w.roots, w.lookup, now, ErrCertUnknown},
		{"certificate not valid at issue time (R6)", staleCertWorld.appToken(t, goodAction, nonceA), goodAction, staleCertWorld.roots, staleCertWorld.lookup, now, ErrCertExpired},
		{"certificate life over 12 h", longCertWorld.appToken(t, goodAction, nonceA), goodAction, longCertWorld.roots, longCertWorld.lookup, now, ErrCertExpired},
		{"certificate altered after signing", forgedCertWorld.appToken(t, goodAction, nonceA), goodAction, forgedCertWorld.roots, forgedCertWorld.lookup, now, ErrCertBadSignature},
		{"nothing pinned for app", w.appToken(t, goodAction, nonceA), goodAction, Roots{}, w.lookup, now, ErrNoPin},
		{"nothing pinned for touchid", touchTok, goodAction, touchNoPin, nil, now, ErrNoPin},
		{"touchid signed by a different key id", func() Token { x := touchTok; x.KeyID = attacker.touch.id; return x }(), goodAction, w.roots, nil, now, ErrUnknownKey},
		{"empty nonce", noNonce, goodAction, w.roots, w.lookup, now, ErrBadSignature},
		{"an act with an unknown type", w.appToken(t, goodAction, nonceA), Action{Type: "tty.accept"}, w.roots, w.lookup, now, ErrBadAction},
	}
	for _, r := range rows {
		_, err := Verify(r.tok, r.act, r.roots, r.cert, never, r.now)
		if !errors.Is(err, r.want) {
			t.Errorf("%s: got %v, want %v", r.name, err, r.want)
		}
	}
}

// A missing ledger refuses: a verifier with no replay memory must not confirm.
func TestVerifyWithoutALedgerRefuses(t *testing.T) {
	w := newWorld(t)
	if _, err := Verify(w.appToken(t, goodAction, nonceA), goodAction, w.roots, w.lookup, nil, t0.Add(time.Second)); !errors.Is(err, ErrNonceReused) {
		t.Fatalf("nil ledger: %v", err)
	}
}

// The replay control. R1: one token, the same act twice: the first confirms,
// the second is ErrNonceReused. CONTROL: with the nonce check stubbed out the
// very same sequence confirms TWICE, so this suite can see a replay.
func TestReplayTable(t *testing.T) {
	w := newWorld(t)
	tok := w.appToken(t, goodAction, nonceA)
	now := t0.Add(time.Second)

	var ledger MemoryLedger
	if _, err := ledger.VerifyOnce(tok, goodAction, w.roots, w.lookup, now); err != nil {
		t.Fatalf("R1 first use: %v", err)
	}
	if _, err := ledger.VerifyOnce(tok, goodAction, w.roots, w.lookup, now); !errors.Is(err, ErrNonceReused) {
		t.Fatalf("R1 second use: %v, want ErrNonceReused", err)
	}

	// CONTROL: stub the nonce check out. If this does not confirm twice, the
	// assertion above proves nothing about replays.
	confirmed := 0
	for i := 0; i < 2; i++ {
		if _, err := Verify(tok, goodAction, w.roots, w.lookup, never, now); err == nil {
			confirmed++
		}
	}
	if confirmed != 2 {
		t.Fatalf("control: with the nonce check stubbed out, %d of 2 confirmed; the test cannot see a replay", confirmed)
	}

	// R3: a token for act A presented with act B, even with a fresh ledger.
	var fresh MemoryLedger
	b := goodAction
	b.Mission = "m-b"
	if _, err := fresh.VerifyOnce(tok, b, w.roots, w.lookup, now); !errors.Is(err, ErrActionMismatch) {
		t.Fatalf("R3: %v", err)
	}
	// A forged token never burns a nonce: the genuine one still confirms.
	forged := tok
	forged.Sig = "00"
	if _, err := fresh.VerifyOnce(forged, goodAction, w.roots, w.lookup, now); err == nil {
		t.Fatal("forged token confirmed")
	}
	if fresh.Seen(tok.Nonce) {
		t.Fatal("a forged token recorded the nonce")
	}
	if _, err := fresh.VerifyOnce(tok, goodAction, w.roots, w.lookup, now); err != nil {
		t.Fatalf("genuine token refused after a forgery: %v", err)
	}
}

// R2: one token, many commands at once: exactly one confirms, every run.
func TestReplayParallelExactlyOneConfirms(t *testing.T) {
	w := newWorld(t)
	tok := w.appToken(t, goodAction, nonceA)
	for round := 0; round < 50; round++ {
		var ledger MemoryLedger
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok := 0
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := ledger.VerifyOnce(tok, goodAction, w.roots, w.lookup, t0.Add(time.Second)); err == nil {
					mu.Lock()
					ok++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if ok != 1 {
			t.Fatalf("round %d: %d confirmations, want exactly 1", round, ok)
		}
	}
}

func TestVerifyRecorded(t *testing.T) {
	w := newWorld(t)
	tok := w.appToken(t, goodAction, nonceA)
	rec := Recorded{Action: goodAction, Token: tok, EventTime: t0.Add(2 * time.Second)}
	if _, err := VerifyRecorded(rec, w.roots, w.lookup, true); err != nil {
		t.Fatalf("recorded control: %v", err)
	}
	// Read long after expiry: still valid (a recorded proof stays valid).
	if _, err := VerifyRecorded(rec, w.roots, w.lookup, true); err != nil {
		t.Fatal(err)
	}
	// F3/F6: the proof copied onto a line describing another act.
	other := rec
	other.Action.Mission = "m-other"
	if _, err := VerifyRecorded(other, w.roots, w.lookup, true); !errors.Is(err, ErrActionMismatch) {
		t.Fatalf("copied proof: %v", err)
	}
	// A line stamped outside the token window.
	late := rec
	late.EventTime = t0.Add(10 * time.Minute)
	if _, err := VerifyRecorded(late, w.roots, w.lookup, true); !errors.Is(err, ErrExpired) {
		t.Fatalf("stretched window: %v", err)
	}
	early := rec
	early.EventTime = t0.Add(-time.Minute)
	if _, err := VerifyRecorded(early, w.roots, w.lookup, true); !errors.Is(err, ErrExpired) {
		t.Fatalf("early line: %v", err)
	}
	// R7: a copy of the whole line is not a second confirmation.
	if _, err := VerifyRecorded(rec, w.roots, w.lookup, false); !errors.Is(err, ErrNonceReused) {
		t.Fatalf("duplicate nonce: %v", err)
	}
	// Self-made key.
	atk := newWorld(t)
	if _, err := VerifyRecorded(Recorded{Action: goodAction, Token: atk.appToken(t, goodAction, nonceA), EventTime: t0}, w.roots, atk.lookup, true); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("self-made: %v", err)
	}
}

func TestParseBundle(t *testing.T) {
	w := newWorld(t)
	tok := w.appToken(t, goodAction, nonceA)
	line, err := EncodeBundle(tok)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseBundle(strings.NewReader(line))
	if err != nil || got != tok {
		t.Fatalf("round trip: %v", err)
	}
	for name, in := range map[string]string{
		"random bytes (F2)": "\x00\x01\x02\xff",
		"two lines":         line + line,
		"empty":             "",
		"not base64":        "!!!!\n",
		"not a token":       "e30\n",
		"unknown field":     "eyJ2IjoxLCJ4IjoxfQ\n",
		"over 8 KiB":        strings.Repeat("A", MaxBundleBytes+10) + "\n",
	} {
		if _, err := ParseBundle(strings.NewReader(in)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
