package main

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/devicelink"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	linkTestService = "https://account.example.test"
	linkTestAccount = "0123456789abcdef0123456789abcdef"
	linkTestMac     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

var linkB64 = base64.RawURLEncoding

type linkRig struct {
	t     *testing.T
	s     *webServer
	svc   *ecdsa.PrivateKey
	phone ed25519.PrivateKey
	eph   *ecdh.PrivateKey // the phone's ephemeral key from the latest request
}

func newLinkRig(t *testing.T) *linkRig {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	rig := &linkRig{t: t, s: newTestWebServer(t)}
	rig.svc, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, rig.phone, _ = ed25519.GenerateKey(rand.Reader)
	rig.s.link = &devicelink.Linker{Path: func(n string) string { return support.Path(n) },
		Keys: func(context.Context, string, string) (devicelink.KeySet, error) {
			return devicelink.KeySet{"k1": &rig.svc.PublicKey}, nil
		}}
	return rig
}

func linkCmd(t *testing.T, args []string, flags map[string]string) (int, string, string) {
	t.Helper()
	cmd := &cobra.Command{}
	for _, b := range []string{"json", "enable", "disable", "sign-out"} {
		cmd.Flags().Bool(b, false, "")
	}
	for _, s := range []string{"scope", "service-url", "account-id", "mac-device-id", "name", "role"} {
		cmd.Flags().String(s, "", "")
	}
	for k, v := range flags {
		cmd.Flags().Set(k, v)
	}
	return attributionCLICapture(t, func() int { return cmdLink(cmd, args) })
}

func (r *linkRig) enable() {
	r.t.Helper()
	if code, _, errOut := linkCmd(r.t, []string{"config"}, map[string]string{"enable": "true", "service-url": linkTestService, "account-id": linkTestAccount, "mac-device-id": linkTestMac}); code != 0 {
		r.t.Fatalf("config: %d %s", code, errOut)
	}
}

func (r *linkRig) post(path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, strings.NewReader(string(raw)))
	req.RemoteAddr = "192.0.2.7:5000"
	w := httptest.NewRecorder()
	r.s.ServeHTTP(w, req)
	return w
}

func linkSign(key *ecdsa.PrivateKey, claims devicelink.Claims) string {
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": "k1", "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	body := linkB64.EncodeToString(header) + "." + linkB64.EncodeToString(payload)
	d := sha256.Sum256([]byte(body))
	rr, ss, _ := ecdsa.Sign(rand.Reader, key, d[:])
	sig := make([]byte, 64)
	rr.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return body + "." + linkB64.EncodeToString(sig)
}

func (r *linkRig) request(signer *ecdsa.PrivateKey, mutate func(*devicelink.Claims)) *httptest.ResponseRecorder {
	r.t.Helper()
	w := r.post("/api/link/challenge", struct{}{})
	var ch contract.LinkChallengeResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ch) != nil || ch.Nonce == "" || ch.Audience != linkTestMac {
		r.t.Fatalf("challenge: %d %s", w.Code, w.Body)
	}
	pub := r.phone.Public().(ed25519.PublicKey)
	now := time.Now()
	c := devicelink.Claims{Schema: 1, Use: devicelink.Use, Issuer: linkTestService, Account: linkTestAccount, Audience: linkTestMac, Device: "d1",
		Thumbprint: devicelink.Thumbprint(pub), Name: "Ada's iPhone", IssuedAt: now.Unix(), Expires: now.Add(5 * time.Minute).Unix(), ID: "j"}
	if mutate != nil {
		mutate(&c)
	}
	r.eph, _ = ecdh.X25519().GenerateKey(rand.Reader)
	epk := linkB64.EncodeToString(r.eph.PublicKey().Bytes())
	proof := ed25519.Sign(r.phone, devicelink.ProofMessage(ch.Nonce, devicelink.Thumbprint(pub), linkTestMac, epk))
	return r.post("/api/link/request", contract.LinkRequest{SchemaVersion: devicelink.WireSchema, Assertion: linkSign(signer, c), PublicKey: linkB64.EncodeToString(pub), Nonce: ch.Nonce, Proof: linkB64.EncodeToString(proof), EPK: epk})
}

