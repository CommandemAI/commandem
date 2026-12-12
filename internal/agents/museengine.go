package agents

// EXPERIMENTAL Meta Muse binding (the muse adapter design note (internal)). Muse speaks
// the Muse Session Protocol (MSP, JSON-RPC 2.0 over newline-delimited stdio)
// through `muse serve`, which is the only Muse transport that lets Commandem
// answer an approval: `muse exec` has no approval round trip. The wire shapes
// below were taken from the schema the installed binary exports
// (`muse schema generate-json-schema`, kept at testdata/muse/schema) and from
// the handshake observed against the offline `echo` provider; nothing here was
// verified against a signed-in model session (see the design note's
// "Unverified" table). This is a per-turn engine like the ACP one: one
// `muse serve` child owned by the chat, with durable resume by id.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/musebin"
	"github.com/CommandemAI/commandem/internal/policy"
)

const museProvider = "muse"

// Muse's own approval modes (closed enum in the exported schema). default
// asks about anything no saved rule matches; plan asks nothing because
// Commandem denies every non-read request itself.
const (
	museModePrompt = "promptUnmatched"
	museModeDeny   = "denyUnmatched"
)

var museModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,99}$`)

// museAdmission refuses, before any process exists, every combination whose
// guardrails are not designed and tested. It follows the Grok admission
// pattern: refuse rather than degrade silently.
func museAdmission(opts ChatOpts, resume string) error {
	return museAdmissionFor(opts, resume, false)
}

func museAdmissionFor(opts ChatOpts, resume string, displayOnly bool) error {
	info, dirErr := os.Stat(opts.WorkingDir)
	if !filepath.IsAbs(opts.WorkingDir) || dirErr != nil || !info.IsDir() {
		return fmt.Errorf("Meta Muse requires an explicit existing absolute working directory")
	}
	if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
		return fmt.Errorf("Meta Muse has no unattended binding: its approvals can be settled by Muse's own LLM judge or saved rules before Commandem sees them, so only a watched chat is qualified (see docs/design-muse-adapter.md)")
	}
	if opts.Fork {
		return fmt.Errorf("Meta Muse session forking is not qualified")
	}
	if resume == ResumeLatest || opts.ResumeID == ResumeLatest {
		return fmt.Errorf("Meta Muse cannot resume \"latest\"; pass an explicit session id")
	}
	if opts.Incognito || (opts.PrivacyMode != "" && opts.PrivacyMode != "standard") {
		return fmt.Errorf("Meta Muse private retention is not qualified; this adapter supports standard privacy only")
	}
	if opts.AgentHome != "" || opts.Account != "" {
		return fmt.Errorf("Meta Muse named account profiles are not qualified; it uses the default Muse login")
	}
	switch opts.Mode {
	case "", "default", "plan":
	default:
		if !codexFullAuto(opts) {
			return fmt.Errorf("Meta Muse supports default or plan only unless watched Full autonomy is selected")
		}
	}
	if (opts.Autonomy != AutonomyStandard && !codexFullAuto(opts)) || opts.AllowElevated || opts.AllowOverride {
		return fmt.Errorf("Meta Muse permission overrides are not qualified")
	}
	if opts.Effort != "" && opts.Effort != "default" {
		return fmt.Errorf("Meta Muse effort selection is not qualified")
	}
	if opts.Model != "" && opts.Model != "default" && !museModelPattern.MatchString(opts.Model) {
		return fmt.Errorf("Meta Muse model id %q has an unsupported shape", opts.Model)
	}
	if opts.codexSteers != nil {
		return fmt.Errorf("Meta Muse active steering is not qualified")
	}
	if museMode(opts) == "default" && (!opts.InteractiveApproval || !displayOnly && opts.approvalDecisions == nil) {
		return fmt.Errorf("Meta Muse requires a watching approval client; use --approve or --mode plan")
	}
	return nil
}

func museMode(opts ChatOpts) string {
	if opts.Mode == "plan" {
		return "plan"
	}
	return "default"
}

// MuseApprovalEnabled predicts, at hello time, whether a Muse turn reaches the
// live approval channel (mirrors GrokApprovalEnabled).
func MuseApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && !opts.Unattended && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan"
}

func museArgs(opts ChatOpts) []string {
	args := []string{"serve", "--disable-request-user-input"}
	if opts.Model != "" && opts.Model != "default" {
		args = append(args, "--model", opts.Model)
	}
	if museMode(opts) == "plan" {
		// Host-fixed posture: no non-shell writes, no shell. Commandem also
		// denies every non-read approval itself (belt and braces).
		args = append(args, "--disable-write", "--disable-shell")
	}
	return args
}

func museCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, error) {
	bin := musebin.Path()
	if bin == "" {
		return nil, errors.New(musebin.NotFoundMsg)
	}
	cmd := exec.CommandContext(ctx, bin, museArgs(opts)...)
	cmd.Dir = opts.WorkingDir
	cmd.Env = childenv.WithoutServerTokens(os.Environ())
	applyRunID(cmd, ctx)
	return cmd, nil
}

// museCommandID returns a UUIDv7, which MSP requires for every command id.
func museCommandID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ms := uint64(time.Now().UnixMilli())
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], ms)
	copy(b[:6], ts[2:])
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type museRPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	} `json:"error,omitempty"`
}

type museReqRef struct {
	ApprovalID  string `json:"approvalId"`
	SourceIndex int    `json:"sourceIndex"`
}

type museChoice struct {
	ChoiceID string `json:"choiceId"`
	Decision string `json:"decision"`
	Scope    string `json:"scope"`
	Label    string `json:"label"`
}

type museSubject struct {
	Kind      string `json:"kind"`
	Access    string `json:"access"`
	Command   string `json:"command"`
	Path      string `json:"path"`
	Host      string `json:"host"`
	Target    string `json:"target"`
	ToolName  string `json:"toolName"`
	Workspace string `json:"workspaceRoot"`
	Protocol  string `json:"protocol"`
	Port      int    `json:"port"`
}

type museApproval struct {
	ApprovalID    string       `json:"approvalId"`
	SessionID     string       `json:"sessionId"`
	ItemID        string       `json:"itemId"`
	ToolCallID    string       `json:"toolCallId"`
	ToolName      string       `json:"toolName"`
	RawArgs       string       `json:"rawArgs"`
	ProtectedWrt  bool         `json:"protectedWrite"`
	Requirement   museReqRef   `json:"currentRequirementId"`
	Choices       []museChoice `json:"availableChoices"`
	Subject       museSubject  `json:"subject"`
	JudgeEscalate bool         `json:"judgeEscalated"`
}

type museItem struct {
	ItemID        string `json:"itemId"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	Text          string `json:"text"`
	RecordedAt    string `json:"recordedAt"`
	Tool          string `json:"tool"`
	Args          string `json:"args"`
	CallID        string `json:"callId"`
	VisibleOutput string `json:"visibleOutput"`
	FailureReason string `json:"failureReason"`
	MessagePhase  string `json:"messagePhase"`
	DisplayLabel  struct {
		Neutral string `json:"neutral"`
	} `json:"displayLabel"`
}

