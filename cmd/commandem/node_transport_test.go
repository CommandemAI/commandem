package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/tlscert"
)

// startNode runs runNodeServe on a loopback port and returns its address.
func startNode(t *testing.T, nt nodeTransport) string {
	t.Helper()
	isolateWebTransport(t)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var swapped atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- runNodeServe(ctx, srv, ln, nt, func(c context.Context) error { <-c.Done(); return nil }, &swapped)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return ln.Addr().String()
}

func waitHandshake(t *testing.T, addr string, cfg *tls.Config) error {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := tls.Dial("tcp", addr, cfg)
		if err == nil {
			_ = c.Close()
			return nil
		}
		if time.Now().After(deadline) || errors.Is(err, tlscert.ErrPinMismatch) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Trigger: KI-040, the node served plain HTTP only. Red before the change: a
// TLS handshake against the plain listener fails.
func TestNodeServesHTTPSWithThePersistedPin(t *testing.T) {
	addr := startNode(t, nodeTransport{})
	id, err := webCertStore().Load()
	for i := 0; err != nil && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
		id, err = webCertStore().Load()
	}
	if err != nil {
		t.Fatal(err)
	}
	good, _ := tlscert.ClientConfig(id.Pin())
	if err := waitHandshake(t, addr, good); err != nil {
		t.Fatalf("handshake with the persisted pin: %v", err)
	}
	// Planted-bug control: a second identity's pin must be refused.
	other := tlscert.Store{Dir: t.TempDir()}
	oid, err := other.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := tlscert.ClientConfig(oid.Pin())
	if _, err := tls.Dial("tcp", addr, bad); !errors.Is(err, tlscert.ErrPinMismatch) {
		t.Errorf("a different pin was accepted or failed oddly: %v", err)
	}
}

func gateRequest(h http.Handler, local, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://node.example/api/health", nil)
	req.RemoteAddr = remote
	la, _ := net.ResolveTCPAddr("tcp", local)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(la)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
}

func TestNodeRefusesPlainHTTPFromNonLoopback(t *testing.T) {
	isolateWebTransport(t)
	h := nodeTransport{}.gate().Handler(okHandler())
	rec := gateRequest(h, "10.0.0.5:7375", "192.168.1.50:51000")
	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("LAN peer got %d, want 426", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "this Mac") || strings.Contains(body, "Commandem app") || !strings.Contains(body, "this node") {
		t.Errorf("426 body is worded for a Mac: %q", body)
	}
	if rec := gateRequest(h, "127.0.0.1:7375", "127.0.0.1:51000"); rec.Code != 200 {
		t.Errorf("loopback got %d, want 200", rec.Code)
	}
	if rec := gateRequest(h, "100.101.102.103:7375", "100.64.0.9:51000"); rec.Code != 200 {
		t.Errorf("tailscale peer on the tailscale address got %d, want 200", rec.Code)
	}
}

func TestNodeBehindProxyAcceptsOnlyTrustedPeers(t *testing.T) {
	isolateWebTransport(t)
	px, err := parseTrustedProxies("172.16.0.0/12, 10.9.9.9")
	if err != nil {
		t.Fatal(err)
	}
	h := nodeTransport{behindProxy: true, proxies: px}.gate().Handler(okHandler())
	for _, c := range []struct {
		remote string
		want   int
	}{
		{"172.17.0.1:4000", 200}, {"10.9.9.9:4000", 200}, {"172.32.0.1:4000", 426}, {"192.168.1.50:4000", 426},
	} {
		if rec := gateRequest(h, "172.17.0.2:7375", c.remote); rec.Code != c.want {
			t.Errorf("peer %s got %d, want %d", c.remote, rec.Code, c.want)
		}
	}
	if _, err := parseTrustedProxies("not-an-address"); err == nil {
		t.Error("a malformed proxy was accepted")
	}
	_ = netip.Prefix{}
}

func TestNodeTransportFlagsNeedBehindProxy(t *testing.T) {
	cmd, _, _ := newRootCmd().Find([]string{"node"})
	_ = cmd.Flags().Set("trusted-proxies", "172.16.0.0/12")
	if _, err := nodeTransportFromCmd(cmd); err == nil {
		t.Error("--trusted-proxies without --behind-proxy was accepted")
	}
	_ = cmd.Flags().Set("behind-proxy", "true")
	nt, err := nodeTransportFromCmd(cmd)
	if err != nil || len(nt.proxies) != 1 {
		t.Errorf("flags not read: %v %+v", err, nt)
	}
}

func TestNodeRefusesWideBindWithoutTLS(t *testing.T) {
	t.Setenv("COMMANDEM_NODE_BEHIND_PROXY", "")
	cmd, _, _ := newRootCmd().Find([]string{"node"})
	_ = cmd.Flags().Set("listen", "0.0.0.0:7375")
	_ = cmd.Flags().Set("no-tls", "true")
	if code := cmdNode(cmd, nil); code != 2 {
		t.Fatalf("wide bind with --no-tls exited %d, want 2", code)
	}
	// Controls: each of these must pass the check.
	for _, c := range []struct {
		name   string
		listen string
		nt     nodeTransport
	}{
		{"https on a wide bind", "0.0.0.0:7375", nodeTransport{}},
		{"declared proxy", "0.0.0.0:7375", nodeTransport{noTLS: true, behindProxy: true}},
		{"loopback", "127.0.0.1:7375", nodeTransport{noTLS: true}},
		{"tailnet address", "100.101.102.103:7375", nodeTransport{noTLS: true}},
	} {
		if err := c.nt.validate(c.listen); err != nil {
			t.Errorf("%s refused: %v", c.name, err)
		}
	}
}

