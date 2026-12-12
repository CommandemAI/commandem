package agents

// The generic Agent Client Protocol (ACP, https://agentclientprotocol.com)
// engine. Extracted from geminiacp.go (roadmap Mission 806,
// the 2026 10 14 paseo superiority note (internal)): Gemini's watched-turn adapter
// was the first, and so far only, ACP-speaking CLI Commandem drove, but
// almost none of its logic is actually Gemini-specific -- session lifecycle,
// tool-call/permission wire shapes, usage accounting, and the shared grant/
// policy gate are all ACP-SPEC shapes, the same for any compliant CLI. Only
// process launch (binary resolution, sandbox/env/proxy) and vendor-specific
// error-message sniffing differ per agent, so those are the only two things
// acpConfig parameterizes. runGeminiApprovalTurn (geminiacp.go) and
// runCustomACPTurn (acpcustom.go, a user-declared CLI via internal/acpagent)
// are now both thin bindings of runACPApprovalTurn below. Gemini's own tests
// (geminiacp_test.go) are unchanged and must stay green -- this file moves
// code, it does not change Gemini's observable behavior.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/safegit"
)

// acpConfig parameterizes the generic engine per ACP-speaking CLI.
type acpConfig struct {
	observeSessionResult func(json.RawMessage) // optional discovery receiver
	// confineWrites refuses (before any card) a file-mutating tool call whose
	// resolved path lies outside the project root. Off for adapters whose
	// outside-project one-time approval is an intended affordance.
	confineWrites bool
	// provider is the grant/evidence attribution string -- stored verbatim
	// in policy grants (policy.AddGrant) and approval evidence
	// (newApprovalEvidence), never validated against a closed vocabulary
	// (approvalProvider falls back to "other"/"acp" for an unrecognized
	// value, see approvalevidence.go). "gemini" for the built-in adapter; a
	// custom profile's acpagent.RoutingName ("acp:<name>") otherwise, so a
	// shared grant is traceable to exactly which declared CLI earned it.
	provider string
	// display is the human label used in notices ("Gemini CLI"; a custom
	// profile's acpagent.Profile.DisplayLabel() otherwise).
	display string
	// firstResponseTimeout, when positive, ends a turn whose CLI sends nothing
	// at all after session/prompt (see geminiwatchdog.go).
	firstResponseTimeout func() time.Duration
	// noResponse builds the error for that timeout (or an early stderr-proven
	// failure) from the stderr seen so far; cleanStderr tidies stderr for the
	// error excerpt; stderrFailing reports stderr proving a failing call;
	// promptError maps a prompt-level JSON-RPC error message to a better
	// error (nil result keeps the generic one). All optional.
	noResponse    func(wait time.Duration, workingDir, stderr string) error
	cleanStderr   func(string) string
	stderrFailing func(string) bool
	promptError   func(message string) error
	// buildCommand launches one ACP child for this turn: resolve the
	// binary, apply sandbox/env/proxy, and return the *exec.Cmd plus a
	// cleanup func (closed proxies/temp dirs), called exactly once when the
	// turn ends regardless of outcome.
	buildCommand func(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error)
	onSpawn      func(*exec.Cmd) // optional disclosure after a successful process start
	// mapRequestError translates one ACP JSON-RPC error into an actionable
	// Go error (vendor-specific auth/quota message sniffing). nil falls
	// back to a generic wrap naming the display label and method.
	mapRequestError func(method, message string) error
	// validateInitialize optionally admits a provider contract before creating a session.
	// nil preserves the existing Gemini/custom ACP negotiation.
	validateInitialize func(json.RawMessage) error
	// requireLoadCapability enforces ACP capability negotiation for generic
	// peers. Built-in adapters can retain separately qualified contracts.
	requireLoadCapability bool
}

func (c acpConfig) requestError(method, message string) error {
	if c.mapRequestError != nil {
		return c.mapRequestError(method, message)
	}
	detail := oneLineWordsTrunc(message, 1000)
	return fmt.Errorf("%s ACP %s: %s", c.display, method, detail)
}

type acpRPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type acpContent struct {
	Type    string `json:"type"`
	Path    string `json:"path"`
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type acpToolCall struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Content    []acpContent    `json:"content"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	Locations  []struct {
		Path string `json:"path"`
		Line *int   `json:"line"`
	} `json:"locations"`
}

type acpPermission struct {
	SessionID string      `json:"sessionId"`
	ToolCall  acpToolCall `json:"toolCall"`
	Options   []struct {
		OptionID string `json:"optionId"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
	} `json:"options"`
}

type acpPending struct {
	actions   []policy.GrantAction
	request   acpRPC
	card      ChatEvent
	options   acpPermission
	expires   time.Time
	evidence  *interactionevents.ApprovalLifecycle
	presented bool
}

func acpOption(p acpPermission, kinds ...string) string {
	for _, kind := range kinds {
		for _, option := range p.Options {
			if option.Kind == kind {
				return option.OptionID
			}
		}
	}
	return ""
}

func acpToolLabel(call acpToolCall) string {
	switch call.Kind {
	case "execute":
		return "Bash"
	case "edit", "delete", "move":
		return "Edit"
	case "fetch":
		return "WebFetch"
	}
	if call.Title != "" {
		return call.Title
	}
	return "Tool"
}

