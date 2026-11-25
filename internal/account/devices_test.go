package account

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/devicelink"
)

type devKey struct {
	priv ed25519.PrivateKey
	pub  string
}

func newDevKey() devKey {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return devKey{priv: priv, pub: b64.EncodeToString(pub)}
}

func (e *env) registerBody(u *user, k devKey, role, name string) string {
	proof := ed25519.Sign(k.priv, devicelink.RegisterMessage(u.id, role, name))
	return fmt.Sprintf(`{"role":%q,"name":%q,"public_key":%q,"proof":%q}`, role, name, k.pub, b64.EncodeToString(proof))
}

func (e *env) register(u *user, k devKey, role, name string) string {
	e.t.Helper()
	code, out := e.api(u, "POST", "/v1/devices", e.registerBody(u, k, role, name))
	if code != http.StatusCreated {
		e.t.Fatalf("register %s: %d %s", role, code, out)
	}
	return field[deviceView](e.t, out, "device").ID
}

func (e *env) mint(u *user, phoneID, audience string) (int, string) {
	code, out := e.api(u, "POST", "/v1/devices/"+phoneID+"/assertion", fmt.Sprintf(`{"audience":%q}`, audience))
	var tok string
	json.Unmarshal(out["assertion"], &tok)
	return code, tok
}