type musePending struct {
	approval  museApproval
	actions   []policy.GrantAction
	card      ChatEvent
	expires   time.Time
	evidence  *interactionevents.ApprovalLifecycle
	presented bool
}

// museVerdict is Commandem's own classification of one approval request,
// computed before any card. deny verdicts never reach a human.
type museVerdict struct {
	deny    string // non-empty: refuse now, with this reason
	allowRO bool   // plan mode: an in-project read is answered allow-once
	tool    string
	preview string
	path    string
	actions []policy.GrantAction
}

// museClassify maps an MSP approval subject onto Commandem's shared policy
// vocabulary. Unknown kinds are never auto-approved (the schema's own rule).
func museClassify(root, mode string, a museApproval) museVerdict {
	s := a.Subject
	v := museVerdict{tool: "Tool", preview: strings.TrimSpace(a.ToolName + " " + a.RawArgs)}
	denyInPlan := func(what string) {
		if mode == "plan" {
			v.deny = "plan mode is read-only; " + what + " refused"
		}
	}
	switch s.Kind {
	case "shell":
		v.tool, v.preview = "Bash", s.Command
		if acts, err := policy.GrantCommand(root, root, s.Command); err == nil {
			v.actions = acts
		}
		denyInPlan("shell command")
	case "fileAccess":
		v.path = s.Path
		inside, resolved := museInsideRoot(root, s.Path)
		if resolved != "" {
			v.path = resolved
		}
		if s.Access == "write" || a.ProtectedWrt {
			v.tool, v.preview = "Edit", s.Path
			switch {
			case a.ProtectedWrt:
				v.deny = "write to a protected file refused"
			case !inside:
				v.deny = "write outside the project root refused before asking: " + s.Path
			default:
				if acts, err := policy.GrantFiles(root, []string{resolved}); err == nil {
					v.actions = acts
				}
			}
			denyInPlan("file write")
			break
		}
		v.tool, v.preview = "Read", s.Path
		if mode == "plan" {
			if inside {
				v.allowRO = true
			} else {
				v.deny = "plan mode refused a read outside the project root: " + s.Path
			}
		}
	case "network":
		v.tool, v.preview = "WebFetch", s.Host
		denyInPlan("network access")
	case "unixSocket", "process":
		v.preview = strings.TrimSpace(s.Target + " " + s.Path)
		denyInPlan(s.Kind + " access")
	case "tool":
		v.tool = s.ToolName
		if v.tool == "" {
			v.tool = "Tool"
		}
		denyInPlan("tool " + v.tool)
	case "computerUseTakeover":
		v.deny = "computer use takeover is not supported"
	default:
		v.deny = "unrecognized approval kind " + fmt.Sprintf("%q", s.Kind) + " is never auto-approved"
	}
	return v
}

// museInsideRoot resolves a Muse-reported path (workspace-relative inside the
// workspace, else absolute) with the same symlink-safe resolver the grant
// path uses. Anything unresolvable counts as outside: the gate fails closed.
func museInsideRoot(root, p string) (bool, string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return false, ""
	}
	resolvedRoot, err := policy.ResolveLiteralPath("", root)
	if err != nil {
		return false, ""
	}
	target := p
	if !filepath.IsAbs(target) {
		target = filepath.Join(resolvedRoot, target)
	}
	resolved, err := policy.ResolveLiteralPath(resolvedRoot, target)
	if err != nil {
		return false, ""
	}
	rel, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, resolved
	}
	return true, resolved
}

// museChoiceFor selects one of the server's own offered choices. Clients never
// build choices; only once-scoped approve/deny are ever picked so a Muse-side
// standing rule is never created (Commandem's shared grants are the only
// standing permission). "" means the server offered nothing usable.
func museChoiceFor(choices []museChoice, allow bool) string {
	want := "denied"
	if allow {
		want = "approved"
	}
	for _, c := range choices {
		if c.Decision == want && c.Scope == "once" {
			return c.ChoiceID
		}
	}
	if !allow {
		for _, c := range choices {
			if c.Decision == "abort" {
				return c.ChoiceID
			}
		}
	}
	return ""
}

type museTurnFailure struct{ stage string }

func (e *museTurnFailure) Error() string {
	return "Meta Muse " + e.stage + " failed; raw provider diagnostics suppressed"
}

type musePeerOwner struct {
	ctx  context.Context
	peer *musePeer
}

func (o *musePeerOwner) close() {
	if o.peer != nil {
		o.peer.close()
		o.peer = nil
	}
}

type musePeer struct {
	enc      *json.Encoder
	stdin    io.WriteCloser
	incoming <-chan museRPC
	readErr  <-chan error
	close    func()
	nextID   int
	sid      string
}

func (p *musePeer) send(method string, params any) (string, error) {
	p.nextID++
	id := fmt.Sprintf("commandem-%d", p.nextID)
	return id, p.enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
}

