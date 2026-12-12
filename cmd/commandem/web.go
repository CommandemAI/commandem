package main

// `commandem web` serves a mobile-responsive web dashboard for project
// status and dispatch. Unlike `commandem control` (loopback-only,
// read-only verb allowlist), the web surface is designed for use on
// a phone or tablet on a local network:
//
//   - Binds this Mac (127.0.0.1) and the Tailscale interface address(es)
//     on port 7375 by default; with no Tailscale it is this Mac only, and
//     the startup line says so. The local network is an explicit opt-in
//     (--listen-lan, or an explicit --listen address). Every bound address
//     serves HTTPS with the Mac's pinned certificate; plain HTTP is accepted
//     only on loopback and over Tailscale (web_transport.go). The bearer
//     token is the auth gate in every case.
//
//   - Bearer-token authentication on every request except /healthz.
//     The browser prompts for the token on first load and stores it
//     in localStorage (survives refresh AND tab close, so a phone
//     dashboard doesn't re-prompt every visit).
//
//   - Dispatch is by subprocess (same as control.go): each accepted
//     /api/dispatch request spawns `commandem <verb> <project>` and
//     inherits all per-verb safety guardrails.
//
//   - Token-bucket rate limit: 60/min per IP (same pattern as
//     control.go).
//
//   - Graceful shutdown on SIGINT/SIGTERM.

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/devicelink"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/safeerr"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/theme"
	commandemweb "github.com/CommandemAI/commandem/web"
)

const (
	// webDefaultListen is empty: the bind policy (web_bind.go) decides. The
	// default is this Mac and Tailscale only; --listen-lan or an explicit
	// --listen opts in to the local network.
	webDefaultListen = ""
	webDefaultRate   = 60 // requests per minute per remote IP
	// webMinTokenLen is the hard floor for the bearer token on the
	// LAN-exposed dashboard; webDispatchTokenLen is the stronger floor
	// required to enable mutating dispatch (run/stop over plaintext LAN).
	webMinTokenLen      = 16
	webDispatchTokenLen = 32
)

func cmdWeb(cmd *cobra.Command, _ []string) int {
	if rotate, _ := cmd.Flags().GetBool("rotate-cert"); rotate {
		yes, _ := cmd.Flags().GetBool("yes")
		return webRotateCert(yes)
	}
	listen, _ := cmd.Flags().GetString("listen")
	listenLAN, _ := cmd.Flags().GetBool("listen-lan")
	tokenFile, _ := cmd.Flags().GetString("token-file")
	intervalStr, _ := cmd.Flags().GetString("interval")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}

	allowDispatch, _ := cmd.Flags().GetBool("allow-dispatch")

	if tokenFile == "" {
		fmt.Fprintln(os.Stderr,
			"commandem: --token-file is required (path to a file whose contents are the bearer token).")
		return 2
	}
	token, err := readControlToken(tokenFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if verr := validateWebToken(token, allowDispatch); verr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", verr)
		return 2
	}

	binPath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: locate self: %v\n", err)
		return 1
	}

	portFlag, _ := cmd.Flags().GetString("port")
	addrFile, _ := cmd.Flags().GetString("addr-file")
	plan, perr := planWebPort(listen, listenLAN, portFlag, net.InterfaceAddrs)
	if perr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", perr)
		return 2
	}
	events, _ := cmd.Flags().GetBool("events")
	httpSrv, startErr := buildWebServerEvents(plan.Addrs[0], token, binPath, interval, allowDispatch, events)
	if startErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", startErr)
		return 1
	}
	lns, lerr := plan.Listen()
	if lerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: server error: %v\n", lerr)
		return 1
	}
	if err := reportWebBound(lns, addrFile, os.Stderr); err != nil {
		for _, l := range lns {
			_ = l.Close()
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Binary-swap watchdog (roadmap Mission m-95821360): exit cleanly when
	// ~/go/bin/commandem is replaced underneath this long-lived process
	// (e.g. the post-commit hook's `make install-native`), so a stale
	// binary doesn't keep serving the phone/web dashboard indefinitely.
	// swapped grants the graceful-shutdown goroutine below a longer grace
	// window than a plain Ctrl-C gets, so an in-flight /api/chat stream
	// isn't needlessly cut off by a maintenance exit nobody is waiting on.
	var swapped atomic.Bool
	startBinaryWatch(ctx, cancel, "web", "", "", &swapped)

	// Start the Web Push attention watcher (tied to the shutdown ctx). Inert
	// until a browser subscribes; recovered through webRootHandler.
	startWebPushWatcher(ctx, httpSrv)

	go func() {
		<-ctx.Done()
		shutdownCtx, c2 := context.WithTimeout(context.Background(), webShutdownTimeout(&swapped))
		defer c2()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	dispatchState := "status-only (dispatch disabled)"
	if allowDispatch {
		dispatchState = "DISPATCH ENABLED (ack/snooze/open/run/stop/kill)"
	}
	fmt.Fprintf(os.Stderr,
		"commandem: web dashboard %s (bearer-token auth; refresh %s; %s)\n",
		plan.Summary(), interval, dispatchState)
	if err := serveWebTransportBinds(httpSrv, lns); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: server error: %v\n", err)
		return 1
	}
	return 0
}

// validateWebToken enforces the bearer-token length floor for the
// LAN-exposed dashboard: a hard minimum always, and a stronger one when
// mutating dispatch is enabled (a weak token + LAN dispatch is the
// dangerous combination). Shared by the standalone `web` verb and the
// daemon's in-process web subsystem so the floor can't drift between them.
func validateWebToken(token string, allowDispatch bool) error {
	n := len(strings.TrimSpace(token))
	if n < webMinTokenLen {
		return fmt.Errorf("bearer token is too short (%d chars; need >= %d); generate one with `openssl rand -hex 32`", n, webMinTokenLen)
	}
	if allowDispatch && n < webDispatchTokenLen {
		return fmt.Errorf("--allow-dispatch requires a strong token (%d chars; need >= %d) since it exposes run/stop over the LAN; generate one with `openssl rand -hex 32`", n, webDispatchTokenLen)
	}
	return nil
}

// buildWebServer creates an *http.Server for the web dashboard,
// configured with the given listen address, bearer token, binary path
// for dispatch subprocesses, and status refresh interval. The server
// is ready to serve but not yet started (caller calls ListenAndServe).
// Used by both the standalone cmdWeb and the consolidated daemon.
func buildWebServer(listen, token, binPath string, interval time.Duration, allowDispatch bool) (*http.Server, error) {
	return buildWebServerEvents(listen, token, binPath, interval, allowDispatch, false)
}

// buildWebServerEvents is buildWebServer plus the opt-in event stream.
func buildWebServerEvents(listen, token, binPath string, interval time.Duration, allowDispatch, events bool) (*http.Server, error) {
	srv := newWebServer(webConfig{
		Token:         token,
		BinPath:       binPath,
		Interval:      interval,
		Rate:          webDefaultRate,
		AllowDispatch: allowDispatch,
		Events:        events,
	})
	return &http.Server{
		Addr:              listen,
		Handler:           webRootHandler{Handler: gzipAPIResponses(srv), server: srv},
		ReadHeaderTimeout: 5 * time.Second,
		// web binds 0.0.0.0 (LAN/Tailscale), so misbehaving peers are
		// plausible on a days-up server: bound idle/read/write so one
		// can't pin a handler or hold an fd. WriteTimeout must exceed the
		// SLOWEST synchronous handler: /api/conduct/plan's 120s decompose
		// ceiling (it includes an LLM call), not just the 60s dispatch
		// subprocess -- a WriteTimeout below it would kill the response
		// mid-write on a slow plan.
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 150 * time.Second,
		IdleTimeout:  180 * time.Second,
	}, nil
}

// gzipAPIResponses compresses GET /api/* JSON responses when the client
// advertises gzip support (every URLSession-based client -- including the
// iOS app -- sends Accept-Encoding: gzip by default and decodes it
// transparently, as does Go's http.Client and curl --compressed).
//
// Measured trigger (TestFlight "loads too slowly" report): GET /api/session
// for a real, active transcript returned a 637KB UNCOMPRESSED JSON body even
// over loopback; JSON compresses 5-10x with gzip, which is the single
// largest lever on a real network link (Tailscale/cellular) where transfer
// time, not local parsing, dominates perceived load time.
//
// Scoped tightly to avoid any interaction with the rest of the surface:
// GET only (every mutating/dispatch call is POST) and under /api/ only (the
// static PWA shell/icons are already small or pre-compressed, and must stay
// byte-identical for the service worker's cache). The one streaming response
// on this server, POST /api/chat, is never touched -- it is neither GET nor
// would a buffering gzip.Writer be safe there: the chat proxy flushes NDJSON
// per event (flushWriter), and gzip.Writer must not sit between that Write
// and the wire or it defeats the flush (events would arrive in bursts
// instead of as the model produces them).
func gzipAPIResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/api/") ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gzw := &gzipResponseWriter{ResponseWriter: w}
		defer gzw.Close()
		next.ServeHTTP(gzw, r)
	})
}

