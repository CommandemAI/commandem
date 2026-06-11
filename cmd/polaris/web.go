package main

// `polaris web` serves a mobile-responsive web dashboard for project
// status and dispatch. Unlike `polaris control` (loopback-only,
// read-only verb allowlist), the web surface is designed for use on
// a phone or tablet on a local network:
//
//   - Binds 0.0.0.0:7375 by default (LAN-accessible). The user is
//     expected to be on a trusted network; the bearer token provides
//     the auth gate.
//
//   - Bearer-token authentication on every request except /healthz.
//     The browser prompts for the token on first load and stores it
//     in sessionStorage (survives refresh, not tab close).
//
//   - Dispatch is by subprocess (same as control.go): each accepted
//     /api/dispatch request spawns `polaris <verb> <project>` and
//     inherits all per-verb safety guardrails.
//
//   - Token-bucket rate limit: 60/min per IP (same pattern as
//     control.go).
//
//   - Graceful shutdown on SIGINT/SIGTERM.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/rules"
)

const (
	webDefaultListen = "0.0.0.0:7375"
	webDefaultRate   = 60 // requests per minute per remote IP
)

func cmdWeb(args []string) int {
	flagSet := flag.NewFlagSet("web", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris web --token-file <path> [--listen 0.0.0.0:7375] [--interval 5s]")
		fmt.Fprintln(flagSet.Output(),
			"  Serves a mobile-responsive web dashboard for project status")
		fmt.Fprintln(flagSet.Output(),
			"  and dispatch, authenticated by bearer token.")
		flagSet.PrintDefaults()
	}
	listen := flagSet.String("listen", webDefaultListen,
		"host:port to bind.")
	tokenFile := flagSet.String("token-file", "",
		"Path to a file whose contents are the required bearer token.")
	interval := flagSet.Duration("interval", 5*time.Second,
		"Status refresh interval for the dashboard.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *tokenFile == "" {
		fmt.Fprintln(os.Stderr,
			"polaris: --token-file is required (path to a file whose contents are the bearer token).")
		return 2
	}
	token, err := readControlToken(*tokenFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 2
	}

	binPath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: locate self: %v\n", err)
		return 1
	}

	httpSrv, startErr := buildWebServer(*listen, token, binPath, *interval)
	if startErr != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", startErr)
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go func() {
		<-ctx.Done()
		shutdownCtx, c2 := context.WithTimeout(context.Background(), 3*time.Second)
		defer c2()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	fmt.Fprintf(os.Stderr,
		"polaris: web dashboard listening on %s (bearer-token auth; refresh %s)\n",
		*listen, *interval)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "polaris: server error: %v\n", err)
		return 1
	}
	return 0
}

// buildWebServer creates an *http.Server for the web dashboard,
// configured with the given listen address, bearer token, binary path
// for dispatch subprocesses, and status refresh interval. The server
// is ready to serve but not yet started (caller calls ListenAndServe).
// Used by both the standalone cmdWeb and the consolidated daemon.
func buildWebServer(listen, token, binPath string, interval time.Duration) (*http.Server, error) {
	srv := newWebServer(webConfig{
		Token:    token,
		BinPath:  binPath,
		Interval: interval,
		Rate:     webDefaultRate,
	})
	return &http.Server{
		Addr:              listen,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
	}, nil
}

type webConfig struct {
	Token    string
	BinPath  string
	Interval time.Duration
	Rate     int
}

type webServer struct {
	cfg     webConfig
	mu      sync.Mutex
	buckets map[string]*webBucket
}

type webBucket struct {
	tokens float64
	last   time.Time
}

func newWebServer(cfg webConfig) *webServer {
	return &webServer{
		cfg:     cfg,
		buckets: map[string]*webBucket{},
	}
}