func acpPreview(call acpToolCall) (preview, diff string, paths []string) {
	preview = strings.TrimSpace(call.Title)
	seen := map[string]bool{}
	addPath := func(path string) {
		path = strings.TrimSpace(path)
		if path != "" && !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	for _, loc := range call.Locations {
		addPath(loc.Path)
	}
	for _, content := range call.Content {
		switch content.Type {
		case "content":
			if text := strings.TrimSpace(content.Content.Text); text != "" && !strings.Contains(preview, text) {
				preview += "\n" + text
			}
		case "diff":
			addPath(content.Path)
			diff += content.Path + "\n--- before\n" + content.OldText + "\n+++ after\n" + content.NewText + "\n"
		}
	}
	for _, path := range paths {
		if !strings.Contains(preview, path) {
			preview += "\n" + path
		}
	}
	return strings.TrimSpace(preview), strings.TrimSpace(diff), paths
}

// acpRawInputPaths pulls file paths out of a tool call's rawInput. Real Grok
// Build (1.0.77) sends {"file_path": ...} (older shapes: path, target_file...).
func acpRawInputPaths(raw json.RawMessage) []string {
	var in map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &in) != nil {
		return nil
	}
	var out []string
	for _, key := range []string{"file_path", "path", "filePath", "target_file", "old_path", "new_path", "source_path", "destination_path"} {
		if v, ok := in[key].(string); ok && strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// acpTitlePaths extracts backtick-quoted absolute paths from a title such as
// "Write `/tmp/x/out.txt`", the only path-bearing field a real Grok permission
// request is guaranteed to carry.
func acpTitlePaths(title string) []string {
	var out []string
	parts := strings.Split(title, "`")
	for i := 1; i < len(parts); i += 2 {
		if p := strings.TrimSpace(parts[i]); filepath.IsAbs(p) {
			out = append(out, p)
		}
	}
	return out
}

// acpOutsideWritePaths returns the mutated paths of an edit/delete/move call
// that resolve (symlink-safe, via policy.ResolveLiteralPath, the same resolver
// the grant and Antigravity control checks use) outside root. Paths are
// gathered from every field a provider may use (locations, diff content,
// rawInput, title) on both the permission request and the earlier
// tool_call/tool_call_update state for the same call, because the real
// permission request can omit locations and content. A path that cannot be
// resolved is treated as outside: the gate fails closed. A call that exposes
// no path at all is left to the human card (unchanged behavior).
func acpOutsideWritePaths(root string, call, prior acpToolCall) []string {
	kind := call.Kind
	if kind == "" {
		kind = prior.Kind
	}
	switch kind {
	case "edit", "delete", "move":
	default:
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	add := func(list ...string) {
		for _, p := range list {
			if p = strings.TrimSpace(p); p != "" && !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	for _, c := range []acpToolCall{call, prior} {
		_, _, got := acpPreview(c)
		add(got...)
		add(acpRawInputPaths(c.RawInput)...)
	}
	add(acpTitlePaths(call.Title)...)
	resolvedRoot, rootErr := policy.ResolveLiteralPath("", root)
	var outside []string
	for _, p := range paths {
		if rootErr != nil {
			outside = append(outside, p)
			continue
		}
		resolved, err := policy.ResolveLiteralPath(resolvedRoot, p)
		if err != nil {
			outside = append(outside, p)
			continue
		}
		rel, err := filepath.Rel(resolvedRoot, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			outside = append(outside, p)
		}
	}
	return outside
}

func acpActions(root string, call acpToolCall) []policy.GrantAction {
	_, _, paths := acpPreview(call)
	switch call.Kind {
	case "execute":
		actions, err := policy.GrantCommand(root, root, acpCommandText(call))
		if err == nil {
			return actions
		}
	case "edit", "delete", "move":
		actions, err := policy.GrantFiles(root, paths)
		if err == nil {
			return actions
		}
	}
	return nil
}

func acpResultText(call acpToolCall) string {
	var parts []string
	for _, content := range call.Content {
		switch content.Type {
		case "content":
			if content.Content.Text != "" {
				parts = append(parts, content.Content.Text)
			}
		case "diff":
			parts = append(parts, "Updated "+content.Path)
		}
	}
	if len(parts) == 0 {
		if call.Status == "failed" {
			return call.Title + " failed"
		}
		return call.Title + ": " + call.Status
	}
	return strings.Join(parts, "\n")
}

// acpPeerOwner belongs to the chat proxy. Turns are serialized by its owner
// loop, which waits for the active turn before releasing the process.
type acpPeerOwner struct {
	ctx  context.Context
	peer *acpPeer
}

func (o *acpPeerOwner) close() {
	if o.peer != nil {
		o.peer.close()
		o.peer = nil
	}
}

type acpPeer struct {
	enc         *json.Encoder
	stdin       io.WriteCloser
	incoming    <-chan acpRPC
	readErr     <-chan error
	readDone    <-chan struct{}
	stderr      *codexStderr
	secret      string
	close       func()
	sid         string
	nextID      int
	initialized bool
	loadSession bool
	imagePrompt bool
	images      *acpPeerImages
}

var errACPImagePromptUnsupported = errors.New("ACP peer did not advertise image prompts; no part of this message was sent")

func (p *acpPeer) stderrText() string {
	text := string(p.stderr.snapshot())
	if p.secret != "" {
		text = strings.ReplaceAll(text, p.secret, "[redacted]")
	}
	return text
}

func openACPPeer(ctx context.Context, cfg acpConfig, opts ChatOpts, liveTurn bool) (*acpPeer, error) {
	cmd, closeProxy, err := cfg.buildCommand(ctx, opts)
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			closeProxy()
		}
	}()
	reapProcessGroup(cmd)
	stderr := &codexStderr{}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	var secret string
	if cfg.provider == "acp:copilot" && namedCopilotAccount(opts.Account) {
		for _, entry := range cmd.Environ() {
			if value, ok := strings.CutPrefix(entry, agentaccount.CopilotTokenEnv+"="); ok {
				secret = value
				break
			}
		}
	}
	if liveTurn {
		prepareProviderChild(ctx, cmd, cfg.provider, opts.Unattended)
		if secret != "" && childCredentialsBound(ctx) {
			// A project credential route must not replace the selected login.
			cmd.Env = copilotAccountEnv(cmd.Env, opts.AgentHome, secret)
		}
	} else {
		cmd.Env = childenv.WithoutChatLauncherControls(cmd.Environ())
	}
	if err = startReapedProcess(ctx, cmd); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	started = true
	if cfg.onSpawn != nil {
		cfg.onSpawn(cmd)
	}

	incoming := make(chan acpRPC, 16)
	readErr := make(chan error, 1)
	readDone := make(chan struct{})
	readCtx, stop := context.WithCancel(ctx)
	images := newACPPeerImages(cfg.provider, opts.Account, opts.acpCapabilityEmit)
	go func() {
		readFailure := error(io.EOF)
		defer func() {
			close(readDone)
			readErr <- readFailure
			close(incoming)
			images.revoke()
		}()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 16*1024*1024)
		for sc.Scan() {
			line := sc.Bytes()
			if secret != "" {
				line = bytes.ReplaceAll(line, []byte(secret), []byte("[redacted]"))
			}
			var msg acpRPC
			if err := json.Unmarshal(line, &msg); err != nil {
				readFailure = fmt.Errorf("invalid %s ACP JSON: %w", cfg.display, err)
				return
			}
			select {
			case incoming <- msg:
			case <-readCtx.Done():
				return
			}
		}
		if err := sc.Err(); err != nil {
			readFailure = err
		}
	}()
	return &acpPeer{
		enc: json.NewEncoder(stdin), stdin: stdin, incoming: incoming, readErr: readErr, readDone: readDone, stderr: stderr, secret: secret, images: images,
		close: func() {
			images.revoke()
			stop()
			_ = stdin.Close()
			_ = cmd.Cancel()
			_ = stdout.Close()
			_ = cmd.Wait()
			closeProxy()
		},
	}, nil
}

// initializeACPSession is shared by prompt startup and pre-ready display
// replay. The latter never sends a prompt or answers a tool request.
// acpReplayEventLimit bounds how many session/update notifications a
// session/load may replay before its response. A saved conversation streams
// one notification per chunk, so a modest history is hundreds of them; the
// byte cap below stays the real memory bound. Other requests (initialize,
// session/new) keep the small limit: they should not flood at all.
const acpReplayEventLimit = 50000

func initializeACPSession(ctx context.Context, peer *acpPeer, cfg acpConfig, opts ChatOpts, sid string, replay bool, emit func(ChatEvent)) (string, error) {
	enc, incoming, readErr := peer.enc, peer.incoming, peer.readErr
	var backlog []acpRPC
	backlogBytes := 0
	request := func(method string, params any) (json.RawMessage, error) {
		peer.nextID++
		id := fmt.Sprintf("commandem-%d", peer.nextID)
		encodedID, _ := json.Marshal(id)
		if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return nil, err
		}
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
				return nil, fmt.Errorf("%s ACP %s timed out", cfg.display, method)
			case msg, ok := <-incoming:
				if !ok {
					return nil, fmt.Errorf("%s ACP disconnected during %s: %w", cfg.display, method, <-readErr)
				}
				if msg.Method == "" && string(msg.ID) == string(encodedID) {
					if msg.Error != nil {
						return nil, cfg.requestError(method, msg.Error.Message)
					}
					return msg.Result, nil
				}
				if method == "session/load" && !replay {
					// The caller shows no history here (the chat preload
					// already did), so replayed updates are discarded.
					// Retaining them only to trip a limit lost the session.
					continue
				}
				limit := 128
				if method == "session/load" {
					limit = acpReplayEventLimit
				}
				backlogBytes += len(msg.Params) + len(msg.Result)
				if len(backlog) >= limit || backlogBytes > 16*1024*1024 {
					return nil, fmt.Errorf("%s ACP initialization event limit exceeded", cfg.display)
				}
				backlog = append(backlog, msg)
			}
		}
	}

	if !peer.initialized {
		result, err := request("initialize", map[string]any{
			"protocolVersion": 1,
			"clientInfo":      map[string]string{"name": "commandem", "version": "1"},
			"clientCapabilities": map[string]any{
				"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
				"terminal": false,
				"auth":     map[string]bool{"terminal": false},
			},
		})
		if err != nil {
			return sid, err
		}
		var initialized struct {
			ProtocolVersion   int `json:"protocolVersion"`
			AgentCapabilities struct {
				LoadSession        bool `json:"loadSession"`
				PromptCapabilities struct {
					Image bool `json:"image"`
				} `json:"promptCapabilities"`
			} `json:"agentCapabilities"`
		}
		if json.Unmarshal(result, &initialized) != nil || initialized.ProtocolVersion != 1 {
			return sid, fmt.Errorf("%s ACP negotiated an unsupported protocol version", cfg.display)
		}
		if cfg.validateInitialize != nil {
			if err := cfg.validateInitialize(result); err != nil {
				return sid, err
			}
		}
		peer.initialized = true
		peer.loadSession = initialized.AgentCapabilities.LoadSession
		peer.imagePrompt = initialized.AgentCapabilities.PromptCapabilities.Image
	}
	if len(opts.acpImages) != 0 && !peer.imagePrompt && !opts.acpAllowTextFallback {
		return sid, errACPImagePromptUnsupported
	}

	backlog = nil // Only session/load updates can produce history.
	sessionMethod := "session/new"
	sessionParams := map[string]any{"cwd": opts.WorkingDir, "mcpServers": []any{}}
	if sid != "" && cfg.requireLoadCapability && !peer.loadSession {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " cannot resume the saved session. Starting a new conversation."})
		sid = ""
	}
	if sid != "" {
		sessionMethod = "session/load"
		sessionParams["sessionId"] = sid
	}
	result, err := request(sessionMethod, sessionParams)
	if err != nil {
		if cfg.display == "Gemini CLI" {
			// ACP rejects an ineligible account at session/new with different
			// wording from the headless path; record it the same way.
			RecordGeminiIneligibleObservation(err.Error(), time.Now())
		}
		return sid, err
	}
	if sid == "" {
		var opened struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(result, &opened) != nil || opened.SessionID == "" {
			return sid, fmt.Errorf("%s ACP session/new returned no session ID", cfg.display)
		}
		sid = opened.SessionID
	}
	peer.sid = sid
	if cfg.observeSessionResult != nil {
		cfg.observeSessionResult(result)
	}
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: sid})
	if replay && sessionMethod == "session/load" {
		emitACPReplay(backlog, sid, emit)
	}
	return sid, nil
}

