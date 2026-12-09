package agents

// Local-agent tool execution (roadmap phase 413). The OpenAI-compatible model
// server receives schemas and returns proposals; it never receives ambient
// execution authority. Commandem validates every argument, confines structural
// file tools to the project, applies shared policy/grants, and executes only
// after the resulting decision.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/expseal"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/secrets"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/stashguard"
	"github.com/CommandemAI/commandem/internal/store"
)

func LocalToolEnabled(opts ChatOpts) bool {
	return opts.Mode != "plan" && sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)
}

type localOperation struct {
	call     localchat.ToolCall
	card     ChatEvent
	actions  []policy.GrantAction
	command  string
	execute  func(context.Context) localchat.ToolResult
	readOnly bool
	// credential names a credential-shaped file this read-only call targets
	// (.env, *.pem, id_rsa ...). The decision (owner, 2026-11-13): a remote API
	// profile asks first (askFirst), a local server is told (a notice).
	credential string
	askFirst   bool
}

// credentialShape returns the base name when a project-relative path looks
// like a credential file, by the same name rules the experiment seal uses.
func credentialShape(rel string) string {
	if base := filepath.Base(rel); expseal.IsCredentialShaped(base) {
		return base
	}
	return ""
}

func runLocalToolTurn(ctx context.Context, opts ChatOpts, resume, prompt string, emit func(ChatEvent)) (string, error) {
	sid := resume
	var sessionMu sync.RWMutex
	toolOpts := opts
	toolOpts.approvalSession = func() string {
		sessionMu.RLock()
		defer sessionMu.RUnlock()
		return sid
	}
	err := localchat.RunTurnEvents(ctx, localchat.TurnOpts{
		WorkingDir: opts.WorkingDir,
		Project:    opts.Project,
		ResumeID:   resume,
		Model:      opts.Model,
		Prompt:     prompt,
		HandleTool: func(toolCtx context.Context, call localchat.ToolCall) localchat.ToolResult {
			return handleLocalTool(toolCtx, toolOpts, call, emit)
		},
	}, func(e localchat.Event) {
		mapped := ChatEvent{
			Event: e.Event, Ts: e.Ts, Text: e.Text, Role: e.Role, Session: e.Session, Model: e.Model,
			Tool: e.Tool, ToolInput: e.ToolInput, ToolID: e.ToolID, ToolError: e.ToolError,
			UsageReported: e.UsageReported, PromptTokens: e.PromptTokens, OutputTokens: e.OutputTokens,
		}
		if e.Event == "tool_result" && e.ToolError {
			mapped.FailureKind = classifyToolFailure(e.Text, nil)
		}
		if e.Session != "" {
			sessionMu.Lock()
			sid = e.Session
			sessionMu.Unlock()
		}
		emit(mapped)
	})
	return sid, err
}