func TestDeviceRegistrationChecks(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	k := newDevKey()
	for name, body := range map[string]string{
		"bad role":           e.registerBody(u, k, "tablet", "iPad"),
		"empty name":         e.registerBody(u, k, "phone", " "),
		"bidi override":      e.registerBody(u, k, "phone", "ada‮evil"),
		"over long name":     e.registerBody(u, k, "phone", strings.Repeat("a", 41)),
		"short key":          `{"role":"phone","name":"x","public_key":"AAAA","proof":"AAAA"}`,
		"unknown field":      `{"role":"phone","name":"x","public_key":"` + k.pub + `","proof":"","extra":1}`,
		"missing proof":      `{"role":"phone","name":"x","public_key":"` + k.pub + `"}`,
		"proof for a name":   strings.Replace(e.registerBody(u, k, "phone", "Ada"), `"name":"Ada"`, `"name":"Eve"`, 1),
		"proof for a role":   strings.Replace(e.registerBody(u, k, "phone", "Ada"), `"role":"phone"`, `"role":"mac"`, 1),
		"someone else's key": fmt.Sprintf(`{"role":"phone","name":"Ada","public_key":%q,"proof":%q}`, k.pub, b64.EncodeToString(ed25519.Sign(newDevKey().priv, devicelink.RegisterMessage(u.id, "phone", "Ada")))),
	} {
		if code, _ := e.api(u, "POST", "/v1/devices", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code, _ := e.api(nil, "POST", "/v1/devices", e.registerBody(u, k, "phone", "Ada")); code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", code)
	}
}

func TestDeviceListRevokeAndCap(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	k := newDevKey()
	id := e.register(u, k, "phone", "Ada's iPhone")
	// The same key again is the same device, not a second one.
	if again := e.register(u, k, "phone", "Ada's iPhone"); again != id {
		t.Fatalf("re-registration made a new device: %s vs %s", again, id)
	}
	code, out := e.api(u, "GET", "/v1/devices", "")
	devs := field[[]deviceView](t, out, "devices")
	if code != 200 || len(devs) != 1 || devs[0].Thumbprint == "" || strings.Contains(string(out["devices"]), "session") || strings.Contains(string(out["devices"]), k.pub) {
		t.Fatalf("list = %d %s", code, out["devices"])
	}
	// The same key as a different role is refused.
	if code, _ := e.api(u, "POST", "/v1/devices", e.registerBody(u, k, "mac", "Ada's iPhone")); code != http.StatusConflict {
		t.Fatalf("role switch: %d", code)
	}
	for i := 1; i < maxDevices; i++ {
		e.register(u, newDevKey(), "phone", fmt.Sprintf("p%d", i))
	}
	if code, _ := e.api(u, "POST", "/v1/devices", e.registerBody(u, newDevKey(), "phone", "one too many")); code != http.StatusConflict {
		t.Fatalf("cap: %d", code)
	}
	if code, _ := e.api(u, "DELETE", "/v1/devices/"+id, ""); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ := e.api(u, "DELETE", "/v1/devices/"+id, ""); code != http.StatusNotFound {
		t.Fatalf("revoke twice: %d", code)
	}
	// Another account cannot see or revoke it.
	other := e.signIn(ProviderGoogle, mallory)
	id2 := e.register(other, newDevKey(), "phone", "Mallory")
	if code, _ := e.api(u, "DELETE", "/v1/devices/"+id2, ""); code != http.StatusNotFound {
		t.Fatalf("cross-account revoke: %d", code)
	}
}

func TestAssertionMintingRules(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	phone := e.register(u, newDevKey(), "phone", "Ada's iPhone")
	mac := e.register(u, newDevKey(), "mac", "Ada's Mac")
	if code, tok := e.mint(u, phone, mac); code != 200 || tok == "" {
		t.Fatalf("mint: %d", code)
	}
	if code, _ := e.mint(u, phone, phone); code != http.StatusBadRequest {
		t.Fatalf("audience that is not a Mac: %d", code)
	}
	secondPhone := e.register(u, newDevKey(), "phone", "Ada's iPad")
	if code, _ := e.mint(u, phone, secondPhone); code != http.StatusBadRequest {
		t.Fatalf("another phone as the audience: %d", code)
	}
	if code, _ := e.mint(u, mac, mac); code != http.StatusNotFound {
		t.Fatalf("a Mac cannot be the subject: %d", code)
	}
	if code, _ := e.mint(u, phone, strings.Repeat("c", 32)); code != http.StatusBadRequest {
		t.Fatalf("unknown audience: %d", code)
	}
	// Another account cannot mint for this account's phone, nor address this account's Mac.
	m := e.signIn(ProviderGoogle, mallory)
	if code, _ := e.mint(m, phone, mac); code != http.StatusNotFound {
		t.Fatalf("another account minting for my phone: %d", code)
	}
	myPhone := e.register(m, newDevKey(), "phone", "Mallory phone")
	if code, _ := e.mint(m, myPhone, mac); code != http.StatusBadRequest {
		t.Fatalf("another account addressing my Mac: %d", code)
	}
	// Another sign-in of the same account cannot mint for a key it did not register.
	second := e.signIn(ProviderGoogle, ada)
	if code, _ := e.mint(second, phone, mac); code != http.StatusForbidden {
		t.Fatalf("second session: %d", code)
	}
	// A revoked device cannot mint.
	e.api(u, "DELETE", "/v1/devices/"+phone, "")
	if code, _ := e.mint(u, phone, mac); code != http.StatusNotFound {
		t.Fatalf("revoked: %d", code)
	}
}

func TestAssertionMintingIsRateLimited(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.AccountRate = 1000; c.IPRate = 1000 })
	u := e.signIn(ProviderGoogle, ada)
	phone := e.register(u, newDevKey(), "phone", "p")
	mac := e.register(u, newDevKey(), "mac", "m")
	got429 := false
	for i := 0; i < mintsPerMinute+3; i++ {
		if code, _ := e.mint(u, phone, mac); code == http.StatusTooManyRequests {
			got429 = true
		}
	}
	if !got429 {
		t.Fatal("no limit on minting")
	}
}

