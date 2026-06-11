package main

// `polaris control` is the HTTP control surface noted in ROADMAP 14c.
// The doctrine there labels 14c "DELIBERATELY NOT IMPLEMENTED" with
// three explicit revisit triggers (a real consumer that cannot use
// SSH, mandatory-loopback bind, explicit opt-in + security review).
// The user authorized building it; this implementation honors those
// guardrails by *construction* rather than configuration:
//
//   - Enforced loopback bind. The default listen is 127.0.0.1:7374
//     and any non-loopback address is refused on start with a clear
//     diagnostic. There is no flag to override. The local-first
//     posture (SSH-tunnel for remote, never bind public) holds.
//
//   - Bearer-token authentication. Every request must carry
//     "Authorization: Bearer <token>" matching the contents of
//     --token-file. Missing or wrong tokens get 401 with no
//     verb-existence leak. /healthz is the lone unauthenticated
//     endpoint (loopback-only by the bind constraint).
//
//   - Default-deny verb allowlist. Only read-only verbs (status,
//     projects, log, sessions, config, stats, usage, account,
//     queue, history, version) can be dispatched. Mutating verbs
//     (open/run/stop/ack/snooze/ask/approve/chat/runner/kill/
//     sync/brief/add/remove/init/migrate/check/update/daemon) are
//     refused with 403 even when the token is valid. Expanding the
//     allowlist is a code change, not a flag, because adding a
//     mutating verb to a network-exposed surface deserves a
//     reviewable diff -- the same posture the doctrine names.
//
//   - Token-bucket rate limit. 60 requests/minute per remote
//     address by default; --rate overrides. Loopback shares one
//     bucket per source-IP, which makes a single buggy local
//     client unable to monopolize the server.
//
//   - Audit log. Every request lands one line in
//     ~/Library/Application Support/polaris/control-audit.jsonl
//     via internal/store.AppendLine -- time, remote addr, verb,
//     args, exit code, latency, decision. Auth failures and rate
//     denials are logged the same way.
//
// Dispatch is by subprocess: each accepted request spawns the same
// polaris binary as `polaris <verb> <args...>` with stdout, stderr,
// and exit code captured into a JSON response. The subprocess
// model is deliberate -- it inherits every per-verb safety the CLI
// already enforces (the agents lock, the cross-process stop
// sentinel, etc.) instead of re-implementing them in-process.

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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/stream"
	"github.com/example-org/private-repo/internal/support"
)

// controlReadOnlyVerbs is the hardcoded allowlist. Mutating verbs
// are deliberately absent; see the package comment for the rationale.
// Any change here is a code change, not a flag, and should land with
// a security review.
var controlReadOnlyVerbs = map[string]bool{
	"status":   true,
	"projects": true,
	"log":      true,
	"sessions": true,
	"config":   true,
	"stats":    true,
	"usage":    true,
	"account":  true,
	"queue":    true,
	"history":  true,
	"version":  true,
}

const (
	controlDefaultListen = "127.0.0.1:7374"
	controlDefaultRate   = 60 // requests per minute per remote IP
)

func controlAuditPath() string {
	return filepath.Join(support.Dir(), "control-audit.jsonl")
}

func cmdControl(args []string) int {
	flagSet := flag.NewFlagSet("control", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris control --token-file <path> [--listen 127.0.0.1:7374] [--rate 60]")
		fmt.Fprintln(flagSet.Output(),
			"  Starts an HTTP control surface that exposes read-only polaris")
		fmt.Fprintln(flagSet.Output(),
			"  verbs over the loopback interface, authenticated by bearer token.")
		fmt.Fprintln(flagSet.Output(),
			"  Mutating verbs are NOT exposed. Mandatory loopback bind; any")
		fmt.Fprintln(flagSet.Output(),
			"  non-loopback --listen is refused on start.")
		flagSet.PrintDefaults()
	}
	listen := flagSet.String("listen", controlDefaultListen,
		"host:port to bind. Must be loopback.")
	tokenFile := flagSet.String("token-file", "",
		"Path to a file whose contents are the required bearer token.")
	rate := flagSet.Int("rate", controlDefaultRate,
		"Per-IP request budget per minute.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if !stream.IsLoopback(*listen) {
		fmt.Fprintf(os.Stderr,
			"polaris: refusing to bind %s (only loopback addresses accepted).\n"+
				"  For remote access, run `polaris control` locally and ssh-tunnel to it.\n",
			*listen)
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
	if *rate <= 0 {
		fmt.Fprintln(os.Stderr,
			"polaris: --rate must be > 0.")
		return 2
	}

	binPath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: locate self: %v\n", err)
		return 1
	}

	srv := newControlServer(controlConfig{
		Token:        token,
		BinPath:      binPath,
		AuditPath:    controlAuditPath(),
		RatePerMin:   *rate,
		ReadOnlyOnly: true,
	})

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, c2 := context.WithTimeout(context.Background(), 3*time.Second)
		defer c2()
		_ = httpSrv.Shutdown(shutdownCtx) // best-effort graceful; process exits anyway
	}()

	fmt.Fprintf(os.Stderr,
		"polaris: listening on %s (loopback; bearer-token auth; "+
			"read-only verbs; audit -> %s)\n",
		*listen, srv.cfg.AuditPath)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "polaris: server error: %v\n", err)
		return 1
	}
	return 0
}

func readControlToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read --token-file %s: %w", path, err)
	}
	// Warn (not fail) if the token file is group/other-readable: on a
	// shared machine that discloses the bearer token. Mirrors how SSH
	// refuses world-readable private keys, but a warning avoids breaking
	// existing setups. Used by both `control` and `web`.
	if fi, serr := os.Stat(path); serr == nil && fi.Mode().Perm()&0o077 != 0 {
		fmt.Fprintf(os.Stderr,
			"polaris: warning: token file %s is readable by group/other (%#o); "+
				"`chmod 600 %s` so the bearer token isn't disclosed.\n",
			path, fi.Mode().Perm(), path)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", fmt.Errorf("token file %s is empty", path)
	}
	return tok, nil
}

// controlConfig is the server's runtime parameter bag, separate from
// the flag set so the server can be unit-tested without a real
// binary on disk (BinPath is path-injectable; AuditPath too).
type controlConfig struct {
	Token        string
	BinPath      string
	AuditPath    string
	RatePerMin   int
	ReadOnlyOnly bool // if false, verb allowlist is bypassed (test-only)
}

type controlServer struct {
	cfg     controlConfig
	mu      sync.Mutex
	buckets map[string]*controlBucket // keyed by remote IP
}

func newControlServer(cfg controlConfig) *controlServer {
	return &controlServer{
		cfg:     cfg,
		buckets: map[string]*controlBucket{},
	}
}

// controlBucket is a tiny token bucket: capacity = cfg.RatePerMin,
// refilling at cfg.RatePerMin tokens per 60s. One bucket per IP.
type controlBucket struct {
	tokens float64
	last   time.Time
}

// rate-limit map bounds, shared by the web + control token buckets.
//
// rateLimitMaxBuckets caps the per-IP bucket maps; past it, idle buckets
// are swept on the next new-IP insert so the map can't grow unbounded
// with distinct source IPs over a long-lived server's life. A var (not
// const) only so a test can shrink it. rateLimitBucketTTL is how long a
// bucket must be idle to be evictable -- comfortably past the 60s
// full-refill window, so a swept bucket is always at full tokens and a
// returning IP gets an identical fresh bucket, losing no rate-limit state.
var rateLimitMaxBuckets = 4096

const rateLimitBucketTTL = 10 * time.Minute