func handleLocalTool(ctx context.Context, opts ChatOpts, call localchat.ToolCall, emit func(ChatEvent)) localchat.ToolResult {
	providerName := opts.toolGrantProvider
	providerLabel := "Local"
	if providerName == "" {
		providerName = "local"
	} else {
		providerLabel = "API profile"
	}
	op, err := prepareLocalOperation(opts.WorkingDir, call)
	if err != nil {
		return localToolError("Invalid "+call.Name+" request: ", err)
	}
	if call.Name == "shell" {
		if d, overridden := localShellTimeoutOverride(); overridden {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Shell timeout override in effect: COMMANDEM_LOCAL_SHELL_TIMEOUT=" + d.String() + "."})
		}
	}
	if op.readOnly && op.credential != "" {
		if opts.toolGrantProvider != "" {
			// A remote API profile: the contents would leave the machine, so the
			// read asks first like an edit does.
			op.readOnly, op.askFirst = false, true
		} else {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Reading " + op.credential + ": its name looks like a credential file. Its contents go to the model server (a local server in this chat)."})
		}
	}
	if op.readOnly {
		res := op.execute(ctx)
		if op.credential == "" && !res.IsError {
			if found := secrets.Scan(res.Text); len(found) > 0 {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "The text just read matches a credential pattern (" + found[0].Kind + "). It goes to the model server."})
			}
		}
		return res
	}
	sessionID := ""
	if opts.approvalSession != nil {
		sessionID = opts.approvalSession()
	}
	accountID := opts.Account
	if accountID == "" && strings.HasPrefix(strings.ToLower(providerName), "api:") {
		accountID = providerName
	}
	approvalID := "local-" + interactionevents.NewID()
	evidence := newApprovalEvidence(approvalID, opts.Project, sessionID, providerName, accountID, op.card.Tool, opts.Incognito)
	if op.card.Tool == "Bash" {
		setApprovalCommand(evidence, op.command)
	}
	recordApproval(evidence, "requested", "", "provider", "", "provider")
	eff := effectiveChatSessionPolicy(ctx, opts.WorkingDir)
	if sharedPolicyDenied(eff, op.actions) {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Local tool request denied by an explicit project/global policy rule."})
		return localchat.ToolResult{Text: "Permission denied by project policy.", IsError: true}
	}
	_, unliftedFloor := sharedUnliftedFloorMatch(eff, op.card.Tool, op.command)
	grantMatch, err := sharedGrantsAllow(opts.Project, opts.approvalConversation, op.actions)
	if err != nil {
		recordApproval(evidence, "resolved", "other", "provider", "", "provider")
		return localToolError("Shared permission store unreadable: ", err)
	}
	if !unliftedFloor && (grantMatch.allowed || (grantMatch.inactiveReason == "" && legacyCommandAllowedByPolicy(eff, op.actions))) {
		recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Allowed by shared permission: " + sharedPattern(op.actions)})
		return op.execute(ctx)
	}

	askNote, isAsk := policyAskMatch(eff, op.card.Tool, op.command)
	askCause := ""
	if isAsk {
		askCause = CauseAskRule
	}
	if grantMatch.inactiveReason != "" {
		if !sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil {
			recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: grantMatch.inactiveReason})
			return localchat.ToolResult{Text: grantMatch.inactiveReason, IsError: true}
		}
		askNote, isAsk = grantMatch.inactiveReason, true
		askCause = CauseSavedGrant
	}
	// An ordinary policy Ask also needs a real owner channel. The earlier
	// ignored-grant branch keeps its own explanation and refusal unchanged.
	if isAsk && (!sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended) || opts.approvalDecisions == nil) {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := fmt.Sprintf("Policy Ask for %q requires fresh owner approval; this run has no live interactive owner approval channel.", askNote)
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: reason})
		return localchat.ToolResult{Text: reason, IsError: true}
	}
	_, isFloor := MatchFloorTool(op.card.Tool, op.command)
	// An owner lift (never a repository one) clears the static match.
	isFloor = (isFloor && !floorDisclosedLift(eff, op.card.Tool, op.command)) || unliftedFloor
	elevNote, isElevated := MatchElevatedTool(op.card.Tool, op.command)
	fullAuto := opts.Mode == "bypassPermissions" && opts.Autonomy == AutonomyFull
	if isFloor && !opts.AllowOverride {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		reason := firstNonEmpty(deferredFloorLiftNotice(eff, op.card.Tool, op.command),
			"Permission denied: this command is on Commandem's hard guardrail. Arm one-time overrides to ask for it.")
		return localchat.ToolResult{Text: reason, IsError: true}
	}
	if isElevated && !fullAuto && !opts.AllowElevated && !opts.Autonomy.isBypassTier() {
		recordApproval(evidence, "resolved", "deny", "policy", "", "policy")
		return localchat.ToolResult{Text: "Permission denied: this outward-capable command is disabled for this chat. Enable elevated approvals to ask for it.", IsError: true}
	}
	if op.askFirst && fullAuto {
		// Full autonomy lifts the card; disclosure is the invariant, so say so.
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Reading " + op.credential + ": its name looks like a credential file. Full autonomy skips the confirmation; its contents go to the remote model provider."})
	}
	if op.askFirst && !isAsk && !fullAuto {
		isAsk, askNote = true, "credential-shaped file ("+op.credential+"): its contents would be sent to a remote provider"
		askCause = CauseUnknown
	}
	if !isAsk {
		if _, configured := policyAllowMatch(eff, op.card.Tool, op.command); configured && !isFloor {
			recordApproval(evidence, "grant_reused", "allow", "policy", "unknown", "policy")
			return op.execute(ctx)
		}
		if op.card.Tool == "Edit" && (opts.Mode == "acceptEdits" || opts.Mode == "bypassPermissions") {
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
			return op.execute(ctx)
		}
		if fullAuto && !isFloor {
			recordApproval(evidence, "resolved", "allow", "policy", "", "policy")
			return op.execute(ctx)
		}
	}
	card := op.card
	card.Event = "confirm"
	card.Ts = nowRFC()
	card.ConfirmID = approvalID
	card.PolicyAsk, card.PolicyAskNote = isAsk, askNote
	card.approvalPolicyCause = askCause
	card.approvalAuditInput = op.command
	card.Floor, card.FloorNote = isFloor, "hard guardrail"
	card.Elevated, card.ElevatedNote = isElevated, elevNote
	emit(card)
	recordApproval(evidence, "presented", "", "provider", "", "chat")
	timeout := permTimeout
	if opts.approvalTimeout > 0 {
		timeout = opts.approvalTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			recordApproval(evidence, "resolved", "cancelled", "session_end", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: card.ConfirmID})
			return localchat.ToolResult{Text: "Permission cancelled because the turn stopped.", IsError: true}
		case <-timer.C:
			recordApproval(evidence, "expired", "timeout", "timeout", "", "provider")
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: card.ConfirmID})
			return localchat.ToolResult{Text: "Permission timed out and was denied.", IsError: true}
		case d := <-opts.approvalDecisions:
			if d.ConfirmID != card.ConfirmID {
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: providerLabel + " approval reply did not match the pending request; ignored."})
				continue
			}
			emit(ChatEvent{Event: "confirm_resolved", Ts: nowRFC(), ConfirmID: card.ConfirmID})
			if d.Decision != "allow" {
				recordApproval(evidence, "resolved", "deny", d.Source, d.Scope, "shared_registry")
				return localchat.ToolResult{Text: "Permission denied by the user.", IsError: true}
			}
			if d.Scope != "" {
				if len(op.actions) == 0 {
					recordApproval(evidence, "resolved", "deny", d.Source, d.Scope, "shared_registry")
					return localchat.ToolResult{Text: "This request has no precise reusable permission shape; retry with Allow once.", IsError: true}
				}
				if grantsRestricted(op.actions) && d.Scope != "session" {
					recordApproval(evidence, "resolved", "deny", d.Source, d.Scope, "shared_registry")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "A standing allowance of a guardrail command is a disclosed policy lift, not a grant. Request denied; retry with Allow once."})
					return localchat.ToolResult{Text: "Standing guardrail permission was not saved; retry with Allow once.", IsError: true}
				}
				actions := generalizeCommandActions(op.actions, d.Pattern)
				if err := policy.AddGrant(opts.Project, opts.approvalConversation, providerName, d.Scope, actions); err != nil {
					recordApproval(evidence, "resolved", "deny", d.Source, d.Scope, "shared_registry")
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission was not saved: " + err.Error() + ". Request denied; retry with Allow once."})
					return localchat.ToolResult{Text: "Permission could not be saved; retry with Allow once.", IsError: true}
				}
				emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Permission saved (" + d.Scope + "): " + sharedPattern(actions)})
			}
			recordApproval(evidence, "resolved", "allow", d.Source, d.Scope, "shared_registry")
			return op.execute(ctx)
		}
	}
}

