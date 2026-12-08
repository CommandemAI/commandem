// Package egressproxy is a loopback-only, allow-list forward proxy: the network
// half of "provably safe" egress isolation for an unattended agent. Paired with
// a sandbox that denies all NON-loopback egress (internal/sandbox), it forces
// every connection the agent makes through this proxy, which permits ONLY the
// model API host(s). The result holds by construction, not by name-matching:
//
//   - agent -> HTTPS_PROXY -> this proxy -> api.anthropic.com   (inference works)
//   - agent's `curl evil.com` / `git push` (https) -> this proxy -> host not
//     allowed -> 403 REFUSED
//   - `ssh` / any direct non-loopback TCP -> the sandbox denies it at the kernel
//     (it never reaches this proxy, and it can't leave loopback)
//
// The proxy runs OUTSIDE the sandbox (it is commandem's own goroutine), so it
// can reach the allowed host on the agent's behalf. It handles HTTP CONNECT (the
// HTTPS tunnel case, which is what the agent's API client uses) and plain-HTTP
// proxying; both are gated by the same host allow-list. Denials are logged so a
// blocked exfil attempt is visible, never silent.
package egressproxy

import (
	"bufio"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Proxy is a running loopback allow-list proxy. Start with New, wire the agent
// to Addr() via HTTPS_PROXY/HTTP_PROXY, and Close when the run ends.
type Proxy struct {
	ln       net.Listener
	allow    []string     // lowercased hostnames; exact or dot-suffix match
	denied   atomic.Int64 // count of refused connections (for disclosure)
	wg       sync.WaitGroup
	closed   atomic.Bool
	dialer   net.Dialer
	cred     string            // required Basic proxy credential, or ""
	onDeny   func(host string) // optional hook (logging); nil = default stderr-free
	upstream func(network, addr string) (net.Conn, error)
}

// New starts a proxy listening on 127.0.0.1:0 (an ephemeral loopback port) that
// permits only the given hosts (exact host, or a leading ".suffix" that matches
// any subdomain). Returns the proxy; call Addr() for the HTTPS_PROXY value.
func New(allowHosts []string) (*Proxy, error) { return NewWithDenyHook(allowHosts, nil) }

// NewWithDenyHook is New plus a callback run (on the connection's goroutine)
// with the host of every refused request, so a refusal can be audited.
func NewWithDenyHook(allowHosts []string, onDeny func(host string)) (*Proxy, error) {
	return NewWithOptions(Options{Allow: allowHosts, OnDeny: onDeny})
}

// Options configures NewWithOptions.
type Options struct {
	Allow  []string
	OnDeny func(host string)
	// Credential, when set, is a per-proxy secret every client must present as
	// Basic proxy credentials (user "commandem"). A request without it gets 407
	// and is never tunnelled, whatever host it names.
	Credential string
}

// NewWithOptions is New with a deny hook and an optional client credential.
func NewWithOptions(o Options) (*Proxy, error) {
	allowHosts, onDeny := o.Allow, o.OnDeny
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("egress proxy listen: %w", err)
	}
	p := &Proxy{
		ln:     ln,
		allow:  normalizeHosts(allowHosts),
		dialer: net.Dialer{Timeout: 10 * time.Second},
		onDeny: onDeny,
		cred:   o.Credential,
	}
	p.upstream = func(network, addr string) (net.Conn, error) { return p.dialer.Dial(network, addr) }
	p.wg.Add(1)
	go p.serve()
	return p, nil
}

// Addr is the "127.0.0.1:PORT" the agent should use as its HTTP(S) proxy.
func (p *Proxy) Addr() string { return p.ln.Addr().String() }

// DeniedCount is how many connections the proxy refused (attempted exfil).
func (p *Proxy) DeniedCount() int64 { return p.denied.Load() }

// Close stops accepting and waits for the accept loop to exit.
func (p *Proxy) Close() error {
	if p.closed.Swap(true) {
		return nil
	}
	err := p.ln.Close()
	p.wg.Wait()
	return err
}

