// Package webtransport is the transport rule for the phone and web surface:
// HTTPS by default, plain HTTP only where the path is already private.
//
// The owner's decision (2026-11-24): phone and web clients use HTTPS; plain
// HTTP is accepted only over Tailscale. The reason is that the bearer token a
// paired device sends can dispatch agents, and on plain HTTP anyone on the
// same Wi-Fi can read it. Loopback never leaves the machine and Tailscale
// already encrypts and authenticates the path, so those two keep plain HTTP
// (the Mac app's own health probe and existing tailnet pairings keep
// working). Everything else must use TLS.
//
// Both protocols share one port. Serve reads the first byte of each
// connection: a TLS handshake record goes to the TLS listener, anything else
// is treated as plain HTTP and passed through Gate, which refuses it with a
// message a person can act on unless the connection is loopback or arrived on
// a Tailscale interface address from a Tailscale address.
package webtransport

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// The address ranges Tailscale assigns to nodes.
var (
	tailscaleV4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// IsTailscaleRange reports whether a is in a range Tailscale assigns. The
// IPv4 range is also carrier-grade NAT space, so being in range is necessary
// but not sufficient; see Gate.AllowPlain.
func IsTailscaleRange(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return tailscaleV4.Contains(a) || tailscaleV6.Contains(a)
}

// Interface is the part of a network interface the rule needs.
type Interface struct {
	Name string
	// PointToPoint is set for tunnel interfaces (utun on macOS, tailscale0
	// on Linux) and clear for Wi-Fi and Ethernet.
	PointToPoint bool
	Addrs        []netip.Addr
}

// Lister returns the machine's interfaces. Tests inject one.
type Lister func() ([]Interface, error)

// SystemInterfaces lists the real interfaces that are up.
func SystemInterfaces() ([]Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Interface
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		item := Interface{Name: in.Name, PointToPoint: in.Flags&net.FlagPointToPoint != 0}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if addr, ok := netip.AddrFromSlice(ip); ok {
				item.Addrs = append(item.Addrs, addr.Unmap())
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// TailscaleAddrs returns the addresses that are this machine's Tailscale
// addresses: in a Tailscale range and assigned to a point-to-point interface.
// The interface test is what tells Tailscale's tunnel apart from a carrier
// network that hands out 100.64.0.0/10 on ordinary Wi-Fi.
func TailscaleAddrs(ifs []Interface) []netip.Addr {
	var out []netip.Addr
	for _, in := range ifs {
		if !in.PointToPoint {
			continue
		}
		for _, a := range in.Addrs {
			if IsTailscaleRange(a) {
				out = append(out, a.Unmap().WithZone(""))
			}
		}
	}
	return out
}

// Gate decides which plain-HTTP connections are served.
type Gate struct {
	list Lister

	// Proxies are peers (a reverse proxy, the container bridge) whose plain
	// HTTP is served whatever address it arrived on: the operator declared
	// them as the TLS-terminating hop. Empty means none.
	Proxies []netip.Prefix
	// Subject names what the gate protects in the refusal text ("this Mac"
	// when empty).
	Subject string

	mu     sync.Mutex
	cached []netip.Addr
	cerr   error
	at     time.Time
}

// listTTL bounds how often the interface table is re-read. Tailscale coming
// up or changing address is picked up within this long.
const listTTL = 5 * time.Second

// NewGate returns a Gate over list; nil means the real interfaces.
func NewGate(list Lister) *Gate {
	if list == nil {
		list = SystemInterfaces
	}
	return &Gate{list: list}
}

func (g *Gate) subject() string {
	if g.Subject == "" {
		return "this Mac"
	}
	return g.Subject
}

func (g *Gate) tailscaleAddrs() ([]netip.Addr, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.at.IsZero() && time.Since(g.at) < listTTL {
		return g.cached, g.cerr
	}
	ifs, err := g.list()
	g.cached, g.cerr, g.at = TailscaleAddrs(ifs), err, time.Now()
	if err != nil {
		g.cached = nil
	}
	return g.cached, g.cerr
}

// AllowPlain reports whether a plain-HTTP connection accepted on local from
// remote may be served, and when it may not, why.
//
// Loopback to loopback is served. Otherwise the connection must have arrived
// on one of this machine's Tailscale addresses AND come from a Tailscale
// address. Both halves matter: the local half stops a LAN peer that merely
// claims a 100.x source, and the remote half stops a LAN peer that routes a
// packet at the Mac's Tailscale address. If the interfaces cannot be listed,
// only loopback is served.
func (g *Gate) AllowPlain(local, remote netip.Addr) (bool, string) {
	local, remote = local.Unmap().WithZone(""), remote.Unmap().WithZone("")
	if local.IsLoopback() && remote.IsLoopback() {
		return true, ""
	}
	for _, p := range g.Proxies {
		if p.Contains(remote) {
			return true, ""
		}
	}
	if !IsTailscaleRange(remote) {
		return false, fmt.Sprintf("%s is not %s or a Tailscale address", remote, g.subject())
	}
	mine, err := g.tailscaleAddrs()
	if err != nil {
		return false, fmt.Sprintf("the network interfaces could not be read (%v), so the Tailscale path cannot be confirmed", err)
	}
	for _, a := range mine {
		if a == local {
			return true, ""
		}
	}
	return false, fmt.Sprintf("the request did not arrive on %s's Tailscale address (it arrived on %s)", g.subject(), local)
}

// Handler wraps next so that a plain-HTTP request is served only when
// AllowPlain permits it. HTTPS requests pass through untouched.
func (g *Gate) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			next.ServeHTTP(w, r)
			return
		}
		ok, reason := false, "the address the request arrived on is unknown"
		local, lok := addrOf(r.Context().Value(http.LocalAddrContextKey))
		remote, rok := parseAddr(r.RemoteAddr)
		switch {
		case !rok:
			reason = "the address the request came from is unknown"
		case lok:
			ok, reason = g.AllowPlain(local, remote)
		}
		if ok {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Connection", "close")
		w.Header().Set("Upgrade", "TLS/1.2, HTTP/1.1")
		w.WriteHeader(http.StatusUpgradeRequired)
		fmt.Fprintf(w, "commandem: plain HTTP is refused here: %s.\n"+
			"Plain HTTP is accepted only on %s itself and over Tailscale%s. "+
			"Use https://%s instead. %s\n", reason, g.subject(), g.proxyNote(), r.Host, g.repair())
	})
}

