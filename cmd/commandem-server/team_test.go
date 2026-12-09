package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, dir, name, data string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, mode)
	return path
}

// teamFixture returns a complete, valid team-mode option set that ends TLS itself.
func teamFixture(t *testing.T) teamOptions {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	for _, name := range []string{envSourceKey, envSessionKey, envClientSecret, envPrefix + "MODE"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	o := teamOptions{
		listen: "127.0.0.1:0", dataDir: filepath.Join(dir, "data"), publicURL: "https://commandem.example.org",
		tlsCert:        writeFile(t, dir, "cert.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), 0o644),
		tlsKey:         writeFile(t, dir, "key.pem", string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})), 0o600),
		sourceKeyFile:  writeFile(t, dir, "source", strings.Repeat("k", 40), 0o600),
		sessionKeyFile: writeFile(t, dir, "session", strings.Repeat("s", 40), 0o600),
		issuer:         "https://issuer.example", clientID: "client", domains: "example.org", admins: "root@example.org",
	}
	o.ingress.Source, o.ingress.Project, o.ingress.Workflow = "website", "fixture-project", "intake@1"
	return o
}

func TestLocalModeIsTheDefaultAndStaysLoopback(t *testing.T) {
	t.Setenv(envPrefix+"MODE", "")
	// These all reach local mode's own loopback refusal, flag or no flag.
	for _, args := range [][]string{
		{"--listen", "0.0.0.0:7380"},
		{"--mode", "local", "--listen", "0.0.0.0:7380"},
		{"--mode=local", "--listen", "192.168.1.5:7380"},
	} {
		err := run(args, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("%v: %v, want the loopback refusal", args, err)
		}
	}
	// Team variables in the environment do not leak into local mode.
	t.Setenv(envPrefix+"LISTEN", "0.0.0.0:9999")
	if err := run([]string{"--listen", "127.0.0.1:0"}, io.Discard); err == nil || !strings.Contains(err.Error(), "source key") {
		t.Errorf("local mode with team environment: %v, want the local source-key error", err)
	}
	if err := run(nil, io.Discard); err == nil || !strings.Contains(err.Error(), "source key") {
		t.Errorf("local default listen was overridden by the environment: %v", err)
	}
	for _, flag := range teamOnlyFlags {
		value := "x"
		if flag == "behind-proxy" || flag == "allow-insecure-network" {
			value = "true"
		}
		if flag == "session-ttl" {
			value = "1h"
		}
		if flag == "user-rate-limit" || flag == "ip-rate-limit" {
			value = "5"
		}
		err := run([]string{"--" + flag + "=" + value}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "needs --mode team") {
			t.Errorf("--%s in local mode: %v", flag, err)
		}
	}
	if err := run([]string{"--mode", "cloud"}, io.Discard); err == nil || !strings.Contains(err.Error(), "unknown --mode") {
		t.Errorf("unknown mode: %v", err)
	}
}

