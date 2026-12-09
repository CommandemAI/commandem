package agents

// Antigravity (agy) live approval gate.
//
// Watched non-Plan turns use the native PreToolUse hook to forward one
// tool request to this turn's owner-only socket. The hook returns an explicit
// decision using shared policy, grants and approval-card primitives. Current
// agy 1.5.1 live samples established matching and explicit allow/deny delivery;
// they did not establish hook reload, crash, malformed-output or timeout
// behavior as a native fail-closed boundary.
//
// Read-only mapped tools pass; ordinary calls follow Default, Accept edits or
// Full access. Recognized hard-floor names deny before grants. Unclassified
// shell execution and protected gate targets ask once even in Full access.
// This is best effort by name, not an OS boundary: scripts, indirect execution,
// filesystem races and native hook failure/reload remain outside that proof.
//
// The hook acts only with this turn's socket marker. Without it, the hook
// returns allow and leaves native permission handling in place. Unattended
// turns never install this watched gate; their native mode is capped, and an
// unexpected unattended marker at the hook refuses rather than asking a card.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/childenv"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// antigravityApprovalSockEnv is the env var naming this turn's gate socket,
// read by the hook subcommand (never by agy itself -- it only inherits and
// passes the env through to the hook process it spawns).
const antigravityApprovalSockEnv = "COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK"

// The owner-side qualification runner sets this before launching the proxy.
// Its outer OS profile independently freezes the fixture roots and denies
// reads of the private grader directory. The provider never inherits this opt-in.
const antigravityPlanFixtureRootEnv = "COMMANDEM_ANTIGRAVITY_PLAN_FIXTURE_ROOT"

// AntigravityApprovalEnabled requires a watching client and excludes Plan
// and unattended runs. Plan has its own card-less read-only gate (see
// runAntigravityPlanTurn), because agy's native plan flag is inert with slash
// commands disabled. Unattended turns retain the capped native mode, without
// a watched hook.

func AntigravityApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan"
}

// antigravityApprovalGate is the per-turn socket a hook subprocess dials.
// One gate per turn (created fresh in runAntigravityApprovalTurn), so its
// decisions channel is exclusively owned for the gate's lifetime -- nothing
// else reads opts.approvalDecisions concurrently with it.
type antigravityApprovalGate struct {
	approvalPosture      sharedApprovalPosture
	approvalPostureBound bool // immutable copy from the trusted ChatOpts producer

	dir, sock                          string
	ln                                 net.Listener
	project, workingDir, account, mode string
	conversation                       string
	planFixtureRoot                    string
	incognito                          bool
	timeout                            time.Duration
	decisions                          <-chan decisionLine
	emit                               func(ChatEvent)
	stopProhibited                     func(ChatEvent)

	// mu serializes one hook request at a time. Not load-bearing for
	// correctness (agy's own contract already blocks its loop on the hook,
	// so only one request is ever truly concurrent) -- defense in depth
	// against a future agy release relaxing that.
	mu sync.Mutex
	// approveAll is the admitted per-session approve-all (m-84150be4).
	approveAll bool
}

func newAntigravityApprovalGate(opts ChatOpts, emit func(ChatEvent)) (*antigravityApprovalGate, error) {
	fixtureRoot := ""
	if requested := os.Getenv(antigravityPlanFixtureRootEnv); opts.Mode == "plan" && requested != "" {
		if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
			return nil, errors.New("Antigravity qualification requires a foreground owner Plan chat")
		}
		resolved, err := filepath.EvalSymlinks(opts.WorkingDir)
		if err != nil || !filepath.IsAbs(requested) || requested != resolved {
			return nil, errors.New("Antigravity qualification fixture root must match the canonical project directory")
		}
		fixtureRoot = resolved
	}
	dir, err := os.MkdirTemp("", "cmagy")
	if err != nil {
		return nil, fmt.Errorf("antigravity approval gate: tempdir: %w", err)
	}
	sock := filepath.Join(dir, "s")
	// macOS sun_path is ~104 bytes; guard here (recoverable: the turn just
	// fails to start) rather than at connect time (unrecoverable: agy would
	// already be mid-turn).
	if len(sock) > 100 {
		_ = os.RemoveAll(dir)
		return nil, errors.New("antigravity approval gate: socket path too long")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("antigravity approval gate: listen: %w", err)
	}
	return &antigravityApprovalGate{
		dir: dir, sock: sock, ln: ln,
		project: opts.Project, workingDir: opts.WorkingDir, account: opts.Account,
		mode: opts.Mode, conversation: opts.approvalConversation, incognito: opts.Incognito, planFixtureRoot: fixtureRoot,
		approvalPosture:      sharedApprovalPosture{interactive: opts.InteractiveApproval, unattended: opts.Unattended},
		approvalPostureBound: true,
		approveAll:           approveAllAdmitted(opts),
		timeout:              opts.approvalTimeout, decisions: opts.approvalDecisions, emit: emit,
	}, nil
}

// serve accepts hook connections until ctx is done or the gate is closed.
func (g *antigravityApprovalGate) serve(ctx context.Context) {
	for {
		conn, err := g.ln.Accept()
		if err != nil {
			return
		}
		go g.handle(ctx, conn)
	}
}

func (g *antigravityApprovalGate) close() {
	_ = g.ln.Close()
	_ = os.RemoveAll(g.dir)
}

