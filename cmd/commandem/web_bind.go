package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// webPort is the port the web server and pairing advertise.
const webPort = "7375"

// webBindPlan is where `commandem web` listens. The default is this Mac plus
// the Tailscale interface address(es): the phone reaches the server over the
// tailnet, and nothing else on the local network can. The LAN is an explicit
// opt-in (--listen-lan, or an explicit --listen address).
type webBindPlan struct {
	Addrs     []string
	LAN       bool // binds every interface
	Tailscale bool // at least one tailnet address is bound
	Explicit  bool // came from --listen
}

var tailscaleV4 = mustCIDR("100.64.0.0/10")
var tailscaleV6 = mustCIDR("fd7a:115c:a1e0::/48")

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

func isTailscaleIP(ip net.IP) bool {
	return tailscaleV4.Contains(ip) || tailscaleV6.Contains(ip)
}

// planWebBinds resolves the listen policy. lister is injectable for tests
// (net.InterfaceAddrs in production).
func planWebBinds(listen string, lan bool, port string, lister func() ([]net.Addr, error)) webBindPlan {
	if listen != "" {
		host, _, err := net.SplitHostPort(listen)
		all := err == nil && (host == "" || host == "0.0.0.0" || host == "::")
		return webBindPlan{Addrs: []string{listen}, LAN: all, Explicit: true}
	}
	if lan {
		return webBindPlan{Addrs: []string{net.JoinHostPort("0.0.0.0", port)}, LAN: true}
	}
	p := webBindPlan{Addrs: []string{net.JoinHostPort("127.0.0.1", port)}}
	addrs, err := lister()
	if err != nil {
		return p
	}
	seen := map[string]bool{}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || !isTailscaleIP(n.IP) || seen[n.IP.String()] {
			continue
		}
		seen[n.IP.String()] = true
		p.Addrs = append(p.Addrs, net.JoinHostPort(n.IP.String(), port))
		p.Tailscale = true
	}
	return p
}

// Summary is the one line the startup log and the app's pane show.
func (p webBindPlan) Summary() string {
	switch {
	case p.LAN:
		return "listening on all interfaces (" + strings.Join(p.Addrs, ", ") + "), including your local network over HTTPS"
	case p.Explicit:
		return "listening on " + strings.Join(p.Addrs, ", ")
	case p.Tailscale:
		return "listening on this Mac and Tailscale only (" + strings.Join(p.Addrs, ", ") + "); local network devices cannot connect"
	default:
		return "Tailscale not detected: listening on this Mac only (" + strings.Join(p.Addrs, ", ") + "); phones cannot connect until Tailscale is running or local network access is enabled"
	}
}

// Listen opens every address; on any failure all opened listeners close.
func (p webBindPlan) Listen() ([]net.Listener, error) {
	var lns []net.Listener
	for _, a := range p.Addrs {
		l, err := net.Listen("tcp", a)
		if err != nil {
			for _, o := range lns {
				_ = o.Close()
			}
			return nil, err
		}
		lns = append(lns, l)
	}
	return lns, nil
}

// serveWebBinds serves srv on every listener until Shutdown; it returns the
// first real error, or nil after a clean shutdown.
func serveWebBinds(srv *http.Server, lns []net.Listener) error {
	errc := make(chan error, len(lns))
	for _, l := range lns {
		go func(l net.Listener) { errc <- srv.Serve(l) }(l)
	}
	var first error
	for range lns {
		if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) && first == nil {
			first = err
			_ = srv.Close()
		}
	}
	return first
}

// planWebPort applies --port to the bind plan. An empty port keeps the default
// (7375). Port 0 asks the OS for a free port and binds this machine only: one
// listener, so the reported address is the only one (a desktop wrapper uses it
// to avoid racing another process for a fixed port). --port and --listen
// cannot be combined.
func planWebPort(listen string, lan bool, port string, lister func() ([]net.Addr, error)) (webBindPlan, error) {
	if port == "" {
		return planWebBinds(listen, lan, webPort, lister), nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return webBindPlan{}, fmt.Errorf("invalid --port %q (want 0-65535)", port)
	}
	if listen != "" {
		return webBindPlan{}, errors.New("--port and --listen cannot be combined; put the port in --listen")
	}
	if n == 0 {
		if lan {
			return webBindPlan{}, errors.New("--port 0 binds this machine only; it cannot be combined with --listen-lan")
		}
		return webBindPlan{Addrs: []string{"127.0.0.1:0"}, Explicit: true}, nil
	}
	return planWebBinds("", lan, port, lister), nil
}

// reportWebBound states the address the first listener actually bound
// ("commandem: bound 127.0.0.1:53211") and, with addrFile, writes it there
// (0600, atomically) so a launcher can read it instead of guessing a port.
func reportWebBound(lns []net.Listener, addrFile string, w io.Writer) error {
	if len(lns) == 0 {
		return errors.New("no listener to report")
	}
	addr := lns[0].Addr().String()
	fmt.Fprintf(w, "commandem: bound %s\n", addr)
	if addrFile == "" {
		return nil
	}
	if err := store.WriteAtomic(addrFile, []byte(addr+"\n"), 0o600); err != nil {
		return fmt.Errorf("write --addr-file: %w", err)
	}
	return nil
}