func emitACPReplay(notifications []acpRPC, sid string, emit func(ChatEvent)) {
	var prior ChatEvent
	var priorID string
	flush := func() {
		if prior.Text != "" {
			if event, visible := historicalDisplayEvent(prior); visible {
				emit(event)
			}
		}
	}
	for _, message := range notifications {
		if message.Method != "session/update" || len(message.ID) != 0 {
			continue
		}
		var params struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Kind      string `json:"sessionUpdate"`
				MessageID string `json:"messageId"`
				Timestamp string `json:"timestamp"`
				Content   struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"update"`
		}
		if json.Unmarshal(message.Params, &params) != nil || params.SessionID != sid ||
			params.Update.Content.Type != "text" || params.Update.Content.Text == "" {
			continue
		}
		row := params.Update
		var role string
		switch row.Kind {
		case "user_message_chunk":
			role = "user"
		case "agent_message_chunk":
			role = "assistant"
		default:
			continue
		}
		stamp := ""
		if _, err := time.Parse(time.RFC3339Nano, row.Timestamp); err == nil {
			stamp = row.Timestamp
		}
		if row.MessageID != "" && row.MessageID == priorID && role == prior.Role {
			prior.Text += row.Content.Text
			if prior.Ts == "" {
				prior.Ts = stamp
			}
			continue
		}
		flush()
		priorID = row.MessageID
		prior = ChatEvent{Event: "message", Role: role, Ts: stamp, Text: row.Content.Text, Historical: true}
	}
	flush()
}

// interruptPeerWrite bounds a turn's blocked writes without tying the
// child to the turn context. Join before attempting a protocol interrupt.
func interruptPeerWrite(ctx context.Context, stdin io.WriteCloser) func() {
	interrupted := make(chan struct{})
	stopInterrupt := context.AfterFunc(ctx, func() {
		defer close(interrupted)
		if pipe, ok := stdin.(interface{ SetWriteDeadline(time.Time) error }); ok &&
			pipe.SetWriteDeadline(time.Now()) == nil {
			return
		}
		_ = stdin.Close()
	})
	return sync.OnceFunc(func() {
		if !stopInterrupt() {
			<-interrupted
		}
	})
}

const ownedPeerStopGrace = 750 * time.Millisecond

// An interrupted prompt may still send updates while it stops. Discard
// those updates and keep the peer only on the matching terminal response.
func acpStopAcknowledged(ctx context.Context, incoming <-chan acpRPC, id []byte, deadline time.Time) bool {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return false
		case message, ok := <-incoming:
			if !ok {
				return false
			}
			if message.Method != "" || string(message.ID) != string(id) {
				continue
			}
			var result struct {
				StopReason string `json:"stopReason"`
			}
			return message.Error == nil && json.Unmarshal(message.Result, &result) == nil && result.StopReason == "cancelled"
		}
	}
}

// runACPApprovalTurn sends one prompt to the chat-owned peer when present.
// Other callers own a peer only for this turn. An unwatched permission request
// with no applicable policy or grant is refused without a card.
func runACPApprovalTurn(ctx context.Context, cfg acpConfig, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (sid string, retErr error) {
	sid = resume
	if verr := safegit.VerifyDir(opts.WorkingDir); verr != nil {
		return sid, fmt.Errorf("refusing to start a turn: %w", verr)
	}
	owner := opts.acpPeerOwner
	peer := (*acpPeer)(nil)
	processCtx := ctx
	if owner != nil {
		peer, processCtx = owner.peer, owner.ctx
		if peer != nil {
			select {
			case <-peer.readDone:
				// Reopen before any bytes of this turn are written. A peer
				// may close stdout while its stdin still accepts requests.
				owner.close()
				peer = nil
			default:
			}
		}
	}
	if peer == nil {
		var err error
		peer, err = openACPPeer(processCtx, cfg, opts, true)
		if err != nil {
			return sid, err
		}
		if owner != nil {
			owner.peer = peer
		}
	}
	keepPeerAfterStop := false
	defer func() {
		imageRefused := errors.Is(retErr, errACPImagePromptUnsupported)
		if owner == nil {
			peer.close()
		} else if retErr != nil && !keepPeerAfterStop && !imageRefused {
			owner.close()
		}
		if retErr != nil && !imageRefused {
			text := peer.stderrText()
			if cfg.cleanStderr != nil {
				text = cfg.cleanStderr(text)
			}
			if text = oneLineTrunc(text, 500); text != "" {
				retErr = fmt.Errorf("%w (%s)", retErr, text)
			}
		}
	}()

	// exec.CommandContext only watches the chat lifetime for an owned peer.
	// Interrupt a blocked turn write without waiting for the chat to close.
	stopWrite := func() {}
	if owner != nil {
		stopWrite = interruptPeerWrite(ctx, peer.stdin)
		defer stopWrite()
	}
	enc, incoming, readErr := peer.enc, peer.incoming, peer.readErr
	// A peer kept by resumed-history preload already confirmed its support.
	opts.acpAllowTextFallback = opts.acpAllowTextFallback && peer.sid == "" && strings.TrimSpace(prompt) != ""
	if peer.sid == "" {
		var err error
		sid, err = initializeACPSession(ctx, peer, cfg, opts, sid, false, emit)
		if err != nil {
			return sid, err
		}
	} else if resume != peer.sid {
		return sid, fmt.Errorf("%s ACP peer belongs to a different session", cfg.display)
	}
	peer.images.publish(peer.sid, peer.imagePrompt)
	images := opts.acpImages
	textOnlyFallback := len(images) != 0 && !peer.imagePrompt
	if textOnlyFallback {
		if !opts.acpAllowTextFallback {
			return sid, errACPImagePromptUnsupported
		}
		images = nil
	}

	peer.nextID++
	promptID := fmt.Sprintf("commandem-%d", peer.nextID)
	promptJSONID, _ := json.Marshal(promptID)
	if opts.PrivacyAuthorization != nil {
		if err := privacyPreflight(opts, cfg.provider, prompt, true, privacyRecoveryTurnScope(opts)); err != nil {
			return sid, err
		}
	}
	input := make([]any, 0, len(images)+1)
	if prompt != "" || len(images) == 0 {
		input = append(input, map[string]any{"type": "text", "text": prompt})
	}
	for _, image := range images {
		// JSON encodes []byte as base64. ACP consumes inline bytes, so
		// this route never needs to stage a local file or grant file access.
		input = append(input, map[string]any{"type": "image", "mimeType": http.DetectContentType(image), "data": image})
	}
	if err := enc.Encode(map[string]any{
		"jsonrpc": "2.0", "id": promptID, "method": "session/prompt",
		"params": map[string]any{"sessionId": sid, "prompt": input},
	}); err != nil {
		return sid, err
	}
	if len(opts.acpImages) != 0 && opts.onACPAttachedTurnSent != nil {
		opts.onACPAttachedTurnSent(sid)
	}
	if textOnlyFallback {
		emit(ChatEvent{
			Event: "notice", Ts: nowRFC(), Session: sid,
			Text: "This agent does not accept images. Sent the text only.",
		})
	}

	toolState := map[string]acpToolCall{}
	var pending []acpPending
	defer func() {
		for _, p := range pending {
			recordApproval(p.evidence, "resolved", "cancelled", "session_end", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		}
	}()
	replyPermission := func(p acpPending, optionID string, cancelled bool) error {
		outcome := map[string]any{"outcome": "cancelled"}
		if !cancelled {
			outcome = map[string]any{"outcome": "selected", "optionId": optionID}
		}
		return enc.Encode(map[string]any{"jsonrpc": "2.0", "id": p.request.ID, "result": map[string]any{"outcome": outcome}})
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
	resolve := func(index int, optionID string, cancelled bool, stage, outcome, source, scope string) error {
		p := pending[index]
		if err := replyPermission(p, optionID, cancelled); err != nil {
			return err
		}
		recordApproval(p.evidence, stage, outcome, source, scope, "shared_registry")
		emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		pending = append(pending[:index], pending[index+1:]...)
		if index == 0 && len(pending) > 0 {
			present(0)
		}
		return nil
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	approvalTimeout := permTimeout
	if opts.approvalTimeout > 0 {
		approvalTimeout = opts.approvalTimeout
	}
	promptSent := time.Now()
	heard := false
	for {
		var msg acpRPC
		select {
		case <-ctx.Done():
			stopWrite()
			cancel := map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]string{"sessionId": sid}}
			pipe, deadlineOK := peer.stdin.(interface{ SetWriteDeadline(time.Time) error })
			deadline := time.Now().Add(ownedPeerStopGrace)
			if owner == nil || deadlineOK && pipe.SetWriteDeadline(deadline) == nil {
				if err := enc.Encode(cancel); err != nil {
					return sid, ctx.Err()
				}
				for len(pending) > 0 {
					if err := resolve(0, "", true, "resolved", "cancelled", "session_end", ""); err != nil {
						return sid, ctx.Err()
					}
				}
				if owner != nil && acpStopAcknowledged(owner.ctx, incoming, promptJSONID, deadline) {
					keepPeerAfterStop = pipe.SetWriteDeadline(time.Time{}) == nil
				}
			}
			return sid, ctx.Err()
		case d := <-opts.approvalDecisions:
			if len(pending) == 0 || pending[0].card.ConfirmID != d.ConfirmID {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " approval reply did not match the pending request; ignored."})
				continue
			}
			p := pending[0]
			optionID := acpOption(p.options, "reject_once", "reject_always")
			cancelled := optionID == ""
			approved := false
			if d.Decision == "allow" {
				allowID := acpOption(p.options, "allow_once")
				if allowID == "" && d.Scope != "" {
					allowID = acpOption(p.options, "allow_always")
				}
				if allowID == "" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " offered no supported allow option; request denied."})
				} else if d.Scope == "" {
					optionID, cancelled = allowID, false
					approved = true
				} else if p.card.Floor {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "This command requires a one-time approval."})
				} else if len(p.actions) == 0 {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "This " + cfg.display + " request has no precise cross-provider grant shape. It was denied; retry with Allow once."})
				} else if grantsRestricted(p.actions) && d.Scope != "session" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "A standing allowance of a guardrail command is a disclosed policy lift, not a grant: use `commandem policy add unsafe_allow ...`. Request denied; retry with Allow once."})
				} else if sharedPolicyDenied(effectiveChatSessionPolicy(ctx, opts.WorkingDir), p.actions) {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Request denied by an explicit project/global policy rule."})
				} else {
					actions := generalizeCommandActions(p.actions, d.Pattern)
					if err := policy.AddGrant(opts.Project, opts.approvalConversation, cfg.provider, d.Scope, actions); err != nil {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission was not saved: " + err.Error() + ". Request denied; retry with Allow once."})
					} else {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission saved (" + d.Scope + "): " + sharedPattern(actions)})
						optionID, cancelled = allowID, false
						approved = true
					}
				}
			} else if d.Decision != "deny" {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Unsupported " + cfg.display + " approval decision was denied."})
			}
			outcome := "deny"
			if approved {
				outcome = "allow"
			}
			if err := resolve(0, optionID, cancelled, "resolved", outcome, d.Source, d.Scope); err != nil {
				return sid, err
			}
			if !approved {
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: p.card.ToolID, Text: "Permission denied", ToolError: true, FailureKind: classifyToolFailure("Permission denied", nil)})
			}
			continue
		case <-ticker.C:
			if !heard && cfg.firstResponseTimeout != nil {
				if wait := cfg.firstResponseTimeout(); wait > 0 && time.Since(promptSent) > wait {
					if cfg.noResponse != nil {
						return sid, cfg.noResponse(wait, opts.WorkingDir, peer.stderrText())
					}
					return sid, fmt.Errorf("%s sent no response for %s after the turn started", cfg.display, wait)
				}
			}
			if len(pending) > 0 && time.Now().After(pending[0].expires) {
				p := pending[0]
				optionID := acpOption(p.options, "reject_once", "reject_always")
				if err := resolve(0, optionID, optionID == "", "expired", "timeout", "timeout", ""); err != nil {
					return sid, err
				}
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: p.card.ToolID, Text: "Permission timed out", ToolError: true, FailureKind: classifyToolFailure("Permission timed out", nil)})
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " approval timed out and was denied."})
			}
			continue
		case m, ok := <-incoming:
			if !ok {
				return sid, fmt.Errorf("%s ACP disconnected before turn completion: %w", cfg.display, <-readErr)
			}
			msg = m
			if acpModelProgress(m) {
				heard = true
			}
		}

		if msg.Method == "session/request_permission" && len(msg.ID) > 0 {
			var permission acpPermission
			if json.Unmarshal(msg.Params, &permission) != nil || permission.SessionID != sid || permission.ToolCall.ToolCallID == "" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}})
				continue
			}
			if len(pending) >= 16 {
				return sid, fmt.Errorf("%s pending approval limit exceeded", cfg.display)
			}
			call := acpMapDescriptor(permission.ToolCall)
			prior := toolState[call.ToolCallID]
			toolState[call.ToolCallID] = call
			preview, diff, _ := acpPreview(call)
			card := ChatEvent{Event: "confirm", Ts: nowRFC(), Tool: acpToolLabel(call), ToolID: call.ToolCallID, ToolInput: cappedToolText(preview), Diff: cappedToolText(diff), approvalAuditInput: preview}
			emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: card.Tool, ToolID: card.ToolID, ToolInput: card.ToolInput})
			actions := acpActions(opts.WorkingDir, call)
			if cfg.confineWrites {
				if outside := acpOutsideWritePaths(opts.WorkingDir, call, prior); len(outside) > 0 {
					optionID := acpOption(permission, "reject_once", "reject_always")
					p := acpPending{request: msg, options: permission}
					if err := replyPermission(p, optionID, optionID == ""); err != nil {
						return sid, err
					}
					evidence := newApprovalEvidence(cfg.provider+"-"+interactionevents.NewID(), opts.Project, sid, cfg.provider, opts.Account, card.Tool, opts.Incognito)
					recordApproval(evidence, "requested", "", "provider", "", "provider")
					recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " write outside the project root refused before asking: " + outside[0]})
					emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied: path is outside the project root", ToolError: true, FailureKind: classifyToolFailure("Permission denied", nil)})
					continue
				}
			}
			approvalID := cfg.provider + "-" + interactionevents.NewID()
			evidence := newApprovalEvidence(approvalID, opts.Project, sid, cfg.provider, opts.Account, card.Tool, opts.Incognito)
			recordApproval(evidence, "requested", "", "provider", "", "provider")
			eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
			if reason := sharedPolicyNamedToolDenyReason(eff, card.Tool); reason != "" {
				optionID := acpOption(permission, "reject_once", "reject_always")
				p := acpPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, optionID == ""); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " request denied: " + reason + "."})
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied: " + reason, ToolError: true, FailureKind: classifyToolFailure("Permission denied: "+reason, nil)})
				continue
			}
			if len(actions) > 0 && sharedPolicyDenied(eff, actions) {
				optionID := acpOption(permission, "reject_once", "reject_always")
				p := acpPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, optionID == ""); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " request denied by an explicit project/global policy rule."})
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied by project policy", ToolError: true, FailureKind: classifyToolFailure("Permission denied by project policy", nil)})
				continue
			}
			custom := strings.HasPrefix(cfg.provider, "acp:")
			watchedFull := (custom || cfg.provider == "grok") && codexFullAuto(opts)
			unliftedFloor := false
			if watchedFull {
				cmdText := acpCommandText(call)
				// A read-only python3 heredoc arrives wrapped as Execute `...`,
				// which hides the heredoc terminator from the candidate
				// scanner and made its body text look like commands. Judge the
				// unwrapped command, only when it provably reads.
				pyReadOnly := card.Tool == "Bash" && pythonReadOnlyHeredoc(unwrapExecuteTitle(cmdText))
				if pyReadOnly {
					cmdText = unwrapExecuteTitle(cmdText)
				}
				floorTool := card.Tool
				if floorTool != "Edit" && floorTool != "WebFetch" && call.Kind != "read" && call.Kind != "search" && call.Kind != "list" {
					// A title-style descriptor with no usable command still has
					// its text checked against the floor.
					floorTool = "Bash"
				}
				_, unliftedFloor = sharedUnliftedFloorMatch(eff, floorTool, cmdText)
				if !unliftedFloor && !pyReadOnly && cmdText != call.Title {
					// The display title is judged as before; the descriptor's
					// own command only ever adds scrutiny.
					_, unliftedFloor = sharedUnliftedFloorMatch(eff, floorTool, call.Title)
				}
				// A protected name in the command text (hooks, .agents) is only a
				// hint. Outside Ask mode resolve the real targets: a hit is denied
				// with a reason, no hit is allowed and disclosed. Never a card
				// (owner rule 2026-12-09).
				nameResolved := false
				var nameHits []agentpolicy.Hit
				screen := ""
				if card.Tool == "Bash" {
					screen = fullAutoScreen(eff, cmdText)
				}
				if card.Tool == "Bash" && !unliftedFloor && screen != "floor" && (namesProtectedPath(cmdText) || screen == "protected") && !floorSuspect(cmdText) {
					note, disclosedHits := namedStopFor(eff, opts.WorkingDir, "Bash", "", cmdText, false, false)
					if note == "" && !provablyReadOnlyNamed(cmdText) {
						// The classifier found nothing, but it cannot judge this
						// command (unknown variable, ln, --config-env ...): keep
						// the stop, as a deny in Full.
						note = "cannot resolve the target near a protected path"
					}
					// The owner's own Ask rule still cards in Full: a built-in
					// heuristic alone never cards, but it must not preempt a
					// user-set rule.
					if _, userAsk := policyAskMatch(eff, "Bash", cmdText); userAsk {
						note = ""
					}
					if note != "" {
						reason := "command targets a protected path: " + note
						if note == "cannot resolve the target near a protected path" {
							reason = note
						}
						optionID := acpOption(permission, "reject_once", "reject_always")
						p := acpPending{request: msg, options: permission}
						if err := replyPermission(p, optionID, optionID == ""); err != nil {
							return sid, err
						}
						recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "deny", Reason: reason, Cause: CauseBuiltinCheck,
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " request denied: " + reason + "."})
						emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied: " + reason, ToolError: true, FailureKind: classifyToolFailure("Permission denied: "+reason, nil)})
						continue
					}
					nameResolved = true
					nameHits = disclosedHits
				}
				// Watched peers keep workspace confinement and explicit policy.
				sourceErr := eff.ApprovalSourceError()
				ordinaryCommand := card.Tool == "Bash" && (len(actions) > 0 || pyReadOnly) &&
					ordinaryFullCommandAllowed(eff, cmdText)
				ordinary := ordinaryCommand
				if card.Tool == "Bash" && len(actions) > 0 && fullOutwardAllowed(eff, cmdText) {
					// git push / gh / curl / wget and owner-lifted entries.
					ordinary = true
				}
				if card.Tool == "Bash" && (!nameResolved && agyMayReachProtected(cmdText, false) || screen == "floor" || screen == "protected" && !nameResolved) {
					// A glob or expansion beside a protected path (hooks,
					// .agents) is never ordinary, even when it parses.
					ordinary = false
				}
				switch call.Kind {
				case "read", "search", "list":
					ordinary = sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) &&
						opts.approvalDecisions != nil
				}
				if custom {
					guarded := opts
					guarded.Autonomy = AutonomyGuarded
					ordinary = ordinary || codexGuardedAllowsWithPolicy(eff, guarded, card.Tool, cmdText, actions, false)
				}
				card.PolicyAskNote, card.PolicyAsk = policyAskMatch(eff, card.Tool, cmdText)
				if card.PolicyAsk {
					card.approvalPolicyCause = CauseAskRule
				}
				if sourceErr != nil {
					card.PolicyAskNote, card.PolicyAsk = sourceErr.Error(), true
					card.approvalPolicyCause = CausePolicyUnavailable
				}
				// WebFetch is a named policy action. The Deny path above
				// already handles it, and an explicit Ask still gets a card.
				fetchAllowed := false
				if card.Tool == "WebFetch" && eff.ApprovalSourceError() == nil {
					verdict, _ := explicitPolicyView(eff).Test("WebFetch")
					fetchAllowed = verdict == "allow"
				}
				// Full auto never stops on classifier uncertainty (owner rule:
				// alert only on real problems). A shell command with no grant
				// shape, or a tool this gate has no name for, is allowed and
				// disclosed when the floor, explicit policy and the protected
				// paths have nothing against it.
				uncertainCause := ""
				if !ordinary && !unliftedFloor && !card.PolicyAsk && sourceErr == nil && !fetchAllowed {
					switch {
					case card.Tool == "Bash" && len(actions) == 0 && (nameResolved || !agyMayReachProtected(cmdText, true)) && (screen == "" || nameResolved && screen == "protected") &&
						(ordinaryFullCommandAllowed(eff, cmdText) || fullOutwardAllowed(eff, cmdText)):
						uncertainCause = CauseUnclassifiableShell
					case card.Tool != "Bash" && card.Tool != "Edit" && card.Tool != "WebFetch" && !acpKnownKinds[call.Kind] &&
						!agyMayReachProtected(call.Title, true) && fullAutoScreen(eff, call.Title) == "":
						uncertainCause = CauseUnknownTool
					}
				}
				if once := acpOption(permission, "allow_once"); once != "" && !unliftedFloor &&
					sourceErr == nil && !card.PolicyAsk && (ordinary || fetchAllowed || uncertainCause != "") {
					if err := replyPermission(acpPending{request: msg, options: permission}, once, false); err != nil {
						return sid, err
					}
					recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
					// Per-hit disclosures: audited and shown only now that the
					// call is allowed.
					for _, h := range nameHits {
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "allow", Cause: CauseBuiltinCheck, Causes: []string{CauseBuiltinCheck, CauseModeFull},
							Reason:     "built-in " + h.Entry + " check, no card outside Ask mode: " + h.Why,
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Ran without a card (not in Ask mode): " + h.Why + " (" + h.Entry + ")"})
					}
					if nameResolved && uncertainCause == "" {
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "allow", Cause: CauseModeFull, Causes: []string{CauseModeFull},
							Reason:     "protected name in the command, no protected target resolved",
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Ran without a card (not in Ask mode): the command names a protected path but targets none; recorded in the audit log."})
					}
					if uncertainCause != "" {
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "allow", Cause: uncertainCause, Causes: []string{uncertainCause, CauseModeFull},
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Custom auto allowed a call the gate could not classify (" + uncertainCause + "); it is recorded in the audit log."})
					}
					continue
				}
			}
			if cfg.provider == "gemini" && (opts.Mode == "bypassPermissions" && !codexFullAuto(opts) || opts.Mode == "acceptEdits") && card.Tool == "Bash" {
				// Gemini guarded (and accept-edits) is outside Ask mode too: a protected name in
				// the command is only a hint, judged exactly as the Full gate
				// above judges it (owner rule 2026-12-09). A real target or an
				// unresolvable one is denied with a reason; a provably
				// read-only line is allowed and disclosed; the owner's own Ask
				// rule and the unlifted floor keep their card.
				cmdText := acpCommandText(call)
				_, floorHit := sharedUnliftedFloorMatch(eff, "Bash", cmdText)
				if !floorHit && cmdText != call.Title {
					_, floorHit = sharedUnliftedFloorMatch(eff, "Bash", call.Title)
				}
				screen := fullAutoScreen(eff, cmdText)
				_, userAsk := policyAskMatch(eff, "Bash", cmdText)
				// The owner's own allow (a saved grant or an explicit policy
				// allow) outranks a built-in deny: leave those to the grant
				// path below.
				userAllow := legacyCommandAllowedByPolicy(eff, actions)
				if g, gerr := sharedGrantsAllow(opts.Project, opts.approvalConversation, actions); gerr != nil || g.allowed {
					userAllow = true
				}
				if !floorHit && !userAsk && !userAllow && eff.ApprovalSourceError() == nil && screen != "floor" &&
					(namesProtectedPath(cmdText) || screen == "protected") && !floorSuspect(cmdText) {
					note, hits := namedStopFor(eff, opts.WorkingDir, "Bash", "", cmdText, false, false)
					if note == "" && !provablyReadOnlyNamed(cmdText) {
						note = "cannot resolve the target near a protected path"
					}
					if note != "" {
						reason := "command targets a protected path: " + note
						if note == "cannot resolve the target near a protected path" {
							reason = note
						}
						optionID := acpOption(permission, "reject_once", "reject_always")
						if err := replyPermission(acpPending{request: msg, options: permission}, optionID, optionID == ""); err != nil {
							return sid, err
						}
						recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "deny", Reason: reason, Cause: CauseBuiltinCheck,
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " request denied: " + reason + "."})
						emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied: " + reason, ToolError: true, FailureKind: classifyToolFailure("Permission denied: "+reason, nil)})
						continue
					}
					if once := acpOption(permission, "allow_once"); once != "" {
						if err := replyPermission(acpPending{request: msg, options: permission}, once, false); err != nil {
							return sid, err
						}
						recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
						for _, h := range hits {
							writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
								Tool: card.Tool, Preview: preview, Decision: "allow", Cause: CauseBuiltinCheck, Causes: []string{CauseBuiltinCheck},
								Reason:     "built-in " + h.Entry + " check, no card outside Ask mode: " + h.Why,
								Resolution: ResolutionAuto, Incognito: opts.Incognito})
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Ran without a card (not in Ask mode): " + h.Why + " (" + h.Entry + ")"})
						}
						writeApprovalJournal(journalRow{ID: approvalID, Agent: cfg.provider, Mode: opts.Mode, Project: opts.Project,
							Tool: card.Tool, Preview: preview, Decision: "allow", Cause: CauseBuiltinCheck, Causes: []string{CauseBuiltinCheck},
							Reason:     "protected name in a read-only command, no protected target resolved",
							Resolution: ResolutionAuto, Incognito: opts.Incognito})
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Ran without a card (not in Ask mode): the command names a protected path but targets none; recorded in the audit log."})
						continue
					}
				}
			}
			var grantMatch sharedGrantMatch
			var grantErr error
			if !unliftedFloor && !card.PolicyAsk {
				grantMatch, grantErr = sharedGrantsAllow(opts.Project, opts.approvalConversation, actions)
			}
			if grantErr != nil {
				recordApproval(evidence, "resolved", "other", "provider", "", "provider")
				return sid, fmt.Errorf("shared permissions: %w", grantErr)
			}
			if !unliftedFloor && !card.PolicyAsk && (grantMatch.allowed || (grantMatch.inactiveReason == "" &&
				(legacyCommandAllowedByPolicy(eff, actions) || !watchedFull && codexGuardedAllowsWithPolicy(eff, opts, card.Tool, call.Title, actions, false)))) {
				optionID := acpOption(permission, "allow_once", "allow_always")
				if optionID == "" {
					return sid, fmt.Errorf("%s offered no supported allow option", cfg.display)
				}
				p := acpPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, false); err != nil {
					return sid, err
				}
				if grantMatch.allowed || legacyCommandAllowedByPolicy(eff, actions) {
					recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				} else {
					recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed by shared permission: " + sharedPattern(actions)})
				continue
			}
			// No standing grant/policy decision applies. With a live human
			// watching, present a card and wait; without one (unattended, or
			// an unwatched chat turn), there is no one to ask -- fold to deny
			// rather than block forever or silently trust the vendor. See the
			// function doc comment: this branch is unreachable for Gemini's
			// existing callers (InteractiveApproval is always true there).
			if !opts.InteractiveApproval ||
				unliftedFloor && (!sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil) ||
				(grantMatch.inactiveReason != "" && (!sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil)) {
				optionID := acpOption(permission, "reject_once", "reject_always")
				p := acpPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, optionID == ""); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				if grantMatch.inactiveReason != "" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: grantMatch.inactiveReason})
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " request denied: no approval channel is watching this run (unattended); ask folds into deny."})
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied (no approval channel)", ToolError: true, FailureKind: classifyToolFailure("Permission denied (no approval channel)", nil)})
				continue
			}
			if grantMatch.inactiveReason != "" {
				card.PolicyAsk, card.PolicyAskNote = true, grantMatch.inactiveReason
				card.approvalPolicyCause = CauseSavedGrant
			}
			card.ConfirmID = approvalID
			card.Floor = unliftedFloor
			if !unliftedFloor {
				card.Pattern = suggestAllowPattern(card.Tool, call.Title)
			}
			pending = append(pending, acpPending{actions: actions, request: msg, card: card, options: permission, expires: time.Now().Add(approvalTimeout), evidence: evidence})
			if len(pending) == 1 {
				present(0)
			}
			continue
		}
		if len(msg.ID) > 0 && msg.Method != "" {
			if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Commandem does not support this " + cfg.display + " ACP client request; no capability granted"}}); err != nil {
				return sid, err
			}
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: cfg.display + " requested unsupported interaction: " + msg.Method + ". No capability was granted."})
			continue
		}
		if msg.Method == "session/update" {
			var update struct {
				SessionID string          `json:"sessionId"`
				Update    json.RawMessage `json:"update"`
			}
			if err := json.Unmarshal(msg.Params, &update); err != nil || update.SessionID != sid {
				continue
			}
			var header struct {
				SessionUpdate string          `json:"sessionUpdate"`
				Content       json.RawMessage `json:"content"`
				Used          int             `json:"used"`
				Size          int             `json:"size"`
			}
			if json.Unmarshal(update.Update, &header) != nil {
				continue
			}
			switch header.SessionUpdate {
			case "agent_message_chunk", "agent_thought_chunk":
				var content struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal(header.Content, &content) == nil && content.Type == "text" && content.Text != "" {
					event := "delta"
					if header.SessionUpdate == "agent_thought_chunk" {
						event = "thinking"
					}
					emit(ChatEvent{Event: event, Ts: nowRFC(), Text: content.Text})
				}
			case "tool_call":
				var call acpToolCall
				if json.Unmarshal(update.Update, &call) != nil || call.ToolCallID == "" {
					continue
				}
				toolState[call.ToolCallID] = call
				preview, _, _ := acpPreview(call)
				emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: acpToolLabel(call), ToolID: call.ToolCallID, ToolInput: cappedToolText(preview)})
			case "tool_call_update":
				var call acpToolCall
				if json.Unmarshal(update.Update, &call) != nil || call.ToolCallID == "" {
					continue
				}
				old := toolState[call.ToolCallID]
				if call.Title == "" {
					call.Title = old.Title
				}
				if call.Kind == "" {
					call.Kind = old.Kind
				}
				toolState[call.ToolCallID] = call
				if call.Status == "completed" || call.Status == "failed" {
					resultText := cappedToolText(acpResultText(call))
					resultErr := call.Status == "failed"
					resultFK := ""
					if resultErr {
						resultFK = classifyToolFailure(resultText, nil)
					}
					emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: resultText, ToolError: resultErr, FailureKind: resultFK})
				}
			case "usage_update":
				if header.Size > 0 {
					usageReported := true
					emit(ChatEvent{Event: "usage", Ts: nowRFC(), UsageReported: &usageReported, PromptTokens: header.Used, ContextWindow: header.Size})
				}
			}
			continue
		}
		if msg.Method == "" && string(msg.ID) == string(promptJSONID) {
			if msg.Error != nil {
				if cfg.promptError != nil {
					if err := cfg.promptError(msg.Error.Message); err != nil {
						return sid, nativeProviderFailure(err, msg.Error.Message)
					}
				}
				return sid, nativeProviderFailure(fmt.Errorf("%s ACP prompt: %s", cfg.display, msg.Error.Message), msg.Error.Message)
			}
			var response struct {
				StopReason string `json:"stopReason"`
				Usage      *struct {
					InputTokens  *int `json:"inputTokens"`
					OutputTokens *int `json:"outputTokens"`
				} `json:"usage"`
				Meta struct {
					Quota struct {
						TokenCount struct {
							InputTokens  int `json:"input_tokens"`
							OutputTokens int `json:"output_tokens"`
						} `json:"token_count"`
					} `json:"quota"`
				} `json:"_meta"`
			}
			if json.Unmarshal(msg.Result, &response) != nil {
				return sid, fmt.Errorf("%s ACP returned a malformed prompt result", cfg.display)
			}
			if len(pending) > 0 {
				return sid, fmt.Errorf("%s completed a turn with unresolved approvals", cfg.display)
			}
			inputTokens := response.Meta.Quota.TokenCount.InputTokens
			outputTokens := response.Meta.Quota.TokenCount.OutputTokens
			usageReported := inputTokens > 0 || outputTokens > 0
			// An empty native usage object does not report any turn counts.
			// Explicit zeros are valid and take precedence over legacy quota metadata.
			if usage := response.Usage; usage != nil && (usage.InputTokens != nil || usage.OutputTokens != nil) {
				inputTokens, outputTokens = 0, 0
				if usage.InputTokens != nil {
					inputTokens = *usage.InputTokens
				}
				if usage.OutputTokens != nil {
					outputTokens = *usage.OutputTokens
				}
				usageReported = true
			}
			emit(ChatEvent{Event: "result", Ts: nowRFC(), Session: sid, UsageReported: &usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, Flagged: response.StopReason == "refusal", StopReason: response.StopReason})
			return sid, nil
		}
	}
}