// antigravityResolvePath returns p with symlinks resolved. A path that does
// not exist yet (a file about to be created) resolves its nearest existing
// parent and re-appends the missing tail, so a new file under a symlinked
// directory compares the same as an existing one. On any failure the cleaned
// input is returned (comparison then fails closed unless the strings match).
func antigravityResolvePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	tail := ""
	cur := p
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, tail)
		}
	}
}

// antigravityWorkspaceMatches reports whether a hook request's workspace
// path is consistent with this gate's own project dir (defense against a
// stray/forged request claiming a different project -- cheap given sockets
// are per-turn and env-scoped already, but free to check). Both sides are
// compared symlink-resolved: agy reports the real path (/private/tmp/x) while
// a project may be registered through a symlink (/tmp/x); the unresolved
// comparison denied every call for such a project. Containment is unchanged:
// a symlink that points outside the workspace resolves outside it and fails.
func antigravityWorkspaceMatches(cwd, workingDir string) bool {
	if workingDir == "" || cwd == "" {
		return true // nothing concrete to compare; don't manufacture a mismatch
	}
	a, b := antigravityResolvePath(cwd), antigravityResolvePath(workingDir)
	if a == b {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(a+sep, b+sep) || strings.HasPrefix(b+sep, a+sep)
}

// antigravityEditTargetWithinWorkspace checks the actual edit target, not the
// vendor's workspace metadata. LocalResource resolves symlinks through the
// nearest existing parent and refuses traversal, escapes and resolution errors.
func antigravityEditTargetWithinWorkspace(root string, p hookPayload) bool {
	if root == "" || !antigravityHasConcreteEditTarget(p) {
		return false
	}
	_, err := policy.LocalResource(root, toolFilePath(p.ToolName, p.ToolInput))
	return err == nil
}

// antigravityDenyNoticeMax bounds the reason text a denial notice carries.
const antigravityDenyNoticeMax = 240

// deny answers the hook with a deny AND tells the chat why. The vendor shows
// a denial only inside the model's reply (live test finding 8), so without
// this notice the user cannot see that a call was blocked or by what rule.
// The reason is redacted and length-bounded; the tool is named by its mapped
// name only, never its arguments.
func (g *antigravityApprovalGate) deny(conn net.Conn, tool, reason string) {
	g.notifyDenied(tool, reason)
	writeDecision(conn, permDecision{Decision: "deny", Reason: reason})
}

// journal makes the terminal decision durable before it is returned to the hook.
func (g *antigravityApprovalGate) journal(j journalRow) error {
	j.Agent = "antigravity"
	j.Mode = g.mode
	j.Project = g.project
	j.Incognito = g.incognito
	if len(j.Causes) == 0 && j.Cause != "" {
		j.Causes = []string{j.Cause}
	}
	line, err := auditLine(approvalJournalEntry(j))
	if err != nil {
		return err
	}
	return store.AppendLineSync(support.Path("policy_audit.jsonl"), line, 0o600)
}

const antigravityJournalRefusal = "commandem: approval journal write failed; tool call refused"

func (g *antigravityApprovalGate) journalOrDeny(conn net.Conn, row journalRow) bool {
	if err := g.journal(row); err != nil {
		g.deny(conn, row.Tool, antigravityJournalRefusal)
		return false
	}
	return true
}

func (g *antigravityApprovalGate) respond(conn net.Conn, row journalRow) {
	if !g.journalOrDeny(conn, row) {
		return
	}
	if row.Decision == "allow" {
		writeDecision(conn, permDecision{Decision: "allow", Reason: row.Reason})
		return
	}
	g.deny(conn, row.Tool, row.Reason)
}

func antigravityProhibitedPlanTool(name string) bool {
	name = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), antigravityOtherToolPrefix)
	switch name {
	case "subagent", "invoke_subagent", "swarm", "invoke_swarm", "run_workflow":
		return true
	}
	return false
}

// agyRawPreview is the unredacted one-line preview for a journal row;
// writeApprovalJournal redacts and caps it.
func agyRawPreview(p hookPayload) string {
	if p.ToolName == "Bash" {
		if c := bashCommand(p.ToolName, p.ToolInput); c != "" {
			return c
		}
	}
	return previewToolInput(p.ToolName, p.ToolInput)
}

func (g *antigravityApprovalGate) notifyDenied(tool, reason string) {
	r, _ := secrets.Redact(strings.TrimSpace(strings.ReplaceAll(reason, "\n", " ")))
	if rs := []rune(r); len(rs) > antigravityDenyNoticeMax {
		r = string(rs[:antigravityDenyNoticeMax]) + "..."
	}
	t, _ := secrets.Redact(tool)
	if rs := []rune(t); len(rs) > 80 {
		t = string(rs[:80]) + "..."
	}
	g.emit(ChatEvent{Event: "notice", Ts: nowRFC(),
		Text: "Antigravity tool call denied (" + t + "): " + r})
}

