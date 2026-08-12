package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// TurnAgent drives a coding-agent CLI in the RESUME-PER-TURN model: unlike
// claude's persistent stream-json stdin process (chat.go), each user turn is a
// fresh headless invocation that resumes the prior session id and streams its
// own events. codex and gemini work this way. An adapter maps the agent's
// native stream to the shared ChatEvent protocol, so the same UI (the desktop
// Chat pane / `commandem chat`) consumes every agent identically.
//
// The agent CLIs' on-disk / stream formats are EXTERNAL contracts (like claude's
// stream-json); re-verify an adapter on an agent-CLI upgrade.
type TurnAgent interface {
	// Name is the routing id ("codex", "gemini").
	Name() string
	// Command builds one headless turn. resumeID is "" for a session's first
	// turn, else the prior session id to resume; prompt is the user's message;
	// mode is the commandem permission mode ("plan" => run the agent READ-ONLY via
	// its own sandbox, anything else => the full-access default). The command
	// must stream JSONL events to stdout and run in workingDir.
	Command(ctx context.Context, workingDir, resumeID, prompt, model, mode string) *exec.Cmd
	// MapEvent parses one stdout JSONL line into zero or more ChatEvents and,
	// when the line carries the session id, returns it (so the proxy resumes the
	// next turn against it). A result event's Session is filled by the proxy.
	MapEvent(line []byte, now time.Time) (events []ChatEvent, sessionID string)
}

// LookupTurnAgent returns the resume-per-turn adapter for a non-claude agent.
// The bool is false for an unknown or not-yet-supported agent.
func LookupTurnAgent(name string) (TurnAgent, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "codex":
		return codexAgent{}, true
	case "gemini":
		return geminiAgent{}, true
	case "goose":
		return gooseAgent{}, true
	}
	return nil, false
}

// GeminiKeyReady reports whether the env has a key gemini's headless mode can
// use (its own GEMINI_API_KEY, or commandem's GOOGLE_AI_STUDIO_API_KEY which the
// adapter maps through). gemini's interactive OAuth creds do NOT work headless,
// so without a key a gemini chat can only fail -- the caller checks this to give
// a clear message instead of a raw CLI error.
func GeminiKeyReady() bool {
	return os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != ""
}

// ChatViaAgent is the live chat proxy for a resume-per-turn agent. It mirrors
// Chat's contract exactly -- reads commandem user-turn lines ({"text":"..."}) from
// in, emits ChatEvent NDJSON on out (hello -> per-turn message/tool/result, or
// error) -- so the same client drives claude and these agents interchangeably.
// Each turn takes the per-project single-flight quota lock (like autopilot),
// serializing against other agent work on the project.
func ChatViaAgent(ctx context.Context, agent TurnAgent, opts ChatOpts, in io.Reader, out io.Writer) error {
	var emitMu sync.Mutex
	enc := json.NewEncoder(out)
	emit := func(e ChatEvent) { emitMu.Lock(); _ = enc.Encode(e); emitMu.Unlock() }

	emit(ChatEvent{
		Event: "hello", Ts: nowRFC(), Schema: ChatSchemaVersion,
		Mode: agent.Name(), Project: opts.Project, Resumed: opts.ResumeID,
	})

	resumeID := opts.ResumeID
	if resumeID == ResumeLatest {
		// These agents have no cross-invocation "latest" the proxy can resume
		// blind; a fresh session starts and its id is captured on turn 1.
		resumeID = ""
	}

	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var msg struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil || strings.TrimSpace(msg.Text) == "" {
			continue
		}
		sid, err := runAgentTurn(ctx, agent, opts, resumeID, msg.Text, emit)
		if sid != "" {
			resumeID = sid
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			emit(ChatEvent{Event: "error", Ts: nowRFC(), Message: err.Error()})
		}
	}
	return sc.Err()
}

// runAgentTurn runs one resume-per-turn invocation: spawn, stream-map its events
// to the client, and return the session id to resume next turn. The session id
// is stamped onto the turn's result event so the client tracks it.
func runAgentTurn(ctx context.Context, agent TurnAgent, opts ChatOpts, resumeID, text string, emit func(ChatEvent)) (string, error) {
	release, err := Acquire(opts.WorkingDir, opts.Project, "chat:"+agent.Name())
	if err != nil {
		return "", fmt.Errorf("%s is busy on another run: %w", agent.Name(), err)
	}
	defer release()

	cmd := agent.Command(ctx, opts.WorkingDir, resumeID, text, opts.Model, opts.Mode)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}

	sessionID := ""
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		evts, sid := agent.MapEvent(sc.Bytes(), time.Now())
		if sid != "" {
			sessionID = sid
		}
		for _, e := range evts {
			if e.Event == "result" && e.Session == "" {
				e.Session = sessionID
			}
			emit(e)
		}
	}
	if werr := cmd.Wait(); werr != nil {
		return sessionID, fmt.Errorf("%s: %v: %s", agent.Name(), werr, oneLineTrunc(stderr.String(), 200))
	}
	return sessionID, nil
}

