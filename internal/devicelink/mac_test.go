package devicelink

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	svc     = "https://account.example.test"
	acct    = "0123456789abcdef0123456789abcdef"
	macID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type fixture struct {
	t     *testing.T
	l     *Linker
	now   time.Time
	svcK  *ecdsa.PrivateKey // the service's real signing key
	evilK *ecdsa.PrivateKey // an attacker's key
	phone ed25519.PrivateKey
	eph   *ecdh.PrivateKey // the phone's ephemeral key of the latest presentation
	addr  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, now: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)}
	f.svcK, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	f.evilK, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, f.phone, _ = ed25519.GenerateKey(rand.Reader)
	f.l = &Linker{Path: func(n string) string { return filepath.Join(dir, n) }, Now: func() time.Time { return f.now },
		Keys: func(context.Context, string, string) (KeySet, error) { return KeySet{"k1": &f.svcK.PublicKey}, nil }}
	if err := f.l.SaveConfig(Config{Enabled: true, ServiceURL: svc, AccountID: acct, MacDeviceID: macID}); err != nil {
		t.Fatal(err)
	}
	return f
}

func sign(key *ecdsa.PrivateKey, kid string, claims any) string {
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": kid, "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	body := b64.EncodeToString(header) + "." + b64.EncodeToString(payload)
	d := sha256.Sum256([]byte(body))
	r, s, _ := ecdsa.Sign(rand.Reader, key, d[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return body + "." + b64.EncodeToString(sig)
}

func (f *fixture) claims() Claims {
	pub := f.phone.Public().(ed25519.PublicKey)
	return Claims{Schema: Schema, Use: Use, Issuer: svc, Account: acct, Audience: macID, Device: "phone1",
		Thumbprint: Thumbprint(pub), Name: "Ada's iPhone", IssuedAt: f.now.Unix(), Expires: f.now.Add(AssertionTTL).Unix(), ID: "j1"}
}

// present builds a full presentation: fresh nonce, assertion, proof.
func (f *fixture) present(c Claims, signer *ecdsa.PrivateKey, kid string) RequestInput {
	f.t.Helper()
	nonce, _, err := f.l.Challenge(f.addr)
	if err != nil {
		f.t.Fatal(err)
	}
	pub := f.phone.Public().(ed25519.PublicKey)
	f.eph, _ = ecdh.X25519().GenerateKey(rand.Reader)
	epk := b64.EncodeToString(f.eph.PublicKey().Bytes())
	proof := ed25519.Sign(f.phone, ProofMessage(nonce, Thumbprint(pub), macID, epk))
	return RequestInput{Assertion: sign(signer, kid, c), PublicKey: b64.EncodeToString(pub), Nonce: nonce, Proof: b64.EncodeToString(proof), EPK: epk}
}

// pollIn is a correctly signed poll by the fixture's phone.
func (f *fixture) pollIn(id, secret string) PollInput {
	ts := f.now.Unix()
	return PollInput{Secret: secret, RequestID: id, Timestamp: ts, Signature: b64.EncodeToString(ed25519.Sign(f.phone, PollMessage(id, ts)))}
}

func (f *fixture) poll(id, secret string, mint func(string, string) (string, string, error)) (PollResult, error) {
	return f.l.Poll(f.pollIn(id, secret), mint)
}

// open reads a sealed token with the phone's ephemeral key.
func (f *fixture) open(id, sealed string) string {
	f.t.Helper()
	tok, err := OpenToken(f.eph, id, sealed)
	if err != nil {
		f.t.Fatalf("open: %v", err)
	}
	return tok
}

func (f *fixture) submit(in RequestInput) error {
	_, _, err := f.l.Submit(context.Background(), in)
	return err
}

func TestValidPresentationWaitsForTheOwnerAndGrantsNothing(t *testing.T) {
	f := newFixture(t)
	id, secret, err := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
	if err != nil {
		t.Fatal(err)
	}
	pend := f.l.Pending()
	if len(pend) != 1 || pend[0].ID != id || pend[0].Name != "Ada's iPhone" || pend[0].Fingerprint == "" || pend[0].SecretHash != "" {
		t.Fatalf("pending = %+v", pend)
	}
	minted := 0
	mint := func(name, scope string) (string, string, error) { minted++; return "tok", name, nil }
	if r, _ := f.poll(id, secret, mint); r.Status != "pending" || r.SealedToken != "" || minted != 0 {
		t.Fatalf("before the click: %+v minted=%d", r, minted)
	}
}

func TestRefusals(t *testing.T) {
	cases := []struct {
		name string
		make func(f *fixture) RequestInput
		want error
	}{
		{"forged assertion signed by an attacker key under the real kid", func(f *fixture) RequestInput { return f.present(f.claims(), f.evilK, "k1") }, ErrBadSignature},
		{"assertion under an unknown key id", func(f *fixture) RequestInput { return f.present(f.claims(), f.svcK, "nope") }, ErrBadSignature},
		{"expired assertion", func(f *fixture) RequestInput {
			c := f.claims()
			c.IssuedAt, c.Expires = f.now.Add(-20*time.Minute).Unix(), f.now.Add(-15*time.Minute).Unix()
			return f.present(c, f.svcK, "k1")
		}, ErrExpired},
		{"assertion that lives longer than five minutes", func(f *fixture) RequestInput {
			c := f.claims()
			c.Expires = f.now.Add(24 * time.Hour).Unix()
			return f.present(c, f.svcK, "k1")
		}, ErrExpired},
		{"assertion for another Mac", func(f *fixture) RequestInput {
			c := f.claims()
			c.Audience = otherID
			return f.present(c, f.svcK, "k1")
		}, ErrWrongAudience},
		{"another account's assertion", func(f *fixture) RequestInput {
			c := f.claims()
			c.Account = otherID
			return f.present(c, f.svcK, "k1")
		}, ErrWrongAccount},
		{"assertion from another service", func(f *fixture) RequestInput {
			c := f.claims()
			c.Issuer = "https://evil.example.test"
			return f.present(c, f.svcK, "k1")
		}, ErrWrongIssuer},
		{"a different token type (an ID token) in its place", func(f *fixture) RequestInput {
			c := f.claims()
			c.Use = "id_token"
			return f.present(c, f.svcK, "k1")
		}, ErrMalformed},
		{"assertion for a different phone key", func(f *fixture) RequestInput {
			c := f.claims()
			other, _, _ := ed25519.GenerateKey(rand.Reader)
			c.Thumbprint = Thumbprint(other)
			return f.present(c, f.svcK, "k1")
		}, ErrWrongKey},
		{"missing proof of possession", func(f *fixture) RequestInput {
			in := f.present(f.claims(), f.svcK, "k1")
			in.Proof = ""
			return in
		}, ErrBadProof},
		{"proof made by another key", func(f *fixture) RequestInput {
			in := f.present(f.claims(), f.svcK, "k1")
			_, thief, _ := ed25519.GenerateKey(rand.Reader)
			in.Proof = b64.EncodeToString(ed25519.Sign(thief, ProofMessage(in.Nonce, f.claims().Thumbprint, macID, in.EPK)))
			return in
		}, ErrBadProof},
		{"proof over a different nonce", func(f *fixture) RequestInput {
			in := f.present(f.claims(), f.svcK, "k1")
			in.Proof = b64.EncodeToString(ed25519.Sign(f.phone, ProofMessage("not-the-nonce", f.claims().Thumbprint, macID, in.EPK)))
			return in
		}, ErrBadProof},
		{"a nonce the Mac never issued", func(f *fixture) RequestInput {
			in := f.present(f.claims(), f.svcK, "k1")
			in.Nonce = strings.Repeat("0", 32)
			return in
		}, ErrReplayedNonce},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			err := f.submit(c.make(f))
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if len(f.l.Pending()) != 0 {
				t.Fatal("a refused presentation left a card on the Mac")
			}
		})
	}
}

