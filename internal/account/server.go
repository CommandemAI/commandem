package account

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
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

	"github.com/CommandemAI/commandem/internal/proxyaddr"
	"github.com/CommandemAI/commandem/internal/safeerr"
	"github.com/CommandemAI/commandem/internal/serverteam"
)

const (
	// The __Host- prefix makes browsers require Secure, Path=/ and no Domain,
	// so a sibling subdomain cannot set or overwrite these cookies.
	sessionCookie = "__Host-commandem_account"
	loginCookie   = "__Host-commandem_account_login"
	// appConfirmCookie carries a finished app sign-in to the confirmation
	// click on the account host.
	appConfirmCookie = "__Host-commandem_account_app_confirm"
	csrfHeader       = "X-Commandem-CSRF"

	// AppRedirect is the only place an app sign-in returns to. It is fixed
	// here, never taken from a request, so there is no redirect to open.
	AppRedirect = "commandem://account/callback"

	loginTTL              = 10 * time.Minute
	appCodeTTL            = time.Minute
	defaultSessionTTL     = 30 * 24 * time.Hour
	defaultAppSessionTTL  = 90 * 24 * time.Hour
	maxSessionTTL         = 180 * 24 * time.Hour
	defaultIPRate         = 120
	defaultAccountRate    = 120
	defaultSignupsPerHour = 300
	maxBody               = 8 << 10
	maxCallbackBody       = 16 << 10
	maxAuditPage          = 500
)

// Config is everything the account service needs. New refuses a config that
// is missing a required part.
type Config struct {
	// PublicURL is the https origin people use, for example
	// https://account.example.org. Provider redirect URIs and the CSRF
	// origin check are derived from it.
	PublicURL string
	// DataDir is the mounted volume: accounts/, audit/ and, with teams,
	// orgs/ and keys/.
	DataDir string

	SessionKey []byte // at least 32 bytes

	// CheckSigningFiles optionally verifies that launch-time signing files still load.
	CheckSigningFiles          func() error
	AppleDomainAssociationFile string

	// At least one provider is required.
	Google *OIDCProvider
	Apple  *OIDCProvider
	GitHub *GitHubProvider

	SessionTTL    time.Duration // browser sessions; default 30 days
	AppSessionTTL time.Duration // the Commandem app's sessions; default 90 days

	// BehindProxy says TLS ends at one reverse proxy in front of this
	// process. ProxyIPHeader is the single header that proxy sets with the
	// client address.
	BehindProxy   bool
	ProxyIPHeader string

	IPRate, AccountRate int // requests per minute; zero selects the default
	// SignupsPerHour and MaxAccounts bound new accounts. Past either,
	// sign-ups are paused; people who have an account still sign in.
	SignupsPerHour, MaxAccounts int

	// EnableTeams turns on organizations, invites and the OIDC issuer.
	// Off, none of those routes exist.
	EnableTeams bool

	// InviteMailer, when set, tells an invited address that an invite is
	// waiting. It is a notice only; nil sends nothing.
	InviteMailer func(to, organization string)

	// Contact is the privacy contact shown in the notice.
	Contact string

	HTTPClient *http.Client     // provider calls; nil selects a strict default
	Now        func() time.Time // test clock
	Log        io.Writer        // sign-in failure causes; nil means stderr
}

// Server is the account service's HTTP handler.
type Server struct {
	c         Config
	origin    string
	keys      keys
	providers map[string]provider
	accounts  *accounts
	audit     *serverteam.AuditLog
	lock      *os.File // DataDir/.lock, held until Close
	perIP     *serverteam.Limiter
	perUser   *serverteam.Limiter
	nonces    onceTable[struct{}]
	appCodes  onceTable[appCode]
	confirmed onceTable[struct{}]
	signups   signupWindow
	ring      *keyring // signing keys: device assertions and, with teams, ID tokens
	perMint   *serverteam.Limiter
	teams     *teams // nil unless EnableTeams
	mux       *http.ServeMux
}

