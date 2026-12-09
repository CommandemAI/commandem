// Package serverteam is team mode for Commandem Server: organization sign-in
// (OIDC), role grants, an audit log, and the review endpoints for one
// organization's own deployment.
//
// PREVIEW. It holds event records, role grants and an audit log only. It
// never runs an agent, holds no model or tool credentials, and decides no
// policy: tools, credentials, the queue and each owner's Deny and Ask rules
// stay on that person's own machine.
//
// One deployment serves one organization. Everything that belongs to that
// organization (issuer and client, who may sign in, the config admins, the
// data directory, and through it the grants and the audit log) enters through
// Config and lives on the Server built from it. The package keeps no global
// state, so a later multi-organization mode can build one Server per
// organization without touching the checks in here. That mode is not built.
package serverteam

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/proxyaddr"
	"github.com/CommandemAI/commandem/internal/safeerr"
	"github.com/CommandemAI/commandem/internal/workflowingress"
)

const (
	defaultSessionTTL = 8 * time.Hour
	maxSessionTTL     = 24 * time.Hour
	defaultUserRate   = 120
	defaultIPRate     = 300
	maxGrants         = 10_000
	maxActionBody     = 8 << 10
	maxAuditPage      = 500
)

// Config is everything team mode needs. New refuses a config that is
// missing any required part.
type Config struct {
	// PublicURL is the https origin people use, for example
	// https://commandem.example.org. The OIDC redirect URI and the CSRF
	// origin check are derived from it.
	PublicURL string
	// DataDir is the mounted volume. Team state lives in DataDir/team and
	// DataDir/audit; records live in DataDir/records (owned by the ingress).
	DataDir string

	Issuer, ClientID string
	ClientSecret     []byte // optional: a public client relies on PKCE alone
	Scopes           string // default "openid email"

	SessionKey []byte // at least 32 bytes
	SessionTTL time.Duration

	// At least one of AllowedDomains and AllowedGroups is required. When
	// both are set a person must satisfy both.
	AllowedDomains []string
	AllowedGroups  []string
	// AllowedEmails is an exact-address allow list. It can stand alone (a
	// small team on a shared domain) or narrow the other restrictions: when
	// set, the signed-in address must be on it as well. Matching is on the
	// normalized address, never a prefix or a domain.
	AllowedEmails []string
	GroupsClaim   string // default "groups"
	// RequiredClaims are "name=value" pairs. Each named ID token claim must
	// be a string equal to the value, or sign-in is refused. For Google this
	// is how Workspace membership is proven: "hd=example.org".
	RequiredClaims []string

	// Admins are emails that always hold Admin. At least one is required,
	// or nobody could grant a role.
	Admins []string

	// BehindProxy says TLS ends at one reverse proxy in front of this
	// process. ProxyIPHeader is the single header that proxy sets with the
	// client address. Requests the proxy did not mark as https are refused.
	BehindProxy   bool
	ProxyIPHeader string
	// TrustedProxies lists proxy networks, besides loopback, whose
	// ProxyIPHeader is believed (internal/proxyaddr): a platform proxy on
	// another host. A tunnel on the same host (cloudflared) needs none.
	TrustedProxies []string

	UserRate, IPRate int // requests per minute; zero selects the default

	Ingress http.Handler
	Reviews *workflowingress.Reviews

	HTTPClient *http.Client     // OIDC calls; nil selects a strict default
	Now        func() time.Time // test clock
	Log        io.Writer        // sign-in failure causes; nil means stderr
}

// Server is the team-mode HTTP handler.
type Server struct {
	c      Config
	origin string
	keys   keys
	oidc   *oidcProvider
	grants *grantStore
	// workspaces holds shared-workspace routing records (workspaces.go).
	workspaces *workspaceStore
	// patterns lists every route registered on mux, so a test can refuse a
	// route that has no entry in its authorization matrix.
	patterns []string
	// dropMembershipCheck names one workspace route whose membership check is
	// skipped. Tests set it to prove the matrix goes red; it is never set in
	// production.
	dropMembershipCheck string
	audit               *auditLog
	nonces              usedNonces
	// Team objects of shared workspaces (objects.go) and the state of
	// device-signed requests (devices.go).
	objects   *teamObjects
	enrolling pendingDevices
	reqNonces requestNonces
	// codeGuesses limits wrong device confirmation codes (devices.go).
	codeGuesses codeFailures
	coalesce    auditCoalescer
	// proxy is the client-address rule shared with the account service.
	proxy proxyaddr.Rule
	// loopbackWarned and untrustedWarned make the runtime proxy warnings
	// appear once each.
	loopbackWarned  sync.Once
	untrustedWarned sync.Once
	// started is when this process began; device requests signed earlier
	// are refused because the replay cache is memory only.
	started time.Time
	denied  deniedLimiter
	claims  map[string]string
	lock    *os.File // DataDir/.lock, held until Close
	perIP   *limiter
	perUser *limiter
	mux     *http.ServeMux
}

var emailShape = regexp.MustCompile(`^[^\s@<>"',;:\\/\x00-\x1f]+@[a-z0-9.-]+$`)