func prepareLocalOperation(root string, call localchat.ToolCall) (localOperation, error) {
	op := localOperation{call: call}
	switch call.Name {
	case "read_file":
		var in struct {
			Path   string `json:"path"`
			Offset int    `json:"offset"`
			Limit  int    `json:"limit"`
		}
		if err := decodeLocalToolArgs(call.Arguments, &in); err != nil {
			return op, err
		}
		path, rel, err := localProjectPath(root, in.Path)
		if err != nil {
			return op, err
		}
		op.readOnly = true
		op.credential = credentialShape(rel)
		op.card = ChatEvent{Tool: "Read", ToolID: call.ID, ToolInput: rel, FilePath: path, Pattern: rel}
		op.execute = func(context.Context) localchat.ToolResult { return localReadFile(path, in.Offset, in.Limit) }
	case "search":
		var in struct {
			Query string `json:"query"`
			Path  string `json:"path"`
			Glob  string `json:"glob"`
		}
		if err := decodeLocalToolArgs(call.Arguments, &in); err != nil {
			return op, err
		}
		if strings.TrimSpace(in.Query) == "" {
			return op, fmt.Errorf("query is required")
		}
		if in.Path == "" {
			in.Path = "."
		}
		path, rel, err := localProjectPath(root, in.Path)
		if err != nil {
			return op, err
		}
		op.readOnly = true
		if rel != "." {
			op.credential = credentialShape(rel)
		}
		op.card = ChatEvent{Tool: "Grep", ToolID: call.ID, ToolInput: in.Query + " in " + rel}
		scoped := op.credential == ""
		op.execute = func(ctx context.Context) localchat.ToolResult {
			res := localSearch(ctx, path, in.Query, in.Glob)
			if scoped && !res.IsError {
				res.Text = withholdCredentialHits(res.Text)
			}
			return res
		}
	case "edit_file":
		var in struct {
			Path    string `json:"path"`
			OldText string `json:"old_text"`
			// NewText is a pointer so an ABSENT new_text is refused, never
			// read as "" (which would delete the matched text once approved).
			// An explicit empty string is a legitimate deletion.
			NewText *string `json:"new_text"`
		}
		if err := decodeLocalToolArgs(call.Arguments, &in); err != nil {
			return op, err
		}
		if in.OldText == "" {
			return op, fmt.Errorf("old_text must be non-empty")
		}
		if in.NewText == nil {
			return op, fmt.Errorf("new_text is required (send an empty string to delete the matched text)")
		}
		newText := *in.NewText
		path, rel, err := localProjectPath(root, in.Path)
		if err != nil {
			return op, err
		}
		op.actions, err = policy.GrantFiles(root, []string{in.Path})
		if err != nil {
			return op, err
		}
		op.card = ChatEvent{Tool: "Edit", ToolID: call.ID, ToolInput: rel, FilePath: path, Pattern: rel, Diff: cappedToolText("- " + in.OldText + "\n+ " + newText)}
		op.execute = func(context.Context) localchat.ToolResult { return localEditFile(path, in.OldText, newText) }
	case "shell":
		var in struct {
			Command string `json:"command"`
			Cwd     string `json:"cwd"`
		}
		if err := decodeLocalToolArgs(call.Arguments, &in); err != nil {
			return op, err
		}
		in.Command = strings.TrimSpace(in.Command)
		if in.Command == "" || len(in.Command) > 64*1024 {
			return op, fmt.Errorf("command is missing or too large")
		}
		cwd := in.Cwd
		if cwd == "" {
			cwd = "."
		}
		path, rel, err := localProjectPath(root, cwd)
		if err != nil {
			return op, err
		}
		op.actions, err = policy.GrantCommand(root, path, in.Command)
		if err != nil {
			return op, err
		}
		op.command = in.Command
		op.card = ChatEvent{Tool: "Bash", ToolID: call.ID, ToolInput: cappedToolText(in.Command + "\nWorking directory: " + rel), Pattern: suggestAllowPattern("Bash", in.Command)}
		op.execute = func(ctx context.Context) localchat.ToolResult { return localShell(ctx, path, in.Command) }
	default:
		return op, fmt.Errorf("unsupported tool %q", call.Name)
	}
	return op, nil
}