type appCode struct{ account, challenge string }

// signupWindow counts new accounts in the current hour.
type signupWindow struct {
	mu          sync.Mutex
	start       time.Time
	count       int
	loggedPause string
}

// reset advances the window while the caller holds its mutex.
func (w *signupWindow) reset(now time.Time) {
	if now.Sub(w.start) >= time.Hour {
		w.start, w.count = now, 0
		if w.loggedPause == "hourly" {
			w.loggedPause = ""
		}
	}
}

func (s *Server) signupPauseReason() string {
	// The caller holds the signup mutex, in the same order as signIn.
	s.accounts.mu.Lock()
	defer s.accounts.mu.Unlock()
	if len(s.accounts.byID) >= s.accounts.max {
		return "total"
	}
	if s.signups.count >= s.c.SignupsPerHour {
		return "hourly"
	}
	return ""
}

func (s *Server) signIn(provider, subject, email string, now time.Time) (*Account, bool, error) {
	w := &s.signups
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reset(now)
	acct, created, err := s.accounts.signIn(provider, subject, email, now, w.count < s.c.SignupsPerHour)
	if created {
		w.count++
		w.loggedPause = ""
	}
	if errors.Is(err, errSignupsPaused) {
		reason := "hourly"
		if errors.Is(err, errTotalCap) {
			reason = "total"
		}
		if reason != w.loggedPause {
			s.logf("signups paused: %s cap reached", reason)
			w.loggedPause = reason
		}
	}
	return acct, created, err
}

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func New(c Config) (*Server, error) {
	public, err := url.Parse(c.PublicURL)
	if err != nil || public.Scheme != "https" || public.Host == "" || strings.Trim(public.Path, "/") != "" ||
		public.RawQuery != "" || public.Fragment != "" || public.User != nil {
		return nil, errors.New("the account service requires --public-url as an https origin with no path, for example https://account.example.org")
	}
	switch {
	case c.DataDir == "":
		return nil, errors.New("the account service requires --data-dir")
	case len(c.SessionKey) < 32:
		return nil, errors.New("the account service requires a session key of at least 32 bytes")
	case c.Google == nil && c.Apple == nil && c.GitHub == nil:
		return nil, errors.New("the account service requires at least one sign-in provider (Google, GitHub or Apple); it has no passwords")
	case c.BehindProxy && !headerName.MatchString(c.ProxyIPHeader):
		return nil, errors.New("--behind-proxy requires --proxy-ip-header, the one header your proxy sets with the client address")
	case !c.BehindProxy && c.ProxyIPHeader != "":
		return nil, errors.New("--proxy-ip-header is only trusted with --behind-proxy")
	}
	for _, ttl := range []*time.Duration{&c.SessionTTL, &c.AppSessionTTL} {
		if *ttl == 0 {
			*ttl = map[bool]time.Duration{true: defaultSessionTTL, false: defaultAppSessionTTL}[ttl == &c.SessionTTL]
		}
		if *ttl < time.Minute || *ttl > maxSessionTTL {
			return nil, errors.New("session lifetimes must be between 1m and 180 days")
		}
	}
	if c.IPRate <= 0 {
		c.IPRate = defaultIPRate
	}
	if c.AccountRate <= 0 {
		c.AccountRate = defaultAccountRate
	}
	if c.SignupsPerHour <= 0 {
		c.SignupsPerHour = defaultSignupsPerHour
	}
	if c.Contact == "" {
		c.Contact = "privacy@commandem.ai"
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = os.Stderr
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	s := &Server{c: c, origin: "https://" + public.Host, providers: map[string]provider{},
		perIP: serverteam.NewLimiter(c.IPRate, 50_000), perUser: serverteam.NewLimiter(c.AccountRate, 50_000),
		nonces: onceTable[struct{}]{max: 100_000}, appCodes: onceTable[appCode]{max: 10_000}, confirmed: onceTable[struct{}]{max: 10_000}}
	if s.keys, err = deriveKeys(c.SessionKey); err != nil {
		return nil, err
	}
	if c.Google != nil {
		if s.providers[ProviderGoogle], err = newOIDCProvider(ProviderGoogle, *c.Google, c.HTTPClient, c.Now); err != nil {
			return nil, err
		}
	}
	if c.Apple != nil {
		if s.providers[ProviderApple], err = newOIDCProvider(ProviderApple, *c.Apple, c.HTTPClient, c.Now); err != nil {
			return nil, err
		}
	}
	if c.GitHub != nil {
		if s.providers[ProviderGitHub], err = newGitHubProvider(*c.GitHub, c.HTTPClient); err != nil {
			return nil, err
		}
	}
	// One instance per data directory: this process keeps the only copy of
	// the indexes, so a second writer could undo a deletion or a removal.
	if s.lock, err = serverteam.LockDataDir(c.DataDir); err != nil {
		return nil, err
	}
	fail := func(err error) (*Server, error) {
		s.Close()
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(c.DataDir, serverteam.RestoreMarker)); !errors.Is(err, os.ErrNotExist) {
		return fail(fmt.Errorf("%s holds an unfinished restore (%s is present): the files in it are incomplete. Empty the directory and run restore again", c.DataDir, serverteam.RestoreMarker))
	}
	if s.accounts, err = openAccounts(filepath.Join(c.DataDir, "accounts"), c.MaxAccounts, c.Log); err != nil {
		return fail(fmt.Errorf("accounts: %w", err))
	}
	if s.ring, err = openKeyring(filepath.Join(c.DataDir, "keys"), c.Now()); err != nil {
		return fail(fmt.Errorf("signing keys: %w", err))
	}
	s.perMint = serverteam.NewLimiter(mintsPerMinute, 50_000)
	if s.audit, err = serverteam.OpenAuditLog(filepath.Join(c.DataDir, "audit")); err != nil {
		return fail(fmt.Errorf("audit log: %w", err))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /.well-known/apple-developer-domain-association.txt", s.appleDomainAssociation)
	mux.HandleFunc("GET /account", s.accountPage)
	mux.HandleFunc("GET /auth/login/{provider}", s.login)
	mux.HandleFunc("GET /auth/callback/{provider}", s.callback)
	mux.HandleFunc("POST /auth/callback/{provider}", s.callback)
	mux.HandleFunc("GET /auth/app/confirm", s.appConfirmPage)
	mux.HandleFunc("POST /auth/app/confirm", s.appConfirmClick)
	mux.HandleFunc("POST /auth/app/token", s.appToken)
	mux.HandleFunc("POST /auth/link/{provider}", s.signedIn(s.link))
	mux.HandleFunc("POST /auth/logout", s.signedIn(s.logout))
	mux.HandleFunc("GET /v1/me", s.signedIn(s.me))
	mux.HandleFunc("POST /v1/account/delete", s.signedIn(s.deleteAccount))
	s.deviceRoutes(mux)
	if c.EnableTeams {
		if s.teams, err = openTeams(s, mux); err != nil {
			return fail(err)
		}
	}
	s.mux = mux
	return s, nil
}

// Close releases the audit log files and the data directory lock.
func (s *Server) Close() error {
	var err error
	if s.teams != nil {
		s.teams.close()
	}
	if s.audit != nil {
		err = s.audit.Close()
	}
	if s.lock != nil {
		s.lock.Close()
	}
	return err
}

func (s *Server) logf(format string, a ...any) {
	fmt.Fprintf(s.c.Log, "commandem-server: "+format+"\n", a...)
}

func (s *Server) record(actor, action, object, outcome string) error {
	return s.audit.Append(serverteam.AuditEntry{Time: stamp(s.c.Now()), Actor: actor, Action: action, Object: object, Outcome: outcome})
}

// clientAddr trusts proxy metadata only from a loopback peer: the shared
// rule (internal/proxyaddr) with no other trusted network.
func (s *Server) clientAddr(r *http.Request) netip.Addr {
	return proxyaddr.Rule{BehindProxy: s.c.BehindProxy, Header: s.c.ProxyIPHeader}.Client(r)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Strict-Transport-Security", "max-age=31536000")
	// Pages are plain HTML with forms that post back here: no script, no
	// style, no image, no frame.
	h.Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	// same-origin: a same-origin form POST then carries its real Origin (under
	// no-referrer browsers send "Origin: null", which the strict check below
	// refuses), while any cross-origin navigation, such as the redirect to
	// Google, GitHub or Apple, still carries no Referer.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")

	addr := s.clientAddr(r)
	if s.c.BehindProxy {
		if !addr.IsValid() {
			http.Error(w, "trusted proxy client address required", http.StatusForbidden)
			return
		}
		proto := r.Header.Values("X-Forwarded-Proto")
		if len(proto) != 1 || proto[0] != "https" {
			http.Error(w, "plain HTTP is refused; use https", http.StatusForbidden)
			return
		}
	}
	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		s.health(w)
		return
	}
	// The address is used for this limit and nowhere else; it is not stored.
	if ok, wait := s.perIP.Allow(serverteam.IPKey(addr), s.c.Now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		http.Error(w, "rate limit exceeded for this address", http.StatusTooManyRequests)
		return
	}
	s.mux.ServeHTTP(w, r)
}

type caller struct {
	account *Account
	session Session
	cookie  bool // signed in by browser cookie, not by the app's bearer token
}

type callerKey struct{}

func who(r *http.Request) caller { return r.Context().Value(callerKey{}).(caller) }

// authenticate reads the session from the app's bearer token or, failing
// that, the browser cookie.
func (s *Server) authenticate(r *http.Request) (caller, bool) {
	now := s.c.Now()
	if header := r.Header.Get("Authorization"); header != "" {
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || len(token) > 128 {
			return caller{}, false
		}
		a, sess, ok := s.accounts.lookup(token, now)
		// A browser cookie's value is not accepted as a bearer token: the
		// two kinds differ in what protects them.
		return caller{account: a, session: sess}, ok && sess.Kind == "app"
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || len(cookie.Value) > 128 {
		return caller{}, false
	}
	a, sess, ok := s.accounts.lookup(cookie.Value, now)
	return caller{account: a, session: sess, cookie: true}, ok && sess.Kind == "web"
}

func formRequest(r *http.Request) bool {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return contentType == "application/x-www-form-urlencoded"
}

// signedIn wraps a handler with a valid session, the per-account rate limit
// and, for a browser session changing state, the CSRF check.
func (s *Server) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.authenticate(r)
		if !ok {
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		if allowed, wait := s.perUser.Allow(c.account.ID, s.c.Now()); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(wait))
			http.Error(w, "rate limit exceeded for this account", http.StatusTooManyRequests)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			if c.cookie {
				if reason := s.csrf(r, c.session); reason != "" {
					s.record(c.account.ID, "csrf.refused", s.describeOrigin(r), reason)
					http.Error(w, reason, http.StatusForbidden)
					return
				}
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
	}
}

// csrf returns why a state-changing browser request is refused, or "". A
// cookie is sent by the browser on its own; these checks need something
// only a page from this origin has: the session's token, in the header or,
// for the plain HTML forms, a form field.
func (s *Server) csrf(r *http.Request, sess Session) string {
	if reason := s.originRefusal(r); reason != "" {
		return reason
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return "cross-site request refused"
	}
	token := r.Header.Get(csrfHeader)
	if token == "" && formRequest(r) {
		if r.ParseForm() != nil {
			return "invalid form"
		}
		token = r.PostForm.Get("csrf")
	}
	if !hmac.Equal([]byte(token), []byte(s.keys.csrfToken(sess.Hash))) {
		return "missing or wrong " + csrfHeader + " header; read csrf_token from GET /v1/me"
	}
	return ""
}

// originRefusal returns why the Origin header refuses a state-changing
// request, or "". An absent Origin passes (the other checks and the token
// still apply). Anything else must equal this service's origin exactly,
// including the literal "null", which a browser sends only under
// Referrer-Policy no-referrer or from a sandboxed or opaque context.
func (s *Server) originRefusal(r *http.Request) string {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == s.origin {
		return ""
	}
	return "cross-origin request refused: received Origin " + s.describeOrigin(r) + ", expected " + s.origin
}

// describeOrigin names the request's Origin as scheme and host only, "null",
// or "none", capped in length. Origins are not secret; nothing else from the
// request is included.
func (s *Server) describeOrigin(r *http.Request) string {
	origin := r.Header.Get("Origin")
	switch origin {
	case "":
		return "none"
	case "null":
		return "null"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "unparseable"
	}
	out := u.Scheme + "://" + u.Host
	if len(out) > 100 {
		out = out[:100]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x21 || r > 0x7e {
			return '?'
		}
		return r
	}, out)
}