// NormalizeEmail lowercases an email and reports whether it has a usable
// shape. Only ASCII is accepted: Unicode case folding maps some non-ASCII
// letters (the Kelvin sign, dotted capital I) onto ASCII ones, which would
// let a different address land on someone else's grant.
func NormalizeEmail(raw string) (string, bool) {
	for i := 0; i < len(raw); i++ {
		if raw[i] >= 0x80 {
			return "", false
		}
	}
	email := strings.ToLower(strings.TrimSpace(raw))
	return email, len(email) <= 254 && emailShape.MatchString(email)
}

func New(c Config) (*Server, error) {
	public, err := url.Parse(c.PublicURL)
	if err != nil || public.Scheme != "https" || public.Host == "" || strings.Trim(public.Path, "/") != "" ||
		public.RawQuery != "" || public.Fragment != "" || public.User != nil {
		return nil, errors.New("team mode requires --public-url as an https origin with no path, for example https://commandem.example.org")
	}
	origin := "https://" + public.Host
	switch {
	case c.DataDir == "":
		return nil, errors.New("team mode requires --data-dir")
	case !httpsURL(c.Issuer) || c.ClientID == "":
		return nil, errors.New("team mode requires --oidc-issuer (an https URL) and --oidc-client-id")
	case len(c.SessionKey) < 32:
		return nil, errors.New("team mode requires a session key of at least 32 bytes")
	case len(c.AllowedDomains) == 0 && len(c.AllowedGroups) == 0 && len(c.AllowedEmails) == 0:
		return nil, errors.New("team mode requires --allowed-emails, --allowed-email-domains or --allowed-groups; it will not admit every account the issuer knows")
	case len(c.Admins) == 0:
		return nil, errors.New("team mode requires at least one --admins email")
	case c.BehindProxy && !headerName.MatchString(c.ProxyIPHeader):
		return nil, errors.New("--behind-proxy requires --proxy-ip-header, the one header your proxy sets with the client address")
	case !c.BehindProxy && c.ProxyIPHeader != "":
		return nil, errors.New("--proxy-ip-header is only trusted with --behind-proxy")
	case !c.BehindProxy && len(c.TrustedProxies) != 0:
		return nil, errors.New("--trusted-proxies is only used with --behind-proxy")
	case c.Ingress == nil || c.Reviews == nil:
		return nil, errors.New("team mode requires the intake handler and review store")
	}
	if c.SessionTTL == 0 {
		c.SessionTTL = defaultSessionTTL
	}
	if c.SessionTTL < time.Minute || c.SessionTTL > maxSessionTTL {
		return nil, errors.New("--session-ttl must be between 1m and 24h")
	}
	admins := make([]string, 0, len(c.Admins))
	for _, raw := range c.Admins {
		email, ok := NormalizeEmail(raw)
		if !ok {
			return nil, fmt.Errorf("admin %q is not an email address", raw)
		}
		admins = append(admins, email)
	}
	allowedEmails := make([]string, 0, len(c.AllowedEmails))
	for _, raw := range c.AllowedEmails {
		email, ok := NormalizeEmail(raw)
		if !ok {
			return nil, fmt.Errorf("allowed email %q is not an email address", raw)
		}
		allowedEmails = append(allowedEmails, email)
	}
	c.AllowedEmails = allowedEmails
	for i, domain := range c.AllowedDomains {
		c.AllowedDomains[i] = strings.ToLower(strings.TrimSpace(domain))
		if c.AllowedDomains[i] == "" || strings.ContainsAny(c.AllowedDomains[i], "@ */") {
			return nil, fmt.Errorf("allowed email domain %q must be a plain domain such as example.org", domain)
		}
	}
	if c.Scopes == "" {
		c.Scopes = "openid email"
	}
	if !contains(strings.Fields(c.Scopes), "openid") {
		return nil, errors.New("--oidc-scopes must include openid")
	}
	if c.GroupsClaim == "" {
		c.GroupsClaim = "groups"
	}
	required, err := parseRequiredClaims(c.RequiredClaims)
	if err != nil {
		return nil, err
	}
	if googleIssuer(c.Issuer) && len(c.AllowedDomains) != 0 && required["hd"] == "" {
		return nil, errors.New("the Google issuer with --allowed-email-domains also needs --required-claim hd=<your Google Workspace domain>: " +
			"Google signs in personal accounts registered on a company address too, and only the hd claim proves the account belongs to the organization")
	}
	if c.UserRate <= 0 {
		c.UserRate = defaultUserRate
	}
	if c.IPRate <= 0 {
		c.IPRate = defaultIPRate
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = os.Stderr
	}
	if len(c.AllowedDomains) != 0 && !googleIssuer(c.Issuer) && len(c.AllowedGroups) == 0 && len(required) == 0 {
		// The hd check above only knows accounts.google.com. A broker that
		// offers "Sign in with Google" can pass a personal account on a company
		// address with a verified email, and the domain list alone cannot tell.
		fmt.Fprintln(c.Log, "commandem-server: warning: --allowed-email-domains is the only restriction on sign-in. "+
			"If your identity provider (Auth0, Firebase, Cognito, Okta, ...) also offers social logins such as Google, "+
			"a personal account on a company address can pass the domain check. "+
			"Restrict by --allowed-groups or --required-claim, or turn off social logins at the provider (docs/server-deploy.md).")
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	trusted, err := proxyaddr.ParseTrusted(c.TrustedProxies)
	if err != nil {
		return nil, err
	}
	s := &Server{c: c, origin: origin, claims: required,
		proxy: proxyaddr.Rule{BehindProxy: c.BehindProxy, Header: c.ProxyIPHeader, Trusted: trusted},
		perIP: newLimiter(c.IPRate, 50_000), perUser: newLimiter(c.UserRate, 10_000)}
	if s.keys, err = deriveKeys(c.SessionKey); err != nil {
		return nil, err
	}
	if s.lock, err = lockDataDir(c.DataDir); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(c.DataDir, RestoreMarker)); !errors.Is(err, os.ErrNotExist) {
		s.lock.Close()
		return nil, fmt.Errorf("%s holds an unfinished restore (%s is present): the files in it are incomplete. Empty the directory and run restore again", c.DataDir, RestoreMarker)
	}
	if s.grants, err = openGrants(filepath.Join(c.DataDir, "team"), admins); err != nil {
		s.lock.Close()
		return nil, fmt.Errorf("role grants: %w", err)
	}
	if s.audit, err = openAudit(filepath.Join(c.DataDir, "audit")); err != nil {
		s.lock.Close()
		return nil, fmt.Errorf("audit log: %w", err)
	}
	var notes []string
	if s.workspaces, notes, err = openWorkspaces(filepath.Join(c.DataDir, "workspaces")); err != nil {
		s.lock.Close()
		return nil, fmt.Errorf("workspaces: %w", err)
	}
	for _, note := range notes {
		fmt.Fprintln(c.Log, "commandem-server:", note)
	}
	if s.objects, notes, err = openObjects(filepath.Join(c.DataDir, "workspaces"), filepath.Join(c.DataDir, "devices")); err != nil {
		s.lock.Close()
		return nil, fmt.Errorf("workspace objects: %w", err)
	}
	for _, note := range notes {
		fmt.Fprintln(c.Log, "commandem-server:", note)
	}
	if !s.grants.deviceBackfillDone() {
		// One time: tie devices confirmed before they carried a subject to
		// the account bound now. Afterward a subjectless device is refused
		// once its email is bound, so a later rebind cannot adopt it.
		if err := s.objects.backfillSubjects(s.grants.subject); err != nil {
			s.lock.Close()
			return nil, fmt.Errorf("device subjects: %w", err)
		}
		if err := s.grants.markDeviceBackfill(); err != nil {
			s.lock.Close()
			return nil, fmt.Errorf("device subjects: %w", err)
		}
	}
	for _, email := range s.grants.dropped {
		// The role this email's binding protected is gone (hand edit,
		// restore, or a config admin removed): its devices end with it.
		if _, err := s.objects.revokeAllFor(email, c.Now()); err != nil {
			s.lock.Close()
			return nil, fmt.Errorf("revoking devices of %s: %w", email, err)
		}
		fmt.Fprintf(c.Log, "commandem-server: the role binding for %s is gone; its devices were revoked\n", email)
	}
	s.started = c.Now()
	s.oidc = &oidcProvider{issuer: c.Issuer, clientID: c.ClientID, clientSecret: c.ClientSecret,
		redirectURL: origin + "/auth/callback", scopes: c.Scopes, client: c.HTTPClient, now: c.Now}

	mux := http.NewServeMux()
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, h)
		s.patterns = append(s.patterns, pattern)
	}
	handle("POST /v1/events", c.Ingress.ServeHTTP)
	// Adding a session route? Update sessionRoutes; the role test fails
	// until the new route is in its matrix.
	handle("GET /auth/login", s.login)
	handle("GET /auth/callback", s.callback)
	handle("POST /auth/logout", s.signedIn(RoleNone, s.logout))
	handle("GET /v1/me", s.signedIn(RoleNone, s.me))
	handle("GET /v1/reviews/pending", s.signedIn(RoleViewer, s.pending))
	handle("GET /v1/reviews/{id}", s.signedIn(RoleViewer, s.review))
	handle("POST /v1/reviews/{id}/notes", s.signedIn(RoleCollaborator, s.note))
	handle("POST /v1/reviews/{id}/decision", s.signedIn(RoleApprover, s.decide))
	handle("GET /v1/admin/grants", s.signedIn(RoleAdmin, s.listGrants))
	handle("PUT /v1/admin/grants/{email}", s.signedIn(RoleAdmin, s.setGrant))
	handle("DELETE /v1/admin/grants/{email}", s.signedIn(RoleAdmin, s.revokeGrant))
	handle("GET /v1/admin/audit", s.signedIn(RoleAdmin, s.readAudit))
	// Shared workspaces. Every {ws} route checks membership after the role:
	// a person outside the workspace gets the same 404 as a missing id.
	// Adding one? Add it to workspaceMatrix in matrix_test.go, or that test
	// fails. /v1/workspaces/{ws}/audiences/... is reserved (404 for now):
	// nothing below may match it.
	// Every workspace route is served to a session and to a device-signed
	// request with the same role and membership rules (dual), except the
	// browser-only device confirmation and the device-only key and board
	// writes, which need a blob signed on the Mac.
	dualRoute := func(need Role, maxBody int64, scoped bool, pattern string, h deviceHandler) {
		handle(pattern, s.dual(pattern, need, maxBody, scoped, h))
	}
	device := func(need Role, maxBody int64, pattern string, h deviceHandler) {
		handle(pattern, s.deviceOnly(pattern, need, maxBody, h))
	}
	top := func(h http.HandlerFunc) deviceHandler {
		return func(w http.ResponseWriter, r *http.Request, _ workspaceRecord, _ deviceRecord, _ []byte) { h(w, r) }
	}
	dualRoute(RoleAdmin, maxActionBody, false, "POST /v1/workspaces", top(s.createWorkspace))
	dualRoute(RoleViewer, 0, false, "GET /v1/workspaces", top(s.listWorkspaces))
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}", asDevice(s.getWorkspace))
	dualRoute(RoleAdmin, maxActionBody, true, "PUT /v1/workspaces/{ws}/members/{email}", asDevice(s.addWorkspaceMember))
	dualRoute(RoleAdmin, maxActionBody, true, "DELETE /v1/workspaces/{ws}/members/{email}", asDevice(s.removeWorkspaceMember))
	dualRoute(RoleAdmin, maxActionBody, true, "POST /v1/workspaces/{ws}/slots", asDevice(s.createSlot))

	handle("POST /v1/enroll", s.enroll)
	handle("GET "+ConfirmPath, s.signedIn(RoleViewer, s.confirmPage))
	handle("POST "+ConfirmPath, s.signedInWith(RoleViewer, s.formCSRF, s.confirmForm))
	handle("POST /v1/devices", s.signedIn(RoleViewer, s.confirmDevice))
	handle("DELETE /v1/devices/{device}", s.signedIn(RoleAdmin, s.revokeDevice))
	handle("GET /v1/me/devices", s.signedIn(RoleNone, s.myDevices))
	handle("DELETE /v1/me/devices/{device}", s.signedIn(RoleNone, s.revokeMyDevice))
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/devices", s.listDevices)
	device(RoleAdmin, 4<<10, "PUT /v1/workspaces/{ws}/root", s.pinRoot)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/root", s.getRoot)
	device(RoleCollaborator, maxKeyBlob, "PUT /v1/workspaces/{ws}/roster", s.putRoster)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/roster", s.getRoster)
	device(RoleCollaborator, maxKeyBlob, "PUT /v1/workspaces/{ws}/keypackets", s.putKeyPacket)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/keypackets", s.listKeyPackets)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/keypackets/{epoch}", s.getKeyPacket)
	device(RoleCollaborator, 16<<10, "PUT /v1/workspaces/{ws}/rewraps/{device}", s.putRewrap)
	device(RoleViewer, 0, "GET /v1/workspaces/{ws}/rewraps", s.listRewraps)
	device(RoleAdmin, maxKeyBlob, "PUT /v1/workspaces/{ws}/recovery-kit", s.putRecoveryKit)
	dualRoute(RoleAdmin, 0, true, "GET /v1/workspaces/{ws}/recovery-kit", s.getRecoveryKit)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/boards", s.listBoards)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/boards/{slot}/{device}", s.getBoard)
	device(RoleCollaborator, maxBoardBody, "PUT /v1/workspaces/{ws}/boards/{slot}/{device}", s.putBoard)
	device(RoleCollaborator, 0, "DELETE /v1/workspaces/{ws}/boards/{slot}/{device}", s.deleteBoard)
	device(RoleCollaborator, 64<<10, "PUT /v1/workspaces/{ws}/freezes/{slot}/{device}", s.putFreeze)
	dualRoute(RoleViewer, 0, true, "GET /v1/workspaces/{ws}/freezes/{slot}/{device}", s.getFreeze)
	device(RoleCollaborator, 0, "GET /v1/workspaces/{ws}/freezes/{slot}/{device}/pending", s.pendingFreeze)
	s.mux = mux
	return s, nil
}

