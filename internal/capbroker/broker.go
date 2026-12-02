package capbroker

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// requestPhaseDeadline is the existing connection deadline during peer capture,
// the process snapshot and request handling, before an exec extends its budget.
const requestPhaseDeadline = 15 * time.Second

// Broker is the supervisor-side authorization + mediated-exec server. It owns
// the in-memory grants and the Unix socket the `cap exec` client dials. It is
// created by every run supervisor (autopilot), optionally seeded by grants a
// spawn-time ceremony minted. A zero-grant broker can only page; it cannot
// execute. The broker dies with the run -- when it dies the socket dies, the
// grants vanish, and the hard floor is just the wall again (fail-closed;
// design attack #8).
type Broker struct {
	mu      sync.Mutex
	grants  []*Grant
	sock    string
	token   string // routing token exported to the child; NOT authority
	runID   string
	project string
	workDir string
	ln      net.Listener
	pending map[string]PendingRequest
	// decisionNonces route an owner click back to this supervisor. They convey
	// no capability: Allow still has to complete a fresh Touch ID ceremony.
	decisionNonces map[string]string
	deciding       map[string]bool
	authorize      func(Card) (*Grant, error)
	pageCount      int
	pageLimit      int
	pageCooldown   time.Duration
	lastPageAt     time.Time
	// supervisorPID is the run's autopilot supervisor pid; a caller must have it
	// in its parent chain (design attack #12: a concurrent run can't borrow this
	// run's broker even holding the token, because its lineage traces to a
	// DIFFERENT supervisor). This replaced a broken pgid-equality check: the
	// legit caller is claude's Setsid'd child, in its OWN process group, so
	// there is no single group that contains both the supervisor and the caller
	// -- but the parent chain does reach the supervisor (Setsid changes the
	// session/group, not the parent pointer).
	supervisorPID int
	// onDeny/onUse are audit hooks; the caller wires them to the ledger.
	onEvent func(ev AuditEvent)
	now     func() time.Time
	// Immutable after construction; opt-in bounded process-local diagnostics.
	diagnostics *requestDiagnostics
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
// authority (0600 + a routing token + the caller-lineage check), is uniquely named per
// run, and is removed on Close -- so temp is the right home. A short hash of
// the runID keeps the name bounded regardless of the run id's length.
func SockPath(runID string) string {
	sum := sha256.Sum256([]byte(runID))
	return filepath.Join(os.TempDir(), "cmdm-cap-"+hex.EncodeToString(sum[:6])+".sock")
}

func ledgerPath() string { return support.Path("cap_audit.jsonl") }

// New creates a broker for a run, seeded with the ceremony-minted grants, and
// starts serving. token is a fresh routing secret exported to the child env;
// supervisorPID binds callers to the run (the caller's parent chain must reach
// it). Pass os.Getpid() of the autopilot supervisor. Close() tears it down.
func New(runID, project, workDir string, seed []*Grant, supervisorPID int) (*Broker, error) {
	return newBroker(runID, project, workDir, seed, supervisorPID, nil)
}

// NewWithDiagnostics enables content-free request progress before serving.
// New remains the default with no collector. Neither constructor changes
// peer/lineage authentication, ceremonies, execution or socket deadlines.
func NewWithDiagnostics(runID, project, workDir string, seed []*Grant, supervisorPID int) (*Broker, error) {
	return newBroker(runID, project, workDir, seed, supervisorPID, &requestDiagnostics{})
}

func newBroker(runID, project, workDir string, seed []*Grant, supervisorPID int, diagnostics *requestDiagnostics) (*Broker, error) {
	if supervisorPID <= 0 {
		return nil, errors.New("capbroker: New requires the run supervisor pid (a 0 would disable caller-binding)")
	}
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
		runID: runID, project: project, workDir: workDir, ln: ln,
		pending: make(map[string]PendingRequest), decisionNonces: make(map[string]string),
		deciding: make(map[string]bool), authorize: AuthorizeTouchID,
		pageLimit: defaultPageBudget, pageCooldown: defaultPageCooldown,
		supervisorPID: supervisorPID,
		now:           time.Now,
		diagnostics:   diagnostics,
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
	b.mu.Lock()
	ids := make([]string, 0, len(b.pending))
	for id := range b.pending {
		ids = append(ids, id)
	}
	b.pending = make(map[string]PendingRequest)
	b.decisionNonces = make(map[string]string)
	b.deciding = make(map[string]bool)
	b.mu.Unlock()
	for _, id := range ids {
		approvals.Remove(id)
	}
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
	Type     string   `json:"type,omitempty"`
	Token    string   `json:"token,omitempty"`
	Argv     []string `json:"argv,omitempty"`
	ID       string   `json:"id,omitempty"`
	Decision string   `json:"decision,omitempty"`
	Nonce    string   `json:"nonce,omitempty"`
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
		// Capture admission before scheduling so handler scheduling delay is
		// visible separately from peer/process-table IO.
		progress := b.diagnostics.begin()
		go b.handle(conn, progress)
	}
}