func TestTeamModeRefusesToStartWithoutItsConfig(t *testing.T) {
	good := teamFixture(t)
	if handler, tlsConfig, err := buildTeam(good); err != nil || tlsConfig == nil {
		t.Fatalf("complete config refused: %v", err)
	} else {
		handler.Close()
	}
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		breakIt func(o *teamOptions)
		want    string
	}{
		"no listen address":    {func(o *teamOptions) { o.listen = "" }, "--listen"},
		"no TLS and no proxy":  {func(o *teamOptions) { o.tlsCert, o.tlsKey = "", "" }, "refuses plain HTTP"},
		"certificate only":     {func(o *teamOptions) { o.tlsKey = "" }, "both"},
		"TLS and proxy":        {func(o *teamOptions) { o.behindProxy, o.proxyIPHeader = true, "X-Forwarded-For" }, "choose one"},
		"readable TLS key":     {func(o *teamOptions) { os.Chmod(o.tlsKey, 0o644) }, "private"},
		"proxy without header": {func(o *teamOptions) { o.tlsCert, o.tlsKey, o.behindProxy = "", "", true }, "--proxy-ip-header"},
		"no data directory":    {func(o *teamOptions) { o.dataDir = "" }, "--data-dir"},
		"no source key":        {func(o *teamOptions) { o.sourceKeyFile = "" }, "source key"},
		"no session key":       {func(o *teamOptions) { o.sessionKeyFile = "" }, "session key"},
		"readable session key": {func(o *teamOptions) { o.sessionKeyFile = writeFile(t, dir, "open", strings.Repeat("s", 40), 0o644) }, "session key"},
		"short session key":    {func(o *teamOptions) { o.sessionKeyFile = writeFile(t, dir, "short", "short", 0o600) }, "32 bytes"},
		"one key for both":     {func(o *teamOptions) { o.sessionKeyFile = o.sourceKeyFile }, "different"},
		"no issuer":            {func(o *teamOptions) { o.issuer = "" }, "--oidc-issuer"},
		"no client ID":         {func(o *teamOptions) { o.clientID = "" }, "--oidc-client-id"},
		"no public URL":        {func(o *teamOptions) { o.publicURL = "" }, "--public-url"},
		"no domain or group":   {func(o *teamOptions) { o.domains = "" }, "--allowed-email-domains"},
		"no admin":             {func(o *teamOptions) { o.admins = " , " }, "--admins"},
		"no source binding":    {func(o *teamOptions) { o.ingress.Source = "" }, "source"},
		"Google without hd":    {func(o *teamOptions) { o.issuer = "https://accounts.google.com" }, "--required-claim hd="},
		"malformed claim":      {func(o *teamOptions) { o.requiredClaims = claimList{"hd"} }, "name=value"},
	} {
		bad := good
		tc.breakIt(&bad)
		handler, _, err := buildTeam(bad)
		if err == nil {
			handler.Close()
			t.Errorf("%s: started anyway", name)
		} else if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not name %q", name, err, tc.want)
		}
		os.Chmod(good.tlsKey, 0o600)
	}
	if err := run([]string{"--mode", "team"}, io.Discard); err == nil {
		t.Error("bare --mode team started")
	}
	for _, flag := range []string{"--state=/tmp/x", "--operator-token-file=/tmp/x"} {
		if err := run([]string{"--mode", "team", flag}, io.Discard); err == nil || !strings.Contains(err.Error(), "local mode only") {
			t.Errorf("%s in team mode: %v", flag, err)
		}
	}
}

func TestTeamModeStartsWithOnlyAnExactEmailList(t *testing.T) {
	o := teamFixture(t)
	o.domains = ""
	if handler, _, err := buildTeam(o); err == nil {
		handler.Close()
		t.Fatal("started with no domain, group or email list")
	}
	o.emails = "root@example.org, pat@example.org"
	handler, _, err := buildTeam(o)
	if err != nil {
		t.Fatalf("exact email list alone refused: %v", err)
	}
	handler.Close()
	o.emails = "root"
	if handler, _, err := buildTeam(o); err == nil {
		handler.Close()
		t.Error("malformed allowed email accepted")
	}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	teamFlags(fs)
	if fs.Lookup("allowed-emails") == nil {
		t.Error("--allowed-emails is not a flag")
	}
	found := false
	for _, name := range teamOnlyFlags {
		found = found || name == "allowed-emails"
	}
	if !found {
		t.Error("--allowed-emails is not listed as a team-only flag")
	}
}

func TestTeamModeReadsFlagsFromEnvironment(t *testing.T) {
	o := teamFixture(t)
	t.Setenv(envPrefix+"MODE", "team")
	t.Setenv(envPrefix+"DATA_DIR", o.dataDir)
	t.Setenv(envPrefix+"TLS_CERT", o.tlsCert)
	t.Setenv(envPrefix+"TLS_KEY", o.tlsKey)
	t.Setenv(envPrefix+"SECRET_FILE", o.sourceKeyFile)
	t.Setenv(envSessionKey, strings.Repeat("e", 40))
	t.Setenv(envPrefix+"SOURCE", "website")
	t.Setenv(envPrefix+"PROJECT", "fixture-project")
	t.Setenv(envPrefix+"WORKFLOW", "intake@1")
	t.Setenv(envPrefix+"OIDC_ISSUER", o.issuer)
	t.Setenv(envPrefix+"OIDC_CLIENT_ID", o.clientID)
	t.Setenv(envPrefix+"PUBLIC_URL", o.publicURL)
	t.Setenv(envPrefix+"ADMINS", o.admins)
	t.Setenv(envPrefix+"ALLOWED_EMAIL_DOMAINS", o.domains)
	// Everything but the listen address is set, so that is what is missing.
	if err := run(nil, io.Discard); err == nil || !strings.Contains(err.Error(), "--listen") {
		t.Fatalf("environment-only team config: %v, want only the listen address missing", err)
	}
	// A file and a variable for one secret is refused.
	t.Setenv(envSourceKey, strings.Repeat("d", 40))
	if err := run([]string{"--listen", "127.0.0.1:0"}, io.Discard); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("secret from two sources: %v", err)
	}
	t.Setenv(envPrefix+"SESSION_TTL", "soon")
	if err := run(nil, io.Discard); err == nil || !strings.Contains(err.Error(), "SESSION_TTL") {
		t.Fatalf("bad environment value: %v", err)
	}
}