// sessionRoutes is how many routes signedIn guards.
const sessionRoutes = 10

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Close releases the audit log file and the data directory lock.
func (s *Server) Close() error {
	err := s.audit.file.Close()
	s.lock.Close()
	return err
}

const lockFile = ".lock"

// lockDataDir takes the exclusive lock that makes this process the only
// team-mode server on dir. Each process keeps its own copy of the grants and
// writes all of it back, so a second process could restore a role the first
// had revoked. The lock is released when the process exits, however it exits.
func lockDataDir(dir string) (*os.File, error) {
	if err := prepareTeamStorage(dir); err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	path := filepath.Join(dir, lockFile)
	file, err := openTeamFile(path, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return nil, fmt.Errorf("data directory lock: %w", err)
	}
	locked, err := filelock.TryLock(file)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("data directory lock %s: %w (the volume must support file locks)", path, err)
	}
	if !locked {
		file.Close()
		return nil, fmt.Errorf("another commandem-server is already running on %s (it holds %s). Team mode runs one instance per data directory: stop the other instance before starting this one", dir, path)
	}
	return file, nil
}

// parseRequiredClaims reads "name=value" pairs.
func parseRequiredClaims(pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !found || name == "" || value == "" {
			return nil, fmt.Errorf("--required-claim %q must be name=value, for example hd=example.org", pair)
		}
		if old, ok := out[name]; ok && old != value {
			return nil, fmt.Errorf("--required-claim names %q twice with different values", name)
		}
		out[name] = value
	}
	return out, nil
}