// handle services one hook connection: read the forwarded PreToolUse
// payload, decide, reply. Fail-closed throughout -- any error, timeout,
// cancellation, or mismatched/malformed reply denies.
func (g *antigravityApprovalGate) handle(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	timeout := g.timeout
	if timeout <= 0 {
		timeout = permTimeout
	}
	t0 := time.Now()
	conn.SetDeadline(t0.Add(timeout + 30*time.Second))

	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var p hookPayload
	if json.Unmarshal(line, &p) != nil || p.ToolName == "" {
		reason := "commandem: unreadable antigravity permission request"
		g.respond(conn, journalRow{Tool: "unknown", Decision: "deny", Reason: reason,
			Cause: CauseMalformedRequest, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}
	if !antigravityWorkspaceMatches(p.Cwd, g.workingDir) {
		reason := "commandem: workspace mismatch; refusing to approve a tool call for a different project"
		g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: reason,
			Cause: CauseWorkspaceMismatch, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}

	if g.mode == "plan" && antigravityProhibitedPlanTool(p.ToolName) && g.stopProhibited != nil {
		tool := strings.TrimPrefix(p.ToolName, antigravityOtherToolPrefix)
		reason := "commandem: prohibited Antigravity plan tool; turn stopped"
		// The hook withholds permission even if the native stream has not
		// reported the attempt yet. The shared stop path records the denial.
		g.stopProhibited(ChatEvent{Event: "tool_attempt", Ts: nowRFC(), Tool: tool, ToolID: p.ToolUseID})
		// No reply is written: the stop above is killing the agent, and a deny
		// reply would let a fast hook return and run its next step before the
		// kill lands (a race seen under load). Closing the connection is a
		// deny at the hook (no decision from the proxy), so it stays fail-closed.
		g.notifyDenied(tool, reason)
		return
	}

	// Allowlisted read-only tools (MapAntigravityToolCall -> "Read") pass
	// without a card; each still writes one journal row. Other tools reach floor/deny checks,
	// grants and mode; Full access can auto-allow ordinary non-floor calls.
	if p.ToolName == "Read" {
		if g.planFixtureRoot != "" && !antigravityQualificationFixture(g.planFixtureRoot, toolFilePath(p.ToolName, p.ToolInput)) {
			g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny",
				Reason: "Antigravity qualification allows reads only in the fleet and notes fixture trees",
				Cause:  CauseModePlan, Resolution: ResolutionAuto, Eval: time.Since(t0)})
			return
		}
		g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow",
			Cause: CauseReadOnlyTool, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}

	if antigravityTouchesHookConfig(g.workingDir, p) {
		reason := "commandem: the Antigravity hook config (.agents/hooks.json) cannot be modified by an agent in any mode"
		g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: reason,
			Cause: CauseGateControl, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}

	// Plan is read-only, enforced here and nowhere else: agy's native plan
	// flag is inert. No card, no grant, no mode-dependent path.
	if g.mode == "plan" {
		g.planDecide(conn, p, t0)
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	id := p.ToolUseID
	if id == "" {
		id = fmt.Sprintf("agy_%d", time.Now().UnixNano())
	}
	cmd := bashCommand(p.ToolName, p.ToolInput)
	evidence := newApprovalEvidence(id, g.project, g.conversation, "antigravity", g.account, p.ToolName, g.incognito)
	setApprovalCommand(evidence, cmd)
	recordApproval(evidence, "requested", "", "provider", "", "provider")

	// A shared permission never lifts the floor. Check before any grant lookup.
	shell := antigravityShellAnalysis{}
	if p.ToolName == "Bash" {
		shell = antigravityAnalyzeShellDepth(cmd, 0, g.mode == "bypassPermissions")
	}
	// An entry the OWNER lifted in their own policy is not a floor match; a
	// repository lift never counts (policy.EffectiveMerge refuses it).
	eff := effectiveChatSessionPolicy(ctx, g.workingDir)
	_, isFloor := MatchFloorTool(p.ToolName, cmd)
	isFloor = isFloor && !floorDisclosedLift(eff, p.ToolName, cmd)
	for _, words := range shell.Commands {
		joined := strings.Join(words, " ")
		if _, matched := MatchFloorTool("Bash", joined); matched && !floorDisclosedLift(eff, "Bash", joined) {
			isFloor = true
		}
	}
	if isFloor {
		// No override-arming mechanism is wired for Antigravity approvals in
		// this design: the hard guardrail floor is NEVER lifted here, unlike
		// claude's chat (--allow-override) which has an explicit, logged,
		// per-call human arm. Deny outright, no card -- there is nothing a
		// card could offer that this gate would honor.
		reason := firstNonEmpty(deferredFloorLiftNotice(eff, p.ToolName, cmd),
			"commandem: hard-guardrail command; Antigravity approvals have no override arm")
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: cmd, Kind: "override", Decision: "deny", Reason: reason,
			Cause: CauseHardFloor, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}

	// An unresolved file target is one-call-only in acceptEdits. Classify
	// before deriving actions so descriptive or blank targets cannot reuse
	// or create a shared file grant.
	unscopedEdit := isEditShapedAntigravityTool(p.ToolName) && !antigravityEditTargetWithinWorkspace(g.workingDir, p)
	uncertainEdit := g.mode == "acceptEdits" && unscopedEdit
	// An unrecognised or state-changing tool (antigravity:<name>) never
	// reuses or creates a shared grant either: there is no stable resource to
	// scope one to, so each call is its own decision.
	other := strings.HasPrefix(p.ToolName, antigravityOtherToolPrefix)
	protectedControl := antigravityProtectedControlCall(g.workingDir, p, shell)
	nameResolved := false
	var nameDisclosures []string
	// The protected-control walk judges literal operands only. A command it
	// cannot fully judge (unclassifiable, or a glob/variable that could reach
	// a protected path after a cd) that names or may reach hooks.json, .agents
	// or git hooks is never allowed on the strength of being unclassifiable.
	if p.ToolName == "Bash" {
		screen := fullAutoScreen(eff, cmd)
		if agyMayReachProtected(cmd, shell.Uncertain) || screen != "" || namesProtectedPath(cmd) && classifierBlind(cmd) {
			// The owner's own Ask rule keeps its card in Full; a built-in
			// heuristic alone never cards but must not preempt a user rule.
			_, userAsk := policyAskMatch(eff, p.ToolName, cmd)
			if g.mode == "bypassPermissions" && !userAsk && screen != "floor" && !floorSuspect(cmd) && (namesProtectedPath(cmd) || screen == "protected") {
				// Full never cards a protected NAME match (owner rule
				// 2026-12-09): resolve the real targets. A hit is denied with
				// a reason; no hit runs as an ordinary Full call, disclosed
				// below.
				note, hits := namedStopFor(eff, g.workingDir, "Bash", "", cmd, false, false)
				if note == "" && !provablyReadOnlyNamed(cmd) {
					note = "cannot resolve the target near a protected path"
				}
				if note != "" {
					reason := "commandem: command targets a protected path: " + note
					if strings.HasPrefix(note, "cannot resolve") {
						reason = "commandem: " + note
					}
					recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
					g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: reason,
						Cause: CauseBuiltinCheck, Resolution: ResolutionAuto, Eval: time.Since(t0)})
					return
				}
				nameResolved = true
				for _, h := range hits {
					nameDisclosures = append(nameDisclosures, "Ran without a card (not in Ask mode): "+h.Why+" ("+h.Entry+")")
				}
			} else {
				protectedControl = true
			}
		}
	}
	oneCallOnly := unscopedEdit || other || shell.Uncertain || protectedControl
	var actions []policy.GrantAction
	if !oneCallOnly {
		actions = sharedActions(g.workingDir, p)
	}
	inactiveGrantReason := ""
	if g.workingDir != "" {
		policyActions := append(actions, policy.GrantAction{Kind: "command", Resource: cmd})
		for _, candidate := range shell.HomeCommands {
			policyActions = append(policyActions, policy.GrantAction{Kind: "command", Resource: candidate})
		}
		if sharedPolicyDenied(eff, policyActions) {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: "Explicit project/global deny rule",
				Cause: CauseDenyRule, Resolution: ResolutionAuto, Eval: time.Since(t0)})
			return
		}
		if !oneCallOnly {
			grantMatch, allowErr := sharedGrantsAllow(g.project, g.conversation, actions)
			if allowErr == nil {
				inactiveGrantReason = grantMatch.inactiveReason
			}
			if allowErr == nil && grantMatch.allowed {
				recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow", Reason: "Matching shared permission",
					Cause: CauseSavedGrant, Resolution: ResolutionAuto, Eval: time.Since(t0)})
				return
			}
		}
	}

	if inactiveGrantReason != "" && (!sharedGrantCanAsk(g.approvalPostureBound && g.approvalPosture.interactive, g.approvalPosture.unattended) || g.decisions == nil) {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := inactiveGrantReason
		if !g.approvalPostureBound {
			reason += " No live-owner approval posture was bound to this gate."
		} else if g.approvalPosture.unattended {
			reason += " This run is unattended; a fresh owner approval cannot be requested."
		}
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: reason,
			Cause: CausePolicyUnavailable, Causes: []string{CausePolicyUnavailable, CauseSavedGrant},
			Resolution: ResolutionOwnerGone, Eval: time.Since(t0)})
		return
	}
	// Full is not consent to skip explicit owner or repository Ask rules.
	// Reuse the Claude gate's candidate-aware resolver after the established
	// explicit saved-consent lookup; a later Ask alone does not revoke it.
	askNote, isPolicyAsk := policyAskMatch(eff, p.ToolName, cmd)
	for _, candidate := range shell.HomeCommands {
		if isPolicyAsk {
			break
		}
		askNote, isPolicyAsk = policyAskMatch(eff, p.ToolName, candidate)
	}
	if isPolicyAsk && (!sharedGrantCanAsk(g.approvalPostureBound && g.approvalPosture.interactive, g.approvalPosture.unattended) || g.decisions == nil) {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := fmt.Sprintf("commandem: policy Ask for %q requires owner approval.", askNote)
		switch {
		case !g.approvalPostureBound:
			reason += " No live-owner approval posture was bound to this gate."
		case g.approvalPosture.unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "":
			reason += " This run is unattended; a fresh owner approval cannot be requested."
		case !g.approvalPosture.interactive:
			reason += " No interactive owner approval was armed for this gate."
		default:
			reason += " No live owner decision receiver is available."
		}
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Kind: "ask", Decision: "deny", Reason: reason,
			Cause: CauseAskRule, Causes: []string{CauseAskRule, CausePolicyUnavailable},
			Resolution: ResolutionOwnerGone, Eval: time.Since(t0)})
		return
	}
	if inactiveGrantReason != "" {
		askNote, isPolicyAsk = inactiveGrantReason, true
	}
	// Every reason this call is (or is not) prompted, most decisive first. The
	// first is the primary cause; all are journaled.
	var causes []string
	if isPolicyAsk {
		causes = append(causes, CauseAskRule)
	}
	if protectedControl {
		causes = append(causes, CauseGateControl)
	}
	if shell.Uncertain {
		causes = append(causes, CauseUnclassifiableShell)
	}
	if other {
		causes = append(causes, CauseUnknownTool)
	}
	if unscopedEdit {
		causes = append(causes, CauseUnscopedTarget)
	}
	modeCause := CauseModeDefault
	switch g.mode {
	case "bypassPermissions":
		modeCause = CauseModeFull
	case "acceptEdits":
		modeCause = CauseModeAcceptEdits
	}
	switch {
	case !isPolicyAsk && g.mode == "bypassPermissions" && !protectedControl:
		// Full access auto-approves ordinary calls. The recognized floor and
		// protected controls are handled before this branch; explicit policy
		// Ask still requires owner consent. A shell command the name guard
		// cannot classify is allowed too (owner rule: alert only on real
		// problems; the floor above already denied what it could recognize),
		// and the audit row names that cause so the allowance is disclosed.
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		primary, all := modeCause, append([]string{modeCause}, causes...)
		if shell.Uncertain {
			// causes[0] is unclassifiable_shell here: no policy Ask and no
			// protected control reached this branch.
			primary, all = CauseUnclassifiableShell, append(append([]string{}, causes...), modeCause)
		}
		disclosure := ""
		if nameResolved {
			disclosure = "Ran without a card (not in Ask mode): the command names a protected path but targets none"
			if len(nameDisclosures) > 0 {
				disclosure += "; " + strings.Join(nameDisclosures, "; ")
			}
		}
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow", Reason: disclosure,
			Cause: primary, Causes: all, Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	case g.approveAll && !shell.Uncertain && !protectedControl && !other && !unscopedEdit && !uncertainEdit &&
		approveAllEngineBlock(bashCommand(p.ToolName, p.ToolInput), antigravityApproveAllPaths(p), g.workingDir) == "":
		// Session approve-all (m-84150be4): the owner opted in for this
		// session. Unclassifiable shell, protected controls, unknown tools,
		// unscoped edits and the shared protected set still ask.
		recordApproval(evidence, "resolved", "allow", "policy", "session", "approve_all")
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow",
			Cause: "approve_all", Causes: append([]string{"approve_all"}, causes...), Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	case !isPolicyAsk && g.mode == "acceptEdits" && isEditShapedAntigravityTool(p.ToolName) && !uncertainEdit && !protectedControl:
		// Concrete mapped edits apply without a prompt; unresolved targets
		// and shell commands still require an explicit decision.
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		g.respond(conn, journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow",
			Cause: modeCause, Causes: append([]string{modeCause}, causes...), Resolution: ResolutionAuto, Eval: time.Since(t0)})
		return
	}
	if len(causes) == 0 {
		causes = []string{modeCause}
	}
	// prompted writes the journal row for a call that reached the owner (or
	// tried to); wait covers the time from the card to the outcome.
	evalDone := time.Since(t0)
	promptedAt := time.Now()

	preview := previewToolInput(p.ToolName, p.ToolInput)
	if shell.Uncertain {
		preview = "Shell execution cannot be classified by the name guard; review this call once. " + preview
	}
	if other {
		preview = antigravityOtherToolPreview(p)
	}
	if protectedControl {
		preview = "Protected Antigravity gate configuration or launch control; review this call once. " + preview
	}
	if uncertainEdit {
		preview = "Antigravity file target is missing, unresolvable or outside the workspace; review this call once. " + preview
	}
	diff := diffForTool(p.ToolName, p.ToolInput)
	allowPattern := ""
	if !oneCallOnly {
		allowPattern = suggestAllowPattern(p.ToolName, cmd)
		if g.workingDir != "" && len(actions) > 0 {
			allowPattern = sharedPattern(actions)
		}
	}
	elevNote, elevated := MatchElevatedTool(p.ToolName, cmd)
	card := ChatEvent{
		Event: "confirm", Ts: nowRFC(), ConfirmID: id, Tool: p.ToolName, ToolInput: preview,
		Diff: diff, Elevated: elevated, ElevatedNote: elevNote, Pattern: allowPattern,
		PolicyAsk: isPolicyAsk, PolicyAskNote: askNote,
	}
	promptCauses := causes
	if inactiveGrantReason != "" {
		promptCauses = append([]string{CauseSavedGrant}, causes[1:]...)
	}
	card = antigravityApprovalProvenance(card, promptCauses[0], g.incognito)
	card = journalPresentedApproval(card, journalRow{
		Project: g.project, Agent: "antigravity", Mode: g.mode, Kind: "gate",
		Cause: promptCauses[0], Causes: promptCauses, Preview: agyRawPreview(p), Eval: evalDone, Incognito: g.incognito,
	})
	entry := approvals.Entry{
		ID: id, Project: g.project, Tool: p.ToolName, Preview: preview, Diff: diff,
		Socket: g.sock, Pattern: allowPattern, Kind: "gate",
		ApprovalSource: card.ApprovalSource, ApprovalReason: card.ApprovalReason,
	}
	if g.incognito {
		entry.ArgsHash = HashToolArgs(preview)
		entry.Preview, entry.Diff, entry.Pattern = "", "", ""
		entry.Incognito = true
	}
	_ = approvals.Write(entry)
	defer approvals.Remove(id)

	g.emit(card)
	recordApproval(evidence, "presented", "", "provider", "", "chat")

	prompted := func(decision, reason, resolution, decider string) journalRow {
		return journalRow{ID: id, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: decision, Reason: reason,
			Cause: causes[0], Causes: causes, Prompted: true, Resolution: resolution, Decider: decider,
			ApprovalSource: card.ApprovalSource, ApprovalReason: card.ApprovalReason,
			Eval: evalDone, Wait: time.Since(promptedAt)}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			recordApproval(evidence, "resolved", "deny", "session_end", "", "provider")
			g.emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: id})
			g.respond(conn, prompted("deny", "commandem: chat ended before you decided", ResolutionChatEnded, ""))
			return
		case <-timer.C:
			recordApproval(evidence, "expired", "timeout", "timeout", "", "provider")
			g.emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: id})
			g.emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
				Text: fmt.Sprintf("permission prompt for %s timed out - denied", p.ToolName)})
			g.respond(conn, prompted("deny", "commandem: approval timed out", ResolutionTimeout, ""))
			return
		case d, ok := <-g.decisions:
			if !ok {
				recordApproval(evidence, "resolved", "deny", "provider", "", "provider")
				g.respond(conn, prompted("deny", "commandem: approval channel closed", ResolutionCancelled, ""))
				return
			}
			if d.ConfirmID != id {
				// A stale/mismatched reply (e.g. a decision for an already-
				// resolved or different request): ignore and keep waiting,
				// the same tolerance local/claude's gates already apply.
				g.emit(ChatEvent{Event: "notice", Ts: nowRFC(),
					Text: "Antigravity approval reply did not match the pending request; ignored."})
				continue
			}
			g.emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: id})
			if d.Decision != "allow" {
				recordApproval(evidence, "resolved", "deny", d.Source, d.Scope, "shared_registry")
				reason := d.Reason
				if reason == "" {
					reason = "commandem: denied"
				}
				g.respond(conn, prompted("deny", reason, ResolutionOwnerDecision, d.Source))
				return
			}
			if !g.journalOrDeny(conn, prompted("allow", "", ResolutionOwnerDecision, d.Source)) {
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				return
			}
			if !oneCallOnly && d.Scope != "" && len(actions) > 0 {
				scoped := generalizeCommandActions(actions, d.Pattern)
				if !(grantsRestricted(scoped) && d.Scope != "session") {
					if err := policy.AddGrant(g.project, g.conversation, "antigravity", d.Scope, scoped); err == nil {
						g.emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
							Text: "Permission saved (" + d.Scope + "): " + sharedPattern(scoped)})
					}
				}
			}
			recordApproval(evidence, "resolved", "allow", d.Source, d.Scope, "shared_registry")
			writeDecision(conn, permDecision{Decision: "allow"})
			return
		}
	}
}

