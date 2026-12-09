package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
	"github.com/CommandemAI/commandem/internal/workflowingress"
)

const teamNotice = "Team mode (--mode team) is also a PREVIEW: one organization per deployment, organization sign-in (OIDC), " +
	"roles and an audit log. It has not been independently security reviewed. It never runs an agent and decides no policy."

// envPrefix: in team mode every flag can also be set as COMMANDEM_SERVER_<FLAG>
// (upper case, dashes as underscores), which is how container platforms pass
// configuration. A flag on the command line wins.
const envPrefix = "COMMANDEM_SERVER_"

// Secrets may come from a private file (preferred) or, for platforms that
// only offer secret environment variables, from these.
const (
	envSourceKey    = envPrefix + "SOURCE_KEY"
	envSessionKey   = envPrefix + "SESSION_KEY"
	envClientSecret = envPrefix + "OIDC_CLIENT_SECRET"
)

var teamOnlyFlags = []string{"data-dir", "allow-insecure-network", "public-url", "tls-cert", "tls-key", "behind-proxy", "proxy-ip-header", "trusted-proxies",
	"oidc-issuer", "oidc-client-id", "oidc-client-secret-file", "oidc-scopes", "session-key-file", "session-ttl",
	"allowed-email-domains", "allowed-emails", "allowed-groups", "groups-claim", "required-claim", "admins", "user-rate-limit", "ip-rate-limit"}

type teamOptions struct {
	listen, sourceKeyFile string
	ingress               workflowingress.Config

	dataDir, publicURL       string
	tlsCert, tlsKey          string
	behindProxy              bool
	allowInsecureNetwork     bool
	proxyIPHeader            string
	trustedProxies           string
	issuer, clientID         string
	clientSecretFile, scopes string
	sessionKeyFile           string
	sessionTTL               time.Duration
	domains, groups, admins  string
	emails                   string
	groupsClaim              string
	requiredClaims           claimList
	userRate, ipRate         int
	httpClient               *http.Client // tests
	stderr                   io.Writer    // warnings; nil means os.Stderr
}

func teamFlags(fs *flag.FlagSet) *teamOptions {
	o := &teamOptions{}
	fs.StringVar(&o.dataDir, "data-dir", "", "team mode: directory for all state (mount a volume here)")
	fs.StringVar(&o.publicURL, "public-url", "", "team mode: the https origin people use, for example https://commandem.example.org")
	fs.StringVar(&o.tlsCert, "tls-cert", "", "team mode: TLS certificate chain file (PEM)")
	fs.StringVar(&o.tlsKey, "tls-key", "", "team mode: private TLS key file (PEM)")
	fs.BoolVar(&o.behindProxy, "behind-proxy", false, "team mode: TLS ends at one reverse proxy in front; requests it did not mark https are refused")
	fs.BoolVar(&o.allowInsecureNetwork, "allow-insecure-network", false, "team mode: with --behind-proxy, serve plain HTTP on a non-loopback --listen address without --trusted-proxies (prints a warning; for finding your proxy's address)")
	fs.StringVar(&o.proxyIPHeader, "proxy-ip-header", "", "team mode: the one header your proxy sets with the client address (with --behind-proxy)")
	fs.StringVar(&o.trustedProxies, "trusted-proxies", "", "team mode: comma-separated proxy addresses or networks, besides loopback, whose --proxy-ip-header is believed (with --behind-proxy), for example 10.0.0.0/8")
	fs.StringVar(&o.issuer, "oidc-issuer", "", "team mode: OIDC issuer URL")
	fs.StringVar(&o.clientID, "oidc-client-id", "", "team mode: OIDC client ID")
	fs.StringVar(&o.clientSecretFile, "oidc-client-secret-file", "", "team mode: private file with the OIDC client secret (omit for a public client)")
	fs.StringVar(&o.scopes, "oidc-scopes", "", `team mode: scopes to request (default "openid email")`)
	fs.StringVar(&o.sessionKeyFile, "session-key-file", "", "team mode: private file with the session signing key (at least 32 bytes)")
	fs.DurationVar(&o.sessionTTL, "session-ttl", 0, "team mode: how long a sign-in lasts (default 8h, at most 24h)")
	fs.StringVar(&o.domains, "allowed-email-domains", "", "team mode: comma-separated email domains allowed to sign in")
	fs.StringVar(&o.emails, "allowed-emails", "", "team mode: comma-separated exact email addresses allowed to sign in (alone, or narrowing the domain and group lists)")
	fs.StringVar(&o.groups, "allowed-groups", "", "team mode: comma-separated groups allowed to sign in")
	fs.StringVar(&o.groupsClaim, "groups-claim", "", `team mode: ID token claim that lists groups (default "groups")`)
	fs.Var(&o.requiredClaims, "required-claim", "team mode: name=value an ID token claim must equal, for example hd=example.org (repeat the flag, or separate pairs with commas)")
	fs.StringVar(&o.admins, "admins", "", "team mode: comma-separated emails that always hold Admin")
	fs.IntVar(&o.userRate, "user-rate-limit", 0, "team mode: requests per minute per signed-in user (0 = 120)")
	fs.IntVar(&o.ipRate, "ip-rate-limit", 0, "team mode: requests per minute per client address (0 = 300)")
	return o
}