// F1 and F2 of the 2026-11-24 security review, at the command level.
func TestRequiredClaimFlagAndSingleInstance(t *testing.T) {
	google := teamFixture(t)
	google.issuer = "https://accounts.google.com"
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	parsed := teamFlags(fs)
	// The flag repeats; the environment carries every pair in one value.
	if err := fs.Parse([]string{"--required-claim", "hd=example.org", "--required-claim", "tenant=one"}); err != nil ||
		len(parsed.requiredClaims) != 2 {
		t.Fatalf("repeated --required-claim: %v %v", parsed.requiredClaims, err)
	}
	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	parsed = teamFlags(fs)
	t.Setenv(envPrefix+"REQUIRED_CLAIM", "hd=example.org, tenant=one")
	if err := applyEnv(fs, map[string]bool{}); err != nil || len(parsed.requiredClaims) != 2 || parsed.requiredClaims[0] != "hd=example.org" {
		t.Fatalf("%sREQUIRED_CLAIM: %v %v", envPrefix, parsed.requiredClaims, err)
	}
	google.requiredClaims = parsed.requiredClaims
	first, _, err := buildTeam(google)
	if err != nil {
		t.Fatalf("Google issuer with hd required: %v", err)
	}
	defer first.Close()
	// A second process on the same data directory (a rolling deploy) stops.
	second, _, err := buildTeam(google)
	if err == nil {
		second.Close()
		t.Fatal("a second server started on a data directory that is in use")
	}
	if !strings.Contains(err.Error(), "another commandem-server is already running") {
		t.Fatalf("refusal does not say why: %v", err)
	}
}

func startTeam(t *testing.T, o teamOptions) net.Addr {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready, done := make(chan net.Addr, 1), make(chan error, 1)
	go func() { done <- serveTeam(ctx, o, func(a net.Addr) { ready <- a }) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case addr := <-ready:
		return addr
	case err := <-done:
		done <- err
		t.Fatalf("team server did not start: %v", err)
	}
	return nil
}

func TestTeamModeServesTLSOnlyAndStoresUnderTheDataDir(t *testing.T) {
	o := teamFixture(t)
	addr := startTeam(t, o)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 5 * time.Second}
	resp, err := client.Get("https://" + addr.String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Strict-Transport-Security") == "" || resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 {
		t.Fatalf("TLS health check: %d, HSTS %q", resp.StatusCode, resp.Header.Get("Strict-Transport-Security"))
	}
	resp, err = client.Get("https://" + addr.String() + "/v1/reviews/pending")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("review list without a session: %v %v", resp, err)
	}
	resp.Body.Close()
	// Plain HTTP to the same port never reaches the handler.
	if plain, err := http.Get("http://" + addr.String() + "/healthz"); err == nil {
		body, _ := io.ReadAll(plain.Body)
		plain.Body.Close()
		if plain.StatusCode == 200 || plain.Header.Get("Strict-Transport-Security") != "" {
			t.Fatalf("plain HTTP was served: %d %s", plain.StatusCode, body)
		}
	}
	for _, sub := range []string{"records", "team", "audit"} {
		info, err := os.Stat(filepath.Join(o.dataDir, sub))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s under the data directory: %v %v", sub, info, err)
		}
	}
	if line := teamStartupLine(addr, false); !strings.Contains(line, "PREVIEW") || !strings.Contains(line, "not independently security reviewed") {
		t.Errorf("startup line: %s", line)
	}
}

