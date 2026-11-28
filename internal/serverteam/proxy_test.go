package serverteam

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The team server keys its per-address limits on internal/proxyaddr: a
// forwarding header counts only from a trusted proxy (loopback, or a
// configured trusted network); anything else is refused or keyed on the
// peer, so a client cannot choose or reset its own bucket.
func TestProxyAddressRuleForTheTeamServer(t *testing.T) {
	const h = "CF-Connecting-IP"
	get := func(e *env, peer string, header map[string]string) int {
		return e.do(call{method: "GET", path: "/v1/me", remote: peer, header: header}).Code
	}

	// Behind a proxy with a trusted network: a peer outside it cannot speak
	// for anyone, whatever header it sends.
	e := newEnv(t, func(c *Config) {
		c.BehindProxy, c.ProxyIPHeader, c.TrustedProxies, c.IPRate = true, h, []string{"10.0.0.0/8"}, 3
	})
	for _, spoof := range []map[string]string{{h: "198.51.100.7"}, {"X-Forwarded-For": "198.51.100.7"}, {h: "198.51.100.7", "X-Forwarded-For": "198.51.100.9"}} {
		if c := get(e, "203.0.113.5:1", spoof); c != http.StatusForbidden {
			t.Errorf("peer outside the trusted list with %v: %d, want 403", spoof, c)
		}
	}
	if log := e.log.String(); !strings.Contains(log, "203.0.113.5") || !strings.Contains(log, "--trusted-proxies") || strings.Count(log, "refused a request from") != 1 {
		t.Errorf("refused peer not logged once with its fix: %s", log)
	}
	// A peer inside the network: its header keys the limit, one bucket per client.
	for i := 0; i < 3; i++ {
		get(e, "10.1.2.3:1", map[string]string{h: "198.51.100.7"})
	}
	if c := get(e, "10.1.2.3:1", map[string]string{h: "198.51.100.7"}); c != http.StatusTooManyRequests {
		t.Errorf("client past the limit through a trusted proxy: %d, want 429", c)
	}
	if c := get(e, "10.4.5.6:1", map[string]string{h: "198.51.100.8"}); c != http.StatusUnauthorized {
		t.Errorf("another client through a trusted proxy: %d, want 401 (not limited)", c)
	}
	// Loopback (a tunnel on the same host) is trusted without a list.
	if c := get(e, "127.0.0.1:1", map[string]string{h: "198.51.100.20"}); c != http.StatusUnauthorized {
		t.Errorf("loopback tunnel: %d", c)
	}

	// Not behind a proxy: the peer is the client and headers are ignored,
	// so changing them neither resets nor dodges the limit.
	plain := newEnv(t, func(c *Config) { c.IPRate = 3 })
	for i := 0; i < 3; i++ {
		get(plain, "192.0.2.9:1", map[string]string{h: fmt.Sprintf("198.51.100.%d", i), "X-Forwarded-For": fmt.Sprintf("198.51.100.%d", 50+i)})
	}
	if c := get(plain, "192.0.2.9:1", map[string]string{h: "198.51.100.200", "X-Forwarded-For": "198.51.100.201"}); c != http.StatusTooManyRequests {
		t.Errorf("no proxy: a forged header reset the limit: %d, want 429", c)
	}
}

// Behind a tunnel every peer is loopback. The confirmation-code limit must
// still be per client, or one attacker would lock out everyone.
func TestCodeLimitIsPerClientBehindATunnel(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	e.cfg.BehindProxy, e.cfg.ProxyIPHeader = true, "CF-Connecting-IP"
	e.restart()
	viewer, admin := m.users[RoleViewer], m.users[RoleAdmin]
	via := func(u *user, code, client string) int {
		return e.do(call{method: "POST", path: "/v1/devices", body: `{"code":"` + code + `"}`, as: u, remote: "127.0.0.1:5000",
			header: map[string]string{"CF-Connecting-IP": client}}).Code
	}
	for i := 0; i < maxCodeFailures; i++ {
		via(viewer, "WRONG-"+string(rune('A'+i)), "203.0.113.66")
	}
	code := e.startEnrollVia(admin.email, "198.51.100.30")
	if c := via(admin, code, "198.51.100.30"); c != http.StatusCreated {
		t.Fatalf("another client behind the same tunnel was locked out: %d", c)
	}
}

func TestLoopbackWithoutAProxyWarns(t *testing.T) {
	// Startup: listening only on loopback without --behind-proxy.
	for _, c := range []struct {
		listen string
		proxy  bool
		warn   bool
	}{{"127.0.0.1:8443", false, true}, {"[::1]:8443", false, true}, {"localhost:8443", false, true},
		{"127.0.0.1:8443", true, false}, {"0.0.0.0:8443", false, false}, {"203.0.113.1:8443", false, false}} {
		got := LoopbackListenWarning(c.listen, c.proxy)
		if (got != "") != c.warn || (c.warn && !strings.Contains(got, "--behind-proxy")) {
			t.Errorf("listen %s behind-proxy %v: %q", c.listen, c.proxy, got)
		}
	}
	// Runtime: once, on the first request from a loopback peer.
	e := newEnv(t)
	e.do(call{method: "GET", path: "/v1/me", remote: "203.0.113.5:1"})
	if strings.Contains(e.log.String(), "loopback") {
		t.Fatalf("warned for a non-loopback peer: %s", e.log)
	}
	e.do(call{method: "GET", path: "/v1/me", remote: "127.0.0.1:1"})
	e.do(call{method: "GET", path: "/v1/me", remote: "127.0.0.1:2"})
	if n := strings.Count(e.log.String(), "every request comes from loopback"); n != 1 {
		t.Fatalf("runtime warning written %d times, want once: %s", n, e.log)
	}
	// Configured behind a proxy: no warning.
	p := newEnv(t, func(c *Config) { c.BehindProxy, c.ProxyIPHeader = true, "CF-Connecting-IP" })
	p.do(call{method: "GET", path: "/v1/me", remote: "127.0.0.1:1", header: map[string]string{"CF-Connecting-IP": "198.51.100.1"}})
	if strings.Contains(p.log.String(), "loopback") {
		t.Fatalf("warned although behind a proxy: %s", p.log)
	}
}
