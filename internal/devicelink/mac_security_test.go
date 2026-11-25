package devicelink

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
)

var okMint = func(name, scope string) (string, string, error) { return "secret-token", name, nil }

func (f *fixture) allowed(scope string) (id, secret string) {
	f.t.Helper()
	id, secret, err := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.l.Decide(id, true, scope); err != nil {
		f.t.Fatal(err)
	}
	return id, secret
}

// H1: the poll secret alone never yields the token.
func TestPollNeedsTheDeviceKeySignature(t *testing.T) {
	f := newFixture(t)
	id, secret := f.allowed("")
	_, thief, _ := ed25519.GenerateKey(rand.Reader)
	good := f.pollIn(id, secret)
	bad := map[string]PollInput{
		"secret only":     {Secret: secret},
		"wrong key":       {Secret: secret, RequestID: id, Timestamp: f.now.Unix(), Signature: b64.EncodeToString(ed25519.Sign(thief, PollMessage(id, f.now.Unix())))},
		"other request":   {Secret: secret, RequestID: "deadbeef", Timestamp: good.Timestamp, Signature: good.Signature},
		"stale timestamp": {Secret: secret, RequestID: id, Timestamp: f.now.Add(-5 * time.Minute).Unix(), Signature: b64.EncodeToString(ed25519.Sign(f.phone, PollMessage(id, f.now.Add(-5*time.Minute).Unix())))},
		"future stamp":    {Secret: secret, RequestID: id, Timestamp: f.now.Add(5 * time.Minute).Unix(), Signature: b64.EncodeToString(ed25519.Sign(f.phone, PollMessage(id, f.now.Add(5*time.Minute).Unix())))},
	}
	for name, in := range bad {
		minted := false
		r, _ := f.l.Poll(in, func(string, string) (string, string, error) { minted = true; return "x", "x", nil })
		if r.Status != "denied" || r.SealedToken != "" || minted {
			t.Errorf("%s: %+v minted=%v", name, r, minted)
		}
	}
	// None of those burned the approval: the real phone still collects it.
	r, err := f.l.Poll(good, okMint)
	if err != nil || r.Status != "allowed" || f.open(id, r.SealedToken) != "secret-token" {
		t.Fatalf("real poll after failed ones: %+v %v", r, err)
	}
}

func TestTokenIsSealedToThePhonesEphemeralKey(t *testing.T) {
	f := newFixture(t)
	id, secret := f.allowed("")
	r, _ := f.poll(id, secret, okMint)
	if strings.Contains(r.SealedToken, "secret-token") || r.SealedToken == "" {
		t.Fatalf("token travels in the clear: %q", r.SealedToken)
	}
	relay, _ := ecdh.X25519().GenerateKey(rand.Reader)
	if tok, err := OpenToken(relay, id, r.SealedToken); err == nil || tok != "" {
		t.Fatal("a key that is not the phone's opened the token")
	}
	if _, err := OpenToken(f.eph, "other-request", r.SealedToken); err == nil {
		t.Fatal("sealed token opened under a different request id")
	}
}

func TestEPKIsPartOfTheSignedProof(t *testing.T) {
	f := newFixture(t)
	in := f.present(f.claims(), f.svcK, "k1")
	relay, _ := ecdh.X25519().GenerateKey(rand.Reader)
	in.EPK = b64.EncodeToString(relay.PublicKey().Bytes()) // a relay swaps in its own key
	if err := f.submit(in); !errors.Is(err, ErrBadProof) {
		t.Fatalf("swapped epk: %v", err)
	}
	for name, epk := range map[string]string{"missing": "", "short": "AAAA", "low order": b64.EncodeToString(make([]byte, 32))} {
		in := f.present(f.claims(), f.svcK, "k1")
		in.EPK = epk
		if err := f.submit(in); err == nil {
			t.Errorf("%s epk accepted", name)
		}
	}
}