func TestBehindProxyServesPlainHTTPOnlyForRequestsMarkedHTTPS(t *testing.T) {
	o := teamFixture(t)
	o.tlsCert, o.tlsKey, o.behindProxy, o.proxyIPHeader = "", "", true, "X-Forwarded-For"
	addr := startTeam(t, o)
	get := func(proto string) int {
		req, _ := http.NewRequest("GET", "http://"+addr.String()+"/v1/me", nil)
		if proto != "" {
			req.Header.Set("X-Forwarded-Proto", proto)
		}
		// The proxy (here the loopback test client) also names the client:
		// without one trusted client address the request is refused.
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get(""); code != http.StatusForbidden {
		t.Errorf("direct plain HTTP: %d, want 403", code)
	}
	if code := get("http"); code != http.StatusForbidden {
		t.Errorf("proxy says plain HTTP: %d, want 403", code)
	}
	if code := get("https"); code != http.StatusUnauthorized {
		t.Errorf("proxy says https: %d, want 401 (reached the session check)", code)
	}
}

// The startup warning for a loopback-only listener without --behind-proxy,
// and the --trusted-proxies flag reaching the server.
func TestLoopbackListenWarningAndTrustedProxies(t *testing.T) {
	o := teamFixture(t)
	cert, key := o.tlsCert, o.tlsKey
	var out strings.Builder
	o.stderr = &out
	o.listen = "127.0.0.1:0"
	handler, _, err := buildTeam(o)
	if err != nil {
		t.Fatal(err)
	}
	handler.Close()
	if !strings.Contains(out.String(), "--behind-proxy") {
		t.Errorf("no startup warning for loopback without --behind-proxy: %q", out.String())
	}
	out.Reset()
	o.tlsCert, o.tlsKey, o.behindProxy, o.proxyIPHeader = "", "", true, "CF-Connecting-IP"
	handler, _, err = buildTeam(o)
	if err != nil {
		t.Fatal(err)
	}
	handler.Close()
	if out.Len() != 0 {
		t.Errorf("warned although behind a proxy: %q", out.String())
	}
	o.trustedProxies = "10.0.0.0/8, 172.17.0.1"
	if handler, _, err = buildTeam(o); err != nil {
		t.Fatalf("trusted proxies refused: %v", err)
	}
	handler.Close()
	for _, bad := range []string{"0.0.0.0/0", "not-a-network"} {
		o.trustedProxies = bad
		if handler, _, err := buildTeam(o); err == nil {
			handler.Close()
			t.Errorf("--trusted-proxies %q accepted", bad)
		}
	}
	o.trustedProxies, o.behindProxy, o.proxyIPHeader = "10.0.0.0/8", false, ""
	o.tlsCert, o.tlsKey = cert, key
	if handler, _, err := buildTeam(o); err == nil {
		handler.Close()
		t.Error("--trusted-proxies accepted without --behind-proxy")
	}
}

// The shipped template runs behind cloudflared on the same host: loopback,
// behind a proxy, and the header that names the client. Every key is a real
// team-mode setting.
func TestTeamEnvTemplateDefaults(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("deploy", "team", "team.env.example"))
	if err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	teamFlags(fs)
	got := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		name := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(key, envPrefix), "_", "-"))
		if !ok || !strings.HasPrefix(key, envPrefix) || (fs.Lookup(name) == nil && name != "mode" && name != "listen" &&
			name != "source" && name != "project" && name != "workflow") {
			t.Errorf("template line %q is not a team-mode setting", line)
		}
		got[key] = value
	}
	for key, want := range map[string]string{envPrefix + "LISTEN": "127.0.0.1:8080", envPrefix + "BEHIND_PROXY": "true",
		envPrefix + "PROXY_IP_HEADER": "CF-Connecting-IP", envPrefix + "MODE": "team"} {
		if got[key] != want {
			t.Errorf("template %s = %q, want %q", key, got[key], want)
		}
	}
	for _, secretName := range []string{envSourceKey, envSessionKey, envClientSecret} {
		if _, ok := got[secretName]; ok {
			t.Errorf("template sets the secret %s", secretName)
		}
	}
}

