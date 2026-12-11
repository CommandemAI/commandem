package agents

// Interactive per-tool approval for the chat proxy.
//
// Mechanism (ToS-clean, no reverse engineering): the proxy spawns
// claude with a documented PreToolUse hook (via --settings). claude
// runs that hook before every consequential tool and BLOCKS its turn
// until the hook returns a decision (empirically verified: claude
// waits the hook's full runtime and honors a deny under
// --permission-mode default in headless -p mode). The hook is a tiny
// `commandem __chat-permission-hook` process; it rendezvouses with this
// running proxy over a proxy-owned unix socket. The proxy emits a
// `confirm` ChatEvent to the window, waits for the user's Allow/Deny
// routed back in on the proxy's own stdin, and replies to the hook.
//
// Safety invariants:
//   - The hard floor stays --disallowedTools (RiskyToolDenylist),
//     unchanged. claude evaluates that BEFORE the hook, so a denied
//     tool never reaches this gate - an Allow here can only un-gate a
//     tool claude already permits, never un-deny a denied one.
//   - Fail-closed everywhere: timeout, ctx cancel, proxy gone,
//     malformed input, socket error -> deny.
//   - Socket lives in a 0700 temp dir (owner-only); no token needed.
//   - Lifetime-scoped: created per chat session, unlinked on exit.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/secrets"

	"crypto/rand"
	"encoding/hex"
	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/autogate"
	"github.com/CommandemAI/commandem/internal/chattransport"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// interactiveApprovalMatcher is the claude hook `matcher` (a regex
// over tool name): the consequential, state-changing tools only.
// Read-only tools (Read/Glob/Grep/WebSearch/WebFetch/...) are
// deliberately NOT gated - prompting on every file read would make the
// feature unusable. This mirrors what "ask me before tools" means in
// practice.
const interactiveApprovalMatcher = "Bash|Edit|Write|NotebookEdit|MultiEdit"

// permTimeout is the authoritative wait for a human decision. The
// claude-side hook `timeout` is set well above this so the proxy
// always decides first (deny + a notice on expiry), rather than claude
// killing the hook out from under us.
const permTimeout = 5 * time.Minute

// hookMatcherTimeoutSecs is the claude hook `timeout` (seconds): a
// generous ceiling above permTimeout so the proxy is authoritative.
const hookMatcherTimeoutSecs = 600

