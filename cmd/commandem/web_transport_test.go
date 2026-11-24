package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/tlscert"
	"github.com/CommandemAI/commandem/internal/webtransport"
)

const tlsTestToken = "0123456789abcdef0123456789abcdef"

// isolateWebTransport gives a test a private support directory and a fixed,
// offline view of the network: a LAN address plus Tailscale on a tunnel.
func isolateWebTransport(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home+"/support")
	t.Setenv("COMMANDEM_SUPPORT_DIR", home+"/support")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	oldList, oldName := webInterfaceLister, webTailscaleDNSName
	webInterfaceLister = func() ([]webtransport.Interface, error) {
		return []webtransport.Interface{
			{Name: "en0", Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.10")}},
			{Name: "utun4", PointToPoint: true, Addrs: []netip.Addr{netip.MustParseAddr("100.101.102.103")}},
		}, nil
	}
	webTailscaleDNSName = func() string { return "studio.tail1234.ts.net" }
	t.Cleanup(func() { webInterfaceLister, webTailscaleDNSName = oldList, oldName })
}

// startTLSWeb runs the real web server through serveWebTransportOn on a
// loopback port and returns its host:port.
func startTLSWeb(t *testing.T) string {
	t.Helper()
	srv, err := buildWebServer("127.0.0.1:0", tlsTestToken, "/nonexistent", time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- serveWebTransportOn(srv, ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-done
	})
	// The certificate is created inside the serve call; wait for the port
	// to answer a handshake before the test proceeds.
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		if err == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never answered a TLS handshake: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ln.Addr().String()
}

func runCapturingStdout(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := fn()
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	return rc, string(out)
}

func pairCmd(url string, web, plainHTTP bool) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", url, "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Bool("show-url", false, "")
	cmd.Flags().String("scope", "", "")
	cmd.Flags().Bool("web", web, "")
	cmd.Flags().Bool("http", plainHTTP, "")
	return cmd
}

func TestWebTLSHandshakeServesThePersistedPin(t *testing.T) {
	isolateWebTransport(t)
	addr := startTLSWeb(t)

	persisted, err := webCertStore().Load()
	if err != nil {
		t.Fatalf("no certificate persisted by the server: %v", err)
	}
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	served := tlscert.Pin(conn.ConnectionState().PeerCertificates[0])
	_ = conn.Close()
	if served != persisted.Pin() {
		t.Fatalf("served pin %q != persisted pin %q", served, persisted.Pin())
	}
	// The certificate names the machine's Tailscale address and name.
	for _, h := range []string{"localhost", "100.101.102.103", "studio.tail1234.ts.net"} {
		if err := persisted.Leaf.VerifyHostname(h); err != nil {
			t.Errorf("certificate does not cover %s: %v", h, err)
		}
	}

	cfg, err := tlscert.ClientConfig(persisted.Pin())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 5 * time.Second}
	resp, err := client.Get("https://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("pinned GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("https /healthz = %d, want 204", resp.StatusCode)
	}

	// Loopback plain HTTP on the same port still works (the Mac app's own
	// health probe uses it).
	resp, err = (&http.Client{Timeout: 5 * time.Second}).Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("loopback http GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("loopback http /healthz = %d, want 204", resp.StatusCode)
	}
}

// The real web handler behind the gate: a plain-HTTP request from a LAN
// address is refused before the application sees it, even with a valid
// token, and the same request over Tailscale or loopback is served.
func TestWebRefusesPlainHTTPFromNonLoopbackNonTailscale(t *testing.T) {
	isolateWebTransport(t)
	srv, err := buildWebServer("127.0.0.1:0", tlsTestToken, "/nonexistent", time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	h := webtransport.NewGate(webInterfaceLister).Handler(srv.Handler)
	do := func(local, remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://studio.local:7375/healthz", nil)
		r.Header.Set("Authorization", "Bearer "+tlsTestToken)
		r.RemoteAddr = remote
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey,
			net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(local)))))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for _, c := range []struct{ name, local, remote string }{
		{"lan", "192.168.1.10:7375", "192.168.1.20:50000"},
		{"public", "192.168.1.10:7375", "203.0.113.7:50000"},
		{"lan peer aimed at the tailscale address", "100.101.102.103:7375", "192.168.1.20:50000"},
	} {
		rec := do(c.local, c.remote)
		if rec.Code != http.StatusUpgradeRequired {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, http.StatusUpgradeRequired)
		}
		if body := rec.Body.String(); !strings.Contains(body, "plain HTTP is refused") || !strings.Contains(body, "https://studio.local:7375") {
			t.Errorf("%s: refusal is not clear: %q", c.name, body)
		}
	}
	for _, c := range []struct{ name, local, remote string }{
		{"loopback", "127.0.0.1:7375", "127.0.0.1:50000"},
		{"tailscale", "100.101.102.103:7375", "100.90.1.2:50000"},
	} {
		if rec := do(c.local, c.remote); rec.Code != http.StatusNoContent {
			t.Errorf("%s: status = %d, want 204 (%s)", c.name, rec.Code, rec.Body.String())
		}
	}
}

