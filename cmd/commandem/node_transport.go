package main

// Transport for `commandem node` (KI-040, the node https note (internal)): the node
// serves HTTPS on the same port as the Mac does, with the pinned self-signed
// identity by default, or a certificate the owner brings (--tls-cert and
// --tls-key), or one fetched automatically (--acme-domain). Plain HTTP stays
// gated: loopback, Tailscale (a point-to-point interface address), and the
// proxies the operator declares with --behind-proxy and --trusted-proxies.

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/webtransport"
)

// nodeTransport is what the node's flags say about how to serve. The zero
// value is the default: the pinned self-signed identity, plain HTTP gated.
type nodeTransport struct {
	tlsCert, tlsKey string
	noTLS           bool

	acmeDomain, acmeEmail, acmeCache string
	// acmeDirectory overrides the certificate authority's directory URL.
	// Tests point it at a stub; no flag sets it.
	acmeDirectory string

	behindProxy bool
	proxies     []netip.Prefix
}

func nodeEnvOr(flagVal, env string) string {
	if strings.TrimSpace(flagVal) != "" {
		return strings.TrimSpace(flagVal)
	}
	return strings.TrimSpace(os.Getenv(env))
}

// nodeTransportFromCmd reads the transport flags, falling back to the
// environment so a container needs no extra arguments.
func nodeTransportFromCmd(cmd *cobra.Command) (nodeTransport, error) {
	var nt nodeTransport
	s := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
	b := func(name string) bool { v, _ := cmd.Flags().GetBool(name); return v }
	nt.tlsCert = nodeEnvOr(s("tls-cert"), "COMMANDEM_NODE_TLS_CERT")
	nt.tlsKey = nodeEnvOr(s("tls-key"), "COMMANDEM_NODE_TLS_KEY")
	nt.noTLS = b("no-tls")
	nt.acmeDomain = nodeEnvOr(s("acme-domain"), "COMMANDEM_NODE_ACME_DOMAIN")
	nt.acmeEmail = nodeEnvOr(s("acme-email"), "COMMANDEM_NODE_ACME_EMAIL")
	nt.acmeCache = s("acme-cache")
	nt.behindProxy = b("behind-proxy") || os.Getenv("COMMANDEM_NODE_BEHIND_PROXY") == "1"
	raw := nodeEnvOr(s("trusted-proxies"), "COMMANDEM_NODE_TRUSTED_PROXIES")
	var err error
	if nt.proxies, err = parseTrustedProxies(raw); err != nil {
		return nt, err
	}
	if len(nt.proxies) > 0 && !nt.behindProxy {
		return nt, errors.New("--trusted-proxies needs --behind-proxy")
	}
	return nt, nil
}

// parseTrustedProxies reads a comma or space separated list of addresses and
// networks.
func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if p, err := netip.ParsePrefix(f); err == nil {
			if err := checkProxyPrefix(f, p); err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("--trusted-proxies %q is not an address or network", f)
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

// Widest trusted-proxy networks. A proxy is one hop the operator runs, so a
// network is at most a private block: /8 in IPv4 (10.0.0.0/8 is the largest
// private range) and /32 in IPv6 (a typical provider allocation). Anything
// wider, 0.0.0.0/0 above all, would let any peer read the bearer token over
// plain HTTP.
const (
	maxProxyWideV4 = 8
	maxProxyWideV6 = 32
)

func checkProxyPrefix(raw string, p netip.Prefix) error {
	bits, min := p.Bits(), maxProxyWideV6
	if a := p.Addr(); a.Is4() {
		min = maxProxyWideV4
	} else if a.Is4In6() {
		// ::ffff:a.b.c.d/N is the IPv4 network a.b.c.d/(N-96).
		bits, min = bits-96, maxProxyWideV4
	}
	if bits < min {
		return fmt.Errorf("--trusted-proxies %q is too wide to trust (limit: /%d for IPv4, /%d for IPv6); name the proxy's address or its own network",
			raw, maxProxyWideV4, maxProxyWideV6)
	}
	return nil
}

// nodeWideBind reports whether listen reaches beyond this machine and beyond
// a Tailscale address.
func nodeWideBind(listen string) bool {
	if remoteMCPLoopback(listen) {
		return false
	}
	host, _, _ := net.SplitHostPort(listen)
	if ip := net.ParseIP(host); ip != nil && isTailscaleIP(ip) {
		return false
	}
	return true
}

// validate refuses transport settings that cannot be served safely. The caller
// exits 2 on an error.
func (nt nodeTransport) validate(listen string) error {
	if (nt.tlsCert == "") != (nt.tlsKey == "") {
		return errors.New("TLS needs both --tls-cert and --tls-key")
	}
	chosen := 0
	for _, on := range []bool{nt.tlsCert != "", nt.acmeDomain != "", nt.noTLS} {
		if on {
			chosen++
		}
	}
	if chosen > 1 {
		return errors.New("choose one of --tls-cert with --tls-key, --acme-domain, or --no-tls")
	}
	if nt.tlsCert != "" {
		if err := checkPrivateKeyFile(nt.tlsKey); err != nil {
			return err
		}
	}
	if nt.noTLS && nodeWideBind(listen) && !nt.behindProxy {
		return fmt.Errorf("refusing plain HTTP on %s: the node would send its bearer token in the clear. "+
			"Drop --no-tls (the node then serves HTTPS), or add --behind-proxy with --trusted-proxies when a proxy you run ends TLS in front of it, "+
			"or listen on 127.0.0.1 or a Tailscale address", listen)
	}
	return nil
}

// checkPrivateKeyFile refuses a key file other users can read. A symlink is
// followed (secret mounts are links), and the target's mode is what counts.
func checkPrivateKeyFile(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("TLS key must be a private regular file (mode 0600)")
	}
	return nil
}