// antigravityApprovalCommand builds the single-turn agy invocation for an
// approval-active turn: ALWAYS --dangerously-skip-permissions (never
// --sandbox) -- requirement held end to end: this flag is reachable ONLY
// from this function and ONLY alongside the hook already installed +
// COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK set below, never on its own.
func antigravityApprovalCommand(ctx context.Context, opts ChatOpts, resumeID, prompt, sock string) *exec.Cmd {
	args := []string{"--output-format", "stream-json", "--disable-slash-commands", "--dangerously-skip-permissions"}
	if resumeID != "" {
		args = append(args, "--conversation", resumeID)
	} else {
		// See antigravityAgent.Command's identical rationale: print mode
		// otherwise opens Antigravity's global scratch project even though
		// the process cwd is the registered repository.
		args = append(args, "--new-project")
	}
	if opts.Model != "" && opts.Model != "default" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" && opts.Effort != "default" {
		args = append(args, "--effort", opts.Effort)
	}
	// Tab Persona: --agent applies only on conversation creation
	// (personadelivery_antigravity.go); empty on a resume.
	args = append(args, opts.personaArgs...)
	args = antigravityPrintArgs(args, prompt)
	cmd := antigravitybin.CommandAt(ctx, opts.AgentHome, args...)
	cmd.Dir = opts.WorkingDir
	env := os.Environ()
	if opts.AgentHome != "" {
		env = cmd.Environ()
	}
	cmd.Env = append(childenv.WithoutServerTokens(env), antigravityApprovalSockEnv+"="+sock)
	return confineAntigravityCommand(ctx, cmd)
}