func googleIssuer(issuer string) bool {
	u, err := url.Parse(issuer)
	return err == nil && strings.EqualFold(u.Hostname(), "accounts.google.com")
}

// clientAddr is the client address under the shared rule
// (internal/proxyaddr): the peer when not behind a proxy; behind one, the
// configured header's single address, believed only from a loopback peer
// or one in --trusted-proxies, and otherwise the zero address, which
// ServeHTTP refuses.
func (s *Server) clientAddr(r *http.Request) netip.Addr { return s.proxy.Client(r) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Strict-Transport-Security", "max-age=31536000")
	// The server returns JSON and plain text only, so nothing may load,
	// run, frame or submit from a response.
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	// same-origin, not no-referrer: under no-referrer a browser sends
	// "Origin: null" on every non-GET request, which the CSRF check refuses
	// (it broke sign-out). Same-origin posts now carry the real Origin; other
	// sites still get no referrer.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")

	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		// Platform health checks reach the port directly, without the proxy.
		io.WriteString(w, "ok\n")
		return
	}
	if s.c.BehindProxy {
		proto := r.Header.Values("X-Forwarded-Proto")
		if len(proto) != 1 || proto[0] != "https" {
			http.Error(w, "plain HTTP is refused; use https", http.StatusForbidden)
			return
		}
		if !s.clientAddr(r).IsValid() {
			// Not from a trusted proxy, or without exactly one client address
			// in the configured header: a client cannot pick its own key.
			peer := proxyaddr.Peer(r)
			s.untrustedWarned.Do(func() {
				reason := "it is not a trusted proxy (loopback or --trusted-proxies)"
				if s.proxy.TrustsPeer(peer) {
					reason = "its " + s.c.ProxyIPHeader + " header did not hold exactly one address"
				}
				fmt.Fprintf(s.c.Log, "commandem-server: refused a request from %s: %s. If that address is your proxy, add it to --trusted-proxies. Logged once.\n", peer, reason)
			})
			http.Error(w, "trusted proxy client address required", http.StatusForbidden)
			return
		}
	} else if proxyaddr.Peer(r).Unmap().IsLoopback() {
		s.loopbackWarned.Do(func() {
			fmt.Fprintln(s.c.Log, "commandem-server: warning: every request comes from loopback (a tunnel such as cloudflared on this host?) "+
				"and --behind-proxy is not set, so every per-address limit is shared by everyone. "+
				"Set --behind-proxy with --proxy-ip-header CF-Connecting-IP (docs/server-deploy.md).")
		})
	}
	if ok, wait := s.perIP.allow(ipKey(s.clientAddr(r)), s.c.Now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		http.Error(w, "rate limit exceeded for this address", http.StatusTooManyRequests)
		return
	}
	s.mux.ServeHTTP(w, r)
}

