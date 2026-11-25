package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// accountArgs is a complete, valid `account` command line that ends TLS itself.
func accountArgs(t *testing.T) []string {
	t.Helper()
	team := teamFixture(t) // for its certificate and private key files
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	return []string{"--listen", "127.0.0.1:0", "--data-dir", dir + "/data", "--public-url", "https://account.example.org",
		"--tls-cert", team.tlsCert, "--tls-key", team.tlsKey,
		"--session-key-file", writeFile(t, dir, "session", strings.Repeat("s", 40), 0o600),
		"--google-client-id", "google-client", "--google-client-secret-file", writeFile(t, dir, "google", "secret", 0o600),
		"--github-client-id", "github-client", "--github-client-secret-file", writeFile(t, dir, "github", "secret", 0o600),
		"--apple-client-id", "ai.commandem.account", "--apple-team-id", "TEAM123456", "--apple-key-id", "KEY1234567",
		"--apple-key-file", writeFile(t, dir, "apple.p8", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), 0o600)}
}

func without(args []string, flag string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		if args[i] == flag {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func TestAccountServesTheLaunchSliceOverTLS(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready, done := make(chan net.Addr, 1), make(chan error, 1)
	association := writeFile(t, t.TempDir(), "association.txt", "fixture association", 0o644)
	args := append(accountArgs(t), "--apple-domain-association-file", association)
	go func() { done <- runAccount(ctx, args, io.Discard, func(a net.Addr) { ready <- a }) }()
	var addr net.Addr
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("account service did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("account service did not start in time")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (int, string) {
		resp, err := client.Get("https://" + addr.String() + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := get("/healthz"); code != http.StatusOK || body != "ok\n" {
		t.Fatalf("healthz: %d %q", code, body)
	}
	if code, body := get("/.well-known/apple-developer-domain-association.txt"); code != http.StatusOK || body != "fixture association" {
		t.Fatalf("Apple association: %d %q", code, body)
	}
	code, body := get("/")
	for _, want := range []string{"Sign in with Apple", "Sign in with Google", "Sign in with GitHub", "We do not receive or store your prompts"} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("home page (%d) lacks %q", code, want)
		}
	}
	if code, _ := get("/v1/me"); code != http.StatusUnauthorized {
		t.Fatalf("me signed out: %d", code)
	}
	// Team features are off unless asked for.
	if code, _ := get("/.well-known/openid-configuration"); code != http.StatusNotFound {
		t.Fatalf("issuer discovery with teams off: %d", code)
	}
	// Plain HTTP to the TLS port gets no page.
	if resp, err := http.Get("http://" + addr.String() + "/"); err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatal("the account service answered plain HTTP")
		}
	}
}

func TestAccountEnableTeamsTurnsOnTheIssuer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready, done := make(chan net.Addr, 1), make(chan error, 1)
	args := append(accountArgs(t), "--enable-teams")
	go func() { done <- runAccount(ctx, args, io.Discard, func(a net.Addr) { ready <- a }) }()
	var addr net.Addr
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("account service did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("account service did not start in time")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
	for _, path := range []string{"/.well-known/openid-configuration", "/oauth/jwks"} {
		resp, err := client.Get("https://" + addr.String() + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "{") {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
		if path == "/oauth/jwks" && !strings.Contains(string(body), `"P-256"`) {
			t.Fatalf("key set: %s", body)
		}
		if path != "/oauth/jwks" && !strings.Contains(string(body), `"issuer":"https://account.example.org"`) {
			t.Fatalf("discovery: %s", body)
		}
	}
}

func TestAccountRefusesAnUnsafeOrIncompleteCommandLine(t *testing.T) {
	base := accountArgs(t)
	// "account" is dispatched before the mode flags, and fails closed with nothing configured.
	if err := run([]string{"account"}, io.Discard); err == nil || !strings.Contains(err.Error(), "--listen") {
		t.Fatalf("bare account subcommand: %v", err)
	}
	world := writeFile(t, t.TempDir(), "secret", strings.Repeat("s", 40), 0o644)
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"plain HTTP":        {without(without(base, "--tls-cert"), "--tls-key"), "refuses plain HTTP"},
		"no listen":         {without(base, "--listen"), "--listen"},
		"no session key":    {without(base, "--session-key-file"), "session key"},
		"readable key":      {append(without(base, "--session-key-file"), "--session-key-file", world), "private regular file"},
		"no google secret":  {without(base, "--google-client-secret-file"), "Google client secret"},
		"no apple key":      {without(base, "--apple-key-file"), "Sign in with Apple key"},
		"no apple team":     {without(base, "--apple-team-id"), "Team ID"},
		"no data dir":       {without(base, "--data-dir"), "--data-dir"},
		"http origin":       {append(without(base, "--public-url"), "--public-url", "http://account.example.org"), "https origin"},
		"stray argument":    {append(base, "extra"), "unexpected argument"},
		"proxy and TLS":     {append(base, "--behind-proxy", "--proxy-ip-header", "X-Real-IP"), "choose one"},
		"no provider":       {[]string{"--listen", "127.0.0.1:0", "--data-dir", t.TempDir(), "--public-url", "https://account.example.org", "--behind-proxy", "--proxy-ip-header", "X-Real-IP", "--session-key-file", writeFile(t, t.TempDir(), "s", strings.Repeat("s", 40), 0o600)}, "at least one sign-in provider"},
		"no passwords flag": {append(base, "--password-file", "x"), "flag provided but not defined"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		err := runAccount(ctx, c.args, io.Discard, func(net.Addr) { cancel() })
		cancel()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error mentioning %q", name, err, c.want)
		}
	}
}

func TestAccountReadsFlagsFromTheEnvironment(t *testing.T) {
	args := accountArgs(t)
	for i := 0; i+1 < len(args); i += 2 {
		t.Setenv(accountEnvPrefix+strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(args[i], "--"), "-", "_")), args[i+1])
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := false
	if err := runAccount(ctx, nil, io.Discard, func(net.Addr) { started = true; cancel() }); err != nil || !started {
		t.Fatalf("started=%v err=%v", started, err)
	}
	t.Setenv(accountEnvPrefix+"SESSION_TTL", "not-a-duration")
	if err := runAccount(ctx, nil, io.Discard, func(net.Addr) {}); err == nil || !strings.Contains(err.Error(), "COMMANDEM_ACCOUNT_SESSION_TTL") {
		t.Fatalf("bad environment value: %v", err)
	}
}