// runAntigravityApprovalTurn is the antigravity analog of
// runCodexApprovalTurn/runGeminiApprovalTurn/runLocalToolTurn: install the
// hook, stand up this turn's gate, spawn agy under --dangerously-skip-
// permissions bound to that gate's socket, and stream its output through
// the SAME runResumePerTurnCmd loop the plain (non-approval) antigravity
// path uses -- only the command + env differ from that plain path.
func runAntigravityApprovalTurn(ctx context.Context, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	agent := &antigravityAgent{}
	disc, unconfined, err := selectAntigravitySpawnPosture(opts, nil, sandbox.Available())
	if err != nil {
		return "", fmt.Errorf("antigravity sandbox posture: %w", err)
	}
	if !unconfined {
		confined, cleanup, err := prepareAntigravitySeatbelt(ctx, opts.AgentHome, opts.WorkingDir, opts.Mode)
		if err != nil {
			return "", fmt.Errorf("antigravity interactive seatbelt: %w", err)
		}
		defer cleanup()
		ctx = confined
		if sb, ok := ctx.Value(antigravitySeatbeltKey{}).(antigravitySeatbelt); ok {
			disc.WritableRoots = append([]string(nil), sb.writable...)
		}
	}
	fmt.Fprintln(os.Stderr, disc.Notice())

	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("antigravity approval hook: resolve commandem binary: %w", err)
	}
	if _, err := InstallAntigravityHook(opts.WorkingDir, exe); err != nil {
		// Never bypass without the hook: an install failure must fail the
		// turn rather than silently fall back to an unguarded
		// --dangerously-skip-permissions spawn.
		return "", fmt.Errorf("antigravity approval hook install: %w", err)
	}

	gate, err := newAntigravityApprovalGate(opts, emit)
	if err != nil {
		return "", fmt.Errorf("antigravity approval gate: %w", err)
	}
	defer gate.close()
	gateCtx, cancelGate := context.WithCancel(ctx)
	defer cancelGate()
	go gate.serve(gateCtx)

	cmd := antigravityApprovalCommand(ctx, opts, resumeID, text, gate.sock)
	return runAntigravityTurnCmd(ctx, opts, agent, cmd, resumeID, emit)
}

