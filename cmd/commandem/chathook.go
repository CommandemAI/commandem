package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/codescan"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/roles"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// cmdChatPermissionHook is the hidden `commandem __chat-permission-hook`
// subcommand: the PreToolUse hook the chat proxy registers with claude
// (via --settings) for interactive per-tool approval. It is NOT a
// user-facing verb — claude spawns it, once per gated tool call.
//
// Contract (verified against claude 2.1.50, see the hook-contract
// memory): claude writes the tool request as JSON on this process's
// stdin and BLOCKS its turn until this process prints a decision on
// stdout and exits 0. We forward claude's payload verbatim to the
// running proxy over its unix socket, wait for the user's Allow/Deny,
// and emit the documented hookSpecificOutput decision.
//
// Fail-closed by construction: ANY error (no socket, refused, timeout,
// malformed) yields a deny. stdout carries ONLY the decision JSON
// (claude parses it); everything else is silence. Always exits 0 so
// claude reads the decision rather than treating a non-zero exit as a
// hook failure.
func cmdChatPermissionHook(args []string) int {
	fs := flag.NewFlagSet("__chat-permission-hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	directives := fs.Bool("directives", false, "inject the owner's chat directives (SubagentStart, UserPromptSubmit)")
	tierOnly := fs.Bool("tier-only", false, "apply token tiering without overriding native permissions")
	sock := fs.String("sock", "", "proxy permission socket path")
	posture := fs.String("posture", "", "recorded Claude approval posture")
	dir := fs.String("dir", "", "recorded policy root")
	project := fs.String("project", "", "recorded project for the approval journal")
	private := fs.Bool("private", false, "skip durable approval evidence")
	if err := fs.Parse(args); err != nil {
		emitHookDecision("deny", "commandem: bad hook invocation")
		return 0
	}

	payload, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))

	if *directives {
		emitDirectiveDigest(payload)
		return 0
	}

	if *tierOnly {
		var in struct {
			ToolName       string          `json:"tool_name"`
			ToolInput      map[string]any  `json:"tool_input"`
			PermissionMode string          `json:"permission_mode"`
			AgentID        json.RawMessage `json:"agent_id"`
			AgentType      json.RawMessage `json:"agent_type"`
			TranscriptPath string          `json:"transcript_path"`
			SessionID      string          `json:"session_id"`
			Cwd            string          `json:"cwd"`
		}
		if json.Unmarshal(payload, &in) != nil {
			emitHookDecision("deny", "commandem: invalid tier hook payload")
			return 0
		}
		dir := os.Getenv("COMMANDEM_TIER_PROJECT")
		if dir == "" {
			dir = in.Cwd
		}
		if dir == "" {
			dir, _ = os.Getwd()
		}
		cfg := agents.LoadTierConfig(dir)
		model := os.Getenv(agents.TierSessionModelEnv)
		if roles.ModelFamily(model) == "" {
			model = agents.TranscriptModel(in.TranscriptPath)
		}
		if cfg.Mode == "delegate" && roles.ModelFamily(model) == "" {
			agents.LogUnknownTierModelOnce(in.SessionID)
		}
		deny, reason := agents.TierDecision(agents.TierInput{Pref: cfg.Mode, Super: cfg.Super, Worker: cfg.Worker, SessionModel: model, Subagent: len(in.AgentID) > 0 || len(in.AgentType) > 0, PermissionMode: in.PermissionMode, ToolName: in.ToolName, ToolInput: in.ToolInput})
		if deny {
			// Commandem-managed sessions create this at spawn. A raw Claude
			// session reaches us through `commandem hooks --install`, so prepare
			// the same exclusive, never-overwrite worker definition when the
			// first denied edit proves it is needed.
			if _, err := agents.EnsureWorkerSubagent(dir, cfg.Worker); err != nil {
				reason += "; could not prepare the worker definition: " + err.Error()
			}
			agents.AuditTierDeny(dir, in.ToolName, reason)
			emitHookDecision("deny", reason)
			return 0
		}
		// Advisory warnings on this SAME already-installed PreToolUse entry
		// (Edit/Write/MultiEdit/NotebookEdit/Bash). Both ride the identical
		// non-blocking shape claude already honors for TierReadWarning
		// (additionalContext + systemMessage, no permissionDecision key --
		// the turn proceeds either way); neither can turn into a deny here.
		var warnings []string
		if w := agents.TierReadWarning(dir, in.ToolName, in.ToolInput, cfg.ReadCap); w != "" {
			warnings = append(warnings, w)
		}
		if os.Getenv("COMMANDEM_HOOKS_NO_CODESCAN") == "" {
			if w := codescanAdvisory(in.ToolName, in.ToolInput); w != "" {
				warnings = append(warnings, w)
			}
		}
		if len(warnings) > 0 {
			combined := strings.Join(warnings, "\n\n")
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"systemMessage": combined, "hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse", "additionalContext": combined}})
		}
		return 0
	}
	tookFallback := false
	decision, reason := askProxyWithFallback(*sock, payload, func(dialErr error) (string, string) {
		agents.TraceApprovalSocketDialFailure(*sock, *private, dialErr)
		if *posture == "" {
			return "deny", "commandem: chat proxy not reachable"
		}
		tookFallback = !*private
		return agents.DecideOwnerlessClaudeHook(payload, *posture, *dir, *project, *private)
	})
	emitHookDecision(decision, reason)
	if tookFallback {
		interactionevents.FlushApprovalJournal()
	}
	return 0
}