func (b *Broker) handle(conn net.Conn, progress *requestProgress) {
	defer conn.Close()
	defer progress.finish()
	// SHORT deadline for the request phase: capture the peer pid AND the process
	// table ATOMICALLY, right after Accept and before decode, so a slow-sending
	// caller can't widen a pid-read -> snapshot window (re-audit 2026-09-11: the
	// pid was read early but the snapshot was taken late, an attacker-extendable
	// TOCTOU; closed here by capturing both together under a tight deadline).
	conn.SetDeadline(time.Now().Add(requestPhaseDeadline))
	start := progress.stage("peer")
	peerPID, peerErr := socketPeerPID(conn)
	progress.completeStage("peer", start, nil)
	start = progress.stage("snapshot")
	tbl, tblErr := peerProcessTable()
	progress.completeStage("snapshot", start, nil)
	dec := json.NewDecoder(bufio.NewReader(conn))
	enc := json.NewEncoder(conn)
	if progress != nil {
		enc = json.NewEncoder(progressWriter{dst: conn, progress: progress})
	}
	var req request
	start = progress.stage("decode")
	decodeErr := dec.Decode(&req)
	progress.completeStage("decode", start, decodeErr)
	if decodeErr != nil {
		return
	}
	start = progress.stage("action")
	defer func() { progress.completeStage("action", start, nil) }()
	if req.Type == "decision" {
		b.handleDecision(req, enc)
		return
	}
	deny := func(reason string) {
		b.emit(AuditEvent{Event: "denied", RunID: b.runID, Argv: prettyPattern(strings.Join(req.Argv, "\x00")), Detail: reason})
		_ = enc.Encode(response{Type: "deny", Reason: reason})
	}
	// Routing token (not authority -- the caller-lineage check below is authority).
	if req.Token != b.token {
		deny("bad broker token")
		return
	}
	// Peer must trace up to this run's supervisor (design attack #12). A
	// concurrent run's caller traces to a different supervisor -> denied. Any
	// failure to establish the caller pid or the process table is a DENY, never
	// a skip -- that is the attack signature, not "unknowable". This includes a
	// platform with no peer implementation (errNoPeer): it refuses rather than
	// falling back to the token alone. pid + table were captured together
	// above, so there is no window to forge an edge between.
	if reason := peerDenyReason(peerPID, peerErr, tbl, tblErr, b.supervisorPID); reason != "" {
		deny(reason)
		return
	}
	// Auth passed; extend the deadline for the (possibly long) mediated exec.
	conn.SetDeadline(time.Now().Add(10 * time.Minute))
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
		pending, err := b.publishPending(req.Argv, now)
		if err != nil {
			deny(err.Error())
			return
		}
		deny("pending " + pending.ID + " — review the CapBroker card, then retry EXACTLY this command")
		return
	}
	// Config-drift gate: a bound input changed since approval => deny + (phase
	// 2) re-page. Turns TOCTOU into a refusal, not a bypass (design attack #11).
	if drift := driftedInput(hit); drift != "" {
		// A drifted grant can never become usable again. Exhaust it before
		// releasing the lock, then create a fresh exact-argv card so the
		// human sees the changed inputs instead of reaching a dead-end denial.
		hit.Uses = 0
		b.mu.Unlock()
		pending, err := b.publishPendingAfterDrift(req.Argv, now)
		if err != nil {
			deny("config drift since approval: " + drift + "; re-page refused: " + err.Error())
			return
		}
		deny("config drift since approval: " + drift + "; pending " + pending.ID + " — review the new CapBroker card")
		return
	}
	// The command runs in the directory the human approved. Refuse (without
	// spending a use) when it cannot be established, never fall back to the
	// broker process's own cwd.
	execDir, dirErr := b.approvedExecDir(hit)
	if dirErr != nil {
		b.mu.Unlock()
		deny("refused: " + dirErr.Error())
		return
	}
	if hit.Uses > 0 {
		hit.Uses--
	}
	b.mu.Unlock()

	// Mediated exec: the SUPERVISOR runs it, with a clean allowlisted env +
	// pinned config paths, so the config side channels are neutralized for
	// real (design §2.4). Streams output back.
	exit := b.execMediated(req.Argv, execDir, conn, enc)
	b.emit(AuditEvent{Event: "use", RunID: b.runID, Argv: prettyPattern(strings.Join(req.Argv, "\x00")), Factor: hit.Factor, ExitPtr: &exit})
}