// hookPayload is the subset of claude's PreToolUse hook stdin the
// gate needs. The hook process forwards its stdin verbatim; the proxy
// parses this.
type hookPayload struct {
	Cwd       string          `json:"cwd"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	ToolUseID string          `json:"tool_use_id"`
}

// permDecision is the proxy -> hook reply over the unix socket.
type permDecision struct {
	Decision string `json:"decision"` // "allow" | "deny"
	Reason   string `json:"reason,omitempty"`
	source   string
	scope    string
}

// A gate never reuses a published confirmation ID: trusted stdin has no nonce.
// Refuse at a fixed lifetime ceiling rather than evicting IDs into reauthorization.
const maxPermGateOffers = 4096
const maxPermGateOfferIDBytes = 256

type pendingOfferPhase uint8

const (
	pendingOffered pendingOfferPhase = iota
	pendingClaimed
	pendingCompleted
	pendingRetired
)

type pendingOffer struct {
	gate                        *permGate
	id                          string
	ctx                         context.Context
	ch                          chan permDecision
	done                        chan struct{}
	phase                       pendingOfferPhase
	result                      permDecision
	finished                    bool
	deadline                    time.Time // zero until emit(confirm) returns, as in the legacy wait
	nonce, pattern, rawPattern  string
	root, project, conversation string
	actions                     []policy.GrantAction
}

// socket is set by the internal entry point, never by a wire Source label.
type pendingAnswer struct {
	decision, reason, source, scope, pattern, nonce string
	socket                                          bool
}

// permGate is the proxy-side permission rendezvous.
type permGate struct {
	// yolo is the owner's YOLO grant, armed in memory only (yolo.go).
	yolo                 *yoloState
	approvalPosture      sharedApprovalPosture
	approvalPostureBound bool // constructed once, never supplied by a record or hook

	workingDir    string
	conversation  string
	sharedPending map[string][]policy.GrantAction
	allowOverride bool // one-time hard-floor overrides armed (gate prompts the floor)
	// autoApproveDefault: acceptEdits-mode semantics -- the gate is a
	// POLICY enforcement point, not a universal prompter: any call that is
	// not policy-ask, elevated, or floor auto-approves without a card.
	// The 2026-07-27 incident this encodes: arming the gate in acceptEdits
	// with default-mode prompting carded EVERY bash command, and unattended
	// cards fail closed on timeout -- "the agent literally can't do
	// anything". Presence counts means the INTERESTING calls reach you,
	// not that everything stops.
	autoApproveDefault bool
	// claudeAuto: the chat runs in Claude's own Auto permission mode. The
	// gate answers through autogate.Decide and replies "defer" (no decision,
	// so Claude's classifier decides) where the owner's rules say nothing.
	claudeAuto bool
	// approveAll is the explicit per-session approve-all opt-in (m-84150be4):
	// a call that would raise a card auto-approves, except the protected set
	// (approveAllProtected). Never persisted; a new session starts off.
	approveAll       bool
	ownerlessMode    string
	fullOrdinaryAuto bool          // Full may use the ordinary policy path without reading saved grants
	approvalTimeout  time.Duration // test seam; zero uses permTimeout
	// nonces authenticate socket decisions per pending id (audit H1).
	nonces map[string]string
	// sessionAllows: friendly patterns the user "always allowed" for THIS
	// session via the confirm card (the no-dead-ends prompt). Matched
	// before the ask tier -- an always-allow is the user's newer, explicit
	// word. Guarded by mu; dies with the gate.
	sessionAllows []string
	// sessionFloorAllows: HARD-FLOOR patterns (ssh/scp/rsync/cloud CLIs/...)
	// the supervising human "always allowed" for THIS session via the card's
	// scoped menu. Kept SEPARATE from sessionAllows on purpose: the C3
	// invariant keeps ordinary session-allows from ever matching a floor call
	// (fail-closed by default). This list is the human's explicit, disclosed
	// per-session lift of that floor -- it exists only because a live human at
	// the gate armed overrides and then said "stop re-prompting me for THIS".
	// Interactive-only, in-memory, dies with the gate; never touches persisted
	// policy and never reaches an unattended run. Every match is audited as an
	// "override". Guarded by mu.
	sessionFloorAllows []string
	dir                string // 0700 temp dir holding the socket
	sock               string // absolute unix socket path
	project            string // owning project (for the cross-project approvals registry)
	provider           string // actual provider when observable at gate construction
	account            string // non-secret account Profile identifier
	session            string // provider session identifier when already known
	// incognito suppresses tool ARGUMENTS in the durable ledgers. The audit
	// and approvals records must still exist (a retention mode is not an
	// excuse to lose the decision history), so the tool name, kind, decision
	// and reason are kept and the arguments become a salted-free digest.
	incognito bool
	ln        net.Listener
	emit      func(ChatEvent)

	// tier, when a bypass tier (Guarded / GuardedWeb), makes handle() CLASSIFY
	// each call: a reversible/local (or, under GuardedWeb, web-read) call is
	// auto-approved without a prompt; only a liftable outward call is routed to
	// the human. AutonomyStandard (the default) leaves the legacy behavior --
	// every matched call prompts. See autonomy.go.
	tier AutonomyTier

	// globalPin is the digest of the global policy.toml when this chat
	// session started. A mid-session edit of that file lifts nothing for this
	// session (policy.LoadGlobalPinned). Mission m-9f0d252a.
	globalPin policy.GlobalSnapshot

	// projectPin is the project commandem.toml [policy] as it stood when this
	// session spawned (bindWorkingDir). The agent can write that file, so
	// DELETING a deny or ask rule there must not loosen this session; the pin
	// keeps every start-time deny/ask. (An added allow is already inert:
	// policy.effective ignores repository allow.) Taking it at spawn matters
	// because in Full/bypass tiers only Bash is gated, so "Edit the file, then
	// Bash" would otherwise reach its first gated decision on an already loosened
	// file. pinnedProject takes it lazily only for a gate nobody bound.
	// projectPinMu guards it. Mission m-9f0d252a.
	projectPinMu sync.Mutex
	projectPin   policy.ProjectSnapshot

	// policyWritten is set once this session made a gate_control posture call
	// touching policy.toml (guarded by mu); it ends the pin-only repair card.
	policyWritten bool

	// Posture-file evidence this gate wrote (agentpolicy.PostureEvidence), kept
	// so it can be put back if the allowed command erased it (guarded by mu).
	postureEv *agentpolicy.PostureEvidence

	// policy is the session's effective fleet policy: ask-tier rules make a
	// call ALWAYS prompt (even in bypass tiers that would auto-approve it).
	policy policy.Effective

	mu           sync.Mutex
	pending      map[string]chan permDecision // compatibility view; not authority by itself
	offers       map[string]*pendingOffer
	seenOfferIDs map[string]struct{}
	closed       bool
}

// newPermGate creates the owner-only socket the hook will dial. project
// labels the entries this gate publishes to the cross-project approvals
// registry so the inbox can attribute each prompt.
func newPermGate(emit func(ChatEvent), project string, incognito bool, postures ...sharedApprovalPosture) (*permGate, error) {
	if len(postures) > 1 {
		return nil, errors.New("perm gate: multiple approval postures")
	}
	posture := sharedApprovalPosture{}
	postureBound := len(postures) == 1
	if postureBound {
		posture = postures[0]
	}

	dir, err := makePermGateDir()
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, "s.sock")
	// macOS sun_path is ~104 bytes. The base is a short owned dir that never
	// depends on TMPDIR, so this is a belt-and-braces check that fails before
	// listen rather than at connect time.
	if len(sock) > permGateMaxSockPath {
		os.RemoveAll(dir)
		return nil, errors.New("perm gate: socket path too long")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("perm gate: listen: %w", err)
	}
	traceApprovalSocket(sock, incognito, "create", "listening")
	publishPermGateDiagSocket(sock)
	return &permGate{
		dir: dir, sock: sock, project: project, ln: ln, emit: emit, incognito: incognito,
		approvalPosture: posture, approvalPostureBound: postureBound,
		globalPin: policy.SnapshotGlobal(),
		pending:   map[string]chan permDecision{},
	}, nil
}

// permGateDiagSockEnv names a TEST-ONLY, env-gated diagnostic seam: when set,
// a newly constructed permGate publishes its own hook socket path to this
// file. Production code never reads this env var, and nothing in this
// package consults it either -- it exists solely so a real-process test can
// dial the socket exactly as the `commandem __chat-permission-hook`
// subprocess does, without a real claude binary around to invoke that hook
// for it (the fixture's stand-in SDK bypasses claude entirely, so it never
// receives claude's own --settings argv carrying the socket path). See
// Mission m-60289f3a / t-5158b9d9, docs/design-chat-survive-app-recovery.md's
// "Open gap": pending-approval continuity across an owner swap was
// architecturally plausible but had never been exercised with real
// processes before this seam existed.
const permGateDiagSockEnv = "COMMANDEM_CHAT_PERMGATE_SOCK_FILE"

// publishPermGateDiagSocket is the seam's write side: a no-op unless the env
// var above is set, and best-effort even then -- a failed write degrades to
// "the test can't find the socket", never to a broken chat session.
func publishPermGateDiagSocket(sock string) {
	path := os.Getenv(permGateDiagSockEnv)
	if path == "" {
		return
	}
	_ = store.WriteAtomic(path, []byte(sock), 0o600)
}

// settingsJSON is the inline --settings value: a PreToolUse hook that
// invokes `commandem __chat-permission-hook --sock <sock>`. exe is the
// resolved commandem binary path. When allowElevated is set, WebFetch is added
// to the matcher so the elevated web-fetch tool is caught by the gate (the
// Bash-based elevated tools already match via "Bash"); without it, WebFetch
// stays hard-walled by --disallowedTools and never reaches here.
func (g *permGate) settingsJSON(exe string, allowElevated bool) string {
	cmd := shellQuote(exe) + " __chat-permission-hook --sock " + shellQuote(g.sock)
	if g.ownerlessMode != "" && filepath.IsAbs(g.workingDir) {
		cmd += " --posture " + shellQuote(g.ownerlessMode) + " --dir " + shellQuote(g.workingDir) + " --project " + shellQuote(g.project)
		if g.incognito {
			cmd += " --private"
		}
	}
	matcher := interactiveApprovalMatcher
	if g.fullOrdinaryAuto && !g.allowOverride {
		// Full: shell, web fetch and file writes reach the gate. An owner Ask
		// on WebFetch is left off the wall when a gate is present, and a write
		// to a posture file must hit the journaled tripwire (Fable pass 67.75,
		// finding 3). Ordinary edits auto-allow in the gate. Reads skip it.
		matcher = interactiveApprovalMatcher + "|WebFetch"
	} else if g.tier.isBypassTier() {
		// A bypass autonomy tier routes ONLY the outward-capable tools through
		// the hook (where handle() classifies them); edits/writes are always
		// reversible and auto-run under bypassPermissions without a hook trip.
		matcher = "Bash|WebFetch"
	} else if allowElevated {
		matcher += "|WebFetch"
	}
	cfg := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": matcher,
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": cmd,
							"timeout": hookMatcherTimeoutSecs,
						},
					},
				},
			},
		},
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}

// serve accepts hook connections until ctx is done or the gate is
// closed. One connection == one gated tool call.
func (g *permGate) serve(ctx context.Context) {
	for {
		conn, err := g.ln.Accept()
		if err != nil {
			return // listener closed (gate.close) - normal shutdown
		}
		go g.handle(ctx, conn)
	}
}

type stdioOwnerGoneKey struct{}

// WithStdioOwnerGone marks the ordinary pipe transport. Unix-transport
// consumers can reconnect, so they have no such permanent-loss signal.
func WithStdioOwnerGone(ctx context.Context, gone <-chan struct{}) context.Context {
	return context.WithValue(ctx, stdioOwnerGoneKey{}, gone)
}

const approvalUnavailableAction = "This needs your approval later. Stop and report. Do not retry."
const ownerGoneApprovalReason = "The chat approval reader disconnected. " + approvalUnavailableAction

func stdioOwnerGone(ctx context.Context) <-chan struct{} {
	gone, _ := ctx.Value(stdioOwnerGoneKey{}).(<-chan struct{})
	return gone
}

func ownerOutputClosed(gone <-chan struct{}) bool {
	select {
	case <-gone:
		return true
	default:
		return false
	}
}

// handle services one hook connection: read the payload, emit a
// confirm event, wait for the routed-in decision, reply. Fail-closed.
func (g *permGate) handle(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	timeout := g.approvalTimeout
	if timeout <= 0 {
		timeout = permTimeout
	}
	conn.SetDeadline(time.Now().Add(timeout + 30*time.Second))

	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}

	// Out-of-band decision delivery: `commandem approve-tool` (which may be
	// a DIFFERENT process than the one that started the chat — the
	// cross-project inbox) dials this socket with a decision message.
	// Discriminated from a hook payload by type:"decision" (hook payloads
	// carry tool_name, never a type field), and routed to the waiting
	// handler via resolve (idempotent, so the in-pane stdin path and this
	// can't double-apply).
	var dec struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		Nonce    string `json:"nonce"`
		// Scope + Pattern: an always-allow from the cross-project INBOX
		// (session|project|global), the socket-path twin of the chat card's
		// stdin decide. Empty for a plain one-off allow/deny.
		Scope   string `json:"scope"`
		Pattern string `json:"pattern"`
		Source  string `json:"source"`
	}
	if json.Unmarshal(line, &dec) == nil && dec.Type == "decision" {
		peer := socketPeerPID(conn)
		log.Infof("chatperm: socket decision id=%s decision=%s peer_pid=%d", dec.ID, dec.Decision, peer)
		if reason := approvalSocketPeerRefusal(ctx, peer, os.Getpid()); reason != "" {
			writeDecision(conn, pendingRefusal(reason))
			return
		}
		answer := g.decidePending(dec.ID, pendingAnswer{decision: dec.Decision,
			reason: dec.Reason, source: dec.Source, scope: dec.Scope,
			pattern: dec.Pattern, nonce: dec.Nonce, socket: true})
		writeDecision(conn, answer)
		return
	}

	var p hookPayload
	if json.Unmarshal(line, &p) != nil || p.ToolName == "" {
		writeDecision(conn, permDecision{Decision: "deny",
			Reason: "commandem: unreadable permission request"})
		return
	}
	id := p.ToolUseID
	if id == "" {
		id = fmt.Sprintf("c_%d", time.Now().UnixNano())
	}
	conn = g.postureWatch(conn, id, p) // effect-based posture detection (m-f25c4c42)
	g.mu.Lock()
	project, session, provider, account := g.project, g.session, g.provider, g.account
	g.mu.Unlock()
	evidence := newApprovalEvidence(id, project, session, provider, account, p.ToolName, g.incognito)
	setApprovalCommand(evidence, bashCommand(p.ToolName, p.ToolInput))
	recordApproval(evidence, "requested", "", "provider", "", "provider")

	// POSTURE FILES (Mission m-9f0d252a step 1, owner decision 2026-12-04): a
	// call that changes the support dir's policy.toml, settings.toml, grant
	// files, the audit log or the flag record changes what agents may do, or
	// erases the evidence. Never silent. The classification is ADDITIVE: it does
	// not decide the call. Every later check (explicit deny, floor, repair,
	// source errors, grants) still runs and only the exits differ. A call that
	// ends in an allow is journaled with cause gate_control and flagged for the
	// owner first, and refused if that record cannot be written; outside Full
	// access the call is forced to the owner card, one call only; a run with no
	// human is refused. The owner's own Ask rule still asks in Full. This is a
	// tripwire, not a boundary: see agentpolicy.PostureTargets.
	postureFiles := g.postureTargets(p)
	for _, f := range postureFiles {
		if strings.Contains(f, "policy.toml") || strings.HasPrefix(f, "commandem policy") {
			g.mu.Lock()
			g.policyWritten = true
			g.mu.Unlock()
		}
	}
	g.reassertPosture()
	// Every allow in the rest of handle passes through this wrapper (it shadows
	// the package function from here on).
	writeDecision := func(c net.Conn, d permDecision) {
		if len(postureFiles) > 0 && d.Decision == "allow" {
			owner := d.source != "" && d.source != "policy" && d.source != "ownerless" && d.source != "provider"
			reason, ok := g.recordPostureAllow(id, project, provider, session, p, postureFiles, d.Reason, owner)
			if ok {
				d.Reason = reason
			} else {
				d = permDecision{Decision: "deny", Reason: reason}
			}
		}
		writeDecision(c, d)
	}
	if len(postureFiles) > 0 && (g.approvalPosture.unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		const reason = "An agent run may not change Commandem's own permission files or " +
			"their audit trail (policy, settings, grants, audit log); it needs the owner."
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		g.journalPosture(id, project, provider, p, postureFiles, "deny", reason)
		writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
		return
	}
	// CLAUDE AUTO (owner scope, 2026-12-08): answer only where the owner's
	// rules or the hard floor say something, and defer the rest to Claude's
	// classifier. A posture-file call, an unreadable policy and an Ask fall
	// through to the full gate below, which cards or refuses them.
	if g.claudeAuto && len(postureFiles) == 0 {
		if eff := policy.EffectiveMerge(g.globalPin.Load(), g.pinnedProject().Load()); eff.ApprovalSourceError() == nil {
			home, _ := os.UserHomeDir()
			d := autogate.Decide(eff, agentpolicy.ProtectedQuery{
				PostureQuery: agentpolicy.PostureQuery{SupportDir: support.Dir(), Home: home, Cwd: g.workingDir,
					Tool: p.ToolName, Command: bashCommand(p.ToolName, p.ToolInput), FilePath: toolFilePath(p.ToolName, p.ToolInput)},
				ProjectRoot: g.workingDir,
			})
			if d.Answer != autogate.Ask {
				// An Ask falls through to the gate below, which discloses itself.
				g.discloseBuiltin(p.ToolName, firstNonEmpty(bashCommand(p.ToolName, p.ToolInput), toolFilePath(p.ToolName, p.ToolInput)), d.Disclosed)
			}
			switch d.Answer {
			case autogate.Deny:
				reason := "commandem: blocked by " + d.Source + " rule " + d.Rule
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
				return
			case autogate.Allow:
				recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
				writeDecision(conn, permDecision{Decision: "allow", Reason: "commandem: allowed by " + d.Source + " rule " + d.Rule, source: "policy"})
				return
			case autogate.Defer:
				recordApproval(evidence, "resolved", "defer", "provider", "", "provider")
				writeDecision(conn, permDecision{Decision: "defer"})
				return
			}
		}
	}

	actions := sharedActions(g.workingDir, p)
	// WebFetch is a policy tool name, not a Bash command. This temporary
	// query participates only in explicit-rule evaluation, never grant data.
	policyQuery := bashCommand(p.ToolName, p.ToolInput)
	if p.ToolName == "WebFetch" {
		policyQuery = "WebFetch"
	}
	// A source can become unreadable after this chat starts. Check before
	// consuming any grant, including file actions and session permissions.
	currentPolicy := policy.EffectiveMerge(g.globalPin.Load(), g.pinnedProject().Load())
	sourceErr := currentPolicy.ApprovalSourceError()
	loadedPolicies := []policy.Effective{currentPolicy}
	if sourceErr != nil {
		// Keep restrictions loaded before a source failed as well as those
		// from the other healthy source. Do not use cached restrictions to
		// reject a legitimate, currently readable owner-policy change.
		loadedPolicies = []policy.Effective{g.policy, currentPolicy}
	}
	live := livePolicy(g.workingDir) // read ONCE per request; every pin decision below reuses it
	pinSkipReason := ""
	for _, loadedPolicy := range loadedPolicies {
		for _, action := range append(actions, policy.GrantAction{Kind: "command", Resource: policyQuery}) {
			if action.Kind != "command" || !explicitCommandDenied(loadedPolicy, action.Resource) {
				continue
			}
			if sourceErr == nil {
				// The session pin dropped the owner's mid-session narrow allow,
				// so the pinned view denies while the live file only asks for
				// repair: raise that owner card (never an auto-allow). The live
				// policy is read once per request; an empty reason is a deny.
				if reason := g.pinRepair(live, action.Resource); reason != "" {
					pinSkipReason = reason
					continue
				}
			}
			reason := "Explicit project/global deny rule"
			if sourceErr != nil {
				reason += "; " + sourceErr.Error()
			}
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
			return
		}
	}
	if sourceErr != nil && (os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "deny", Reason: sourceErr.Error()})
		return
	}
	// This diagnostic is narrower than ordinary policy Ask: native-prefix
	// equivalence of the winning owner exception has not been qualified.
	// It must precede all saved/session reuse, including store last-use touch.
	repairReason := ""
	for _, action := range append(actions, policy.GrantAction{Kind: "command", Resource: policyQuery}) {
		if action.Kind != "command" {
			continue
		}
		for _, candidate := range codexDenyCandidates(action.Resource) {
			if reason := currentPolicy.NarrowExceptionReason(candidate); reason != "" {
				repairReason = reason
				break
			}
		}
		if repairReason != "" {
			break
		}
	}
	if repairReason == "" && pinSkipReason != "" {
		repairReason = pinSkipReason
	}
	if pinSkipReason != "" && repairReason == "" {
		// Fail closed: a skipped deny must always carry a repair reason.
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "deny", Reason: "Explicit project/global deny rule"})
		return
	}
	if repairReason != "" && (os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "deny", Reason: repairReason})
		return
	}
	if done, d, entry := g.yoloDecide(p.ToolName, bashCommand(p.ToolName, p.ToolInput),
		toolFilePath(p.ToolName, p.ToolInput), currentPolicy, sourceErr, repairReason, actions...); done {
		if d.Decision == "allow" {
			g.audit(entry)
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		} else {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		}
		writeDecision(conn, d)
		return
	}
	_, unliftedFloor := sharedUnliftedFloorMatch(currentPolicy, p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	// A named approval or floor entry, or a publishing call, never takes a
	// Full auto-allow exit: it goes on to the owner like `policy test` says
	// (Fable pass 67.75, finding 1).
	// Computed in every mode (Fable A3, 2026-12-08): Guarded, Guarded-web and
	// Accept edits took the auto-approve exit below for `rm -rf ~`, a disk
	// erase, a production deploy and writes to .git/hooks or ~/.zshrc.
	namedNote := ""
	if p.ToolName == "Bash" || namedWriteTools[p.ToolName] {
		var disclosed []agentpolicy.Hit
		namedNote, disclosed = namedStopForCwd(currentPolicy, g.workingDir, p.Cwd, p.ToolName, toolFilePath(p.ToolName, p.ToolInput),
			bashCommand(p.ToolName, p.ToolInput), len(postureFiles) > 0, g.askMode())
		g.discloseBuiltin(p.ToolName, policyQuery, disclosed)
	}
	namedStop := namedNote != ""
	// The ordinary Full path does not need a saved grant. Respect every
	// recognized explicit rule before taking it. An unavailable policy,
	// a repair condition, or a restricted candidate stays on its existing path.
	if g.fullOrdinaryAuto && p.ToolName == "Bash" && sourceErr == nil && len(postureFiles) == 0 &&
		repairReason == "" && !unliftedFloor && !namedStop && ordinaryFullCommandAllowed(currentPolicy, policyQuery) {
		const reason = "Full: ordinary command allowed by loaded policy"
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		g.audit(auditEntry{Project: project, Tool: p.ToolName, Preview: policyQuery,
			Kind: "gate", Decision: "allow", Reason: reason})
		writeDecision(conn, permDecision{Decision: "allow", Reason: reason})
		return
	}
	// Full keeps the protected floor entries enforced (they continue to the
	// refusal below) but lets git push / gh / curl / wget and any entry the
	// OWNER lifted run, audited so it is never silent (Mission m-f3cedb8a).
	if g.fullOrdinaryAuto && p.ToolName == "Bash" && sourceErr == nil && len(postureFiles) == 0 &&
		repairReason == "" && !namedStop && fullOutwardAllowed(currentPolicy, policyQuery) {
		if _, isElev := MatchElevatedTool(p.ToolName, policyQuery); isElev || sharedCommandRestriction(policyQuery) != "" {
			g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
				Project: g.project, Tool: p.ToolName, Preview: policyQuery,
				Kind: "elevated", Decision: "allow", Reason: "Full: floor command allowed (outward or owner-lifted)"})
		}
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "allow", Reason: "Full: floor command allowed (outward or owner-lifted)"})
		return
	}
	inactiveGrantReason := ""
	if g.workingDir != "" && sourceErr == nil {
		if sharedDenied(g.workingDir, append(actions, policy.GrantAction{Kind: "command", Resource: policyQuery})) {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			writeDecision(conn, permDecision{Decision: "deny", Reason: "Explicit project/global deny rule"})
			return
		}
		// Elevated commands reuse only eligible conversation grants. A saved
		// hard-floor record is inactive at every scope; current live consent
		// and disclosed policy lifts remain separate gate authorities.
		// An unlifted floor cannot reuse a saved grant. In armed Full,
		// continue to the owner card even if the saved-grant store is down.
		if repairReason == "" && !(g.fullOrdinaryAuto && g.allowOverride && unliftedFloor) {
			grantMatch, err := sharedGrantsAllow(g.project, g.conversation, actions)
			if err != nil {
				writeDecision(conn, permDecision{Decision: "deny", Reason: "Shared permission store unreadable"})
				return
			}
			inactiveGrantReason = grantMatch.inactiveReason
			if grantMatch.allowed && !unliftedFloor && !namedStop && len(postureFiles) == 0 {
				recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				writeDecision(conn, permDecision{Decision: "allow", Reason: "Matching shared permission"})
				return
			}
		}
	}
	if inactiveGrantReason != "" && !sharedGrantCanAsk(g.approvalPostureBound && g.approvalPosture.interactive, g.approvalPosture.unattended) {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := inactiveGrantReason
		if !g.approvalPostureBound {
			reason += " No live-owner approval posture was bound to this gate."
		} else if g.approvalPosture.unattended {
			reason += " This run is unattended; a fresh owner approval cannot be requested."
		}
		writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
		return
	}
	// FLEET-POLICY ASK TIER first: a command the user marked "ask me first"
	// ALWAYS prompts -- it preempts every tier's auto-approve. This is the
	// interactive half of the ask contract (unattended runs fold ask into
	// deny before spawn).
	// Session always-allows first (the user's newest explicit word): a
	// pattern allowed via the card's "Always allow -> this session" never
	// prompts again this session.
	// Committee audit C3 (2026-07-28): classification MUST precede the
	// session-allow check. It ran first, so approving one hard-floor call
	// via "Always allow -> this session" converted a ONE-TIME override
	// into a standing session grant -- contradicting the recorded
	// invariant "nothing standing is ever granted (the gate is per-call)".
	// A floor or elevated call now always re-prompts, whatever is in the
	// session list.
	_, isElevatedPre := MatchElevatedTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	_, isFloorPre := MatchFloorTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	isFloorPre = isFloorPre || unliftedFloor || namedStop
	g.mu.Lock()
	sessAllowed := sourceErr == nil && repairReason == "" && inactiveGrantReason == "" && !isFloorPre && !isElevatedPre &&
		len(postureFiles) == 0 &&
		sessionAllowMatch(g.sessionAllows, p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	g.mu.Unlock()
	if sessAllowed {
		recordApproval(evidence, "grant_reused", "allow", "policy", "session", "policy")
		writeDecision(conn, permDecision{Decision: "allow"})
		g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
			Project: g.project, Tool: p.ToolName,
			Preview: bashCommand(p.ToolName, p.ToolInput),
			Kind:    "session-allow", Decision: "allow"})
		return
	}
	askNote, isPolicyAsk := policyAskMatch(currentPolicy, p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	if inactiveGrantReason != "" {
		askNote, isPolicyAsk = inactiveGrantReason, true
	}
	if len(postureFiles) > 0 && !g.fullAccess() {
		askNote, isPolicyAsk = "this call changes "+strings.Join(postureFiles, ", ")+
			", which controls what agents may do", true
	}
	builtinAsk := false
	if namedStop && !isPolicyAsk {
		askNote, isPolicyAsk, builtinAsk = namedNote, true, true
	}
	if builtinAsk && !g.askMode() && namedNoteIsFloor(namedNote) {
		// Owner rule 2026-12-09: a built-in heuristic cards only in Ask mode.
		// A floor-tier hit still standing here is a hard-floor class the owner
		// has not lifted (Disclose hits already ran above), so it is refused
		// with a one-line reason instead of becoming a card. Approval-tier
		// entries (wipe, policy files, gate config) keep their card. A rule the user wrote
		// sets isPolicyAsk and never reaches this branch.
		entry, _, _ := strings.Cut(strings.TrimPrefix(namedNote, "protected entry "), " ")
		// An armed one-time floor override (the owner turned it on for this
		// chat) lets the call run with a disclosure instead of a deny. A
		// session "always allow" is NOT consent here: it is a token prefix
		// (allowing "git" would cover "git reset --hard"), and audit C3 keeps
		// the floor out of every standing grant.
		// The armed override needs a bound, interactive owner posture and never
		// reaches an unattended run: that refusal stands below, so the allow is
		// skipped here and the deny row is kept.
		unattendedRun := g.approvalPosture.unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != ""
		if g.allowOverride && !unattendedRun && g.approvalPostureBound && g.approvalPosture.interactive {
			g.discloseBuiltin(p.ToolName, policyQuery, []agentpolicy.Hit{{Entry: entry, Why: "floor overrides are armed for this chat and stand for the whole session, so this built-in floor check ran without asking"}})
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
			writeDecision(conn, permDecision{Decision: "allow", Reason: "Built-in " + entry + " check disclosed; floor overrides are armed for this session."})
			return
		}
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := "Blocked by the built-in " + entry + " check (a protected entry). It is not asked outside Ask mode; the owner can run this in Ask mode or change the entry in Commandem's policy."
		g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339), Project: g.project, Tool: p.ToolName,
			Preview: policyQuery, Kind: "gate", Decision: "deny", Reason: reason,
			V: 2, ID: id, Agent: firstNonEmpty(provider, "claude"), Mode: g.tier.String(), Cause: CauseBuiltinCheck, Entry: entry})
		g.emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Blocked without a card (not in Ask mode): the built-in " + entry + " check."})
		writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
		return
	}
	if namedStop && (g.approvalPosture.unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		// No owner can answer here: refuse, and name the entry.
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "deny", Reason: "Needs the owner's approval, and no owner can answer in this run: " + namedNote})
		return
	}
	if repairReason != "" {
		askNote, isPolicyAsk = repairReason, true
	}
	if sourceErr != nil {
		// This hook exists only after interactive approval is admitted. Ask
		// for an explicit one-off choice; never infer an Allow from the error.
		askNote, isPolicyAsk = sourceErr.Error(), true
	}

	// Explicit policy ALLOW wins over the tier's conservative outward-prompt: a
	// call the owner set to `allow` auto-approves even if a bypass tier would
	// otherwise prompt it as a liftable OUTWARD action (owner report: "I set
	// everything except publish to allow but still got prompted"). ask already
	// took precedence above; the HARD FLOOR is excluded -- a plain `allow`
	// never silently lifts it (that needs unsafe_allow + floor_mode). Only a
	// CONFIGURED allow matches (policyAllowMatch ignores the default-allow
	// fallthrough), so this never turns Guarded into blanket auto-approve.
	if !isPolicyAsk && !unliftedFloor && len(postureFiles) == 0 {
		cmd := bashCommand(p.ToolName, p.ToolInput)
		if _, isAllow := policyAllowMatch(currentPolicy, p.ToolName, cmd); isAllow {
			if _, isFlr := MatchFloorTool(p.ToolName, cmd); !isFlr {
				recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				writeDecision(conn, permDecision{Decision: "allow"})
				return
			}
		}
	}

	// Autonomy tier: in a bypass tier, AUTO-APPROVE a call that shouldn't prompt
	// (reversible/local work, or -- under GuardedWeb -- a web read) without ever
	// surfacing a card. Only a liftable OUTWARD call falls through to the human
	// prompt below. A recognized unlifted inner floor must not inherit the
	// outer command's automatic allowance. Full retains its explicit posture.
	if !isPolicyAsk && g.tier.isBypassTier() && (!unliftedFloor || g.tier == AutonomyFull) &&
		!g.tier.ShouldPrompt(p.ToolName, bashCommand(p.ToolName, p.ToolInput)) {
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "allow"})
		return
	}
	// acceptEdits semantics (autoApproveDefault): only policy-interesting
	// calls prompt; everything else auto-approves like claude's own
	// acceptEdits behavior did before the gate armed in this mode.
	//
	// The gate uses the EFFECTIVE policy verdict, not the STATIC elevated/floor
	// matchers, so a command the owner disclosed-LIFTED via unsafe_allow (shown
	// "LIFTED" by `policy ls`) auto-approves instead of re-prompting every turn.
	// The old static check ignored the lift, so an always-allowed git push kept
	// carding in full auto (owner: "why do i keep getting bash approval requests
	// in the most permissive mode?"). A still-DENIED floor/elevated command (not
	// lifted) keeps its "deny" verdict here and falls through to the card, so the
	// guardrail holds for anything the owner has NOT explicitly permitted. An
	// outward auto-approval is audited (never silent), matching DisclosureLines.
	if g.autoApproveDefault && !isPolicyAsk && !unliftedFloor && !namedStop {
		cmd := bashCommand(p.ToolName, p.ToolInput)
		if verdict, _ := currentPolicy.Test(cmd); verdict != "deny" {
			_, isElev := MatchElevatedTool(p.ToolName, cmd)
			_, isFlr := MatchFloorTool(p.ToolName, cmd)
			kind := "gate"
			if isFlr {
				kind = "override" // a disclosed hard-floor lift
			} else if isElev {
				kind = "elevated"
			}
			if isElev || isFlr {
				g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
					Project: g.project, Tool: p.ToolName, Preview: cmd,
					Kind: kind, Decision: "allow"})
			}
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
			writeDecision(conn, permDecision{Decision: "allow"})
			return
		}
	}

	// Session-wide approve-all (m-84150be4): the owner opted in for this
	// session, so a call that would raise a card auto-approves. The protected
	// set keeps its card or refusal: the hard floor (also an unlifted one),
	// posture and permission files, going public, hook changes, destructive
	// commands, and any integrity problem with the approval source. Audited.
	if g.approveAll && !unliftedFloor && !namedStop && len(postureFiles) == 0 && sourceErr == nil &&
		repairReason == "" && inactiveGrantReason == "" {
		cmd := bashCommand(p.ToolName, p.ToolInput)
		_, isFlr := MatchFloorTool(p.ToolName, cmd)
		why := approveAllProtected(p.ToolName, cmd, toolFilePath(p.ToolName, p.ToolInput))
		if !isFlr && why == "" {
			g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
				Project: g.project, Tool: p.ToolName, Preview: cmd,
				Kind: "approve_all", Decision: "allow", Reason: "session approve-all"})
			recordApproval(evidence, "resolved", "allow", "policy", "session", "policy")
			writeDecision(conn, permDecision{Decision: "allow", Reason: "session approve-all"})
			return
		}
	}

	ownerGone := stdioOwnerGone(ctx)
	if ownerOutputClosed(ownerGone) {
		recordApproval(evidence, "resolved", "deny", "ownerless", "", "provider")
		writeDecision(conn, permDecision{Decision: "deny", Reason: ownerGoneApprovalReason})
		return
	}

	preview := previewToolInput(p.ToolName, p.ToolInput)
	diff := diffForTool(p.ToolName, p.ToolInput)
	// A gated call for a normally-DENIED (liftable) tool: it only reaches here
	// when the session opted into elevated approval (else --disallowedTools
	// blocks it pre-hook). Label it so the card can show a heightened prompt,
	// and so an approval is logged as a deliberate escalation.
	elevNote, isElevated := MatchElevatedTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	// A HARD-FLOOR call reaches the gate only when the session armed one-time
	// overrides (policyChatWall dropped the floor from argv). Without the arm,
	// deny outright -- belt over the argv wall.
	floorNote, isFloor := MatchFloorTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	if !isFloor && unliftedFloor {
		floorNote, isFloor = sharedUnliftedFloorMatch(currentPolicy, p.ToolName, bashCommand(p.ToolName, p.ToolInput))
	}
	// Session consent keeps the exact raw operation even when an existing
	// candidate reveals the floor. Admission now classifies candidates before
	// automatic reuse too; the native argv wall and override protocol stay intact.
	if isFloor || (p.ToolName == "Bash" && sharedCommandRestriction(bashCommand(p.ToolName, p.ToolInput)) == "floor") {
		// The human already always-allowed THIS floor command this session
		// (card -> "Always allow -> This session"). Honor it -- their explicit,
		// disclosed word outranks the re-prompt. Audited as an override so the
		// lift is never silent.
		if g.approvalPosture.unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			writeDecision(conn, permDecision{Decision: "deny", Reason: "A hard-floor command requires interactive owner approval; this run is unattended."})
			return
		}
		g.mu.Lock()
		floorSessAllowed := sourceErr == nil && repairReason == "" && sessionFloorAllowMatch(g.sessionFloorAllows, p.ToolName,
			bashCommand(p.ToolName, p.ToolInput))
		g.mu.Unlock()
		if floorSessAllowed {
			recordApproval(evidence, "grant_reused", "allow", "policy", "session", "policy")
			writeDecision(conn, permDecision{Decision: "allow"})
			g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
				Project: g.project, Tool: p.ToolName,
				Preview: bashCommand(p.ToolName, p.ToolInput),
				Kind:    "override", Decision: "allow", Reason: "Live session floor consent; saved permission was not used"})
			return
		}
	}
	if isFloor {
		// The gate prompts a hard-floor call when EITHER the per-session override
		// is armed OR the OWNER disclosed the lift in global policy (floor_mode=
		// "disclosed" + a global unsafe_allow of this entry). A disclosed lift is
		// dropped from the argv wall (eff.Lifts, not eff.Deny), so it reaches the
		// gate WITHOUT the toggle -- and refusing it here was the "overrides not
		// armed" bug (phase 338): the owner's disclosed posture already authorizes
		// the lift, and a human is at the gate to approve each call. A NON-disclosed
		// hard-floor tool still denies outright -- the floor holds.
		if !g.allowOverride && (sourceErr != nil || unliftedFloor || !floorDisclosedLift(currentPolicy, p.ToolName,
			bashCommand(p.ToolName, p.ToolInput))) {
			// NAME WHICH PRECONDITION FAILED, and AUDIT the refusal.
			//
			// Both halves are diagnostics, learned the hard way on 2026-09-06.
			// (1) The message was always "overrides not armed" even when the
			// owner HAD armed floor_mode="disclosed" and only the entry match
			// failed -- so the text actively misdirected the debugging.
			// (2) The deny wrote NO audit line at all, so a call that was
			// refused and later starts working leaves no trace of why; "stale
			// binary predating the disclosed-lift fix" and "policy never matched
			// this entry" are indistinguishable after the fact. That ambiguity
			// cost a full session. An allow is audited (above); a deny is the
			// half you actually need when something is mysteriously blocked.
			reason := firstNonEmpty(deferredFloorLiftNotice(currentPolicy, p.ToolName,
				bashCommand(p.ToolName, p.ToolInput)), floorDenyReason(currentPolicy))
			if inactiveGrantReason != "" {
				reason = inactiveGrantReason + "; " + reason
			}
			if sourceErr != nil {
				reason = sourceErr.Error() + "; " + reason
			}
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339),
				Project: g.project, Tool: p.ToolName,
				Preview: bashCommand(p.ToolName, p.ToolInput),
				Kind:    "override", Decision: "deny", Reason: reason})
			writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
			return
		}
	}
	auditKind := "gate"
	if isPolicyAsk {
		auditKind = "ask"
	} else if isFloor {
		auditKind = "override"
	} else if isElevated {
		auditKind = "elevated"
	}
	allowPattern := suggestAllowPattern(p.ToolName, bashCommand(p.ToolName, p.ToolInput))

	// Publish to the cross-project approvals registry so the inbox (and
	// `commandem approvals`) can see and answer this prompt, not only the
	// chat pane that spawned it. Pattern + Kind ride along so every
	// remote surface (home, inbox, stream consumers) discloses the SAME
	// always-allow pattern this gate would write, instead of deriving
	// its own. Best-effort: a registry write failure must not block the
	// in-pane approval path.
	rawPattern := allowPattern
	if g.workingDir != "" {
		allowPattern = sharedPattern(actions)
		// The rooted card displays exact server actions, not the legacy
		// suggested command prefix. Route a command lift from those same
		// bytes; file actions must never be interpreted as shell commands.
		rawPattern = ""
		if len(actions) == 1 && actions[0].Kind == "command" {
			rawPattern = actions[0].Resource
		}
	}
	if len(postureFiles) > 0 && !g.fullAccess() {
		allowPattern, rawPattern = "", "" // a posture change is one call at a time
	}
	nonce := randomNonce()
	offer, err := g.registerPendingOffer(ctx, id, nonce, allowPattern, rawPattern, actions)
	if err != nil {
		writeDecision(conn, permDecision{Decision: "deny", Reason: err.Error()})
		return
	}
	defer g.cleanupPendingOffer(offer)
	card := ChatEvent{
		Event:         "confirm",
		Ts:            time.Now().UTC().Format(time.RFC3339),
		ConfirmID:     id,
		Tool:          p.ToolName,
		ToolInput:     preview,
		Diff:          diff,
		Elevated:      isElevated,
		ElevatedNote:  elevNote,
		Floor:         isFloor,
		FloorNote:     floorNote,
		PolicyAsk:     isPolicyAsk,
		PolicyAskNote: askNote,
		Pattern:       allowPattern,
	}
	card.approvalBuiltin = builtinAsk && askNote == namedNote
	card, cause := claudeApprovalProvenance(g, card, sourceErr != nil, inactiveGrantReason != "", repairReason != "")
	if len(postureFiles) > 0 && !card.Floor && !g.fullAccess() {
		card = approvalCard(card, approvalSourceGate, "This call changes "+strings.Join(postureFiles, ", ")+
			", which controls what agents may do; it needs your approval, one call at a time.")
		card.Pattern = "" // never an always-allow offer for a posture change
		cause = CauseGateControl
	}
	card = journalPresentedApproval(card, journalRow{
		Project: project, Agent: firstNonEmpty(provider, "claude"), Mode: g.tier.String(),
		Kind: auditKind, Cause: cause, Preview: hookApprovalAuditPreview(p), Incognito: g.incognito,
	})
	entry := approvals.Entry{
		ID: id, Project: g.project, Tool: p.ToolName,
		Preview: preview, Diff: diff, Socket: g.sock, Nonce: nonce,
		Pattern: allowPattern, Kind: auditKind, PreferenceKey: approvalPreferenceKey(),
		ApprovalSource: card.ApprovalSource, ApprovalReason: card.ApprovalReason,
	}
	if g.incognito {
		// The live card still shows the argument (it is held in memory by the
		// pane); only the DURABLE registry entry loses it.
		entry.ArgsHash = HashToolArgs(preview)
		entry.Preview, entry.Diff, entry.Pattern = "", "", ""
		entry.Incognito = true
	}
	if err := approvals.Write(entry); err != nil {
		log.Warnf("chatperm: approval registry write failed; inline card remains available: %v", err)
	}

	// Every row that ends this asked call says why it was asked: the approval
	// id, the layer that asked, its reason, the classifier cause and the
	// pattern the card offered (2026-12-08: a timed-out ask recorded only
	// "timed out"). Instrument only; the decision is unchanged.
	askAudit := func(e auditEntry) {
		e.ID = firstNonEmpty(e.ID, id)
		e.Cause = firstNonEmpty(e.Cause, cause)
		e.ApprovalSource = firstNonEmpty(e.ApprovalSource, card.ApprovalSource)
		e.ApprovalReason = firstNonEmpty(e.ApprovalReason, card.ApprovalReason)
		e.Pattern = firstNonEmpty(e.Pattern, card.Pattern)
		if e.Prompted == nil {
			prompted := true // a card was presented for this call
			e.Prompted = &prompted
		}
		g.audit(e)
	}
	g.emit(card)
	recordApprovalWhy(evidence, "presented", "", "provider", "", "chat", cause)
	resolved := func(d permDecision) {
		recordApproval(evidence, "resolved", d.Decision, d.source, d.scope, "shared_registry")
		// Retire the card EVERYWHERE a decision can come from. The in-chat
		// card clears itself on click, but this same channel also receives
		// answers from the inbox / notification center / iPhone via
		// `approve-tool` -> deliverDecision, and without this event the chat
		// pane kept showing a card that was already decided (owner report
		// 2026-09-13: "when i clicked on a permissions alert from the
		// notification center it didn't automatically handle the same alert
		// in the chat"). The codex bridge already emitted it; the claude gate
		// did not. Idempotent Swift-side (id match -> clear, else no-op).
		g.emit(ChatEvent{Event: "confirm_resolved",
			Ts: time.Now().UTC().Format(time.RFC3339), ConfirmID: id})
		askAudit(auditEntry{Project: g.project, Tool: p.ToolName,
			Preview: firstNonEmpty(hookApprovalAuditPreview(p), preview), Kind: auditKind, Decision: d.Decision, Reason: d.Reason,
			ID: id, ApprovalSource: card.ApprovalSource, ApprovalReason: card.ApprovalReason,
			Resolution: ResolutionOwnerDecision, Decider: "owner"})
		// Log an approved escalation: a normally-blocked tool ran because the
		// human said so (the doctrine: escalations are explicit AND logged).
		if isFloor && d.Decision == "allow" {
			g.emit(ChatEvent{Event: "message", Role: "system",
				Ts:   time.Now().UTC().Format(time.RFC3339),
				Text: fmt.Sprintf("HARD-FLOOR override approved: %s ran ONCE because you said so (never allowed for unattended agents; logged)", floorNote)})
		}
		if isElevated && d.Decision == "allow" {
			g.emit(ChatEvent{Event: "message", Role: "system",
				Ts:   time.Now().UTC().Format(time.RFC3339),
				Text: fmt.Sprintf("elevated tool approved: %s (normally blocked for unattended agents)", elevNote)})
		}
		writeDecision(conn, d)
	}
	// Start the existing wait only after publication returns. A valid claim
	// during emit owns completion; it must not acquire an earlier expiry clock.
	g.mu.Lock()
	deadline := time.Now().Add(timeout)
	offer.deadline = deadline
	timer := time.NewTimer(time.Until(deadline))
	g.mu.Unlock()
	defer timer.Stop()
	select {
	case <-offer.done:
		resolved(offer.result)
	case <-ownerGone:
		if g.retireUnlessClaimed(offer) {
			<-offer.done
			resolved(offer.result)
			return
		}
		resolved(permDecision{Decision: "deny", Reason: ownerGoneApprovalReason, source: "ownerless"})
	case <-ctx.Done():
		if g.retireUnlessClaimed(offer) {
			<-offer.done
			resolved(offer.result)
			return
		}
		if ownerOutputClosed(ownerGone) {
			resolved(permDecision{Decision: "deny", Reason: ownerGoneApprovalReason, source: "ownerless"})
			return
		}
		if err := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(offer.root)).ApprovalSourceError(); err != nil {
			resolved(permDecision{Decision: "deny", Reason: err.Error(), source: "policy"})
			return
		}
		managed, attached := chattransport.LeaseStatus(ctx)
		// A managed session with no current app lease cannot use the late legacy
		// bypass. Ordinary stdio remains unmanaged and retains its policy.
		// Same fail-toward-intent as the timeout: a full-auto tier must not
		// deny a SAFE call because the chat ended before a (never-needed) human
		// answer. Floor/elevated/ask still fail closed.
		if (!managed || attached) && g.tier.isBypassTier() && !isFloor && !isElevated && !isPolicyAsk {
			recordApproval(evidence, "resolved", "allow", "session_end", "", "provider")
			askAudit(auditEntry{Project: g.project, Tool: p.ToolName,
				Preview: preview, Kind: auditKind, Decision: "allow",
				Reason: "auto (bypass tier; chat ended, safe call)", Resolution: ResolutionChatEnded, Decider: "policy"})
			writeDecision(conn, permDecision{Decision: "allow"})
			return
		}
		recordApproval(evidence, "resolved", "deny", "session_end", "", "provider")
		askAudit(auditEntry{Project: g.project, Tool: p.ToolName,
			Preview: preview, Kind: auditKind, Decision: "deny", Reason: "chat ended", Resolution: ResolutionChatEnded})
		writeDecision(conn, permDecision{Decision: "deny",
			Reason: "commandem: chat ended before you decided"})
	case <-timer.C:
		if g.retireUnlessClaimed(offer) {
			<-offer.done
			resolved(offer.result)
			return
		}
		if ownerOutputClosed(ownerGone) {
			resolved(permDecision{Decision: "deny", Reason: ownerGoneApprovalReason, source: "ownerless"})
			return
		}
		if err := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(offer.root)).ApprovalSourceError(); err != nil {
			resolved(permDecision{Decision: "deny", Reason: err.Error(), source: "policy"})
			return
		}
		managed, attached := chattransport.LeaseStatus(ctx)
		// Observe the current winning lease at expiry, not the one present when
		// the prompt started. This is a disposition guard, never approval authority.
		// In a full-auto (bypass) tier a SAFE call (not floor/elevated/ask)
		// must not be DENIED just because no live pane answered: a
		// backgrounded/torn-down chat would otherwise fail safe work closed
		// ("override issues" on Edit/grep/Write across projects, 2026-08-22).
		// Fail toward the tier's intent -- allow. Floor/elevated/ask still fail
		// closed; those need a real human decision by design.
		if (!managed || attached) && g.tier.isBypassTier() && !isFloor && !isElevated && !isPolicyAsk {
			recordApproval(evidence, "expired", "allow", "timeout", "", "provider")
			askAudit(auditEntry{Project: g.project, Tool: p.ToolName,
				Preview: preview, Kind: auditKind, Decision: "allow",
				Reason: "auto (bypass tier; timed out, safe call)", Resolution: ResolutionTimeout, Decider: "policy"})
			writeDecision(conn, permDecision{Decision: "allow"})
			return
		}
		recordApproval(evidence, "expired", "timeout", "timeout", "", "provider")
		// The request is terminal even without a human answer. Retire its
		// matching card before reporting the existing timeout denial.
		g.emit(ChatEvent{Event: "confirm_resolved",
			Ts: time.Now().UTC().Format(time.RFC3339), ConfirmID: id})
		explanation := "timed out"
		if managed && !attached {
			explanation += " with no attached app"
		}
		waited := timeout.String()
		if timeout == permTimeout {
			waited = "5 minutes"
		}
		line := ChatEvent{
			Event: "message", Role: "system",
			Ts:        time.Now().UTC().Format(time.RFC3339),
			ConfirmID: id,
			Text:      fmt.Sprintf("Waited %s for your answer. The request did not run. Ask again to start a new request.", waited),
		}
		if p.ToolName == "Bash" && !g.incognito {
			line.ToolInput = expiredApprovalPreview(preview)
		}
		g.emit(line)
		askAudit(auditEntry{Project: g.project, Tool: p.ToolName,
			Preview: preview, Kind: auditKind, Decision: "deny", Reason: explanation, Resolution: ResolutionTimeout})
		writeDecision(conn, permDecision{Decision: "deny",
			Reason: "commandem: approval " + explanation})
	}
}

// approvalPreferenceKey is set by the app on launch. It is a navigation
// hint only and never participates in offer ownership or decisions.
func approvalPreferenceKey() string {
	key := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY"))
	if len(key) > 512 || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return ""
	}
	return key
}

// expiredApprovalPreview keeps only a short first line and redacts known
// secrets before truncating. It is display metadata, never a retry payload.
func expiredApprovalPreview(command string) string {
	line, _, _ := strings.Cut(command, "\n")
	line = strings.Join(strings.Fields(secrets.Apply(line)), " ")
	const limit = 80
	runes := []rune(line)
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return line
}

func (g *permGate) setSession(session string) {
	if g == nil || session == "" {
		return
	}
	g.mu.Lock()
	g.session = session
	g.mu.Unlock()
}

// resolve routes a window decision (arrived on the proxy stdin) to the
// waiting hook handler. Unknown/duplicate ids are ignored (idempotent).
// suggestAllowPattern derives the friendly always-allow pattern for a call:
// non-Bash tools allow by tool name; simple git/gh commands allow at the
// subcommand ("git push" -- the ergonomic core case); every OTHER Bash
// command derives the FULL normalized command, NEVER its first token.
// Token-one derivation was the home-review C1 disclosure hole: one click
// on `rm -rf build/ && npm run docs` standing-allowlisted bare `rm`
// (prefix semantics: every future rm, any flags, any path). The pattern
// written must cover no more than the command approved, and a compound
// command (&&, |, ;, $(), redirects) can never be reduced to a token
// subset at all -- allowing its head would allow the head with ANY tail.
// Pure, tested.
func suggestAllowPattern(tool, command string) string {
	if tool != "Bash" {
		return tool
	}
	f := strings.Fields(command)
	if len(f) == 0 {
		return tool
	}
	compound := strings.ContainsAny(command, "|&;<>`\n") || strings.Contains(command, "$(")
	if !compound && (f[0] == "git" || f[0] == "gh") &&
		len(f) > 1 && !strings.HasPrefix(f[1], "-") {
		return f[0] + " " + f[1]
	}
	if !compound && len(f) == 1 {
		return f[0]
	}
	return strings.Join(f, " ")
}

// sessionAllowMatch reports whether a call matches a stored session allow
// (claude's own prefix semantics: Bash by command prefix, others by name).
// The command is whitespace-normalized before comparison because stored
// patterns are (suggestAllowPattern joins Fields), so an incidental double
// space can't defeat a legitimate allow.
func sessionAllowMatch(allows []string, tool, command string) bool {
	cmd := strings.Join(strings.Fields(command), " ")
	for _, pat := range allows {
		if tool == "Bash" {
			// TOKEN-boundary prefix (audit C3): raw HasPrefix meant an
			// allow of "npm" also matched "npm publish" -- a publisher on
			// the hard floor. The command must equal the pattern or
			// continue with a space.
			if cmd == pat || strings.HasPrefix(cmd, pat+" ") {
				return true
			}
		} else if tool == pat {
			return true
		}
	}
	return false
}

// sessionFloorAllowMatch keeps raw consent coverage as a prerequisite. An
// exact whole consent covers its own wrapped or compound request. Otherwise,
// every recognized request candidate must be covered by a stored literal
// allowance. Never expand stored patterns: the deny candidate overapproximation
// can mistake quoted filename data for a command, which must not gain authority.
func sessionFloorAllowMatch(allows []string, tool, command string) bool {
	if !sessionAllowMatch(allows, tool, command) {
		return false
	}
	if tool != "Bash" {
		return true
	}
	cmd := strings.Join(strings.Fields(command), " ")
	for _, pattern := range allows {
		if cmd == pattern {
			return true
		}
	}
	requested := codexDenyCandidates(command)
	if len(requested) == 0 {
		return false
	}
	for _, candidate := range requested {
		if !sessionAllowMatch(allows, tool, candidate) {
			return false
		}
	}
	return true
}

// standingAllowTier picks the policy tier for a card's standing "always allow":
// a LIFTABLE floor command (git push / gh / curl / wget) is a disclosed floor
// LIFT (unsafe_allow -- named at every run start via DisclosureLines), so the
// no-silent-escalation invariant holds; anything else is a plain allow. The
// HARD floor never reaches here (the card suppresses its Always menu), and
// unsafe_allow of a hard entry is refused by policy regardless.
func standingAllowTier(pattern string) string {
	if _, ok := MatchElevatedTool("Bash", pattern); ok {
		return "unsafe_allow"
	}
	return "allow"
}

// alwaysAllow records an always-allow decision from the confirm card.
// session scope lives in gate memory; project/global write through
// `commandem policy add allow` (the same disclosed, locked path every
// policy edit uses) AND join the session list so it applies immediately
// (policy is read once per session).
func (g *permGate) alwaysAllow(pattern, scope, project string, emit func(ChatEvent)) {
	// A HARD-FLOOR pattern (ssh/scp/rsync/cloud CLIs/history rewrite) takes a
	// distinct path: it can't ride the ordinary session-allow list (the C3
	// invariant blocks that), and a persistent lift needs disclosed floor mode.
	// This is the human at the gate lifting their OWN floor, disclosed -- the
	// no-dead-ends doctrine, not a silent escalation.
	_, isHardFloor := MatchFloorTool("Bash", pattern)
	g.mu.Lock()
	if isHardFloor {
		g.sessionFloorAllows = append(g.sessionFloorAllows, pattern)
	} else {
		g.sessionAllows = append(g.sessionAllows, pattern)
	}
	g.mu.Unlock()
	note := fmt.Sprintf("always allowing %q for this session", pattern)
	if isHardFloor {
		note = fmt.Sprintf("always allowing %q for this session (lifts a HARD guardrail; disclosed, session-only)", pattern)
	}
	if isHardFloor && (scope == "project" || scope == "global") {
		// Persist the lift in the owner's policy. It is disclosed at every run
		// start and visible in `policy ls` -- the no-silent-escalation
		// invariant holds. This widens the posture to unattended runs; the
		// note says so.
		exe, err := os.Executable()
		if err == nil {
			add := []string{"policy", "add", "unsafe_allow", pattern}
			// A repository's commandem.toml cannot lift the floor (an agent in
			// that repo can write it), so even a project-scope request is
			// saved in the owner's own policy.
			where := "all projects (your own policy; a repository file cannot lift the floor)"
			for _, args := range [][]string{add} {
				cmd := exec.Command(exe, args...)
				cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
				go func(c *exec.Cmd) { _ = c.Run() }(cmd)
			}
			note = fmt.Sprintf("always allowing %q (%s; lifts a HARD guardrail -- enabled disclosed floor mode globally, disclosed at every run start; `commandem policy` to revisit)", pattern, where)
		}
		emit(ChatEvent{Event: "message", Role: "system",
			Ts: time.Now().UTC().Format(time.RFC3339), Text: note})
		return
	}
	if scope == "project" || scope == "global" {
		// A LIFTABLE floor command (git push / gh / curl / wget) is a floor
		// lift, so it goes to `unsafe_allow` -- which is DISCLOSED at every run
		// start (DisclosureLines) and shown by `policy ls`, the no-silent-
		// escalation invariant. An ordinary command uses plain `allow`. The HARD
		// floor never reaches here (the card suppresses its Always menu), and
		// unsafe_allow of a hard entry is refused by policy regardless.
		tier := standingAllowTier(pattern)
		lift := ""
		if tier == "unsafe_allow" {
			lift = "; lifts a guardrail, disclosed at every run start"
		}
		args := []string{"policy", "add", tier, pattern}
		where := "all projects"
		if scope == "project" {
			args = append(args, project)
			where = project
		}
		note = fmt.Sprintf("always allowing %q (%s%s; `commandem policy` to revisit)", pattern, where, lift)
		if exe, err := os.Executable(); err == nil {
			cmd := exec.Command(exe, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
			go func() { _ = cmd.Run() }()
		}
	}
	emit(ChatEvent{Event: "message", Role: "system",
		Ts: time.Now().UTC().Format(time.RFC3339), Text: note})
}

func pendingRefusal(reason string) permDecision {
	return permDecision{Decision: "deny", Reason: "commandem: " + reason}
}

func (g *permGate) registerPendingOffer(ctx context.Context, id, nonce, pattern, rawPattern string, actions []policy.GrantAction) (*pendingOffer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || ctx == nil || ctx.Err() != nil {
		return nil, errors.New("commandem: approval request ended before publication")
	}
	if len(id) == 0 || len(id) > maxPermGateOfferIDBytes || nonce == "" {
		return nil, errors.New("commandem: approval identifier or nonce unavailable")
	}
	if g.seenOfferIDs == nil {
		g.seenOfferIDs = map[string]struct{}{}
	}
	if _, seen := g.seenOfferIDs[id]; seen {
		return nil, errors.New("commandem: approval identifier was already used in this chat")
	}
	if len(g.seenOfferIDs) >= maxPermGateOffers {
		return nil, errors.New("commandem: approval identifier capacity reached; start a new chat")
	}
	if g.offers == nil {
		g.offers = map[string]*pendingOffer{}
	}
	if g.pending == nil {
		g.pending = map[string]chan permDecision{}
	}
	if g.nonces == nil {
		g.nonces = map[string]string{}
	}
	if g.sharedPending == nil {
		g.sharedPending = map[string][]policy.GrantAction{}
	}
	o := &pendingOffer{gate: g, id: id, ctx: ctx, ch: make(chan permDecision, 1),
		done: make(chan struct{}), phase: pendingOffered, nonce: nonce, pattern: pattern,
		rawPattern: rawPattern, root: g.workingDir, project: g.project, conversation: g.conversation,
		actions: append([]policy.GrantAction(nil), actions...)}
	g.seenOfferIDs[id] = struct{}{}
	g.offers[id], g.pending[id], g.nonces[id] = o, o.ch, o.nonce
	g.sharedPending[id] = append([]policy.GrantAction(nil), o.actions...)
	return o, nil
}

// These maps remain readable by existing receivers but cannot authenticate a
// response. Their authority is removed together at claim/retirement.
func (g *permGate) dropPendingViewsLocked(o *pendingOffer) {
	if g.pending[o.id] == o.ch {
		delete(g.pending, o.id)
		delete(g.sharedPending, o.id)
		delete(g.nonces, o.id)
	}
}

func (g *permGate) claimPendingOffer(id string, a pendingAnswer) (*pendingOffer, permDecision) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, pendingRefusal("approval gate is closed")
	}
	o := g.offers[id]
	if o == nil {
		if _, seen := g.seenOfferIDs[id]; seen {
			return nil, pendingRefusal("approval already resolved")
		}
		return nil, pendingRefusal("unknown approval request")
	}
	if o.gate != g || o.phase != pendingOffered {
		return nil, pendingRefusal("approval already claimed or resolved")
	}
	if o.ctx == nil || o.ctx.Err() != nil {
		o.phase = pendingRetired
		g.dropPendingViewsLocked(o)
		return nil, pendingRefusal("approval request has ended")
	}
	if !o.deadline.IsZero() && !time.Now().Before(o.deadline) {
		o.phase = pendingRetired
		g.dropPendingViewsLocked(o)
		return nil, pendingRefusal("approval request expired")
	}
	if o.root != g.workingDir || o.project != g.project || o.conversation != g.conversation {
		return nil, pendingRefusal("approval request belongs to another chat")
	}
	if a.decision != "allow" && a.decision != "deny" {
		return nil, pendingRefusal("invalid approval decision")
	}
	if a.decision == "allow" {
		if a.socket && (o.nonce == "" || a.nonce == "" || a.nonce != o.nonce) {
			return nil, pendingRefusal("unauthenticated approval refused (missing/invalid nonce)")
		}
		if (a.scope == "") != (a.pattern == "") {
			return nil, pendingRefusal("approval scope and pattern must be selected together")
		}
		if a.scope != "" {
			if a.scope != "session" && a.scope != "project" && a.scope != "global" {
				return nil, pendingRefusal("unsupported approval scope")
			}
			if o.pattern == "" || a.pattern != o.pattern {
				return nil, pendingRefusal("approval pattern does not match the offered request")
			}
		}
	}
	// Linearization point: this fully validated offer is consumed before any
	// permission write. Close/cancel after this point cannot start a rival result.
	o.phase = pendingClaimed
	g.dropPendingViewsLocked(o)
	return o, permDecision{}
}