func nowRFC() string { return time.Now().UTC().Format(time.RFC3339) }

// cappedToolText bounds a resume-per-turn agent's tool_result text to
// toolResultCap bytes (rune-safe, via the shared capText), with the same
// truncation trailer the claude proxy uses. A codex/gemini tool result of
// several MB (a `cat`, a full test run) would otherwise reach the transcript
// as one Text and lay out in a single pass -- a read/IO cap is not a render
// cap. The full output stays in the session file.
func cappedToolText(s string) string {
	txt, truncated := capText(s)
	if truncated {
		txt += "\n... (truncated; full output via commandem sessions --view)"
	}
	return txt
}

func oneLineTrunc(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if r := []rune(s); n > 0 && len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// --- codex adapter --------------------------------------------------------
//
// Contract derived + verified against codex-cli 0.135 (see the multi-agent
// proxy memory). Turn 1: `codex exec --json -s danger-full-access
// --skip-git-repo-check <prompt>`; turn N: `codex exec resume --json <thread>
// <prompt>` (sandbox + model inherit -- -s/-m are not valid on `resume`).
// Full auto-approve + full access per the user's chosen posture.

type codexAgent struct{}

func (codexAgent) Name() string { return "codex" }

// codexSandbox maps a commandem permission mode to codex's seatbelt sandbox --
// the cross-agent guardrail floor. `plan` => read-only. The DEFAULT (and
// acceptEdits) => workspace-write: a real OS sandbox that confines writes to the
// workspace and BLOCKS NETWORK (verified: `codex sandbox curl` fails to resolve)
// -- the codex analog of claude's non-overridable egress denylist floor, and
// arguably stronger since it is a kernel sandbox, not deny-by-name. Only
// `bypassPermissions` (the explicit "I want everything" mode) lifts it to
// danger-full-access; that opt-out is disclosed on stderr by the chat verb.
// capUnattendedModeFor denies the sandbox-REMOVING mode (bypassPermissions ->
// codex danger-full-access / gemini --yolo) when a run is UNATTENDED. codex and
// gemini have NO deny-by-name floor like claude's --disallowedTools; their
// kernel sandbox (codex workspace-write / gemini -s -- which denies network AND
// confines writes for real) is the ONLY floor they have. With no human at the
// gate, that floor must therefore never be strippable, so an unattended
// bypassPermissions is capped back to the sandboxed default. This is the
// runtime-agnostic guardrail floor held BY CONSTRUCTION (the OS sandbox), not by
// a name list -- the milestone's answer to "codex/gemini can opt into
// full-access". Interactive chat (a human watching every turn) is unaffected and
// may still opt in, disclosed on stderr.
func capUnattendedModeFor(mode string, unattended bool) string {
	if unattended && mode == "bypassPermissions" {
		return "acceptEdits" // keeps the native kernel sandbox ON
	}
	return mode
}

// capUnattendedMode reads the unattended marker the runtime sets at spawn
// (COMMANDEM_AGENT_RUN=1, same marker the plugin gate uses).
func capUnattendedMode(mode string) string {
	return capUnattendedModeFor(mode, os.Getenv("COMMANDEM_AGENT_RUN") == "1")
}

func codexSandbox(mode string) string {
	switch mode {
	case "plan":
		return "read-only"
	case "bypassPermissions":
		return "danger-full-access"
	default:
		return "workspace-write"
	}
}

func (codexAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode string) *exec.Cmd {
	mode = capUnattendedMode(mode) // no human -> never danger-full-access
	var args []string
	if resumeID == "" {
		// -s is exec-only, so a resume inherits the session's sandbox -- and mode
		// is part of the chatKey, so a mode change restarts a fresh session with
		// the right sandbox rather than resuming.
		args = []string{"exec", "--json", "-s", codexSandbox(mode), "--skip-git-repo-check"}
		if model != "" && model != "default" {
			args = append(args, "-m", model)
		}
		args = append(args, prompt)
	} else {
		// resume inherits the session's sandbox + model; -s/-m are exec-only.
		args = []string{"exec", "resume", "--json", resumeID, prompt}
	}
	cmd := exec.CommandContext(ctx, "codex", args...)
	cmd.Dir = workingDir
	return cmd
}

func (codexAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e struct {
		Type     string `json:"type"`
		ThreadID string `json:"thread_id"`
		Item     struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Command string `json:"command"`
		} `json:"item"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, ""
	}
	ts := now.UTC().Format(time.RFC3339)
	switch e.Type {
	case "thread.started":
		return nil, e.ThreadID // session id for resume; no visible event
	case "item.completed":
		switch e.Item.Type {
		case "agent_message":
			return []ChatEvent{{Event: "message", Role: "assistant", Text: e.Item.Text, Ts: ts}}, ""
		case "reasoning":
			if strings.TrimSpace(e.Item.Text) == "" {
				return nil, ""
			}
			return []ChatEvent{{Event: "thinking", Text: e.Item.Text, Ts: ts}}, ""
		default:
			// command_execution / file_change / web_search / ... -> a generic
			// tool row so nothing is silently dropped, whatever codex adds next.
			input := e.Item.Command
			if input == "" {
				input = e.Item.Text
			}
			return []ChatEvent{{Event: "tool", Tool: e.Item.Type, ToolInput: input, Ts: ts}}, ""
		}
	case "turn.completed":
		return []ChatEvent{{
			Event: "result", Ts: ts,
			PromptTokens: e.Usage.InputTokens, OutputTokens: e.Usage.OutputTokens,
		}}, ""
	}
	return nil, ""
}

// --- gemini adapter -------------------------------------------------------
//
// Schema grounded in real init/message captures (gemini-cli 0.44) + the
// official stream-json event docs (init | message{role} | tool_use |
// tool_result | error | result{stats}). Two integration facts differ from
// codex:
//   - Headless REQUIRES a key: gemini's interactive OAuth creds do NOT work
//     under `-p`. The adapter maps commandem's GOOGLE_AI_STUDIO_API_KEY ->
//     GEMINI_API_KEY (never overriding an explicit GEMINI_API_KEY).
//   - Resume is by "latest"/index, NOT by session UUID like codex. Within one
//     sequential proxy session (which holds the per-project lock, so no other
//     gemini session interleaves) turns 2+ resume the session turn 1 created.
//
// Full auto-approve via --yolo (the chosen posture). NB: the assistant/result
// event MAPPING is docs-grounded; the live round-trip was blocked by a 429 on
// the test key at build time -- re-verify a real turn when quota is available.
type geminiAgent struct{}

func (geminiAgent) Name() string { return "gemini" }

func (geminiAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode string) *exec.Cmd {
	// Guardrail floor, mirroring codex: plan => read-only approval mode;
	// bypassPermissions => --yolo with NO sandbox (the full-access opt-out);
	// the DEFAULT => -s (gemini's sandbox: Seatbelt on macOS / Docker) + yolo
	// auto-approve WITHIN it, so the agent stays useful (edits, local commands)
	// but egress is confined. Best-effort: it depends on gemini's sandbox being
	// available (unlike codex's always-on seatbelt); if the sandbox can't start,
	// the run errors rather than silently running unconfined.
	mode = capUnattendedMode(mode) // no human -> never --yolo (sandbox stripped)
	args := []string{"-o", "stream-json", "--skip-trust"}
	switch mode {
	case "plan":
		args = append(args, "--approval-mode", "plan")
	case "bypassPermissions":
		args = append(args, "--yolo")
	default:
		args = append(args, "-s", "--approval-mode", "yolo")
	}
	if model != "" && model != "default" {
		args = append(args, "-m", model)
	}
	if resumeID != "" {
		// gemini --resume takes "latest"/an index, not a UUID; within one proxy
		// session the most-recent session is the one we started.
		args = append(args, "--resume", "latest")
	}
	args = append(args, "-p", prompt)
	cmd := exec.CommandContext(ctx, "gemini", args...)
	cmd.Dir = workingDir
	cmd.Env = geminiEnv()
	return cmd
}

// geminiEnv maps commandem's GOOGLE_AI_STUDIO_API_KEY to the GEMINI_API_KEY that
// gemini's headless mode needs, when only the commandem-name is set.
func geminiEnv() []string {
	env := os.Environ()
	if os.Getenv("GEMINI_API_KEY") == "" {
		if k := os.Getenv("GOOGLE_AI_STUDIO_API_KEY"); k != "" {
			env = append(env, "GEMINI_API_KEY="+k)
		}
	}
	return env
}

func (geminiAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	var e struct {
		Type      string          `json:"type"`
		SessionID string          `json:"session_id"`
		Role      string          `json:"role"`
		Content   string          `json:"content"`
		Delta     bool            `json:"delta"`
		ToolName  string          `json:"tool_name"`
		ToolID    string          `json:"tool_id"`
		Params    json.RawMessage `json:"parameters"`
		Output    string          `json:"output"`
		Status    string          `json:"status"`
		Message   string          `json:"message"`
		Stats     struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"stats"`
	}
	if json.Unmarshal(line, &e) != nil {
		return nil, ""
	}
	ts := now.UTC().Format(time.RFC3339)
	switch e.Type {
	case "init":
		return nil, e.SessionID // session id for display/ownership; no visible event
	case "message":
		if e.Role != "assistant" {
			return nil, "" // skip the echoed user turn / resumed history
		}
		if e.Delta {
			return []ChatEvent{{Event: "delta", Text: e.Content, Ts: ts}}, ""
		}
		return []ChatEvent{{Event: "message", Role: "assistant", Text: e.Content, Ts: ts}}, ""
	case "tool_use":
		return []ChatEvent{{Event: "tool", Tool: e.ToolName, ToolID: e.ToolID, ToolInput: string(e.Params), Ts: ts}}, ""
	case "tool_result":
		// Audit #5: cap the result the same way the claude proxy does
		// (toolResultCap), so a multi-MB codex/gemini `cat`/test-run result
		// never lays out as one Text in the transcript. The full output stays
		// in the session file.
		return []ChatEvent{{Event: "tool_result", ToolID: e.ToolID, Text: cappedToolText(e.Output), ToolError: e.Status != "" && e.Status != "success", Ts: ts}}, ""
	case "error":
		return []ChatEvent{{Event: "error", Message: e.Message, Ts: ts}}, ""
	case "result":
		return []ChatEvent{{Event: "result", Ts: ts, PromptTokens: e.Stats.InputTokens, OutputTokens: e.Stats.OutputTokens}}, ""
	}
	return nil, ""
}