// gzipResponseWriter defers creating the gzip.Writer until the real status
// code is known: a bodyless response (304 Not Modified -- the ETag fast path
// GET /api/session already uses, or 204) must pass through UNCOMPRESSED and
// must not claim Content-Encoding: gzip, or a client would try to gzip-
// decode zero bytes (or a 304's absent body) and fail.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (g *gzipResponseWriter) WriteHeader(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if status == http.StatusNotModified || status == http.StatusNoContent {
		g.bypass = true
		g.ResponseWriter.WriteHeader(status)
		return
	}
	h := g.ResponseWriter.Header()
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	// The original Content-Length (if the handler set one) describes the
	// UNCOMPRESSED body; leaving it would mismatch the compressed bytes
	// actually written. net/http falls back to chunked transfer, which
	// every HTTP/1.1+ client (including URLSession) handles natively.
	h.Del("Content-Length")
	g.gz = gzip.NewWriter(g.ResponseWriter)
	g.ResponseWriter.WriteHeader(status)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.bypass {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

func (g *gzipResponseWriter) Close() error {
	if g.gz != nil {
		return g.gz.Close()
	}
	return nil
}

type webConfig struct {
	Token    string
	BinPath  string
	Interval time.Duration
	Rate     int
	// AllowDispatch gates the mutating /api/dispatch endpoint
	// (ack/snooze/open/run/stop/kill, which spawn `commandem <verb>`
	// subprocesses). Default false: the LAN-exposed dashboard is
	// status-only unless the operator explicitly opts in, so a stray
	// network peer with the token still cannot run/stop processes.
	AllowDispatch bool
	// Events mounts the live change-notification stream (ConnectRPC,
	// web_events.go). Off by default: without it the Connect path is a 404.
	Events bool
}

type webServer struct {
	cfg webConfig
	// events and eventsHandler are nil unless cfg.Events is set.
	events        *eventsHub
	eventsHandler http.Handler
	// bridgeGather replaces gatherBridge in tests (nil in production).
	bridgeGather func(context.Context) bridgeInput
	// news defaults to process-wide bounded read admission; private test seams
	// do not add a public configuration or authorization bypass.
	news projectNewsRuntime
	// devices authenticates per-device tokens minted by `commandem pair`
	// (devices.json, hash-only). Additive to the static cfg.Token.
	devices *deviceAuther
	// idem dedupes POST /api/chat retries so a flaky-link resend can't spend a
	// second turn (double quota). In-memory, TTL'd, bounded.
	idem *idemGuard
	// Embedded for the promoted allow / buckets; auth + limiter live in
	// httpauth.go, shared with the control surface.
	*rateLimiter
	// push backs the PWA's Web Push (attention alerts to a phone). Always
	// present; inert until a browser subscribes. Its watcher is started by
	// cmdWeb (tied to the shutdown ctx).
	push *pushManager
	// planLimiter is a TIGHTER per-IP bucket for /api/conduct/plan only:
	// every plan call spends an LLM decompose on the Mac, so the global
	// request limit (60/min) is too generous a quota-drain ceiling for a
	// leaked token. 6/min matches human usage (preview, tweak, re-preview).
	planLimiter *rateLimiter
	// link is the Mac's account device-linking state (web_link.go) and
	// linkLimiter its tighter per-IP bucket: the routes are unauthenticated.
	link        *devicelink.Linker
	linkLimiter *rateLimiter
	// fleetCache memoizes the remote fleet-node /api/queue pull (see
	// remoteQueueCached) so a dead or slow node costs at most one timeout
	// per fleetPullInterval across every /api/queue request this server
	// handles, not once per request. Zero value is a valid, empty cache.
	fleetCache webFleetCache
	// fleetAttnMu/fleetAttnAt/fleetAttnCache throttle /api/status's fleet-node
	// pull the SAME way the live `stream` already does (fleetPullInterval):
	// a phone polls /api/status every few seconds, far more often than a
	// registered Outpost node's attention state actually changes, so every
	// concurrent request sharing one cache avoids paying fleetAttention's
	// bounded network fan-out (cmd/commandem/fleet.go) on every poll.
	fleetAttnMu    sync.Mutex
	fleetAttnAt    time.Time
	fleetAttnCache []fleetAttnItem
	// reviewTotalMu/reviewTotalAt/reviewTotalCacheVal throttle /api/status's
	// review-queue recomputation the same way fleetAttn* throttles the
	// fleet-node pull (reviewQueueTotal walks the local agent-run store
	// and, via gatherInbox's inboxRemoteRuns, the same bounded fleet pull
	// fleetAttentionCached already makes).
	reviewTotalMu       sync.Mutex
	reviewTotalAt       time.Time
	reviewTotalCacheVal int
	// statusRefresh singleflights handleStatus's background cache warm;
	// see triggerBackgroundStatusRefresh. Zero value is a valid, idle state.
	statusRefresh statusRefreshState
}

// webFleetCache is the shared-across-requests memo of the last fleet-node
// pull /api/queue made. A phone/browser poller hits /api/queue every few
// seconds; without this, each of those calls re-pulled every registered
// `commandem fleet` node (bounded to nodeTimeout=5s per node, but paid in
// full on EVERY request) even though the node set changes rarely. Reusing
// the result for fleetPullInterval matches the throttle `commandem stream`
// already applies to the same pull (status.go's streamState.fleetAt).
type webFleetCache struct {
	mu          sync.Mutex
	runs        []*agents.AgentRun
	live        map[string]string
	unreachable []string
	at          time.Time
}

// remoteQueueCached returns the registered fleet nodes' runs, refreshing at
// most once per fleetPullInterval. The refresh itself is bounded by
// fleetQueueTimeout and runs against context.Background() (not the
// triggering request's context): it is shared, cached state for every
// future caller within the window, so one browser tab closing mid-refresh
// must not abort it for the others. A cache miss on an otherwise-busy
// server therefore costs one bounded pull; every other request in the
// window costs a mutex lock.
func (s *webServer) remoteQueueCached() ([]*agents.AgentRun, map[string]string, []string) {
	s.fleetCache.mu.Lock()
	if !s.fleetCache.at.IsZero() && time.Since(s.fleetCache.at) < fleetPullInterval {
		runs, live, unreachable := s.fleetCache.runs, s.fleetCache.live, s.fleetCache.unreachable
		s.fleetCache.mu.Unlock()
		return runs, live, unreachable
	}
	s.fleetCache.mu.Unlock()

	fctx, cancel := context.WithTimeout(context.Background(), fleetQueueTimeout)
	defer cancel()
	runs, live, unreachable := remoteRunsForQueue(fctx)

	s.fleetCache.mu.Lock()
	s.fleetCache.runs, s.fleetCache.live, s.fleetCache.unreachable, s.fleetCache.at = runs, live, unreachable, time.Now()
	s.fleetCache.mu.Unlock()
	return runs, live, unreachable
}

// fleetAttentionCached returns the throttled fleet-attention list, refreshing
// it at most every fleetPullInterval (mirrors streamTickOptions). Safe for
// concurrent callers; a NO-OP network cost when no nodes are registered (the
// common case -- fleetAttention() itself returns immediately then).
func (s *webServer) fleetAttentionCached() []fleetAttnItem {
	s.fleetAttnMu.Lock()
	defer s.fleetAttnMu.Unlock()
	if s.fleetAttnAt.IsZero() || time.Since(s.fleetAttnAt) >= fleetPullInterval {
		s.fleetAttnCache = fleetAttention()
		s.fleetAttnAt = time.Now()
	}
	return s.fleetAttnCache
}

// reviewTotalCached returns the canonical review-queue count (see
// reviewQueueTotal's doc comment), refreshing it at most once per
// reviewPullInterval -- the same throttle `commandem stream` applies to
// the identical pull (status.go's streamState.reviewAt), since /api/status
// is polled far more often than the review queue actually changes.
func (s *webServer) reviewTotalCached() int {
	s.reviewTotalMu.Lock()
	defer s.reviewTotalMu.Unlock()
	if s.reviewTotalAt.IsZero() || time.Since(s.reviewTotalAt) >= reviewPullInterval {
		s.reviewTotalCacheVal = reviewQueueTotal(context.Background())
		s.reviewTotalAt = time.Now()
	}
	return s.reviewTotalCacheVal
}

func newWebServer(cfg webConfig) *webServer {
	s := newWebServerBase(cfg)
	if cfg.Events {
		s.enableEvents()
	}
	return s
}

func newWebServerBase(cfg webConfig) *webServer {
	return &webServer{
		devices:     newDeviceAuther(),
		idem:        newIdemGuard(),
		cfg:         cfg,
		rateLimiter: newRateLimiter(cfg.Rate),
		push:        newPushManager(),
		planLimiter: newRateLimiter(6),
		link:        newLinker(),
		linkLimiter: newRateLimiter(20),
	}
}

func (s *webServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setWebClientGuards(w)
	ip := webRemoteIP(r)
	now := time.Now()

	// Unauthenticated healthz (liveness probe; no rate limit).
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Public, non-sensitive PWA assets: the HTML shell, the install
	// manifest, the service worker, and the icons. These MUST be reachable
	// WITHOUT the bearer token -- a browser fetches the manifest and the
	// service worker with no Authorization header (and can't attach one), so
	// gating them breaks "Add to Home Screen" install, and the token-entry
	// form in the shell would be unreachable on a fresh load. They carry no
	// project data; every sensitive read/write stays behind the auth gate
	// below. Still rate-limited so an unauthenticated peer can't flood them.
	if r.Method == http.MethodGet && webPublicAsset(r.URL.Path) {
		if !s.allow(ip, now) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		s.servePublicAsset(w, r, r.URL.Path)
		return
	}

	// Pairing: unauthenticated BY DESIGN (the one-time code is the auth; see
	// devices.go for TTL/single-use/anti-bruteforce). Rate-limited like
	// everything else, and inert unless `commandem pair` armed a code.
	if r.Method == http.MethodPost && r.URL.Path == "/api/pair/preflight" {
		if !s.allow(ip, now) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		s.handlePairPreflight(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/pair" {
		if !s.allow(ip, now) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		s.handlePair(w, r)
		return
	}

	// Account device linking: unauthenticated BY DESIGN like pairing (the
	// signed assertion, the key proof and the owner's click are the auth),
	// inert unless the owner turned linking on. See web_link.go.
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, linkRoutePrefix) {
		if !s.allow(ip, now) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		s.handleLink(w, r)
		return
	}

	// Bound failed authentication attempts as well as authenticated requests.
	if !s.allow(ip, now) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// The Connect event stream is absent (a plain 404, for every caller)
	// unless `commandem web --events` mounted it; present, it sits behind the
	// same auth gate below and needs only read scope.
	onEvents := strings.HasPrefix(r.URL.Path, eventsServicePrefix)
	if onEvents && s.events == nil {
		http.NotFound(w, r)
		return
	}

	// Auth gate (everything else: the /api/* data + dispatch surface).
	// A request authenticates with EITHER the static --token-file token or a
	// per-device token minted by `commandem pair` (revocable individually).
	if !bearerAuth(r, s.cfg.Token) {
		token := bearerToken(r)
		if strings.HasPrefix(token, loopbackTokenPrefix) && !webRequestFromLoopback(r) {
			http.Error(w, "this device token is restricted to loopback", http.StatusForbidden)
			return
		}
		if !s.devices.authenticate(token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="commandem-web"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	if onEvents {
		s.serveEvents(w, r)
		return
	}

	// Routes (all authenticated), dispatched through webRoutes -- the single
	// source of truth for the authenticated route surface, also what
	// TestWebDispatchScopeCoversEveryMutatingRoute enumerates so a route
	// added here can't be missed by the scope gate (Mission 803).
	route, ok := matchWebRoute(r.Method, r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if route.requiresDispatchScope() {
		if blocked, reason := s.deviceScopeBlocksMutation(r); blocked {
			webJSON(w, http.StatusForbidden, webDispatchResponse{Error: reason})
			return
		}
	}
	route.Handler(s, w, r)
}

// webRoute is one entry in the authenticated route table. Method+Path are
// matched exactly (no params/wildcards, mirroring the switch this replaced).
type webRoute struct {
	Method string
	Path   string
	// ReadOnly exempts a non-GET route from the per-device dispatch-scope
	// gate below despite mutating state. Today this is ONLY DELETE
	// /api/pair/current: a device revoking its OWN token only ever REDUCES
	// privilege, never expands it, so even a read-scoped device may
	// self-unpair.
	ReadOnly bool
	Handler  func(*webServer, http.ResponseWriter, *http.Request)
}

// requiresDispatchScope reports whether this route is gated behind a paired
// device's effective dispatch scope (see deviceScopeBlocksMutation). GET is
// always read; every other method requires dispatch scope unless explicitly
// exempted via ReadOnly. This is deliberately MECHANICAL (method-derived, not
// a manually-set-per-route flag defaulting to false) so a future route added
// to webRoutes without an explicit ReadOnly:true is secure by default --
// the "a new route can't be missed" property Mission 803 asked for.
func (rt webRoute) requiresDispatchScope() bool {
	return rt.Method != http.MethodGet && !rt.ReadOnly
}

// matchWebRoute finds the exact Method+Path entry in webRoutes.
func matchWebRoute(method, path string) (webRoute, bool) {
	for _, rt := range webRoutes {
		if rt.Method == method && rt.Path == path {
			return rt, true
		}
	}
	return webRoute{}, false
}

// webRoutes is the authoritative list of every authenticated API route.
// Adding a route here is the ONLY way to make it reachable past the auth
// gate, which is what makes it safe for the scope gate to be mechanical:
// there is no second switch to forget to update.
var webRoutes = []webRoute{
	{http.MethodGet, "/api/push/key", false, func(s *webServer, w http.ResponseWriter, r *http.Request) { s.push.handleKey(w, r) }},
	{http.MethodPost, "/api/push/subscribe", false, func(s *webServer, w http.ResponseWriter, r *http.Request) { s.push.handleSubscribe(w, r) }},
	{http.MethodPost, "/api/push/unsubscribe", false, func(s *webServer, w http.ResponseWriter, r *http.Request) { s.push.handleUnsubscribe(w, r) }},
	{http.MethodPost, "/api/push/test", false, func(s *webServer, w http.ResponseWriter, r *http.Request) { s.push.handleTest(w, r) }},
	{http.MethodGet, "/api/status", false, (*webServer).handleStatus},
	{http.MethodGet, "/api/project", false, (*webServer).handleProject},
	{http.MethodGet, "/api/project/news", false, (*webServer).handleProjectNews},
	{http.MethodGet, "/api/project/diff", false, (*webServer).handleProjectDiff},
	{http.MethodGet, "/api/queue", false, (*webServer).handleQueue},
	// /api/swarms + /api/swarm are read-only (S11): no action parameter
	// exists on either route, so nothing here can launch, stop, kill,
	// steer, add, remove or merge a swarm (see web_swarms.go).
	{http.MethodGet, "/api/swarms", false, (*webServer).handleSwarms},
	{http.MethodGet, "/api/swarm", false, (*webServer).handleSwarm},
	// /api/bots is read-only: squadron templates + Loadout names (web_bots.go).
	{http.MethodGet, "/api/bots", false, (*webServer).handleBots},
	{http.MethodGet, "/api/roadmap", false, (*webServer).handleRoadmap},
	{http.MethodGet, "/api/comments", false, (*webServer).handleLocalComments},
	{http.MethodPost, "/api/comments", false, (*webServer).handleAddLocalComment},
	{http.MethodGet, "/api/planning-sync", false, (*webServer).handlePlanningSync},
	{http.MethodGet, "/api/collaboration", false, (*webServer).handleCollaborationCatalog},
	{http.MethodGet, "/api/collaboration/recovery-inbox", false, (*webServer).handleCollaborationRecoveryInbox},
	{http.MethodGet, "/api/groups", false, (*webServer).handleGroups},
	{http.MethodGet, "/api/themes", false, (*webServer).handleThemes},
	// /api/pair/devices is new (Mission 803): the read-only paired-device
	// roster the web/Android clients need to render device management.
	{http.MethodGet, "/api/pair/devices", false, (*webServer).handlePairDevices},
	{http.MethodPost, "/api/dispatch", false, (*webServer).handleDispatch},
	{http.MethodPost, "/api/conduct/plan", false, (*webServer).handleConductPlan},
	{http.MethodPost, "/api/conduct/execute", false, (*webServer).handleConductExecute},
	{http.MethodGet, "/api/health", false, (*webServer).handleHealth},
	{http.MethodPost, "/api/interaction-events", false, (*webServer).handleMobileInteractionEvents},
	{http.MethodGet, "/api/sessions", false, (*webServer).handleSessions},
	{http.MethodGet, "/api/session", false, (*webServer).handleSessionMessages},
	{http.MethodGet, "/api/session/archive", false, (*webServer).handleSessionArchive},
	{http.MethodGet, "/api/chat/options", false, (*webServer).handleChatOptions},
	{http.MethodGet, "/api/chat/state", false, (*webServer).handleChatState},
	{http.MethodGet, "/api/approvals", false, (*webServer).handleApprovals},
	{http.MethodPost, "/api/approvals/decision", false, (*webServer).handleApprovalDecision},
	{http.MethodGet, "/api/inbox", false, (*webServer).handleInbox},
	{http.MethodGet, "/api/steps", false, (*webServer).handleSteps},
	{http.MethodPost, "/api/steps/answer", false, (*webServer).handleStepAnswer},
	{http.MethodPost, "/api/decisions", false, (*webServer).handleDecision},
	{http.MethodPost, "/api/steps/done", false, (*webServer).handleStepDone},
	{http.MethodPost, "/api/inbox/decision", false, (*webServer).handleInboxDecision},
	{http.MethodPost, "/api/chat", false, (*webServer).handleChat},
	{http.MethodPost, "/api/chat/decision", false, (*webServer).handleChatDecision},
	{http.MethodPost, "/api/chat/steer", false, (*webServer).handleChatSteer},
	{http.MethodDelete, "/api/pair/current", true, (*webServer).handleUnpairCurrent},
	{http.MethodGet, "/api/run/diff", false, (*webServer).handleRunDiff},
	{http.MethodGet, "/api/admiral", false, (*webServer).handleAdmiral},
	{http.MethodPost, "/api/admiral/say", false, (*webServer).handleAdmiralSay},
}

// deviceScopeDeniedMessage is the stable, self-describing 403 body for a
// request blocked by the per-device dispatch-scope gate -- distinct from
// every other reason a route can 403 (AllowDispatch off, a paired-device-only
// endpoint, ...) so tests and clients can tell this specific denial apart.
const deviceScopeDeniedMessage = "this paired device is read-only (scope=read); re-pair with `commandem pair --scope dispatch` to allow dispatch, chat, and other mutating actions"

// deviceScopeBlocksMutation reports whether the ALREADY-authenticated
// request in r lacks dispatch-level power, and if so a self-describing
// reason for the response body. The static --token-file bearer predates
// per-device scoping and is not itself a "device" -- it stays full-scope
// always, exactly like before Mission 803. A paired-device token is checked
// via deviceAuther.scopeFor + deviceEffectiveScope, so a device paired
// before this feature shipped (an empty, legacy Scope) keeps whatever power
// it already had rather than being silently downgraded by a server upgrade.
// This is an ADDITIONAL, independent gate: the existing per-handler
// AllowDispatch checks are untouched, so --allow-dispatch remains the
// server-wide ceiling a dispatch-scoped token still cannot exceed.
func (s *webServer) deviceScopeBlocksMutation(r *http.Request) (blocked bool, reason string) {
	if bearerAuth(r, s.cfg.Token) {
		return false, ""
	}
	scope, ok := s.devices.scopeFor(bearerToken(r))
	if !ok || deviceEffectiveScope(scope) != deviceScopeDispatch {
		return true, deviceScopeDeniedMessage
	}
	return false, ""
}

// --- /api/planning-sync: the same provider-neutral, versioned envelope as
// `commandem sync planning --json`. Mobile and desktop therefore consume one
// contract; the HTTP adapter adds authentication but no planning policy or
// provider branching.

func (s *webServer) handlePlanningSync(w http.ResponseWriter, _ *http.Request) {
	snapshot, err := planningsync.DefaultRuntime().Snapshot()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read planning sync runtime", err)
		return
	}
	webJSON(w, http.StatusOK, planningSyncResponse{
		SchemaVersion: planningsync.SurfaceSchemaVersion,
		Action:        "contract",
		PlanningSync:  &snapshot,
	})
}

// webProjectJSON and webStatusResponse are aliases onto internal/contract's
// StatusProject/StatusResponse, the canonical Go types the API contract's
// generated schema (contract/schema/status.v1.json) is reflected from --
// see docs/design-api-contract.md. Aliased (not redefined) so every
// existing reference in this file and its tests keeps compiling, and so
// the wire shape and the schema can never drift apart: there is exactly
// one type, just two names for it during the migration. GeneratedAt/Stale/
// StaleSeconds (Mission 800 stale-while-revalidate), Urgency/
// AttentionReason/PendingApprovals/WorkbenchOf, and FleetAttention are all
// documented on the canonical StatusProject/StatusResponse types in
// internal/contract/types.go (carried forward from main's parallel-landed
// lanes when this alias was introduced -- see the group-1 integration
// notes in plan.md).
type webProjectJSON = contract.StatusProject
type webStatusResponse = contract.StatusResponse

func projectToWebJSON(p project.Project, bucket string) webProjectJSON {
	suggest := rules.Suggest(p)
	wj := webProjectJSON{
		Name:           p.Name,
		WorkingDir:     p.WorkingDir,
		Bucket:         bucket,
		Summary:        projectStateSummary(p),
		Tags:           rules.Tags(p),
		Suggest:        suggest,
		SuggestionText: suggest,
		WorkbenchOf:    p.WorkbenchOf,
	}
	// Action is nil (omitted) when nothing is dispatchable -- a client
	// renders a button only when Action is present, never for a bare
	// "none" kind. See rules.SuggestAction's doc comment.
	if action := rules.SuggestAction(p); action.Kind != rules.SuggestActionNone {
		wj.Action = &action
	}
	if p.Git != nil {
		wj.GitBranch = p.Git.Branch
		wj.GitDirty = p.Git.Dirty
		wj.GitAhead = p.Git.Ahead
		wj.GitBehind = p.Git.Behind
	}
	if bucket == rules.BucketAttention {
		wj.Urgency = rules.Urgency(p)
		wj.AttentionReason = string(rules.AttentionReason(p))
		wj.PendingApprovals = p.PendingApprovals
	}
	return wj
}

// statusRefreshState singleflights the background cache warm a stale
// /api/status response triggers below, so several browser tabs (or the PWA
// + a phone + a laptop) polling right after a cold start don't each spawn
// their OWN ~20-30s source fan-out -- one refresh warms the cache for all
// of them.
//
// This is a field on *webServer (NOT a package-level var, as it shipped
// originally) because of a convicted cross-test leak: every web_test.go
// case builds its OWN *webServer under its OWN isolated COMMANDEM_HOME, but
// a package-level atomic.Bool is shared by every webServer in the process
// regardless. A prior test's un-awaited background refresh goroutine (a
// real ~20-30s-shaped snapshot.FetchFresh fan-out, here fast but not
// instant) could still be in flight -- holding the flag true -- when the
// NEXT test called triggerBackgroundStatusRefresh for its OWN cache; that
// test's own CompareAndSwap then silently lost the race, no refresh ever
// started for ITS cache, and TestWebStatusBackgroundRefreshWarmsCacheForNextCall's
// 5s polling loop timed out waiting for a fresh response that nothing was
// ever going to produce. Scoping the flag (and the goroutine's completion
// signal) to the server instance removes the shared state entirely:
// production is unaffected (a real process runs exactly one *webServer for
// its life, so this is still one singleflight slot per server, same as
// the package-level var), while two webServer instances -- concurrent or
// sequential -- now never contend over each other's in-flight refresh.
type statusRefreshState struct {
	mu      sync.Mutex
	running bool
	done    chan struct{} // closed when the in-flight refresh completes
}

// statusRefreshInFlight tracks every outstanding background status refresh
// goroutine ACROSS every *webServer instance in the process -- mirroring
// devices.go's lastSeenInFlight for an identical reason. The per-instance
// statusRefreshState above fixes SINGLEFLIGHT correctness (each server gets
// its own slot), but it does not by itself stop a spawned goroutine from
// OUTLIVING the test that spawned it: snapshot.FetchFresh resolves its cache
// path from the CURRENT process HOME/COMMANDEM_HOME at the moment it
// actually runs, not at the moment the goroutine was spawned, and HOME is a
// process-global mutable value every web_test.go case swaps via
// t.Setenv. A goroutine from test A that is still mid-flight when test A
// returns (HOME reverted) can therefore race test B's OWN t.Setenv'd HOME
// and write test A's STALE, unrelated snapshot into test B's cache file --
// convicted via a full `go test ./cmd/commandem` run,
// TestWebStatusBackgroundRefreshWarmsCacheForNextCall failing with a
// "fresh" response populated by fixture projects (existing/goproj/testproj)
// belonging to unrelated `commandem new` tests, never this test's own
// "demo" project. waitForStatusRefreshes (wired into every
// newTestWebServer's t.Cleanup, LIFO-ordered before that test's own
// t.Setenv restores) drains every outstanding refresh before the test
// returns, so no goroutine can ever still be running once a LATER test
// changes HOME. Add/Done only bracket the goroutine triggerBackgroundStatusRefresh
// already spawns; nothing outside a test ever calls Wait, so production
// pays nothing extra.
var statusRefreshInFlight sync.WaitGroup

// waitForStatusRefreshes blocks until every background status refresh
// triggered so far (by any *webServer) has finished. Test-only.
func waitForStatusRefreshes() { statusRefreshInFlight.Wait() }

// triggerBackgroundStatusRefresh starts a FetchFresh in the background
// unless one is already in flight for this server, and returns a channel
// that closes when that refresh (whichever goroutine owns it) completes --
// JOINABLE, so a caller that cares (a test, or a future caller) can wait
// deterministically instead of racing a fire-and-forget goroutine. The
// HTTP response path below still treats it as fire-and-forget: the only
// observable effect for a browser poll is the shared snapshot cache being
// warm for the NEXT request.
func (s *webServer) triggerBackgroundStatusRefresh() <-chan struct{} {
	s.statusRefresh.mu.Lock()
	defer s.statusRefresh.mu.Unlock()
	if s.statusRefresh.running {
		return s.statusRefresh.done // a refresh is already running; this request rides it
	}
	s.statusRefresh.running = true
	done := make(chan struct{})
	s.statusRefresh.done = done
	statusRefreshInFlight.Add(1)
	go func() {
		defer statusRefreshInFlight.Done()
		defer close(done)
		defer func() {
			s.statusRefresh.mu.Lock()
			s.statusRefresh.running = false
			s.statusRefresh.done = nil
			s.statusRefresh.mu.Unlock()
		}()
		_, _ = snapshot.FetchFresh(context.Background())
	}()
	return done
}

func (s *webServer) handleStatus(w http.ResponseWriter, _ *http.Request) {
	ctx := context.Background()

	// Instant first load (stale-while-revalidate, Mission 800, 2026-10-14):
	// snapshot.Fetch blocks on the full source fan-out whenever the shared
	// 5s cache (snapshot.FreshTTL) is cold -- measured as a ~25s block on
	// the FIRST /api/status call after every server restart on the owner's
	// real registry (see internal/snapshot's FetchFresh timing / CLAUDE.md's
	// "How commandem status works"). A phone/PWA client making that call is
	// the exact "instant first load" complaint. If the cache is cold but a
	// snapshot was persisted by a PRIOR fetch (any age), serve it
	// immediately -- honestly marked stale (never silently) -- and kick a
	// background refresh so the next call is fresh.
	if cache.Read(snapshot.FreshTTL) == nil {
		if staleProjects, asOf, ok := snapshot.LastPersisted(); ok {
			s.triggerBackgroundStatusRefresh()
			s.writeStatusResponse(w, staleProjects, true, asOf)
			return
		}
	}

	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read status snapshot", err)
		return
	}
	s.writeStatusResponse(w, snap.Projects, false, time.Now())
}

// writeStatusResponse buckets `projects` and writes the /api/status JSON.
// asOf is when that project data was generated; stale=true additionally
// stamps Stale/StaleSeconds (handleStatus's cold-cache path above). A
// client can treat the ABSENCE of Stale as "generated just now" -- it is
// never inferred from GeneratedAt's age alone, only ever set explicitly.
func (s *webServer) writeStatusResponse(w http.ResponseWriter, projects []project.Project, stale bool, asOf time.Time) {
	state, serr := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	attention, active, quiet, _, _ := bucket(projects, state, time.Now())
	// Persist the attention decay through the guarded path, but only when
	// state loaded cleanly -- a web render must never overwrite a corrupt
	// state.json with the fallback-empty one (the F1 worst case: stderr is
	// invisible to a web user, so silent data loss would be near-certain).
	// Skipped for a STALE render: the project data is old, not the live
	// truth, and the background refresh persists decay against the real
	// snapshot moments later.
	if serr == nil && !stale {
		_ = persistAttentionDecay(projects, time.Now())
	}

	resp := webStatusResponse{
		Attention:      make([]webProjectJSON, 0, len(attention)),
		Active:         make([]webProjectJSON, 0, len(active)),
		Idle:           make([]webProjectJSON, 0, len(quiet)),
		TS:             time.Now().UTC().Format(time.RFC3339),
		RefreshMS:      s.cfg.Interval.Milliseconds(),
		GeneratedAt:    asOf.UTC().Format(time.RFC3339),
		FleetAttention: s.fleetAttentionCached(),
		ReviewTotal:    s.reviewTotalCached(),
	}
	if stale {
		resp.Stale = true
		resp.StaleSeconds = int64(time.Since(asOf).Seconds())
	}
	for _, p := range attention {
		resp.Attention = append(resp.Attention, projectToWebJSON(p, "attention"))
	}
	for _, p := range active {
		resp.Active = append(resp.Active, projectToWebJSON(p, "active"))
	}
	for _, p := range quiet {
		resp.Idle = append(resp.Idle, projectToWebJSON(p, "idle"))
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// --- /api/project: read-only per-project detail drill-down ---

// webCheckJSON/webProjectDetailJSON are contract.ProjectCheck/
// contract.ProjectDetail -- true relocations; see internal/contract/project.go.
type webCheckJSON = contract.ProjectCheck
type webProjectDetailJSON = contract.ProjectDetail

func (s *webServer) handleProject(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		http.Error(w, `{"error":"missing name"}`, http.StatusBadRequest)
		return
	}
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read project snapshot", err)
		return
	}
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	attention, active, quiet, _, _ := bucket(snap.Projects, state, time.Now())
	bucketOf := map[string]string{}
	for _, p := range attention {
		bucketOf[p.Name] = "attention"
	}
	for _, p := range active {
		bucketOf[p.Name] = "active"
	}
	for _, p := range quiet {
		bucketOf[p.Name] = "idle"
	}
	for _, p := range snap.Projects {
		if !strings.EqualFold(p.Name, name) {
			continue
		}
		d := webProjectDetailJSON{
			Name: p.Name, WorkingDir: p.WorkingDir, Bucket: bucketOf[p.Name],
			Summary: projectStateSummary(p), Suggest: rules.Suggest(p),
			Checks: []webCheckJSON{},
		}
		if p.Git != nil {
			d.GitBranch, d.GitDirty = p.Git.Branch, p.Git.Dirty
			d.GitAhead, d.GitBehind = p.Git.Ahead, p.Git.Behind
		}
		for _, c := range p.CheckResults {
			d.Checks = append(d.Checks, webCheckJSON{Name: c.Name, OK: c.OK})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(d)
		return
	}
	http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
}

// --- /api/queue: agent-run monitor + recent receipts (the iOS fleet
// view polls this; kill dispatch rides /api/dispatch behind
// --allow-dispatch) ---

// webRunJSON is contract.RunRow -- a true relocation; see
// internal/contract/queue.go.
type webRunJSON = contract.RunRow

type webQueueResponse struct {
	Runs      []webRunJSON     `json:"runs"`
	Receipts  []agents.Receipt `json:"receipts"`
	Readiness fleet.Readiness  `json:"readiness"`
	// Total is the full run count across every phase, local + remote,
	// BEFORE the terminal-run cap below is applied -- additive so an older
	// client that ignores it still renders len(Runs) as before.
	Total int `json:"total,omitempty"`
	// Counts is the full per-phase breakdown, local + remote, also
	// uncapped -- lets a client show "227 runs (200 done)" even when most
	// of those "done" rows were never sent.
	Counts map[string]int `json:"counts,omitempty"`
}

// webQueueErrCap bounds the `err` field's wire length. It is diagnostic
// text only -- no caller (the web page, the iOS fleet view) renders it
// today -- but it was shipped uncapped and one failed run's captured
// output (a build/test log) reached 109KB, more than a third of the whole
// 305KB /api/queue payload on its own. shorten() mirrors the existing
// Task cap (80 chars) at a size that still reads as a failure reason.
const webQueueErrCap = 200

// webQueueDefaultLimit is how many TERMINAL (done/failed/killed) runs
// /api/queue returns by default, most-recent-first. In-flight runs
// (queued/planning/executing/waiting_quota/...) are NEVER capped: a
// client (the iOS fleet view, the web page's queue section) depends on
// seeing every run that still needs attention, and an old queued run can
// sort behind many newer completions. Only the history that nobody
// currently renders in full is bounded. ?limit=N overrides; 0 or absent
// uses the default, and the value is clamped to webQueueMaxLimit.
const webQueueDefaultLimit = 50

// webQueueMaxLimit is the hard ceiling on ?limit=N, so a client can ask
// for more history without being able to force the full unbounded dump
// back onto the wire.
const webQueueMaxLimit = 500

// queueLimitFromRequest parses ?limit=N, defaulting and clamping it.
// Pure function of the raw query value so it's unit-tested without a
// request.
func queueLimitFromRequest(raw string) int {
	if raw == "" {
		return webQueueDefaultLimit
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return webQueueDefaultLimit
	}
	if n > webQueueMaxLimit {
		return webQueueMaxLimit
	}
	return n
}

// isTerminalRunPhase matches internal/agents' own (unexported) definition
// of "finished work kept only as history": done, failed, killed. Runs in
// any other phase are always-included in-flight/actionable state.
func isTerminalRunPhase(p agents.Phase) bool {
	return p == agents.Done || p == agents.Failed || p == agents.Killed
}

// runToWebJSON converts one agents.AgentRun (local or remote-namespaced)
// to its wire shape, applying the shared err-length cap. node and live are
// empty for a local run.
func runToWebJSON(run *agents.AgentRun, node, live string) webRunJSON {
	return webRunJSON{
		OriginSignal: run.OriginSignal,
		RunID:        run.RunID, Project: run.Project,
		Task: shorten(run.Task, 80), Phase: string(run.Phase),
		Kind: run.Kind, Account: run.Account, Err: shorten(run.Err, webQueueErrCap),
		OutTokens: run.OutTokens, Node: node, Live: live,
		StartedAt: rfc3339OrEmpty(run.StartedAt),
		SwarmID:   run.SwarmID, SwarmWorker: run.SwarmWorker,
		Agent: run.Agent, MissionRef: run.MissionRef,
		EnqueuedAt: rfc3339OrEmpty(run.EnqueuedAt),
	}
}

func (s *webServer) handleQueue(w http.ResponseWriter, r *http.Request) {
	resp := webQueueResponse{Runs: []webRunJSON{}, Receipts: []agents.Receipt{}, Readiness: fleet.Readiness{Status: fleet.ReadinessUnknown}}
	limit := queueLimitFromRequest(r.URL.Query().Get("limit"))
	counts := map[string]int{}
	termSent := 0

	var localRuns []*agents.AgentRun
	if store, err := agents.LoadStore(); err == nil {
		runs := store.ListRuns()
		localRuns = runs
		sort.Slice(runs, func(i, j int) bool { return runs[i].EnqueuedAt.After(runs[j].EnqueuedAt) })
		dirByName := projectDirMap()
		for _, run := range runs {
			counts[string(run.Phase)]++
			resp.Total++
			if isTerminalRunPhase(run.Phase) {
				termSent++
				if termSent > limit {
					continue // counted above; just not sent over the wire
				}
			}
			var live string
			// Live activity for in-flight runs only, resolved through the
			// registry working-dir map (same enrichment as `commandem queue
			// --json` -- reuses runLiveLine, no second implementation).
			live = runLiveLine(run, dirByName[run.Project])
			resp.Runs = append(resp.Runs, runToWebJSON(run, "", live))
		}
	}
	// Fold in runs from registered remote Outpost nodes (phase 3), so the phone
	// / web dashboard sees the whole fleet -- not just this host. No-op when no
	// fleet nodes are registered; offline-tolerant. Cached across requests (see
	// remoteQueueCached) so a dead/slow node costs at most one timeout per
	// fleetPullInterval, not once per poll.
	if remote, live, _ := s.remoteQueueCached(); len(remote) > 0 {
		for _, run := range remote {
			counts[string(run.Phase)]++
			resp.Total++
			if isTerminalRunPhase(run.Phase) {
				termSent++
				if termSent > limit {
					continue
				}
			}
			resp.Runs = append(resp.Runs, runToWebJSON(run, run.Node, live[run.RunID]))
		}
	}
	if len(counts) > 0 {
		resp.Counts = counts
	}
	if rc, err := agents.RecentReceipts(15); err == nil && rc != nil {
		branchConfigs, _ := registry.Load()
		rc = receiptBranchStates(rc, branchConfigs)
		// newest-first for display
		for i := len(rc) - 1; i >= 0; i-- {
			resp.Receipts = append(resp.Receipts, rc[i])
		}
		resp.Readiness = fleet.EvaluateReadiness(localRuns, rc)
	} else {
		resp.Readiness = fleet.EvaluateReadiness(localRuns, nil)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// --- /api/roadmap: read-only cross-project roadmap rollup (P#13) ---

// roadmapProjectToContract/roadmapMissionToContract mirror
// internal/roadmap.RollupRow/MissionCard into contract.RoadmapProject/
// RoadmapMission field-for-field (see internal/contract/roadmap.go's doc
// comment for why these are mirrored rather than relocated: internal/
// roadmap pulls in internal/registry, a real project-specific dependency
// contract does not take). contract_roadmap_test.go's
// TestRoadmapTypesMirrorRoadmapPackage is the structural drift guard.
func roadmapProjectToContract(r roadmap.RollupRow) contract.RoadmapProject {
	return contract.RoadmapProject{Project: r.Project, Now: r.Now, NowRef: r.NowRef, Done: r.Done, Total: r.Total}
}

func roadmapTheaterProgressToContract(t roadmap.TheaterRollupRow) contract.RoadmapTheaterProgress {
	return contract.RoadmapTheaterProgress{
		Theater: t.Theater, Projects: t.Projects,
		MissionsDone: t.MissionsDone, MissionsTotal: t.MissionsTotal,
		CampaignsDone: t.CampaignsDone, CampaignsTotal: t.CampaignsTotal,
		MissionScope: t.MissionScope, CampaignScope: t.CampaignScope, ProjectScope: t.ProjectScope,
	}
}

func roadmapMissionToContract(m roadmap.MissionCard) contract.RoadmapMission {
	return contract.RoadmapMission{
		Project: m.Project, WorkingDir: m.WorkingDir, ID: m.ID, Index: m.Index,
		Title: m.Title, Status: m.Status, Note: m.Note, Issue: m.Issue,
		TasksDone: m.TasksDone, TasksTotal: m.TasksTotal, Due: m.Due,
		Priority: m.Priority, Estimate: m.Estimate,
		PlannedStart: m.PlannedStart, PlannedEnd: m.PlannedEnd,
		DependsOn: m.DependsOn, DependencyIssues: m.DependencyIssues,
		GateID: m.GateID, GateReadiness: m.GateReadiness,
		LastComment: m.LastComment, LastCommentAt: m.LastCommentAt,
		LocalCommentCount: m.LocalCommentCount, Pinned: m.Pinned,
		Theater: m.Theater,
	}
}

func (s *webServer) handleRoadmap(w http.ResponseWriter, r *http.Request) {
	var includeWorkbenches bool
	if value := r.URL.Query().Get("include_workbenches"); value != "" {
		var err error
		includeWorkbenches, err = strconv.ParseBool(value)
		if err != nil {
			webJSON(w, http.StatusBadRequest, map[string]string{"error": "include_workbenches must be a boolean"})
			return
		}
	}
	opts := roadmap.Options{IncludeWorkbenches: includeWorkbenches}
	rows, done, total, active, hidden, sourceErrors := roadmap.RollupChecked(opts)
	projects := make([]contract.RoadmapProject, 0, len(rows))
	for _, r := range rows {
		projects = append(projects, roadmapProjectToContract(r))
	}
	cards, campaigns, _, boardErrors := roadmap.BoardDataChecked(opts) // durable targets for mobile drill-downs
	for name, cause := range boardErrors {
		sourceErrors[name] = cause
	}
	if cause := roadmap.SourceReadError(sourceErrors); cause != nil {
		safeSources := make(map[string]string, len(sourceErrors))
		for name, detail := range sourceErrors {
			safeSources[name] = safeerr.Clean(detail, "This project's roadmap could not be read.")
		}
		webJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": safeerr.Clean(cause.Error(), "Roadmap sources are unavailable."), "source_errors": safeSources})
		return
	}
	missions := make([]contract.RoadmapMission, 0, len(cards))
	for _, c := range cards {
		missions = append(missions, roadmapMissionToContract(c))
	}
	// Campaign drill-down needs stable identity and display metadata, not the
	// host filesystem path carried by the desktop board card.
	mobileCampaigns := make([]contract.RoadmapCampaign, 0, len(campaigns))
	for _, campaign := range campaigns {
		mobileCampaigns = append(mobileCampaigns, contract.RoadmapCampaign{
			Project: campaign.Project, ID: campaign.ID, Index: campaign.Index,
			Title: campaign.Title, Status: campaign.Status, Why: campaign.Why, Due: campaign.Due,
			MissionsDone: campaign.MissionsDone, MissionsTotal: campaign.MissionsTotal,
			LocalCommentCount: campaign.LocalCommentCount, Pinned: campaign.Pinned,
			Theater: campaign.Theater,
		})
	}
	// theaterProgress is additive (theater synergy #2's web/mobile half):
	// an error or an empty fleet both produce a nil/empty slice, which
	// `omitempty` drops from the response -- the same "absent, never an
	// empty array" contract the CLI's `roadmap --json` already honors.
	theaterRows, _ := roadmap.TheaterRollupWithOptions(opts)
	theaterProgress := make([]contract.RoadmapTheaterProgress, 0, len(theaterRows))
	for _, t := range theaterRows {
		theaterProgress = append(theaterProgress, roadmapTheaterProgressToContract(t))
	}
	writeJSON(w, roadmapResponseWithSteps{
		HiddenWorkbenches: hidden,
		RoadmapResponse: contract.RoadmapResponse{
			Projects: projects, Active: active, MissionsDone: done, MissionsTotal: total,
			Missions: missions, Campaigns: mobileCampaigns, TheaterProgress: theaterProgress,
		},
		// Mission m-fed79cd3 Slice 3: additive `mission_steps` map (keyed by
		// Mission ID) alongside the unchanged contract.RoadmapResponse --
		// NOT a new field on contract.RoadmapMission itself, which would
		// break TestRoadmapTypesMirrorRoadmapPackage's bidirectional parity
		// with roadmap.MissionCard (a type internal/missionstep cannot be
		// added to without an import cycle; see missionstep.go's doc
		// comment). A client looks a card's step up by its own `id`.
		MissionSteps: missionStepsByID(attachCardSteps(cards, loadMissionStepEvidence())),
	})
}

// roadmapResponseWithSteps wraps contract.RoadmapResponse with the
// additive mission_steps map GET /api/roadmap now carries.
type roadmapResponseWithSteps struct {
	contract.RoadmapResponse
	MissionSteps      map[string]contract.MissionStep `json:"mission_steps,omitempty"`
	HiddenWorkbenches int                             `json:"hidden_workbenches"`
}

// missionStepsByID projects attachCardSteps' per-card Result into the
// lightweight contract.MissionStep wire shape, keyed by Mission ID (empty
// IDs and un-derived cards are omitted).
func missionStepsByID(cards []missionCardStep) map[string]contract.MissionStep {
	out := make(map[string]contract.MissionStep, len(cards))
	for _, c := range cards {
		if c.ID == "" || c.Step == nil {
			continue
		}
		out[c.ID] = contract.MissionStep{
			Step: c.Step.Step, StepIndex: c.Step.StepIndex, Trust: c.Step.Trust,
			Source: c.Step.Source, Why: c.Step.Why, Reasons: c.Step.Reasons,
			TrustState: c.Step.TrustState, TrustLabel: c.Step.TrustLabel, KnownBy: c.Step.KnownBy,
			CheckApproved: c.Step.CheckApproved,
			RunRef:        c.Step.RunRef, ReceiptRef: c.Step.ReceiptRef, LandedSHA: c.Step.LandedSHA,
			LandedAt: c.Step.LandedAt, CheckedAt: c.Step.CheckedAt,
		}
	}
	return out
}

// --- /api/groups: read-only group list (the phone's scope picker) ---

func (s *webServer) handleGroups(w http.ResponseWriter, _ *http.Request) {
	type g struct {
		Name     string `json:"name"`
		Emoji    string `json:"emoji,omitempty"`
		Projects int    `json:"projects"`
	}
	out := []g{}
	if groups, err := registry.LoadGroups(); err == nil {
		for _, gr := range groups {
			out = append(out, g{Name: gr.Name, Emoji: gr.Emoji, Projects: len(gr.Members)})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"groups": out})
}

// --- /api/themes: the paired phone's read-only, display-safe palette catalog.
//
// Mobile consumes the subset it can render coherently: app surfaces,
// foreground/accent, appearance, and semantic status colors. Desktop-only
// terminal ANSI and syntax/editor tokens stay off this wire contract.
func (s *webServer) handleThemes(w http.ResponseWriter, _ *http.Request) {
	type mobileTheme struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		Appearance string         `json:"appearance"`
		Background string         `json:"background"`
		Foreground string         `json:"foreground"`
		Accent     string         `json:"accent"`
		Status     theme.Status   `json:"status"`
		Surfaces   theme.Surfaces `json:"surfaces"`
		Source     string         `json:"source"`
	}
	if err := theme.EnsureBuiltins(); err != nil {
		http.Error(w, "theme catalog unavailable", http.StatusInternalServerError)
		return
	}
	out := []mobileTheme{}
	for _, id := range theme.List() {
		th, err := theme.Load(id)
		if err != nil {
			continue // one corrupt user theme must not hide the usable catalog
		}
		out = append(out, mobileTheme{
			ID: id, Name: th.Name, Appearance: th.Appearance,
			Background: th.Background, Foreground: th.Foreground,
			Accent: th.Accent, Status: th.Status, Surfaces: th.Surfaces,
			Source: th.Source,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"active": theme.Active(),
		"themes": out,
	})
}

type webDispatchRequest = contract.DispatchRequest

// webDispatchResponse is contract.DispatchResponse -- a true relocation;
// see internal/contract/dispatch.go.
type webDispatchResponse = contract.DispatchResponse

var webAllowedActions = map[string]bool{
	"ack":    true,
	"snooze": true,
	"open":   true,
	"run":    true,
	"stop":   true,
	// kill is the emergency brake, reachable from the phone: by project, by
	// --run, fleet-wide via --all, or by --swarm (the swarm-wide brake, S11
	// follow-up -- see swarmStop/killSwarmMembers, reused verbatim here).
	"kill": true,
	// enqueue STAGES an agent task (durable AgentRun, phase queued) and
	// executes NOTHING -- the runner still runs only when the user starts
	// it, and it is plan-only unless they opted into --auto-execute. It is
	// the deliberate first "push new work from the phone" rung: the safest
	// possible one. Free-form EXECUTION from the phone (exec / conduct
	// --execute) stays off this surface on purpose -- a bearer token must
	// not be a remote shell.
	"enqueue": true,
	// op-start is the theater synergy #6 ("Operations on the Outpost",
	// DESIGN.md option B; owner decision 2026-10-29) Mac-triggered remote
	// op execution. Unlike every action above it DOES trigger real,
	// unattended, multi-turn dispatch on the node -- deliberately moving
	// the line CLAUDE.md's fleet-aggregation section used to hold ("What
	// stays OUT is free-form EXECUTION from the Mac"). It stays bounded the
	// same way enqueue does: no free-form goal/task text reaches this
	// request at all, only a reference to an operation ALREADY staged (via
	// `op plan --stage`) on the node -- see webDispatchArgv's op-start case
	// and DispatchOpStart's doc comment for the full guardrail chain.
	"op-start": true,
}

// webRunIDRe validates a kill --run target before it reaches the argv:
// alphanumeric first char (never "-", so it can't be parsed as an option
// by the spawned verb), then a bounded id alphabet. Local NewRunID output
// ("<unix>-<hex>") matches; the ':' is permitted (NOT as the leading char)
// so a namespaced FLEET id ("<node>:<run_id>", phase 3) also passes -- the
// node-kill-through the phone/web dispatch surface needs. ':' is not a shell
// metachar in this argv path, so no injection regression.
var webRunIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

// webSwarmRefMaxLen bounds a `kill --swarm` reference. Generous enough for a
// derived-from-goal swarm name, small enough to reject unbounded abuse of the
// query/body field.
const webSwarmRefMaxLen = 200

// validWebSwarmRef guards a `--swarm` target before it reaches argv. Unlike a
// run id, a swarm reference (swarm.Store.Resolve: exact id, unique id prefix,
// or unique name) can legitimately be a free-text NAME with spaces or
// punctuation -- it is either explicit `--name` or derived from the goal --
// so it cannot reuse webRunIDRe's tight id alphabet. exec.Command never
// shells (no command-injection risk from the bytes themselves); the one
// surface that matters is argument injection, exactly like req.Project's own
// check: a leading "-" would be parsed as a FLAG by the spawned `commandem
// kill` rather than the --swarm value.
func validWebSwarmRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && len(ref) <= webSwarmRefMaxLen && !strings.HasPrefix(ref, "-")
}

// webDispatchArgv validates a dispatch request and builds the subprocess
// argv. Returns a non-empty error message (-> 400) when the request is
// rejected. Pure so the argv shapes are unit-testable without spawning.
func webDispatchArgv(req webDispatchRequest) ([]string, string) {
	if req.Action == "" {
		return nil, "action is required"
	}
	if !webAllowedActions[req.Action] {
		return nil, "unknown action"
	}
	// kill carve-out: a run-targeted ("run" flag present), swarm-targeted
	// ("swarm" flag present) or fleet-wide ("all") kill needs no project.
	// op-start is a second carve-out: like kill --run, it targets a single
	// id (an operation, not a project) -- see the op-start case below.
	// Every other action requires one.
	_, killByRun := req.Flags["run"]
	killBySwarm := req.Flags["swarm"] != ""
	killTargeted := req.Action == "kill" && (killByRun || killBySwarm || req.Flags["all"] == "true")
	opStartAction := req.Action == "op-start"
	if req.Project == "" && !killTargeted && !opStartAction {
		return nil, "project is required"
	}
	// Reject a flag-like project name: argv dispatch isn't a shell (no
	// command injection), but a project starting with "-" would be parsed
	// as an OPTION by the spawned `commandem <verb>` rather than a project
	// pattern (argument injection). Registry project names never start
	// with "-" and resolveProject wouldn't match one anyway -- and the
	// verbs don't honor a "--" terminator, so reject it here.
	if strings.HasPrefix(req.Project, "-") {
		return nil, "invalid project name"
	}
	if opStartAction {
		opID := strings.TrimSpace(req.Flags["op"])
		// operation.IsID is the SAME strict shape check the store itself
		// uses to keep an operation reference from ever escaping its own
		// directory (internal/operation.IsID's doc comment) -- reused here
		// as the argv-injection guard: a "-"-prefixed or otherwise
		// malformed value is rejected outright rather than merely checked
		// for a leading dash, since this is the only validation standing
		// between the request body and a subprocess argv.
		if !operation.IsID(opID) {
			return nil, "op-start needs a valid, exact operation id (flags.op)"
		}
		// ALWAYS --execute --yes --detach, regardless of anything the
		// caller sent: a remote-origin op-start can never be an
		// authorize-only call (there's nothing local to persist to -- the
		// operation already exists on THIS node), can never show an
		// interactive confirm (so --yes is forced, matching --detach's own
		// requirement), and must never run synchronously (op start
		// --execute's real dispatch+integrate loop runs stage by stage,
		// far longer than this handler's own bounded 30s HTTP context --
		// --detach makes `op start` itself fork a background child and
		// return almost immediately, well inside the timeout).
		return []string{"op", "start", opID, "--execute", "--yes", "--detach"}, ""
	}
	if req.Action == "kill" {
		if killByRun {
			id := req.Flags["run"]
			if !webRunIDRe.MatchString(id) {
				return nil, "invalid run id"
			}
			return []string{"kill", "--run", id}, ""
		}
		if killBySwarm {
			ref := strings.TrimSpace(req.Flags["swarm"])
			if !validWebSwarmRef(ref) {
				return nil, "invalid swarm reference"
			}
			// Reuses the exact `kill --swarm` CLI path (killSwarmMembers,
			// cmd/commandem/swarmlaunch.go): request the swarm stop and kill
			// every in-flight member run through the same targeted,
			// no-SIGTERM-to-the-launcher path as `kill --run`. No logic is
			// duplicated here -- this only builds the argv.
			return []string{"kill", "--swarm", ref}, ""
		}
		if req.Flags["all"] == "true" {
			return []string{"kill", "--all"}, ""
		}
		return []string{"kill", req.Project}, ""
	}
	if req.Action == "enqueue" {
		task := strings.TrimSpace(req.Flags["task"])
		if task == "" {
			return nil, "enqueue needs a non-empty task (flags.task)"
		}
		// Same argument-injection guard as project names: a "-"-prefixed
		// task would parse as a flag on the spawned verb, not a task.
		if strings.HasPrefix(task, "-") {
			return nil, "invalid task"
		}
		return []string{"enqueue", req.Project, task}, ""
	}
	argv := []string{req.Action, req.Project}
	if req.Action == "open" {
		if v, ok := req.Flags["code"]; ok && v == "true" {
			argv = append(argv, "--code")
		} else if v, ok := req.Flags["terminal"]; ok && v == "true" {
			argv = append(argv, "--terminal")
		}
	}
	return argv, ""
}

func (s *webServer) handleDispatch(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "bad request body"})
		return
	}
	var req webDispatchRequest
	if err := json.Unmarshal(body, &req); err != nil {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "invalid JSON"})
		return
	}
	// Dispatch is opt-in: the default LAN surface is status-only. Reject
	// every mutating action unless the operator started with
	// --allow-dispatch.
	if !s.cfg.AllowDispatch {
		webJSON(w, http.StatusForbidden,
			webDispatchResponse{Error: "dispatch is disabled; start `commandem web` with --allow-dispatch to enable it"})
		return
	}
	argv, errMsg := webDispatchArgv(req)
	if errMsg != "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: errMsg})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.BinPath, argv...)
	if err := cmd.Run(); err != nil {
		logWebReadFailure("dispatch action", err)
		_, message := webReadFailureCopy(http.StatusInternalServerError)
		webJSON(w, http.StatusOK, webDispatchResponse{Error: message})
		return
	}

	webJSON(w, http.StatusOK, webDispatchResponse{OK: true})
}

func webJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// RemoteAddr is the transport peer. Forwarding headers are not identity.
func webRequestFromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func webRemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// webPublicAsset reports whether a path is a non-sensitive static asset that
// must be served WITHOUT the bearer token (the PWA shell + install assets).
//
// "/pair" is the web-native pairing landing page (docs/design-web-client.md
// section 4.2, `commandem pair --web`'s QR target): a browser arriving here
// has no token yet by definition (pairing is how it gets one), so it must be
// reachable unauthenticated, same as "/". It serves the IDENTICAL SPA shell
// -- the one-time code travels in `?c=` (read client-side, never logged or
// persisted server-side beyond the existing pairing.json TTL) and the
// exchange itself still goes through POST /api/pair, which is unauthenticated
// by the same design and separately rate-limited, single-use, and
// 3-strike-voided (devices.go). This adds no new credential or write path --
// only a second, GET-only entry point to the same page "/" already serves.
func webPublicAsset(path string) bool {
	switch path {
	case "/", "/pair", "/manifest.json", "/sw.js", "/app.js", "/app.css",
		"/icon-192.png", "/icon-512.png", "/apple-touch-icon.png",
		// "/share-target" is the manifest's `share_target.action` (Mission
		// m-0dc26132): Android's native share sheet navigates here with NO
		// Authorization header (it's the OS launching a GET, not this app's
		// own fetch()), so it must be public like every other install asset.
		// See shareTargetRedirectPath's doc comment for why this is a bare
		// redirect that stages nothing server-side.
		"/share-target":
		return true
	}
	return false
}