var searchHitLine = regexp.MustCompile(`^(.+?):(\d+):`)

// withholdCredentialHits drops search hits that fall inside credential-shaped
// files (.env, *.pem, ...) from a directory-scoped search and says so on a
// labelled line, so the hit text never reaches the model server by this route.
func withholdCredentialHits(text string) string {
	var kept []string
	withheld := map[string]int{}
	for _, line := range strings.Split(text, "\n") {
		if m := searchHitLine.FindStringSubmatch(line); m != nil {
			if name := credentialShape(m[1]); name != "" {
				withheld[name]++
				continue
			}
		}
		kept = append(kept, line)
	}
	if len(withheld) == 0 {
		return text
	}
	total := 0
	var names []string
	for n, c := range withheld {
		total += c
		names = append(names, n)
	}
	sort.Strings(names)
	out := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if out != "" {
		out += "\n"
	}
	return out + fmt.Sprintf("... %d match(es) in credential-shaped files (%s) were withheld by Commandem; read the file explicitly if you need it.\n", total, strings.Join(names, ", "))
}

func decodeLocalToolArgs(raw string, dst any) error {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("arguments must be one known JSON object: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("arguments contain trailing JSON")
	}
	return nil
}

func localProjectPath(root, requested string) (string, string, error) {
	if strings.TrimSpace(requested) == "" {
		return "", "", fmt.Errorf("path is required")
	}
	rel, err := policy.LocalResource(root, requested)
	if err != nil {
		return "", "", err
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(canonicalRoot, filepath.FromSlash(rel)), rel, nil
}

// Read caps. Lines: what one call may return. Bytes: the ceiling on the result
// regardless of line shape (a single multi-megabyte line is one "line").
const (
	localReadMaxLines = 400
	localReadMaxBytes = 128 * 1024
)

func localReadFile(path string, offset, limit int) localchat.ToolResult {
	if info, err := os.Stat(path); err != nil {
		return localToolError("Read failed: ", err)
	} else if info.Size() > 4*1024*1024 {
		return localchat.ToolResult{Text: "Read failed: file is larger than 4 MiB.", IsError: true}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return localToolError("Read failed: ", err)
	}
	if len(b) > 4*1024*1024 || !utf8.Valid(b) {
		return localchat.ToolResult{Text: "Read failed: file is larger than 4 MiB or is not UTF-8 text.", IsError: true}
	}
	text := string(b)
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") {
		lines = lines[:len(lines)-1] // the final newline ends the last line; it does not start another
	}
	total := len(lines)
	if offset < 1 {
		offset = 1
	}
	// A label is owed only when OUR cap shortened the answer; a slice the model
	// asked for (an explicit limit within the cap) needs none.
	lineCapApplies := limit <= 0 || limit > localReadMaxLines
	if lineCapApplies {
		limit = localReadMaxLines
	}
	start := offset - 1
	if start >= total {
		return localchat.ToolResult{Text: fmt.Sprintf("Read succeeded: offset %d is beyond the end of the file (%d lines).", offset, total)}
	}
	end := start + limit
	if end > total {
		end = total
	}
	var out strings.Builder
	shown := start
	byteCut := false
	for i := start; i < end; i++ {
		row := fmt.Sprintf("%d\t%s\n", i+1, lines[i])
		if out.Len()+len(row) > localReadMaxBytes {
			// Cap by bytes, not only by lines: one very long line must not
			// bypass the cap. Keep what fits, on a rune boundary, and say so.
			room := localReadMaxBytes - out.Len()
			if room > 0 {
				cut := row[:room]
				for len(cut) > 0 && !utf8.ValidString(cut) {
					cut = cut[:len(cut)-1]
				}
				out.WriteString(cut)
				out.WriteString("\n")
			}
			fmt.Fprintf(&out, "... output truncated by Commandem at %d bytes (line %d is longer than the remaining room)\n", localReadMaxBytes, i+1)
			byteCut = true
			shown = i
			if room > 0 {
				shown = i + 1
			}
			break
		}
		out.WriteString(row)
		shown = i + 1
	}
	// Label every cap so the model can page instead of assuming it saw it all.
	if !byteCut && lineCapApplies && shown < total {
		fmt.Fprintf(&out, "... showing lines %d-%d of %d; call read_file with offset %d for more\n", offset, shown, total, shown+1)
	} else if byteCut {
		fmt.Fprintf(&out, "... showing lines %d-%d of %d (byte cap); call read_file with offset %d for more\n", offset, shown, total, shown+1)
	}
	return localchat.ToolResult{Text: out.String()}
}