// pollReq builds a poll signed by the phone's device key.
func (r *linkRig) pollReq(id, secret string) contract.LinkPollRequest {
	ts := time.Now().Unix()
	return contract.LinkPollRequest{SchemaVersion: devicelink.WireSchema, PollSecret: secret, RequestID: id, Timestamp: ts,
		Signature: linkB64.EncodeToString(ed25519.Sign(r.phone, devicelink.PollMessage(id, ts)))}
}

// token opens a sealed token with the phone's ephemeral key.
func (r *linkRig) token(id, sealed string) string {
	r.t.Helper()
	tok, err := devicelink.OpenToken(r.eph, id, sealed)
	if err != nil {
		r.t.Fatalf("open sealed token: %v", err)
	}
	return tok
}

func TestLinkRoutesAreInertUntilTheOwnerTurnsThemOn(t *testing.T) {
	r := newLinkRig(t)
	for _, p := range []string{"challenge", "request", "poll"} {
		if w := r.post("/api/link/"+p, map[string]string{"poll_secret": "x"}); w.Code != http.StatusForbidden && w.Code != http.StatusBadRequest && w.Code != 200 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := r.post("/api/link/challenge", struct{}{}); w.Code != http.StatusForbidden {
		t.Fatalf("default-off challenge: %d", w.Code)
	}
	r.enable()
	linkCmd(t, []string{"config"}, map[string]string{"sign-out": "true"})
	if w := r.post("/api/link/challenge", struct{}{}); w.Code != http.StatusForbidden {
		t.Fatalf("signed-out challenge: %d", w.Code)
	}
}

func TestLinkFullFlowNeedsTheOwnersClickAndGivesReadByDefault(t *testing.T) {
	r := newLinkRig(t)
	r.enable()
	w := r.request(r.svc, nil)
	var ack contract.LinkRequestResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ack) != nil || ack.PollSecret == "" {
		t.Fatalf("request: %d %s", w.Code, w.Body)
	}
	poll := func() contract.LinkPollResponse {
		var p contract.LinkPollResponse
		json.Unmarshal(r.post("/api/link/poll", r.pollReq(ack.RequestID, ack.PollSecret)).Body.Bytes(), &p)
		return p
	}
	if p := poll(); p.Status != "pending" || p.Token != "" {
		t.Fatalf("before the click: %+v", p)
	}
	if ds, _ := loadDevices(); len(ds.Devices) != 0 {
		t.Fatal("a device exists before the owner clicked")
	}
	code, out, _ := linkCmd(t, []string{"pending"}, map[string]string{"json": "true"})
	var pend struct {
		Requests []struct{ ID, Name, Fingerprint string }
	}
	if code != 0 || json.Unmarshal([]byte(out), &pend) != nil || len(pend.Requests) != 1 || pend.Requests[0].ID != ack.RequestID || pend.Requests[0].Name != "Ada's iPhone" || pend.Requests[0].Fingerprint == "" {
		t.Fatalf("pending: %d %s", code, out)
	}
	if code, _, errOut := linkCmd(t, []string{"allow", ack.RequestID}, nil); code != 0 {
		t.Fatalf("allow: %d %s", code, errOut)
	}
	p := poll()
	if p.Status != "allowed" || p.SealedToken == "" || p.Token != "" || p.Scope != "read" || p.Name != "Ada's iPhone" {
		t.Fatalf("after the click: %+v", p)
	}
	if again := poll(); again.SealedToken != "" {
		t.Fatal("a second poll returned the token again")
	}
	tok := r.token(ack.RequestID, p.SealedToken)
	// The token is a normal read-scoped device: it reads, and cannot dispatch.
	get := httptest.NewRequest("GET", "/api/pair/devices", nil)
	get.RemoteAddr = "192.0.2.7:5000"
	get.Header.Set("Authorization", "Bearer "+tok)
	gw := httptest.NewRecorder()
	r.s.ServeHTTP(gw, get)
	if gw.Code != 200 || !strings.Contains(gw.Body.String(), "Ada's iPhone") {
		t.Fatalf("device read: %d %s", gw.Code, gw.Body)
	}
	del := httptest.NewRequest("POST", "/api/dispatch", strings.NewReader(`{"action":"enqueue","project":"x"}`))
	del.RemoteAddr = "192.0.2.7:5000"
	del.Header.Set("Authorization", "Bearer "+tok)
	dw := httptest.NewRecorder()
	r.s.ServeHTTP(dw, del)
	if dw.Code != http.StatusForbidden {
		t.Fatalf("read-scoped linked device dispatched: %d", dw.Code)
	}
	grants, _ := os.ReadFile(support.Path("device-grants.jsonl"))
	if !strings.Contains(string(grants), "account-link") {
		t.Fatalf("grant not logged: %s", grants)
	}
}

