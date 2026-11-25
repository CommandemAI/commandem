package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/account"
)

const accountNotice = "The account service (commandem-server account) is a PREVIEW: optional Commandem accounts with social sign-in " +
	"(Google, GitHub, Apple; no passwords). It is an identity service only and never receives prompts, code, agent output or approvals. " +
	"It has not been independently security reviewed."

// accountEnvPrefix: every account flag can also be set as
// COMMANDEM_ACCOUNT_<FLAG> (upper case, dashes as underscores). A flag on
// the command line wins.
const accountEnvPrefix = "COMMANDEM_ACCOUNT_"

type accountOptions struct {
	listen, dataDir, publicURL  string
	tlsCert, tlsKey             string
	behindProxy                 bool
	proxyIPHeader               string
	sessionKeyFile              string
	appleAssociationFile        string
	googleClientID, googleFile  string
	githubClientID, githubFile  string
	appleClientID, appleTeamID  string
	appleKeyID, appleKeyFile    string
	sessionTTL, appSessionTTL   time.Duration
	ipRate, accountRate         int
	signupsPerHour, maxAccounts int
	enableTeams                 bool
	contact                     string
	// Test seams: provider endpoints and the HTTP client that reaches them.
	googleIssuer, appleIssuer, githubWeb, githubAPI string
	httpClient                                      *http.Client
}

func accountFlags(fs *flag.FlagSet) *accountOptions {
	o := &accountOptions{}
	fs.StringVar(&o.listen, "listen", "", "address to listen on, for example 0.0.0.0:8443")
	fs.StringVar(&o.dataDir, "data-dir", "", "directory for all state (mount a volume here)")
	fs.StringVar(&o.publicURL, "public-url", "", "the https origin people use, for example https://account.example.org")
	fs.StringVar(&o.tlsCert, "tls-cert", "", "TLS certificate chain file (PEM)")
	fs.StringVar(&o.tlsKey, "tls-key", "", "private TLS key file (PEM)")
	fs.BoolVar(&o.behindProxy, "behind-proxy", false, "TLS ends at one reverse proxy in front; requests it did not mark https are refused")
	fs.StringVar(&o.proxyIPHeader, "proxy-ip-header", "", "the one header your proxy sets with the client address (with --behind-proxy)")
	fs.StringVar(&o.sessionKeyFile, "session-key-file", "", "private file with the session key (at least 32 bytes)")
	fs.StringVar(&o.googleClientID, "google-client-id", "", "Google OAuth client ID (enables Sign in with Google)")
	fs.StringVar(&o.googleFile, "google-client-secret-file", "", "private file with the Google client secret")
	fs.StringVar(&o.githubClientID, "github-client-id", "", "GitHub OAuth App client ID (enables Sign in with GitHub)")
	fs.StringVar(&o.githubFile, "github-client-secret-file", "", "private file with the GitHub client secret")
	fs.StringVar(&o.appleClientID, "apple-client-id", "", "Apple Services ID (enables Sign in with Apple)")
	fs.StringVar(&o.appleTeamID, "apple-team-id", "", "Apple developer Team ID")
	fs.StringVar(&o.appleKeyID, "apple-key-id", "", "Key ID of the Sign in with Apple key")
	fs.StringVar(&o.appleKeyFile, "apple-key-file", "", "private file with the Sign in with Apple key (.p8)")
	fs.StringVar(&o.appleAssociationFile, "apple-domain-association-file", "", "public Apple domain association file (optional)")
	fs.DurationVar(&o.sessionTTL, "session-ttl", 0, "how long a browser sign-in lasts (default 720h)")
	fs.DurationVar(&o.appSessionTTL, "app-session-ttl", 0, "how long the Commandem app's sign-in lasts (default 2160h)")
	fs.IntVar(&o.ipRate, "ip-rate-limit", 0, "requests per minute per client address (0 = 120)")
	fs.IntVar(&o.accountRate, "account-rate-limit", 0, "requests per minute per signed-in account (0 = 120)")
	fs.IntVar(&o.signupsPerHour, "signups-per-hour", 0, "new accounts per hour before sign-ups pause (0 = 300)")
	fs.IntVar(&o.maxAccounts, "max-accounts", 0, "accounts in total before sign-ups pause (0 = 100000)")
	fs.BoolVar(&o.enableTeams, "enable-teams", false, "turn on organizations, invites and the OIDC issuer for team servers (off: those routes do not exist)")
	fs.StringVar(&o.contact, "privacy-contact", "", "contact shown in the privacy notice (default privacy@commandem.ai)")
	fs.VisitAll(func(f *flag.Flag) { f.Usage += " (env: " + accountEnvName(f.Name) + ")" })
	return o
}

