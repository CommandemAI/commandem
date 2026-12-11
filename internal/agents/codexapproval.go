package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/worktree"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/codextier"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/mcpelicitation"
	"github.com/CommandemAI/commandem/internal/policy"
)

// CodexApprovalEnabled requires a watching client. Plan retains its
// noninteractive semantics; unattended runs never gain a gate.
//
// CORRECTED 2026-10-13 (owner report: "mid-turn steering isn't working for
// codex"). AutonomyFull used to be excluded here alongside AutonomyStandard,
// on the theory that "explicit full auto retains noninteractive semantics"
// -- true for Standard (which has no scoped auto-approve path at all and
// must stay on the plain unwatched exec transport to avoid a wave of new
// prompts), but WRONG for Full: this same boolean also gates the watched
// app-server transport selection (runAgentTurnPreflighted) AND the
// ActiveSteering capability (agentproxy.go's `steering` flag), which have
// nothing to do with whether a card is ever shown. Reproduced live (isolated
// throwaway project, zero cost -- hello fires before any codex spawn):
// mode=bypassPermissions + COMMANDEM_CHAT_AUTONOMY=full -> hello capabilities
// ["interrupt"] only; the identical invocation with autonomy=guarded, or
// with mode=default, -> ["interrupt","approvals","steer"]. The owner's real
// app state (commandem.chatAutonomy=full, a single GLOBAL UserDefaults key
// applying to every project) hits this on every codex chat. Fix: admit
// AutonomyFull into the watched transport too (unlike Standard, Full already
// has a scoped "auto-approve, no card, ever" contract -- see autonomy.go's
// doc comment and codexGuardedAllows' new fullAuto branch -- so turning the
// transport on does not add a single new prompt; it only adds steering).
//
// CAVEAT CLOSED 2026-10-13 (Opus audit of this same commit): the "zero new
// prompts" claim above was true of codexGuardedAllows' OWN logic but not yet
// of its two callers -- an out-of-project command/file left actions empty
// and a GrantRoot file change was declined before codexGuardedAllows was
// ever reached, so Full DID gain new cards (and silently lost out-of-
// workspace edits the prior unsandboxed exec transport allowed). Fixed in
// codexguarded.go (codexFullAuto, the len(actions)==0 exemption) and
// codexapproval.go (the GrantRoot decline now falls through for fullAuto);
// see TestCodexApprovalFullAutoAcceptsOutOfProjectCommandWithoutACard /
// ...GrantRootFileChangeWithoutACard for the closing evidence. The claim
// above is accurate again as of that fix, not before it.
//
// 2026-12-09: CodexApprovalEnabled is the CARDS AND STEERING capability and
// refuses an Unattended launch (as MuseApprovalEnabled does). Transport
// routing is codexWatchedTransport, which still sends an unattended Full
// turn through the watched app-server: that is where the owner's deny rules
// are enforced (the exec transport enforces none). With no owner attached,
// a request that would need a card has no one to answer it and is refused
// (no decision channel; the turn's approval timeout declines it).
func CodexApprovalEnabled(opts ChatOpts) bool {
	return codexWatchedTransport(opts) && !opts.Unattended
}

// codexWatchedTransport reports whether a Codex turn runs on the watched
// app-server transport (deny rules enforced in the request handler).
func codexWatchedTransport(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan" &&
		(opts.Mode != "bypassPermissions" || opts.Autonomy.isBypassTier() || opts.Autonomy == AutonomyFull)
}

// codexSandboxLift is the ONE place both Codex transports read the owner's
// explicit unsandboxed setting ([claude_sandbox] mode = "off" in the global
// policy.toml, the engine-wide lift floor.Prepare honors). An unattended
// launch never honors it: nothing lifts silently in an unattended run.
func codexSandboxLift(workingDir string, unattended bool) (policy.ClaudeSandbox, bool) {
	s := policy.SnapshotClaudeSandbox(workingDir)
	return s, !unattended && s.Lifted()
}

// Codex's untrusted policy routes more commands through the watched gate.
// The native sandbox remains in charge, including Codex's own trusted set.
func codexNeedsCommandApproval(eff policy.Effective) bool {
	if eff.ApprovalSourceError() != nil {
		return true
	}
	explicit := explicitPolicyView(eff)
	for _, rules := range [][]policy.Rule{explicit.Allow, explicit.Ask, explicit.Deny} {
		for _, rule := range rules {
			if strings.HasPrefix(rule.Entry, "Bash(") {
				return true
			}
		}
	}
	return false
}

type codexRPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}
type codexFileChange struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

type codexApprovalItem struct {
	codexChildActivity
	ID               string            `json:"id"`
	Type             string            `json:"type"`
	Text             string            `json:"text"`
	Command          string            `json:"command"`
	Cwd              string            `json:"cwd"`
	Status           string            `json:"status"`
	AggregatedOutput string            `json:"aggregatedOutput"`
	ExitCode         *int              `json:"exitCode"`
	Changes          []codexFileChange `json:"changes"`
	Summary          []string          `json:"summary"`
}
type codexPendingApproval struct {
	actions           []policy.GrantAction
	rpcID             json.RawMessage
	card              ChatEvent
	expires           time.Time
	elicitationPaused bool
	evidence          *interactionevents.ApprovalLifecycle
	presented         bool
	replied           bool // a successful response or provider resolution must not receive a second reply
}
type codexStderr struct {
	mu   sync.Mutex
	data []byte
}

func (w *codexStderr) snapshot() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.data...)
}

func (w *codexStderr) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	if left := 16384 - len(w.data); left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		w.data = append(w.data, p...)
	}
	return n, nil
}