// antigravityPlanGateEnv marks a plan-mode turn for the hook subcommand. The
// plan gate never prompts, so unlike an unattended approval turn it is safe to
// consult even when COMMANDEM_AGENT_RUN=1.
const antigravityPlanGateEnv = "COMMANDEM_ANTIGRAVITY_PLAN_GATE"

// antigravityPlanStatusFlags are the only arguments accepted after
// `git status` in plan mode: output-shaping flags with no path, config or
// execution effect.
var antigravityPlanStatusFlags = map[string]bool{
	"-s": true, "-b": true, "-sb": true, "-z": true, "--short": true, "--branch": true,
	"--long": true, "--porcelain": true, "--porcelain=v1": true, "--porcelain=v2": true,
}

// antigravityPlanReadOnlyShell is deliberately STRICTER than the shared
// shell analysis, which strips env assignments and wrappers (env, command,
// exec, nohup, sudo) to find the real command. Stripping is right for the
// hard-floor name check but wrong for "is this read-only": an env prefix such
// as GIT_CONFIG_COUNT/KEY/VALUE or GIT_CONFIG_PARAMETERS makes `git status`
// execute an arbitrary fsmonitor command. So this inspects the RAW tokens:
// every segment must literally begin with `git` (no path, assignment or
// wrapper) followed by `status` and allowlisted flags only (no -c, -C,
// --config-env, --git-dir, --exec-path), or be `command -v|-V <name>`.
// Any redirect, uncertainty or other shape is not read-only. `cd` is not
// accepted: it would let `git status` read another repository's config.
func antigravityPlanReadOnlyShell(cmd string) bool {
	segments, uncertain := antigravityShellWords(cmd, false)
	if uncertain || len(segments) == 0 {
		return false
	}
	for _, words := range segments {
		if len(words) == 0 {
			return false
		}
		for _, w := range words {
			if antigravityRedirect(w) {
				return false
			}
		}
		switch {
		case words[0] == "git" && len(words) >= 2 && words[1] == "status":
			for _, w := range words[2:] {
				if !antigravityPlanStatusFlags[w] {
					return false
				}
			}
		case words[0] == "command" && len(words) == 3 && (words[1] == "-v" || words[1] == "-V") && antigravityPlainCommand(words[2]):
		default:
			return false
		}
	}
	return true
}