// acmeManager builds the certificate manager. The cache holds the account key
// and issued certificates, so it is private to the owner.
func (nt nodeTransport) acmeManager() (*autocert.Manager, error) {
	dir := nt.acmeCache
	if dir == "" {
		sup := support.Dir()
		if sup == "" {
			return nil, errors.New("no support directory for the certificate cache; set --acme-cache")
		}
		dir = filepath.Join(sup, "acme")
	}
	// Tighten the mode only on a directory this call creates. A directory
	// that already exists is the owner's; its mode is not ours to change.
	_, statErr := os.Stat(dir)
	existed := statErr == nil
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("certificate cache %s: %w", dir, err)
	}
	if !existed {
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, fmt.Errorf("certificate cache %s: %w", dir, err)
		}
	}
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(nt.acmeDomain),
		Cache:      autocert.DirCache(dir),
		Email:      nt.acmeEmail,
	}
	if nt.acmeDirectory != "" {
		m.Client = &acme.Client{DirectoryURL: nt.acmeDirectory}
	}
	return m, nil
}

// tlsConfig returns the server configuration and a line saying what it is.
func (nt nodeTransport) tlsConfig() (*tls.Config, string, error) {
	switch {
	case nt.tlsCert != "":
		if err := checkPrivateKeyFile(nt.tlsKey); err != nil {
			return nil, "", err
		}
		pair, err := tls.LoadX509KeyPair(nt.tlsCert, nt.tlsKey)
		if err != nil {
			return nil, "", fmt.Errorf("TLS certificate: %w", err)
		}
		return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
			"serving HTTPS with the certificate from --tls-cert", nil
	case nt.acmeDomain != "":
		m, err := nt.acmeManager()
		if err != nil {
			return nil, "", err
		}
		// TLS-ALPN-01 is answered on this same port, so the public name must
		// reach it as port 443. HTTP-01 (port 80) is not served.
		return m.TLSConfig(), "serving HTTPS for " + nt.acmeDomain +
			" with an automatic certificate (TLS-ALPN-01; the public name must reach this listener on port 443). " +
			"By running with --acme-domain you accept the certificate authority's terms of service (Let's Encrypt by default)", nil
	}
	id, err := webCertStore().LoadOrCreate(nodeCertHosts())
	if err != nil {
		return nil, "", err
	}
	return id.ServerConfig(), "serving HTTPS (certificate pin " + id.Pin() + ")", nil
}

// nodeCertHosts adds the node's public name, when told, to the names the
// self-signed certificate covers.
func nodeCertHosts() []string {
	hosts := webCertHosts()
	if u, err := url.Parse(os.Getenv("COMMANDEM_NODE_PUBLIC_URL")); err == nil && u.Hostname() != "" {
		hosts = append(hosts, u.Hostname())
	}
	return hosts
}

// gate is the plain-HTTP rule for the node.
func (nt nodeTransport) gate() *webtransport.Gate {
	g := webtransport.NewGate(webInterfaceLister)
	g.Subject = "this node"
	g.Proxies = nt.proxies
	return g
}

// serveNode serves srv on ln. It returns nil after a clean shutdown.
func serveNode(srv *http.Server, ln net.Listener, nt nodeTransport) error {
	gate := nt.gate()
	if nt.noTLS {
		srv.Handler = gate.Handler(srv.Handler)
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
	cfg, what, err := nt.tlsConfig()
	if err != nil {
		_ = ln.Close()
		return err
	}
	via := ""
	if len(nt.proxies) > 0 {
		via = ", and from the declared proxies"
	}
	fmt.Fprintf(os.Stderr, "commandem: %s; plain HTTP is accepted only on this node itself, over Tailscale%s\n", what, via)
	err = webtransport.ServeAll(srv, []net.Listener{ln}, cfg, gate)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