func (g *permGate) finishPendingOffer(o *pendingOffer, result permDecision) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if o.phase != pendingClaimed || o.finished {
		return
	}
	o.result, o.phase, o.finished = result, pendingCompleted, true
	g.dropPendingViewsLocked(o)
	select {
	case o.ch <- result:
	default:
	}
	close(o.done)
}

func (g *permGate) decidePending(id string, a pendingAnswer) permDecision {
	o, refusal := g.claimPendingOffer(id, a)
	if o == nil {
		return refusal
	}
	result := permDecision{Decision: a.decision, Reason: a.reason, source: a.source, scope: a.scope}
	notice := ChatEvent{}
	if a.decision == "allow" && a.scope != "" {
		var err error
		notice, err = g.rememberPending(o, a.scope)
		if err != nil {
			result = pendingRefusal(err.Error())
		}
	}
	// Completion precedes notice emission: emit may reenter close, which joins
	// claimed writers outside the gate mutex. No writer outlives this signal.
	g.finishPendingOffer(o, result)
	if notice.Event != "" {
		notice.Ts = nowRFC()
		g.emit(notice)
	}
	if result.Decision == "deny" && a.decision == "allow" {
		return result
	}
	return permDecision{Decision: "ok"}
}

// A true result means an accepted claim owns completion; the handler must await
// its result instead of applying a second timeout/close disposition.
func (g *permGate) retireUnlessClaimed(o *pendingOffer) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if o.phase == pendingClaimed || o.phase == pendingCompleted || (o.phase == pendingRetired && o.finished) {
		return true
	}
	if o.phase == pendingOffered {
		o.phase = pendingRetired
		g.dropPendingViewsLocked(o)
	}
	return false
}

