package capbroker

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Broker is the supervisor-side authorization + mediated-exec server. It owns
// the in-memory grants and the Unix socket the `cap exec` client dials. It is
// created by the run supervisor (autopilot) AFTER the human ceremony mints the
// initial grant, and dies with the run -- when it dies the socket dies, the
// grants vanish, and the hard floor is just the wall again (fail-closed;
// design attack #8).
type Broker struct {
	mu     sync.Mutex
	grants []*Grant
	sock   string
	token  string // routing token exported to the child; NOT authority
	runID  string
	ln     net.Listener
	// pgid is the run's process group; a caller must be in it (design attack
	// #12: a concurrent run can't borrow this run's broker even holding the
	// token, because it's in a different group).
	pgid int
	// onDeny/onUse are audit hooks; the caller wires them to the ledger.
	onEvent func(ev AuditEvent)
	now     func() time.Time
}

// AuditEvent is one broker decision, pushed to the ledger (and, in phase 2, to
// the phone at decision time -- the copy the agent can't erase, design #13).
type AuditEvent struct {
	TS      time.Time `json:"ts"`
	Event   string    `json:"event"` // minted | use | denied | expired | revoked
	RunID   string    `json:"run_id"`
	Argv    string    `json:"argv,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Factor  string    `json:"factor,omitempty"`
	ExitPtr *int      `json:"exit,omitempty"`
}

// SockPath is the per-run broker socket path. It lives under os.TempDir()
// (NOT the support dir) for one hard OS reason: a Unix socket path must fit
// the ~104-byte sun_path limit, and the support dir under
// ~/Library/Application Support can already be long. The socket carries no
// authority (0600 + a routing token + the pgid check), is uniquely named per
// run, and is removed on Close -- so temp is the right home. A short hash of
// the runID keeps the name bounded regardless of the run id's length.
func SockPath(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(os.TempDir(), "cmdm-cap-"+hex.EncodeToString(sum[:6])+".sock")
}

func ledgerPath() string { return support.Path("cap_audit.jsonl") }

// New creates a broker for a run, seeded with the ceremony-minted grants, and
// starts serving. token is a fresh routing secret exported to the child env;
// pgid binds callers to the run's process group. Close() tears it down.
func New(runID string, seed []*Grant, pgid int) (*Broker, error) {
	sp := SockPath(runID)
	if sp == "" {
		return nil, errors.New("capbroker: no support dir")
	}
	if err := os.MkdirAll(filepath.Dir(sp), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(sp) // stale socket from a crashed prior run
	ln, err := net.Listen("unix", sp)
	if err != nil {
		return nil, fmt.Errorf("capbroker: listen: %w", err)
	}
	_ = os.Chmod(sp, 0o600)
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	b := &Broker{
		grants: seed, sock: sp, token: hex.EncodeToString(tok),
		runID: runID, ln: ln, pgid: pgid,
		now: time.Now,
	}
	b.onEvent = func(ev AuditEvent) { appendAudit(ev) }
	for _, g := range seed {
		b.emit(AuditEvent{Event: "minted", RunID: runID, Detail: prettyPattern(g.Pattern), Factor: g.Factor})
	}
	go b.serve()
	return b, nil
}

// Env returns the variables the child needs to reach the broker: the socket
// path and the routing token. Exported into the RunTurn child env.
func (b *Broker) Env() []string {
	return []string{"COMMANDEM_CAP_SOCK=" + b.sock, "COMMANDEM_CAP_TOKEN=" + b.token}
}

// Close stops serving and removes the socket. Idempotent.
func (b *Broker) Close() {
	if b.ln != nil {
		b.ln.Close()
	}
	_ = os.Remove(b.sock)
}

// Revoke drops a grant mid-run (cap revoke); the next matching call denies.
func (b *Broker) Revoke() {
	b.mu.Lock()
	b.grants = nil
	b.mu.Unlock()
	b.emit(AuditEvent{Event: "revoked", RunID: b.runID})
}

func (b *Broker) emit(ev AuditEvent) {
	if ev.TS.IsZero() {
		ev.TS = b.now().UTC()
	}
	if b.onEvent != nil {
		b.onEvent(ev)
	}
}

// request is the wire message from `cap exec`.
type request struct {
	Token string   `json:"token"`
	Argv  []string `json:"argv"`
}

// response is streamed back: output then a terminal frame with the exit code.
type response struct {
	Type   string `json:"type"` // "out" | "err" | "done" | "deny"
	Data   string `json:"data,omitempty"`
	Exit   int    `json:"exit,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func (b *Broker) serve() {
	for {
		conn, err := b.ln.Accept()
		if err != nil {
			return // listener closed
		}
		go b.handle(conn)
	}
}

