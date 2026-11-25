package account

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccountProxyRequiresClientAddress(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.BehindProxy = true; c.ProxyIPHeader = "CF-Connecting-IP" })
	for _, tt := range []struct {
		name, peer, client string
		status             int
	}{
		{"missing", "127.0.0.1:1234", "", 403},
		{"invalid", "127.0.0.1:1234", "invalid", 403},
		{"list", "127.0.0.1:1234", "192.0.2.1, 192.0.2.2", 403},
		{"outside peer", "192.0.2.1:1234", "192.0.2.2", 403},
		{"loopback", "[::1]:1234", "192.0.2.1", 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			header := map[string]string{"X-Forwarded-Proto": "https"}
			if tt.client != "" {
				header["CF-Connecting-IP"] = tt.client
			}
			w := e.do(call{method: http.MethodGet, path: "/", remote: tt.peer, header: header})
			if w.Code != tt.status {
				t.Fatalf("HTTP %d, want %d", w.Code, tt.status)
			}
		})
	}
}

func TestAccountHealthDetectsUnavailableStorage(t *testing.T) {
	e := newEnv(t)
	check := func(status int, reason string) {
		t.Helper()
		w := e.do(call{method: http.MethodGet, path: "/healthz"})
		if w.Code != status || !strings.Contains(w.Body.String(), reason) {
			t.Fatalf("health %d %q, want %d %q", w.Code, w.Body.String(), status, reason)
		}
	}
	check(200, "ok")
	if os.Getuid() != 0 {
		if err := os.Chmod(e.cfg.DataDir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(e.cfg.DataDir, 0o700)
		check(503, "data directory")
		if err := os.Chmod(e.cfg.DataDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	accounts := filepath.Join(e.cfg.DataDir, "accounts")
	if err := os.Rename(accounts, accounts+".saved"); err != nil {
		t.Fatal(err)
	}
	check(503, "accounts store")
}

func TestAccountHealthReportsSignupsPaused(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.SignupsPerHour = 1 })
	e.signIn(ProviderGoogle, ada)
	refused(t, e.try(ProviderGoogle, grace), "Sign-ups are paused")
	w := e.do(call{method: http.MethodGet, path: "/healthz"})
	if w.Code != 200 || w.Header().Get("Commandem-Signups-Paused") != "hourly" || !strings.Contains(e.log.String(), "signups paused") {
		t.Fatalf("health %d, pause header %q, no pause log=%t", w.Code, w.Header().Get("Commandem-Signups-Paused"), !strings.Contains(e.log.String(), "signups paused"))
	}
	e.clock.Advance(60 * time.Minute)
	if got := e.do(call{method: http.MethodGet, path: "/healthz"}).Header().Get("Commandem-Signups-Paused"); got != "" {
		t.Fatalf("pause did not clear: %q", got)
	}
}

func TestAccountHealthChecksIssuerKeyWithoutRecreatingIt(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.EnableTeams = true })
	path := filepath.Join(e.cfg.DataDir, "keys", "signing.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	w := e.do(call{method: http.MethodGet, path: "/healthz"})
	if w.Code != 503 || !strings.Contains(w.Body.String(), "team issuer key unavailable") {
		t.Fatalf("health %d, %q", w.Code, w.Body.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("health changed the issuer key file: %v", err)
	}
}