func (s *controlServer) allow(ip string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cap := float64(s.cfg.RatePerMin)
	refill := cap / 60.0 // tokens per second
	b, ok := s.buckets[ip]
	if !ok {
		if len(s.buckets) >= rateLimitMaxBuckets {
			for k, v := range s.buckets {
				if now.Sub(v.last) > rateLimitBucketTTL {
					delete(s.buckets, k)
				}
			}
		}
		b = &controlBucket{tokens: cap, last: now}
		s.buckets[ip] = b
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = minFloat(cap, b.tokens+dt*refill)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func (s *controlServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ip := remoteIP(r)

	// Unauthenticated healthz: loopback-only by construction, so a
	// liveness check needs no token. Returns 204 to keep the body
	// empty (consumers can probe with `curl -fsS .../healthz`).
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Auth gate. Constant-time compare to dodge timing-leak on the
	// bearer token. A failed auth never reveals whether the verb
	// would have been allowed.
	if !s.authOK(r) {
		s.audit(controlAuditEntry{
			TS: start.UTC().Format(time.RFC3339Nano), Remote: ip,
			Path: r.URL.Path, Method: r.Method,
			Decision: "unauthorized", Latency: time.Since(start).String(),
		})
		w.Header().Set("WWW-Authenticate", `Bearer realm="polaris-control"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if !s.allow(ip, start) {
		s.audit(controlAuditEntry{
			TS: start.UTC().Format(time.RFC3339Nano), Remote: ip,
			Path: r.URL.Path, Method: r.Method,
			Decision: "rate_limited", Latency: time.Since(start).String(),
		})
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// Security headers for all authenticated responses.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")

	// Routes. Everything else is the verb dispatch.
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/verbs":
		s.handleVerbsList(w, r, ip)
		return
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/verbs/"):
		verb := strings.TrimPrefix(r.URL.Path, "/v1/verbs/")
		s.handleVerbExec(w, r, ip, verb, start)
		return
	default:
		s.audit(controlAuditEntry{
			TS: start.UTC().Format(time.RFC3339Nano), Remote: ip,
			Path: r.URL.Path, Method: r.Method,
			Decision: "not_found", Latency: time.Since(start).String(),
		})
		http.NotFound(w, r)
		return
	}
}

// authOK does a constant-time compare against the configured token.
// Missing header / malformed prefix / wrong token all return false.
func (s *controlServer) authOK(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return false
	}
	got := strings.TrimSpace(h[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
}

func (s *controlServer) handleVerbsList(w http.ResponseWriter, _ *http.Request, ip string) {
	verbs := make([]string, 0, len(controlReadOnlyVerbs))
	for v := range controlReadOnlyVerbs {
		verbs = append(verbs, v)
	}
	// Stable order so the listing is reproducible.
	sort.Strings(verbs)
	resp := map[string]any{
		"verbs": verbs,
		"note": "Read-only verbs only. Mutating verbs are not exposed " +
			"by this surface; use the CLI locally or via SSH.",
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp) // write failure means dropped client; nothing to recover
	s.audit(controlAuditEntry{
		TS: time.Now().UTC().Format(time.RFC3339Nano), Remote: ip,
		Path: "/v1/verbs", Method: http.MethodGet,
		Decision: "ok",
	})
}

type controlExecRequest struct {
	Args []string `json:"args"`
}

type controlExecResponse struct {
	Verb     string `json:"verb"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

func (s *controlServer) handleVerbExec(w http.ResponseWriter, r *http.Request, ip, verb string, start time.Time) {
	if s.cfg.ReadOnlyOnly && !controlReadOnlyVerbs[verb] {
		s.audit(controlAuditEntry{
			TS: start.UTC().Format(time.RFC3339Nano), Remote: ip,
			Path: r.URL.Path, Method: r.Method, Verb: verb,
			Decision: "forbidden", Latency: time.Since(start).String(),
		})
		http.Error(w, fmt.Sprintf("verb %q is not exposed on the control surface (read-only allowlist)", verb), http.StatusForbidden)
		return
	}

	var req controlExecRequest
	// Empty body is allowed (no args). LimitReader to defend against
	// pathological bodies; 64 KiB is generous for a verb argv.
	body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	if err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "request body must be JSON {\"args\":[...]}", http.StatusBadRequest)
			return
		}
	}

	// Cap arg count and per-arg length to bound the subprocess argv.
	const maxArgs = 16
	const maxArgLen = 256
	if len(req.Args) > maxArgs {
		http.Error(w, fmt.Sprintf("too many args (%d, max %d)", len(req.Args), maxArgs), http.StatusBadRequest)
		return
	}
	for _, a := range req.Args {
		if len(a) > maxArgLen {
			http.Error(w, fmt.Sprintf("arg too long (%d bytes, max %d)", len(a), maxArgLen), http.StatusBadRequest)
			return
		}
	}

	// Spawn the same binary. Inherit env; the subprocess sees the
	// usual polaris config / support dir. Per-request deadline to
	// keep a stuck verb from pinning the server forever.
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.BinPath, append([]string{verb}, req.Args...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
			fmt.Fprintf(&stderr, "polaris: run %s: %v\n", verb, runErr)
		}
	}

	resp := controlExecResponse{
		Verb: verb, ExitCode: exitCode,
		Stdout: stdout.String(), Stderr: stderr.String(),
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp) // write failure means dropped client; nothing to recover

	s.audit(controlAuditEntry{
		TS: start.UTC().Format(time.RFC3339Nano), Remote: ip,
		Path: r.URL.Path, Method: r.Method,
		Verb: verb, Args: req.Args, ExitCode: exitCode,
		Decision: "ok", Latency: time.Since(start).String(),
	})
}

type controlAuditEntry struct {
	TS       string   `json:"ts"`
	Remote   string   `json:"remote"`
	Method   string   `json:"method,omitempty"`
	Path     string   `json:"path,omitempty"`
	Verb     string   `json:"verb,omitempty"`
	Args     []string `json:"args,omitempty"`
	Decision string   `json:"decision"`
	ExitCode int      `json:"exit_code,omitempty"`
	Latency  string   `json:"latency,omitempty"`
}

func (s *controlServer) audit(e controlAuditEntry) {
	if s.cfg.AuditPath == "" {
		return
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	_ = store.AppendLine(s.cfg.AuditPath, data, 0o600) // best-effort audit; don't fail requests on log I/O
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