// ripgrepBin locates rg ("" when it is not installed). It is a variable so a
// test can run each searcher path explicitly instead of whichever one the
// machine happens to have.
var ripgrepBin = func() string {
	p, err := exec.LookPath("rg")
	if err != nil {
		return ""
	}
	return p
}

func localSearch(ctx context.Context, path, query, glob string) localchat.ToolResult {
	rg := ripgrepBin()
	if rg == "" {
		return localSearchFallback(ctx, path, query, glob)
	}
	// --hidden so ripgrep sees the same files as the fallback (dotfiles such as
	// .env, still minus anything .gitignore excludes): a credential-shaped hit
	// is then withheld behind the labelled line on both paths, instead of being
	// silently skipped on one. The .git exclusion goes last so a caller's glob
	// cannot re-include it.
	args := []string{"--line-number", "--color", "never", "--max-count", "200", "--hidden"}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	args = append(args, "--glob", "!.git/")
	args = append(args, "--", query, path)
	cmd := exec.CommandContext(ctx, rg, args...)
	var out cappedOutput
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return localchat.ToolResult{Text: "No matches found."}
		}
		// rg can emit credential-file matches before an I/O error or signal.
		// The failure is named, but partial stdout/stderr must not become tool
		// content before the caller's success-only credential-hit filter.
		return localchat.ToolResult{Text: "Search failed: " + err.Error() + ". Partial search output was withheld by Commandem.", IsError: true}
	}
	return localchat.ToolResult{Text: out.String()}
}