// askProxy round-trips the claude payload to the proxy and returns its
// decision. Any failure -> deny (fail-closed).
func askProxy(sock string, payload []byte) (decision, reason string) {
	return askProxyWithFallback(sock, payload, nil)
}

func askProxyWithFallback(sock string, payload []byte, fallback func(error) (string, string)) (decision, reason string) {
	if sock == "" {
		return "deny", "commandem: no permission socket"
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		if fallback != nil && (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)) {
			decision, reason := fallback(err)
			// These are failures of the lane's socket, not app liveness.
			// Keep the detail categorical so the hook never echoes a path.
			if errors.Is(err, os.ErrNotExist) {
				return decision, "Approval socket path missing. " + reason
			}
			return decision, "Approval socket connection refused. " + reason
		}
		return "deny", "commandem: chat proxy not reachable"
	}
	defer conn.Close()
	// Generous ceiling: the proxy is authoritative at ~5min and the
	// claude hook `timeout` is 600s; 9min keeps us inside both so we
	// return a clean decision rather than being killed.
	conn.SetDeadline(time.Now().Add(9 * time.Minute))

	if _, err := conn.Write(append(trimNL(payload), '\n')); err != nil {
		return "deny", fmt.Sprintf("commandem: could not relay permission request: %v", err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return "deny", "commandem: no decision from chat proxy"
	}
	var d struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if json.Unmarshal(line, &d) != nil {
		return "deny", "commandem: unreadable decision"
	}
	// Claude Auto: the proxy names no decision, so Claude's classifier decides.
	if d.Decision == "defer" {
		return "defer", ""
	}
	if d.Decision != "allow" { // fail-closed: only explicit allow allows
		if d.Reason == "" {
			d.Reason = "commandem: denied"
		}
		return "deny", d.Reason
	}
	return "allow", d.Reason
}

// emitHookDecision writes the one JSON object claude expects on the
// hook's stdout for a PreToolUse decision.
// "defer" prints nothing: a PreToolUse hook with no output leaves the call to
// Claude's own permission mode (its Auto classifier).
func emitHookDecision(decision, reason string) {
	if decision == "defer" {
		return
	}
	out := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       decision,
			"permissionDecisionReason": reason,
		},
	}
	b, _ := json.Marshal(out)
	fmt.Fprintln(os.Stdout, string(b))
}