func confirmActor(*http.Request) string { return "" }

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
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}

func setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration, sameSite http.SameSite) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true,
		SameSite: sameSite, MaxAge: int(maxAge.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) redirectURI(name string) string { return s.origin + "/auth/callback/" + name }

var (
	challengeShape = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	appStateShape  = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// begin starts a sign-in at a provider and hands the browser the sealed
// pending state.
func (s *Server) begin(w http.ResponseWriter, r *http.Request, pending loginState) {
	p := s.providers[pending.Provider]
	if p == nil {
		http.Error(w, "that sign-in provider is not offered here", http.StatusNotFound)
		return
	}
	pending.State, pending.Nonce, pending.Verifier = randomToken(), randomToken(), randomToken()
	pending.Expiry = s.c.Now().Add(loginTTL).UnixMilli()
	target, err := p.authURL(r.Context(), s.redirectURI(pending.Provider), pending.State, pending.Nonce, s256(pending.Verifier))
	if err != nil {
		s.logf("%s sign-in: %v", pending.Provider, err)
		http.Error(w, "the sign-in provider is not reachable", http.StatusServiceUnavailable)
		return
	}
	// Apple returns with a cross-site POST, which a Lax cookie does not ride
	// along with. Its pending state is sealed, short-lived and bound to
	// state, so None is safe for that one cookie.
	sameSite := http.SameSiteLaxMode
	if p.formPost() {
		sameSite = http.SameSiteNoneMode
	}
	setCookie(w, loginCookie, s.keys.sealLogin(pending), loginTTL, sameSite)
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	pending := loginState{Provider: r.PathValue("provider")}
	q := r.URL.Query()
	if q.Has("app_challenge") || q.Has("app_state") {
		// The Commandem app started this sign-in with its own PKCE pair.
		pending.AppChallenge, pending.AppState = q.Get("app_challenge"), q.Get("app_state")
		if !challengeShape.MatchString(pending.AppChallenge) || !appStateShape.MatchString(pending.AppState) {
			http.Error(w, "invalid app sign-in request", http.StatusBadRequest)
			return
		}
	}
	s.begin(w, r, pending)
}

// link starts adding a provider to the signed-in account. It is a POST
// behind the CSRF check: if another site could start it, that site could
// attach its own provider account to this person's.
func (s *Server) link(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	if !c.cookie {
		http.Error(w, "link a provider from the account page in a browser", http.StatusBadRequest)
		return
	}
	s.begin(w, r, loginState{Provider: r.PathValue("provider"), LinkAccount: c.account.ID, LinkSession: c.session.Hash})
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	now := s.c.Now()
	name := r.PathValue("provider")
	p := s.providers[name]
	fail := func(message string, cause error) {
		s.logf("%s sign-in failed: %v", name, cause)
		setCookie(w, loginCookie, "", 0, http.SameSiteLaxMode)
		// One status for every cause. The message names a cause only when
		// the person can act on it, and only after the provider has
		// vouched for them.
		if message == "" {
			message = "sign-in failed; start again"
		}
		http.Error(w, message, http.StatusBadRequest)
	}
	if p == nil || p.formPost() != (r.Method == http.MethodPost) {
		fail("", errors.New("no such callback"))
		return
	}
	cookie, err := r.Cookie(loginCookie)
	if err != nil {
		fail("", errors.New("no sign-in in progress for this browser"))
		return
	}
	pending, err := s.keys.openLogin(cookie.Value, now)
	if err != nil {
		fail("", err)
		return
	}
	answer := r.URL.Query()
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, maxCallbackBody)
		if !formRequest(r) || r.ParseForm() != nil {
			fail("", errors.New("the provider's post was not a form"))
			return
		}
		// Only the body counts for a posted answer. Apple also posts the
		// person's name on first sign-in; it is not read, because no name
		// is stored.
		answer = r.PostForm
	}
	if pending.Provider != name || !hmac.Equal([]byte(answer.Get("state")), []byte(pending.State)) {
		fail("", errors.New("state mismatch"))
		return
	}
	code := answer.Get("code")
	if answer.Get("error") != "" || code == "" || len(code) > 4096 {
		fail("", errors.New("the provider returned no code"))
		return
	}
	if s.nonces.has(pending.Nonce) {
		fail("", errors.New("this sign-in was already completed (replay)"))
		return
	}
	proved, err := p.complete(r.Context(), s.redirectURI(name), code, pending.Verifier, pending.Nonce)
	if err != nil {
		fail("", err)
		return
	}
	// ASCII only: Unicode case folding maps some non-ASCII letters onto
	// ASCII ones, which would let a different address land on someone
	// else's account.
	email, ok := serverteam.NormalizeEmail(proved.Email)
	if !ok || proved.Subject == "" || len(proved.Subject) > 255 {
		fail("", errors.New("the provider's email or subject is not usable"))
		return
	}
	if !s.nonces.put(pending.Nonce, struct{}{}, pending.Expiry, now) {
		fail("", errors.New("this sign-in was already completed (replay)"))
		return
	}
	setCookie(w, loginCookie, "", 0, http.SameSiteLaxMode)

	if pending.LinkAccount != "" {
		// The session that asked must still exist: signing out, or deleting
		// the account, cancels a link in flight.
		asker, _, live := s.accounts.lookupHash(pending.LinkSession, now)
		if !live || asker.ID != pending.LinkAccount {
			fail("", errors.New("the session that started this link has ended"))
			return
		}
		switch _, err := s.accounts.link(pending.LinkAccount, name, proved.Subject, email, now); {
		case errors.Is(err, errIdentityTaken):
			fail("That "+providerLabel[name]+" sign-in already belongs to another Commandem account.", err)
		case errors.Is(err, errEmailTaken):
			fail("The email on that "+providerLabel[name]+" sign-in belongs to another Commandem account.", err)
		case errors.Is(err, errTooMany):
			fail("This account has the most sign-in providers it can hold.", err)
		case err != nil:
			fail("", err)
		default:
			s.record(pending.LinkAccount, "identity.link", name, "ok")
			http.Redirect(w, r, "/account", http.StatusSeeOther)
		}
		return
	}

	acct, created, err := s.signIn(name, proved.Subject, email, now)
	switch {
	case errors.Is(err, errEmailTaken):
		fail("A Commandem account already uses this email with a different sign-in. Sign in the way you did before, then link "+providerLabel[name]+" from your account page.", err)
		return
	case errors.Is(err, errSignupsPaused):
		fail("Sign-ups are paused for now. Please try again later.", err)
		return
	case err != nil:
		fail("", err)
		return
	}
	if created {
		s.record(acct.ID, "account.create", name, "ok")
	}
	if pending.AppChallenge != "" {
		// Whoever built the link chose the challenge, and a provider that
		// already trusts this browser may answer without asking. So the app
		// is not called yet: the person confirms on this host first.
		confirm := appConfirm{Account: acct.ID, Challenge: pending.AppChallenge, State: pending.AppState,
			Nonce: randomToken(), Expiry: now.Add(loginTTL).UnixMilli()}
		setCookie(w, appConfirmCookie, s.keys.sealConfirm(confirm), loginTTL, http.SameSiteLaxMode)
		http.Redirect(w, r, "/auth/app/confirm", http.StatusSeeOther)
		return
	}
	token, _, err := s.accounts.newSession(acct.ID, "web", now, s.c.SessionTTL)
	if err != nil {
		fail("", err)
		return
	}
	if err := s.record(acct.ID, "session.signin", name, "ok"); err != nil {
		fail("", err)
		return
	}
	setCookie(w, sessionCookie, token, s.c.SessionTTL, http.SameSiteLaxMode)
	target := "/account"
	if s.teams != nil {
		// A team server sent this browser here to sign in: go back to its request.
		if resume := s.teams.resume(w, r); resume != "" {
			target = resume
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// appConfirmPage asks the person to confirm that they are signing in to the
// Commandem app. It issues nothing.
func (s *Server) appConfirmPage(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(appConfirmCookie)
	var confirm appConfirm
	if err == nil {
		confirm, err = s.keys.openConfirm(cookie.Value, s.c.Now())
	}
	acct := (*Account)(nil)
	if err == nil {
		acct = s.accounts.get(confirm.Account)
	}
	if err != nil || acct == nil {
		http.Error(w, "this sign-in request has expired; start again from the app", http.StatusBadRequest)
		return
	}
	// The click ends in a redirect to the app's scheme, which form-action
	// would otherwise refuse.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self' commandem:; frame-ancestors 'none'; base-uri 'none'")
	s.page(w, "confirm", map[string]any{"Email": acct.PrimaryEmail(), "CSRF": s.keys.confirmToken(confirm)})
}

// appConfirmClick is the click. It needs the sealed cookie the provider
// return set, the form token that page carried, and a same-origin POST.
func (s *Server) appConfirmClick(w http.ResponseWriter, r *http.Request) {
	now := s.c.Now()
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if reason := s.originRefusal(r); reason != "" {
		s.record(confirmActor(r), "csrf.refused", s.describeOrigin(r), reason)
		http.Error(w, reason, http.StatusForbidden)
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	cookie, err := r.Cookie(appConfirmCookie)
	var confirm appConfirm
	if err == nil {
		confirm, err = s.keys.openConfirm(cookie.Value, now)
	}
	if err != nil || !formRequest(r) || r.ParseForm() != nil ||
		!hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(s.keys.confirmToken(confirm))) {
		http.Error(w, "this sign-in request is not valid; start again from the app", http.StatusForbidden)
		return
	}
	// The confirmation is spent by the first click, even a replay of the cookie.
	if !s.confirmed.put(confirm.Nonce, struct{}{}, confirm.Expiry, now) {
		http.Error(w, "this sign-in request was already used", http.StatusForbidden)
		return
	}
	setCookie(w, appConfirmCookie, "", 0, http.SameSiteLaxMode)
	code := randomToken()
	if s.accounts.get(confirm.Account) == nil || !s.appCodes.put(code, appCode{confirm.Account, confirm.Challenge}, now.Add(appCodeTTL).UnixMilli(), now) {
		http.Error(w, "could not sign in; start again from the app", http.StatusServiceUnavailable)
		return
	}
	target, _ := withQuery(AppRedirect, url.Values{"code": {code}, "state": {confirm.State}})
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// appToken trades the app's one-time code and PKCE verifier for its session
// token. The app keeps that token in the Keychain.
func (s *Server) appToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
	}
	if !readBody(w, r, &in) {
		return
	}
	now := s.c.Now()
	pending, ok := s.appCodes.take(in.Code, now)
	if !ok || !hmac.Equal([]byte(s256(in.Verifier)), []byte(pending.challenge)) {
		http.Error(w, "invalid or expired code", http.StatusBadRequest)
		return
	}
	token, sess, err := s.accounts.newSession(pending.account, "app", now, s.c.AppSessionTTL)
	if err != nil {
		http.Error(w, "invalid or expired code", http.StatusBadRequest)
		return
	}
	s.record(pending.account, "session.signin", "app", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "token": token,
		"expires_at": stamp(time.UnixMilli(sess.Expiry)), "account": s.describe(s.accounts.get(pending.account))})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	if err := s.accounts.endSession(c.account.ID, c.session.Hash); err != nil {
		http.Error(w, "could not sign out", http.StatusServiceUnavailable)
		return
	}
	s.record(c.account.ID, "session.signout", "", "ok")
	s.done(w, r, c)
}