func openMusePeer(ctx context.Context, opts ChatOpts, liveTurn bool) (*musePeer, error) {
	// The Muse process must outlive a cancelled chat context long enough to
	// publish the cancelled terminal after turn/interrupt; it is killed by
	// peer.close, or by the backstop below if nothing closes it.
	procCtx, killProc := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(museInterruptWait+2*time.Second, killProc) })
	cmd, err := museCommand(procCtx, opts)
	if err != nil {
		killProc()
		return nil, err
	}
	reapProcessGroup(cmd)
	cmd.Stderr = io.Discard // provider diagnostics are never echoed
	stdin, err := cmd.StdinPipe()
	if err != nil {
		killProc()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		killProc()
		_ = stdin.Close()
		return nil, err
	}
	if liveTurn {
		prepareProviderChild(ctx, cmd, museProvider, opts.Unattended)
	} else {
		cmd.Env = childenv.WithoutChatLauncherControls(cmd.Environ())
	}
	if err = startReapedProcess(procCtx, cmd); err != nil {
		killProc()
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}

	incoming := make(chan museRPC, 32)
	readErr := make(chan error, 1)
	readCtx, stop := context.WithCancel(procCtx)
	go func() {
		failure := error(io.EOF)
		defer func() { readErr <- failure; close(incoming) }()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 16*1024*1024)
		for sc.Scan() {
			var msg museRPC
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				failure = &museTurnFailure{stage: "protocol framing"}
				return
			}
			select {
			case incoming <- msg:
			case <-readCtx.Done():
				return
			}
		}
		if err := sc.Err(); err != nil {
			failure = err
		}
	}()
	return &musePeer{
		enc: json.NewEncoder(stdin), stdin: stdin, incoming: incoming, readErr: readErr,
		close: func() {
			stop()
			killProc()
			_ = stdin.Close()
			_ = cmd.Cancel()
			_ = stdout.Close()
			_ = cmd.Wait()
		},
	}, nil
}

func initializeMuseSession(ctx context.Context, peer *musePeer, opts ChatOpts, resume string, replay bool, emit func(ChatEvent)) (string, error) {
	sid := resume
	mode := museMode(opts)
	incoming, readErr := peer.incoming, peer.readErr
	var backlog []museRPC
	notify := func(method string, params any) error {
		return peer.enc.Encode(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	// request is the synchronous pre-turn call. Anything else that arrives
	// meanwhile is kept for the turn loop, bounded.
	request := func(method string, params any) (json.RawMessage, error) {
		id, err := peer.send(method, params)
		if err != nil {
			return nil, err
		}
		want, _ := json.Marshal(id)
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
				return nil, fmt.Errorf("Meta Muse %s timed out", method)
			case msg, ok := <-incoming:
				if !ok {
					return nil, fmt.Errorf("Meta Muse disconnected during %s: %w", method, <-readErr)
				}
				if msg.Method == "" && string(msg.ID) == string(want) {
					if msg.Error != nil {
						return nil, museRequestError(method, msg)
					}
					return msg.Result, nil
				}
				if len(backlog) >= 256 {
					return nil, fmt.Errorf("Meta Muse initialization event limit exceeded")
				}
				backlog = append(backlog, msg)
			}
		}
	}

	result, err := request("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "commandem", "version": "1"},
		"capabilities": map[string]any{"userInputDialogs": false},
	})
	if err != nil {
		return sid, err
	}
	var hello struct {
		Schema struct {
			Version int `json:"version"`
		} `json:"schema"`
		SandboxAvailability string `json:"sandboxAvailability"`
		SessionDurability   string `json:"sessionDurability"`
	}
	if json.Unmarshal(result, &hello) != nil || hello.Schema.Version != 1 {
		return sid, fmt.Errorf("Meta Muse negotiated an unsupported MSP schema version")
	}
	if hello.SandboxAvailability != "available" {
		// Fail closed: Muse's own sandbox is the second layer under the card.
		return sid, fmt.Errorf("Meta Muse reports its sandbox is %q on this host; refusing to run without it", hello.SandboxAvailability)
	}
	if resume != "" && hello.SessionDurability != "durable" {
		if !replay {
			return sid, fmt.Errorf("Meta Muse is not persisting sessions here; refusing to replace the requested session with a fresh one")
		}
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse cannot resume the saved session here. Starting a new conversation."})
		resume, sid = "", ""
	}
	if err := notify("initialized", map[string]any{}); err != nil {
		return sid, err
	}

	wantMode := museModePrompt
	if mode == "plan" {
		wantMode = museModeDeny
	}
	if sid == "" {
		result, err = request("session/start", map[string]any{
			"commandId": museCommandID(), "workspaceRoot": opts.WorkingDir, "approvalMode": wantMode,
		})
	} else {
		params := map[string]any{"commandId": museCommandID(), "sessionId": sid, "excludeItems": !replay}
		if replay {
			params["history"] = "inline"
		}
		result, err = request("session/resume", params)
	}
	if err != nil {
		return sid, err
	}
	var opened struct {
		History struct {
			Mode  string     `json:"mode"`
			Items []museItem `json:"items"`
		} `json:"history"`
		Session struct {
			SessionID     string `json:"sessionId"`
			WorkspaceRoot string `json:"workspaceRoot"`
			ApprovalMode  struct {
				Mode string `json:"mode"`
			} `json:"approvalMode"`
		} `json:"session"`
	}
	if json.Unmarshal(result, &opened) != nil || opened.Session.SessionID == "" {
		return sid, fmt.Errorf("Meta Muse session response carried no session id")
	}
	if resume != "" && opened.Session.SessionID != resume {
		return sid, fmt.Errorf("Meta Muse resumed a different session than requested; refusing")
	}
	if replay && resume != "" && opened.Session.WorkspaceRoot == "" {
		return sid, fmt.Errorf("Meta Muse did not confirm the saved session's project directory")
	}
	if opened.Session.WorkspaceRoot != "" {
		a, _ := filepath.EvalSymlinks(opened.Session.WorkspaceRoot)
		b, _ := filepath.EvalSymlinks(opts.WorkingDir)
		if a == "" || a != b {
			return sid, fmt.Errorf("Meta Muse session belongs to a different project directory; refusing to resume it here")
		}
	}
	sid = opened.Session.SessionID
	if opened.Session.ApprovalMode.Mode != wantMode {
		// Resume cannot carry a mode, and a mode other than the one this chat
		// mode depends on is never accepted: select it, then verify.
		res, err := request("session/setApprovalMode", map[string]any{"commandId": museCommandID(), "sessionId": sid, "mode": wantMode})
		if err != nil {
			return sid, err
		}
		var set struct {
			EffectiveMode struct {
				Mode string `json:"mode"`
			} `json:"effectiveMode"`
		}
		if json.Unmarshal(res, &set) != nil || set.EffectiveMode.Mode != wantMode {
			return sid, fmt.Errorf("Meta Muse did not apply the %s approval mode; refusing to run the turn", wantMode)
		}
	}
	peer.sid = sid
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: sid})
	if wantMode == museModePrompt && museAskDisclosed(opts.WorkingDir, sid) {
		// KI-035: under promptUnmatched Muse settles a write its own rules
		// match without sending approval/requested, so Commandem cannot card
		// it. No stricter verified mode exists (onRequest asks less; the
		// design doc lists the modes' behavior as unverified), so say it at
		// spawn and report each such write after it runs.
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: museAskWriteNotice})
	}
	if replay && resume != "" {
		if opened.History.Mode == "inline" {
			emitMuseHistory(opened.History.Items, emit)
		} else {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse resumed the saved session but did not return inline history."})
		}
	}
	return sid, nil
}