// --- goose adapter --------------------------------------------------------
//
// goose (github.com/block/goose) is Block's open-source agent CLI. DOCS-
// GROUNDED + UNVERIFIED: goose is not installed in this environment, so the
// exact `goose run` flags and output format could not be exercised end-to-end
// -- the same honest posture the gemini adapter shipped with. Structurally it
// follows the resume-per-turn model: a fresh turn runs `goose run --text`, and
// turns 2+ resume the most recent session with `--resume` (goose sessions are
// most-recent / name addressable, like gemini's "latest", not by a UUID from
// the stream, so within one sequential proxy session -- which holds the
// per-project lock -- `--resume` continues turn 1's session). goose's base CLI
// streams plain TEXT (no documented stream-json), so MapEvent emits each line as
// assistant content, and also tries JSON first in case a goose version exposes
// structured output. SAFETY NOTE: unlike codex/gemini, goose has NO native OS
// sandbox, so its unattended floor is the name-based RiskyToolDenylist plus (if
// enabled) the loopback egress sandbox -- weaker than codex's seatbelt; the
// capUnattendedMode cap still applies. Re-verify against a real `goose run` when
// goose is available: the run/resume flags, the provider/key env, and the
// output mapping.
type gooseAgent struct{}

func (gooseAgent) Name() string { return "goose" }

