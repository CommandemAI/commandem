package agents

// Watched Gemini turns use the Agent Client Protocol (ACP) instead of the
// one-way stream-json process. Gemini CLI 0.59 made --acp stable and, unlike
// headless -p, ACP keeps stdin available for session/request_permission
// responses. That lets Gemini use the same confirmation cards and
// provider-independent grants as Claude and Codex.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// GeminiApprovalEnabled requires a watching client. Plan and explicit full
// auto retain their native noninteractive semantics, and an unattended run
// can never acquire a human approval channel.
func GeminiApprovalEnabled(opts ChatOpts) bool {
	return opts.InteractiveApproval && os.Getenv("COMMANDEM_AGENT_RUN") != "1" && opts.Mode != "plan" &&
		(opts.Mode != "bypassPermissions" || opts.Autonomy.isBypassTier())
}

func geminiACPArgs(opts ChatOpts) []string {
	args := []string{"--acp", "--skip-trust"}
	switch opts.Mode {
	case "plan":
		args = append(args, "--approval-mode", "plan")
	case "acceptEdits", "bypassPermissions":
		// Commandem's guarded bypass tier and accept-edits posture both let
		// Gemini apply edits while sending shell/outward requests to the ACP
		// client. Full auto never enters this function.
		args = append(args, "--approval-mode", "auto_edit")
	default:
		args = append(args, "--approval-mode", "default")
	}
	if opts.Model != "" && opts.Model != "default" {
		args = append(args, "--model", opts.Model)
	}
	return args
}

// Gemini's own -s wrapper reads stdin to EOF before re-execing inside
// sandbox-exec. ACP deliberately keeps stdin open, so `gemini --acp -s` never
// reaches initialize (verified against 0.59 with a 60-second probe). Wrap ACP
// directly instead: the Commandem profile confines writes to the workspace and
// Gemini's provider-owned state, and forces all egress through a proxy that
// permits only Google API hosts. This preserves the prior structural floor
// without depending on the vendor's one-shot stdin wrapper.
func geminiACPCommand(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
	bin := geminibin.Path()
	if bin == "" {
		return nil, func() {}, fmt.Errorf("%s", geminibin.NotFoundMsg)
	}
	if !sandbox.Available() {
		return nil, func() {}, fmt.Errorf("Gemini ACP approvals require the macOS sandbox; refusing to run the bidirectional process unconfined")
	}
	home := opts.AgentHome
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, func() {}, fmt.Errorf("Gemini ACP home: %w", err)
		}
	}
	geminiDir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(geminiDir, 0700); err != nil {
		return nil, func() {}, fmt.Errorf("Gemini ACP state directory: %w", err)
	}
	proxy, err := egressproxy.New([]string{".googleapis.com"})
	if err != nil {
		return nil, func() {}, fmt.Errorf("Gemini ACP egress proxy: %w", err)
	}
	var authOverrideDir string
	env := geminiEnvAt(opts.AgentHome)
	if GeminiKeyReady() {
		// System settings have documented highest precedence in Gemini CLI.
		// Point this process at a private, key-free override so an explicitly
		// configured API key works even when the user's interactive CLI remains
		// set to the now-unsupported oauth-personal method. HOME and the real
		// transcript archive stay unchanged, and the user settings file is never
		// rewritten or raced.
		authOverrideDir, err = os.MkdirTemp("", "commandem-gemini-settings")
		if err != nil {
			_ = proxy.Close()
			return nil, func() {}, fmt.Errorf("Gemini ACP auth override: %w", err)
		}
		authSettings := filepath.Join(authOverrideDir, "settings.json")
		if err = os.WriteFile(authSettings, []byte(`{"security":{"auth":{"selectedType":"gemini-api-key"}}}`), 0600); err != nil {
			_ = proxy.Close()
			_ = os.RemoveAll(authOverrideDir)
			return nil, func() {}, fmt.Errorf("Gemini ACP auth override: %w", err)
		}
		env = append(env, "GEMINI_CLI_SYSTEM_SETTINGS_PATH="+authSettings)
	}
	name, args, ok := sandbox.WrapConfined(bin, geminiACPArgs(opts), []string{opts.WorkingDir, geminiDir})
	if !ok {
		_ = proxy.Close()
		_ = os.RemoveAll(authOverrideDir)
		return nil, func() {}, fmt.Errorf("Gemini ACP sandbox could not be applied")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = opts.WorkingDir
	px := "http://" + proxy.Addr()
	cmd.Env = append(env,
		"COMMANDEM_GEMINI_ACP_SANDBOX=confined",
		"HTTPS_PROXY="+px, "HTTP_PROXY="+px, "ALL_PROXY="+px,
		"https_proxy="+px, "http_proxy="+px, "all_proxy="+px,
		"NO_PROXY=", "no_proxy=")
	return cmd, func() {
		_ = proxy.Close()
		if authOverrideDir != "" {
			_ = os.RemoveAll(authOverrideDir)
		}
	}, nil
}