func TestBackupAndRestoreCommands(t *testing.T) {
	o := teamFixture(t)
	handler, _, err := buildTeam(o)
	if err != nil {
		t.Fatal(err)
	}
	handler.Close()
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	restored := filepath.Join(t.TempDir(), "restored")
	var out bytes.Buffer
	if err := run([]string{"backup", "--data-dir", o.dataDir, "--out", archive}, &out); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"restore", "--in", archive, "--data-dir", restored}, &out); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(filepath.Join(o.dataDir, "audit", "audit.jsonl"))
	got, err := os.ReadFile(filepath.Join(restored, "audit", "audit.jsonl"))
	if err != nil || !bytes.Equal(want, got) {
		t.Fatalf("audit log after the command round trip: %v", err)
	}
	if err := run([]string{"restore", "--in", archive, "--data-dir", o.dataDir}, &out); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("restore over live state: %v", err)
	}
	for _, args := range [][]string{{"backup"}, {"backup", "--data-dir", o.dataDir}, {"restore", "--data-dir", restored}, {"backup", "--data-dir", o.dataDir, "--out", archive, "extra"}} {
		if err := run(args, &out); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

// The image must run as a fixed non-root user on a minimal base, write only
// to the data volume, and carry no secret. The deploy guide must name every
// setting and say plainly that this is an unreviewed preview.
func TestDockerfileAndDeployGuide(t *testing.T) {
	raw, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var from, user []string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "FROM":
			from = append(from, fields[1])
		case "USER":
			user = append(user, fields[1])
		}
	}
	final := from[len(from)-1]
	if !strings.Contains(final, "distroless") && final != "scratch" {
		t.Errorf("final image %q is not distroless or scratch", final)
	}
	if len(user) != 1 || user[0] != "65532:65532" {
		t.Errorf("USER lines %v, want exactly one non-root numeric user", user)
	}
	docker := string(raw)
	for _, want := range []string{`VOLUME ["/data"]`, "COMMANDEM_SERVER_DATA_DIR=/data", "COMMANDEM_SERVER_MODE=team",
		"CGO_ENABLED=0", "--read-only", `ENTRYPOINT ["/commandem-server"]`} {
		if !strings.Contains(docker, want) {
			t.Errorf("Dockerfile lacks %q", want)
		}
	}
	for _, secret := range []string{envSourceKey, envSessionKey, envClientSecret} {
		if strings.Contains(docker, secret) {
			t.Errorf("Dockerfile mentions the secret variable %s", secret)
		}
	}
	if ignore, err := os.ReadFile("Dockerfile.dockerignore"); err != nil || !strings.Contains(string(ignore), "\n*\n") {
		t.Errorf("Dockerfile.dockerignore must exclude everything by default: %v", err)
	}

	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "server-deploy.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(guide)
	for _, flag := range append([]string{"mode", "listen", "secret-file", "source", "project", "workflow"}, teamOnlyFlags...) {
		env := envPrefix + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
		if !strings.Contains(text, "--"+flag) || !strings.Contains(text, env) {
			t.Errorf("deploy guide does not document --%s and %s", flag, env)
		}
	}
	for _, want := range []string{"PREVIEW", "has not been independently security reviewed", "Fly.io", "Render", "ECS",
		"have not been run end to end", envSourceKey, envSessionKey, envClientSecret, "/healthz", "never runs an agent"} {
		if !strings.Contains(text, want) {
			t.Errorf("deploy guide lacks %q", want)
		}
	}
	// Base images are pinned by digest, so a rebuilt image cannot pick up a
	// different base without a change to this file.
	for _, image := range from {
		if image != "scratch" && !regexp.MustCompile(`@sha256:[0-9a-f]{64}$`).MatchString(image) {
			t.Errorf("base image %q is not pinned by digest", image)
		}
	}
	// Every Google example proves Workspace membership with the hd claim.
	if google, hd := strings.Count(text, "https://accounts.google.com"), strings.Count(text, "hd=example.org"); google < 3 || hd < google {
		t.Errorf("deploy guide has %d Google issuer examples and %d hd=example.org settings", google, hd)
	}
	for _, want := range []string{"one instance", ".lock", "RESTORE_INCOMPLETE", "next_before", "chmod 600", "minimumHealthyPercent"} {
		if !strings.Contains(text, want) {
			t.Errorf("deploy guide lacks %q", want)
		}
	}
	if strings.Contains(text, "—") {
		t.Error("deploy guide contains an em-dash")
	}
}

