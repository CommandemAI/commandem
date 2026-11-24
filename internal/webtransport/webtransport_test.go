package webtransport

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/tlscert"
)

// A Mac on Wi-Fi with Tailscale up: a LAN address on a broadcast interface
// and the two Tailscale addresses on a point-to-point tunnel.
func macInterfaces() ([]Interface, error) {
	return []Interface{
		{Name: "lo0", Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}},
		{Name: "en0", Addrs: []netip.Addr{netip.MustParseAddr("192.168.1.10")}},
		{Name: "utun4", PointToPoint: true, Addrs: []netip.Addr{
			netip.MustParseAddr("100.101.102.103"), netip.MustParseAddr("fd7a:115c:a1e0::1234"),
		}},
	}, nil
}

func TestAllowPlain(t *testing.T) {
	// A carrier network that hands out 100.64.0.0/10 on ordinary Wi-Fi. The
	// range alone must not be mistaken for Tailscale.
	carrier := func() ([]Interface, error) {
		return []Interface{{Name: "en0", Addrs: []netip.Addr{netip.MustParseAddr("100.70.0.5")}}}, nil
	}
	failing := func() ([]Interface, error) { return nil, errors.New("no interfaces") }

	cases := []struct {
		name          string
		list          Lister
		local, remote string
		want          bool
	}{
		{"loopback v4", macInterfaces, "127.0.0.1", "127.0.0.1", true},
		{"loopback v6", macInterfaces, "::1", "::1", true},
		{"loopback mapped", macInterfaces, "::ffff:127.0.0.1", "::ffff:127.0.0.1", true},
		{"tailscale v4", macInterfaces, "100.101.102.103", "100.90.1.2", true},
		{"tailscale v6", macInterfaces, "fd7a:115c:a1e0::1234", "fd7a:115c:a1e0::99", true},
		{"lan peer on lan address", macInterfaces, "192.168.1.10", "192.168.1.20", false},
		{"public peer", macInterfaces, "192.168.1.10", "203.0.113.7", false},
		{"lan peer aimed at the tailscale address", macInterfaces, "100.101.102.103", "192.168.1.20", false},
		{"tailscale-range peer on the lan address", macInterfaces, "192.168.1.10", "100.90.1.2", false},
		{"tailscale-range address that is not ours", macInterfaces, "100.99.99.99", "100.90.1.2", false},
		{"carrier 100.64/10 on wifi", carrier, "100.70.0.5", "100.70.0.9", false},
		{"lister fails, tailscale refused", failing, "100.101.102.103", "100.90.1.2", false},
		{"lister fails, loopback still served", failing, "127.0.0.1", "127.0.0.1", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := NewGate(c.list)
			ok, reason := g.AllowPlain(netip.MustParseAddr(c.local), netip.MustParseAddr(c.remote))
			if ok != c.want {
				t.Fatalf("AllowPlain(local %s, remote %s) = %v (%s), want %v", c.local, c.remote, ok, reason, c.want)
			}
			if !ok && reason == "" {
				t.Errorf("a refusal must say why")
			}
		})
	}
}

func plainRequest(local, remote string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "http://studio.local:7375/api/status", nil)
	r.RemoteAddr = remote
	ctx := context.WithValue(r.Context(), http.LocalAddrContextKey,
		net.Addr(net.TCPAddrFromAddrPort(netip.MustParseAddrPort(local))))
	return r.WithContext(ctx)
}