type caller struct {
	session session
	role    Role
}

type callerKey struct{}

func who(r *http.Request) caller { return r.Context().Value(callerKey{}).(caller) }

// signedIn wraps a handler with, in order: a valid session, the per-user
// rate limit, the CSRF check for anything that changes state, and the role
// check. The role is read from the grant store on every request, so a
// revocation applies to the very next one.
func (s *Server) signedIn(need Role, next http.HandlerFunc) http.HandlerFunc {
	return s.signedInWith(need, s.csrf, next)
}

// signedInWith is signedIn with its CSRF check named: s.csrf for API calls
// (a header only a same-origin page can set), s.formCSRF for the one HTML
// form (a token field and a required same-origin Origin).
func (s *Server) signedInWith(need Role, csrfCheck func(*http.Request, session) string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := s.c.Now()
		cookie, err := r.Cookie(sessionCookie)
		var sess session
		ok := err == nil
		if ok {
			sess, ok = s.keys.readSession(cookie.Value, now)
		}
		if ok && sess.IssuedAt < s.grants.sessionFloor(sess.Email) {
			ok = false
		}
		if ok {
			// A role belongs to one issuer account. Sign-in binds it, and so
			// does first use here, for a session that predates the binding.
			switch err := s.grants.bindSession(sess.Email, sess.Subject); {
			case errors.Is(err, errSubject):
				ok = false
			case err != nil:
				fmt.Fprintln(s.c.Log, "commandem-server: role grants:", err)
				http.Error(w, "role grants are unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		if !ok {
			http.Error(w, "sign in at /auth/login", http.StatusUnauthorized)
			return
		}
		if allowed, wait := s.perUser.allow(sess.Email, now); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			http.Error(w, "rate limit exceeded for this user", http.StatusTooManyRequests)
			return
		}
		role := s.grants.role(sess.Email)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if reason := csrfCheck(r, sess); reason != "" {
				http.Error(w, reason, http.StatusForbidden)
				return
			}
		}
		if !s.roleAllows(w, r, sess.Email, role, need, now) {
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller{sess, role})))
	}
}