// M1
func TestTurningLinkingOffRevokesWaitingAndApprovedRequests(t *testing.T) {
	cfg := Config{Enabled: true, ServiceURL: svc, AccountID: acct, MacDeviceID: macID}
	off := cfg
	off.Enabled = false
	t.Run("approved but not collected", func(t *testing.T) {
		f := newFixture(t)
		id, secret := f.allowed(ScopeDispatch)
		f.l.SaveConfig(off)
		f.now = f.now.Add(time.Minute)
		f.l.SaveConfig(cfg)
		if r, _ := f.poll(id, secret, okMint); r.Status != "denied" || r.SealedToken != "" {
			t.Fatalf("off then on revived the click: %+v", r)
		}
	})
	t.Run("waiting card", func(t *testing.T) {
		f := newFixture(t)
		id, _, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		f.l.SaveConfig(off)
		f.l.SaveConfig(cfg)
		if len(f.l.Pending()) != 0 {
			t.Fatal("a waiting card survived off then on")
		}
		if _, err := f.l.Decide(id, true, ""); err == nil {
			t.Fatal("allowed a card that was waiting before linking was turned off")
		}
	})
	t.Run("account change", func(t *testing.T) {
		f := newFixture(t)
		id, secret := f.allowed("")
		other := cfg
		other.AccountID = otherID
		f.l.SaveConfig(other)
		f.l.SaveConfig(cfg)
		if r, _ := f.poll(id, secret, okMint); r.Status != "denied" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("saving the same setting revokes nothing", func(t *testing.T) {
		f := newFixture(t)
		id, secret := f.allowed("")
		f.l.SaveConfig(cfg)
		if r, _ := f.poll(id, secret, okMint); r.Status != "allowed" {
			t.Fatalf("%+v", r)
		}
	})
}

func TestApprovalExpiresIfNotCollected(t *testing.T) {
	f := newFixture(t)
	id, secret := f.allowed("")
	f.now = f.now.Add(requestTTL + time.Second)
	if r, _ := f.poll(id, secret, okMint); r.Status != "expired" || r.SealedToken != "" {
		t.Fatalf("%+v", r)
	}
	if r, _ := f.poll(id, secret, okMint); r.SealedToken != "" {
		t.Fatalf("%+v", r)
	}
}

// M2
func TestExpiredCardsDoNotCountTowardTheCap(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < maxPending; i++ {
		_, f.phone, _ = ed25519.GenerateKey(rand.Reader)
		if err := f.submit(f.present(f.claims(), f.svcK, "k1")); err != nil {
			t.Fatal(err)
		}
	}
	f.now = f.now.Add(30 * time.Minute)
	_, f.phone, _ = ed25519.GenerateKey(rand.Reader)
	if err := f.submit(f.present(f.claims(), f.svcK, "k1")); err != nil {
		t.Fatalf("abandoned cards still block: %v", err)
	}
}

// L1
func TestChallengesAreCappedPerAddress(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < maxNoncesPer; i++ {
		if _, _, err := f.l.Challenge("192.0.2.1:50000"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.l.Challenge("192.0.2.1"); !errors.Is(err, ErrTooManyChallenges) || errors.Is(err, ErrTooManyPending) {
		t.Fatalf("fifth from one address: %v", err)
	}
	if _, _, err := f.l.Challenge("192.0.2.2"); err != nil {
		t.Fatalf("another address is blocked: %v", err)
	}
	for i := 0; i < maxNoncesPer; i++ {
		f.l.Challenge("2001:db8:1:2::" + string(rune('a'+i)))
	}
	if _, _, err := f.l.Challenge("2001:db8:1:2:ffff::1"); !errors.Is(err, ErrTooManyChallenges) {
		t.Fatalf("one /64 spread over many addresses: %v", err)
	}
}

// L3
func TestDeviceNamesAreSanitized(t *testing.T) {
	stack := "iPhone" + strings.Repeat("\u0301", 12)
	cases := []struct {
		in, want string
		altered  bool
	}{
		{"Ada's iPhone", "Ada's iPhone", false},
		{"Cafe\u0301", "Caf\u00e9", true}, // NFC
		{stack, "iPhon\u00e9\u0301\u0301", true},
		{"Ada\u202eevil", "Adaevil", true},
		{"Ada\u200bPhone", "AdaPhone", true},
		{strings.Repeat("x", 80), strings.Repeat("x", MaxNameRunes), true},
	}
	for _, c := range cases {
		got, altered := SanitizeName(c.in)
		if got != c.want || altered != c.altered {
			t.Errorf("SanitizeName(%q) = %q, %v; want %q, %v", c.in, got, altered, c.want, c.altered)
		}
	}
	if _, err := CleanName(stack); err == nil {
		t.Error("CleanName accepted a stack of combining marks")
	}
	f := newFixture(t)
	c := f.claims()
	c.Name = stack
	if _, _, err := f.l.Submit(context.Background(), f.present(c, f.svcK, "k1")); err != nil {
		t.Fatal(err)
	}
	if p := f.l.Pending(); len(p) != 1 || !p[0].NameAltered || p[0].Name != "iPhon\u00e9\u0301\u0301" {
		t.Fatalf("pending = %+v", p)
	}
}