func TestPairPayloadCarriesHTTPSURLAndPin(t *testing.T) {
	isolateWebTransport(t)
	addr := startTLSWeb(t)
	persisted, err := webCertStore().Load()
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + addr

	rc, out := runCapturingStdout(t, func() int { return cmdPair(pairCmd(url, false, false), nil) })
	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	code, _ := m["code"].(string)
	if got, want := m["payload"], "commandem://pair?u="+url+"&c="+code+"&pin="+persisted.Pin(); got != want {
		t.Errorf("payload = %v\n   want %v", got, want)
	}
	if m["pin"] != persisted.Pin() {
		t.Errorf("pin = %v, want %v", m["pin"], persisted.Pin())
	}
	if m["url"] != url {
		t.Errorf("url = %v, want %v", m["url"], url)
	}
	// The pin survives a query split on & and = (how the Android client
	// reads the payload) with no escaping.
	if pin, _ := m["pin"].(string); strings.ContainsAny(strings.TrimPrefix(pin, "sha256/"), "+/=&% ") {
		t.Errorf("pin %q is not URL-safe", pin)
	}

	rc, out = runCapturingStdout(t, func() int { return cmdPair(pairCmd(url, true, false), nil) })
	if rc != 0 {
		t.Fatalf("cmdPair --web rc = %d, out = %s", rc, out)
	}
	m = map[string]any{}
	_ = json.Unmarshal([]byte(out), &m)
	code, _ = m["code"].(string)
	if got, want := m["payload"], url+"/pair?c="+code+"&pin="+persisted.Pin(); got != want {
		t.Errorf("--web payload = %v\n         want %v", got, want)
	}
}

// A plain-HTTP URL cannot be pinned, so its payload is exactly the old one.
func TestPairPayloadOverPlainHTTPHasNoPin(t *testing.T) {
	isolateWebTransport(t)
	addr := startTLSWeb(t)
	url := "http://" + addr
	rc, out := runCapturingStdout(t, func() int { return cmdPair(pairCmd(url, false, false), nil) })
	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(out), &m)
	code, _ := m["code"].(string)
	if got, want := m["payload"], "commandem://pair?u="+url+"&c="+code; got != want {
		t.Errorf("payload = %v, want %v", got, want)
	}
	if _, ok := m["pin"]; ok {
		t.Errorf("a plain-HTTP pairing carries a pin: %v", m["pin"])
	}
}

// An https:// URL fronted by someone else's certificate (Tailscale serve, a
// reverse proxy) is checked with ordinary trust and carries no pin, so the
// device does not pin a key the front does not present.
func TestPairThroughAForeignHTTPSFrontOmitsThePin(t *testing.T) {
	isolateWebTransport(t)
	_ = startTLSWeb(t) // this Mac has its own certificate
	front := httptest.NewTLSServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer front.Close()
	old := pairSystemClient
	pairSystemClient = front.Client()
	defer func() { pairSystemClient = old }()

	rc, out := runCapturingStdout(t, func() int { return cmdPair(pairCmd(front.URL, false, false), nil) })
	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(out), &m)
	if _, ok := m["pin"]; ok {
		t.Errorf("pin = %v for a server that presents a different key", m["pin"])
	}
	if pl, _ := m["payload"].(string); strings.Contains(pl, "pin=") {
		t.Errorf("payload %q carries a pin", pl)
	}
}

func TestPairDefaultURLIsHTTPSAndHTTPFlagIsTheTailscaleBridge(t *testing.T) {
	isolateWebTransport(t)
	show := func(plainHTTP bool) string {
		cmd := pairCmd("", false, plainHTTP)
		_ = cmd.Flags().Set("show-url", "true")
		rc, out := runCapturingStdout(t, func() int { return cmdPair(cmd, nil) })
		if rc != 0 {
			t.Fatalf("pair --show-url rc = %d", rc)
		}
		return strings.TrimSpace(out)
	}
	if got, want := show(false), "https://studio.tail1234.ts.net:7375"; got != want {
		t.Errorf("default URL = %q, want %q", got, want)
	}
	// Plain HTTP goes by literal Tailscale address: the phone refuses
	// http:// to any name, MagicDNS included.
	if got, want := show(true), "http://100.101.102.103:7375"; got != want {
		t.Errorf("--http URL = %q, want %q", got, want)
	}
}

func TestWebRotateCertChangesThePin(t *testing.T) {
	isolateWebTransport(t)
	before, err := webCertStore().LoadOrCreate(webCertHosts())
	if err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.Flags().Bool("rotate-cert", true, "")
	cmd.Flags().Bool("yes", true, "")
	rc, out := runCapturingStdout(t, func() int { return cmdWeb(cmd, nil) })
	if rc != 0 {
		t.Fatalf("web --rotate-cert --yes rc = %d", rc)
	}
	after, err := webCertStore().Load()
	if err != nil {
		t.Fatal(err)
	}
	if after.Pin() == before.Pin() {
		t.Fatalf("pin unchanged after --rotate-cert: %s", after.Pin())
	}
	if strings.TrimSpace(out) != after.Pin() {
		t.Errorf("stdout = %q, want the new pin %q", out, after.Pin())
	}

	// Refused inside an unattended agent run: it would unpair every device.
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if rc, _ := runCapturingStdout(t, func() int { return cmdWeb(cmd, nil) }); rc == 0 {
		t.Errorf("--rotate-cert ran inside an agent run")
	}
	still, _ := webCertStore().Load()
	if still == nil || still.Pin() != after.Pin() {
		t.Errorf("the refused rotation changed the certificate")
	}
}