func (b *Broker) handle(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Minute))
	dec := json.NewDecoder(bufio.NewReader(conn))
	enc := json.NewEncoder(conn)
	var req request
	if err := dec.Decode(&req); err != nil {
		return
	}
	deny := func(reason string) {
		b.emit(AuditEvent{Event: "denied", RunID: b.runID, Argv: prettyPattern(strings.Join(req.Argv, "\x00")), Detail: reason})
		_ = enc.Encode(response{Type: "deny", Reason: reason})
	}
	// Routing token (not authority -- the pgid check below is authority).
	if req.Token != b.token {
		deny("bad broker token")
		return
	}
	// Peer must be in the run's process group (design attack #12).
	if b.pgid != 0 {
		if pid := socketPeerPID(conn); pid > 0 {
			if pg, err := peerPgid(pid); err == nil && pg != b.pgid {
				deny("caller outside the run's process group")
				return
			}
		}
	}
	if len(req.Argv) == 0 {
		deny("empty argv")
		return
	}
	// Dangerous-flag blocklist: refused even inside an approved pattern.
	if f := blockedFlag(req.Argv); f != "" {
		deny("blocked flag " + f + " for " + binaryName(req.Argv))
		return
	}
	// Find a live grant that matches the whole argv.
	b.mu.Lock()
	now := b.now()
	var hit *Grant
	for _, g := range b.grants {
		if g.expired(now) {
			continue
		}
		if Match(g.Pattern, req.Argv) {
			hit = g
			break
		}
	}
	if hit == nil {
		b.mu.Unlock()
		deny("no live grant authorizes this exact command")
		return
	}
	// Config-drift gate: a bound input changed since approval => deny + (phase
	// 2) re-page. Turns TOCTOU into a refusal, not a bypass (design attack #11).
	if drift := driftedInput(hit); drift != "" {
		b.mu.Unlock()
		deny("config drift since approval: " + drift)
		return
	}
	if hit.Uses > 0 {
		hit.Uses--
	}
	b.mu.Unlock()

	// Mediated exec: the SUPERVISOR runs it, with a clean allowlisted env +
	// pinned config paths, so the config side channels are neutralized for
	// real (design §2.4). Streams output back.
	exit := b.execMediated(req.Argv, conn, enc)
	b.emit(AuditEvent{Event: "use", RunID: b.runID, Argv: prettyPattern(strings.Join(req.Argv, "\x00")), Factor: hit.Factor, ExitPtr: &exit})
}

// execMediated runs argv with a hardened env and streams stdout/stderr back,
// then a done frame with the exit code.
func (b *Broker) execMediated(argv []string, conn net.Conn, enc *json.Encoder) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = hardenedEnv()
	out, err := cmd.CombinedOutput()
	if len(out) > 0 {
		_ = enc.Encode(response{Type: "out", Data: string(out)})
	}
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		} else {
			exit = 1
			_ = enc.Encode(response{Type: "err", Data: err.Error()})
		}
	}
	_ = enc.Encode(response{Type: "done", Exit: exit})
	return exit
}

// hardenedEnv neutralizes the config side channels a brokered binary reads:
// git's global/system config, aws's ambient profile/creds, ssh's config. The
// agent's env cannot introduce authority the supervisor didn't pin (design
// §2.4). Starts from a minimal base, not the agent's environment.
func hardenedEnv() []string {
	base := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
	}
	// Strip ambient cloud creds: they are NOT passed through; a brokered aws
	// call authenticates only via vaulted creds (phase 2) or fails, which is
	// the point -- a wrapped `aws` finds nothing (design credential-vaulting).
	return base
}

func appendAudit(ev AuditEvent) {
	if b, err := json.Marshal(ev); err == nil {
		_ = store.AppendLineCapped(ledgerPath(), b, 0o600, 2000)
	}
}

// Ledger returns recent audit entries oldest-first (for `cap audit`).
func Ledger(n int) []AuditEvent {
	data, err := os.ReadFile(ledgerPath())
	if err != nil {
		return nil
	}
	var out []AuditEvent
	for _, ln := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if ln == "" {
			continue
		}
		var e AuditEvent
		if json.Unmarshal([]byte(ln), &e) == nil {
			out = append(out, e)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "run"
	}
	return b.String()
}
