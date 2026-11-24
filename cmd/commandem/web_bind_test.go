package main

import (
	"net"
	"strings"
	"testing"
)

func fakeIfaces(addrs ...string) func() ([]net.Addr, error) {
	return func() ([]net.Addr, error) {
		var out []net.Addr
		for _, a := range addrs {
			ip, n, err := net.ParseCIDR(a)
			if err != nil {
				panic(err)
			}
			n.IP = ip
			out = append(out, n)
		}
		return out, nil
	}
}

// The default is no longer "all interfaces". On main the flag default was
// 0.0.0.0:7375; the owner decision is this Mac and Tailscale only.
func TestWebDefaultListenIsNotAllInterfaces(t *testing.T) {
	if strings.HasPrefix(webDefaultListen, "0.0.0.0") || strings.HasPrefix(webDefaultListen, ":") {
		t.Fatalf("webDefaultListen = %q binds every interface", webDefaultListen)
	}
	if webDefaultListen != "" {
		t.Fatalf("webDefaultListen = %q; empty means the bind policy decides", webDefaultListen)
	}
}

func TestPlanWebBindsDefaultIsLoopbackAndTailscaleOnly(t *testing.T) {
	lister := fakeIfaces("127.0.0.1/8", "192.168.1.20/24", "10.0.0.5/8", "100.101.102.103/10", "fd7a:115c:a1e0::1234/48", "fe80::1/64", "2001:db8::1/64")
	p := planWebBinds("", false, "7375", lister)
	want := []string{"127.0.0.1:7375", "100.101.102.103:7375", "[fd7a:115c:a1e0::1234]:7375"}
	if strings.Join(p.Addrs, ",") != strings.Join(want, ",") {
		t.Fatalf("addrs = %v, want %v", p.Addrs, want)
	}
	if !p.Tailscale || p.LAN {
		t.Fatalf("plan flags = %+v", p)
	}
	for _, a := range p.Addrs {
		if strings.Contains(a, "192.168") || strings.HasPrefix(a, "0.0.0.0") || strings.Contains(a, "10.0.0.5") {
			t.Fatalf("default plan binds a LAN address: %s", a)
		}
	}
}

func TestPlanWebBindsWithoutTailscaleIsLoopbackOnlyAndSaysSo(t *testing.T) {
	p := planWebBinds("", false, "7375", fakeIfaces("127.0.0.1/8", "192.168.1.20/24"))
	if len(p.Addrs) != 1 || p.Addrs[0] != "127.0.0.1:7375" || p.Tailscale {
		t.Fatalf("plan = %+v", p)
	}
	if !strings.Contains(p.Summary(), "Tailscale not detected") || !strings.Contains(p.Summary(), "this Mac only") {
		t.Fatalf("summary does not say loopback only: %q", p.Summary())
	}
}

func TestPlanWebBindsOptInsAndExplicitListen(t *testing.T) {
	lister := fakeIfaces("127.0.0.1/8", "192.168.1.20/24", "100.101.102.103/10")
	if p := planWebBinds("", true, "7375", lister); len(p.Addrs) != 1 || p.Addrs[0] != "0.0.0.0:7375" || !p.LAN {
		t.Fatalf("lan opt-in plan = %+v", p)
	}
	if p := planWebBinds("192.168.1.20:9000", false, "7375", lister); len(p.Addrs) != 1 || p.Addrs[0] != "192.168.1.20:9000" {
		t.Fatalf("explicit listen plan = %+v", p)
	}
	if p := planWebBinds("0.0.0.0:7375", false, "7375", lister); !p.LAN {
		t.Fatalf("explicit 0.0.0.0 must count as LAN: %+v", p)
	}
}

// Real sockets: the default plan does not accept a connection on a
// non-loopback, non-Tailscale address of this machine; the opt-in does.
func TestWebBindDefaultRefusesLANAddressOptInAccepts(t *testing.T) {
	lan := firstLANIPv4(t)
	if lan == "" {
		t.Skip("no non-loopback IPv4 address on this machine")
	}
	// Port 0 would give each address its own port; reserve one then reuse it.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(probe.Addr().String())
	_ = probe.Close()

	def := planWebBinds("", false, port, fakeIfaces())
	lns, err := def.Listen()
	if err != nil {
		t.Fatal(err)
	}
	if c, err := net.Dial("tcp", net.JoinHostPort(lan, port)); err == nil {
		c.Close()
		t.Fatalf("default bind accepted a connection on LAN address %s", lan)
	}
	if c, err := net.Dial("tcp", "127.0.0.1:"+port); err != nil {
		t.Fatalf("default bind refused loopback: %v", err)
	} else {
		c.Close()
	}
	for _, l := range lns {
		_ = l.Close()
	}

	opt := planWebBinds("", true, port, fakeIfaces())
	lns, err = opt.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, l := range lns {
			_ = l.Close()
		}
	}()
	c, err := net.Dial("tcp", net.JoinHostPort(lan, port))
	if err != nil {
		t.Fatalf("LAN opt-in refused LAN address %s: %v", lan, err)
	}
	c.Close()
}

func firstLANIPv4(t *testing.T) string {
	t.Helper()
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !isTailscaleIP(n.IP) {
			return n.IP.String()
		}
	}
	return ""
}