func (p *Proxy) serve() {
	defer p.wg.Done()
	for {
		conn, err := p.ln.Accept()
		if err != nil {
			return // listener closed
		}
		go p.handle(conn)
	}
}

func (p *Proxy) handle(client net.Conn) {
	defer client.Close()
	_ = client.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(client)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	// Request line: "METHOD target HTTP/1.1"
	parts := strings.Fields(strings.TrimSpace(line))
	if len(parts) < 2 {
		return
	}
	method, target := strings.ToUpper(parts[0]), parts[1]

	if method == "CONNECT" {
		p.handleConnect(client, br, target)
		return
	}
	// Plain HTTP proxying: target is an absolute URL; extract host.
	host := hostFromAbsoluteURL(target)
	if host == "" || !p.allowed(host) {
		p.refuse(client, host)
		return
	}
	// For the (rare) plain-HTTP case we do not fully proxy the body; the model
	// API is HTTPS (CONNECT). Refuse-by-default keeps this from being a hole:
	// only allowed hosts get here, and we simply close (the agent's HTTPS path
	// is the supported one). Denials to non-allowed hosts are the security case
	// and are handled above.
	p.refuse(client, host) // conservative: no plain-HTTP passthrough
}

// handleConnect tunnels an HTTPS CONNECT to an allowed host, else 403s.
func (p *Proxy) handleConnect(client net.Conn, br *bufio.Reader, target string) {
	host := hostOnly(target)
	// Read the CONNECT request headers, looking for the proxy credential.
	authorized := p.cred == ""
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("commandem:"+p.cred))
	for {
		l, err := br.ReadString('\n')
		if err != nil || strings.TrimSpace(l) == "" {
			break
		}
		if name, value, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Proxy-Authorization") &&
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(value)), []byte(want)) == 1 {
			authorized = true
		}
	}
	if !authorized {
		p.denied.Add(1)
		if p.onDeny != nil {
			p.onDeny("unauthenticated:" + host)
		}
		_, _ = client.Write([]byte("HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"commandem\"\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	if !p.allowed(host) {
		p.refuse(client, host)
		return
	}
	upstream, err := p.upstream("tcp", ensurePort(target, "443"))
	if err != nil {
		_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer upstream.Close()
	if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}
	_ = client.SetReadDeadline(time.Time{}) // clear; tunnel can be long-lived
	// Splice both directions.
	done := make(chan struct{}, 2)
	go func() { io.Copy(upstream, br); done <- struct{}{} }()
	go func() { io.Copy(client, upstream); done <- struct{}{} }()
	<-done
}

func (p *Proxy) refuse(client net.Conn, host string) {
	p.denied.Add(1)
	if p.onDeny != nil {
		p.onDeny(host)
	}
	_, _ = client.Write([]byte("HTTP/1.1 403 Forbidden\r\n" +
		"X-Commandem-Egress: denied\r\nContent-Length: 0\r\n\r\n"))
}

// allowed reports whether host matches the allow-list (exact or dot-suffix).
func (p *Proxy) allowed(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, a := range p.allow {
		if strings.HasPrefix(a, ".") {
			if strings.HasSuffix(h, a) || h == strings.TrimPrefix(a, ".") {
				return true
			}
		} else if h == a {
			return true
		}
	}
	return false
}

func normalizeHosts(hosts []string) []string {
	var out []string
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		out = append(out, hostOnly(h))
	}
	return out
}

// hostOnly strips a :port from a host:port (leaving a leading "." intact).
func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

func ensurePort(hostport, def string) string {
	if _, _, err := net.SplitHostPort(hostport); err == nil {
		return hostport
	}
	return net.JoinHostPort(hostport, def)
}

func hostFromAbsoluteURL(u string) string {
	u = strings.TrimPrefix(u, "http://")
	u = strings.TrimPrefix(u, "https://")
	if i := strings.IndexAny(u, "/"); i >= 0 {
		u = u[:i]
	}
	return hostOnly(u)
}