func (g *permGate) cleanupPendingOffer(o *pendingOffer) {
	g.mu.Lock()
	if g.offers[o.id] == o {
		g.dropPendingViewsLocked(o)
		delete(g.offers, o.id)
	}
	g.mu.Unlock()
	approvals.Remove(o.id)
}

// resolve is the trusted legacy one-call receiver. Bare compatibility-map
// entries grant nothing; scoped stdin decisions use decidePending with Pattern.
func (g *permGate) resolve(id, decision, reason, source, scope string) {
	if decision != "allow" {
		decision = "deny"
	}
	g.decidePending(id, pendingAnswer{decision: decision, reason: reason, source: source, scope: scope})
}

// close retires unclaimed offers and joins every accepted permission writer.
// AddGrant's existing file lock can block; there is no detached timed-out write.
func (g *permGate) close() {
	g.reassertPosture()
	g.mu.Lock()
	first := !g.closed
	g.closed = true
	var wait []chan struct{}
	var remove []string
	for _, o := range g.offers {
		if o.phase == pendingClaimed {
			wait = append(wait, o.done)
			continue
		}
		if o.phase == pendingOffered {
			o.phase, o.finished, o.result = pendingRetired, true, pendingRefusal("chat ended")
			g.dropPendingViewsLocked(o)
			select {
			case o.ch <- o.result:
			default:
			}
			close(o.done)
			remove = append(remove, o.id)
		}
	}
	g.mu.Unlock()
	if first {
		g.postureClose()
		for _, id := range remove {
			approvals.Remove(id)
		}
		state := "removed"
		if !g.incognito {
			if _, err := os.Lstat(g.sock); os.IsNotExist(err) {
				state = "already_missing"
			}
		}
		g.ln.Close()
		if err := os.RemoveAll(g.dir); err != nil {
			state = "cleanup_failed"
		}
		traceApprovalSocket(g.sock, g.incognito, "unlink", state)
	}
	for _, done := range wait {
		<-done
	}
}