const (
	pendingPreviewBytes = 240
	defaultPageBudget   = 3
	defaultPageCooldown = 30 * time.Second
)

// publishPending makes an ungranted exact command visible in the shared
// approval stream. The exact argv stays only in Broker.pending. The durable
// entry contains a routing nonce for a live ceremony, never the broker token,
// factor result, Grant, use counter, or reusable authority.
func (b *Broker) publishPending(argv []string, now time.Time) (PendingRequest, error) {
	return b.publishPendingWithPolicy(argv, now, false)
}

// publishPendingAfterDrift bypasses only the inter-page cooldown. The original
// approval has already been consumed by a changed input and the operator needs
// the replacement facts immediately. It still consumes the per-run budget.
func (b *Broker) publishPendingAfterDrift(argv []string, now time.Time) (PendingRequest, error) {
	return b.publishPendingWithPolicy(argv, now, true)
}

func (b *Broker) publishPendingWithPolicy(argv []string, now time.Time, afterDrift bool) (PendingRequest, error) {
	p, err := NewPendingRequest(b.runID, b.project, b.workDir, argv, now, defaultPageTTL)
	if err != nil {
		return PendingRequest{}, err
	}
	b.mu.Lock()
	if existing, ok := b.pending[p.ID]; ok && !existing.Expired(now) {
		b.mu.Unlock()
		return existing, nil
	}
	if b.pageLimit > 0 && b.pageCount >= b.pageLimit {
		b.mu.Unlock()
		return PendingRequest{}, fmt.Errorf("capbroker: page budget exhausted (%d per run)", b.pageLimit)
	}
	if !afterDrift && b.pageCooldown > 0 && !b.lastPageAt.IsZero() {
		remaining := b.pageCooldown - now.Sub(b.lastPageAt)
		if remaining > 0 {
			b.mu.Unlock()
			return PendingRequest{}, fmt.Errorf("capbroker: page cooldown active; retry in %s", remaining.Round(time.Second))
		}
	}
	b.pending[p.ID] = p
	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)
	nonce := hex.EncodeToString(nonceBytes)
	b.decisionNonces[p.ID] = nonce
	b.pageCount++
	b.lastPageAt = now
	b.mu.Unlock()

	preview := secrets.Apply(strings.Join(argv, " "))
	if len(preview) > pendingPreviewBytes {
		end := pendingPreviewBytes
		for end > 0 && !utf8.RuneStart(preview[end]) {
			end--
		}
		preview = preview[:end] + "…"
	}
	if err := approvals.Write(approvals.Entry{
		ID: p.ID, Project: p.Project, Tool: "CapBroker", Preview: preview,
		Kind: "cap", Socket: b.sock, Nonce: nonce,
		OwnerPID: b.supervisorPID, CreatedAt: p.CreatedAt,
		RunID: p.RunID, ArgvHash: p.ArgvHash, ExpiresAt: p.ExpiresAt,
	}); err != nil {
		b.mu.Lock()
		delete(b.pending, p.ID)
		delete(b.decisionNonces, p.ID)
		// A projection that never became visible is not a page. The cooldown
		// prevents another concurrent page from racing this rollback.
		if b.pageCount > 0 && b.lastPageAt.Equal(now) {
			b.pageCount--
			b.lastPageAt = time.Time{}
		}
		b.mu.Unlock()
		return PendingRequest{}, fmt.Errorf("could not publish approval request: %w", err)
	}
	return p, nil
}

