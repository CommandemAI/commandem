package main

import (
	"crypto/tls"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/tlscert"
)

// runEntrypoint runs deploy/node/entrypoint.sh with a fake commandem that
// prints its arguments, and returns them.
func runEntrypoint(t *testing.T, env ...string) string {
	t.Helper()
	bin := t.TempDir()
	fake := "#!/bin/sh\necho \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "commandem"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../../deploy/node/entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", script)
	cmd.Env = append([]string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + t.TempDir()}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("entrypoint: %v\n%s", err, out)
	}
	return string(out)
}

// Trigger: Fable review of the node HTTPS branch. With COMMANDEM_NODE_BIND
// unset the entrypoint trusted the whole Docker bridge range, so a peer in
// 172.16.0.0/12 reached the node over plain HTTP and the token went in clear.
func TestEntrypointTrustsNoProxyByDefault(t *testing.T) {
	out := runEntrypoint(t)
	if strings.Contains(out, "--trusted-proxies") || strings.Contains(out, "--behind-proxy") {
		t.Fatalf("a default container trusts a proxy range: %s", out)
	}
	if !strings.Contains(out, "node --listen") {
		t.Fatalf("node not started: %s", out)
	}
	// Loopback bind is the old trigger; it must not add the range either.
	out = runEntrypoint(t, "COMMANDEM_NODE_BIND=127.0.0.1")
	if strings.Contains(out, "--trusted-proxies") {
		t.Fatalf("loopback bind trusts a proxy range: %s", out)
	}
	// An operator who declares a proxy still gets exactly that.
	out = runEntrypoint(t, "COMMANDEM_NODE_TRUSTED_PROXIES=172.18.0.1")
	if !strings.Contains(out, "--behind-proxy --trusted-proxies 172.18.0.1") {
		t.Fatalf("a declared proxy was dropped: %s", out)
	}
}

func TestParseTrustedProxiesRefusesBroadPrefixes(t *testing.T) {
	for _, bad := range []string{"0.0.0.0/0", "::/0", "0.0.0.0/7", "128.0.0.0/1", "::ffff:0:0/96", "2000::/16", "fc00::/7", "10.0.0.0/8,0.0.0.0/0"} {
		if _, err := parseTrustedProxies(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, ok := range []string{"10.0.0.0/8", "172.16.0.0/12", "172.18.0.1", "192.168.0.0/16", "fd00::/48", "2001:db8::/32", "::1"} {
		if _, err := parseTrustedProxies(ok); err != nil {
			t.Errorf("%q was refused: %v", ok, err)
		}
	}
}

func fleetAddPin(t *testing.T, url, pin string) (int, string) {
	t.Helper()
	isolateWebTransport(t)
	return execVerb(t, "fleet", "add", "box", url, "--token", "tok", "--pin", pin)
}

func tlsNode(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	srv.TLS = &tls.Config{}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, tlscert.Pin(srv.Certificate())
}

func TestFleetAddPinRightPinIsStored(t *testing.T) {
	srv, pin := tlsNode(t)
	if code, out := fleetAddPin(t, srv.URL, pin); code != 0 {
		t.Fatalf("right pin refused (%d): %s", code, out)
	}
	n, ok := fleet.FindNode("box")
	if !ok || n.Pin != pin {
		t.Fatalf("pin not stored: %+v", n)
	}
}

func TestFleetAddPinWrongPinIsRefusedAndNotStored(t *testing.T) {
	srv, _ := tlsNode(t)
	other := tlscert.PinPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	code, out := fleetAddPin(t, srv.URL, other)
	if code == 0 || !strings.Contains(out, "pin") {
		t.Fatalf("wrong pin accepted (%d): %s", code, out)
	}
	if _, ok := fleet.FindNode("box"); ok {
		t.Fatal("node registered despite a wrong pin")
	}
}

func TestFleetAddPinMalformedIsRefused(t *testing.T) {
	srv, _ := tlsNode(t)
	for _, bad := range []string{"sha256/short", "md5/AAAA", "not-a-pin"} {
		if code, out := fleetAddPin(t, srv.URL, bad); code == 0 {
			t.Errorf("malformed pin %q accepted: %s", bad, out)
		}
	}
}

func TestFleetAddPinNeedsHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	_, pin := tlsNode(t)
	code, out := fleetAddPin(t, plain.URL, pin)
	if code == 0 || !strings.Contains(out, "https") {
		t.Fatalf("a pin on an http:// URL was accepted (%d): %s", code, out)
	}
	if _, ok := fleet.FindNode("box"); ok {
		t.Fatal("node registered with a pin it cannot honor")
	}
	// The library refuses it too, for any other caller.
	err := fleet.Add(fleet.Node{Name: "x", BaseURL: "http://100.64.0.1:7375", Token: "t", Pin: pin})
	if err == nil {
		t.Fatal("fleet.Add accepted a pin on http://")
	}
}

func TestACMECacheChmodOnlyWhatItCreated(t *testing.T) {
	isolateWebTransport(t)
	// A pre-existing directory keeps its mode.
	pre := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(pre, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pre, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (nodeTransport{acmeDomain: "n.example.test", acmeCache: pre}).acmeManager(); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(pre)
	if fi.Mode().Perm() != 0o755 {
		t.Errorf("a pre-existing directory was chmodded to %v", fi.Mode().Perm())
	}
	// A directory it creates is private.
	fresh := filepath.Join(t.TempDir(), "a", "acme")
	if _, err := (nodeTransport{acmeDomain: "n.example.test", acmeCache: fresh}).acmeManager(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(fresh)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("created cache not 0700: %v %v", err, fi)
	}
}

func TestACMETermsAreDisclosed(t *testing.T) {
	isolateWebTransport(t)
	_, what, err := (nodeTransport{acmeDomain: "n.example.test", acmeCache: filepath.Join(t.TempDir(), "c")}).tlsConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(what, "terms of service") {
		t.Errorf("startup line does not disclose the ACME terms: %q", what)
	}
}

func TestNodeKeyFileSymlinkFollowedWhenTargetIsPrivate(t *testing.T) {
	dir := t.TempDir()
	_, key, _ := writeCertPair(t, dir, 0o600)
	link := filepath.Join(dir, "key-link.pem")
	if err := os.Symlink(key, link); err != nil {
		t.Skip("no symlinks")
	}
	if err := checkPrivateKeyFile(link); err != nil {
		t.Errorf("a symlink to a private key was refused: %v", err)
	}
	_ = os.Chmod(key, 0o644)
	if err := checkPrivateKeyFile(link); err == nil {
		t.Error("a symlink to a world-readable key was accepted")
	}
}