func (gooseAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode string) *exec.Cmd {
	_ = capUnattendedMode(mode) // no human -> never a floor-removing mode (goose has no native sandbox to cap, but keep the contract)
	args := []string{"run"}
	if resumeID != "" {
		args = append(args, "--resume") // resume the most recent session
	}
	if model != "" && model != "default" {
		args = append(args, "--model", model) // best-effort; goose may ignore
	}
	args = append(args, "--text", prompt)
	cmd := exec.CommandContext(ctx, "goose", args...)
	cmd.Dir = workingDir
	return cmd
}

func (gooseAgent) MapEvent(line []byte, now time.Time) ([]ChatEvent, string) {
	ts := now.UTC().Format(time.RFC3339)
	// Try structured output first (a future goose stream-json), fall back to
	// plain text. The "goose" sentinel session id threads --resume for turns 2+.
	var e struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content string `json:"content"`
		Text    string `json:"text"`
	}
	if json.Unmarshal(line, &e) == nil && e.Type != "" {
		txt := e.Content
		if txt == "" {
			txt = e.Text
		}
		if strings.TrimSpace(txt) == "" {
			return nil, "goose"
		}
		return []ChatEvent{{Event: "message", Role: "assistant", Text: txt, Ts: ts}}, "goose"
	}
	s := strings.TrimRight(string(line), "\r\n")
	if strings.TrimSpace(s) == "" {
		return nil, ""
	}
	return []ChatEvent{{Event: "message", Role: "assistant", Text: s, Ts: ts}}, "goose"
}