func emitMuseHistory(items []museItem, emit func(ChatEvent)) {
	const maxReplayItems = 500
	if len(items) > maxReplayItems {
		items = items[len(items)-maxReplayItems:]
	}
	for _, row := range items {
		role := ""
		switch row.Kind {
		case "userMessage":
			role = "user"
		case "agentMessage":
			role = "assistant"
		}
		if role == "" || row.Status != "completed" || strings.TrimSpace(row.Text) == "" {
			continue
		}
		stamp := ""
		if _, err := time.Parse(time.RFC3339Nano, row.RecordedAt); err == nil {
			stamp = row.RecordedAt
		}
		if event, visible := historicalDisplayEvent(ChatEvent{Event: "message", Role: role, Text: row.Text, Ts: stamp, Historical: true}); visible {
			emit(event)
		}
	}
}

// museInterruptWait bounds how long a cancelled turn waits for Muse to publish
// the turn's terminal after turn/interrupt. A var so tests can shorten it.
var museInterruptWait = 10 * time.Second

// A successful interrupt RPC only means accepted. Keep the peer after the
// matching MSP turn publishes its terminal cancellation.
func museStopAcknowledged(ctx context.Context, incoming <-chan museRPC, sid, turnID string, deadline time.Time) bool {
	if turnID == "" {
		return false
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case msg, ok := <-incoming:
			if !ok {
				return false
			}
			if (msg.Method != "turn/completed" && msg.Method != "turn/unqueued") || len(msg.ID) != 0 {
				continue
			}
			var terminal struct {
				SessionID string `json:"sessionId"`
				TurnID    string `json:"turnId"`
				State     string `json:"terminal"`
			}
			if json.Unmarshal(msg.Params, &terminal) == nil && terminal.SessionID == sid && terminal.TurnID == turnID {
				return terminal.State == "cancelled" || msg.Method == "turn/unqueued"
			}
		}
	}
}

func runMuseApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (sid string, retErr error) {
	sid = resume
	if verr := safegit.VerifyDir(opts.WorkingDir); verr != nil {
		return sid, fmt.Errorf("refusing to start a turn: %w", verr)
	}
	if err := museAdmission(opts, resume); err != nil {
		return sid, err
	}
	mode := museMode(opts)
	owner := opts.musePeerOwner
	var peer *musePeer
	processCtx := ctx
	if owner != nil {
		peer, processCtx = owner.peer, owner.ctx
	}
	if peer == nil {
		var err error
		peer, err = openMusePeer(processCtx, opts, true)
		if err != nil {
			return sid, err
		}
		if owner != nil {
			owner.peer = peer
		}
	}
	keepPeerAfterStop := false
	defer func() {
		if owner == nil {
			peer.close()
		} else if retErr != nil && !keepPeerAfterStop {
			owner.close()
		}
	}()
	stopWrite := func() {}
	if owner != nil {
		stopWrite = interruptPeerWrite(ctx, peer.stdin)
		defer stopWrite()
	}
	enc, incoming, readErr := peer.enc, peer.incoming, peer.readErr
	var backlog []museRPC
	send := peer.send
	reply := func(id json.RawMessage, result any) error {
		return enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	if peer.sid == "" {
		var err error
		sid, err = initializeMuseSession(ctx, peer, opts, sid, false, emit)
		if err != nil {
			return sid, err
		}
	} else if peer.sid != sid {
		return sid, fmt.Errorf("Meta Muse peer belongs to a different session")
	}

	if opts.PrivacyAuthorization != nil {
		if err := privacyPreflight(opts, museProvider, prompt, true); err != nil {
			return sid, err
		}
	}
	turnReq, err := send("turn/start", map[string]any{
		"commandId": museCommandID(), "sessionId": sid,
		"input": []any{map[string]string{"type": "text", "text": prompt}},
	})
	if err != nil {
		return sid, err
	}
	turnReqID, _ := json.Marshal(turnReq)
	var turnID string

	pending := []*musePending{}
	known := map[string]*musePending{}     // approvalId -> live card
	observedApprovals := map[string]bool{} // approvalId -> review notice already disclosed
	decided := map[string]string{}         // approvalId -> "allow"|"deny" already chosen (multi-stage)
	answered := map[string]bool{}          // approvalId#sourceIndex handled
	decideReq := map[string]string{}       // decide request id -> approvalId
	toolSeen := map[string]bool{}
	toolDone := map[string]bool{}
	approvalItems := map[string]bool{}
	approvalCalls := map[string]bool{}
	markApproval := func(a museApproval) {
		if a.SessionID != sid || a.ApprovalID == "" {
			return
		}
		if a.ItemID != "" {
			approvalItems[a.ItemID] = true
		}
		if a.ToolCallID != "" {
			approvalCalls[a.ToolCallID] = true
		}
	}
	deltaItems := map[string]bool{}
	agentItems := map[string]bool{}
	approvalTimeout := permTimeout
	if opts.approvalTimeout > 0 {
		approvalTimeout = opts.approvalTimeout
	}
	inputTokens, outputTokens := 0, 0
	usageReported := false

	defer func() {
		for _, p := range pending {
			recordApproval(p.evidence, "resolved", "cancelled", "session_end", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		}
	}()

	decide := func(a museApproval, allow bool) error {
		choice := museChoiceFor(a.Choices, allow)
		if choice == "" {
			return fmt.Errorf("Meta Muse offered no once-scoped %s choice for this approval", map[bool]string{true: "allow", false: "deny"}[allow])
		}
		id, err := send("approval/decide", map[string]any{
			"approvalId": a.ApprovalID, "choiceId": choice, "commandId": museCommandID(),
			"requirementId": a.Requirement, "sessionId": sid, "feedback": nil,
		})
		if err != nil {
			return err
		}
		decideReq[id] = a.ApprovalID
		if allow {
			decided[a.ApprovalID] = "allow"
		} else {
			decided[a.ApprovalID] = "deny"
		}
		return nil
	}
	denyResult := func(itemID, text string) {
		if toolDone[itemID] {
			return
		}
		toolDone[itemID] = true
		emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: itemID, Text: text, ToolError: true, FailureKind: classifyToolFailure(text, nil)})
	}
	present := func(p *musePending) {
		if p.presented {
			return
		}
		p.presented = true
		recordApproval(p.evidence, "presented", "", "provider", "", "chat")
		emit(p.card)
	}
	dropPending := func(approvalID string) {
		for i, p := range pending {
			if p.approval.ApprovalID == approvalID {
				pending = append(pending[:i], pending[i+1:]...)
				break
			}
		}
		delete(known, approvalID)
		if len(pending) > 0 {
			present(pending[0])
		}
	}
	resolveCard := func(p *musePending, allow bool, stage, outcome, source, scope string) error {
		if err := decide(p.approval, allow); err != nil {
			return err
		}
		recordApproval(p.evidence, stage, outcome, source, scope, "shared_registry")
		emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		dropPending(p.approval.ApprovalID)
		return nil
	}

	// onApproval is the single entry for a new or re-sent approval requirement.
	onApproval := func(a museApproval) error {
		if a.SessionID != sid || a.ApprovalID == "" {
			return nil
		}
		markApproval(a)
		key := fmt.Sprintf("%s#%d", a.ApprovalID, a.Requirement.SourceIndex)
		if answered[key] {
			return nil
		}
		if prev, ok := decided[a.ApprovalID]; ok {
			// A later stage of a command Commandem already decided: the same
			// decision applies to the whole command it evaluated.
			answered[key] = true
			return decide(a, prev == "allow")
		}
		if live, ok := known[a.ApprovalID]; ok {
			live.approval.Requirement, live.approval.Choices = a.Requirement, a.Choices
			return nil
		}
		answered[key] = true
		if len(pending) >= 16 {
			return fmt.Errorf("Meta Muse pending approval limit exceeded")
		}
		verdict := museClassify(opts.WorkingDir, mode, a)
		itemID := a.ItemID
		if itemID == "" {
			itemID = a.ApprovalID
		}
		card := ChatEvent{Event: "confirm", Ts: nowRFC(), Tool: verdict.tool, ToolID: itemID, ToolInput: cappedToolText(verdict.preview), FilePath: verdict.path, approvalAuditInput: verdict.preview}
		if !toolSeen[itemID] {
			toolSeen[itemID] = true
			emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: card.Tool, ToolID: itemID, ToolInput: card.ToolInput, FilePath: verdict.path})
		}
		approvalID := museProvider + "-" + interactionevents.NewID()
		evidence := newApprovalEvidence(approvalID, opts.Project, sid, museProvider, opts.Account, card.Tool, opts.Incognito)
		recordApproval(evidence, "requested", "", "provider", "", "provider")
		refuse := func(reason, outcome string) error {
			if err := decide(a, false); err != nil {
				return err
			}
			recordApproval(evidence, "resolved", outcome, "policy", "", "policy")
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse request denied: " + reason + "."})
			denyResult(itemID, "Permission denied: "+reason)
			return nil
		}
		if verdict.deny != "" {
			return refuse(verdict.deny, "deny")
		}
		eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
		if reason := sharedPolicyNamedToolDenyReason(eff, verdict.tool); reason != "" {
			return refuse(reason, "deny")
		}
		if verdict.allowRO {
			if err := decide(a, true); err != nil {
				return err
			}
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
			return nil
		}
		if len(verdict.actions) > 0 && sharedPolicyDenied(eff, verdict.actions) {
			return refuse("an explicit project/global policy rule", "deny")
		}
		if codexFullAuto(opts) {
			_, card.Floor = sharedUnliftedFloorMatch(eff, verdict.tool, verdict.preview)
			card.PolicyAskNote, card.PolicyAsk = policyAskMatch(eff, verdict.tool, verdict.preview)
			if card.PolicyAsk {
				card.approvalPolicyCause = CauseAskRule
			}
			guarded := opts
			guarded.Autonomy = AutonomyGuarded
			if a.Subject.Kind == "shell" && !card.Floor && !card.PolicyAsk && eff.ApprovalSourceError() == nil &&
				museChoiceFor(a.Choices, true) != "" &&
				(codexGuardedAllowsWithPolicy(eff, guarded, verdict.tool, verdict.preview, verdict.actions, false) ||
					len(verdict.actions) > 0 && ordinaryFullCommandAllowed(eff, verdict.preview)) {
				if err := decide(a, true); err != nil {
					return err
				}
				recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
				return nil
			}
		}
		var grantMatch sharedGrantMatch
		var grantErr error
		if !card.Floor && !card.PolicyAsk {
			grantMatch, grantErr = sharedGrantsAllow(opts.Project, opts.approvalConversation, verdict.actions)
		}
		if grantErr != nil {
			recordApproval(evidence, "resolved", "other", "provider", "", "provider")
			return fmt.Errorf("shared permissions: %w", grantErr)
		}
		if !card.Floor && !card.PolicyAsk && (grantMatch.allowed || (grantMatch.inactiveReason == "" && legacyCommandAllowedByPolicy(eff, verdict.actions))) {
			if err := decide(a, true); err != nil {
				return err
			}
			recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed by shared permission: " + sharedPattern(verdict.actions)})
			return nil
		}
		if !opts.InteractiveApproval || opts.approvalDecisions == nil || (grantMatch.inactiveReason != "" && !sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)) {
			if grantMatch.inactiveReason != "" {
				return refuse(grantMatch.inactiveReason, "deny")
			}
			return refuse("no approval channel is watching this run; ask folds into deny", "deny")
		}
		if grantMatch.inactiveReason != "" {
			card.PolicyAsk, card.PolicyAskNote = true, grantMatch.inactiveReason
			card.approvalPolicyCause = CauseSavedGrant
		}
		card.ConfirmID = approvalID
		if !card.Floor {
			card.Pattern = suggestAllowPattern(card.Tool, verdict.preview)
		}
		p := &musePending{approval: a, actions: verdict.actions, card: card, expires: time.Now().Add(approvalTimeout), evidence: evidence}
		pending = append(pending, p)
		known[a.ApprovalID] = p
		if len(pending) == 1 {
			present(p)
		}
		return nil
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		var msg museRPC
		if len(backlog) > 0 {
			msg, backlog = backlog[0], backlog[1:]
		} else {
			select {
			case <-ctx.Done():
				stopWrite()
				pipe, deadlineOK := peer.stdin.(interface{ SetWriteDeadline(time.Time) error })
				deadline := time.Now().Add(ownedPeerStopGrace)
				if owner != nil && (!deadlineOK || pipe.SetWriteDeadline(deadline) != nil) {
					return sid, ctx.Err()
				}
				_, interruptErr := send("turn/interrupt", map[string]any{"commandId": museCommandID(), "sessionId": sid, "turnId": turnID})
				var pendingErr error
				for len(pending) > 0 {
					pendingErr = resolveCard(pending[0], false, "resolved", "cancelled", "session_end", "")
					if pendingErr != nil {
						break
					}
				}
				// Keep reading until the turn's own terminal, bounded. The wait
				// uses its own clock: ctx and the owner's ctx are already done.
				if interruptErr == nil && pendingErr == nil {
					waitCtx, stopWait := context.WithTimeout(context.WithoutCancel(ctx), museInterruptWait)
					acked := museStopAcknowledged(waitCtx, incoming, sid, turnID, time.Now().Add(museInterruptWait))
					stopWait()
					if acked {
						keepPeerAfterStop = owner != nil && deadlineOK && pipe.SetWriteDeadline(time.Time{}) == nil
						return sid, ctx.Err()
					}
				}
				return sid, fmt.Errorf("Meta Muse process cancelled; graceful protocol acknowledgement unverified: %w", ctx.Err())
			case d := <-opts.approvalDecisions:
				if len(pending) == 0 || pending[0].card.ConfirmID != d.ConfirmID {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse approval reply did not match the pending request; ignored."})
					continue
				}
				p := pending[0]
				approved := false
				if d.Decision == "allow" {
					switch {
					case museChoiceFor(p.approval.Choices, true) == "":
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse offered no supported allow-once option; request denied."})
					case d.Scope == "":
						approved = true
					case p.card.Floor:
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "This command requires a one-time approval."})
					case len(p.actions) == 0:
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "This Meta Muse request has no precise cross-provider grant shape. It was denied; retry with Allow once."})
					case grantsRestricted(p.actions) && d.Scope != "session":
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "A standing allowance of a guardrail command is a disclosed policy lift, not a grant: use `commandem policy add unsafe_allow ...`. Request denied; retry with Allow once."})
					case sharedPolicyDenied(effectiveChatSessionPolicy(ctx, opts.WorkingDir), p.actions):
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Request denied by an explicit project/global policy rule."})
					default:
						actions := generalizeCommandActions(p.actions, d.Pattern)
						if err := policy.AddGrant(opts.Project, opts.approvalConversation, museProvider, d.Scope, actions); err != nil {
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission was not saved: " + err.Error() + ". Request denied; retry with Allow once."})
						} else {
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission saved (" + d.Scope + "): " + sharedPattern(actions)})
							approved = true
						}
					}
				} else if d.Decision != "deny" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Unsupported Meta Muse approval decision was denied."})
				}
				outcome := "deny"
				if approved {
					outcome = "allow"
				}
				item := p.card.ToolID
				if err := resolveCard(p, approved, "resolved", outcome, d.Source, d.Scope); err != nil {
					return sid, err
				}
				if !approved {
					denyResult(item, "Permission denied")
				}
				continue
			case <-ticker.C:
				if len(pending) > 0 && time.Now().After(pending[0].expires) {
					p := pending[0]
					item := p.card.ToolID
					if err := resolveCard(p, false, "expired", "timeout", "timeout", ""); err != nil {
						return sid, err
					}
					denyResult(item, "Permission timed out")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse approval timed out and was denied."})
				}
				continue
			case m, ok := <-incoming:
				if !ok {
					return sid, museEOFError(ctx, readErr)
				}
				msg = m
			}
		}

		// Server-initiated requests (they carry an id and a method).
		if len(msg.ID) > 0 && msg.Method != "" {
			switch msg.Method {
			case "approval/request":
				if err := reply(msg.ID, map[string]any{}); err != nil {
					return sid, err
				}
				var a museApproval
				if json.Unmarshal(msg.Params, &a) == nil {
					if err := onApproval(a); err != nil {
						return sid, err
					}
				}
			default:
				// userInput/request and anything unknown: no capability granted.
				if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Commandem does not support this Meta Muse client request; no capability granted"}}); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse requested an unsupported interaction (" + msg.Method + "). No capability was granted."})
			}
			continue
		}
		// Responses to requests sent during the turn.
		if msg.Method == "" && len(msg.ID) > 0 {
			switch {
			case string(msg.ID) == string(turnReqID):
				if msg.Error != nil {
					return sid, museRequestError("turn/start", msg)
				}
				var started struct {
					TurnID string `json:"turnId"`
				}
				_ = json.Unmarshal(msg.Result, &started)
				turnID = started.TurnID
			default:
				var idText string
				_ = json.Unmarshal(msg.ID, &idText)
				if approvalID, ok := decideReq[idText]; ok {
					delete(decideReq, idText)
					if msg.Error != nil {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse rejected an approval decision (" + museErrKind(msg) + "); the request was not applied."})
						delete(decided, approvalID)
					}
				}
			}
			continue
		}

		switch msg.Method {
		case "approval/requested", "approval/updated":
			var a museApproval
			if json.Unmarshal(msg.Params, &a) == nil {
				_, carded := known[a.ApprovalID]
				_, ours := decided[a.ApprovalID]
				if a.SessionID == sid && a.ApprovalID != "" && !carded && !ours &&
					museChoiceFor(a.Choices, true) == "" && museChoiceFor(a.Choices, false) == "" {
					// Nothing here for a person to answer (Muse's own judge or a
					// rule is reviewing it): never answer it with a deny, and never
					// end the turn. Observe it; approval/resolved discloses who
					// settled it. A later update that offers choices still cards.
					markApproval(a)
					if !observedApprovals[a.ApprovalID] {
						observedApprovals[a.ApprovalID] = true
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse is reviewing a request itself (its judge or a saved rule); Commandem has nothing to answer. The outcome is disclosed when Muse settles it."})
					}
				} else if err := onApproval(a); err != nil {
					return sid, err
				}
			}
		case "approval/resolved":
			var r struct {
				museApproval
				Decision   string `json:"decision"`
				ResolvedBy string `json:"resolvedBy"`
			}
			if json.Unmarshal(msg.Params, &r) != nil || r.SessionID != sid {
				continue
			}
			markApproval(r.museApproval)
			if p, ok := known[r.ApprovalID]; ok {
				// Settled elsewhere (judge, a saved rule, another client).
				recordApproval(p.evidence, "resolved", "other", "provider", "", "provider")
				emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
				dropPending(r.ApprovalID)
			}
			if _, ours := decided[r.ApprovalID]; !ours && r.ResolvedBy != "user" {
				// Muse settled a call Commandem never carded: disclose, because
				// the shared denylist/grants did not see it.
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Meta Muse settled a request itself (" + r.ResolvedBy + ": " + r.Decision + ") before Commandem's approval gate; Commandem's shared policy did not evaluate it."})
			}
		case "item/started", "item/completed":
			var p struct {
				SessionID string   `json:"sessionId"`
				Item      museItem `json:"item"`
			}
			if json.Unmarshal(msg.Params, &p) != nil || p.SessionID != sid {
				continue
			}
			it := p.Item
			switch it.Kind {
			case "agentMessage":
				if it.MessagePhase == "commentary" || it.MessagePhase == "finalAnswer" || it.MessagePhase == "" {
					agentItems[it.ItemID] = true
				}
				if msg.Method == "item/completed" && it.Text != "" && !deltaItems[it.ItemID] {
					emit(ChatEvent{Event: "message", Ts: nowRFC(), Role: "assistant", Text: it.Text})
				}
			case "toolCall":
				label := it.DisplayLabel.Neutral
				if label == "" {
					label = it.Tool
				}
				if msg.Method == "item/started" && !toolSeen[it.ItemID] {
					toolSeen[it.ItemID] = true
					emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: label, ToolID: it.ItemID, ToolInput: cappedToolText(it.Args)})
				}
				if msg.Method == "item/completed" && !toolDone[it.ItemID] {
					if !toolSeen[it.ItemID] {
						toolSeen[it.ItemID] = true
						emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: label, ToolID: it.ItemID, ToolInput: cappedToolText(it.Args)})
					}
					toolDone[it.ItemID] = true
					failed := it.Status != "completed"
					// A provider can complete a mutation without sending an approval
					// event. Disclose the gap without claiming it can be undone.
					if !failed && (it.Tool == "" || !museReadOnlyTools[it.Tool]) &&
						!approvalItems[it.ItemID] && !approvalCalls[it.CallID] {
						name := it.Tool
						if name == "" {
							name = "an unnamed tool"
						}
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), ToolID: it.ItemID,
							Text: "Muse ran " + name + " without asking Commandem"})
					}
					text := it.VisibleOutput
					if text == "" && failed {
						text = it.FailureReason
					}
					if text == "" {
						text = label + ": " + it.Status
					}
					fk := ""
					if failed {
						fk = classifyToolFailure(text, nil)
					}
					emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: it.ItemID, Text: cappedToolText(text), ToolError: failed, FailureKind: fk})
				}
			}
		case "item/delta":
			var d struct {
				SessionID string `json:"sessionId"`
				ItemID    string `json:"itemId"`
				Field     string `json:"field"`
				Delta     string `json:"delta"`
			}
			if json.Unmarshal(msg.Params, &d) != nil || d.SessionID != sid {
				continue
			}
			if d.Field == "text" && agentItems[d.ItemID] && d.Delta != "" {
				deltaItems[d.ItemID] = true
				emit(ChatEvent{Event: "delta", Ts: nowRFC(), Text: d.Delta})
			}
		case "session/tokenUsage":
			var u struct {
				SessionID string `json:"sessionId"`
				TurnID    string `json:"turnId"`
				Usage     struct {
					Input  int `json:"inputTokens"`
					Output int `json:"outputTokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(msg.Params, &u) == nil && u.SessionID == sid && (turnID == "" || u.TurnID == turnID) {
				inputTokens += u.Usage.Input
				outputTokens += u.Usage.Output
				usageReported = true
			}
		case "turn/completed":
			var c struct {
				SessionID string `json:"sessionId"`
				TurnID    string `json:"turnId"`
				Terminal  string `json:"terminal"`
				Error     *struct {
					Kind      string `json:"kind"`
					Retryable bool   `json:"retryable"`
				} `json:"error"`
			}
			if json.Unmarshal(msg.Params, &c) != nil || c.SessionID != sid || (turnID != "" && c.TurnID != turnID) {
				continue
			}
			if len(pending) > 0 {
				return sid, fmt.Errorf("Meta Muse completed a turn with unresolved approvals")
			}
			switch c.Terminal {
			case "completed":
				emit(ChatEvent{Event: "result", Ts: nowRFC(), Session: sid, UsageReported: &usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, StopReason: "completed"})
				return sid, nil
			case "cancelled":
				return sid, fmt.Errorf("Meta Muse turn was cancelled")
			default:
				kind := ""
				if c.Error != nil {
					kind = c.Error.Kind
				}
				if kind == "authRequired" {
					return sid, fmt.Errorf("Meta Muse sign-in is required: run `commandem model --agent muse --sign-in`, then retry")
				}
				return sid, &museTurnFailure{stage: "turn (" + museSafeKind(kind) + ")"}
			}
		}
	}
}

// museSafeKind returns a provider error kind only if it is a plain
// identifier, so a hostile or malformed value cannot inject text.
func museSafeKind(kind string) string {
	if kind == "" || len(kind) > 40 {
		return "unknown"
	}
	for _, r := range kind {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return "unknown"
		}
	}
	return kind
}

func museErrKind(msg museRPC) string {
	var data struct {
		Kind string `json:"kind"`
	}
	if msg.Error != nil {
		_ = json.Unmarshal(msg.Error.Data, &data)
	}
	return museSafeKind(data.Kind)
}

// museRequestError names the failed method and the protocol's own error kind
// but never the free-text message, which a provider may have tainted.
func museRequestError(method string, msg museRPC) error {
	if museErrKind(msg) == "authRequired" {
		return fmt.Errorf("Meta Muse sign-in is required: run `commandem model --agent muse --sign-in`, then retry")
	}
	return &museTurnFailure{stage: method + " (" + museErrKind(msg) + ")"}
}

// museTurnAgent is the TurnAgent binding for "muse". Like grok it has no plain
// resume-per-turn transport (`muse exec` carries no approval round trip), so
// runAgentTurnPreflighted intercepts it unconditionally before Command runs.
type museTurnAgent struct{}

func (museTurnAgent) Name() string { return "muse" }

func (museTurnAgent) Command(ctx context.Context, workingDir, _, _, _, _, _ string) *exec.Cmd {
	msg := "muse: internal error -- Meta Muse has no plain transport and runAgentTurnPreflighted should have intercepted this turn before Command was called; please report this"
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "echo "+shellQuote(msg)+" >&2; exit 1")
	cmd.Dir = workingDir
	return cmd
}

func (museTurnAgent) MapEvent([]byte, time.Time) ([]ChatEvent, string) { return nil, "" }

// museEOFError turns the reader's EOF into the right error. CommandContext
// kills the child on cancel, so EOF can arrive before ctx.Done() is selected: a
// cancelled turn is reported as cancelled, not as a disconnect.
func museEOFError(ctx context.Context, readErr <-chan error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("Meta Muse process cancelled; graceful protocol acknowledgement unverified: %w", ctx.Err())
	}
	return fmt.Errorf("Meta Muse disconnected before turn completion: %w", <-readErr)
}

func loadMuseChatHistory(ctx context.Context, opts ChatOpts, resume string, emit func(ChatEvent)) (string, error) {
	if err := museAdmissionFor(opts, resume, true); err != nil {
		return resume, err
	}
	if err := safegit.VerifyDir(opts.WorkingDir); err != nil {
		return resume, err
	}
	release, err := cliupdate.BeginAgentUse(museProvider)
	if err != nil {
		return resume, err
	}
	defer release()
	closeSlot, err := acquireAgentTurnSlot(ctx, museProvider, opts, emit)
	if err != nil {
		return resume, err
	}
	defer closeSlot()
	peer, err := openMusePeer(ctx, opts, false)
	if err != nil {
		return resume, err
	}
	sid, err := initializeMuseSession(ctx, peer, opts, resume, true, emit)
	if err != nil {
		peer.close()
		return resume, err
	}
	if childCredentialsBound(ctx) {
		peer.close()
	} else {
		opts.musePeerOwner.peer = peer
	}
	return sid, nil
}

const museAskWriteNotice = "Meta Muse can approve file writes inside the project by its own rules in Ask mode, with no approval card. Commandem reports each completed tool call Muse runs without asking it."

// museReadOnlyTools are the Muse tools known not to change anything. Every
// other completed toolCall item that never reached Commandem's gate is
// reported, including one with no tool name (fail closed: an unknown or
// missing name counts as a possible write, KI-035).
var museReadOnlyTools = map[string]bool{"read_file": true}

var museAskDisclosedSessions sync.Map

func museAskDisclosed(dir, sid string) bool {
	_, seen := museAskDisclosedSessions.LoadOrStore(dir+"\x00"+sid, true)
	return !seen
}