// roleAllows is the role rule shared by the session path (signedIn) and the
// device path (deviceSigned): the role, read from the grant store on this
// request, must be at least need. A refusal answers 403 and, for actions
// that are audited when they succeed, writes a rate-limited denied line.
func (s *Server) roleAllows(w http.ResponseWriter, r *http.Request, email string, role, need Role, now time.Time) bool {
	if role.atLeast(need) {
		return true
	}
	if need.atLeast(RoleCollaborator) {
		s.auditDenied(AuditEntry{Time: stamp(now), Actor: email, Role: string(role), Action: r.Pattern}, now)
	}
	http.Error(w, "your role does not allow this", http.StatusForbidden)
	return false
}

// auditDenied writes a "denied" line, at most a few per actor per window.
func (s *Server) auditDenied(entry AuditEntry, now time.Time) {
	write, suppressed := s.denied.note(entry.Actor, now)
	if !write {
		return
	}
	entry.Outcome, entry.Suppressed = "denied", suppressed
	s.audit.append(entry)
}

// csrf returns why a state-changing request is refused, or "". A cookie is
// sent by the browser on its own; these two checks need something only a
// page from this origin has. The Origin header, when the browser sends one,
// must be this server's. The token header must match the session's token,
// which is only readable from GET /v1/me by a same-origin page.
func (s *Server) csrf(r *http.Request, sess session) string {
	if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		return "cross-origin request refused"
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return "cross-site request refused"
	}
	if !hmac.Equal([]byte(r.Header.Get(csrfHeader)), []byte(s.keys.csrfToken(sess))) {
		return "missing or wrong " + csrfHeader + " header; read csrf_token from GET /v1/me"
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

// readBody decodes a small JSON object and refuses unknown fields.
func readBody(w http.ResponseWriter, r *http.Request, into any) bool {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxActionBody))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	state, nonce, verifier := randomToken(), randomToken(), randomToken()
	challenge := sha256.Sum256([]byte(verifier))
	target, err := s.oidc.authURL(r.Context(), state, nonce, b64.EncodeToString(challenge[:]))
	if err != nil {
		fmt.Fprintln(s.c.Log, "commandem-server:", err)
		http.Error(w, "the identity provider is not reachable", http.StatusServiceUnavailable)
		return
	}
	setCookie(w, loginCookie, s.keys.sealLogin(loginState{State: state, Nonce: nonce, Verifier: verifier,
		Expiry: s.c.Now().Add(loginTTL).UnixMilli()}), loginTTL)
	http.Redirect(w, r, target, http.StatusFound)
}