// servePublicAsset writes one of the public PWA assets. Called only for paths
// webPublicAsset accepts, so a missing case is unreachable.
func (s *webServer) servePublicAsset(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	i192, i512, iApple := webIcons()
	switch path {
	case "/", "/pair":
		// "/pair" serves the exact same shell as "/" (see webPublicAsset's
		// doc comment): the SPA's client-side router reads `?c=` itself,
		// there is no separate server-rendered pairing page to drift.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(webDashboardHTML))
	case "/manifest.json":
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Write([]byte(webManifestJSON))
	case "/sw.js":
		// no-cache so the browser picks up a service-worker update promptly
		// (the byte-for-byte SW check that drives updates still runs, but we
		// don't want a stale copy pinned for a day).
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write([]byte(webServiceWorkerJS))
	case "/app.js":
		serveWebClientAsset(w, r, "app.js", "application/javascript; charset=utf-8")
	case "/app.css":
		serveWebClientAsset(w, r, "app.css", "text/css; charset=utf-8")
	case "/icon-192.png":
		writePNG(w, i192)
	case "/icon-512.png":
		writePNG(w, i512)
	case "/apple-touch-icon.png":
		writePNG(w, iApple)
	case "/share-target":
		http.Redirect(w, r, shareTargetRedirectPath(r.URL.Query()), http.StatusFound)
	}
}

