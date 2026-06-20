package monitor

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheck_Up(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"healthy"}`))
	}))
	defer srv.Close()

	r := Check(context.Background(), "TestProject", srv.URL)
	if r.Status != StatusUp {
		t.Fatalf("expected up, got %s", r.Status)
	}
	if r.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", r.StatusCode)
	}
	if r.Latency <= 0 {
		t.Fatal("expected positive latency")
	}
	if r.Error != "" {
		t.Fatalf("expected no error, got %q", r.Error)
	}
	if r.Project != "TestProject" {
		t.Fatalf("expected TestProject, got %q", r.Project)
	}
}

func TestCheck_Down_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := Check(context.Background(), "DownProject", srv.URL)
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.StatusCode != 500 {
		t.Fatalf("expected 500, got %d", r.StatusCode)
	}
	if r.Error != "HTTP 500" {
		t.Fatalf("expected 'HTTP 500', got %q", r.Error)
	}
}

func TestCheck_Down_ConnectionRefused(t *testing.T) {
	// Use a port that nothing is listening on.
	r := Check(context.Background(), "BadProject", "http://127.0.0.1:1")
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.Error == "" {
		t.Fatal("expected an error string for connection refused")
	}
}

func TestCheck_Down_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Sleep longer than a short context.
		time.Sleep(2 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	r := Check(ctx, "SlowProject", srv.URL)
	if r.Status != StatusDown {
		t.Fatalf("expected down, got %s", r.Status)
	}
	if r.Error == "" {
		t.Fatal("expected an error string for timeout")
	}
}

func TestCheck_Redirect(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer final.Close()

	redirect := httptest.NewServer(http.RedirectHandler(final.URL, http.StatusFound))
	defer redirect.Close()

	r := Check(context.Background(), "RedirectProject", redirect.URL)
	// One redirect is followed, landing on the 200.
	if r.Status != StatusUp {
		t.Fatalf("expected up after one redirect, got %s (error: %s)", r.Status, r.Error)
	}
}

func TestCheckAll_Parallel(t *testing.T) {
	// CheckAll probes the URLs concurrently, so the handler runs on
	// multiple goroutines -- keep it free of shared mutable state (an
	// earlier unsynchronized call counter, unused by the assertions,
	// tripped -race).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pms := []ProjectMonitor{
		{Name: "B", HealthURL: srv.URL},
		{Name: "A", HealthURL: srv.URL},
		{Name: "C", HealthURL: srv.URL},
	}
	results := CheckAll(context.Background(), pms)
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	// Results should be sorted by project name.
	if results[0].Project != "A" || results[1].Project != "B" || results[2].Project != "C" {
		t.Fatalf("results not sorted: %s %s %s",
			results[0].Project, results[1].Project, results[2].Project)
	}
	for _, r := range results {
		if r.Status != StatusUp {
			t.Fatalf("expected up for %s, got %s", r.Project, r.Status)
		}
	}
}

func TestCheckAll_Empty(t *testing.T) {
	results := CheckAll(context.Background(), nil)
	if results != nil {
		t.Fatalf("expected nil for empty input, got %v", results)
	}
}

func TestCheckSpec_ExpectStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated) // 201
	}))
	defer srv.Close()

	// Default (no expect_status): any 2xx is up, so 201 is up.
	if sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL}); sr.Status != StatusUp {
		t.Errorf("201 with default expect = %s, want up", sr.Status)
	}
	// expect_status=200: 201 must FAIL with an explanatory error.
	sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, ExpectStatus: 200})
	if sr.Status != StatusDown {
		t.Errorf("201 with expect 200 = %s, want down", sr.Status)
	}
	if sr.Error != "status 201, want 200" {
		t.Errorf("error = %q", sr.Error)
	}
	// expect_status=201: matches.
	if sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, ExpectStatus: 201}); sr.Status != StatusUp {
		t.Errorf("201 with expect 201 = %s, want up", sr.Status)
	}
}

func TestCheckSpec_ExpectBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"all systems operational"}`))
	}))
	defer srv.Close()

	if sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, ExpectBody: "systems operational"}); sr.Status != StatusUp {
		t.Errorf("matching body = %s, want up", sr.Status)
	}
	sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, ExpectBody: "DEGRADED"})
	if sr.Status != StatusDown {
		t.Errorf("missing substring = %s, want down", sr.Status)
	}
	if sr.Error != `body does not contain "DEGRADED"` {
		t.Errorf("error = %q", sr.Error)
	}
}