func trimNL(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

// codescanAdvisoryMaxNamed bounds how many findings get named inline so one
// giant Write can't blow up the hook's additionalContext payload.
const codescanAdvisoryMaxNamed = 3

// codescanAdvisory is Mission 839's PreToolUse integration: it runs
// internal/codescan.Check against the content a pending Edit/Write/MultiEdit
// is about to write and names any CRITICAL/HIGH finding. It is ADVISORY
// ONLY -- it rides the exact non-blocking additionalContext/systemMessage
// shape TierReadWarning already uses on this SAME hook entry (see the call
// site), never a "deny". It fits the existing `commandem hooks` mechanism
// cleanly because that mechanism already supports a non-blocking warning
// class; this is a second, independent warning source feeding the same
// shape, not a new hook entry or a new install surface. Best-effort: any
// unrecognized tool or malformed tool_input yields no warning, never a hook
// error (codescanTargetContent returns ok=false rather than panicking). It
// fires whenever the tier hook itself is installed (`commandem hooks
// --install`) -- a second, disclosed behavior on an already-opt-in surface,
// not a separately-gated feature. COMMANDEM_HOOKS_NO_CODESCAN=1 (checked at
// the call site) is the named, logged opt-out, matching the project's
// escape-hatch doctrine (e.g. COMMANDEM_NO_REDACT).
func codescanAdvisory(toolName string, toolInput map[string]any) string {
	path, content, wholeFile, ok := codescanTargetContent(toolName, toolInput)
	if !ok || content == "" {
		return ""
	}
	var findings []codescan.Finding
	for _, f := range codescan.Check(path, content) {
		if codescan.HighSeverity(f.Severity) {
			findings = append(findings, f)
		}
	}
	if len(findings) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("commandem codescan: this change matches ")
	if len(findings) == 1 {
		b.WriteString("a known-dangerous code pattern")
	} else {
		fmt.Fprintf(&b, "%d known-dangerous code patterns", len(findings))
	}
	b.WriteString(" (advisory only -- not blocked; review before committing):")
	for i, f := range findings {
		if i >= codescanAdvisoryMaxNamed {
			fmt.Fprintf(&b, " ...and %d more", len(findings)-codescanAdvisoryMaxNamed)
			break
		}
		// Edit/MultiEdit scan only the NEW text being inserted (see
		// codescanTargetContent), whose line numbers are relative to that
		// snippet, not the real file -- showing them as "path:line" would be
		// misleading, so only Write (content == the whole file) gets a line
		// number.
		if wholeFile {
			fmt.Fprintf(&b, " [%s] %s:%d (%s)", strings.ToUpper(string(f.Severity)), path, f.Line, f.RuleID)
		} else {
			fmt.Fprintf(&b, " [%s] %s (%s, in the new text)", strings.ToUpper(string(f.Severity)), path, f.RuleID)
		}
	}
	return b.String()
}

// codescanTargetContent extracts the file path and about-to-be-written
// content from a PreToolUse tool_input, for the tool shapes that write file
// content. wholeFile reports whether content is the FULL resulting file
// (Write) vs. just the inserted snippet (Edit/MultiEdit) -- callers use it to
// decide whether a line number means anything. ok is false for any other
// tool or a shape that doesn't parse, never a panic (tool_input is
// claude-controlled, untrusted shape).
func codescanTargetContent(toolName string, toolInput map[string]any) (path, content string, wholeFile, ok bool) {
	path, _ = toolInput["file_path"].(string)
	if path == "" {
		return "", "", false, false
	}
	switch toolName {
	case "Write":
		content, ok = toolInput["content"].(string)
		return path, content, true, ok
	case "Edit":
		content, ok = toolInput["new_string"].(string)
		return path, content, false, ok
	case "MultiEdit":
		edits, _ := toolInput["edits"].([]any)
		var parts []string
		for _, e := range edits {
			m, _ := e.(map[string]any)
			if s, ok := m["new_string"].(string); ok {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			return "", "", false, false
		}
		return path, strings.Join(parts, "\n"), false, true
	default:
		return "", "", false, false
	}
}