// done ends a request that ended the session: a browser form goes back to
// the first page, an API caller gets 204.
func (s *Server) done(w http.ResponseWriter, r *http.Request, c caller) {
	s.doneTo(w, r, c, "/")
}

// doneTo is done with the browser landing page chosen by the caller.
// Sign-out returns to the plain first page. Account deletion returns to
// that page with a confirmation the account is gone.
func (s *Server) doneTo(w http.ResponseWriter, r *http.Request, c caller, next string) {
	if c.cookie {
		setCookie(w, sessionCookie, "", 0, http.SameSiteLaxMode)
	}
	if formRequest(r) {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type accountView struct {
	ID         string         `json:"id"`
	Created    string         `json:"created"`
	Email      string         `json:"email"`
	Emails     []string       `json:"emails"`
	Identities []identityView `json:"identities"`
}

type identityView struct {
	Provider string `json:"provider"`
	LinkedAt string `json:"linked_at"`
}

func (s *Server) describe(a *Account) accountView {
	view := accountView{ID: a.ID, Created: a.Created, Email: a.PrimaryEmail(), Emails: []string{}, Identities: []identityView{}}
	for _, e := range a.Emails {
		view.Emails = append(view.Emails, e.Address)
	}
	for _, i := range a.Identities {
		view.Identities = append(view.Identities, identityView{i.Provider, i.LinkedAt})
	}
	return view
}

func (s *Server) offered() []string {
	names := []string{}
	for _, name := range providerOrder {
		if s.providers[name] != nil {
			names = append(names, name)
		}
	}
	return names
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	out := map[string]any{"schema_version": 1, "account": s.describe(c.account), "providers": s.offered(),
		"session": map[string]string{"kind": c.session.Kind, "expires_at": stamp(time.UnixMilli(c.session.Expiry))}}
	if c.cookie {
		out["csrf_token"] = s.keys.csrfToken(c.session.Hash)
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteAccount removes the account and everything stored about it, at
// once. The audit line keeps the account id only, which names nobody.
func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	c := who(r)
	confirm := ""
	if formRequest(r) {
		if r.ParseForm() != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		confirm = r.PostForm.Get("confirm")
	} else {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if !readBody(w, r, &in) {
			return
		}
		confirm = in.Confirm
	}
	if confirm != "delete" {
		http.Error(w, `confirm with "delete"`, http.StatusBadRequest)
		return
	}
	if s.teams != nil {
		if err := s.teams.leaveAll(c.account); err != nil {
			var refused *leaveRefusal
			if errors.As(err, &refused) {
				http.Error(w, safeerr.Clean(refused.Error(), "you cannot leave this organization yet"), http.StatusConflict)
			} else {
				s.logf("delete account: %v", err)
				http.Error(w, "could not delete the account", http.StatusServiceUnavailable)
			}
			return
		}
	}
	if err := s.accounts.remove(c.account.ID); err != nil {
		http.Error(w, "could not delete the account", http.StatusServiceUnavailable)
		return
	}
	s.record(c.account.ID, "account.delete", "", "ok")
	// A browser form must land somewhere that says the account is gone.
	// The API caller still gets 204 from doneTo.
	s.doneTo(w, r, c, "/?deleted=1")
}