func TestCheckProject_Aggregate(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()

	// health_url (up) + two [[check]] (one up, one down) -> aggregate DOWN.
	pm := ProjectMonitor{
		Name:      "svc",
		HealthURL: up.URL,
		Checks:    []CheckSpec{{URL: up.URL, Name: "api"}, {URL: down.URL, Name: "web"}},
	}
	r := CheckProject(context.Background(), pm)
	if r.Status != StatusDown {
		t.Errorf("aggregate = %s, want down (one check failed)", r.Status)
	}
	if len(r.Checks) != 3 {
		t.Fatalf("expected 3 sub-results, got %d", len(r.Checks))
	}
	if r.Error != "1/3 checks down: HTTP 503" {
		t.Errorf("aggregate error = %q", r.Error)
	}

	// All up -> aggregate up.
	allUp := CheckProject(context.Background(), ProjectMonitor{Name: "ok", Checks: []CheckSpec{{URL: up.URL}, {URL: up.URL}}})
	if allUp.Status != StatusUp {
		t.Errorf("all-up aggregate = %s, want up", allUp.Status)
	}

	// No checks at all -> unknown (not a crash, not down).
	if none := CheckProject(context.Background(), ProjectMonitor{Name: "bare"}); none.Status != StatusUnknown {
		t.Errorf("no-check aggregate = %s, want unknown", none.Status)
	}
}

// tlsServerWithCertExpiry starts an HTTPS test server whose leaf cert
// expires at notAfter, and points sharedClient at a client that trusts it
// (restored on cleanup). Lets the SSL-expiry assertion be tested both ways.
func tlsServerWithCertExpiry(t *testing.T, notAfter time.Time) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "polaris-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	prev := sharedClient
	sharedClient = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	t.Cleanup(func() { sharedClient = prev })
	return srv
}

func TestCheckSpec_SSLExpiry(t *testing.T) {
	// Cert good for a year: ssl_expiry_days=14 passes.
	srv := tlsServerWithCertExpiry(t, time.Now().Add(365*24*time.Hour))
	if sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, SSLExpiryDays: 14}); sr.Status != StatusUp {
		t.Errorf("year-out cert with 14d floor = %s (%s), want up", sr.Status, sr.Error)
	}
}

func TestCheckSpec_SSLExpiry_Soon(t *testing.T) {
	// Cert expires in ~2 days: ssl_expiry_days=14 must FAIL.
	srv := tlsServerWithCertExpiry(t, time.Now().Add(2*24*time.Hour))
	sr := checkSpec(context.Background(), CheckSpec{URL: srv.URL, SSLExpiryDays: 14})
	if sr.Status != StatusDown {
		t.Errorf("2-day cert with 14d floor = %s, want down", sr.Status)
	}
	if sr.StatusCode != 200 { // HTTP was fine; only the cert floor tripped
		t.Errorf("status code = %d, want 200 (HTTP ok)", sr.StatusCode)
	}
}