func TestLinkDispatchIsTheOwnersChoiceAndDenyRefuses(t *testing.T) {
	r := newLinkRig(t)
	r.enable()
	var ack contract.LinkRequestResponse
	json.Unmarshal(r.request(r.svc, nil).Body.Bytes(), &ack)
	if code, _, _ := linkCmd(t, []string{"allow", ack.RequestID}, map[string]string{"scope": "dispatch"}); code != 0 {
		t.Fatal("allow dispatch")
	}
	var p contract.LinkPollResponse
	json.Unmarshal(r.post("/api/link/poll", r.pollReq(ack.RequestID, ack.PollSecret)).Body.Bytes(), &p)
	if p.Scope != "dispatch" {
		t.Fatalf("%+v", p)
	}
	json.Unmarshal(r.request(r.svc, func(c *devicelink.Claims) { c.ID = "j2" }).Body.Bytes(), &ack)
	linkCmd(t, []string{"deny", ack.RequestID}, nil)
	p = contract.LinkPollResponse{}
	json.Unmarshal(r.post("/api/link/poll", r.pollReq(ack.RequestID, ack.PollSecret)).Body.Bytes(), &p)
	if p.Status != "denied" || p.SealedToken != "" {
		t.Fatalf("deny: %+v", p)
	}
}