func (b *Broker) handleDecision(req request, enc *json.Encoder) {
	respond := func(ok bool, detail string) {
		_ = enc.Encode(map[string]any{"ok": ok, "error": detail})
	}
	b.mu.Lock()
	p, ok := b.pending[req.ID]
	nonce := b.decisionNonces[req.ID]
	validNonce := len(nonce) == len(req.Nonce) &&
		subtle.ConstantTimeCompare([]byte(nonce), []byte(req.Nonce)) == 1
	if !ok || !validNonce || p.Expired(b.now()) {
		if ok && p.Expired(b.now()) {
			delete(b.pending, req.ID)
			delete(b.decisionNonces, req.ID)
			delete(b.deciding, req.ID)
			approvals.Remove(req.ID)
		}
		b.mu.Unlock()
		respond(false, "CapBroker request is stale, expired, or has an invalid routing nonce")
		return
	}
	if req.Decision == "deny" {
		delete(b.pending, req.ID)
		delete(b.decisionNonces, req.ID)
		delete(b.deciding, req.ID)
		b.mu.Unlock()
		approvals.Remove(req.ID)
		b.emit(AuditEvent{Event: "denied", RunID: b.runID,
			Argv: prettyPattern(strings.Join(p.Argv, "\x00")), Detail: "owner denied pending request"})
		respond(true, "")
		return
	}
	if req.Decision != "allow" {
		b.mu.Unlock()
		respond(false, "CapBroker decision must be allow or deny")
		return
	}
	if b.deciding[req.ID] {
		b.mu.Unlock()
		respond(false, "Touch ID ceremony is already in progress")
		return
	}
	b.deciding[req.ID] = true
	b.mu.Unlock()

	card, cardErr := p.Card(b.now())
	var grant *Grant
	var authErr error
	if cardErr == nil {
		grant, authErr = b.authorize(card)
	} else {
		authErr = cardErr
	}

	b.mu.Lock()
	current, stillPending := b.pending[req.ID]
	stillSame := stillPending && current.ArgvHash == p.ArgvHash &&
		b.decisionNonces[req.ID] == nonce && !current.Expired(b.now())
	delete(b.deciding, req.ID)
	delete(b.pending, req.ID)
	delete(b.decisionNonces, req.ID)
	if authErr == nil && grant != nil && stillSame {
		if grant.Deadline.IsZero() || grant.Deadline.After(p.ExpiresAt) {
			grant.Deadline = p.ExpiresAt
		}
		b.grants = append(b.grants, grant)
	}
	b.mu.Unlock()
	approvals.Remove(req.ID)
	if authErr != nil || grant == nil || !stillSame {
		if authErr == nil {
			authErr = errors.New("request expired or changed during Touch ID authorization")
		}
		b.emit(AuditEvent{Event: "denied", RunID: b.runID,
			Argv: prettyPattern(strings.Join(p.Argv, "\x00")), Detail: authErr.Error()})
		respond(false, "Touch ID authorization failed: "+authErr.Error())
		return
	}
	b.emit(AuditEvent{Event: "minted", RunID: b.runID,
		Argv: prettyPattern(strings.Join(p.Argv, "\x00")), Detail: p.ID, Factor: grant.Factor})
	respond(true, "")
}

