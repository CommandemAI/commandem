package agents

// Antigravity (agy) live approval gate.
//
// Mechanism, proven against the installed agy 1.4.7 CLI (see
// antigravity-hooks-probe-20261027, antigravity-hooks-canary-20261027,
// antigravity-hooks-canary-20261027-followup-bypass): unlike claude/codex/
// gemini, agy has no bidirectional RPC transport an in-process gate can
// speak directly. Its ONLY documented approval-answering surface is
// `.agents/hooks.json`'s PreToolUse hook -- a SEPARATE, short-lived
// `commandem __agy-permission-hook` process agy itself spawns once
// per matched tool call, synchronously, BLOCKING its own agent loop until
// that process prints a decision on stdout and exits 0 (verified: a hook
// that exits nonzero, prints malformed JSON, or times out BLOCKS the tool --
// fail-closed by the vendor's own contract, not something Commandem has to
// enforce itself).
//
// So this gate is architecturally the ORIGINAL claude chatperm.go pattern
// (a per-turn owner-only unix socket a hook subprocess dials), not the
// codex/gemini ACP/app-server pattern -- and it deliberately REUSES
// chatperm.go's wire types (hookPayload, permDecision, writeDecision) and
// its shared grant/policy primitives (sharedActions, sharedDenied,
// policy.GrantsAllow/AddGrant, MatchElevatedTool, MatchFloorTool,
// suggestAllowPattern, previewToolInput, diffForTool, the approvals
// registry, the approval evidence ledger) rather than forking them. Only the
// per-request control flow below is new, and it is deliberately SMALLER than
// permGate.handle(): no autonomy-tier bypass semantics, no floor-override
// arming, no elevated-web lift -- none of those were designed for this
// surface in this iteration, so the safest available behavior (hard floor
// always denies; nothing auto-approves outward calls) is what ships.
//
// Markers + scoping (fail-closed, requirement carried end to end): the hook
// subcommand (cmd/commandem/antigravityhook.go) acts ONLY when
// COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK is present in ITS OWN environment --
// inherited from the agy process this gate spawned (proven: the hook
// process inherits env vars set on the agy process). Absent, it no-ops
// "allow": that agy process was never started with --dangerously-skip-
// permissions by Commandem in that case (a manual owner session, or a
// hooks.json left installed from an earlier chat), so agy's OWN native
// permission layer still gates the call exactly as the canary's turn6
// showed (hook "allow" + sandboxed native permission still denied it
// headless). COMMANDEM_AGENT_RUN=1 (the EXISTING unattended-run marker;
// capUnattendedModeFor never lets an unattended turn reach
// --dangerously-skip-permissions in the first place) is a defensive second
// check: if it is EVER present alongside our socket var, the hook denies
// outright rather than present a card nobody can answer.

import (
	"bufio"
	"context"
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

	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// antigravityApprovalSockEnv is the env var naming this turn's gate socket,
// read by the hook subcommand (never by agy itself -- it only inherits and
// passes the env through to the hook process it spawns).
const antigravityApprovalSockEnv = "COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK"

// AntigravityApprovalEnabled requires a watching client (mirrors
// LocalToolEnabled's shape). Plan keeps its native planning-instruction
// posture (no hook, no --dangerously-skip-permissions -- Antigravity's own
// docs already disclose Plan is an instruction, not a read-only boundary,
// and this gate does not change that). An unattended run never reaches this
// gate: capUnattendedModeFor caps "bypassPermissions" down to "acceptEdits"
// for any unattended turn before this function is even consulted, so
// --dangerously-skip-permissions (and therefore this gate) is never reached
// without a live human watching the chat pane.
func AntigravityApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan"
}

// antigravityApprovalGate is the per-turn socket a hook subprocess dials.
// One gate per turn (created fresh in runAntigravityApprovalTurn), so its
// decisions channel is exclusively owned for the gate's lifetime -- nothing
// else reads opts.approvalDecisions concurrently with it.
type antigravityApprovalGate struct {
	dir, sock                          string
	ln                                 net.Listener
	project, workingDir, account, mode string
	conversation                       string
	incognito                          bool
	timeout                            time.Duration
	decisions                          <-chan decisionLine
	emit                               func(ChatEvent)

	// mu serializes one hook request at a time. Not load-bearing for
	// correctness (agy's own contract already blocks its loop on the hook,
	// so only one request is ever truly concurrent) -- defense in depth
	// against a future agy release relaxing that.
	mu sync.Mutex
}