// shareTargetRedirectPath builds the client-side hash route a Web Share
// Target GET request (Mission m-0dc26132) redirects to, carrying the
// shared title/text/url forward as a HASH query string. This is a bare
// redirect, not a stage: the server never writes, enqueues, or dispatches
// anything from this unauthenticated path -- the shared content only
// becomes a queued task if the signed-in user, inside the SPA, explicitly
// stages it via the existing token-gated POST /api/dispatch
// {action:"enqueue"} (web/src/screens/ShareScreen.tsx). Pure so the
// encoding is unit-tested without an HTTP round trip.
func shareTargetRedirectPath(q url.Values) string {
	vals := url.Values{}
	for _, k := range []string{"title", "text", "url"} {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			vals.Set(k, v)
		}
	}
	if enc := vals.Encode(); enc != "" {
		return "/#/share?" + enc
	}
	return "/#/share"
}

// serveWebClientAsset writes one of the esbuild-built web/dist files
// (embedded via web.FS, see web/assets.go), serving the PRE-COMPRESSED
// .gz sibling directly when the client advertises gzip support (every
// browser) -- avoiding any per-request compression CPU, the same
// discipline gzipAPIResponses already applies to /api/* JSON (section 1.3
// of docs/design-web-client.md's "Precompression"). Falls back to the
// uncompressed bytes for a client that doesn't send Accept-Encoding: gzip
// (practically never in a real browser, but keeps this correct for any
// client).
func serveWebClientAsset(w http.ResponseWriter, r *http.Request, name, contentType string) {
	w.Header().Set("Content-Type", contentType)
	// Static, content-addressed-enough in practice (the build is
	// deterministic and dist/ is checked in at a known commit), but not
	// literally hashed into the filename -- a short cache window balances
	// "don't refetch on every poll tick" against "a new deploy's bundle is
	// picked up reasonably soon", mirroring sw.js's own no-cache caution for
	// the same class of "must not pin a stale shell" risk.
	w.Header().Set("Cache-Control", "public, max-age=300")
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		if data, err := commandemweb.FS.ReadFile("dist/" + name + ".gz"); err == nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			w.Write(data)
			return
		}
	}
	data, err := commandemweb.FS.ReadFile("dist/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

func writePNG(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(b)
}

// webManifestJSON is the PWA web app manifest, making the dashboard
// installable as a home screen app on iOS and Android. Icons are the committed brand PNGs embedded from web/icons/ (web_icons.go) and served from the paths below.
//
// `shortcuts` and `share_target` (Mission m-0dc26132) are the two
// Android-native PWA affordances a browser only grants once the app is
// actually installed: `shortcuts` gives the long-press-the-icon launcher
// menu direct jumps to the three screens worth a long press (Status,
// Inbox, Fleet -- the same labels NavTabs.tsx renders, so a shortcut
// never names a screen the tab bar doesn't; "Inbox" was renamed from its
// prior two-word label 2026-10-29 to match the Mac menubar app's own
// rename); `share_target` registers
// Commandem as a destination in Android's native share sheet from any
// other app. `method: "GET"` (rather than POST) is deliberate: a GET
// share_target is just a normal top-level navigation with the shared
// fields as a query string, so it needs no new write surface -- the
// server-side handler (shareTargetRedirectPath) is a bare redirect into
// the client-side router, and the shared content is only ever staged as
// a task if the user explicitly does so inside the SPA (ShareScreen.tsx),
// through the existing token-gated dispatch endpoint.
var webManifestJSON = `{
  "name": "Commandem",
  "short_name": "Commandem",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#1a1a2e",
  "theme_color": "#1a1a2e",
  "description": "Project command center",
  "icons": [
    {"src": "/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"}
  ],
  "shortcuts": [
    {"name": "Inbox", "short_name": "Inbox", "url": "/#/inbox", "description": "Approvals, plans, and reviews waiting on you"},
    {"name": "Fleet", "short_name": "Fleet", "url": "/#/queue", "description": "Queued and running agent work"},
    {"name": "Status", "short_name": "Status", "url": "/#/status", "description": "Attention-bucketed status across every project"}
  ],
  "share_target": {
    "action": "/share-target",
    "method": "GET",
    "params": {"title": "title", "text": "text", "url": "url"}
  }
}`

// webServiceWorkerJS caches the app shell + icons for an offline/instant open,
// while NEVER caching the authenticated /api/* data (it always goes to the
// network, headers intact). Navigations are network-first with a cached-shell
// fallback so the app still opens with no connection.
var webServiceWorkerJS = `const CACHE = 'commandem-v2';
const SHELL = ['/', '/app.js', '/app.css', '/manifest.json', '/icon-192.png', '/icon-512.png', '/apple-touch-icon.png'];

self.addEventListener('install', function(e) {
  e.waitUntil(
    caches.open(CACHE)
      .then(function(c) { return c.addAll(SHELL); })
      .then(function() { return self.skipWaiting(); })
  );
});

self.addEventListener('activate', function(e) {
  e.waitUntil(
    caches.keys().then(function(keys) {
      return Promise.all(keys.filter(function(k) { return k !== CACHE; })
        .map(function(k) { return caches.delete(k); }));
    }).then(function() { return self.clients.claim(); })
  );
});

self.addEventListener('fetch', function(e) {
  var req = e.request;
  var url = new URL(req.url);
  // Never cache the API/data or non-GET: always network, so auth + freshness
  // are preserved. (Returning without respondWith = default browser fetch.)
  if (req.method !== 'GET' || url.pathname.indexOf('/api/') === 0) {
    return;
  }
  // Navigations: network-first, fall back to the cached shell when offline.
  if (req.mode === 'navigate') {
    e.respondWith(fetch(req).catch(function() { return caches.match('/'); }));
    return;
  }
  // Static assets: cache-first, then network (populating the cache).
  e.respondWith(
    caches.match(req).then(function(hit) {
      return hit || fetch(req).then(function(resp) {
        var copy = resp.clone();
        caches.open(CACHE).then(function(c) { c.put(req, copy); });
        return resp;
      });
    })
  );
});

// Web Push: render the notification the Go watcher sent.
self.addEventListener('push', function(e) {
  var data = {};
  try { data = e.data ? e.data.json() : {}; } catch (err) {}
  var title = data.title || 'Commandem';
  var body = data.body || 'A project needs attention.';
  // Id-only pushes ({kind, id}) carry no text: the label is fixed here and the
  // content is fetched after the app authenticates.
  if (data.kind === 'owner_step') { body = 'A step is waiting for you.'; }
  else if (data.kind === 'admiral') { body = 'The Admiral has a message.'; }
  e.waitUntil(self.registration.showNotification(title, {
    body: body,
    icon: '/icon-192.png',
    badge: '/icon-192.png',
    tag: data.kind ? (data.kind + ':' + (data.id || '')) : (data.project || 'commandem'),   // same project replaces, not stacks
    data: { project: data.project || '', kind: data.kind || '', id: data.id || '' }
  }));
});

// Tapping a notification focuses an open dashboard or opens one.
self.addEventListener('notificationclick', function(e) {
  e.notification.close();
  e.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(function(list) {
      for (var i = 0; i < list.length; i++) {
        if ('focus' in list[i]) return list[i].focus();
      }
      if (self.clients.openWindow) return self.clients.openWindow('/');
    })
  );
});`

// --- /api/conduct: the conductor from the phone (plan preview -> plan-bound execute) ---
//
// Two-step by design, mirroring the desktop app's flow and the guardrail
// doctrine. /plan runs the DRY-RUN decompose (spends one small LLM call; it
// sits behind the same --allow-dispatch gate as every quota-spending or
// mutating action) and returns the tailored per-project plan. /execute
// REQUIRES explicit assigns -- the previewed plan, byte-for-byte -- and
// refuses a bare goal, so a phone can never trigger "decompose and run
// whatever": the human approves the exact plan that runs (the --assign
// plan-binding contract). Execution itself carries every conduct guardrail
// server-side (worktree isolation, denylist floor, caps, queue-visible
// workers, kill). This is deliberately NOT exec: no arbitrary shell crosses
// this surface.

type webConductAssign struct {
	Project string `json:"project"`
	Task    string `json:"task"`
}

type webConductRequest struct {
	Goal    string             `json:"goal"`
	Group   string             `json:"group,omitempty"`
	Assigns []webConductAssign `json:"assigns,omitempty"`
}

// webConductPlanResponse re-emits the CLI's dry-run JSON after a strict parse,
// so the wire shape is guaranteed regardless of subprocess stdout hygiene.
type webConductPlanResponse struct {
	Plan   []webConductAssign `json:"plan"`
	DryRun bool               `json:"dry_run"`
	Error  string             `json:"error,omitempty"`
}

// webConductScopeArgv validates the goal/group and returns the shared argv
// prefix ["conduct", <goal>, --all|--group G]. Pure, unit-tested.
func webConductScopeArgv(req webConductRequest) ([]string, string) {
	goal := strings.TrimSpace(req.Goal)
	if goal == "" {
		return nil, "goal is required"
	}
	if strings.HasPrefix(goal, "-") {
		return nil, "invalid goal"
	}
	argv := []string{"conduct", goal}
	if g := strings.TrimSpace(req.Group); g != "" {
		if strings.HasPrefix(g, "-") {
			return nil, "invalid group"
		}
		argv = append(argv, "--group", g)
	} else {
		argv = append(argv, "--all")
	}
	return argv, ""
}

// webConductExecuteArgv builds the plan-bound execute argv. Assigns are
// MANDATORY (>=1) and each one is validated like every other dispatch input:
// argv elements, never shell, and no flag-like ("-"-prefixed) fields.
func webConductExecuteArgv(req webConductRequest) ([]string, string) {
	argv, errMsg := webConductScopeArgv(req)
	if errMsg != "" {
		return nil, errMsg
	}
	if len(req.Assigns) == 0 {
		return nil, "execute requires the previewed plan (assigns); a bare goal is not accepted"
	}
	argv = append(argv, "--execute", "--yes", "--json")
	for _, a := range req.Assigns {
		p, t := strings.TrimSpace(a.Project), strings.TrimSpace(a.Task)
		if p == "" || t == "" {
			return nil, "every assign needs a project and a task"
		}
		if strings.HasPrefix(p, "-") || strings.HasPrefix(t, "-") {
			return nil, "invalid assign"
		}
		argv = append(argv, "--assign", p+"="+t)
	}
	return argv, ""
}

func (s *webServer) decodeConduct(w http.ResponseWriter, r *http.Request) (webConductRequest, bool) {
	var req webConductRequest
	if !s.cfg.AllowDispatch {
		webJSON(w, http.StatusForbidden,
			webDispatchResponse{Error: "dispatch is disabled; start `commandem web` with --allow-dispatch to enable it"})
		return req, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	if err != nil {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "bad request body"})
		return req, false
	}
	if err := json.Unmarshal(body, &req); err != nil {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "invalid JSON"})
		return req, false
	}
	return req, true
}