// Trigger: a local `docker run --env-file` of the cloudflared template exited
// at once ("mkdir /var/lib/commandem-server: read-only file system"), because
// that template sets DATA_DIR and LISTEN for a host process and an env-file
// overrides the image's own values. The image needs a template that leaves
// both to the image, and the guide's docker run line must point at it.
func TestDockerEnvTemplateLeavesPathsToTheImage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("deploy", "team", "docker.env.example"))
	if err != nil {
		t.Fatalf("no env template for the container image: %v", err)
	}
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	teamFlags(fs)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		name := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(key, envPrefix), "_", "-"))
		if !ok || !strings.HasPrefix(key, envPrefix) || (fs.Lookup(name) == nil && name != "source" && name != "project" && name != "workflow") {
			t.Errorf("docker template line %q is not a team-mode setting", line)
		}
		switch key {
		case envPrefix + "DATA_DIR", envPrefix + "LISTEN", envPrefix + "MODE", envPrefix + "BEHIND_PROXY":
			t.Errorf("docker template sets %s, which the image already sets and an env-file would override", key)
		case envSourceKey, envSessionKey, envClientSecret:
			t.Errorf("docker template sets the secret %s", key)
		}
	}
	if !strings.Contains(string(raw), envPrefix+"PROXY_IP_HEADER=") || !strings.Contains(string(raw), envPrefix+"TRUSTED_PROXIES") {
		t.Error("docker template must name the proxy header and the trusted proxy")
	}
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "server-deploy.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(guide), "deploy/team/docker.env.example") || strings.Contains(string(guide), "--env-file team.env") {
		t.Error("the deploy guide's docker run must use deploy/team/docker.env.example, not team.env")
	}
}

// A team server on a non-loopback address must not speak plain HTTP to the
// network unless the proxy hop is declared (--trusted-proxies) or the
// operator says so out loud (--allow-insecure-network, with a warning).
func TestTeamModeRefusesPlainHTTPOnANetworkAddress(t *testing.T) {
	proxied := func(listen string) teamOptions {
		o := teamFixture(t)
		o.tlsCert, o.tlsKey, o.behindProxy, o.proxyIPHeader, o.listen = "", "", true, "CF-Connecting-IP", listen
		return o
	}
	for _, listen := range []string{"0.0.0.0:0", "[::]:0", ":0", "192.0.2.10:8080", "example.org:8080"} {
		if handler, _, err := buildTeam(proxied(listen)); err == nil {
			handler.Close()
			t.Errorf("%s behind a proxy with no --trusted-proxies: started", listen)
		} else if !strings.Contains(err.Error(), "--allow-insecure-network") || !strings.Contains(err.Error(), "--trusted-proxies") {
			t.Errorf("%s: error %q does not name the ways out", listen, err)
		}
	}
	for name, o := range map[string]teamOptions{
		"loopback proxy":   proxied("127.0.0.1:0"),
		"localhost proxy":  proxied("localhost:0"),
		"declared proxies": func() teamOptions { o := proxied("0.0.0.0:0"); o.trustedProxies = "172.17.0.1"; return o }(),
		"TLS on network":   func() teamOptions { o := teamFixture(t); o.listen = "0.0.0.0:0"; return o }(),
	} {
		handler, _, err := buildTeam(o)
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
			continue
		}
		handler.Close()
	}
	var warned strings.Builder
	o := proxied("0.0.0.0:0")
	o.allowInsecureNetwork, o.stderr = true, &warned
	handler, _, err := buildTeam(o)
	if err != nil {
		t.Fatalf("--allow-insecure-network refused: %v", err)
	}
	handler.Close()
	if !strings.Contains(warned.String(), "INSECURE") {
		t.Errorf("no loud warning: %q", warned.String())
	}
	if err := run([]string{"--mode", "team", "--allow-insecure-network"}, io.Discard); err != nil && strings.Contains(err.Error(), "flag provided but not defined") {
		t.Errorf("--allow-insecure-network is not a flag: %v", err)
	}
}