// admitted applies the email-domain and group restriction to a verified ID token.
func (s *Server) admitted(claims idClaims, raw map[string]json.RawMessage) (string, error) {
	email, ok := NormalizeEmail(claims.Email)
	if !ok || !bool(claims.EmailVerified) {
		// An unverified email is whatever the person typed at the issuer, so
		// it cannot carry a role or prove a domain.
		return "", signInErr("the issuer did not provide a verified email")
	}
	if len(s.c.AllowedEmails) != 0 && !contains(s.c.AllowedEmails, email) {
		return email, signInErr("email is not on the allow list")
	}
	if len(s.c.AllowedDomains) != 0 && !contains(s.c.AllowedDomains, email[strings.LastIndexByte(email, '@')+1:]) {
		return email, signInErr("email domain is not allowed")
	}
	for name, want := range s.claims {
		var got string
		if json.Unmarshal(raw[name], &got) != nil || got != want {
			return email, signInErr("required claim %q is missing or has another value", name)
		}
	}
	if len(s.c.AllowedGroups) != 0 {
		member := false
		for _, group := range groups(raw, s.c.GroupsClaim) {
			member = member || contains(s.c.AllowedGroups, group)
		}
		if !member {
			return email, signInErr("not a member of an allowed group")
		}
	}
	return email, nil
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	now := s.c.Now()
	fail := func(status int, err error) {
		fmt.Fprintln(s.c.Log, "commandem-server:", err)
		setCookie(w, loginCookie, "", 0)
		// One message for every cause: the response must not tell a caller
		// which check failed.
		http.Error(w, "sign-in failed; start again at /auth/login", status)
	}
	cookie, err := r.Cookie(loginCookie)
	if err != nil {
		fail(http.StatusBadRequest, errors.New("sign-in failed: no sign-in in progress for this browser"))
		return
	}
	pending, err := s.keys.openLogin(cookie.Value, now)
	if err != nil {
		fail(http.StatusBadRequest, err)
		return
	}
	query := r.URL.Query()
	if !hmac.Equal([]byte(query.Get("state")), []byte(pending.State)) {
		fail(http.StatusBadRequest, errors.New("sign-in failed: state mismatch"))
		return
	}
	code := query.Get("code")
	if query.Get("error") != "" || code == "" || len(code) > 4096 {
		fail(http.StatusBadRequest, errors.New("sign-in failed: the issuer returned no code"))
		return
	}
	if s.nonces.used(pending.Nonce) {
		fail(http.StatusBadRequest, errors.New("sign-in failed: this sign-in was already completed (replay)"))
		return
	}
	token, err := s.oidc.exchange(r.Context(), code, pending.Verifier)
	var claims idClaims
	var raw map[string]json.RawMessage
	if err == nil {
		claims, raw, err = s.oidc.verifyIDToken(r.Context(), token, pending.Nonce)
	}
	if err != nil {
		status := http.StatusBadGateway
		var refused *signInError
		if errors.As(err, &refused) {
			status = http.StatusForbidden
		}
		fail(status, err)
		return
	}
	email, err := s.admitted(claims, raw)
	if err != nil {
		if email != "" {
			s.auditDenied(AuditEntry{Time: stamp(now), Actor: email, Action: "session.signin"}, now)
		}
		fail(http.StatusForbidden, err)
		return
	}
	if !s.nonces.claim(pending.Nonce, pending.Expiry, now) {
		fail(http.StatusBadRequest, errors.New("sign-in failed: this sign-in was already completed (replay)"))
		return
	}
	// A role belongs to the issuer account that first signed in with the
	// email, not to whoever holds the address later.
	if err := s.grants.bindSubject(email, claims.Subject); errors.Is(err, errSubject) {
		s.auditDenied(AuditEntry{Time: stamp(now), Actor: email, Role: string(s.grants.role(email)),
			Action: "session.signin.subject_mismatch"}, now)
		fail(http.StatusForbidden, signInErr("%s for %s; an Admin can revoke and grant the role again to rebind it", errSubject, email))
		return
	} else if err != nil {
		fail(http.StatusServiceUnavailable, fmt.Errorf("role grants: %w", err))
		return
	}
	if err := s.audit.append(AuditEntry{Time: stamp(now), Actor: email, Role: string(s.grants.role(email)),
		Action: "session.signin", Outcome: "ok"}); err != nil {
		fail(http.StatusServiceUnavailable, fmt.Errorf("audit log: %w", err))
		return
	}
	sess := session{ID: randomToken(), Subject: claims.Subject, Email: email,
		IssuedAt: now.UnixMilli(), Expiry: now.Add(s.c.SessionTTL).UnixMilli()}
	setCookie(w, loginCookie, "", 0)
	setCookie(w, sessionCookie, s.keys.signSession(sess), s.c.SessionTTL)
	http.Redirect(w, r, "/v1/me", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	// Clearing the cookie only asks the browser to forget it. The floor makes
	// the server refuse every copy of it.
	if err := s.grants.endSessions(c.session.Email, s.c.Now().Add(time.Millisecond), maxSessionTTL); err != nil {
		http.Error(w, "could not sign out", http.StatusServiceUnavailable)
		return
	}
	s.audit.append(AuditEntry{Time: stamp(s.c.Now()), Actor: c.session.Email, Role: string(c.role), Action: "session.signout", Outcome: "ok"})
	setCookie(w, sessionCookie, "", 0)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "email": c.session.Email, "role": c.role,
		"csrf_token": s.keys.csrfToken(c.session), "expires_at": stamp(time.UnixMilli(c.session.Expiry))})
}

