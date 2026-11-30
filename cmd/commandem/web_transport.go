package main

// Transport for the phone and web surface (owner decision 2026-11-24): HTTPS
// by default with the Mac's own pinned certificate; plain HTTP only on
// loopback and over Tailscale. The certificate lives in internal/tlscert and
// the accept rule in internal/webtransport; this file is the thin glue that
// gives them the support directory, the machine's names, and stderr.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tlscert"
	"github.com/CommandemAI/commandem/internal/webtransport"
)

// Seams for tests: the interface table and the Tailscale name lookup (which
// shells out) are replaced so a test never depends on the host's network.
var (
	webInterfaceLister  webtransport.Lister = webtransport.SystemInterfaces
	webTailscaleDNSName                     = tailscaleDNSName
)

// webCertStore is the Mac's TLS identity: <support>/tls/web-{cert,key}.pem.
func webCertStore() tlscert.Store {
	dir := support.Dir()
	if dir != "" {
		dir = filepath.Join(dir, "tls")
	}
	return tlscert.Store{
		Dir: dir,
		Logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", args...)
		},
	}
}

// tailscaleDNSName returns this machine's MagicDNS name, or "" when the
// tailscale CLI is absent, logged out, or slow.
func tailscaleDNSName() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tailscale", "status", "--json").Output()
	if err != nil {
		return ""
	}
	var st struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if json.Unmarshal(out, &st) != nil {
		return ""
	}
	return strings.TrimSuffix(st.Self.DNSName, ".")
}

// Seams for the machine's names: tests fake both so they never depend on the
// host's real configuration.
var (
	osHostname       = os.Hostname
	bonjourLocalName = scutilLocalHostName
)

// scutilLocalHostName returns the Bonjour LocalHostName (the name a phone
// resolves as <name>.local), or "" when it is unavailable. On macOS it can
// differ from the Unix hostname, so <os.Hostname()>.local may not resolve.
func scutilLocalHostName() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--get", "LocalHostName").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// localWebHostname is the LAN name a phone can resolve: the Bonjour
// LocalHostName with ".local" added, falling back to the host name when the
// Bonjour name is unavailable.
func localWebHostname() string {
	if n := strings.TrimSuffix(strings.TrimSpace(bonjourLocalName()), "."); n != "" && !strings.ContainsAny(n, " /") {
		if !strings.HasSuffix(n, ".local") {
			n += ".local"
		}
		return n
	}
	host, err := osHostname()
	if err != nil || host == "" {
		return "localhost"
	}
	if !strings.HasSuffix(host, ".local") && !strings.Contains(host, ".") {
		host += ".local"
	}
	return host
}

// webCertHosts lists every name and address a client may dial this Mac by,
// for the certificate's subject alternative names. Clients pin the key and do
// not depend on these, but a browser shows them and a strict client may
// check them.
func webCertHosts() []string {
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	if raw, err := osHostname(); err == nil && raw != "" {
		hosts = append(hosts, raw)
	}
	hosts = append(hosts, localWebHostname())
	if ifs, err := webInterfaceLister(); err == nil {
		for _, a := range webtransport.TailscaleAddrs(ifs) {
			hosts = append(hosts, a.String())
		}
	}
	if name := webTailscaleDNSName(); name != "" {
		hosts = append(hosts, name)
	}
	return hosts
}

// serveWebTransportBinds serves srv on the listeners the bind policy opened
// (web_bind.go), over HTTPS, with plain HTTP limited to loopback and
// Tailscale. It replaces serveWebBinds for the phone and web surface and
// keeps its contract: nil after a clean shutdown, the first failure
// otherwise. The bind policy decides WHICH addresses listen; this decides
// what each one accepts, so a local-network bind serves HTTPS and refuses
// plain HTTP.
func serveWebTransportBinds(srv *http.Server, lns []net.Listener) error {
	id, err := webCertStore().LoadOrCreate(webCertHosts())
	if err != nil {
		for _, ln := range lns {
			_ = ln.Close()
		}
		return err
	}
	fmt.Fprintf(os.Stderr,
		"commandem: serving HTTPS (certificate pin %s); plain HTTP is accepted only from this Mac and over Tailscale\n",
		id.Pin())
	err = webtransport.ServeAll(srv, lns, id.ServerConfig(), webtransport.NewGate(webInterfaceLister))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// serveWebTransportOn serves one listener; tests use it.
func serveWebTransportOn(srv *http.Server, ln net.Listener) error {
	return serveWebTransportBinds(srv, []net.Listener{ln})
}

// webRotateCert replaces the certificate key. It is the only path that
// changes the pin, and it asks first: every device that pinned the old key
// refuses this Mac until it pairs again.
func webRotateCert(yes bool) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		fmt.Fprintln(os.Stderr, "commandem: --rotate-cert is refused inside an unattended agent run or a plugin; it unpairs every device.")
		return 1
	}
	st := webCertStore()
	if old, err := st.Load(); err == nil {
		fmt.Fprintf(os.Stderr, "Current certificate pin: %s\n", old.Pin())
	}
	if !yes {
		fmt.Fprint(os.Stderr, "Rotating makes a new key. Every paired phone and browser will refuse this Mac over HTTPS until it pairs again. Continue? [y/N] ")
		if !confirmYes() {
			fmt.Fprintln(os.Stderr, "commandem: certificate kept.")
			return 1
		}
	}
	id, err := st.Rotate(webCertHosts())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("%s\n", id.Pin())
	fmt.Fprintln(os.Stderr, "commandem: restart phone access so the server presents the new certificate, then pair each device again.")
	return 0
}

// pairingHTTPClient returns the client `commandem pair` uses to reach its own
// server at an https:// URL, and the pin to hand the device. When this Mac
// has a certificate, the client accepts only that key. errors.Is(err,
// tlscert.ErrPinMismatch) from a request then means the URL is fronted by a
// different certificate (a Tailscale serve front or a reverse proxy), and the
// caller falls back to system trust with no pin.
func pairingHTTPClient() (*http.Client, string) {
	id, err := webCertStore().Load()
	if err != nil {
		if !errors.Is(err, tlscert.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		}
		return nil, ""
	}
	cfg, err := tlscert.ClientConfig(id.Pin())
	if err != nil {
		return nil, ""
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}, id.Pin()
}

// pairSystemClient reaches an https:// pairing URL that presents some other
// certificate, using ordinary certificate trust. A test replaces it.
var pairSystemClient = http.DefaultClient