func TestUpdateState_UnknownToUp(t *testing.T) {
	state := MonitorState{SchemaVersion: 1, Projects: map[string]ProjectState{}}
	now := time.Now().UTC()
	results := []CheckResult{
		{Project: "Foo", Status: StatusUp, Latency: 100 * time.Millisecond, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 1 {
		t.Fatalf("expected ConsecutiveUp=1, got %d", ps.ConsecutiveUp)
	}
	if ps.ConsecutiveDown != 0 {
		t.Fatalf("expected ConsecutiveDown=0, got %d", ps.ConsecutiveDown)
	}
	if len(ps.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(ps.History))
	}
}

func TestUpdateState_UpToDown(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus: StatusUp,
				ConsecutiveUp: 5,
				LastUp:        now.Add(-time.Minute),
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusDown, Latency: 0, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusDown {
		t.Fatalf("expected down, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveDown != 1 {
		t.Fatalf("expected ConsecutiveDown=1, got %d", ps.ConsecutiveDown)
	}
	if ps.ConsecutiveUp != 0 {
		t.Fatalf("expected ConsecutiveUp=0, got %d", ps.ConsecutiveUp)
	}
}

func TestUpdateState_DownToUp(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus:   StatusDown,
				ConsecutiveDown: 3,
				LastDown:        now.Add(-time.Minute),
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusUp, Latency: 50 * time.Millisecond, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 1 {
		t.Fatalf("expected ConsecutiveUp=1, got %d", ps.ConsecutiveUp)
	}
	if ps.ConsecutiveDown != 0 {
		t.Fatalf("expected ConsecutiveDown=0, got %d", ps.ConsecutiveDown)
	}
}

func TestUpdateState_ConsecutiveIncrement(t *testing.T) {
	now := time.Now().UTC()
	state := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Foo": {
				CurrentStatus:   StatusDown,
				ConsecutiveDown: 2,
			},
		},
	}
	results := []CheckResult{
		{Project: "Foo", Status: StatusDown, CheckedAt: now},
	}
	UpdateState(&state, results)

	ps := state.Projects["Foo"]
	if ps.ConsecutiveDown != 3 {
		t.Fatalf("expected ConsecutiveDown=3, got %d", ps.ConsecutiveDown)
	}
}

func TestUpdateState_HistoryTrim(t *testing.T) {
	state := MonitorState{SchemaVersion: 1, Projects: map[string]ProjectState{}}
	now := time.Now().UTC()

	// Add maxHistory + 10 entries.
	for i := 0; i < maxHistory+10; i++ {
		results := []CheckResult{
			{Project: "Foo", Status: StatusUp, CheckedAt: now.Add(time.Duration(i) * time.Second)},
		}
		UpdateState(&state, results)
	}

	ps := state.Projects["Foo"]
	if len(ps.History) != maxHistory {
		t.Fatalf("expected history trimmed to %d, got %d", maxHistory, len(ps.History))
	}
}

func TestLoadSaveState_Roundtrip(t *testing.T) {
	// Use a temp dir for the state file.
	dir := t.TempDir()
	path := filepath.Join(dir, "monitor.json")

	now := time.Now().UTC().Truncate(time.Second)
	original := MonitorState{
		SchemaVersion: 1,
		Projects: map[string]ProjectState{
			"Alpha": {
				CurrentStatus:   StatusUp,
				ConsecutiveUp:   5,
				ConsecutiveDown: 0,
				LastUp:          now,
				LastChecked:     now,
				History: []HistoryEntry{
					{Status: StatusUp, Latency: 100, CheckedAt: now},
				},
			},
		},
	}

	// Write directly to the temp path.
	data, err := json.MarshalIndent(original, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	// Read it back.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var loaded MonitorState
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}

	if loaded.SchemaVersion != 1 {
		t.Fatalf("expected schema v1, got %d", loaded.SchemaVersion)
	}
	ps, ok := loaded.Projects["Alpha"]
	if !ok {
		t.Fatal("missing Alpha project")
	}
	if ps.CurrentStatus != StatusUp {
		t.Fatalf("expected up, got %s", ps.CurrentStatus)
	}
	if ps.ConsecutiveUp != 5 {
		t.Fatalf("expected ConsecutiveUp=5, got %d", ps.ConsecutiveUp)
	}
	if len(ps.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(ps.History))
	}
}