func accountEnvName(flagName string) string {
	return accountEnvPrefix + strings.ToUpper(strings.ReplaceAll(flagName, "-", "_"))
}

func accountStartupLine(addr net.Addr) string {
	return fmt.Sprintf("%s PREVIEW account service listening on %s (not independently security reviewed)", binaryName, addr)
}

func runAccount(ctx context.Context, args []string, stderr io.Writer, ready func(net.Addr)) error {
	fs := flag.NewFlagSet(binaryName+" account", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s account (PREVIEW)\n\n%s\n\nUsage: %s account [flags]\n\n", binaryName, accountNotice, binaryName)
		fs.PrintDefaults()
	}
	o := accountFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	var failed error
	fs.VisitAll(func(f *flag.Flag) {
		name := accountEnvName(f.Name)
		if value := os.Getenv(name); value != "" && !set[f.Name] {
			if err := fs.Set(f.Name, value); err != nil && failed == nil {
				failed = fmt.Errorf("%s: %w", name, err)
			}
		}
	})
	if failed != nil {
		return failed
	}
	handler, tlsConfig, err := buildAccount(*o)
	if err != nil {
		return err
	}
	defer handler.Close()
	return listenAndServe(ctx, handler, tlsConfig, o.listen, ready)
}

// buildAccount validates everything the account service requires. Like team
// mode it refuses to serve plain HTTP without a declared proxy.
func buildAccount(o accountOptions) (*account.Server, *tls.Config, error) {
	host, _, err := net.SplitHostPort(o.listen)
	if err != nil {
		return nil, nil, errors.New("the account service requires --listen as host:port (for example 0.0.0.0:8443)")
	}
	if o.behindProxy {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Unmap().IsLoopback() {
			return nil, nil, errors.New("--behind-proxy requires --listen on a numeric loopback address (127.0.0.1 or [::1])")
		}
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
		return nil, nil, errors.New("the account service refuses plain HTTP: give --tls-cert and --tls-key, or --behind-proxy with --proxy-ip-header when one reverse proxy ends TLS in front of it")
	}
	private := func(label, path string) ([]byte, error) {
		if path == "" {
			return nil, fmt.Errorf("the account service requires the %s (a private file)", label)
		}
		data, err := readSecretFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		return data, nil
	}
	sessionKey, err := private("session key (--session-key-file)", o.sessionKeyFile)
	if err != nil {
		return nil, nil, err
	}
	c := account.Config{PublicURL: o.publicURL, DataDir: o.dataDir, SessionKey: sessionKey,
		SessionTTL: o.sessionTTL, AppSessionTTL: o.appSessionTTL, BehindProxy: o.behindProxy, ProxyIPHeader: o.proxyIPHeader,
		IPRate: o.ipRate, AccountRate: o.accountRate, SignupsPerHour: o.signupsPerHour, MaxAccounts: o.maxAccounts,
		EnableTeams: o.enableTeams, Contact: o.contact, HTTPClient: o.httpClient}
	if o.googleClientID != "" {
		secret, err := private("Google client secret (--google-client-secret-file)", o.googleFile)
		if err != nil {
			return nil, nil, err
		}
		c.Google = &account.OIDCProvider{Issuer: o.googleIssuer, ClientID: o.googleClientID, ClientSecret: secret}
	}
	if o.githubClientID != "" {
		secret, err := private("GitHub client secret (--github-client-secret-file)", o.githubFile)
		if err != nil {
			return nil, nil, err
		}
		c.GitHub = &account.GitHubProvider{ClientID: o.githubClientID, ClientSecret: secret, WebURL: o.githubWeb, APIURL: o.githubAPI}
	}
	if o.appleClientID != "" {
		key, err := private("Sign in with Apple key (--apple-key-file)", o.appleKeyFile)
		if err != nil {
			return nil, nil, err
		}
		c.Apple = &account.OIDCProvider{Issuer: o.appleIssuer, ClientID: o.appleClientID, AppleTeamID: o.appleTeamID, AppleKeyID: o.appleKeyID, AppleKeyPEM: key}
	}
	c.AppleDomainAssociationFile = o.appleAssociationFile
	c.CheckSigningFiles = func() error {
		if !sameSigningFile(o.sessionKeyFile, sessionKey) {
			return errors.New("session key unavailable or changed")
		}
		if c.Apple != nil && !sameSigningFile(o.appleKeyFile, c.Apple.AppleKeyPEM) {
			return errors.New("Apple key unavailable or changed")
		}
		return nil
	}
	handler, err := account.New(c)
	return handler, tlsConfig, err
}

func sameSigningFile(path string, active []byte) bool {
	data, err := readSecretFile(path)
	return err == nil && bytes.Equal(data, active)
}