// approvedExecDir returns the directory a brokered command must run in: the
// run's workDir, the same one shown on the approval card and sampled for the
// drift gate and resolved-effects card. It errors when that directory is empty,
// gone, not a directory, or differs from the one the grant was approved for. A
// seeded grant with no WorkDir of its own carries no competing claim (every
// production grant is minted from a card with a non-empty WorkDir).
func (b *Broker) approvedExecDir(g *Grant) (string, error) {
	if strings.TrimSpace(b.workDir) == "" {
		return "", errors.New("the run has no work directory to execute in")
	}
	if g.WorkDir != "" && filepath.Clean(g.WorkDir) != filepath.Clean(b.workDir) {
		return "", fmt.Errorf("the run's work directory %q differs from the approved %q", b.workDir, g.WorkDir)
	}
	info, err := os.Stat(b.workDir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("the approved work directory %q no longer exists", b.workDir)
		}
		return "", fmt.Errorf("the approved work directory %q is unreadable: %v", b.workDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the approved work directory %q is not a directory", b.workDir)
	}
	return b.workDir, nil
}

// execMediated runs argv with a hardened env and streams stdout/stderr back,
// then a done frame with the exit code.
func (b *Broker) execMediated(argv []string, dir string, conn net.Conn, enc *json.Encoder) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	hardened := hardenArgv(argv)
	cmd := exec.CommandContext(ctx, hardened[0], hardened[1:]...)
	cmd.Env = hardenedEnv()
	cmd.Dir = dir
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

// errNoPeer marks a platform that structurally cannot read the process table
// (the non-darwin stub). Distinguished from a runtime `ps` failure so inLineage
// fails CLOSED on darwin and only SKIPS where the table is unavailable by
// construction. Defined here (untagged) so both peer files + inLineage see it.
var errNoPeer = errors.New("peer lineage check is not supported on this platform; refusing")

// peerDenyReason decides whether the connected peer may proceed. It returns ""
// to admit, or the self-describing refusal reason. Fail-closed: an
// unsupported platform (errNoPeer), an unreadable peer pid or process table,
// or a chain that does not reach the supervisor are all refusals. Pure and
// untagged so every platform's decision is testable on any OS.
func peerDenyReason(peerPID int, peerErr error, tbl map[int]int, tblErr error, supervisorPID int) string {
	if errors.Is(peerErr, errNoPeer) || errors.Is(tblErr, errNoPeer) {
		return errNoPeer.Error()
	}
	if peerErr != nil || peerPID <= 0 || tblErr != nil || !walkLineage(peerPID, supervisorPID, tbl) {
		return "caller is not part of this run (peer unverifiable or lineage does not reach the run supervisor)"
	}
	return ""
}

// inLineage reports whether callerPID has ancestorPID in its parent chain, read
// from a SINGLE process-table snapshot. This binds a caller to its run: the
// legit caller descends from claude's Setsid'd child, whose ppid chain still
// reaches the autopilot supervisor (Setsid changes session/group, not the
// parent pointer), while a concurrent run's caller reaches a DIFFERENT
// supervisor. A re-audit (2026-09-11) showed the old per-hop `ps` walk was
// fail-open to a reap race (100% at <=8ms); the snapshot + fail-CLOSED semantics
// close it: a pid missing from the table, or a chain that reaches init without
// the ancestor, is DENIED. An unsupported platform (errNoPeer) is also denied.
func inLineage(callerPID, ancestorPID int) bool {
	if callerPID == ancestorPID {
		return true
	}
	tbl, err := peerProcessTable()
	if err != nil {
		return false // unsupported platform or a real read failure -> deny
	}
	return walkLineage(callerPID, ancestorPID, tbl)
}