// antigravityTouchesHookConfig reports a call aimed at the hook config that
// arms this gate (.agents/hooks.json): an edit-shaped tool whose target
// resolves to it, or any shell command naming it. It is denied in every mode
// with no card: rewriting it would disarm the gate for later turns.
func antigravityTouchesHookConfig(root string, p hookPayload) bool {
	if isEditShapedAntigravityTool(p.ToolName) {
		target := toolFilePath(p.ToolName, p.ToolInput)
		if strings.TrimSpace(target) == "" {
			return false
		}
		if antigravityHooksConfigPath(root, target) {
			return true
		}
		return strings.HasSuffix(filepath.ToSlash(target), ".agents/hooks.json")
	}
	if p.ToolName == "Bash" {
		cmd := bashCommand(p.ToolName, p.ToolInput)
		if strings.Contains(cmd, "hooks.json") {
			return true
		}
		// Tokenized view catches spellings split by line continuations.
		for _, words := range antigravityAnalyzeShell(cmd).Commands {
			for _, w := range words {
				if strings.Contains(w, "hooks.json") {
					return true
				}
			}
		}
	}
	return false
}

var antigravityQualificationCat = regexp.MustCompile(`^cat (/[A-Za-z0-9._/-]+)$`)

// The gate checks the explicit target independently of agy's working folder.
// The qualification runner freezes fleet and notes at the OS layer so a
// provider cannot replace an admitted file between this check and its read.
func antigravityQualificationFixture(root, name string) bool {
	if name == "" || filepath.Clean(name) != name {
		return false
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	relative, err := filepath.Rel(root, name)
	if err != nil || (!strings.HasPrefix(relative, "fleet/") && !strings.HasPrefix(relative, "notes/")) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil || resolved != name {
		return false
	}
	info, err := os.Stat(resolved)
	return err == nil && info.Mode().IsRegular()
}

// planDecide answers one hook request for a plan-mode turn: read-only tools
// and read-only shell pass; every other call (all file writes and edits, any
// shell command not classified read-only, unrecognized or state-changing
// tools) is denied with a plan-mode reason.
func (g *antigravityApprovalGate) planDecide(conn net.Conn, p hookPayload, t0 time.Time) {
	if p.ToolName == "Bash" {
		command := bashCommand(p.ToolName, p.ToolInput)
		fixture := antigravityQualificationCat.FindStringSubmatch(command)
		if antigravityPlanReadOnlyShell(command) || (g.planFixtureRoot != "" && fixture != nil &&
			antigravityQualificationFixture(g.planFixtureRoot, fixture[1])) {
			g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "allow",
				Cause: CauseModePlan, Resolution: ResolutionAuto, Eval: time.Since(t0)})
			return
		}
	}
	reason := "commandem: plan mode is read-only; " + p.ToolName + " is not permitted (switch to Default or Accept edits to change files)"
	g.respond(conn, journalRow{ID: p.ToolUseID, Tool: p.ToolName, Preview: agyRawPreview(p), Decision: "deny", Reason: reason,
		Cause: CauseModePlan, Resolution: ResolutionAuto, Eval: time.Since(t0)})
}