func writeDecision(conn net.Conn, d permDecision) {
	b, _ := json.Marshal(d)
	conn.Write(append(b, '\n'))
}

// shellQuote single-quote-wraps s for a POSIX sh command string
// (claude runs hook `command` via the shell). Safe for arbitrary
// paths, including spaces.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// bashCommand extracts the raw command string from a Bash tool input, or ""
// for any non-Bash tool. Used to match a gated call against the liftable
// denylist (MatchElevatedTool) for the elevated-approval label.
func bashCommand(tool string, raw json.RawMessage) string {
	if tool != "Bash" {
		return ""
	}
	var m struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(raw, &m)
	return m.Command
}

// previewToolInput renders a short, human one-liner for the approval
// card: the command for Bash, the path for edits, else compact JSON.
// Bounded so a huge input can't bloat the event.
func previewToolInput(tool string, raw json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(raw, &m) // best-effort parse; nil map yields empty preview
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	var s string
	switch tool {
	case "Bash":
		s = pick("command")
	case "Read", "Edit", "Write", "NotebookEdit", "MultiEdit":
		// Read was previously unlisted, so its preview showed the raw JSON
		// blob; picking the path gives a clean, click-to-open preview.
		s = pick("file_path", "notebook_path", "path")
	}
	if s == "" {
		s = string(raw)
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	const max = 200
	rs := []rune(s)
	if len(rs) > max {
		s = string(rs[:max]) + "..."
	}
	return s
}

// toolFilePath returns the absolute file path a file tool touched
// (Read/Edit/Write/NotebookEdit/MultiEdit), extracted structurally from the
// tool input. Empty for a non-file tool (Bash/Grep/Glob/...) or when no path
// key is present. This is the structured companion to previewToolInput: the
// window uses it for click-to-open and the "files touched this session" list,
// rather than re-parsing the lossy, truncated preview string.
func toolFilePath(tool string, raw json.RawMessage) string {
	switch tool {
	case "Read", "Edit", "Write", "NotebookEdit", "MultiEdit":
	default:
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if v, ok := m[k].(string); ok {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	return ""
}

// diffForTool renders a bounded "-/+" preview of a proposed edit so an
// approval card shows what changes, not just the file path. Edit shows
// old->new; MultiEdit concatenates each edit; Write shows the new
// content as additions (a new file, or a full overwrite). Empty for
// Bash and anything without an edit shape. Not a true LCS diff — old
// lines as `- `, new lines as `+ ` — but enough to review at a glance.
func diffForTool(tool string, raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	switch tool {
	case "Edit":
		return renderEditDiff(str("old_string"), str("new_string"))
	case "Write":
		return boundDiff(addedLines(str("content")))
	case "MultiEdit":
		edits, ok := m["edits"].([]any)
		if !ok {
			return ""
		}
		var lines []string
		for _, e := range edits {
			em, ok := e.(map[string]any)
			if !ok {
				continue
			}
			o, _ := em["old_string"].(string)
			n, _ := em["new_string"].(string)
			lines = append(lines, removedLines(o)...)
			lines = append(lines, addedLines(n)...)
		}
		return boundDiff(lines)
	}
	return ""
}

func renderEditDiff(oldS, newS string) string {
	lines := append(removedLines(oldS), addedLines(newS)...)
	return boundDiff(lines)
}

func removedLines(s string) []string { return prefixLines(s, "- ") }
func addedLines(s string) []string   { return prefixLines(s, "+ ") }

func prefixLines(s, prefix string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, l := range strings.Split(s, "\n") {
		out = append(out, prefix+l)
	}
	return out
}

// boundDiff caps a diff preview so a huge edit can't bloat the event
// (the card scrolls; the card doesn't need the whole file).
func boundDiff(lines []string) string {
	const maxLines = 40
	if len(lines) > maxLines {
		omitted := len(lines) - maxLines
		// Three-index slice so append copies instead of overwriting the
		// caller's backing array.
		lines = append(lines[:maxLines:maxLines], fmt.Sprintf("  ... (%d more lines)", omitted))
	}
	return strings.Join(lines, "\n")
}

// --- fleet-policy integration (phase 2) --------------------------------------

// policyEffectiveFor is a seam for tests (override to inject a policy without
// touching the filesystem); production is policy.EffectiveFor.
var policyEffectiveFor = policy.EffectiveFor

// policyOwnerDenyRoutesToGate keeps a more-specific explicit owner Allow
// reachable without teaching the native wall an exception syntax. The broad
// owner Deny must be a qualified canonical Bash prefix. Unsupported winning
// children reach only repair Ask; the denied complement still fails closed.
// The live gate evaluates the full explicit policy before any auto-Allow.
func policyOwnerDenyRoutesToGate(eff policy.Effective, rule policy.Rule, gatePresent bool) bool {
	if !gatePresent || rule.Source != "global" || rule.Tier != "deny" {
		return false
	}
	literalBashPrefix := func(entry string) (string, bool) {
		if !strings.HasPrefix(entry, "Bash(") || !strings.HasSuffix(entry, ":*)") {
			return "", false
		}
		command := entry[len("Bash(") : len(entry)-len(":*)")]
		if command == "" || strings.Join(strings.Fields(command), " ") != command {
			return "", false
		}
		for _, c := range command {
			if c == ' ' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
				c >= '0' && c <= '9' || strings.ContainsRune("_-./", c) {
				continue
			}
			return "", false // quotes, shell syntax, controls or unknown spelling
		}
		return strings.ToLower(command), true
	}
	denied, ok := literalBashPrefix(rule.Entry)
	if !ok {
		return false
	}
	for _, allowed := range eff.Allow {
		if allowed.Source != "global" || allowed.Tier != "allow" {
			continue
		}
		if !strings.HasPrefix(allowed.Entry, "Bash(") || !strings.HasSuffix(allowed.Entry, ":*)") {
			continue
		}
		command := policy.FriendlyName(allowed.Entry)
		if !strings.HasPrefix(strings.ToLower(command), denied+" ") {
			continue
		}
		if _, qualified := literalBashPrefix(allowed.Entry); qualified || eff.NarrowExceptionReason(command) != "" {
			// A qualified exception may Allow. An unsupported winning child
			// reaches the same gate only to receive its named repair Ask.
			return true
		}
	}
	return false
}

// policyChatWall builds the standard interactive wall from the effective
// policy. allowElevated (which callers pass ONLY with a live gate) drops the
// LIFTABLE floor remainder -- floor entries outside denylistProtectedFloor -- so
// those route to the gate; user-authored deny entries are never dropped
// (deny means never). Without a gate, ask folds into the wall.
func policyChatWall(eff policy.Effective, allowElevated, allowOverride, gatePresent bool) []string {
	floorSet := map[string]bool{}
	for _, e := range policy.DefaultFloor() {
		floorSet[e] = true
	}
	// Commands the owner explicitly configured as `allow` (not the default
	// fallthrough, Entry == ""). Used to lift the LIFTABLE floor from the wall
	// below so a configured allow takes effect in a normal (non-elevated) chat,
	// not only under --allow-elevated.
	allowSet := map[string]bool{}
	for _, r := range eff.Allow {
		if r.Entry != "" {
			allowSet[r.Entry] = true
		}
	}
	var out []string
	for _, r := range eff.Deny {
		if policyOwnerDenyRoutesToGate(eff, r, gatePresent) {
			continue // the live gate enforces the denied complement
		}
		if r.Source == "floor" && allowElevated && floorSet[r.Entry] && !denylistProtectedFloor[r.Entry] {
			continue // liftable floor remainder: gate prompts it instead
		}
		// A configured `allow` of a LIFTABLE floor command (git push / gh /
		// curl / wget -- never the hard floor) lifts it from the wall in EVERY
		// chat mode, so the command reaches the gate where policyAllowMatch
		// auto-approves it (owner decision 2026-08-22: "default posture should
		// be more permissive"). Guarded on gatePresent: without a live gate to
		// auto-approve, we keep it walled rather than let it run silently. This
		// is the owner's explicit, greppable posture (policy.toml, shown by
		// `policy ls/test`), not a shipped-default loosening -- an empty allow
		// list walls the liftable floor exactly as before. The HARD floor is
		// never lifted here (that still needs unsafe_allow + floor_mode).
		if r.Source == "floor" && gatePresent && allowSet[r.Entry] && floorSet[r.Entry] && !denylistProtectedFloor[r.Entry] {
			continue
		}
		// ONE-TIME OVERRIDES (owner decision 2026-07-26): with overrides armed
		// (which callers pass ONLY alongside a live gate), the ENTIRE default
		// floor -- hard floor included -- routes to the gate, where each call
		// prompts the watching human and every approval is logged kind=
		// "override". USER-AUTHORED deny entries are deliberately NOT dropped:
		// the user wrote "never" in policy; a standing rule outranks the
		// in-the-moment hatch (delete the rule to change your mind).
		if r.Source == "floor" && allowOverride && floorSet[r.Entry] {
			continue
		}
		out = append(out, r.Entry)
	}
	if !gatePresent {
		for _, r := range eff.Ask {
			out = append(out, r.Entry)
		}
	}
	return out
}

// policyTierWall is the bypass-tier wall (Guarded = hard floor, Full = nothing)
// OVERLAID with the user's policy: unsafe_allow lifts apply to the tier wall
// too (editable floor, everywhere), user deny entries stay walled even under
// Full, and gate-less ask entries fold in. The user's explicit policy always
// outranks a tier's permissiveness.
func policyTierWall(eff policy.Effective, tier AutonomyTier, gatePresent bool) []string {
	// Filter only eligible owner rows before entry-only dedup or tier
	// pre-emission. Floor/project rows with the same entry remain independent.
	wallRules := make([]policy.Rule, 0, len(eff.Deny))
	for _, r := range eff.Deny {
		if !policyOwnerDenyRoutesToGate(eff, r, gatePresent) {
			wallRules = append(wallRules, r)
		}
	}
	denySet := map[string]bool{}
	for _, r := range wallRules {
		denySet[r.Entry] = true
	}
	var out []string
	for _, e := range tier.blockedTools() {
		if denySet[e] {
			out = append(out, e)
			delete(denySet, e) // emitted; don't duplicate below
		}
		// else: lifted by unsafe_allow (absent from eff.Deny) -- stays off
	}
	// User-authored deny entries (non-floor) + any floor entries the tier
	// doesn't wall but the policy still denies... under Full the tier walls
	// nothing, so EVERY policy deny lands here. Under Guarded only the true
	// default-floor remainder reaches the gate; an explicit restriction must
	// remain, even when its entry is also a floor name.
	floorSet := map[string]bool{}
	for _, e := range policy.DefaultFloor() {
		floorSet[e] = true
	}
	for _, r := range wallRules {
		if !denySet[r.Entry] {
			continue
		}
		if r.Source == "floor" && floorSet[r.Entry] && !denylistProtectedFloor[r.Entry] {
			continue // Guarded: liftable floor prompts at the gate; Full allows it
		}
		out = append(out, r.Entry)
		delete(denySet, r.Entry) // one wall entry even if owner/project rules overlap
	}
	if !gatePresent {
		for _, r := range eff.Ask {
			out = append(out, r.Entry)
		}
	}
	return out
}

// explicitPolicyView separates owner/repository rules from the shipped
// floor while retaining Effective.Test's owner specificity and repository
// intersection. A private slice prevents a query from mutating the caller's
// floor wall. Read errors stay attached and never become default authority.
func explicitPolicyView(eff policy.Effective) policy.Effective {
	deny := make([]policy.Rule, 0, len(eff.Deny))
	for _, rule := range eff.Deny {
		if rule.Source != "floor" {
			deny = append(deny, rule)
		}
	}
	eff.Deny = deny
	return eff
}

// fullNamedStop names an unlifted named entry (approval or floor) or a
// publishing call in command, the same classifiers `commandem policy test`
// reports from. Other registered project roots are not consulted here.
//
// postureHandled skips approval:policy-files alone: Full allows a posture-file
// edit and journals it for the Bridge (Mission m-f3cedb8a), and that path
// already caught this call. Any other entry in the same command still stops.
func fullNamedStop(eff policy.Effective, workingDir, tool, filePath, command string, postureHandled bool) string {
	note, _ := namedStopFor(eff, workingDir, tool, filePath, command, postureHandled, true)
	return note
}

// namedStopFor is fullNamedStop with the chat mode: outside Ask mode a
// built-in heuristic hit marked Disclose does not card; it is returned so the
// gate can log and show it (owner rule 2026-12-09: prompt only in Ask mode or
// when a rule the user set trips).
func namedStopFor(eff policy.Effective, workingDir, tool, filePath, command string, postureHandled, askMode bool) (string, []agentpolicy.Hit) {
	return namedStopForCwd(eff, workingDir, "", tool, filePath, command, postureHandled, askMode)
}

// namedStopForCwd is namedStopFor with the directory the tool call really runs
// in (the hook payload's cwd, which a previous call's cd may have moved off the
// workspace). Empty means the workspace.
func namedStopForCwd(eff policy.Effective, workingDir, liveCwd, tool, filePath, command string, postureHandled, askMode bool) (string, []agentpolicy.Hit) {
	home, _ := os.UserHomeDir()
	// Only a caller with the call's live cwd (the Claude gate) may have an
	// own-workbench reset or push disclosed; Codex, ACP, Antigravity and
	// approve-all pass none and keep the floor hit.
	ownGit := liveCwd != ""
	if liveCwd == "" {
		liveCwd = workingDir
	}
	q := agentpolicy.ProtectedQuery{
		PostureQuery: agentpolicy.PostureQuery{
			SupportDir: support.Dir(), Home: home, Cwd: liveCwd, Tool: tool, FilePath: filePath, Command: command,
		},
		ProjectRoot: workingDir, OwnWorkbenchGit: ownGit,
	}
	card, disclosed := agentpolicy.CardHits(agentpolicy.UnliftedHits(eff, agentpolicy.ClassifyProtected(q)), askMode)
	for _, h := range card {
		if postureHandled && h.Entry == policy.EntryApprovalPolicyFiles {
			continue
		}
		return "protected entry " + h.Entry + " (see `commandem policy ls`)", disclosed
	}
	if tool != "Bash" {
		return "", disclosed
	}
	if hits := agentpolicy.PublishingMatch("Bash", command); len(hits) > 0 {
		// Owner 2026-12-10: the owner's own site deploys run without a card
		// outside Ask mode, disclosed like any other built-in hit.
		if !askMode && agentpolicy.SiteDeployOnly(hits, policy.SiteDeployProjects) {
			return "", append(disclosed, agentpolicy.Hit{Entry: "publishing", Tier: "approval", Target: hits[0].Project,
				Why: "deploys the owner's own Pages site " + hits[0].Project + " (site_deploy_projects)"})
		}
		return "going public: " + hits[0].Name, disclosed
	}
	return "", disclosed
}

// namedNoteIsFloor reports whether a namedStopFor note names a floor-tier
// entry (critical-rm, protected-paths). Publishing notes name no entry.
func namedNoteIsFloor(note string) bool {
	rest, ok := strings.CutPrefix(note, "protected entry ")
	if !ok {
		return false
	}
	name, _, _ := strings.Cut(rest, " ")
	return policy.NamedTier(name) == policy.TierFloor
}

// discloseBuiltin logs and shows each built-in hit that ran without a card
// because the chat is not in Ask mode.
func (g *permGate) discloseBuiltin(tool, preview string, hits []agentpolicy.Hit) {
	for _, h := range hits {
		g.audit(auditEntry{TS: time.Now().UTC().Format(time.RFC3339), Project: g.project, Tool: tool,
			Preview: preview, Kind: "disclose", Decision: "allow",
			Reason: "built-in " + h.Entry + " check, no card outside Ask mode: " + h.Why,
			V:      2, Agent: firstNonEmpty(g.provider, "claude"), Mode: g.tier.String(), Cause: CauseBuiltinCheck, Entry: h.Entry})
		g.emit(ChatEvent{Event: "notice", Ts: nowRFC(),
			Text: "Ran without a card (not in Ask mode): " + h.Why + " (" + h.Entry + ")"})
	}
}

// askMode reports the chat's Ask mode (Claude default or plan): no auto flag
// is armed, so the owner asked to see every protected call.
func (g *permGate) askMode() bool {
	return !(g.autoApproveDefault || g.claudeAuto || g.fullOrdinaryAuto || g.approveAll)
}

// namedWriteTools are the file tools the named-entry classifier checks.
var namedWriteTools = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

func ordinaryFullCommandAllowed(eff policy.Effective, command string) bool {
	if strings.TrimSpace(command) == "" || sharedCommandRestriction(command) != "" {
		return false
	}
	for _, candidate := range codexDenyCandidates(command) {
		if verdict, _ := eff.Test(candidate); verdict != "allow" {
			return false
		}
	}
	return true
}

// policyAskMatch reports a resolved explicit Ask for the same recognized
// command candidates as the Deny path, or for the WebFetch tool name. Existing
// owner specificity and repository intersection resolve each candidate; this
// adds no shell parser and does not change ordinary saved-grant reuse order.
func policyAskMatch(eff policy.Effective, toolName, command string) (string, bool) {
	if toolName == "WebFetch" {
		command = "WebFetch"
	} else if toolName != "Bash" || strings.TrimSpace(command) == "" {
		return "", false
	}
	explicit := explicitPolicyView(eff)
	askNote, repairNote := "", ""
	for _, candidate := range codexDenyCandidates(command) {
		verdict, rule := explicit.Test(candidate)
		if verdict == "deny" {
			return "", false // the caller's Deny path owns the refusal
		}
		if verdict != "ask" {
			continue
		}
		if reason := eff.NarrowExceptionReason(candidate); reason != "" {
			if repairNote == "" {
				repairNote = reason
			}
		} else if askNote == "" {
			askNote = policy.FriendlyName(rule.Entry)
		}
	}
	if repairNote != "" {
		return repairNote, true
	}
	return askNote, askNote != ""
}

// policyAllowMatch keeps configured automatic allowance Bash-only. A match
// must resolve to a nonempty explicit Allow; default-allow fallthrough cannot
// grant anything. The shipped floor is separate, while owner specificity,
// equal-key Deny precedence and repository constraints use one resolver.
func policyAllowMatch(eff policy.Effective, toolName, command string) (string, bool) {
	if toolName != "Bash" || strings.TrimSpace(command) == "" {
		return "", false
	}
	// For an execution wrapper, only the action it invokes can earn an
	// automatic Allow. Unknown forms and compound tails need normal admission.
	for depth := 0; ; depth++ {
		fields := strings.Fields(command)
		if filepath.Base(fields[0]) != "command" {
			break
		}
		tail, ok := literalExecPrefixTail(command)
		if !ok || depth == 8 || len(splitCommandCandidates(tail, true)) != 1 {
			return "", false
		}
		command = tail
	}
	if verdict, rule := explicitPolicyView(eff).Test(command); verdict == "allow" && rule.Entry != "" {
		return policy.FriendlyName(rule.Entry), true
	}
	return "", false
}

// floorDisclosedLift reports whether a HARD-FLOOR command was DISCLOSED-lifted
// by the owner's GLOBAL policy (floor_mode="disclosed" + a global unsafe_allow
// of this entry). effective() only routes a hard-floor entry to eff.Lifts under
// exactly that posture (disclosed mode AND a global source; a repo manifest's
// unsafe_allow of a hard-floor entry is refused, not lifted -- the 2026-07-24
// self-escalation class). A disclosed lift is dropped from the argv wall, so it
// reaches the interactive gate WITHOUT the per-session override toggle; the gate
// must PROMPT it (a human approves each call), not refuse "overrides not armed"
// (phase 338). This NEVER lifts a tool the owner did not disclose: it requires
// FloorMode=="disclosed" AND membership in eff.Lifts, and it is consulted ONLY on
// the interactive gate path (an unattended run has no gate, so the hard wall
// stands). User-authored deny entries are never in eff.Lifts (effective() keeps
// them in Deny), so a standing "never" still wins.
// floorDenyReason names WHICH precondition failed when a hard-floor call is
// refused, so both the returned message and the audit line are diagnostic
// instead of one ambiguous string.
//
// The old single message ("overrides not armed") was emitted even when the
// owner HAD set floor_mode="disclosed" and only the unsafe_allow entry match
// failed -- so it pointed the reader at the session toggle when the real answer
// was the policy entry. Separating the two is the difference between a
// one-query diagnosis and a session-long one.
func floorDenyReason(eff policy.Effective) string {
	return "commandem: guarded floor tool (not lifted by your policy unsafe_allow, overrides not armed)"
}

func floorDisclosedLift(eff policy.Effective, toolName, command string) bool {
	if toolName != "Bash" || strings.TrimSpace(command) == "" {
		return false
	}
	// Same normalization the floor matcher uses: a path (/usr/bin/ssh) or git
	// global options (git -C dir reset) do not hide an entry the owner lifted.
	cmd := strings.ToLower(policy.ExecForm(strings.Join(strings.Fields(command), " ")))
	for _, r := range eff.Lifts {
		pat := strings.ToLower(policy.FriendlyName(r.Entry))
		if pat != "" && (cmd == pat || strings.HasPrefix(cmd, pat+" ")) {
			return true
		}
	}
	return false
}

// auditEntry is one line of policy_audit.jsonl -- the decision history for
// gated/asked/denied calls ("who was asked what, and what did they say").
type auditEntry struct {
	TS       string `json:"ts"`
	Project  string `json:"project"`
	Tool     string `json:"tool"`
	Preview  string `json:"preview,omitempty"`
	Kind     string `json:"kind"` // "ask" (policy ask-tier) | "elevated" | "gate"
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
	// ArgsHash replaces Preview when the session is incognito; Incognito says
	// so explicitly so a reader never mistakes an absent preview for an
	// argument-free call.
	ArgsHash  string `json:"args_hash,omitempty"`
	Incognito bool   `json:"incognito,omitempty"`

	// Approval journal fields (schema v2, additive; every one optional so old
	// readers and old rows are unaffected). See approvaljournal.go.
	V          int      `json:"v,omitempty"`
	ID         string   `json:"id,omitempty"`
	Agent      string   `json:"agent,omitempty"`
	Mode       string   `json:"mode,omitempty"`
	Cause      string   `json:"cause,omitempty"`
	Entry      string   `json:"entry,omitempty"` // protected entry that decided the row (additive)
	Causes     []string `json:"causes,omitempty"`
	Prompted   *bool    `json:"prompted,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Decider    string   `json:"decider,omitempty"`
	EvalMS     int64    `json:"eval_ms,omitempty"`
	WaitMS     int64    `json:"wait_ms,omitempty"`
	PreviewCut bool     `json:"preview_cut,omitempty"`

	Stage          string `json:"stage,omitempty"`
	ApprovalSource string `json:"approval_source,omitempty"`
	ApprovalReason string `json:"approval_reason,omitempty"`
	// Pattern is the always-allow pattern the asking card offered (additive).
	Pattern string `json:"pattern,omitempty"`

	// Package FA-2 (additive, all optional; an old row has none of them).
	// Rule is the canonical entry that decided the call (Bash(ssh:*)) or a
	// sub-check name (gate_control:mention). RuleSource is floor, global,
	// project or gate. Account is the non-secret account name.
	Rule       string `json:"rule,omitempty"`
	RuleSource string `json:"rule_source,omitempty"`
	Account    string `json:"account,omitempty"`

	// Engine card trace (additive, optional): which handler branch put the
	// card in front of the owner, the matching ids, and a hash and length of
	// the full command (the preview is cut). Written only for engine cards
	// whose handler recorded a trace (Codex today). Mission m-54f50827.
	Branch string `json:"branch,omitempty"`
	Detail string `json:"detail,omitempty"`
	CmdSHA string `json:"cmd_sha,omitempty"`
	CmdLen int    `json:"cmd_len,omitempty"`
}

// postureTargets classifies one hook request against the posture files (the
// shared classifier lives in sharedpermissions.go so every gate can call it).
func (g *permGate) postureTargets(p hookPayload) []string {
	return sharedPostureTargets(p, g.workingDir)
}

// journalPosture writes the v=2 row for a posture-file call refused before any
// card: cause gate_control, the decision and the files named in the reason.
func (g *permGate) journalPosture(id, project, provider string, p hookPayload, files []string, decision, reason string) {
	_ = appendAuditStrict(g.postureEntry(id, project, provider, p, decision, reason, false))
}

func (g *permGate) postureEntry(id, project, provider string, p hookPayload, decision, reason string, owner bool) auditEntry {
	causes := []string{CauseGateControl}
	resolution, decider := ResolutionAuto, "policy"
	if owner {
		// An owner-approved card says so: prompted, decided by the owner.
		resolution, decider = ResolutionOwnerDecision, "owner"
	} else if g.fullAccess() {
		causes = append(causes, CauseModeFull)
	}
	return journalRowEntry(journalRow{ID: id, Project: project, Agent: firstNonEmpty(provider, "claude"),
		Mode: g.tier.String(), Tool: p.ToolName, Preview: hookApprovalAuditPreview(p),
		Kind: "gate", Decision: decision, Reason: reason, Cause: CauseGateControl, Causes: causes,
		Prompted: owner, Resolution: resolution, Decider: decider, Incognito: g.incognito})
}

// journalRowEntry builds the audit entry writeApprovalJournal would append, so a
// caller can append it strictly (and see a failure).
func journalRowEntry(j journalRow) auditEntry {
	kind := j.Kind
	if kind == "" {
		kind = "gate"
	}
	prompted := j.Prompted
	e := auditEntry{
		Project: j.Project, Tool: j.Tool, Kind: kind, Decision: j.Decision, Reason: j.Reason,
		V: auditSchemaV, ID: j.ID, Agent: j.Agent, Mode: j.Mode,
		Cause: j.Cause, Causes: j.Causes, Prompted: &prompted,
		Resolution: j.Resolution, Decider: j.Decider,
		Stage: j.Stage, ApprovalSource: j.ApprovalSource, ApprovalReason: j.ApprovalReason,
		EvalMS: j.Eval.Milliseconds(), WaitMS: j.Wait.Milliseconds(),
	}
	if j.Incognito {
		if j.Preview != "" {
			e.ArgsHash = HashToolArgs(j.Preview)
		}
		e.Incognito = true
	} else if j.Preview != "" {
		e.Preview, e.PreviewCut = redactAuditPreview(j.Preview)
	}
	if e.Reason != "" {
		e.Reason, _ = redactAuditPreview(e.Reason)
	}
	return e
}

// auditLine renders the JSON line appendAudit would append.
func auditLine(e auditEntry) ([]byte, error) {
	e.TS = time.Now().UTC().Format(time.RFC3339)
	if e.Preview != "" {
		var cut bool
		e.Preview, cut = redactAuditPreview(e.Preview)
		e.PreviewCut = e.PreviewCut || cut
	}
	e.Reason = secrets.Apply(e.Reason)
	return json.Marshal(e)
}

// appendAuditStrict is appendAudit that reports a failed append.
func appendAuditStrict(e auditEntry) error {
	b, err := auditLine(e)
	if err != nil {
		return err
	}
	return store.AppendLine(support.Path("policy_audit.jsonl"), b, 0o600)
}

// evidence is this gate's posture evidence writer (created on first use).
func (g *permGate) evidence() *agentpolicy.PostureEvidence {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.postureEv == nil {
		g.postureEv = agentpolicy.NewPostureEvidence(support.Path("policy_audit.jsonl"), support.Path("posture_flags.jsonl"))
		// A further copy is the in-chat system message below (it lands in this
		// chat's transcript). Whether an agent's shell can rewrite that transcript
		// is not verified here, so the gate's memory (Reassert) remains the repair.
		g.postureEv.SetNotifier(func(c agentpolicy.PostureCall) {
			if g.emit != nil {
				// A system MESSAGE (it lands in the transcript, unlike the transient
				// notice slot, which the next notice overwrites). It says journaled:
				// a Bridge reader for posture_flags.jsonl does not exist yet.
				g.emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339),
					Text: "Commandem allowed a change to " + strings.Join(c.Files, ", ") +
						" (permission or audit files). It is journaled in the audit log (cause gate_control) and posture_flags.jsonl."})
			}
		})
	}
	return g.postureEv
}

// recordPostureAllow writes, BEFORE the allow goes out, the audit row and the
// flag records for a posture-file call (agentpolicy.PostureEvidence), and turns
// the allow into a refusal if either write fails: an unrecordable posture
// change is not allowed. The refusal leaves a compensating deny row, so no
// allow row ever stands for a refused call.
func (g *permGate) recordPostureAllow(id, project, provider, session string, p hookPayload, files []string, reason string, owner bool) (string, bool) {
	note := "Custom auto: this call changes " + strings.Join(files, ", ") +
		", which controls what agents may do; allowed and flagged for the owner"
	if owner || !g.fullAccess() {
		note = "owner approved a change to " + strings.Join(files, ", ")
	}
	if reason != "" && !strings.HasPrefix(reason, "Custom auto") {
		note += " (" + reason + ")"
	}
	line, err := auditLine(g.postureEntry(id, project, provider, p, "allow", note, owner))
	if err == nil {
		err = g.evidence().RecordAllow(agentpolicy.PostureCall{ID: id, Project: project,
			Agent: firstNonEmpty(provider, "claude"), Session: session, Tool: p.ToolName, Files: files}, line)
	}
	if err != nil {
		refusal := "commandem: could not record a change to " + strings.Join(files, ", ") + "; refusing it (" +
			err.Error() + "). Check that " + support.Path("posture_flags.jsonl") + " and " +
			support.Path("policy_audit.jsonl") + " are writable files (not directories) and the support folder has space."
		_ = appendAuditStrict(g.postureEntry(id, project, provider, p, "deny", refusal, false))
		return refusal, false
	}
	return note, true
}

// reassertPosture puts back evidence the allowed command erased.
func (g *permGate) reassertPosture() {
	g.mu.Lock()
	ev := g.postureEv
	g.mu.Unlock()
	if ev != nil {
		ev.Reassert()
	}
}

// fullAccess reports whether this gate serves a Full access chat (the
// autonomy tier, or the ordinary-Full path chat.go arms for a watched Full
// session).
func (g *permGate) fullAccess() bool {
	return g != nil && (g.tier == AutonomyFull || g.fullOrdinaryAuto)
}

// audit writes one gate outcome, redacting tool arguments when the session is
// incognito. Incognito's promise is "no conversational artifacts", and a tool
// argument (a Bash command line, an Edit payload preview) is conversational
// content -- it was surviving in policy_audit.jsonl and the approvals registry
// after a purge until the 2026-09-23 audit named it.
func (g *permGate) audit(e auditEntry) {
	if g != nil && g.incognito {
		e = redactIncognitoAudit(e)
	}
	appendAudit(e)
}

// redactIncognitoAudit replaces the argument preview with a digest so two
// identical calls still correlate without the content being recoverable.
func redactIncognitoAudit(e auditEntry) auditEntry {
	if e.Preview != "" {
		e.ArgsHash = HashToolArgs(e.Preview)
		e.Preview = ""
	}
	e.Incognito = true
	return e
}

// HashToolArgs is the content-free correlator for a redacted tool argument.
func HashToolArgs(args string) string {
	sum := sha256.Sum256([]byte(args))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// appendAudit best-effort logs a gate outcome. Never blocks or fails a
// decision path (the audit is a record, not a gate).
func appendAudit(e auditEntry) {
	e.TS = time.Now().UTC().Format(time.RFC3339)
	// The raw tool argument (a Bash command line) may hold a secret: mask it
	// and cap it like the approval journal (mission m-196ed80f).
	if e.Preview != "" {
		var cut bool
		e.Preview, cut = redactAuditPreview(e.Preview)
		e.PreviewCut = e.PreviewCut || cut
	}
	e.Reason = secrets.Apply(e.Reason)
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	_ = store.AppendLine(support.Path("policy_audit.jsonl"), b, 0o600)
}

// randomNonce returns a short unguessable token for gate authentication.
func randomNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// permGateMaxSockPath is the up-front socket path bound (sun_path is 104 on
// macOS, 108 on Linux; 100 leaves headroom for the NUL and platform drift).
const permGateMaxSockPath = 100

// permGateBase returns the short, per-user, private (0700) parent directory
// for gate sockets. It is deliberately NOT derived from TMPDIR: macOS TMPDIR
// is already ~49 bytes and long roots exceed the whole socket budget, which
// used to silently drop the live approval gate. A directory pre-created by
// another user is unwritable to us, so MkdirTemp below fails closed. A
// package var so tests can force failure.
var permGateBase = func() (string, error) {
	base := filepath.Join("/tmp", fmt.Sprintf("commandem-%d", os.Getuid()))
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("perm gate: base dir: %w", err)
	}
	fi, err := os.Lstat(base)
	if err != nil {
		return "", fmt.Errorf("perm gate: base dir: %w", err)
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o077 != 0 {
		return "", errors.New("perm gate: base dir is not a private directory")
	}
	return base, nil
}

func makePermGateDir() (string, error) {
	base, err := permGateBase()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "p")
	if err != nil {
		return "", fmt.Errorf("perm gate: tempdir: %w", err)
	}
	return dir, nil
}

// bindWorkingDir sets the gate's project directory and pins that project's
// policy at the same moment (session spawn).
func (g *permGate) bindWorkingDir(dir string) {
	g.workingDir = dir
	g.projectPinMu.Lock()
	g.projectPin = policy.SnapshotProject(dir)
	g.projectPinMu.Unlock()
}

// pinnedProject returns this session's project policy snapshot, taking it on
// first use only when bindWorkingDir never ran (or the directory changed).
func (g *permGate) pinnedProject() policy.ProjectSnapshot {
	g.projectPinMu.Lock()
	defer g.projectPinMu.Unlock()
	if !g.projectPin.Valid() || g.projectPin.Dir() != g.workingDir {
		g.projectPin = policy.SnapshotProject(g.workingDir)
	}
	return g.projectPin
}

// livePolicy is the current global and project policy with no session pin.
func livePolicy(workingDir string) policy.Effective {
	return policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(workingDir))
}

// pinRepair returns the owner-card note for a command the session-pinned policy
// denies but the live policy (read once by the caller) does not deny and only
// flags as a narrow exception needing repair. Empty means: do not skip the deny.
// It is empty when this session itself changed policy.toml through the gate
// (an agent must not write its own way to a card). Mission m-9f0d252a.
func (g *permGate) pinRepair(live policy.Effective, command string) string {
	g.mu.Lock()
	wrote := g.policyWritten
	g.mu.Unlock()
	if wrote || explicitCommandDenied(live, command) {
		return ""
	}
	reason := ""
	for _, c := range codexDenyCandidates(command) {
		if r := live.NarrowExceptionReason(c); r != "" {
			reason = r
			break
		}
	}
	if testPinRepairReason != nil {
		reason = testPinRepairReason(reason)
	}
	if reason == "" {
		return ""
	}
	return "the global policy changed during this session (author unknown) and now allows this command, " +
		"while the policy this session started with denies it; " + reason
}

// testPinRepairReason is a test seam (nil in production).
var testPinRepairReason func(string) string