func (s *Server) pending(w http.ResponseWriter, r *http.Request) {
	limit, cursor, err := workflowingress.ParseReviewQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, safeerr.Clean(err.Error(), "invalid pending review query"), http.StatusBadRequest)
		return
	}
	page, err := s.c.Reviews.Pending(limit, cursor)
	if err != nil {
		fmt.Fprintln(s.c.Log, "commandem-server: pending reviews:", err)
		http.Error(w, "could not read pending reviews", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func reviewError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workflowingress.ErrReviewNotFound):
		http.Error(w, "review not found", http.StatusNotFound)
	case errors.Is(err, workflowingress.ErrReviewDecided):
		http.Error(w, "review already decided", http.StatusConflict)
	case errors.Is(err, workflowingress.ErrReviewFull):
		http.Error(w, "review cannot hold more notes", http.StatusConflict)
	case errors.Is(err, workflowingress.ErrReviewInput):
		http.Error(w, "invalid review input", http.StatusBadRequest)
	default:
		http.Error(w, "could not update the review", http.StatusServiceUnavailable)
	}
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	detail, err := s.c.Reviews.Get(r.PathValue("id"))
	if err != nil {
		reviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// audited writes the audit line before the action runs, so no action exists
// without its line, and adds a "failed" line if the action then fails.
func (s *Server) audited(w http.ResponseWriter, r *http.Request, action, object string, act func() error) bool {
	c := who(r)
	entry := AuditEntry{Time: stamp(s.c.Now()), Actor: c.session.Email, Role: string(c.role), Action: action, Object: object, Outcome: "ok"}
	if err := s.audit.append(entry); err != nil {
		http.Error(w, "audit log unavailable; nothing was changed", http.StatusServiceUnavailable)
		return false
	}
	if err := act(); err != nil {
		entry.Outcome = "failed"
		s.audit.append(entry)
		var refused *statusError
		if errors.Is(err, errConfigAdmin) {
			http.Error(w, safeerr.Clean(errConfigAdmin.Error(), "this admin can only be changed in the server configuration"), http.StatusConflict)
		} else if errors.As(err, &refused) {
			workspaceError(w, refused)
		} else {
			reviewError(w, err)
		}
		return false
	}
	return true
}

func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if !workflowingress.ValidReceiptID(r.PathValue("id")) {
		reviewError(w, workflowingress.ErrReviewNotFound) // nothing a caller typed is logged
		return
	}
	var detail workflowingress.ReviewDetail
	if s.audited(w, r, "review.note", r.PathValue("id"), func() (err error) {
		detail, err = s.c.Reviews.AddNote(r.PathValue("id"), body.Text, who(r).session.Email, s.c.Now())
		return err
	}) {
		writeJSON(w, http.StatusOK, detail)
	}
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision string `json:"decision"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.Decision != workflowingress.DecisionAccepted && body.Decision != workflowingress.DecisionDismissed {
		http.Error(w, `decision must be "accepted" or "dismissed"`, http.StatusBadRequest)
		return
	}
	if !workflowingress.ValidReceiptID(r.PathValue("id")) {
		reviewError(w, workflowingress.ErrReviewNotFound)
		return
	}
	var detail workflowingress.ReviewDetail
	if s.audited(w, r, "review."+body.Decision, r.PathValue("id"), func() (err error) {
		detail, err = s.c.Reviews.Decide(r.PathValue("id"), body.Decision, who(r).session.Email, s.c.Now())
		return err
	}) {
		writeJSON(w, http.StatusOK, detail)
	}
}

func (s *Server) listGrants(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "grants": s.grants.list()})
}

func (s *Server) setGrant(w http.ResponseWriter, r *http.Request) {
	email, ok := NormalizeEmail(r.PathValue("email"))
	var body struct {
		Role Role `json:"role"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if !ok || !validRole(body.Role) {
		http.Error(w, "expected an email and a role of viewer, collaborator, approver or admin", http.StatusBadRequest)
		return
	}
	if len(s.grants.list()) >= maxGrants {
		http.Error(w, "grant limit reached", http.StatusInsufficientStorage)
		return
	}
	if s.audited(w, r, "grant.set."+string(body.Role), email, func() error {
		return s.grants.set(email, body.Role, who(r).session.Email, s.c.Now())
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) revokeGrant(w http.ResponseWriter, r *http.Request) {
	email, ok := NormalizeEmail(r.PathValue("email"))
	if !ok {
		http.Error(w, "expected an email", http.StatusBadRequest)
		return
	}
	var frozen []frozenBoard
	ok = s.audited(w, r, "grant.revoke", email, func() error {
		if _, err := s.grants.revoke(email); err != nil {
			return err
		}
		// Device keys confirmed under this grant end with it.
		var err error
		frozen, err = s.objects.revokeAllFor(email, s.c.Now())
		return err
	})
	s.auditFrozen(r, frozen)
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

// readAudit returns a page of the audit log, newest lines by default.
// next_before, when present, is the "before" value for the page of older
// lines, so every line in the file can be reached.
func (s *Server) readAudit(w http.ResponseWriter, r *http.Request) {
	limit, before := 100, int64(-1)
	query := r.URL.Query()
	if raw := query.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxAuditPage {
			http.Error(w, "audit limit must be between 1 and 500", http.StatusBadRequest)
			return
		}
		limit = n
	}
	if raw := query.Get("before"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			http.Error(w, "audit before must be a next_before value from an earlier page", http.StatusBadRequest)
			return
		}
		before = n
	}
	entries, next, err := s.audit.page(limit, before)
	if errors.Is(err, errAuditCursor) {
		http.Error(w, "audit before must be a next_before value from an earlier page", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "could not read the audit log", http.StatusServiceUnavailable)
		return
	}
	page := map[string]any{"schema_version": 1, "entries": entries}
	if next > 0 {
		page["next_before"] = next
	}
	writeJSON(w, http.StatusOK, page)
}

// LoopbackListenWarning is the startup warning for a server that listens only
// on loopback without --behind-proxy: every request then comes from the
// tunnel's loopback address, so per-address limits are shared by everyone.
// It returns "" when there is nothing to warn about.
func LoopbackListenWarning(listen string, behindProxy bool) string {
	if behindProxy || !LoopbackListen(listen) {
		return ""
	}
	return "commandem-server: warning: listening only on loopback (" + listen + ") without --behind-proxy. " +
		"Behind a local tunnel? Set --behind-proxy with --proxy-ip-header CF-Connecting-IP, or every per-address limit is shared by everyone."
}

// LoopbackListen reports whether a --listen address binds loopback only
// ("localhost" or a loopback IP). An empty host (":8080"), a wildcard or a
// host name other than localhost is not loopback.
func LoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}
