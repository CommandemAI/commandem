package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeNames(t *testing.T, unix, bonjour string) {
	t.Helper()
	oldH, oldB := osHostname, bonjourLocalName
	osHostname = func() (string, error) { return unix, nil }
	bonjourLocalName = func() string { return bonjour }
	t.Cleanup(func() { osHostname, bonjourLocalName = oldH, oldB })
}

func TestLocalWebHostnamePrefersBonjourName(t *testing.T) {
	fakeNames(t, "alpha-mbp", "alpha-macbook-pro")
	if got := localWebHostname(); got != "alpha-macbook-pro.local" {
		t.Fatalf("host = %q, want alpha-macbook-pro.local", got)
	}
}

func TestLocalWebHostnameFallsBackToUnixHostname(t *testing.T) {
	fakeNames(t, "alpha-mbp", "")
	if got := localWebHostname(); got != "alpha-mbp.local" {
		t.Fatalf("host = %q, want alpha-mbp.local", got)
	}
}

func TestWebCertHostsIncludeBonjourAndUnixNames(t *testing.T) {
	fakeNames(t, "alpha-mbp", "alpha-macbook-pro")
	have := map[string]bool{}
	for _, h := range webCertHosts() {
		have[h] = true
	}
	for _, want := range []string{"alpha-macbook-pro.local", "alpha-mbp"} {
		if !have[want] {
			t.Errorf("cert hosts missing %q: %v", want, webCertHosts())
		}
	}
}

func pairTestServer(t *testing.T) (port string, stop func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	_, port, _ = net.SplitHostPort(srv.Listener.Addr().String())
	return port, srv.Close
}

func TestPairPreflightSaysNameDoesNotResolveWhenServerRuns(t *testing.T) {
	port, stop := pairTestServer(t)
	defer stop()
	_, err := verifyPairingServerPin("http://no-such-host.invalid:"+port, "proof")
	if err == nil || !strings.Contains(err.Error(), "phone server is running") ||
		!strings.Contains(err.Error(), "no-such-host.invalid:"+port+" doesn't resolve") {
		t.Fatalf("err = %v, want running-but-unresolvable message", err)
	}
}

func TestPairPreflightSaysUnreachableWhenServerDown(t *testing.T) {
	port, stop := pairTestServer(t)
	stop() // port now closed
	_, err := verifyPairingServerPin("http://no-such-host.invalid:"+port, "proof")
	if err == nil || !strings.Contains(err.Error(), "is unreachable; start Commandem's phone server") {
		t.Fatalf("err = %v, want unreachable message", err)
	}
}