type geminiACPRPC struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type geminiACPContent struct {
	Type    string `json:"type"`
	Path    string `json:"path"`
	OldText string `json:"oldText"`
	NewText string `json:"newText"`
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type geminiACPToolCall struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title"`
	Kind       string             `json:"kind"`
	Status     string             `json:"status"`
	Content    []geminiACPContent `json:"content"`
	Locations  []struct {
		Path string `json:"path"`
		Line *int   `json:"line"`
	} `json:"locations"`
}

type geminiACPPermission struct {
	SessionID string            `json:"sessionId"`
	ToolCall  geminiACPToolCall `json:"toolCall"`
	Options   []struct {
		OptionID string `json:"optionId"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
	} `json:"options"`
}

type geminiACPPending struct {
	actions   []policy.GrantAction
	request   geminiACPRPC
	card      ChatEvent
	options   geminiACPPermission
	expires   time.Time
	evidence  *interactionevents.ApprovalLifecycle
	presented bool
}

func geminiACPOption(p geminiACPPermission, kinds ...string) string {
	for _, kind := range kinds {
		for _, option := range p.Options {
			if option.Kind == kind {
				return option.OptionID
			}
		}
	}
	return ""
}

func geminiACPRequestError(method, message string) error {
	detail := oneLineTrunc(message, 1000)
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "unsupported_client") || strings.Contains(lower, "unsupported client"):
		return fmt.Errorf("Gemini authentication failed: Google rejected the consumer OAuth client. Use Antigravity for consumer access, or configure GEMINI_API_KEY/Vertex credentials for Gemini CLI (%s)", detail)
	case strings.Contains(lower, "authentication required") || strings.Contains(lower, "api key is missing"):
		return fmt.Errorf("Gemini authentication is required. Configure GEMINI_API_KEY/Vertex credentials, or use Antigravity for consumer access (%s)", detail)
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "quota"):
		return fmt.Errorf("Gemini quota is unavailable for this turn; retry after the provider limit resets (%s)", detail)
	default:
		return fmt.Errorf("Gemini ACP %s: %s", method, detail)
	}
}

func geminiACPToolLabel(call geminiACPToolCall) string {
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

func geminiACPPreview(call geminiACPToolCall) (preview, diff string, paths []string) {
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

func geminiACPActions(root string, call geminiACPToolCall) []policy.GrantAction {
	_, _, paths := geminiACPPreview(call)
	switch call.Kind {
	case "execute":
		actions, err := policy.GrantCommand(root, root, call.Title)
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

func geminiACPResultText(call geminiACPToolCall) string {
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

// runGeminiApprovalTurn owns one ACP process and one Gemini prompt. Gemini's
// transcript remains provider-owned; each turn reconnects with session/load,
// matching the existing resume-per-turn adapter contract.
func runGeminiApprovalTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (sid string, retErr error) {
	sid = resume
	cmd, closeProxy, err := geminiACPCommand(ctx, opts)
	if err != nil {
		return sid, err
	}
	defer closeProxy()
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
	if err = cmd.Start(); err != nil {
		return sid, err
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		if retErr != nil && len(stderr.data) > 0 {
			retErr = fmt.Errorf("%w (%s)", retErr, oneLineTrunc(string(stderr.data), 500))
		}
	}()

	incoming := make(chan geminiACPRPC, 16)
	readErr := make(chan error, 1)
	readCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		readFailure := error(io.EOF)
		defer func() { readErr <- readFailure; close(incoming) }()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 16*1024*1024)
		for sc.Scan() {
			var msg geminiACPRPC
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				readFailure = fmt.Errorf("invalid Gemini ACP JSON: %w", err)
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

	enc := json.NewEncoder(stdin)
	var backlog []geminiACPRPC
	nextID := 0
	request := func(method string, params any) (json.RawMessage, error) {
		nextID++
		id := fmt.Sprintf("commandem-%d", nextID)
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
				return nil, fmt.Errorf("Gemini ACP %s timed out", method)
			case msg, ok := <-incoming:
				if !ok {
					return nil, fmt.Errorf("Gemini ACP disconnected during %s: %w", method, <-readErr)
				}
				if msg.Method == "" && string(msg.ID) == string(encodedID) {
					if msg.Error != nil {
						return nil, geminiACPRequestError(method, msg.Error.Message)
					}
					return msg.Result, nil
				}
				bytes := len(msg.Params) + len(msg.Result)
				for _, old := range backlog {
					bytes += len(old.Params) + len(old.Result)
				}
				if len(backlog) >= 128 || bytes > 16*1024*1024 {
					return nil, fmt.Errorf("Gemini ACP initialization event limit exceeded")
				}
				backlog = append(backlog, msg)
			}
		}
	}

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
		ProtocolVersion int `json:"protocolVersion"`
	}
	if json.Unmarshal(result, &initialized) != nil || initialized.ProtocolVersion != 1 {
		return sid, fmt.Errorf("Gemini ACP negotiated an unsupported protocol version")
	}

	sessionMethod := "session/new"
	sessionParams := map[string]any{"cwd": opts.WorkingDir, "mcpServers": []any{}}
	if sid != "" {
		sessionMethod = "session/load"
		sessionParams["sessionId"] = sid
	}
	result, err = request(sessionMethod, sessionParams)
	if err != nil {
		return sid, err
	}
	if sid == "" {
		var opened struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(result, &opened) != nil || opened.SessionID == "" {
			return sid, fmt.Errorf("Gemini ACP session/new returned no session ID")
		}
		sid = opened.SessionID
	}
	// session/load streams provider history before its response. Commandem
	// already replayed the same bounded history before ready, so discard those
	// initialization notifications rather than duplicating the transcript.
	backlog = nil
	emit(ChatEvent{Event: "session", Ts: nowRFC(), Session: sid})

	nextID++
	promptID := fmt.Sprintf("commandem-%d", nextID)
	promptJSONID, _ := json.Marshal(promptID)
	if err := enc.Encode(map[string]any{
		"jsonrpc": "2.0", "id": promptID, "method": "session/prompt",
		"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": prompt}}},
	}); err != nil {
		return sid, err
	}

	toolState := map[string]geminiACPToolCall{}
	var pending []geminiACPPending
	defer func() {
		for _, p := range pending {
			recordApproval(p.evidence, "resolved", "cancelled", "session_end", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: p.card.ConfirmID})
		}
	}()
	replyPermission := func(p geminiACPPending, optionID string, cancelled bool) error {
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
		recordApproval(pending[index].evidence, "presented", "", "provider", "", "chat")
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

	inputTokens, outputTokens := 0, 0
	usageReported := false
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	approvalTimeout := permTimeout
	if opts.approvalTimeout > 0 {
		approvalTimeout = opts.approvalTimeout
	}
	for {
		var msg geminiACPRPC
		if len(backlog) > 0 {
			msg = backlog[0]
			backlog = backlog[1:]
		} else {
			select {
			case <-ctx.Done():
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]string{"sessionId": sid}})
				for len(pending) > 0 {
					_ = resolve(0, "", true, "resolved", "cancelled", "session_end", "")
				}
				return sid, ctx.Err()
			case d := <-opts.approvalDecisions:
				if len(pending) == 0 || pending[0].card.ConfirmID != d.ConfirmID {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini approval reply did not match the pending request; ignored."})
					continue
				}
				p := pending[0]
				optionID := geminiACPOption(p.options, "reject_once", "reject_always")
				cancelled := optionID == ""
				approved := false
				if d.Decision == "allow" {
					allowID := geminiACPOption(p.options, "allow_once", "allow_always")
					if allowID == "" {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini offered no supported allow option; request denied."})
					} else if d.Scope == "" {
						optionID, cancelled = allowID, false
						approved = true
					} else if len(p.actions) == 0 {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "This Gemini request has no precise cross-provider grant shape. It was denied; retry with Allow once."})
					} else if grantsRestricted(p.actions) && d.Scope != "session" {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "A standing allowance of a guardrail command is a disclosed policy lift, not a grant: use `commandem policy add unsafe_allow ...`. Request denied; retry with Allow once."})
					} else if sharedDenied(opts.WorkingDir, p.actions) {
						emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Request denied by an explicit project/global policy rule."})
					} else {
						actions := generalizeCommandActions(p.actions, d.Pattern)
						if err := policy.AddGrant(opts.Project, opts.approvalConversation, "gemini", d.Scope, actions); err != nil {
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission was not saved: " + err.Error() + ". Request denied; retry with Allow once."})
						} else {
							emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission saved (" + d.Scope + "): " + sharedPattern(actions)})
							optionID, cancelled = allowID, false
							approved = true
						}
					}
				} else if d.Decision != "deny" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Unsupported Gemini approval decision was denied."})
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
				if len(pending) > 0 && time.Now().After(pending[0].expires) {
					p := pending[0]
					optionID := geminiACPOption(p.options, "reject_once", "reject_always")
					if err := resolve(0, optionID, optionID == "", "expired", "timeout", "timeout", ""); err != nil {
						return sid, err
					}
					emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: p.card.ToolID, Text: "Permission timed out", ToolError: true, FailureKind: classifyToolFailure("Permission timed out", nil)})
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini approval timed out and was denied."})
				}
				continue
			case m, ok := <-incoming:
				if !ok {
					return sid, fmt.Errorf("Gemini ACP disconnected before turn completion: %w", <-readErr)
				}
				msg = m
			}
		}

		if msg.Method == "session/request_permission" && len(msg.ID) > 0 {
			var permission geminiACPPermission
			if json.Unmarshal(msg.Params, &permission) != nil || permission.SessionID != sid || permission.ToolCall.ToolCallID == "" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}})
				continue
			}
			if len(pending) >= 16 {
				return sid, fmt.Errorf("Gemini pending approval limit exceeded")
			}
			call := permission.ToolCall
			toolState[call.ToolCallID] = call
			preview, diff, _ := geminiACPPreview(call)
			card := ChatEvent{Event: "confirm", Ts: nowRFC(), Tool: geminiACPToolLabel(call), ToolID: call.ToolCallID, ToolInput: cappedToolText(preview), Diff: cappedToolText(diff)}
			emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: card.Tool, ToolID: card.ToolID, ToolInput: card.ToolInput})
			actions := geminiACPActions(opts.WorkingDir, call)
			approvalID := "gemini-" + interactionevents.NewID()
			evidence := newApprovalEvidence(approvalID, opts.Project, sid, "gemini", opts.Account, card.Tool, opts.Incognito)
			recordApproval(evidence, "requested", "", "provider", "", "provider")
			if len(actions) > 0 && sharedDenied(opts.WorkingDir, actions) {
				optionID := geminiACPOption(permission, "reject_once", "reject_always")
				p := geminiACPPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, optionID == ""); err != nil {
					return sid, err
				}
				recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini request denied by an explicit project/global policy rule."})
				emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: "Permission denied by project policy", ToolError: true, FailureKind: classifyToolFailure("Permission denied by project policy", nil)})
				continue
			}
			allowed, grantErr := policy.GrantsAllow(opts.Project, opts.approvalConversation, actions, grantsRestricted(actions))
			if grantErr != nil {
				recordApproval(evidence, "resolved", "other", "provider", "", "provider")
				return sid, fmt.Errorf("shared permissions: %w", grantErr)
			}
			if allowed || legacySharedCommandAllowed(opts.WorkingDir, actions) || codexGuardedAllows(opts, card.Tool, call.Title, actions, false) {
				optionID := geminiACPOption(permission, "allow_once", "allow_always")
				if optionID == "" {
					return sid, fmt.Errorf("Gemini offered no supported allow option")
				}
				p := geminiACPPending{request: msg, options: permission}
				if err := replyPermission(p, optionID, false); err != nil {
					return sid, err
				}
				if allowed || legacySharedCommandAllowed(opts.WorkingDir, actions) {
					recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
				} else {
					recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed by shared permission: " + sharedPattern(actions)})
				continue
			}
			card.ConfirmID = approvalID
			card.Pattern = suggestAllowPattern(card.Tool, call.Title)
			pending = append(pending, geminiACPPending{actions: actions, request: msg, card: card, options: permission, expires: time.Now().Add(approvalTimeout), evidence: evidence})
			if len(pending) == 1 {
				present(0)
			}
			continue
		}
		if len(msg.ID) > 0 && msg.Method != "" {
			if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Commandem does not support this Gemini ACP client request; no capability granted"}}); err != nil {
				return sid, err
			}
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Gemini requested unsupported interaction: " + msg.Method + ". No capability was granted."})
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
				var call geminiACPToolCall
				if json.Unmarshal(update.Update, &call) != nil || call.ToolCallID == "" {
					continue
				}
				toolState[call.ToolCallID] = call
				preview, _, _ := geminiACPPreview(call)
				emit(ChatEvent{Event: "tool", Ts: nowRFC(), Tool: geminiACPToolLabel(call), ToolID: call.ToolCallID, ToolInput: cappedToolText(preview)})
			case "tool_call_update":
				var call geminiACPToolCall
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
					resultText := cappedToolText(geminiACPResultText(call))
					resultErr := call.Status == "failed"
					resultFK := ""
					if resultErr {
						resultFK = classifyToolFailure(resultText, nil)
					}
					emit(ChatEvent{Event: "tool_result", Ts: nowRFC(), ToolID: call.ToolCallID, Text: resultText, ToolError: resultErr, FailureKind: resultFK})
				}
			case "usage_update":
				if header.Size > 0 {
					usageReported = true
					emit(ChatEvent{Event: "usage", Ts: nowRFC(), UsageReported: &usageReported, PromptTokens: header.Used, ContextWindow: header.Size})
				}
			}
			continue
		}
		if msg.Method == "" && string(msg.ID) == string(promptJSONID) {
			if msg.Error != nil {
				return sid, fmt.Errorf("Gemini ACP prompt: %s", msg.Error.Message)
			}
			var response struct {
				StopReason string `json:"stopReason"`
				Usage      *struct {
					InputTokens  int `json:"inputTokens"`
					OutputTokens int `json:"outputTokens"`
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
				return sid, fmt.Errorf("Gemini ACP returned a malformed prompt result")
			}
			if len(pending) > 0 {
				return sid, fmt.Errorf("Gemini completed a turn with unresolved approvals")
			}
			if response.Usage != nil {
				inputTokens, outputTokens = response.Usage.InputTokens, response.Usage.OutputTokens
				usageReported = true
			} else {
				inputTokens = response.Meta.Quota.TokenCount.InputTokens
				outputTokens = response.Meta.Quota.TokenCount.OutputTokens
				usageReported = inputTokens > 0 || outputTokens > 0
			}
			emit(ChatEvent{Event: "result", Ts: nowRFC(), Session: sid, UsageReported: &usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, Flagged: response.StopReason == "refusal", StopReason: response.StopReason})
			return sid, nil
		}
	}
}