func TestHandlerRefusesPlainHTTPFromTheLAN(t *testing.T) {
	reached := false
	h := NewGate(macInterfaces).Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, plainRequest("192.168.1.10:7375", "192.168.1.20:51000"))
	if reached {
		t.Fatalf("a plain-HTTP LAN request reached the application")
	}
	if rec.Code != http.StatusUpgradeRequired {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUpgradeRequired)
	}
	body := rec.Body.String()
	for _, want := range []string{"plain HTTP", "Tailscale", "https://studio.local:7375"} {
		if !strings.Contains(body, want) {
			t.Errorf("refusal %q does not mention %q", body, want)
		}
	}

	// Controls that must pass through, so the refusal is not unconditional.
	for _, c := range [][2]string{
		{"127.0.0.1:7375", "127.0.0.1:51000"},
		{"100.101.102.103:7375", "100.90.1.2:51000"},
	} {
		reached = false
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, plainRequest(c[0], c[1]))
		if !reached {
			t.Errorf("plain HTTP from %s to %s was refused: %d %s", c[1], c[0], rec.Code, rec.Body.String())
		}
	}

	// A TLS request passes from anywhere.
	reached = false
	r := plainRequest("192.168.1.10:7375", "192.168.1.20:51000")
	r.TLS = &tls.ConnectionState{}
	h.ServeHTTP(httptest.NewRecorder(), r)
	if !reached {
		t.Errorf("an HTTPS LAN request was refused")
	}

	// No local address on the request (not served by a real listener):
	// nothing proves the path, so it is refused.
	reached = false
	bare := httptest.NewRequest(http.MethodGet, "/", nil)
	bare.RemoteAddr = "100.90.1.2:51000"
	h.ServeHTTP(httptest.NewRecorder(), bare)
	if reached {
		t.Errorf("a plain request with no known local address was served")
	}
}

// One port answers both: a TLS client gets the pinned certificate, and a
// plain-HTTP client on loopback is still served.
func TestServeAnswersHTTPSAndLoopbackHTTPOnOnePort(t *testing.T) {
	id, err := tlscert.Store{Dir: filepath.Join(t.TempDir(), "tls")}.LoadOrCreate([]string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS != nil {
				_, _ = io.WriteString(w, "tls")
			} else {
				_, _ = io.WriteString(w, "plain")
			}
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- Serve(srv, ln, id.ServerConfig(), NewGate(macInterfaces)) }()
	addr := ln.Addr().String()

	cfg, err := tlscert.ClientConfig(id.Pin())
	if err != nil {
		t.Fatal(err)
	}
	get := func(client *http.Client, url string) string {
		t.Helper()
		resp, err := client.Get(url)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	pinned := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 5 * time.Second}
	if got := get(pinned, "https://"+addr+"/"); got != "tls" {
		t.Errorf("https body = %q, want tls", got)
	}
	plain := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	if got := get(plain, "http://"+addr+"/"); got != "plain" {
		t.Errorf("http body = %q, want plain", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve returned %v, want http.ErrServerClosed", err)
	}
	if _, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		t.Errorf("the listener is still open after Shutdown")
	}
}

func TestTailscaleAddrs(t *testing.T) {
	ifs, _ := macInterfaces()
	got := TailscaleAddrs(ifs)
	if len(got) != 2 || got[0].String() != "100.101.102.103" || got[1].String() != "fd7a:115c:a1e0::1234" {
		t.Errorf("TailscaleAddrs = %v", got)
	}
}

// Several bound addresses (this Mac plus each Tailscale address) share one
// server; each one answers HTTPS, and Shutdown stops them all.
func TestServeAllAnswersOnEveryListener(t *testing.T) {
	id, err := tlscert.Store{Dir: filepath.Join(t.TempDir(), "tls")}.LoadOrCreate([]string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var lns []net.Listener
	for i := 0; i < 2; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		lns = append(lns, ln)
	}
	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }),
		ReadHeaderTimeout: 5 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- ServeAll(srv, lns, id.ServerConfig(), NewGate(macInterfaces)) }()
	cfg, err := tlscert.ClientConfig(id.Pin())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 5 * time.Second}
	for _, ln := range lns {
		resp, err := client.Get("https://" + ln.Addr().String() + "/")
		if err != nil {
			t.Fatalf("GET on %s: %v", ln.Addr(), err)
		}
		_ = resp.Body.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("ServeAll returned %v, want http.ErrServerClosed", err)
	}
	for _, ln := range lns {
		if _, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
			t.Errorf("listener %s is still open after Shutdown", ln.Addr())
		}
	}
}