func TestReplayedNonceIsRefused(t *testing.T) {
	f := newFixture(t)
	in := f.present(f.claims(), f.svcK, "k1")
	if err := f.submit(in); err != nil {
		t.Fatal(err)
	}
	if err := f.submit(in); !errors.Is(err, ErrReplayedNonce) {
		t.Fatalf("replay: %v", err)
	}
}

func TestNonceExpires(t *testing.T) {
	f := newFixture(t)
	in := f.present(f.claims(), f.svcK, "k1")
	f.now = f.now.Add(nonceTTL + time.Second)
	c := f.claims()
	_ = c
	if err := f.submit(in); !errors.Is(err, ErrReplayedNonce) {
		t.Fatalf("stale nonce: %v", err)
	}
}

func TestSettingOffOrSignedOutRefusesEverything(t *testing.T) {
	for name, cfg := range map[string]Config{
		"setting off": {Enabled: false, ServiceURL: svc, AccountID: acct, MacDeviceID: macID},
		"signed out":  {Enabled: true},
		"default":     {},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			in := f.present(f.claims(), f.svcK, "k1") // issued while it was on
			f.l.SaveConfig(cfg)
			want := ErrNotEnabled
			if cfg.Enabled {
				want = ErrSignedOut
			}
			if err := f.submit(in); !errors.Is(err, want) {
				t.Fatalf("submit: %v, want %v", err, want)
			}
			if _, _, err := f.l.Challenge(""); !errors.Is(err, want) {
				t.Fatalf("challenge: %v, want %v", err, want)
			}
		})
	}
	t.Run("never configured", func(t *testing.T) {
		dir := t.TempDir()
		l := &Linker{Path: func(n string) string { return filepath.Join(dir, n) }}
		if _, _, err := l.Challenge(""); !errors.Is(err, ErrNotEnabled) {
			t.Fatalf("fresh Mac: %v", err)
		}
	})
}