func TestAssertionIsShortLivedAndPublishedKeysVerifyIt(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	pk := newDevKey()
	phone := e.register(u, pk, "phone", "Ada's iPhone")
	mac := e.register(u, newDevKey(), "mac", "Ada's Mac")
	_, tok := e.mint(u, phone, mac)
	w := e.do(call{method: "GET", path: "/v1/device-assertion/jwks"})
	keys, err := devicelink.ParseJWKS(w.Body.Bytes())
	if w.Code != 200 || err != nil || len(keys) == 0 {
		t.Fatalf("jwks: %d %v", w.Code, err)
	}
	want := devicelink.Expect{Issuer: testOrigin, Account: u.id, Audience: mac}
	c, err := devicelink.VerifyAssertion(tok, keys, want, e.clock.Now())
	if err != nil || c.Thumbprint == "" || c.Device != phone || c.Name != "Ada's iPhone" || c.Expires-c.IssuedAt != int64(devicelink.AssertionTTL.Seconds()) {
		t.Fatalf("claims = %+v err = %v", c, err)
	}
	if _, err := devicelink.VerifyAssertion(tok, keys, want, e.clock.Now().Add(7*time.Minute)); !errors.Is(err, devicelink.ErrExpired) {
		t.Fatalf("after six minutes: %v", err)
	}
	// The issuer's ID tokens are not device assertions: the same keys sign
	// both, so the use claim is what keeps them apart.
	if strings.Count(tok, ".") != 2 {
		t.Fatal("not a compact token")
	}
}

// TestEndToEndLinkOnTheMac drives the real service and the Mac's linker
// together: the service mints, the Mac verifies against the published keys.
func TestEndToEndLinkOnTheMac(t *testing.T) {
	e := newEnv(t)
	owner := e.signIn(ProviderGoogle, ada)
	mac := e.register(owner, newDevKey(), "mac", "Ada's Mac")
	pk := newDevKey()
	phone := e.register(owner, pk, "phone", "Ada's iPhone")
	dir := t.TempDir()
	linker := &devicelink.Linker{Path: func(n string) string { return filepath.Join(dir, n) }, Now: e.clock.Now,
		Keys: func(ctx context.Context, svc, kid string) (devicelink.KeySet, error) {
			w := e.do(call{method: "GET", path: "/v1/device-assertion/jwks"})
			return devicelink.ParseJWKS(w.Body.Bytes())
		}}
	if err := linker.SaveConfig(devicelink.Config{Enabled: true, ServiceURL: testOrigin, AccountID: owner.id, MacDeviceID: mac}); err != nil {
		t.Fatal(err)
	}
	present := func(assertion string, k devKey) devicelink.RequestInput {
		nonce, _, err := linker.Challenge("")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := b64.DecodeString(k.pub)
		eph, _ := ecdh.X25519().GenerateKey(rand.Reader)
		epk := b64.EncodeToString(eph.PublicKey().Bytes())
		proof := ed25519.Sign(k.priv, devicelink.ProofMessage(nonce, devicelink.Thumbprint(raw), mac, epk))
		return devicelink.RequestInput{Assertion: assertion, PublicKey: k.pub, Nonce: nonce, Proof: b64.EncodeToString(proof), EPK: epk}
	}
	_, tok := e.mint(owner, phone, mac)
	if _, _, err := linker.Submit(context.Background(), present(tok, pk)); err != nil {
		t.Fatalf("same-account phone: %v", err)
	}
	// Another account's phone, with its own genuine assertion, is refused.
	other := e.signIn(ProviderGoogle, mallory)
	otherMac := e.register(other, newDevKey(), "mac", "Mallory's Mac")
	ok := newDevKey()
	otherPhone := e.register(other, ok, "phone", "Mallory phone")
	_, otherTok := e.mint(other, otherPhone, otherMac)
	if _, _, err := linker.Submit(context.Background(), present(otherTok, ok)); err == nil {
		t.Fatal("another account's phone was accepted")
	}
	// A genuine assertion with its signature tampered is refused.
	forged := tok[:len(tok)-4] + "AAAA"
	if _, _, err := linker.Submit(context.Background(), present(forged, pk)); !errors.Is(err, devicelink.ErrBadSignature) {
		t.Fatalf("tampered: %v", err)
	}
}

func TestAccountDeletionRemovesDeviceKeys(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	e.register(u, newDevKey(), "phone", "p")
	if code, _ := e.api(u, "POST", "/v1/account/delete", `{"confirm":"delete"}`); code != http.StatusNoContent && code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := e.api(u, "GET", "/v1/devices", ""); code != http.StatusUnauthorized {
		t.Fatalf("after delete: %d", code)
	}
}