func writeCertPair(t *testing.T, dir string, keyMode os.FileMode) (certPath, keyPath string, leaf *x509.Certificate) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "node.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	certPath, keyPath = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	_ = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), keyMode)
	_ = os.Chmod(keyPath, keyMode)
	leaf, _ = x509.ParseCertificate(der)
	return
}

func TestNodeUserCertificateAndKeyPermissions(t *testing.T) {
	dir := t.TempDir()
	cert, key, leaf := writeCertPair(t, dir, 0o644)
	nt := nodeTransport{tlsCert: cert, tlsKey: key}
	if err := nt.validate("127.0.0.1:7375"); err == nil || !strings.Contains(err.Error(), "0600") {
		t.Fatalf("a world-readable key was accepted: %v", err)
	}
	if err := (nodeTransport{tlsCert: cert}).validate("127.0.0.1:7375"); err == nil {
		t.Error("--tls-cert without --tls-key was accepted")
	}
	if err := (nodeTransport{tlsCert: cert, tlsKey: key, noTLS: true}).validate("127.0.0.1:7375"); err == nil {
		t.Error("two transports were accepted")
	}
	_ = os.Chmod(key, 0o600)
	if err := nt.validate("127.0.0.1:7375"); err != nil {
		t.Fatalf("a private key was refused: %v", err)
	}
	addr := startNode(t, nt)
	cfg, _ := tlscert.ClientConfig(tlscert.Pin(leaf))
	if err := waitHandshake(t, addr, cfg); err != nil {
		t.Fatalf("the node did not present the supplied certificate: %v", err)
	}
}

// ACME: a stub directory stands in for the certificate authority; nothing
// leaves the machine. The stub cannot issue, so these checks cover what the
// node controls: which names may trigger a request, the challenge protocol on
// the port, and the private cache.
func TestNodeACMEUsesTheDirectoryOnlyForItsDomain(t *testing.T) {
	isolateWebTransport(t)
	var hits atomic.Int32
	ca := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "stub authority does not issue", http.StatusInternalServerError)
	}))
	defer ca.Close()
	cache := filepath.Join(t.TempDir(), "acme")
	nt := nodeTransport{acmeDomain: "node.example.test", acmeCache: cache, acmeDirectory: ca.URL}
	addr := startNode(t, nt)

	// The cache exists and is private.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if fi, err := os.Stat(cache); err == nil {
			if fi.Mode().Perm() != 0o700 {
				t.Fatalf("cache mode %v, want 0700", fi.Mode().Perm())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cache directory never created")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A name that is not the configured domain never reaches the authority.
	_, err := tls.Dial("tcp", addr, &tls.Config{ServerName: "evil.example.test", InsecureSkipVerify: true})
	if err == nil || hits.Load() != 0 {
		t.Fatalf("a foreign name was served or contacted the authority (err=%v hits=%d)", err, hits.Load())
	}
	// The configured name does ask the authority (planted-bug control: an
	// open host policy would also pass the first check but this proves the
	// wiring reaches the directory at all).
	// autocert retries a failing authority, so bound the handshake.
	_, err = tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", addr, &tls.Config{ServerName: "node.example.test", InsecureSkipVerify: true})
	if err == nil {
		t.Fatal("the stub authority cannot have issued a certificate")
	}
	if hits.Load() == 0 {
		t.Error("the configured domain never reached the certificate authority")
	}
	// The TLS-ALPN-01 protocol is offered.
	cfg, _, err := nt.tlsConfig()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range cfg.NextProtos {
		found = found || p == "acme-tls/1"
	}
	if !found {
		t.Errorf("acme-tls/1 not offered: %v", cfg.NextProtos)
	}
}

func TestNodeACMEDefaultCacheIsUnderSupport(t *testing.T) {
	isolateWebTransport(t)
	if _, err := (nodeTransport{acmeDomain: "n.example.test"}).acmeManager(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), "acme"))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("default cache missing or not 0700: %v %v", err, fi)
	}
}

func TestPairOnNodeNeedsURL(t *testing.T) {
	isolateWebTransport(t)
	old := pairGOOS
	t.Cleanup(func() { pairGOOS = old })
	pairGOOS = "linux"
	t.Setenv("COMMANDEM_NODE_PUBLIC_URL", "")
	webTailscaleDNSName = func() string { return "" }
	cmd := pairCmd("", false, false)
	if rc := cmdPair(cmd, nil); rc != 2 {
		t.Fatalf("pair with no URL and no Tailscale name exited %d, want 2", rc)
	}
	// Controls: each of these must get past the check.
	show := func(cmd *cobra.Command) (int, string) {
		_ = cmd.Flags().Set("show-url", "true")
		return runCapturingStdout(t, func() int { return cmdPair(cmd, nil) })
	}
	if rc, out := show(pairCmd("https://203.0.113.5:7375", false, false)); rc != 0 || !strings.Contains(out, "203.0.113.5") {
		t.Errorf("--url refused: %d %q", rc, out)
	}
	t.Setenv("COMMANDEM_NODE_PUBLIC_URL", "https://node.example.test:7375")
	if rc, out := show(pairCmd("", false, false)); rc != 0 || !strings.Contains(out, "node.example.test") {
		t.Errorf("COMMANDEM_NODE_PUBLIC_URL ignored: %d %q", rc, out)
	}
	t.Setenv("COMMANDEM_NODE_PUBLIC_URL", "")
	webTailscaleDNSName = func() string { return "box.tail1.ts.net" }
	if rc, _ := show(pairCmd("", false, false)); rc != 0 {
		t.Errorf("a Linux host with a Tailscale name was refused: %d", rc)
	}
}