// Each watched turn owns its app-server process. The thread persists in Codex;
// stdin remains available for request responses while generation is in flight.
func runCodexApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent), images ...[]byte) (sid string, retErr error) {
	sid = resume
	if compact := opts.codexCompaction; compact != nil {
		publish := emit
		emit = func(event ChatEvent) {
			if event.Event == "tool" || event.Event == "tool_result" {
				compact.tracker.Observe(event)
			}
			publish(event)
		}
	}
	// Mirrors chat.go's COMMANDEM_CHAT_TIMING instrumentation for Claude's
	// resume-per-turn path (Mission 663): the watched Codex app-server turn
	// has no equivalent phase visibility, so a cross-agent steering/resume
	// latency comparison had no Codex-side numbers to compare against.
	timing := os.Getenv("COMMANDEM_CHAT_TIMING") == "1"
	turnStart := time.Now()
	tlog := func(phase string) {
		if !timing {
			return
		}
		fmt.Fprintf(os.Stderr,
			"commandem-codex-timing: %6dms  %s\n",
			time.Since(turnStart).Milliseconds(), phase)
	}
	tlog("entered runCodexApprovalTurn")
	cmd := codexbin.CommandAt(ctx, opts.AgentHome, "app-server", "--listen", "stdio://")
	cmd.Dir = opts.WorkingDir
	if verr := safegit.VerifyDir(opts.WorkingDir); verr != nil {
		return "", fmt.Errorf("refusing to start a turn: %w", verr)
	}
	applyRunID(cmd, ctx)
	reapProcessGroup(cmd)
	var stderr codexStderr
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return sid, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return sid, err
	}
	prepareProviderChild(ctx, cmd, "codex", opts.Unattended)
	if err = startReapedProcess(ctx, cmd); err != nil {
		return sid, err
	}
	tlog("app-server spawned")
	defer func() {
		_ = stdin.Close()
		_ = cmd.Cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		var backlogLimit *codexRPCBacklogLimitError
		if retErr != nil && len(stderr.data) > 0 && !errors.As(retErr, &backlogLimit) {
			retErr = fmt.Errorf("%w (%s)", retErr, oneLineTrunc(string(stderr.data), 500))
		}
	}()
	incoming := make(chan codexRPC, 16)
	readErr := make(chan error, 1)
	readCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		readFailure := error(io.EOF)
		defer func() { readErr <- readFailure; close(incoming) }()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 16*1024*1024)
		for sc.Scan() {
			var msg codexRPC
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				readFailure = fmt.Errorf("invalid Codex app-server JSON: %w", err)
				return
			}
			select {
			case incoming <- msg:
			case <-readCtx.Done():
				return
			}
		}
		err := sc.Err()
		if err == nil {
			err = io.EOF
		}
		readFailure = err
	}()
	enc := json.NewEncoder(stdin)
	var backlog []codexRPC
	nextID := 0
	rpc := func(method string, params any) (json.RawMessage, error) {
		nextID++
		id := fmt.Sprintf("commandem-%d", nextID)
		encodedID, _ := json.Marshal(id)
		if err := enc.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return nil, err
		}
		timeout := time.NewTimer(20 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timeout.C:
				return nil, fmt.Errorf("Codex %s timed out", method)
			case msg, ok := <-incoming:
				if !ok {
					return nil, fmt.Errorf("Codex app-server disconnected during %s: %w", method, <-readErr)
				}
				if msg.Method == "" && string(msg.ID) == string(encodedID) {
					if msg.Error != nil {
						// A matching error plus a non-null start result contradicts
						// rejection. Do not manufacture unadmitted-input evidence.
						// Scope this boundary to the watched start RPC; steering's
						// existing rejection/ambiguity predicate is unchanged.
						result := strings.TrimSpace(string(msg.Result))
						if method == "turn/start" && result != "" && result != "null" {
							return nil, fmt.Errorf("Codex turn/start returned contradictory result and error")
						}
						return nil, &codexRPCRejection{message: fmt.Sprintf("Codex %s: %s", method, msg.Error.Message)}
					}
					return msg.Result, nil
				}
				backlogBytes := len(msg.Params) + len(msg.Result)
				for _, old := range backlog {
					backlogBytes += len(old.Params) + len(old.Result)
				}
				if len(backlog) >= codexRPCBacklogEvents || backlogBytes > codexRPCBacklogBytes {
					return nil, &codexRPCBacklogLimitError{method: method, proposedCount: len(backlog) + 1, proposedBytes: backlogBytes}
				}
				backlog = append(backlog, msg)
			}
		}
	}
	if _, err = rpc("initialize", map[string]any{"clientInfo": map[string]string{"name": "commandem", "version": "1"}, "capabilities": map[string]bool{"experimentalApi": true, "mcpServerOpenaiFormElicitation": true}}); err != nil {
		return sid, err
	}
	tlog("initialize ack")
	if err = enc.Encode(map[string]any{"method": "initialized"}); err != nil {
		return sid, err
	}
	// Full autonomy runs codex UNSANDBOXED, exactly as the pre-16f77165 exec
	// transport did (-s danger-full-access). 16f77165 moved Full onto this
	// watched transport for steering but kept workspace-write, so commands
	// that need no approval at all (ps, network, writes outside the project)
	// failed inside codex's own seatbelt with EPERM; codex never asks before
	// such a failure, so no auto-accept could reach it (owner report
	// 2026-10-13, "still getting bash failures", `zsh:1: operation not
	// permitted: ps` after the 878496b9 fix). Every other tier keeps the
	// sandbox.
	//
	// Removing the sandbox alone would also remove the approval callbacks:
	// with on-request, an unsandboxed codex never needs to ask, so the
	// owner's explicit deny rules (sharedDenied, checked in the request
	// handlers) would stop being enforced (Codex review). So Full also asks
	// "untrusted": codex routes every command outside its own known-safe set
	// through the request handler, which under fullAuto accepts with no card
	// and still declines a deny-rule match.
	approvalPolicy, threadSandbox := "on-request", "workspace-write"
	var turnSandbox map[string]any
	//
	// SUPERSEDED 2026-12-05 (owner decision: sandbox in every mode, Full
	// included; unsandboxed only through an explicit setting, disclosed).
	// Full now keeps workspace-write and still asks "untrusted"; only the
	// explicit lift ([claude_sandbox] mode = "off" in the global policy.toml,
	// the same engine-wide setting floor.Prepare honors) starts Codex with
	// danger-full-access. Either way Full discloses its sandbox at spawn.
	var fullLift policy.ClaudeSandbox
	fullLifted := false
	if codexFullAuto(opts) {
		approvalPolicy = "untrusted"
		fullLift, fullLifted = codexSandboxLift(opts.WorkingDir, opts.Unattended)
	}
	turnSandbox, laneNote := codexTurnSandbox(opts.WorkingDir, fullLifted)
	if fullLifted {
		threadSandbox = "danger-full-access"
	} else {
		confineCodexThread(opts)
	}
	// Tab Persona (personadelivery_codex.go). Persona turns use the stricter
	// "untrusted" policy: under on-request a write inside the sandbox ran with
	// no approval request (live check, spike 1a), so a persona's command
	// allow-list would never see it.
	persona := PersonaDeliveryFor("codex", personaRouteFor("codex", opts, sid), opts.Persona)
	if persona.ApprovalPolicy != "" {
		approvalPolicy = persona.ApprovalPolicy
	}
	if approvalPolicy == "on-request" && codexNeedsCommandApproval(effectiveChatSessionPolicy(ctx, opts.WorkingDir)) {
		approvalPolicy = "untrusted"
	}
	params := map[string]any{"cwd": opts.WorkingDir, "approvalPolicy": approvalPolicy, "approvalsReviewer": "user", "sandbox": threadSandbox}
	if opts.Model != "" && opts.Model != "default" {
		params["model"] = opts.Model
	}
	if merged := codextier.MergeConfig(persona.ThreadConfig, opts.Account); merged != nil {
		// Tool limits ride thread/start AND thread/resume (verified on both).
		// service_tier is the per-account override, on the same config object.
		params["config"] = merged
	}
	method := "thread/start"
	if sid != "" {
		method = "thread/resume"
		params["threadId"] = sid
		params["excludeTurns"] = true
	} else if persona.DeveloperInstructions != "" {
		// Only a NEW thread takes developerInstructions; thread/resume ignores it.
		params["developerInstructions"] = persona.DeveloperInstructions
	}
	newThread := sid == ""
	result, err := rpc(method, params)
	if err != nil {
		return sid, err
	}
	var thread struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		// Model is read when the server reports it; absent leaves the
		// receipt's model as the requested one only.
		Model string `json:"model"`
	}
	if json.Unmarshal(result, &thread) != nil || thread.Thread.ID == "" {
		return sid, fmt.Errorf("Codex %s returned no thread ID", method)
	}
	if sid != "" && thread.Thread.ID != sid {
		return sid, fmt.Errorf("Codex resumed an unexpected thread")
	}
	sid = thread.Thread.ID
	actualModel := thread.Model
	tlog(method + " ack") // thread/start or thread/resume -- the resume-latency analog
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: sid})
	if codexFullAuto(opts) && codexSandboxDisclosed(opts.WorkingDir, sid, fullLifted) {
		text := codexSandboxNotice(fullLifted, fullLift)
		if laneNote != "" {
			text += " Also writable: " + laneNote + "."
		}
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
	} else if laneNote != "" && codexSandboxDisclosed(opts.WorkingDir, sid+"\x00lanes", false) {
		// Outside Full the sandbox has no notice of its own, but the lane
		// grants are still a widening and are disclosed once per thread.
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex sandbox also allows writes to: " + laneNote + "."})
	}
	if len(persona.InjectItems) > 0 {
		// A persona CHANGE on an existing thread: thread/resume ignores the
		// instruction field, so the new persona is appended as a developer
		// message. The old persona text stays in history (additive, disclosed
		// in the label). A failed inject refuses the turn rather than running
		// it under the wrong persona.
		if _, err := rpc("thread/inject_items", map[string]any{"threadId": sid, "items": persona.InjectItems}); err != nil {
			return sid, fmt.Errorf("Codex did not accept the persona change, so this turn was not sent: %w", err)
		}
	}
	if newThread || len(persona.InjectItems) > 0 {
		if opts.Persona != nil || len(persona.InjectItems) > 0 {
			if err := SavePersonaRecord("codex", sid, opts.Persona); err != nil {
				log.Warnf("persona record: %v", err)
			}
		}
	}
	var input []any
	if prompt != "" || len(images) == 0 {
		input = append(input, map[string]any{"type": "text", "text": prompt, "text_elements": []any{}})
	}
	turnParams := map[string]any{"threadId": sid, "cwd": opts.WorkingDir, "approvalPolicy": approvalPolicy, "approvalsReviewer": "user", "sandboxPolicy": turnSandbox}
	if opts.Model != "" && opts.Model != "default" {
		turnParams["model"] = opts.Model
	}
	if effort := codexEffort(opts.Effort); effort != "" {
		turnParams["effort"] = effort
	}
	// Codex exposes user-visible reasoning summaries separately from effort.
	// Without this override it may create reasoning items with no summary parts,
	// leaving Commandem's thinking surface silent for the whole turn.
	turnParams["summary"] = "detailed"
	if opts.PrivacyAuthorization != nil {
		if err := privacyPreflight(opts, "codex", prompt, true, privacyRecoveryTurnScope(opts)); err != nil {
			return sid, err
		}
	}
	if len(images) > 0 {
		paths, cleanup, err := stageCodexChatImages(images)
		if err != nil {
			emit(ChatEvent{Event: "error", Ts: nowRFC(), ErrorClass: chatErrorBlockedSend, Message: err.Error()})
			return sid, nil
		}
		defer cleanup()
		for _, path := range paths {
			input = append(input, map[string]any{"type": "localImage", "path": path})
		}
	}
	turnParams["input"] = input
	result, err = rpc("turn/start", turnParams)
	if err != nil {
		var rejected *codexRPCRejection
		if errors.As(err, &rejected) {
			return sid, codexAdmissionFailure(codexTurnRejected, opts.Account, err)
		}
		// No response, failed write, or timeout leaves admission unknown.
		return sid, err
	}
	var start struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(result, &start) != nil || start.Turn.ID == "" {
		return sid, fmt.Errorf("Codex turn/start returned no turn ID")
	}
	turnID := start.Turn.ID
	tlog("turn/start ack")
	firstContentLogged := false
	logFirstContent := func() {
		if firstContentLogged {
			return
		}
		firstContentLogged = true
		tlog("first content event")
	}
	var pending []codexPendingApproval
	defer func() {
		for _, p := range pending {
			// Teardown owns only this process pipe. Do not start an unbounded write
			// or manufacture consent when a turn ends with an unanswered MCP form.
			if p.card.Elicitation != nil && !p.replied {
				if pipe, ok := stdin.(interface{ SetWriteDeadline(time.Time) error }); ok {
					if pipe.SetWriteDeadline(time.Now().Add(250*time.Millisecond)) == nil {
						_ = enc.Encode(map[string]any{"id": p.rpcID, "result": map[string]any{"action": "cancel", "content": nil}})
					}
				}
			}
			outcome := "cancelled"
			if p.replied {
				outcome = "unknown"
			} // wire reply sent; retirement acknowledgement failed
			recordApproval(p.evidence, "resolved", outcome, "session_end", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		}
	}()
	items := map[string]codexApprovalItem{}
	reasoningStreamed := map[string]bool{}
	cacheFile := func(item codexApprovalItem) error {
		size := func(x codexApprovalItem) int {
			n := len(x.ID)
			for _, c := range x.Changes {
				n += len(c.Path) + len(c.Diff)
			}
			return n
		}
		total := size(item)
		for id, old := range items {
			if id != item.ID {
				total += size(old)
			}
		}
		if len(items) >= 256 || total > 4*1024*1024 {
			return fmt.Errorf("Codex pending file previews exceeded 4 MiB or 256 items; no approval granted")
		}
		items[item.ID] = item
		return nil
	}
	reply := func(id json.RawMessage, decision string) error {
		return enc.Encode(map[string]any{"id": id, "result": map[string]string{"decision": decision}})
	}
	setElicitationPaused := func(paused bool) (bool, error) {
		method := "thread/increment_elicitation"
		if !paused {
			method = "thread/decrement_elicitation"
		}
		result, err := rpc(method, map[string]string{"threadId": sid})
		if err != nil {
			return false, err
		}
		var state struct {
			Paused bool `json:"paused"`
		}
		if err := json.Unmarshal(result, &state); err != nil {
			return false, fmt.Errorf("Codex %s returned invalid state: %w", method, err)
		}
		return state.Paused, nil
	}
	var present func(int)
	present = func(index int) {
		if index < 0 || index >= len(pending) || pending[index].presented {
			return
		}
		recordEnginePresented(pending[index].evidence, pending[index].card)
		pending[index].presented = true
		emit(pending[index].card)
	}
	retire := func(index int, stage, outcome, source, scope string) error {
		p := pending[index]
		if p.elicitationPaused {
			stillPaused := false
			for i, other := range pending {
				if i != index && other.elicitationPaused {
					stillPaused = true
					break
				}
			}
			paused, err := setElicitationPaused(false)
			if err != nil {
				return fmt.Errorf("resume Codex timeout accounting: %w", err)
			}
			if paused != stillPaused {
				return fmt.Errorf("Codex timeout accounting state did not match pending approvals")
			}
		}
		recordApproval(p.evidence, stage, outcome, source, scope, "shared_registry")
		emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		pending = append(pending[:index], pending[index+1:]...)
		if index == 0 && len(pending) > 0 {
			present(0)
		}
		return nil
	}
	// Typed MCP replies never pass through command grants or decision-shaped RPCs.
	resolve := func(index int, decision, stage, outcome, source, scope string, content json.RawMessage) error {
		p := pending[index]
		if p.card.Elicitation != nil {
			action := decision
			if stage == "expired" {
				action = "cancel"
			}
			if err := mcpelicitation.ValidateResponse(*p.card.Elicitation, action, content); err != nil {
				return err
			}
			if len(content) == 0 {
				content = json.RawMessage("null")
			}
			if err := enc.Encode(map[string]any{"id": p.rpcID, "result": map[string]any{"action": action, "content": content}}); err != nil {
				return err
			}
		} else if err := reply(p.rpcID, decision); err != nil {
			return err
		}
		pending[index].replied = true
		return retire(index, stage, outcome, source, scope)
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	approvalTimeout := permTimeout
	if opts.approvalTimeout > 0 {
		approvalTimeout = opts.approvalTimeout
	}
	// fullAuto: see codexFullAuto's doc comment (codexguarded.go). Computed
	// once here so the two request-shape handlers below (command and file
	// change) can let a Full-autonomy request reach codexGuardedAllows
	// instead of hard-declining before the guard is ever consulted.
	fullAuto := codexFullAuto(opts)
	// Full-autonomy decisions remain in the per-request approval journal.
	// The owner requested no informational count banner (2026-10-26).
	inputTokens, outputTokens := 0, 0
	var cachedTokens *int
	usageReported := false
	providerCompacted := false
	for {
		var msg codexRPC
		if len(backlog) > 0 {
			msg = backlog[0]
			backlog = backlog[1:]
		} else {
			select {
			case <-ctx.Done():
				return sid, ctx.Err()
			case request := <-opts.codexSteers:
				if err := privacyPreflight(privacyTurnOpts(opts, request.message, "steer"), "codex", request.message.Text, true, privacyRecoverySteer); err != nil {
					captureDeniedContext(opts, "codex", opts.approvalConversation, sid, request.message.Text, request.sequence)
					request.reply <- codexSteerResult{disposition: codexSteerHeld,
						privacyFailure: err,
						message:        "Codex steering was blocked by the privacy gate. The correction remains in your transcript and was not sent."}
					continue
				}
				result, steerErr := rpc("turn/steer", map[string]any{
					"threadId": sid, "expectedTurnId": turnID, "clientUserMessageId": request.message.ID,
					"input": []any{map[string]any{"type": "text", "text": request.message.Text, "text_elements": []any{}}},
				})
				if steerErr != nil {
					var rejected *codexRPCRejection
					if errors.As(steerErr, &rejected) {
						request.reply <- codexSteerResult{disposition: codexSteerQueued}
						continue
					}
					request.reply <- codexSteerResult{disposition: codexSteerHeld,
						message: "Codex steering delivery could not be confirmed. The correction remains in your transcript, without automatic retry. Check the reply before resending."}
					return sid, steerErr
				}
				var accepted struct {
					TurnID string `json:"turnId"`
				}
				if json.Unmarshal(result, &accepted) != nil || accepted.TurnID != turnID {
					request.reply <- codexSteerResult{disposition: codexSteerHeld,
						message: "Codex returned an unexpected steering acknowledgement. The correction remains in your transcript, without automatic retry. Check the reply before resending."}
					return sid, fmt.Errorf("Codex steering acknowledgement did not match the active turn")
				}
				captureInteractiveContext(opts, "codex", request.message.Text, sid, request.sequence)
				request.reply <- codexSteerResult{disposition: codexSteerAccepted, turnID: turnID, sessionID: sid}
			case d := <-opts.approvalDecisions:
				if len(pending) == 0 || pending[0].card.ConfirmID != d.ConfirmID {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex approval reply did not match the pending request; ignored."})
					continue
				}
				if request := pending[0].card.Elicitation; request != nil {
					action := map[string]string{"allow": "accept", "deny": "decline", "cancel": "cancel"}[d.Decision]
					if d.Scope != "" || d.Pattern != "" || mcpelicitation.ValidateResponse(*request, action, d.ElicitationContent) != nil {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "MCP response was not sent: answer this request once using its supported fields, Decline or Cancel. Standing permissions do not apply."})
						// Keep the card live after a stale/malformed/retained-scope answer.
						presentAgain := pending[0].card
						emit(presentAgain)
						continue
					}
					outcome := d.Decision
					if outcome == "cancel" {
						outcome = "cancelled"
					}
					if err := resolve(0, action, "resolved", outcome, d.Source, "", d.ElicitationContent); err != nil {
						return sid, err
					}
					continue
				}
				decision := "decline"
				if d.Decision == "allow" {
					if d.Scope == "" {
						decision = "accept"
					} else if grantsRestricted(pending[0].actions) && d.Scope != "session" {
						// Standing scopes of a liftable/hard-floor command
						// never become silent grants -- those lifts live in
						// disclosed policy. Claude's gate routes them through
						// alwaysAllow; the Codex bridge has no such path, so
						// it refuses and names the disclosed one. (Codex's
						// sandbox blocks these anyway; the refusal keeps the
						// store honest rather than gating real capability.)
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "A standing allowance of a guardrail command is a disclosed policy lift, not a grant: use `commandem policy add unsafe_allow ...`. Request denied; retry with Allow once."})
					} else if err := policy.AddGrant(opts.Project, opts.approvalConversation, "codex", d.Scope, pending[0].actions); err == nil {
						decision = "accept"
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission saved (" + d.Scope + "): " + sharedPattern(pending[0].actions)})
					} else {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission was not saved: " + err.Error() + ". Request denied; retry with Allow once."})
					}
				} else if d.Decision != "deny" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Unsupported approval decision was denied."})
				}
				source := "chat"
				if d.Source != "" {
					source = d.Source
				}
				if d.Decision == "allow" && decision == "accept" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex approval allowed from " + source + "."})
				} else if d.Decision == "deny" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex approval denied from " + source + "."})
				}
				outcome := "deny"
				if decision == "accept" {
					outcome = "allow"
				}
				if err := resolve(0, decision, "resolved", outcome, d.Source, d.Scope, nil); err != nil {
					return sid, err
				}
				continue
			case <-ticker.C:
				if len(pending) > 0 && time.Now().After(pending[0].expires) {
					text := "Codex approval timed out and was denied."
					if pending[0].card.Elicitation != nil {
						text = "MCP input timed out and was cancelled."
					}
					if err := resolve(0, "decline", "expired", "timeout", "timeout", "", nil); err != nil {
						return sid, err
					}
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
				}
				continue
			case m, ok := <-incoming:
				if !ok {
					return sid, fmt.Errorf("Codex app-server disconnected before turn completion: %w", <-readErr)
				}
				msg = m
			}
		}
		if msg.Method == "" {
			if msg.Error != nil {
				return sid, fmt.Errorf("Codex app-server: %s", msg.Error.Message)
			}
			continue
		}
		// RPC identifiers are shared by all server requests. Reject a collision
		// before any method-specific error/cancel response can retire the wrong one.
		if len(msg.ID) > 0 {
			for _, old := range pending {
				if string(old.rpcID) == string(msg.ID) {
					return sid, fmt.Errorf("Codex repeated a pending approval request ID")
				}
			}
		}
		if len(msg.ID) > 0 && msg.Method == "mcpServer/elicitation/request" {
			parsed, parseErr := mcpelicitation.ParseParams(msg.Params)
			if parseErr != nil || parsed.ThreadID != sid || (parsed.TurnID != "" && parsed.TurnID != turnID) {
				if err := enc.Encode(map[string]any{"id": msg.ID, "result": map[string]any{"action": "cancel", "content": nil}}); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "An MCP input request had invalid parameters or did not belong to this chat turn. It was cancelled without granting permission."})
				continue
			}
			for _, old := range pending {
				if string(old.rpcID) == string(msg.ID) {
					return sid, fmt.Errorf("Codex repeated a pending approval request ID")
				}
			}
			if len(pending) >= 16 {
				return sid, fmt.Errorf("Codex pending approval limit exceeded")
			}
			evidenceID := "codex-" + interactionevents.NewID()
			evidence := newApprovalEvidence(evidenceID, opts.Project, sid, "codex", opts.Account, "MCP", opts.Incognito)
			recordApproval(evidence, "requested", "", "provider", "", "provider")
			card := ChatEvent{Event: "confirm", Ts: nowRFC(), ConfirmID: evidenceID, Tool: "MCP", Elicitation: &parsed.Request}
			paused, pauseErr := setElicitationPaused(true)
			// Own the request before any failure so teardown can cancel it and retire UI.
			pending = append(pending, codexPendingApproval{rpcID: msg.ID, card: card, expires: time.Now().Add(approvalTimeout), elicitationPaused: paused, evidence: evidence})
			if pauseErr != nil {
				return sid, fmt.Errorf("pause Codex for MCP input: %w", pauseErr)
			}
			if !paused {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex did not pause its provider deadline while waiting for MCP input."})
			}
			if len(pending) == 1 {
				present(0)
			}
			continue
		}
		var p struct {
			ThreadID                        string            `json:"threadId"`
			TurnID                          string            `json:"turnId"`
			ItemID                          string            `json:"itemId"`
			Command                         string            `json:"command"`
			Cwd                             string            `json:"cwd"`
			Reason                          string            `json:"reason"`
			Kind                            string            `json:"kind"`
			GrantRoot                       string            `json:"grantRoot"`
			NetworkApprovalContext          json.RawMessage   `json:"networkApprovalContext"`
			ProposedNetworkPolicyAmendments json.RawMessage   `json:"proposedNetworkPolicyAmendments"`
			EnvironmentID                   string            `json:"environmentId"`
			Delta                           string            `json:"delta"`
			Item                            codexApprovalItem `json:"item"`
			Turn                            struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
			TokenUsage struct {
				Last struct {
					Input  int  `json:"inputTokens"`
					Cached *int `json:"cachedInputTokens"`
					Output int  `json:"outputTokens"`
				} `json:"last"`
			} `json:"tokenUsage"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return sid, fmt.Errorf("Codex malformed %s params", msg.Method)
		}
		if len(msg.ID) > 0 {
			supported := msg.Method == "item/commandExecution/requestApproval" || msg.Method == "item/fileChange/requestApproval"
			if !supported {
				if err := enc.Encode(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "Commandem does not support this server request; no permission granted"}}); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex requested unsupported interaction: " + msg.Method + ". No permission was granted."})
				continue
			}
			// A request that widens Codex's sandbox (network, environment, a
			// lasting root) is classified ONCE, here, before any path that
			// can accept: sub-agent threads, saved grants, legacy allows,
			// approve-all. A sandboxed Full thread's widening is declined with
			// a one-line reason and no card (owner 2026-12-05 sandbox in every
			// mode; owner 2026-12-09 no built-in cards outside Ask mode).
			// Other tiers skip every early accept and reach the normal gate.
			// TestCodexHandlerChecksWideningBeforeAnyAccept pins the order.
			nativeExpansion := p.GrantRoot != "" || p.EnvironmentID != "" ||
				(len(p.NetworkApprovalContext) > 0 && string(p.NetworkApprovalContext) != "null") ||
				(len(p.ProposedNetworkPolicyAmendments) > 0 && string(p.ProposedNetworkPolicyAmendments) != "null" && string(p.ProposedNetworkPolicyAmendments) != "[]")
			if fullAuto && !fullLifted && nativeExpansion {
				if err := reply(msg.ID, "decline"); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: codexWidenDeclined})
				continue
			}
			childAskNote := ""
			if p.ThreadID != sid || p.TurnID != turnID || p.ItemID == "" {
				// Full still auto-approves unruled sub-agent requests, but an
				// explicit Ask has the same owner decision as the parent turn.
				// An Ask falls through to the existing saved-consent lookup and
				// then owner admission/card path, preserving parent precedence;
				// no child decision or payload can supply the owner posture.
				if fullAuto && p.ThreadID != "" && p.ThreadID != sid && p.ItemID != "" {
					decision := "accept"
					text := ""
					if msg.Method == "item/commandExecution/requestApproval" {
						var childDeny []policy.GrantAction
						for _, c := range codexDenyCandidates(p.Command) {
							childDeny = append(childDeny, policy.GrantAction{Kind: "command", Resource: c})
						}
						eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
						if p.Command == "" || sharedPolicyDenied(eff, childDeny) {
							decision = "decline"
							text = "Denied a sub-agent command by your policy"
						} else if note := codexNamedStop(eff, opts, "Bash", p.Command, nil); note != "" {
							// Parity gap 8 also binds sub-agents: a protected
							// target (~/.ssh, posture files, going public) stops.
							decision = "decline"
							text = "Denied a sub-agent command: " + note
						} else if askNote, isAsk := policyAskMatch(eff, "Bash", p.Command); isAsk {
							childAskNote = askNote
						}
					} else if msg.Method == "item/fileChange/requestApproval" {
						// Fail closed like the parent path: a change whose item
						// was never announced has no diff, so no path to check.
						item, ok := items[p.ItemID]
						var childPaths []string
						for _, change := range item.Changes {
							childPaths = append(childPaths, change.Path)
						}
						eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
						if !ok || len(item.Changes) == 0 {
							decision = "decline"
							text = "Sub-agent file change lacked a concrete diff; denied"
						} else if note := codexNamedStop(eff, opts, "Edit", "", childPaths); note != "" {
							decision = "decline"
							text = "Denied a sub-agent file change: " + note
						}
					} else {
						decision = "decline"
						text = "Sub-agent requested an unsupported interaction; denied"
					}
					if childAskNote == "" {
						if err := reply(msg.ID, decision); err != nil {
							return sid, err
						}
						evidence := newApprovalEvidence("codex-"+interactionevents.NewID(), opts.Project, sid, "codex", opts.Account, "Bash", opts.Incognito)
						recordApproval(evidence, "requested", "", "provider", "", "provider")
						if decision == "accept" {
							recordApproval(evidence, "resolved", "allow", "policy", "", "full_autonomy")
						} else {
							recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text + "."})
						}
						continue
					}
				}
				if childAskNote == "" {
					if err := reply(msg.ID, "decline"); err != nil {
						return sid, err
					}
					continue
				}
			}
			for _, old := range pending {
				if string(old.rpcID) == string(msg.ID) {
					return sid, fmt.Errorf("Codex repeated a pending approval request ID")
				}
			}
			if len(pending) >= 16 {
				return sid, fmt.Errorf("Codex pending approval limit exceeded")
			}
			card := ChatEvent{Event: "confirm", Ts: nowRFC(), Tool: "Bash", ToolInput: cappedToolText(p.Command + "\nWorking directory: " + p.Cwd + "\n" + p.Reason), approvalAuditInput: p.Command}
			if msg.Method == "item/fileChange/requestApproval" {
				item, ok := items[p.ItemID]
				if !ok || len(item.Changes) == 0 {
					if err := reply(msg.ID, "decline"); err != nil {
						return sid, err
					}
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex file approval lacked a concrete diff; denied."})
					continue
				}
				// A GrantRoot request (a LASTING root grant, not this one
				// change) is refused outright for every tier except Full:
				// nothing in the shared grant store can safely represent a
				// standing root grant, and auto-accepting it blind would be
				// a real escalation, not a scoped bypass. Full is different
				// -- its whole contract is "everything, this call only, no
				// standing grant written" (codexGuardedAllows' fullAuto
				// comment) -- so it falls through to that gate instead of
				// being declined here before ever reaching it. Fixes the
				// 2026-10-13 audit finding: Full users had silently lost
				// out-of-workspace edits that worked before the watched
				// transport (16f77165) replaced the unsandboxed exec path.
				// 2026-12-09: only while the owner's explicit lift is on; a
				// sandboxed Full thread must not widen itself with no card.
				if p.GrantRoot != "" && !(fullAuto && fullLifted) {
					if err := reply(msg.ID, "decline"); err != nil {
						return sid, err
					}
					text := "Codex file approval requested a lasting root grant; denied."
					if fullAuto {
						text = codexWidenDeclined
					}
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
					continue
				}
				card.Tool = "Edit"
				card.ToolInput = p.Reason
				for _, change := range item.Changes {
					card.ToolInput += "\n" + change.Path
					card.Diff += "\n" + change.Path + "\n" + change.Diff
				}
				card.ToolInput = cappedToolText(card.ToolInput)
				card.Diff = cappedToolText(card.Diff)
			} else if p.Command == "" || (p.Kind != "" && p.Kind != "command") {
				if err := reply(msg.ID, "decline"); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex command approval lacked a command or used an unsupported approval kind; denied."})
				continue
			}
			var actions []policy.GrantAction
			var paths []string
			if msg.Method == "item/commandExecution/requestApproval" {
				actions, _ = policy.GrantCommand(opts.WorkingDir, p.Cwd, p.Command)
			} else {
				for _, change := range items[p.ItemID].Changes {
					paths = append(paths, change.Path)
				}
				actions, _ = policy.GrantFiles(opts.WorkingDir, paths)
			}
			evidenceID := "codex-" + interactionevents.NewID()
			evidence := newApprovalEvidence(evidenceID, opts.Project, sid, "codex", opts.Account, card.Tool, opts.Incognito)
			recordApproval(evidence, "requested", "", "provider", "", "provider")
			// sharedDenied itself now expands every command-kind action's
			// resource through codexDenyCandidates (shell-unwrap + compound
			// split), so no codex-specific pre-expansion is needed here
			// anymore -- see sharedDenied's doc comment. The raw command is
			// still appended UNEXPANDED (mirrors chatperm.go's
			// bashCommand(...) append): `actions` can be empty when
			// policy.GrantCommand/GrantFiles could not SCOPE the request
			// (e.g. an out-of-project cwd -- "outside-project access
			// requires a one-time approval"), and a scoping failure must
			// never silently skip the deny check.
			denyActions := append(append([]policy.GrantAction{}, actions...), policy.GrantAction{Kind: "command", Resource: p.Command})
			eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
			if sharedPolicyDenied(eff, denyActions) {
				if err := reply(msg.ID, "decline"); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Request denied by an explicit project/global policy rule."})
				continue
			}
			grantMatch, grantErr := sharedGrantsAllow(opts.Project, opts.approvalConversation, actions)
			if grantErr != nil {
				return sid, fmt.Errorf("shared permissions: %w", grantErr)
			}
			if !nativeExpansion && (grantMatch.allowed || (grantMatch.inactiveReason == "" && legacyCommandAllowedByPolicy(eff, actions))) {
				if err := reply(msg.ID, "accept"); err != nil {
					return sid, err
				}
				recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed by shared permission: " + sharedPattern(actions)})
				continue
			}
			if grantMatch.inactiveReason != "" {
				if !sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil {
					if err := reply(msg.ID, "decline"); err != nil {
						return sid, err
					}
					recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: grantMatch.inactiveReason})
					continue
				}
				card.PolicyAsk, card.PolicyAskNote = true, grantMatch.inactiveReason
				card.approvalPolicyCause = CauseSavedGrant
			}
			// A prior ordinary saved consent has the same precedence for a
			// child as for its parent. Only a fresh child Ask needs an owner.
			if childAskNote != "" && (!sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil) {
				if err := reply(msg.ID, "decline"); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				text := fmt.Sprintf("Sub-agent policy Ask for %q requires interactive owner approval; no live owner decision receiver is available", childAskNote)
				if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
					text = fmt.Sprintf("Sub-agent policy Ask for %q requires interactive owner approval; this run is unattended", childAskNote)
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text + "."})
				continue
			}
			// Session approve-all (m-84150be4): accept without a card unless the
			// request is protected (floor, posture files, going public, hooks,
			// destructive, a lasting root grant, or a saved-grant integrity
			// problem). Same rules as the Claude gate.
			// nativeExpansion is computed once at the top of the handler; a
			// widening never takes an early accept (see there).
			if approveAllAdmitted(opts) && grantMatch.inactiveReason == "" && p.GrantRoot == "" && !nativeExpansion {
				var paths []string
				command := ""
				if msg.Method == "item/fileChange/requestApproval" {
					for _, change := range items[p.ItemID].Changes {
						paths = append(paths, change.Path)
					}
				} else {
					command = p.Command
				}
				if approveAllEngineBlock(command, paths, opts.WorkingDir) == "" {
					if err := reply(msg.ID, "accept"); err != nil {
						return sid, err
					}
					recordApproval(evidence, "resolved", "allow", "policy", "session", "approve_all")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Approved by this session's approve-all: " + firstNonEmpty(command, strings.Join(paths, ", "))})
					continue
				}
			}
			card.Pattern = sharedPattern(actions)
			if grantMatch.inactiveReason == "" && childAskNote == "" && codexGuardedAllowsWithPolicy(eff, opts, card.Tool, p.Command, actions, nativeExpansion, paths...) {
				if err := reply(msg.ID, "accept"); err != nil {
					return sid, err
				}
				// Labeled distinctly from the narrower tiers' "Guarded auto"
				// (2026-10-13 audit finding): a Full-autonomy accept can be a
				// hard-floor command or an out-of-workspace/GrantRoot change
				// that no other tier would ever reach this branch for.
				// Recording it as plain "policy"/"Guarded auto" would hide
				// WHICH tier lifted the gate -- the exact silent-escalation
				// shape the "no silent escalation" invariant exists to
				// catch. source stays "policy" (recordApproval's closed
				// vocabulary has no Full-specific value), but surface names Full
				// explicitly in the preserved per-action audit record.
				described := sharedPattern(actions)
				if described == "" {
					described = card.Tool + ": " + p.Command
				}
				if fullAuto {
					recordApproval(evidence, "resolved", "allow", "policy", "", "full_autonomy")
					for _, h := range codexBuiltinDisclosed(eff, opts, card.Tool, p.Command, paths) {
						log.Warnf("codex full: built-in %s check ran without a card outside Ask mode: %s", h.Entry, h.Why)
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Ran without a card (not in Ask mode): " + h.Why + " (" + h.Entry + ")"})
					}
				} else {
					recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed this request by Custom auto: " + described})
				}
				continue
			}
			card.ConfirmID = evidenceID
			// Audit instrument (Mission m-54f50827): say which branch asked, so a
			// presented card never reads cause "unknown" with no explanation.
			reasons, branchAsk := codexCardReasons(eff, opts, card.Tool, p.Command, nativeExpansion, grantMatch.inactiveReason != "", childAskNote, paths)
			noteEngineCardTrace(evidenceID, codexCardTrace(reasons, p.Command, codexCardFacts{
				ThreadMatch: p.ThreadID == sid, TurnMatch: p.TurnID == turnID, HasItem: p.ItemID != "",
				Autonomy: opts.Autonomy, FullAuto: fullAuto, FullLifted: fullLifted, Actions: len(actions),
				GrantRoot: p.GrantRoot != "", EnvironmentID: p.EnvironmentID != "",
				Net: (len(p.NetworkApprovalContext) > 0 && string(p.NetworkApprovalContext) != "null") ||
					(len(p.ProposedNetworkPolicyAmendments) > 0 && string(p.ProposedNetworkPolicyAmendments) != "null" && string(p.ProposedNetworkPolicyAmendments) != "[]"),
			}))
			applyCodexCardCause(&card, reasons, branchAsk)
			if childAskNote != "" && card.approvalPolicyCause == "" {
				card.approvalPolicyCause, card.approvalPolicyNote = CauseAskRule, childAskNote
			}
			paused, pauseErr := setElicitationPaused(true)
			var backlogLimit *codexRPCBacklogLimitError
			if errors.As(pauseErr, &backlogLimit) {
				// The crossing event was consumed without retention. Continuing
				// could present a card after losing lifecycle state. This request
				// is not in pending yet, so resolve its journal exactly once here;
				// the defer still owns any older pending requests.
				recordApproval(evidence, "resolved", "cancelled", "session_end", "", "provider")
				takeEngineCardTrace(evidenceID)
				return sid, pauseErr
			}
			if pauseErr != nil || !paused {
				if pauseErr != nil {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex could not pause its provider deadline while waiting for approval: " + pauseErr.Error()})
				} else {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Codex did not pause its provider deadline while waiting for approval."})
				}
			}
			pending = append(pending, codexPendingApproval{actions: actions, rpcID: msg.ID, card: card, expires: time.Now().Add(approvalTimeout), elicitationPaused: paused, evidence: evidence})
			if len(pending) == 1 {
				present(0)
			}
			continue
		}
		if msg.Method == "serverRequest/resolved" {
			var resolved struct {
				ThreadID  string          `json:"threadId"`
				RequestID json.RawMessage `json:"requestId"`
			}
			_ = json.Unmarshal(msg.Params, &resolved)
			if resolved.ThreadID == sid {
				for i, old := range pending {
					if string(old.rpcID) == string(resolved.RequestID) {
						pending[i].replied = true // provider already resolved this request
						if err := retire(i, "resolved", "unknown", "provider", ""); err != nil {
							return sid, err
						}
						break
					}
				}
			}
			continue
		}
		if subagents := opts.codexSubagents; subagents != nil && p.ThreadID != "" &&
			(p.ThreadID != sid || p.TurnID == turnID) {
			subagents.observe(sid, p.ThreadID, msg.Method, p.Item, emit)
		}
		if p.ThreadID != "" && p.ThreadID != sid {
			continue
		}
		if p.TurnID != "" && p.TurnID != turnID {
			continue
		}
		switch msg.Method {
		case "item/fileChange/patchUpdated":
			var patch struct {
				ItemID  string            `json:"itemId"`
				Changes []codexFileChange `json:"changes"`
			}
			if json.Unmarshal(msg.Params, &patch) != nil {
				return sid, fmt.Errorf("Codex malformed file patch")
			}
			if err := cacheFile(codexApprovalItem{ID: patch.ItemID, Type: "fileChange", Changes: patch.Changes}); err != nil {
				return sid, err
			}
		case "item/reasoning/summaryTextDelta":
			if p.Delta != "" {
				logFirstContent()
				reasoningStreamed[p.ItemID] = true
				emit(ChatEvent{Event: "thinking", Ts: nowRFC(), Text: p.Delta})
			}
		case "item/agentMessage/delta":
			logFirstContent()
			emit(ChatEvent{Event: "delta", Ts: nowRFC(), Text: p.Delta})
		case "item/started":
			logFirstContent()
			item := p.Item
			if item.Type == "fileChange" {
				if err := cacheFile(item); err != nil {
					return sid, err
				}
			}
			if item.Type == "commandExecution" {
				emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: "Bash", ToolID: item.ID, ToolInput: cappedToolText(item.Command)})
			}
		case "item/completed":
			item := p.Item
			switch item.Type {
			case "contextCompaction":
				providerCompacted = true
			case "agentMessage":
				emit(ChatEvent{Event: "message", Ts: nowRFC(), Role: "assistant", Text: item.Text})
			case "commandExecution":
				execText := cappedToolText(item.AggregatedOutput)
				execErr := item.Status != "completed" || (item.ExitCode != nil && *item.ExitCode != 0)
				execFK := ""
				if execErr {
					execFK = classifyToolFailure(execText, item.ExitCode)
				}
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: item.ID, Text: execText, ToolError: execErr, FailureKind: execFK})
			case "fileChange":
				delete(items, item.ID)
				fcText := "Codex file changes: " + item.Status
				fcErr := item.Status != "completed"
				fcFK := ""
				if fcErr {
					fcFK = classifyToolFailure(fcText, nil)
				}
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: item.ID, Text: fcText, ToolError: fcErr, FailureKind: fcFK})
			case "reasoning":
				// Some transports coalesce the summary into item/completed instead
				// of streaming deltas. Preserve that record, while avoiding a second
				// copy when summaryTextDelta already painted it live.
				if !reasoningStreamed[item.ID] {
					for _, summary := range item.Summary {
						if summary != "" {
							emit(ChatEvent{Event: "thinking", Ts: nowRFC(), Text: summary})
						}
					}
				}
				delete(reasoningStreamed, item.ID)
			}
		case "thread/tokenUsage/updated":
			usageReported = true
			inputTokens = p.TokenUsage.Last.Input
			outputTokens = p.TokenUsage.Last.Output
			cachedTokens = p.TokenUsage.Last.Cached
			emit(ChatEvent{Event: "usage", Ts: nowRFC(), UsageReported: &usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, CachedTokens: cachedTokens})
		case "turn/completed":
			if p.Turn.ID != turnID {
				continue
			}
			if len(pending) > 0 {
				return sid, fmt.Errorf("Codex completed a turn with unresolved approvals")
			}
			if p.Turn.Status != "completed" {
				detail := p.Turn.Status
				if p.Turn.Error != nil {
					detail = p.Turn.Error.Message
				}
				failure := fmt.Errorf("Codex turn failed: %s", detail)
				if p.ThreadID == sid && p.Turn.Status == "failed" && p.Turn.Error != nil {
					return sid, codexAdmissionFailure(codexTurnAdmitted, opts.Account, failure)
				}
				return sid, failure
			}
			tlog("turn/completed")
			result := ChatEvent{Event: "result", Ts: nowRFC(), Session: sid, UsageReported: &usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, CachedTokens: cachedTokens, ActualModel: actualModel}
			if compact := opts.codexCompaction; compact != nil {
				if providerCompacted {
					compact.tracker.Observe(ChatEvent{Event: "result"})
				} else {
					compact.afterTurn(ctx, result, turnID, rpc, &backlog, incoming, emit)
				}
			}
			emit(result)
			return sid, nil
		}
	}
}

// confineCodexThread marks the tree of a codex app-server turn that runs under
// workspaceWrite, so the capture git is confined too.
func confineCodexThread(opts ChatOpts) { worktree.MarkConfined(opts.WorkingDir) }

// codexDisclosedThreads records which Codex threads already carried the
// sandbox disclosure in this process, keyed by project, thread and lift
// state, so a changed lift is disclosed again. Each watched turn starts its
// own app-server, so without it the notice would repeat on every turn.
var codexDisclosedThreads sync.Map

func codexSandboxDisclosed(dir, sid string, lifted bool) bool {
	key := dir + "\x00" + sid + "\x00" + fmt.Sprint(lifted)
	_, seen := codexDisclosedThreads.LoadOrStore(key, true)
	return !seen
}

// codexSandboxNotice is the spawn disclosure shared by both Codex transports
// for Full and bypass turns (owner decision 2026-12-05: uniform disclosure
// whether or not the sandbox is lifted).
func codexSandboxNotice(lifted bool, s policy.ClaudeSandbox) string {
	if lifted {
		text := "Codex sandbox lifted by the owner (" + s.Source + "): Codex runs with danger-full-access; file writes and network are NOT confined. Your Deny rules still apply on the watched transport."
		if s.Note != "" {
			text += " " + s.Note + "."
		}
		return text
	}
	text := "Codex runs in its workspace-write sandbox: writes outside the project and network are blocked, and a request to widen it is declined. To run it unsandboxed, set [claude_sandbox] mode = \"off\" in Commandem's global policy.toml."
	if s.Note != "" {
		text += " " + s.Note + "."
	}
	return text
}

const codexWidenDeclined = "Codex asked to widen its sandbox (network or a folder outside the project); declined because Full keeps the sandbox. To allow it, set [claude_sandbox] mode = \"off\" in Commandem's global policy.toml."

// codexTurnSandbox is the app-server turn's sandbox policy. Lifted by the
// owner: danger-full-access. Otherwise workspaceWrite over the working
// directory plus the lane-store grants the Claude chat floor has, no broader
// (m-6b207f98 gap 5); the note discloses them at spawn.
func codexTurnSandbox(workingDir string, lifted bool) (map[string]any, string) {
	if lifted {
		return map[string]any{"type": "dangerFullAccess"}, ""
	}
	extra, note := codexLaneWritableRoots(workingDir)
	return map[string]any{"type": "workspaceWrite", "writableRoots": append([]string{workingDir}, extra...),
		"networkAccess": false, "excludeSlashTmp": true, "excludeTmpdirEnvVar": true}, note
}