func TestOwnerDecisionDecidesTheDeviceAndTheScope(t *testing.T) {
	mint := func(name, scope string) (string, string, error) { return "tok-" + scope, name, nil }
	t.Run("allow defaults to read, token once", func(t *testing.T) {
		f := newFixture(t)
		id, secret, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		if _, err := f.l.Decide(id, true, ""); err != nil {
			t.Fatal(err)
		}
		r, err := f.poll(id, secret, mint)
		if err != nil || r.Status != "allowed" || f.open(id, r.SealedToken) != "tok-read" || r.Scope != ScopeRead {
			t.Fatalf("poll = %+v %v", r, err)
		}
		if r, _ := f.poll(id, secret, mint); r.SealedToken != "" || r.Status == "allowed" {
			t.Fatalf("second poll leaked a token: %+v", r)
		}
		data, _ := os.ReadFile(f.l.Path(grantsFile))
		if !strings.Contains(string(data), `"kind":"account-link"`) || !strings.Contains(string(data), `"scope":"read"`) {
			t.Fatalf("grant log = %s", data)
		}
	})
	t.Run("dispatch only when the owner chooses it", func(t *testing.T) {
		f := newFixture(t)
		id, secret, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		f.l.Decide(id, true, ScopeDispatch)
		if r, _ := f.poll(id, secret, mint); r.Scope != ScopeDispatch {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("an invalid scope is refused", func(t *testing.T) {
		f := newFixture(t)
		id, _, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		if _, err := f.l.Decide(id, true, "root"); err == nil {
			t.Fatal("scope root accepted")
		}
	})
	t.Run("deny refuses and mints nothing", func(t *testing.T) {
		f := newFixture(t)
		id, secret, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		f.l.Decide(id, false, "")
		called := false
		r, _ := f.poll(id, secret, func(string, string) (string, string, error) { called = true; return "x", "x", nil })
		if r.Status != "denied" || called {
			t.Fatalf("%+v called=%v", r, called)
		}
	})
	t.Run("timeout refuses", func(t *testing.T) {
		f := newFixture(t)
		id, secret, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		f.now = f.now.Add(requestTTL + time.Second)
		if len(f.l.Pending()) != 0 {
			t.Fatal("expired card still listed")
		}
		if _, err := f.l.Decide(id, true, ""); err == nil {
			t.Fatal("allowed after the timeout")
		}
		if r, _ := f.poll(id, secret, mint); r.Status != "expired" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("turning the setting off after the click still refuses", func(t *testing.T) {
		f := newFixture(t)
		id, secret, _ := f.l.Submit(context.Background(), f.present(f.claims(), f.svcK, "k1"))
		f.l.Decide(id, true, "")
		f.l.SaveConfig(Config{Enabled: false, ServiceURL: svc, AccountID: acct, MacDeviceID: macID})
		called := false
		r, _ := f.poll(id, secret, func(string, string) (string, string, error) { called = true; return "x", "x", nil })
		if r.Status != "denied" || called {
			t.Fatalf("%+v called=%v", r, called)
		}
	})
	t.Run("an unknown poll secret learns nothing", func(t *testing.T) {
		f := newFixture(t)
		if r, _ := f.poll("x", strings.Repeat("a", 64), mint); r.Status != "denied" {
			t.Fatalf("%+v", r)
		}
	})
}

func TestPendingCardsAreCapped(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < maxPending; i++ {
		f.phone = func() ed25519.PrivateKey { _, k, _ := ed25519.GenerateKey(rand.Reader); return k }()
		if err := f.submit(f.present(f.claims(), f.svcK, "k1")); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	f.phone = k
	if err := f.submit(f.present(f.claims(), f.svcK, "k1")); !errors.Is(err, ErrTooManyPending) {
		t.Fatalf("sixth card: %v", err)
	}
}

func TestSameKeyReplacesItsOwnCard(t *testing.T) {
	f := newFixture(t)
	f.submit(f.present(f.claims(), f.svcK, "k1"))
	f.submit(f.present(f.claims(), f.svcK, "k1"))
	if n := len(f.l.Pending()); n != 1 {
		t.Fatalf("%d cards for one key", n)
	}
}

func TestServiceURLMustBeHTTPSOrigin(t *testing.T) {
	f := newFixture(t)
	for _, bad := range []string{"http://account.example.test", "http://127.0.0.1:9", "https://u:p@x.test", "https://x.test/path", "ftp://x.test", "https://x.test?q=1"} {
		if err := f.l.SaveConfig(Config{Enabled: true, ServiceURL: bad, AccountID: acct, MacDeviceID: macID}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestNewerSchemaFilesAreNeverRewritten(t *testing.T) {
	f := newFixture(t)
	os.WriteFile(f.l.Path(configFile), []byte(`{"schema_version":9,"enabled":true}`), 0o600)
	if err := f.l.SaveConfig(Config{}); err == nil {
		t.Fatal("rewrote a newer config")
	}
}

func TestVerifyRejectsAlgNoneAndHMAC(t *testing.T) {
	f := newFixture(t)
	for _, alg := range []string{"none", "HS256"} {
		header, _ := json.Marshal(map[string]string{"alg": alg, "kid": "k1"})
		payload, _ := json.Marshal(f.claims())
		tok := b64.EncodeToString(header) + "." + b64.EncodeToString(payload) + "." + b64.EncodeToString(make([]byte, 64))
		_, err := VerifyAssertion(tok, KeySet{"k1": &f.svcK.PublicKey}, Expect{Issuer: svc, Account: acct, Audience: macID}, f.now)
		if !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v", alg, err)
		}
	}
}