// claimList collects --required-claim. The flag may be repeated; the
// environment variable carries every pair in one comma-separated value.
type claimList []string

func (c *claimList) String() string { return strings.Join(*c, ",") }

func (c *claimList) Set(value string) error {
	pairs := splitList(value)
	if len(pairs) == 0 {
		return errors.New("expected name=value")
	}
	*c = append(*c, pairs...)
	return nil
}

// applyEnv fills every flag that was not given on the command line from its
// COMMANDEM_SERVER_ variable. Only team mode calls it.
func applyEnv(fs *flag.FlagSet, set map[string]bool) error {
	var failed error
	fs.VisitAll(func(f *flag.Flag) {
		if set[f.Name] || f.Name == "mode" || f.Name == "state" || f.Name == "operator-token-file" {
			return
		}
		name := envPrefix + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if value, ok := os.LookupEnv(name); ok && value != "" {
			if err := fs.Set(f.Name, value); err != nil && failed == nil {
				failed = fmt.Errorf("%s: %w", name, err)
			}
			set[f.Name] = true
		}
	})
	return failed
}

func splitList(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// secret reads a key from its private file, or from the environment when no
// file is named. Naming both is refused so there is one source of truth.
func secret(label, file, env string, required bool) ([]byte, error) {
	fromEnv := os.Getenv(env)
	switch {
	case file != "" && fromEnv != "":
		return nil, fmt.Errorf("%s: set the file flag or %s, not both", label, env)
	case file != "":
		key, err := readSecretFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		return key, nil
	case fromEnv != "":
		return []byte(strings.TrimSpace(fromEnv)), nil
	case required:
		return nil, fmt.Errorf("team mode requires the %s (a private file, or %s)", label, env)
	}
	return nil, nil
}

func teamStartupLine(addr net.Addr, behindProxy bool) string {
	transport := "TLS"
	if behindProxy {
		transport = "plain HTTP behind your TLS proxy; this port must be reachable only from that proxy"
	}
	return fmt.Sprintf("%s PREVIEW team mode listening on %s (%s; not independently security reviewed)", binaryName, addr, transport)
}

// loadTLS refuses a key file other users can read.
func loadTLS(certFile, keyFile string) (*tls.Config, error) {
	info, err := os.Lstat(keyFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("TLS key must be a private regular file (mode 0600)")
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("TLS certificate: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}

// buildTeam validates everything team mode requires and returns the handler
// and, unless a proxy ends TLS, the TLS configuration. It refuses to return
// a handler that would be served over plain HTTP without a declared proxy.
func buildTeam(o teamOptions) (*serverteam.Server, *tls.Config, error) {
	if err := serverteam.CheckStorageSupport(); err != nil {
		return nil, nil, err
	}
	if o.listen == "" {
		return nil, nil, errors.New("team mode requires --listen (for example 0.0.0.0:8443)")
	}
	if _, _, err := net.SplitHostPort(o.listen); err != nil {
		return nil, nil, fmt.Errorf("--listen %q is not host:port", o.listen)
	}
	var tlsConfig *tls.Config
	switch hasTLS := o.tlsCert != "" || o.tlsKey != ""; {
	case hasTLS && o.behindProxy:
		return nil, nil, errors.New("choose one: --tls-cert with --tls-key, or --behind-proxy")
	case hasTLS:
		if o.tlsCert == "" || o.tlsKey == "" {
			return nil, nil, errors.New("TLS needs both --tls-cert and --tls-key")
		}
		var err error
		if tlsConfig, err = loadTLS(o.tlsCert, o.tlsKey); err != nil {
			return nil, nil, err
		}
	case !o.behindProxy:
		return nil, nil, errors.New("team mode refuses plain HTTP: give --tls-cert and --tls-key, or --behind-proxy with --proxy-ip-header when one reverse proxy ends TLS in front of this server")
	}
	insecureWarning := ""
	if o.behindProxy && !serverteam.LoopbackListen(o.listen) && len(splitList(o.trustedProxies)) == 0 {
		if !o.allowInsecureNetwork {
			return nil, nil, fmt.Errorf("refusing plain HTTP on %q: with --behind-proxy a non-loopback --listen address needs --trusted-proxies naming your proxy's address or network "+
				"(often 172.17.0.1 under Docker), or listen on 127.0.0.1 with the proxy on this host. "+
				"To start anyway and read the refused proxy address from the log, add --allow-insecure-network", o.listen)
		}
		insecureWarning = "commandem-server: WARNING: INSECURE NETWORK LISTEN: plain HTTP on " + o.listen +
			" with no --trusted-proxies (--allow-insecure-network). Anyone who can reach this port sees traffic in clear text. " +
			"Requests from any peer but loopback are refused until you set --trusted-proxies."
	}
	if o.dataDir == "" {
		return nil, nil, errors.New("team mode requires --data-dir")
	}
	sourceKey, err := secret("source key", o.sourceKeyFile, envSourceKey, true)
	if err != nil {
		return nil, nil, err
	}
	sessionKey, err := secret("session key", o.sessionKeyFile, envSessionKey, true)
	if err != nil {
		return nil, nil, err
	}
	clientSecret, err := secret("OIDC client secret", o.clientSecretFile, envClientSecret, false)
	if err != nil {
		return nil, nil, err
	}
	if string(sourceKey) == string(sessionKey) {
		return nil, nil, errors.New("the session key and the source key must be different keys")
	}
	if err := os.MkdirAll(o.dataDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("data directory: %w", err)
	}
	o.ingress.Dir = filepath.Join(o.dataDir, "records")
	o.ingress.Secret, o.ingress.OperatorToken = sourceKey, nil
	intake, reviews, err := workflowingress.Open(o.ingress)
	if err != nil {
		return nil, nil, err
	}
	for _, warning := range []string{insecureWarning, serverteam.LoopbackListenWarning(o.listen, o.behindProxy)} {
		if warning == "" {
			continue
		}
		w := o.stderr
		if w == nil {
			w = os.Stderr
		}
		fmt.Fprintln(w, warning)
	}
	handler, err := serverteam.New(serverteam.Config{
		PublicURL: o.publicURL, DataDir: o.dataDir, Issuer: o.issuer, ClientID: o.clientID, ClientSecret: clientSecret,
		Scopes: o.scopes, SessionKey: sessionKey, SessionTTL: o.sessionTTL,
		AllowedDomains: splitList(o.domains), AllowedEmails: splitList(o.emails), AllowedGroups: splitList(o.groups), GroupsClaim: o.groupsClaim,
		RequiredClaims: o.requiredClaims,
		Admins:         splitList(o.admins), BehindProxy: o.behindProxy, ProxyIPHeader: o.proxyIPHeader, TrustedProxies: splitList(o.trustedProxies),
		UserRate: o.userRate, IPRate: o.ipRate, Ingress: intake, Reviews: reviews, HTTPClient: o.httpClient,
	})
	return handler, tlsConfig, err
}

func serveTeam(ctx context.Context, o teamOptions, ready func(net.Addr)) error {
	handler, tlsConfig, err := buildTeam(o)
	if err != nil {
		return err
	}
	defer handler.Close()
	return listenAndServe(ctx, handler, tlsConfig, o.listen, ready)
}

// listenAndServe serves handler on address (TLS when tlsConfig is set)
// until ctx ends, then shuts down within five seconds.
func listenAndServe(ctx context.Context, handler http.Handler, tlsConfig *tls.Config, address string, ready func(net.Addr)) error {
	server := &http.Server{
		Handler: handler, TLSConfig: tlsConfig, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10,
		ErrorLog: nil,
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		if tlsConfig != nil {
			done <- server.ServeTLS(listener, "", "")
			return
		}
		done <- server.Serve(listener)
	}()
	ready(listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(deadline)
	}
}

// runArchive is "backup" and "restore": a file copy of the data directory
// (or of a local-mode --state directory) into and out of one archive.
func runArchive(verb string, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet(binaryName+" "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", os.Getenv(envPrefix+"DATA_DIR"), "the server's data directory")
	out := fs.String("out", "", "backup: archive to create (never overwritten)")
	in := fs.String("in", "", "restore: archive to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dataDir == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: %s %s --data-dir DIR %s", binaryName, verb, map[string]string{"backup": "--out FILE", "restore": "--in FILE"}[verb])
	}
	if verb == "backup" {
		if *out == "" || *in != "" {
			return errors.New("backup needs --out FILE")
		}
		files, err := serverteam.Backup(*dataDir, *out)
		if err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%s: backed up %d files from %s to %s (holds feedback text and member emails; keep it private)\n", binaryName, files, *dataDir, *out)
		return nil
	}
	if *in == "" || *out != "" {
		return errors.New("restore needs --in FILE")
	}
	files, err := serverteam.Restore(*in, *dataDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(stderr, "%s: restored %d files into %s; start the server on this directory\n", binaryName, files, *dataDir)
	return nil
}