func (s *webServer) allow(ip string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cap := float64(s.cfg.Rate)
	refill := cap / 60.0
	b, ok := s.buckets[ip]
	if !ok {
		if len(s.buckets) >= rateLimitMaxBuckets {
			for k, v := range s.buckets {
				if now.Sub(v.last) > rateLimitBucketTTL {
					delete(s.buckets, k)
				}
			}
		}
		b = &webBucket{tokens: cap, last: now}
		s.buckets[ip] = b
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		t := b.tokens + dt*refill
		if t > cap {
			t = cap
		}
		b.tokens = t
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (s *webServer) authOK(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return false
	}
	got := strings.TrimSpace(h[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
}

func (s *webServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := webRemoteIP(r)

	// Unauthenticated healthz.
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Auth gate.
	if !s.authOK(r) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="polaris-web"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// Rate limit.
	if !s.allow(ip, time.Now()) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// Security headers for all authenticated responses.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")

	// Routes.
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(webDashboardHTML))
	case r.Method == http.MethodGet && r.URL.Path == "/manifest.json":
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Write([]byte(webManifestJSON))
	case r.Method == http.MethodGet && r.URL.Path == "/sw.js":
		w.Header().Set("Content-Type", "application/javascript")
		w.Write([]byte(webServiceWorkerJS))
	case r.Method == http.MethodGet && r.URL.Path == "/api/status":
		s.handleStatus(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/dispatch":
		s.handleDispatch(w, r)
	default:
		http.NotFound(w, r)
	}
}

type webProjectJSON struct {
	Name       string `json:"name"`
	WorkingDir string `json:"working_dir"`
	Bucket     string `json:"bucket"`
	Summary    string `json:"summary"`
	Tags       string `json:"tags"`
	Suggest    string `json:"suggest"`
	GitBranch  string `json:"git_branch,omitempty"`
	GitDirty   bool   `json:"git_dirty,omitempty"`
	GitAhead   int    `json:"git_ahead,omitempty"`
	GitBehind  int    `json:"git_behind,omitempty"`
}

type webStatusResponse struct {
	Attention []webProjectJSON `json:"attention"`
	Active    []webProjectJSON `json:"active"`
	Idle      []webProjectJSON `json:"idle"`
	TS        string           `json:"ts"`
}

func projectToWebJSON(p project.Project, bucket string) webProjectJSON {
	wj := webProjectJSON{
		Name:       p.Name,
		WorkingDir: p.WorkingDir,
		Bucket:     bucket,
		Summary:    projectStateSummary(p),
		Tags:       rules.Tags(p),
		Suggest:    rules.Suggest(p),
	}
	if p.Git != nil {
		wj.GitBranch = p.Git.Branch
		wj.GitDirty = p.Git.Dirty
		wj.GitAhead = p.Git.Ahead
		wj.GitBehind = p.Git.Behind
	}
	return wj
}

func (s *webServer) handleStatus(w http.ResponseWriter, _ *http.Request) {
	ctx := context.Background()
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()),
			http.StatusInternalServerError)
		return
	}

	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	attention, active, quiet, _, _ := bucket(snap.Projects, state, time.Now())

	resp := webStatusResponse{
		Attention: make([]webProjectJSON, 0, len(attention)),
		Active:    make([]webProjectJSON, 0, len(active)),
		Idle:      make([]webProjectJSON, 0, len(quiet)),
		TS:        time.Now().UTC().Format(time.RFC3339),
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

type webDispatchRequest struct {
	Action  string            `json:"action"`
	Project string            `json:"project"`
	Flags   map[string]string `json:"flags,omitempty"`
}

type webDispatchResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

var webAllowedActions = map[string]bool{
	"ack":    true,
	"snooze": true,
	"open":   true,
	"run":    true,
	"stop":   true,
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
	if req.Action == "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "action is required"})
		return
	}
	if !webAllowedActions[req.Action] {
		webJSON(w, http.StatusBadRequest,
			webDispatchResponse{Error: fmt.Sprintf("unknown action %q", req.Action)})
		return
	}
	if req.Project == "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "project is required"})
		return
	}
	// Reject a flag-like project name: argv dispatch isn't a shell (no
	// command injection), but a project starting with "-" would be parsed
	// as an OPTION by the spawned `polaris <verb>` rather than a project
	// pattern (argument injection). Registry project names never start
	// with "-" and resolveProject wouldn't match one anyway -- and the
	// verbs don't honor a "--" terminator, so reject it here.
	if strings.HasPrefix(req.Project, "-") {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "invalid project name"})
		return
	}

	// Build subprocess argv.
	argv := []string{req.Action, req.Project}
	if req.Action == "open" {
		if v, ok := req.Flags["code"]; ok && v == "true" {
			argv = append(argv, "--code")
		} else if v, ok := req.Flags["terminal"]; ok && v == "true" {
			argv = append(argv, "--terminal")
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.BinPath, argv...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr != nil {
		errMsg := stderr.String()
		if errMsg == "" {
			errMsg = runErr.Error()
		}
		webJSON(w, http.StatusOK,
			webDispatchResponse{Error: strings.TrimSpace(errMsg)})
		return
	}

	webJSON(w, http.StatusOK, webDispatchResponse{OK: true})
}

func webJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func webRemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// webManifestJSON is the PWA web app manifest, making the dashboard
// installable as a home screen app on iOS and Android.
var webManifestJSON = `{
  "name": "Polaris",
  "short_name": "Polaris",
  "start_url": "/",
  "display": "standalone",
  "background_color": "#1a1a2e",
  "theme_color": "#1a1a2e",
  "description": "Project command center",
  "icons": []
}`

// webServiceWorkerJS is a minimal service worker that satisfies the
// browser's installability requirement without implementing offline
// caching (the dashboard requires live auth and status data).
var webServiceWorkerJS = `self.addEventListener('fetch', function(event) {
  event.respondWith(fetch(event.request));
});`