// parseProcPPID extracts the parent pid from a Linux /proc/<pid>/stat line.
// ppid is field 4, but comm (field 2) is parenthesized and may itself contain
// spaces or ')' -- so parse from the LAST ')': the fields after it are
// state, ppid, ... (the canonical robust /proc/stat parse). Pure + untagged so
// it is unit-testable on any OS; peer_linux.go feeds it real /proc content.
func parseProcPPID(stat string) (int, bool) {
	r := strings.LastIndexByte(stat, ')')
	if r < 0 {
		return 0, false
	}
	fields := strings.Fields(stat[r+1:])
	if len(fields) < 2 { // [0]=state, [1]=ppid
		return 0, false
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, false
	}
	return ppid, true
}

// walkLineage walks callerPID's parent chain in a GIVEN process-table snapshot,
// returning true iff it reaches ancestorPID. Pure (the snapshot is passed in, so
// handle can capture it atomically with the peer pid). Fail-closed: a pid
// missing from the table, or a chain reaching init without the ancestor, is
// false; bounded at 64 hops.
func walkLineage(callerPID, ancestorPID int, tbl map[int]int) bool {
	pid := callerPID
	for hops := 0; hops < 64 && pid > 1; hops++ {
		if pid == ancestorPID {
			return true
		}
		pp, ok := tbl[pid]
		if !ok {
			return false
		}
		pid = pp
	}
	return pid == ancestorPID
}

// hardenedEnv is the BUILT-minimal environment for a brokered exec (not
// inherited), so ambient env creds and settings the agent could set are absent.
// It neutralizes the CONFIG side channels (git global/system config, the SSRF
// path to instance metadata) and pins git-over-ssh. It deliberately does NOT
// zero the user's aws/gcloud CREDENTIAL files: a re-audit (2026-09-11) showed
// that left a brokered `aws` unable to authenticate at all (a dead grant). In
// phase 1 the authorized command uses the user's OWN ambient creds -- safe
// because the whole-argv match + the flag blocklist pin the exact command and
// forbid --profile/--endpoint redirection. Per-grant LEAST-PRIVILEGE credential
// vaulting is the phase-2 completion bar (disclosed on the card at mint).
func hardenedEnv() []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"AWS_EC2_METADATA_DISABLED=true", // block SSRF-to-metadata; no legit downside
		"GIT_SSH_COMMAND=ssh -F /dev/null -o IdentitiesOnly=yes -o IdentityAgent=none",
		// rsync spawns its OWN ssh (not covered by argv hardening); RSYNC_RSH
		// pins it. -e/--rsh are blocked for the agent, so it can't override.
		"RSYNC_RSH=ssh -F /dev/null -o IdentitiesOnly=yes -o IdentityAgent=none",
	}
}

// hardenArgv neutralizes per-binary EXEC side channels that env cannot reach: a
// DIRECT ssh/scp/sftp reads ~/.ssh/config (agent-writable, and its ProxyCommand/
// LocalCommand is arbitrary exec), and git runs the repo's agent-authored hooks.
// The supervisor PREPENDS the neutralizers the agent itself cannot (they are
// blocked flags for the agent, but the supervisor is trusted), so a brokered
// ssh/git can't be laundered into arbitrary code execution. Additive + safe: a
// grant that already carried -F/-c would have been denied by blockedFlag.
func hardenArgv(argv []string) []string {
	if len(argv) == 0 {
		return argv
	}
	switch binaryName(argv) {
	case "ssh", "scp", "sftp":
		return append([]string{argv[0], "-F", "/dev/null"}, argv[1:]...)
	case "git":
		// Neutralize git's exec side channels a re-audit (2026-09-11) measured:
		// repo-local hooks, credential.helper (a `!sh` helper), the ext:: remote
		// protocol, and the fsmonitor hook. Each -c overrides repo/global config.
		return append([]string{argv[0],
			"-c", "core.hooksPath=/dev/null",
			"-c", "credential.helper=",
			"-c", "protocol.ext.allow=never",
			"-c", "core.fsmonitor=false",
		}, argv[1:]...)
	}
	return argv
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
