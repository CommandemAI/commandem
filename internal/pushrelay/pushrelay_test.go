package pushrelay

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const vectorsPath = "../../workers/push-relay/testdata/signing-vectors.json"
const localServer = "../../workers/push-relay/test/local-server.mjs"

type vectorFile struct {
	Vectors []struct {
		Note            string `json:"note"`
		DeviceSecretHex string `json:"device_secret_hex"`
		DeviceID        string `json:"device_id"`
		MacID           string `json:"mac_id"`
		TS              int64  `json:"ts"`
		Nonce           string `json:"nonce"`
		WakeKey         string `json:"wake_key"`
		Canonical       string `json:"canonical"`
		Signature       string `json:"signature"`
	} `json:"vectors"`
}

func TestSharedVectors(t *testing.T) {
	raw, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Vectors) == 0 {
		t.Fatalf("vectors: %v (%d)", err, len(f.Vectors))
	}
	for _, v := range f.Vectors {
		secret, _ := hex.DecodeString(v.DeviceSecretHex)
		if got := DeriveWakeKey(secret, v.MacID); got != v.WakeKey {
			t.Errorf("%s: wake key %s want %s", v.Note, got, v.WakeKey)
		}
		if got := Canonical(v.DeviceID, v.MacID, v.TS, v.Nonce); got != v.Canonical {
			t.Errorf("%s: canonical %q want %q", v.Note, got, v.Canonical)
		}
		got, err := Sign(v.WakeKey, v.DeviceID, v.MacID, v.TS, v.Nonce)
		if err != nil || got != v.Signature {
			t.Errorf("%s: signature %s (%v) want %s", v.Note, got, err, v.Signature)
		}
	}
}

func TestSignRejectsBadKey(t *testing.T) {
	for _, k := range []string{"", "zz", strings.Repeat("ab", 31)} {
		if _, err := Sign(k, "d", "m", 1, "n"); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
}

func goodPairing(url string) Pairing {
	return Pairing{RelayURL: url, DeviceID: "dev-00000001", MacID: "mac-00000001", WakeKey: strings.Repeat("ab", 32)}
}

func TestWakeSendsSignedBodyOnly(t *testing.T) {
	var got struct {
		body map[string]any
		sig  string
		path string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got.body)
		got.sig, got.path = r.Header.Get("X-Signature"), r.URL.Path
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	fixed := time.Unix(1790000000, 0)
	p := goodPairing(srv.URL)
	c := &Client{Now: func() time.Time { return fixed }}
	if err := c.Wake(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if got.path != "/v1/wake" || len(got.body) != 4 {
		t.Fatalf("path %s body %v", got.path, got.body)
	}
	nonce := got.body["nonce"].(string)
	want, _ := Sign(p.WakeKey, p.DeviceID, p.MacID, fixed.Unix(), nonce)
	if got.sig != want {
		t.Fatalf("signature %s want %s", got.sig, want)
	}
	if got.body["device_id"] != p.DeviceID || got.body["mac_id"] != p.MacID || int64(got.body["ts"].(float64)) != fixed.Unix() {
		t.Fatalf("body %v", got.body)
	}
}

func TestWakeNoncesDiffer(t *testing.T) {
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		seen[b["nonce"].(string)] = true
	}))
	defer srv.Close()
	c := &Client{}
	for i := 0; i < 5; i++ {
		if err := c.Wake(context.Background(), goodPairing(srv.URL)); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 5 {
		t.Fatalf("nonces repeated: %d unique", len(seen))
	}
}

func TestWakeErrorsCarryRelayCode(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		gone   bool
		limit  bool
	}{{410, "device_gone", true, false}, {429, "rate_limited", false, true}, {401, "denied", false, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			w.Write([]byte(`{"code":"` + tc.code + `"}`))
		}))
		err := (&Client{}).Wake(context.Background(), goodPairing(srv.URL))
		srv.Close()
		var re *Error
		if !errors.As(err, &re) || re.Status != tc.status || re.Code != tc.code || re.Gone() != tc.gone || re.RateLimited() != tc.limit {
			t.Errorf("status %d: got %v", tc.status, err)
		}
	}
}

func TestWakeRefusesCleartextRemoteAndIncompletePairing(t *testing.T) {
	c := &Client{}
	for _, u := range []string{"http://relay.example.com", "ftp://x", "relay.example.com", ""} {
		p := goodPairing(u)
		if u == "" {
			p.RelayURL = "x"
		}
		if err := c.Wake(context.Background(), p); err == nil {
			t.Errorf("url %q accepted", u)
		}
	}
	p := goodPairing("https://relay.example.com")
	p.WakeKey = ""
	if err := c.Wake(context.Background(), p); err == nil {
		t.Error("incomplete pairing accepted")
	}
}