// handleConductPlan runs the dry-run decompose SYNCHRONOUSLY (its own timeout,
// generous because it includes one LLM call) and relays the parsed plan.
func (s *webServer) handleConductPlan(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decodeConduct(w, r)
	if !ok {
		return
	}
	if !s.planLimiter.allow(webRemoteIP(r), time.Now()) {
		webJSON(w, http.StatusTooManyRequests,
			webDispatchResponse{Error: "plan rate limit: each preview spends a model call; retry in a minute"})
		return
	}
	argv, errMsg := webConductScopeArgv(req)
	if errMsg != "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: errMsg})
		return
	}
	argv = append(argv, "--json")

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.BinPath, argv...)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		logWebReadFailure("preview conduct plan", err)
		webJSON(w, http.StatusOK, webConductPlanResponse{Error: "Could not preview the plan."})
		return
	}
	var plan webConductPlanResponse
	if err := json.Unmarshal([]byte(stdout.String()), &plan); err != nil || len(plan.Plan) == 0 {
		webJSON(w, http.StatusOK, webConductPlanResponse{Error: "conductor returned no parseable plan"})
		return
	}
	plan.DryRun = true
	plan.Error = ""
	webJSON(w, http.StatusOK, plan)
}

// handleConductExecute dispatches the plan-bound fleet DETACHED from the HTTP
// request: a fleet runs for many minutes, so tying it to r.Context() (the
// dispatch handler's pattern for quick verbs) would kill the workers the
// moment the response is written. The phone then watches the fleet via
// /api/queue (the workers are queue-visible AgentRuns) and can stop any of it
// with the kill dispatch.
func (s *webServer) handleConductExecute(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decodeConduct(w, r)
	if !ok {
		return
	}
	argv, errMsg := webConductExecuteArgv(req)
	if errMsg != "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: errMsg})
		return
	}
	cmd := exec.Command(s.cfg.BinPath, argv...)
	if err := cmd.Start(); err != nil {
		logWebReadFailure("start conduct execution", err)
		webJSON(w, http.StatusOK, webDispatchResponse{Error: "Could not start the approved plan."})
		return
	}
	go func() { _ = cmd.Wait() }() // reap; outcome lands in receipts + queue
	webJSON(w, http.StatusOK, webDispatchResponse{OK: true})
}