func (g *Gate) proxyNote() string {
	if len(g.Proxies) == 0 {
		return ""
	}
	return " and from the declared proxies"
}

func (g *Gate) repair() string {
	if g.Subject == "" {
		return "In the Commandem app, pair this device again to get the HTTPS address and its certificate pin."
	}
	return "Run `commandem pair --url https://<this-node-address>` on the node to get the HTTPS address and its certificate pin."
}

func addrOf(v any) (netip.Addr, bool) {
	a, ok := v.(net.Addr)
	if !ok || a == nil {
		return netip.Addr{}, false
	}
	return parseAddr(a.String())
}

func parseAddr(s string) (netip.Addr, bool) {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a, true
	}
	return netip.Addr{}, false
}

// sniffTimeout bounds how long a connection may sit without sending its
// first byte before it is dropped.
const sniffTimeout = 10 * time.Second

// tlsHandshakeRecord is the first byte of every TLS connection (the record
// type "handshake"). No HTTP method starts with it.
const tlsHandshakeRecord = 0x16

// Serve serves srv on ln, answering HTTPS (with cfg) and plain HTTP on the
// same port, with plain HTTP limited by gate. It returns when the listener
// fails or srv is shut down, like http.Server.Serve.
func Serve(srv *http.Server, ln net.Listener, cfg *tls.Config, gate *Gate) error {
	return ServeAll(srv, []net.Listener{ln}, cfg, gate)
}

// ServeAll is Serve over several listeners (one per bound address). Every
// listener gets the same rule. It returns the first real failure, closing the
// server so the other listeners stop too, or http.ErrServerClosed once srv
// has been shut down.
func ServeAll(srv *http.Server, lns []net.Listener, cfg *tls.Config, gate *Gate) error {
	if gate == nil {
		gate = NewGate(nil)
	}
	srv.Handler = gate.Handler(srv.Handler)
	errc := make(chan error, 2*len(lns))
	var splitters []*splitter
	for _, ln := range lns {
		sp := &splitter{
			ln:    ln,
			tls:   make(chan net.Conn),
			plain: make(chan net.Conn),
			done:  make(chan struct{}),
		}
		splitters = append(splitters, sp)
		go sp.run()
		go func() { errc <- srv.Serve(tls.NewListener(&chanListener{sp: sp, ch: sp.tls}, cfg)) }()
		go func() { errc <- srv.Serve(&chanListener{sp: sp, ch: sp.plain}) }()
	}
	var first error
	for i := 0; i < 2*len(lns); i++ {
		err := <-errc
		if err == nil || errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
			continue
		}
		if first == nil {
			first = err
			_ = srv.Close()
			for _, sp := range splitters {
				sp.close()
			}
		}
	}
	for _, sp := range splitters {
		sp.close()
	}
	if first != nil {
		return first
	}
	return http.ErrServerClosed
}

// splitter accepts from one listener and hands each connection to the TLS or
// the plain side by its first byte.
type splitter struct {
	ln         net.Listener
	tls, plain chan net.Conn
	done       chan struct{}
	once       sync.Once
}

func (sp *splitter) close() {
	sp.once.Do(func() {
		close(sp.done)
		_ = sp.ln.Close()
	})
}

func (sp *splitter) run() {
	var delay time.Duration
	for {
		c, err := sp.ln.Accept()
		if err != nil {
			select {
			case <-sp.done:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				sp.close()
				return
			}
			// A transient accept failure (out of file descriptors): back
			// off and keep serving, as net/http does.
			if delay == 0 {
				delay = 5 * time.Millisecond
			} else if delay *= 2; delay > time.Second {
				delay = time.Second
			}
			select {
			case <-time.After(delay):
			case <-sp.done:
				return
			}
			continue
		}
		delay = 0
		// Sniff off the accept loop so one silent peer cannot stall others.
		go sp.route(c)
	}
}

func (sp *splitter) route(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(sniffTimeout))
	var first [1]byte
	if n, err := c.Read(first[:]); err != nil || n != 1 {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	out := sp.plain
	if first[0] == tlsHandshakeRecord {
		out = sp.tls
	}
	select {
	case out <- &prefixConn{Conn: c, first: first[0], pending: true}:
	case <-sp.done:
		_ = c.Close()
	}
}

// prefixConn replays the sniffed byte ahead of the rest of the stream.
type prefixConn struct {
	net.Conn
	first   byte
	pending bool
}

func (p *prefixConn) Read(b []byte) (int, error) {
	if p.pending && len(b) > 0 {
		p.pending = false
		b[0] = p.first
		return 1, nil
	}
	return p.Conn.Read(b)
}

// chanListener is one side of the splitter, shaped as a net.Listener.
type chanListener struct {
	sp *splitter
	ch chan net.Conn
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.sp.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error   { l.sp.close(); return nil }
func (l *chanListener) Addr() net.Addr { return l.sp.ln.Addr() }