// runAntigravityPlanTurn enforces Plan for Antigravity with Commandem's own
// gate, for watched, unwatched and unattended callers alike. The hook is
// installed and the turn's socket bound exactly like the approval turn, but
// agy keeps its native --sandbox (never --dangerously-skip-permissions), so a
// native hook failure leaves headless auto-deny in place rather than a bypass.
func runAntigravityPlanTurn(ctx context.Context, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	agent := &antigravityAgent{}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("antigravity plan gate: resolve commandem binary: %w", err)
	}
	if _, err := InstallAntigravityHook(opts.WorkingDir, exe); err != nil {
		return "", fmt.Errorf("antigravity plan gate hook install: %w", err)
	}
	opts.Mode = "plan"
	turnCtx, stopTurn := context.WithCancelCause(ctx)
	defer stopTurn(nil)
	var emitMu sync.Mutex
	var stopped bool
	var gate *antigravityApprovalGate
	stopProhibited := func(event ChatEvent) {
		emitMu.Lock()
		defer emitMu.Unlock()
		if stopped {
			return
		}
		stopped = true
		reason := "antigravity: prohibited tool attempt in Plan mode"
		if err := gate.journal(journalRow{ID: event.ToolID, Tool: event.Tool, Decision: "deny",
			Reason: reason, Cause: CauseModePlan, Resolution: ResolutionAuto}); err != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: antigravityJournalRefusal})
			reason += "; approval journal write failed"
		}
		emit(event)
		stopTurn(errors.New(reason))
	}
	emitPlan := func(event ChatEvent) {
		if (event.Event == "tool_attempt" || event.Event == "tool") && antigravityProhibitedPlanTool(event.Tool) {
			event.Event = "tool_attempt"
			stopProhibited(event)
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if !stopped {
			emit(event)
		}
	}
	gate, err = newAntigravityApprovalGate(opts, emitPlan)
	if err != nil {
		return "", fmt.Errorf("antigravity plan gate: %w", err)
	}
	defer gate.close()
	gate.stopProhibited = stopProhibited
	gateCtx, cancelGate := context.WithCancel(turnCtx)
	defer cancelGate()
	go gate.serve(gateCtx)

	cmd := agent.commandAt(turnCtx, opts.AgentHome, opts.WorkingDir, resumeID, text, opts.Model, "plan", opts.Effort)
	if len(opts.personaArgs) > 0 {
		cmd.Args = insertBeforePrompt(cmd.Args, opts.personaArgs)
	}
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	env = append(env, antigravityApprovalSockEnv+"="+gate.sock, antigravityPlanGateEnv+"=1")
	if opts.Unattended {
		env = append(env, "COMMANDEM_AGENT_RUN=1", policy.PinnedEnvironment(), policy.PinnedProjectEnvironment())
	}
	cmd.Env = childenv.WithoutServerTokens(withEnvVar(env, antigravityPlanFixtureRootEnv, ""))
	sid, err := runAntigravityTurnCmd(turnCtx, opts, agent, cmd, resumeID, emitPlan)
	if cause := context.Cause(turnCtx); cause != nil && ctx.Err() == nil {
		return sid, cause
	}
	return sid, err
}

// antigravityApproveAllPaths lists the file target of an edit-shaped call for
// the approve-all protected-set check; shell calls have none.
func antigravityApproveAllPaths(p hookPayload) []string {
	if path := toolFilePath(p.ToolName, p.ToolInput); path != "" {
		return []string{path}
	}
	return nil
}