func localEditFile(path, oldText, newText string) localchat.ToolResult {
	if info, err := os.Stat(path); err != nil {
		return localToolError("Edit failed: ", err)
	} else if info.Size() > 4*1024*1024 {
		return localchat.ToolResult{Text: "Edit failed: file is larger than 4 MiB.", IsError: true}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return localToolError("Edit failed: ", err)
	}
	if len(b) > 4*1024*1024 || !utf8.Valid(b) {
		return localchat.ToolResult{Text: "Edit failed: file is larger than 4 MiB or is not UTF-8 text.", IsError: true}
	}
	if count := strings.Count(string(b), oldText); count != 1 {
		return localchat.ToolResult{Text: fmt.Sprintf("Edit failed: old_text matched %d times; exactly one match is required.", count), IsError: true}
	}
	perm := os.FileMode(0o644)
	if info, statErr := os.Stat(path); statErr == nil {
		perm = info.Mode().Perm()
	}
	updated := strings.Replace(string(b), oldText, newText, 1)
	if err := store.WriteAtomic(path, []byte(updated), perm); err != nil {
		return localToolError("Edit failed: ", err)
	}
	return localchat.ToolResult{Text: "Edited " + path}
}

// localShellPath is the shell the local tool executor runs commands under:
// /bin/zsh where it exists (always on macOS, unchanged there), else POSIX
// /bin/sh, so the tool still works on a Linux host without zsh instead of
// failing every command with "fork/exec /bin/zsh: no such file".
func localShellPath() string {
	if _, err := os.Stat("/bin/zsh"); err == nil {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

// localShellTimeout bounds one shell call. A command that never exits (or one
// that backgrounds a child holding the output pipe) must end with a named
// timeout, not hold the whole turn. COMMANDEM_LOCAL_SHELL_TIMEOUT (a Go
// duration) overrides the default; the stress battery uses it to keep its
// hung-tool scenario short.
func localShellTimeout() time.Duration {
	d, _ := localShellTimeoutOverride()
	return d
}

// localShellTimeoutOverride returns the limit and whether the environment
// override is what set it (disclosed on the turn).
func localShellTimeoutOverride() (time.Duration, bool) {
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_SHELL_TIMEOUT")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d, true
		}
	}
	return 2 * time.Minute, false
}

func localShell(ctx context.Context, cwd, command string) localchat.ToolResult {
	timeout := localShellTimeout()
	runCtx, cancelRun := context.WithTimeout(ctx, timeout)
	defer cancelRun()
	cmd := exec.CommandContext(runCtx, localShellPath(), "-lc", command)
	// After the kill, stop waiting for output pipes a surviving child still holds.
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = cwd
	// internal/stashguard: the local tool executor is one of the four agent
	// classes the guard names explicitly. Note the honest gap recorded in
	// stashguard's doc comment: "-lc" is a LOGIN shell, so a dotfile that
	// overwrites PATH wholesale (rather than prepending/appending) can push
	// the shim back off before the command runs -- best-effort, not a wall.
	env := childenv.WithoutServerTokens(os.Environ())
	cmd.Env = stashguard.PrependPATH(childenv.WithCommandemPath(env))
	var out cappedOutput
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := out.String()
	if runCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		return localchat.ToolResult{Text: fmt.Sprintf("Command timed out after %s (the shell limit; set COMMANDEM_LOCAL_SHELL_TIMEOUT to change it) and was stopped. A child it started may still be running.\n%s", timeout, text), IsError: true}
	}
	if strings.TrimSpace(text) == "" {
		text = "Command completed with no output."
	}
	if err != nil {
		return localchat.ToolResult{Text: fmt.Sprintf("Command failed: %v\n%s", err, text), IsError: true}
	}
	return localchat.ToolResult{Text: text}
}