func TestNotifier(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hits, 1) }))
	defer srv.Close()
	clock := time.Unix(1790000000, 0)
	enabled := true
	n := &Notifier{Enabled: func() bool { return enabled }, Now: func() time.Time { return clock }, MinGap: 10 * time.Second}
	ctx := context.Background()
	p := goodPairing(srv.URL)

	if r := n.WakeForCard(ctx, "card-1", []Pairing{p}); !r[0].Sent || atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("first wake: %+v hits=%d", r, hits)
	}
	// Same card again: one wake per card.
	clock = clock.Add(time.Minute)
	if r := n.WakeForCard(ctx, "card-1", []Pairing{p}); r[0].Sent || r[0].Skipped != "card already woken" {
		t.Fatalf("same card: %+v", r)
	}
	// Another card inside the debounce window is coalesced.
	if r := n.WakeForCard(ctx, "card-2", []Pairing{p}); !r[0].Sent {
		t.Fatalf("card-2 after gap: %+v", r)
	}
	clock = clock.Add(2 * time.Second)
	if r := n.WakeForCard(ctx, "card-3", []Pairing{p}); r[0].Sent || r[0].Skipped != "debounced" {
		t.Fatalf("debounce: %+v", r)
	}
	// Setting off: nothing sent, even for a fresh card.
	enabled = false
	clock = clock.Add(time.Hour)
	before := atomic.LoadInt32(&hits)
	if r := n.WakeForCard(ctx, "card-4", []Pairing{p}); r[0].Sent || r[0].Skipped != "disabled" || atomic.LoadInt32(&hits) != before {
		t.Fatalf("disabled: %+v", r)
	}
	enabled = true
	// A pairing with no relay info is skipped; a ready one still goes.
	r := n.WakeForCard(ctx, "card-5", []Pairing{{DeviceID: "legacy"}, {RelayURL: srv.URL, DeviceID: "dev-00000002", MacID: "mac-00000001", WakeKey: strings.Repeat("cd", 32)}})
	if r[0].Sent || r[0].Skipped != "no relay info" || !r[1].Sent {
		t.Fatalf("mixed pairings: %+v", r)
	}
}

// TestEndToEndAgainstWorker runs the real Worker module (Node, in-memory KV,
// fake APNs) on loopback and drives it with this client.
func TestEndToEndAgainstWorker(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; Worker e2e skipped")
	}
	script, _ := filepath.Abs(localServer)
	cmd := exec.Command(node, script)
	stdin, _ := cmd.StdinPipe() // closing it stops the server
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stdin.Close(); cmd.Wait() }()
	line := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			if u, ok := strings.CutPrefix(sc.Text(), "LISTENING "); ok {
				line <- u
				return
			}
		}
		close(line)
	}()
	var base string
	select {
	case base = <-line:
	case <-time.After(60 * time.Second):
		t.Fatal("worker did not start")
	}
	if base == "" {
		t.Fatal("worker exited early")
	}

	post := func(path, auth string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(string(b)))
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		json.NewDecoder(resp.Body).Decode(&m)
		return resp.StatusCode, m
	}
	// Phone side: register, derive the wake key, register this Mac.
	token := strings.Repeat("ab", 32)
	st, reg := post("/v1/devices", "", map[string]string{"platform": "ios", "push_token": token, "app_id": "ai.commandem"})
	if st != 201 {
		t.Fatalf("register: %d %v", st, reg)
	}
	deviceID, secret := reg["device_id"].(string), reg["device_secret"].(string)
	const macID = "mac-e2e-00001"
	// device_secret is base64url; the phone derives from its raw bytes.
	raw, err := decodeB64URL(secret)
	if err != nil {
		t.Fatal(err)
	}
	wakeKey := DeriveWakeKey(raw, macID)
	if st, m := post("/v1/devices/"+deviceID+"/macs", secret, map[string]string{"mac_id": macID, "wake_key": wakeKey}); st != 201 {
		t.Fatalf("add mac: %d %v", st, m)
	}
	p := Pairing{RelayURL: base, DeviceID: deviceID, MacID: macID, WakeKey: wakeKey}
	if err := (&Client{}).Wake(context.Background(), p); err != nil {
		t.Fatalf("wake: %v", err)
	}
	// Control: a wrong key must be refused by the same Worker (the check can fail).
	bad := p
	bad.WakeKey = strings.Repeat("00", 32)
	var re *Error
	if err := (&Client{}).Wake(context.Background(), bad); !errors.As(err, &re) || re.Status != 401 {
		t.Fatalf("bad key wake: %v", err)
	}
	// The fake APNs saw exactly one request, with the right topic and no content.
	resp, err := http.Get(base + "/__test/requests")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var reqs []struct {
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	json.NewDecoder(resp.Body).Decode(&reqs)
	if len(reqs) != 1 || reqs[0].Path != "/3/device/"+token || reqs[0].Headers["apns-topic"] != "ai.commandem" || reqs[0].Headers["apns-push-type"] != "background" {
		t.Fatalf("apns requests: %+v", reqs)
	}
	if reqs[0].Body != `{"aps":{"content-available":1},"m":"`+macID+`"}` {
		t.Fatalf("apns body: %s", reqs[0].Body)
	}
}

func decodeB64URL(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