func TestLinkRefusalsOverHTTP(t *testing.T) {
	r := newLinkRig(t)
	r.enable()
	evil, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for name, call := range map[string]func() *httptest.ResponseRecorder{
		"forged": func() *httptest.ResponseRecorder { return r.request(evil, nil) },
		"expired": func() *httptest.ResponseRecorder {
			return r.request(r.svc, func(c *devicelink.Claims) { c.IssuedAt -= 3600; c.Expires -= 3600 })
		},
		"wrong audience": func() *httptest.ResponseRecorder {
			return r.request(r.svc, func(c *devicelink.Claims) { c.Audience = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" })
		},
		"other account": func() *httptest.ResponseRecorder {
			return r.request(r.svc, func(c *devicelink.Claims) { c.Account = "ffffffffffffffffffffffffffffffff" })
		},
	} {
		if w := call(); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "signature") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// A replayed nonce.
	w := r.post("/api/link/challenge", struct{}{})
	var ch contract.LinkChallengeResponse
	json.Unmarshal(w.Body.Bytes(), &ch)
	if w := r.post("/api/link/request", contract.LinkRequest{Nonce: ch.Nonce}); w.Code != http.StatusForbidden {
		t.Fatalf("empty presentation: %d", w.Code)
	}
	if w := r.post("/api/link/request", contract.LinkRequest{Nonce: ch.Nonce}); w.Code != http.StatusForbidden {
		t.Fatalf("replayed nonce: %d", w.Code)
	}
	if p, _, _ := linkCmd(t, []string{"pending"}, map[string]string{"json": "true"}); p != 0 {
		t.Fatal("pending")
	}
	if ds, _ := loadDevices(); len(ds.Devices) != 0 {
		t.Fatal("a refusal created a device")
	}
}

func TestCodePairingStillWorksWithLinkingOnAndOff(t *testing.T) {
	for _, on := range []bool{false, true} {
		r := newLinkRig(t)
		if on {
			r.enable()
		}
		code, err := armPairing("code-phone", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		w := r.post("/api/pair", map[string]string{"code": code, "name": "code-phone"})
		var p contract.PairResponse
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Token == "" || p.Scope != "read" {
			t.Fatalf("linking on=%v: code pairing %d %s", on, w.Code, w.Body)
		}
	}
}

func TestLinkPollWithOnlyTheSecretGetsNothing(t *testing.T) {
	r := newLinkRig(t)
	r.enable()
	var ack contract.LinkRequestResponse
	json.Unmarshal(r.request(r.svc, nil).Body.Bytes(), &ack)
	linkCmd(t, []string{"allow", ack.RequestID}, nil)
	var p contract.LinkPollResponse
	w := r.post("/api/link/poll", map[string]string{"poll_secret": ack.PollSecret})
	json.Unmarshal(w.Body.Bytes(), &p)
	if p.Status == "allowed" || p.SealedToken != "" || strings.Contains(w.Body.String(), "token\":\"") {
		t.Fatalf("secret-only poll: %s", w.Body)
	}
	if ds, _ := loadDevices(); len(ds.Devices) != 0 {
		t.Fatal("a secret-only poll minted a device")
	}
	json.Unmarshal(r.post("/api/link/poll", r.pollReq(ack.RequestID, ack.PollSecret)).Body.Bytes(), &p)
	if p.Status != "allowed" || r.token(ack.RequestID, p.SealedToken) == "" {
		t.Fatalf("signed poll: %+v", p)
	}
}

func TestLinkChallengeCapIsPerAddressWithItsOwnMessage(t *testing.T) {
	r := newLinkRig(t)
	r.enable()
	var last *httptest.ResponseRecorder
	for i := 0; i < 6; i++ {
		last = r.post("/api/link/challenge", struct{}{})
	}
	if last.Code != http.StatusTooManyRequests || strings.Contains(last.Body.String(), "ask the owner") || !strings.Contains(last.Body.String(), "challenges") {
		t.Fatalf("%d %s", last.Code, last.Body)
	}
}

func TestLinkVerbsAreRefusedInsideAnUnattendedRun(t *testing.T) {
	newLinkRig(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		for _, a := range [][]string{{"allow", "abc"}, {"deny", "abc"}, {"config"}, {"keygen"}} {
			if code, _, _ := linkCmd(t, a, map[string]string{"enable": "true"}); code != 2 {
				t.Errorf("%s %v: exit %d, want 2", env, a, code)
			}
		}
		t.Setenv(env, "")
	}
	if code, _, _ := linkCmd(t, []string{"status"}, nil); code != 0 {
		t.Fatal("status is read-only and stays allowed")
	}
}

func TestLinkKeygenIsStableAndProvesPossession(t *testing.T) {
	newLinkRig(t)
	flags := map[string]string{"json": "true", "account-id": linkTestAccount, "name": "Ada's Mac"}
	_, a, _ := linkCmd(t, []string{"keygen"}, flags)
	_, b, _ := linkCmd(t, []string{"keygen"}, flags)
	var ka, kb struct {
		Key struct {
			PublicKey string `json:"public_key"`
			Proof     string `json:"proof"`
		} `json:"key"`
	}
	json.Unmarshal([]byte(a), &ka)
	json.Unmarshal([]byte(b), &kb)
	pub, err := devicelink.ParsePublicKey(ka.Key.PublicKey)
	sig, _ := linkB64.DecodeString(ka.Key.Proof)
	if err != nil || ka.Key.PublicKey != kb.Key.PublicKey || !ed25519.Verify(pub, devicelink.RegisterMessage(linkTestAccount, "mac", "Ada's Mac"), sig) {
		t.Fatalf("keygen: %s / %s", a, b)
	}
	if st, err := os.Stat(support.Path(linkKeyFile)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", st, err)
	}
}