func localToolError(prefix string, err error) localchat.ToolResult {
	return localchat.ToolResult{Text: prefix + err.Error(), IsError: true}
}

type cappedOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (w *cappedOutput) Write(p []byte) (int, error) {
	n := len(p)
	const capBytes = 256 * 1024
	if remaining := capBytes - w.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
			w.truncated = true
		}
		_, _ = w.buf.Write(p)
	} else {
		w.truncated = true
	}
	return n, nil
}

func (w *cappedOutput) String() string {
	if w.truncated {
		return w.buf.String() + "\n... output truncated by Commandem\n"
	}
	return w.buf.String()
}

// localSearchFallback is the bounded pure-Go search used when ripgrep is not
// installed. File selection is `git ls-files -co --exclude-standard` (so
// .gitignore is honoured) inside a work tree, else a walk that skips VCS and
// dependency directories. Files over 1 MiB or containing NUL are skipped, and
// output stops at 200 matches or 128 KiB.
// localSearchGlob keeps basename globs recursive and matches slash-containing
// globs against the path relative to the search root.
func localSearchGlob(glob string) func(string) bool {
	glob = filepath.ToSlash(glob)
	if !strings.Contains(glob, "/") {
		return func(rel string) bool {
			ok, _ := filepath.Match(glob, filepath.Base(rel))
			return ok
		}
	}
	pattern := strings.Split(strings.TrimPrefix(glob, "/"), "/")
	return func(rel string) bool {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		// matched[n] means the pattern consumed so far matches the first n
		// path components. ** consumes zero or more whole components.
		matched := make([]bool, len(parts)+1)
		matched[0] = true
		for _, segment := range pattern {
			if segment == "**" {
				for i := range parts {
					matched[i+1] = matched[i+1] || matched[i]
				}
				continue
			}
			for i := len(parts) - 1; i >= 0; i-- {
				ok, _ := filepath.Match(segment, parts[i])
				matched[i+1] = matched[i] && ok
			}
			matched[0] = false
		}
		return matched[len(parts)]
	}
}

func localSearchFallback(ctx context.Context, path, query, glob string) localchat.ToolResult {
	re, err := regexp.Compile(query)
	if err != nil {
		re = regexp.MustCompile(regexp.QuoteMeta(query))
	}
	info, err := os.Stat(path)
	if err != nil {
		return localToolError("Search failed: ", err)
	}
	base := path
	var files []string
	if !info.IsDir() {
		base = filepath.Dir(path)
		files = []string{path}
	} else {
		cmd := safegit.Command(ctx, path, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		if out, gerr := cmd.Output(); gerr == nil {
			for _, rel := range strings.Split(string(out), "\x00") {
				if rel != "" {
					files = append(files, filepath.Join(path, rel))
				}
			}
		} else {
			_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, werr error) error {
				if werr != nil || ctx.Err() != nil {
					return nil
				}
				if d.IsDir() {
					switch d.Name() {
					case ".git", "node_modules", ".build", "vendor":
						return filepath.SkipDir
					}
					return nil
				}
				files = append(files, p)
				return nil
			})
		}
	}
	var matchesGlob func(string) bool
	if glob != "" {
		matchesGlob = localSearchGlob(glob)
	}
	var out strings.Builder
	matches := 0
	for _, f := range files {
		if ctx.Err() != nil || matches >= 200 || out.Len() > 128*1024 {
			break
		}
		rel, rerr := filepath.Rel(base, f)
		if rerr != nil {
			rel = f
		}
		if matchesGlob != nil && !matchesGlob(rel) {
			continue
		}
		fi, err := os.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
			continue
		}
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		perFile := 0
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if strings.IndexByte(line, 0) >= 0 {
				break // binary
			}
			if re.MatchString(line) {
				fmt.Fprintf(&out, "%s:%d:%s\n", rel, n, line)
				matches++
				perFile++
				if perFile >= 200 || matches >= 200 || out.Len() > 128*1024 {
					break
				}
			}
		}
		fh.Close()
	}
	if matches == 0 {
		return localchat.ToolResult{Text: "No matches found."}
	}
	if matches >= 200 || out.Len() > 128*1024 {
		out.WriteString("... output truncated by Commandem\n")
	}
	return localchat.ToolResult{Text: out.String()}
}