func newAntigravityApprovalGate(opts ChatOpts, emit func(ChatEvent)) (*antigravityApprovalGate, error) {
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
		mode: opts.Mode, conversation: opts.approvalConversation, incognito: opts.Incognito,
		timeout: opts.approvalTimeout, decisions: opts.approvalDecisions, emit: emit,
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
	conn.SetDeadline(time.Now().Add(timeout + 30*time.Second))

	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var p hookPayload
	if json.Unmarshal(line, &p) != nil || p.ToolName == "" {
		g.deny(conn, "unknown", "commandem: unreadable antigravity permission request")
		return
	}
	if !antigravityWorkspaceMatches(p.Cwd, g.workingDir) {
		g.deny(conn, p.ToolName, "commandem: workspace mismatch; refusing to approve a tool call for a different project")
		return
	}

	// Allowlisted read-only tools (MapAntigravityToolCall -> "Read") pass
	// without a card or an audit row. This is the ONLY tool class that does;
	// everything else falls through to the floor, deny rules, grants and mode.
	if p.ToolName == "Read" {
		writeDecision(conn, permDecision{Decision: "allow"})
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
	recordApproval(evidence, "requested", "", "provider", "", "provider")

	// A shared permission never lifts the floor. Check before any grant lookup.
	shell := antigravityShellAnalysis{}
	if p.ToolName == "Bash" {
		shell = antigravityAnalyzeShell(cmd)
	}
	_, isFloor := MatchFloorTool(p.ToolName, cmd)
	for _, words := range shell.Commands {
		if _, matched := MatchFloorTool("Bash", strings.Join(words, " ")); matched {
			isFloor = true
		}
	}
	if isFloor {
		// No override-arming mechanism is wired for Antigravity approvals in
		// this design: the hard guardrail floor is NEVER lifted here, unlike
		// claude's chat (--allow-override) which has an explicit, logged,
		// per-call human arm. Deny outright, no card -- there is nothing a
		// card could offer that this gate would honor.
		reason := "commandem: hard-guardrail command; Antigravity approvals have no override arm"
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		appendAudit(auditEntry{Project: g.project, Tool: p.ToolName, Preview: cmd, Kind: "override", Decision: "deny", Reason: reason})
		g.deny(conn, p.ToolName, reason)
		return
	}

	// An unresolved file target is one-call-only in acceptEdits. Classify
	// before deriving actions so descriptive or blank targets cannot reuse
	// or create a shared file grant.
	uncertainEdit := g.mode == "acceptEdits" && isEditShapedAntigravityTool(p.ToolName) && !antigravityEditTargetWithinWorkspace(g.workingDir, p)
	// An unrecognised or state-changing tool (antigravity:<name>) never
	// reuses or creates a shared grant either: there is no stable resource to
	// scope one to, so each call is its own decision.
	other := strings.HasPrefix(p.ToolName, antigravityOtherToolPrefix)
	protectedControl := antigravityProtectedControlCall(g.workingDir, p, shell)
	oneCallOnly := uncertainEdit || other || shell.Uncertain || protectedControl
	var actions []policy.GrantAction
	if !oneCallOnly {
		actions = sharedActions(g.workingDir, p)
	}
	if g.workingDir != "" {
		if sharedDenied(g.workingDir, append(actions, policy.GrantAction{Kind: "command", Resource: cmd})) {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			g.deny(conn, p.ToolName, "Explicit project/global deny rule")
			return
		}
		if !oneCallOnly {
			if allowed, allowErr := policy.GrantsAllow(g.project, g.conversation, actions, grantsRestricted(actions)); allowErr == nil && allowed {
				recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				writeDecision(conn, permDecision{Decision: "allow", Reason: "Matching shared permission"})
				return
			}
		}
	}

	switch {
	case g.mode == "bypassPermissions" && !shell.Uncertain && !protectedControl:
		// Preserves the pre-existing "Full access: every tool is
		// auto-approved" promise -- minus the hard floor, which this gate
		// never lifts (handled above). A strict safety IMPROVEMENT over the
		// prior native-only bypass (which had no floor concept at all),
		// disclosed in the chat notice.
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "allow"})
		return
	case g.mode == "acceptEdits" && isEditShapedAntigravityTool(p.ToolName) && !uncertainEdit && !protectedControl:
		// Concrete mapped edits apply without a prompt; unresolved targets
		// and shell commands still require an explicit decision.
		recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
		writeDecision(conn, permDecision{Decision: "allow"})
		return
	}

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
	entry := approvals.Entry{
		ID: id, Project: g.project, Tool: p.ToolName, Preview: preview, Diff: diff,
		Socket: g.sock, Pattern: allowPattern, Kind: "gate",
	}
	if g.incognito {
		entry.ArgsHash = HashToolArgs(preview)
		entry.Preview, entry.Diff, entry.Pattern = "", "", ""
		entry.Incognito = true
	}
	_ = approvals.Write(entry)
	defer approvals.Remove(id)

	elevNote, elevated := MatchElevatedTool(p.ToolName, cmd)
	g.emit(ChatEvent{
		Event: "confirm", Ts: nowRFC(), ConfirmID: id, Tool: p.ToolName, ToolInput: preview,
		Diff: diff, Elevated: elevated, ElevatedNote: elevNote, Pattern: allowPattern,
	})
	recordApproval(evidence, "presented", "", "provider", "", "chat")

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			recordApproval(evidence, "resolved", "deny", "session_end", "", "provider")
			g.emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: id})
			g.deny(conn, p.ToolName, "commandem: chat ended before you decided")
			return
		case <-timer.C:
			recordApproval(evidence, "expired", "timeout", "timeout", "", "provider")
			g.emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: id})
			g.emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
				Text: fmt.Sprintf("permission prompt for %s timed out - denied", p.ToolName)})
			g.deny(conn, p.ToolName, "commandem: approval timed out")
			return
		case d, ok := <-g.decisions:
			if !ok {
				recordApproval(evidence, "resolved", "deny", "provider", "", "provider")
				g.deny(conn, p.ToolName, "commandem: approval channel closed")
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
				g.deny(conn, p.ToolName, reason)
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
	args = append(args, "-p", prompt)
	cmd := antigravitybin.Command(ctx, args...)
	cmd.Dir = opts.WorkingDir
	cmd.Env = append(os.Environ(), antigravityApprovalSockEnv+"="+sock)
	return cmd
}

// runAntigravityApprovalTurn is the antigravity analog of
// runCodexApprovalTurn/runGeminiApprovalTurn/runLocalToolTurn: install the
// hook, stand up this turn's gate, spawn agy under --dangerously-skip-
// permissions bound to that gate's socket, and stream its output through
// the SAME runResumePerTurnCmd loop the plain (non-approval) antigravity
// path uses -- only the command + env differ from that plain path.
func runAntigravityApprovalTurn(ctx context.Context, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	agent := &antigravityAgent{}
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
	return runResumePerTurnCmd(ctx, agent, cmd, resumeID, emit)
}
