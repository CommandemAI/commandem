// Package localchat is the conversation engine behind `chat --agent local`
// (roadmap phase 412): open-source models served by a LOCAL OpenAI-compatible
// server (ollama / LM Studio / vLLM / llama.cpp) as first-class chat agents.
//
// Route-never-rebuild: the server owns inference and model management
// (`ollama pull` etc.); commandem talks to the loopback HTTP API every one of
// those servers already speaks (internal/llm's discovery is reused verbatim).
// The server is STATELESS across turns, so commandem owns the conversation:
// each session is a JSONL file under the support dir, keyed by the encoded
// working directory (the ~/.claude convention, so a project rename migration
// story stays the same shape).
//
// DIRECTIVES PARITY: the system prompt carries the project's standing context
// (CLAUDE.md, which holds the brief-managed block) capped to the small window
// a local model actually has -- the InputCharBudget lesson: a 4k-window model
// gets the capped form, not an overflow error.
//
// Tool-capable turns are opt-in through TurnOpts.HandleTool. The model server
// never executes anything itself: it can only propose one of the bounded tool
// schemas below, and the caller returns the result after applying its gate.
package localchat

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Msg is one persisted conversation turn.
type Msg struct {
	Role              string                        `json:"role"`
	Text              string                        `json:"text"`
	TS                string                        `json:"ts"`
	Details           []sessiongraph.ActivityDetail `json:"details,omitempty"`
	EarlierSteps      int                           `json:"earlierSteps,omitempty"`
	ActivityTruncated bool                          `json:"activityTruncated,omitempty"`
	// Usage the model server reported for the turn (assistant lines only),
	// so the all-agents Usage pane can read it. Additive: a line from before
	// this, or from a server that reported nothing, carries none (unknown,
	// not zero). Cwd lets a reader attribute the tokens to a project.
	UsageReported bool   `json:"usageReported,omitempty"`
	PromptTokens  int    `json:"promptTokens,omitempty"`
	OutputTokens  int    `json:"outputTokens,omitempty"`
	Cwd           string `json:"cwd,omitempty"`
	Model         string `json:"model,omitempty"`
}

// ToolCall is a model-proposed operation. Arguments is the raw JSON object
// supplied by the OpenAI-compatible stream; the agents layer validates it and
// remains the sole executor.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolResult is fed back to the model after Commandem has allowed, denied, or
// failed a proposed operation. A denial is data for the model, not authority
// to choose another execution path.
type ToolResult struct {
	Text    string
	IsError bool
}

type ToolHandler func(context.Context, ToolCall) ToolResult

// History is a bounded read of a session.
type History struct {
	Messages  []Msg
	Truncated bool
}

// ListedSession is the stable picker metadata shared with the other session
// providers. Local transcripts are commandem-owned, so every field can be
// derived without asking the model server or spending a token.
type ListedSession struct {
	ID                string    `json:"id"`
	Provider          string    `json:"provider"`
	Title             string    `json:"title,omitempty"`
	LastActivity      time.Time `json:"last_activity"`
	Messages          int       `json:"messages"`
	MessagesTruncated bool      `json:"messages_truncated,omitempty"`
	Path              string    `json:"path"`
}

const (
	// Writer and reader share this serialized record bound, including newline.
	historyRecordBytes = 4 * 1024 * 1024
	// historyReplayCap bounds a resume's replay, like the codex/gemini
	// adapters bound theirs.
	historyReplayCap = 200
	// contextTurnsCap bounds how many prior turns ride in the request. The
	// full record stays on disk; the request carries a tail.
	contextTurnsCap = 40
	// systemPromptCap bounds the whole injected briefing (identity, chat
	// directives, CLAUDE.md and AGENTS.md). buildSystemPrompt spends it rules
	// first: first-N truncation silently removed the rules from long guides
	// because commandem brief appends them near the end.
	systemPromptCap = 12000
	// maxTokens is generous because the qwen3 grading incident proved a
	// starved budget makes a reasoning model return EMPTY answers.
	maxTokens = 4096
)

// encodeDir mirrors claude's project-dir encoding (slashes to dashes) so the
// storage layout is familiar and the rename-migration directive applies as
// written. The path is canonicalized FIRST: the very first live smoke wrote a
// session under /tmp/... and failed to resume it from /private/tmp/... --
// macOS's /tmp symlink split one working dir into two session stores. Same
// lesson policy.LocalResource already carries.
func encodeDir(workingDir string) string {
	dir := strings.TrimRight(workingDir, "/")
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return strings.ReplaceAll(dir, "/", "-")
}

func sessionsDir(workingDir string) string {
	return support.Path(filepath.Join("localchat", encodeDir(workingDir)))
}

func sessionPath(workingDir, id string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		}
		return '-'
	}, strings.ToLower(id))
	return filepath.Join(sessionsDir(workingDir), safe+".jsonl")
}

// NewSessionID is time-sortable plus enough randomness to never collide.
// Provider stream limits. Before the first byte the server may be loading a
// large model cold (minutes), so the first-byte allowance is longer than the
// idle limit that applies once data is flowing. Overrides, both Go durations:
// COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT and COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT.
const (
	defaultFirstByteTimeout = 10 * time.Minute
	defaultIdleTimeout      = 5 * time.Minute
	envFirstByteTimeout     = "COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT"
	envIdleTimeout          = "COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT"
)

func envDuration(name string, def time.Duration) (time.Duration, bool) {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d, true
		}
	}
	return def, false
}

// streamLimits returns the first-byte and idle limits and the names of any
// environment overrides in effect (disclosed once per turn).
func streamLimits() (firstByte, idle time.Duration, overrides []string) {
	firstByte, fo := envDuration(envFirstByteTimeout, defaultFirstByteTimeout)
	idle, io := envDuration(envIdleTimeout, defaultIdleTimeout)
	if fo {
		overrides = append(overrides, envFirstByteTimeout+"="+firstByte.String())
	}
	if io {
		overrides = append(overrides, envIdleTimeout+"="+idle.String())
	}
	return
}

// contentText reads a delta.content that is a string or an array of parts. A
// shape it cannot read returns a named description for a notice.
func contentText(raw json.RawMessage) (text, problem string) {
	trimmed := strings.TrimSpace(string(raw))
	switch {
	case trimmed == "" || trimmed == "null":
		return "", ""
	case strings.HasPrefix(trimmed, `"`):
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "", "Skipped an unreadable string content chunk from the provider."
		}
		return s, ""
	case strings.HasPrefix(trimmed, "["):
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) != nil {
			return "", "Skipped a provider content array Commandem could not read."
		}
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String(), ""
	}
	return "", "Skipped a provider content chunk of an unsupported type (expected text or an array of text parts)."
}

// argumentText normalises function.arguments: a JSON string is unquoted, an
// object or array is taken as its own JSON text (then validated like any other
// arguments), and null or absent is empty.
func argumentText(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	switch {
	case trimmed == "" || trimmed == "null":
		return ""
	case strings.HasPrefix(trimmed, `"`):
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	}
	return trimmed
}

// maxIdenticalInvalid is how many identical invalid tool calls in a row end the
// turn (owner decision 2026-11-13).
const maxIdenticalInvalid = 3

// maxCallsPerMessage bounds how many tool calls one assistant message may run.
// A model that floods a message gets the first calls executed and a named
// refusal for the rest.
const maxCallsPerMessage = 16

// generatedSessionID is the shape NewSessionID produces. Only an id of this
// shape may resume with no file (see RunTurnEvents); an arbitrary id that does
// not exist is still refused.
var generatedSessionID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{8}$`)

// issuedPath is the marker written when Commandem issues a session id. It
// exists from the id's issue until the session's first row is saved, or until
// it is older than issuedMaxAge.
func issuedPath(workingDir, id string) string {
	return strings.TrimSuffix(sessionPath(workingDir, id), ".jsonl") + ".issued"
}

// issuedMaxAge bounds how long an issue marker may wait for its first turn to
// be persisted. Older markers are removed when the next chat starts, so a chat
// abandoned after a failed first turn does not leave a marker forever.
const issuedMaxAge = 7 * 24 * time.Hour

// writeIssued writes the marker file. A variable so a test can make it fail.
var writeIssued = store.WriteAtomic

func markIssued(workingDir, id string) error {
	return writeIssued(issuedPath(workingDir, id), []byte(id+"\n"), 0o600)
}

// clearIssued removes a session's marker once the session has a file of its own.
func clearIssued(workingDir, id string) {
	_ = os.Remove(issuedPath(workingDir, id))
}

// pruneIssued removes this project's markers older than issuedMaxAge. It runs
// when a new chat starts, so the directory is listed once per chat, not per turn.
func pruneIssued(workingDir string, now time.Time) {
	dir := sessionsDir(workingDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".issued") {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > issuedMaxAge {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func wasIssued(workingDir, id string) bool {
	_, err := os.Stat(issuedPath(workingDir, id))
	return err == nil
}

func NewSessionID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Append persists one turn (atomic line append via the store primitive).
func Append(workingDir, id, role, text string) error {
	return appendMessage(workingDir, id, Msg{Role: role, Text: text, TS: time.Now().UTC().Format(time.RFC3339)})
}

func appendMessage(workingDir, id string, message Msg) error {
	// Display-rune limits do not bound escaped JSON bytes. Keep the newest
	// complete activity records and report omissions before publishing a row
	// that the same saved-history reader must be able to scan.
	message.Details = append([]sessiongraph.ActivityDetail(nil), message.Details...)
	for {
		line, err := json.Marshal(message)
		if err != nil {
			return err
		}
		if len(line)+1 <= historyRecordBytes {
			return store.AppendLine(sessionPath(workingDir, id), line, 0o600)
		}
		if len(message.Details) == 0 {
			return &SavedMessageSizeError{SerializedBytes: len(line) + 1, MaxBytes: historyRecordBytes}
		}
		// As in the content window, prefer the quiet counter while content
		// remains. If even that cannot fit, count its logical steps honestly.
		oldest := 0
		for index, detail := range message.Details {
			if detail.Kind != "thinking" || strings.TrimSpace(detail.Text) != "" {
				oldest = index
				break
			}
		}
		omitted := message.Details[oldest]
		steps := 1
		if omitted.Kind == "thinking" {
			steps = max(1, omitted.StepCount)
		}
		message.EarlierSteps += steps
		message.ActivityTruncated = true
		message.Details = append(message.Details[:oldest], message.Details[oldest+1:]...)
	}
}

// SavedMessageSizeError discloses why persistence refused without retaining
// source text, tool arguments, session identity or filesystem paths.
type SavedMessageSizeError struct{ SerializedBytes, MaxBytes int }

func (err *SavedMessageSizeError) Error() string {
	return fmt.Sprintf("local saved message exceeds %d-byte record limit: serialized bytes including newline=%d", err.MaxBytes, err.SerializedBytes)
}

// ReadHistory returns a bounded tail of a session. A missing file is an
// error: a resume of an id that has no record must be REPORTED, never a
// silent fresh start (the codex adapter's contract).
func ReadHistory(workingDir, id string) (History, error) {
	_, h, err := readSessionFile(sessionPath(workingDir, id), id)
	return h, err
}

// readSessionFile makes one streaming pass. The display history is a bounded
// tail even when the on-disk conversation is large; metadata still counts all
// valid rows and keeps the first user prompt as the picker title.
func readSessionFile(path, id string) (ListedSession, History, error) {
	f, err := os.Open(path)
	if err != nil {
		return ListedSession{}, History{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ListedSession{}, History{}, err
	}
	s := ListedSession{ID: id, Provider: "local", Path: path, LastActivity: info.ModTime().UTC()}
	var tail []Msg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), historyRecordBytes)
	for sc.Scan() {
		var m Msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Role == "" || (strings.TrimSpace(m.Text) == "" && len(m.Details) == 0 && m.Role != "thinking") {
			continue // torn trailing lines skip, per the jsonl doctrine
		}
		var activity sessiongraph.ActivityWindow
		for _, detail := range m.Details {
			activity.Add(detail)
		}
		m.Details = activity.Details
		m.EarlierSteps = max(0, m.EarlierSteps) + activity.EarlierSteps
		s.MessagesTruncated = s.MessagesTruncated || activity.Truncated || m.ActivityTruncated || m.EarlierSteps > 0
		s.Messages++
		if s.Title == "" && m.Role == "user" {
			title := strings.Join(strings.Fields(m.Text), " ")
			r := []rune(title)
			if len(r) > 100 {
				title = string(r[:100])
			}
			s.Title = title
		}
		if ts, err := time.Parse(time.RFC3339Nano, m.TS); err == nil && ts.After(s.LastActivity) {
			s.LastActivity = ts.UTC()
		}
		if len(tail) < historyReplayCap {
			tail = append(tail, m)
		} else {
			copy(tail, tail[1:])
			tail[len(tail)-1] = m
		}
	}
	if err := sc.Err(); err != nil {
		return ListedSession{}, History{}, err
	}
	h := History{Messages: tail, Truncated: s.MessagesTruncated || s.Messages > historyReplayCap}
	s.MessagesTruncated = h.Truncated
	return s, h, nil
}

// ListSessions names a working dir's non-empty sessions, newest first.
func ListSessions(workingDir string) []string {
	listed, _ := ListSessionInfo(workingDir)
	out := make([]string, 0, len(listed))
	for _, s := range listed {
		out = append(out, s.ID)
	}
	return out
}

// ListSessionInfo returns newest-first local conversations for the History
// pane. Corrupt or empty records are omitted rather than poisoning the whole
// provider list; a read error on the directory itself is reported.
func ListSessionInfo(workingDir string) ([]ListedSession, error) {
	entries, err := os.ReadDir(sessionsDir(workingDir))
	if os.IsNotExist(err) {
		return []ListedSession{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []ListedSession{}
	for _, e := range entries {
		if e.Type().IsRegular() {
			if id, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok {
				s, _, err := readSessionFile(filepath.Join(sessionsDir(workingDir), e.Name()), id)
				if err == nil && s.Messages > 0 {
					out = append(out, s)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivity.Equal(out[j].LastActivity) {
			return out[i].ID < out[j].ID
		}
		return out[i].LastActivity.After(out[j].LastActivity)
	})
	return out, nil
}

// ResolveServer picks the local server: the explicit env/settings URL wins,
// else the same port probe `commandem model` uses. The error names the fix.
func ResolveServer(ctx context.Context) (string, error) {
	if base := strings.TrimRight(os.Getenv("COMMANDEM_LOCAL_LLM_URL"), "/"); base != "" {
		return base, nil
	}
	if url, _, ok := llm.DiscoverLocal(ctx); ok {
		return url, nil
	}
	return "", fmt.Errorf("no local model server found: set COMMANDEM_LOCAL_LLM_URL or start one (ollama serve / LM Studio / llama.cpp)")
}

// BuildSystemPrompt is the directives-parity seam: the standing context the
// CLI agents load natively, capped to what a small window affords.
func BuildSystemPrompt(workingDir, project string) string {
	return buildSystemPrompt(workingDir, project, systemPromptCap)
}

// buildSystemPrompt spends capBytes in priority order (Mission m-8edbf066):
//
//  1. the identity line;
//  2. the chat directives every other agent gets (brief.ChatDirectiveText: how
//     to ask, spelling, reply format; other agents receive them through their
//     instruction file or a first-turn preamble, which the local engine has
//     no loader for);
//  3. each guide's managed standing-directive block (CLAUDE.md, then AGENTS.md
//     unless it repeats the same block, which brief mirrors into both);
//  4. repository prose from CLAUDE.md, then AGENTS.md, with what is left.
//
// Rules outrank prose: a reserve is held back for prose, but a required rule
// is never traded for it. First-N truncation used to drop the rules from long
// guides because brief appends them near the end.
func buildSystemPrompt(workingDir, project string, capBytes int) string {
	head := fmt.Sprintf("You are a coding assistant working in the project %q (directory %s). Be concise and concrete.\n", project, workingDir)
	read := func(name string) (dirs, prose string, ok bool) {
		raw, err := os.ReadFile(filepath.Join(workingDir, name))
		if err != nil {
			return "", "", false
		}
		dirs, prose = splitGuide(string(raw))
		return dirs, prose, true
	}
	claudeDirs, claudeProse, hasClaude := read("CLAUDE.md")
	agentsDirs, agentsProse, hasAgents := read("AGENTS.md")
	if agentsDirs == claudeDirs {
		agentsDirs = ""
	}
	type section struct{ title, text string }
	required := []section{
		{"Standing chat directives from the owner (they apply to every reply):", strings.TrimSpace(brief.LoadModuleConfig().ChatDirectiveText())},
		{"Standing directives (CLAUDE.md):", claudeDirs},
		{"Standing directives (AGENTS.md):", agentsDirs},
	}
	prose := []section{}
	if hasClaude {
		prose = append(prose, section{"Project guide (CLAUDE.md):", claudeProse})
	}
	if hasAgents {
		prose = append(prose, section{"Project guide (AGENTS.md):", agentsProse})
	}
	proseWant := 0
	for _, p := range prose {
		proseWant += len(p.text)
	}
	remaining := capBytes - len(head)
	reserve := proseWant
	if limit := capBytes / 6; reserve > limit {
		reserve = limit
	}
	var b strings.Builder
	b.WriteString(head)
	requiredBudget := remaining - reserve
	for _, s := range required {
		if strings.TrimSpace(s.text) == "" {
			continue
		}
		text, used := clipSection("\n"+s.title+"\n\n", s.text, requiredBudget)
		if used == 0 {
			continue
		}
		b.WriteString(text)
		requiredBudget -= used
		remaining -= used
	}
	for _, s := range prose {
		if strings.TrimSpace(s.text) == "" {
			continue
		}
		text, used := clipSection("\n"+s.title+"\n\n", s.text, remaining)
		if used == 0 {
			continue
		}
		b.WriteString(text)
		remaining -= used
	}
	return b.String()
}

const guideTruncated = "\n... (truncated to fit the model's context window)"

// clipSection renders title+text within budget bytes, cutting text on a rune
// boundary and marking the cut. It returns the rendered bytes and their length;
// 0 when not even a useful fragment fits.
func clipSection(title, text string, budget int) (string, int) {
	text = strings.TrimSpace(text)
	if budget <= len(title)+len(guideTruncated) {
		return "", 0
	}
	if len(title)+len(text)+1 <= budget {
		out := title + text + "\n"
		return out, len(out)
	}
	room := budget - len(title) - len(guideTruncated)
	for room > 0 && !utf8.RuneStart(text[room]) {
		room--
	}
	out := title + strings.TrimSpace(text[:room]) + guideTruncated
	return out, len(out)
}

// splitGuide separates a guide's managed standing-directive block (from the
// "### Standing directives" heading to the lessons section or the end marker,
// historical lessons excluded) from the repository prose around it.
func splitGuide(doc string) (directives, prose string) {
	start := strings.Index(doc, "### Standing directives")
	if start < 0 {
		return "", doc
	}
	end := strings.Index(doc[start:], "## Lessons from your own history")
	if end >= 0 {
		end += start
	} else if end = strings.Index(doc[start:], "<!-- commandem:managed:end -->"); end >= 0 {
		end += start
	} else {
		end = len(doc)
	}
	rest := doc[end:]
	if m := strings.Index(rest, "<!-- commandem:managed:end -->"); m >= 0 {
		rest = rest[m+len("<!-- commandem:managed:end -->"):]
	} else if strings.Contains(doc[start:end], "## Lessons") {
		rest = ""
	}
	return strings.TrimSpace(doc[start:end]), strings.TrimSpace(doc[:start] + "\n" + rest)
}

// event mirrors the agents.ChatEvent fields this engine emits. Declared
// locally so localchat does not import internal/agents (the agents package
// imports localchat for history replay; a shared struct would cycle). The
// field names/tags MUST match agents.ChatEvent -- pinned by
// TestLocalTurnEventShapeMatchesChatEvent in internal/agents.
type Event struct {
	Event         string `json:"event"`
	Ts            string `json:"ts,omitempty"`
	Text          string `json:"text,omitempty"`
	Role          string `json:"role,omitempty"`
	Session       string `json:"session_id,omitempty"`
	Model         string `json:"model,omitempty"`
	Tool          string `json:"tool,omitempty"`
	ToolInput     string `json:"tool_input,omitempty"`
	ToolID        string `json:"tool_id,omitempty"`
	ToolError     bool   `json:"tool_error,omitempty"`
	UsageReported *bool  `json:"usage_reported,omitempty"`
	PromptTokens  int    `json:"prompt_tokens,omitempty"`
	OutputTokens  int    `json:"output_tokens,omitempty"`
}

// event keeps the phase-412 package tests source-compatible while Event is
// exported for the watched in-process tool transport.
type event = Event

func nowRFC() string { return time.Now().UTC().Format(time.RFC3339) }

// TurnOpts drives one RunTurn.
type TurnOpts struct {
	WorkingDir string
	Project    string
	ResumeID   string // "" = new session
	Model      string // "" = the server's first model
	Prompt     string
	BaseURL    string // "" = ResolveServer
	HandleTool ToolHandler
	// Explicit transport fields let Commandem reuse this bounded OpenAI tool
	// loop for a named API profile without copying credentials into argv or
	// mutating process-wide environment variables.
	APIKey          string
	Headers         map[string]string
	UseExplicitAuth bool
	Prior           []Msg
	NoSession       bool
	RedactErrors    bool
	DenyRedirects   bool
	// SystemPrompt overrides the project guide for bounded evaluation runs.
	// NoPersist keeps those probes out of the user's resumable chat history.
	SystemPrompt string
	NoPersist    bool
	MaxTokens    int // evaluation override; zero keeps the generous chat default
}

type oaFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type oaToolCall struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Function oaFunctionCall `json:"function"`
}

type oaMsg struct {
	Role       string       `json:"role"`
	Content    string       `json:"content,omitempty"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

// localToolSpecs is deliberately small. Every operation is structurally
// decoded and executed by Commandem after policy review; the server receives
// no shell, filesystem, or network capability of its own.
var localToolSpecs = []map[string]any{
	{"type": "function", "function": map[string]any{"name": "read_file", "description": "Read a UTF-8 project file.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]string{"type": "string"}, "offset": map[string]string{"type": "integer"}, "limit": map[string]string{"type": "integer"}}, "required": []string{"path"}}}},
	{"type": "function", "function": map[string]any{"name": "search", "description": "Search project text with a regular expression.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"query": map[string]string{"type": "string"}, "path": map[string]string{"type": "string"}, "glob": map[string]string{"type": "string"}}, "required": []string{"query"}}}},
	{"type": "function", "function": map[string]any{"name": "edit_file", "description": "Replace one exact occurrence in a project file.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]string{"type": "string"}, "old_text": map[string]string{"type": "string"}, "new_text": map[string]string{"type": "string"}}, "required": []string{"path", "old_text", "new_text"}}}},
	{"type": "function", "function": map[string]any{"name": "shell", "description": "Run a shell command in the project after Commandem permission review.", "parameters": map[string]any{"type": "object", "properties": map[string]any{"command": map[string]string{"type": "string"}, "cwd": map[string]string{"type": "string"}}, "required": []string{"command"}}}},
}

// ToolSpecifications returns the provider-neutral OpenAI function declarations
// for Commandem's bounded project tools. Protocol adapters translate these
// declarations to their native wire shape; execution remains in the agents
// layer behind the shared permission broker.
func ToolSpecifications() []map[string]any {
	out := make([]map[string]any, len(localToolSpecs))
	copy(out, localToolSpecs)
	return out
}

// RunTurn executes one chat turn and encodes its events as JSONL. Unwatched
// phase-412 callers omit HandleTool and therefore advertise no tools.
func RunTurn(ctx context.Context, w io.Writer, opts TurnOpts) error {
	enc := json.NewEncoder(w)
	return RunTurnEvents(ctx, opts, func(e Event) { _ = enc.Encode(e) })
}

// RunTurnEvents is the watched phase-413 seam. It streams typed events to the
// agents package while HandleTool performs the bidirectional permission wait.
func RunTurnEvents(ctx context.Context, opts TurnOpts, sink func(Event)) error {
	var activity sessiongraph.ActivityWindow
	continuingThought := false
	emit := func(e Event) {
		switch e.Event {
		case "thinking":
			if e.Text != "" && (continuingThought || strings.TrimSpace(e.Text) != "") {
				if continuingThought && len(activity.Details) > 0 {
					index := len(activity.Details) - 1
					text := activity.Details[index].Text + e.Text
					// Bound one streamed reasoning record without counting chunks.
					if runes := []rune(text); len(runes) > 8000 {
						text = string(runes[:8000])
						activity.Truncated = true
					}
					activity.Details[index].Text = text
				} else {
					activity.Add(sessiongraph.ActivityDetail{Kind: "thinking", Title: "Reasoning", Text: e.Text})
				}
				continuingThought = true
			}
		case "tool":
			activity.Add(sessiongraph.ActivityDetail{Kind: "tool", CorrelationID: e.ToolID, Title: e.Tool, Text: e.ToolInput})
			continuingThought = false
		case "tool_result":
			activity.ToolOutput(e.ToolID, e.Text, e.ToolError)
			continuingThought = false
		case "delta", "message":
			continuingThought = false
		}
		e.Ts = nowRFC()
		sink(e)
	}
	if opts.NoSession {
		opts.NoPersist = true
	}
	base := opts.BaseURL
	if base == "" {
		var err error
		if base, err = ResolveServer(ctx); err != nil {
			return err
		}
	}
	model := opts.Model
	if model == "" || model == "default" {
		if m := os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"); m != "" {
			model = m
		} else if models, err := llm.ListLocalModels(ctx, base); err == nil && len(models) > 0 {
			model = models[0]
		} else {
			return fmt.Errorf("no model named and the server lists none: pull one first (e.g. ollama pull)")
		}
	}

	id := opts.ResumeID
	prior := append([]Msg(nil), opts.Prior...)
	var markErr error
	if opts.NoSession {
		id = ""
	} else if id == "" {
		id = NewSessionID()
		if !opts.NoPersist {
			pruneIssued(opts.WorkingDir, time.Now())
			markErr = markIssued(opts.WorkingDir, id)
		}
	} else if opts.Prior == nil {
		h, err := ReadHistory(opts.WorkingDir, id)
		switch {
		case err == nil:
			prior = h.Messages
			// A session with a history file is not "issued, nothing saved yet".
			clearIssued(opts.WorkingDir, id)
		case errors.Is(err, fs.ErrNotExist) && generatedSessionID.MatchString(id) && wasIssued(opts.WorkingDir, id):
			// An id Commandem issued for a first turn that failed before anything
			// was persisted (a transport error, the step cap, a server refusal):
			// the chat adopted the id, but no file exists yet. The issue marker
			// tells that apart from a session that HAD turns and lost its file
			// (a renamed folder, a deleted history), which is refused, not
			// silently started over.
			prior = nil
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("cannot resume local session %s: the history file for this session is missing at %s (the project folder may have been renamed or the history deleted). It will not be silently replaced by an empty chat. Start a new chat: %w", id, sessionsDir(opts.WorkingDir), err)
		default:
			return fmt.Errorf("cannot resume local session %s: %w", id, err)
		}
	}
	if !opts.NoSession {
		emit(Event{Event: "session", Session: id, Model: model})
	}
	if markErr != nil {
		// The marker is what lets a failed first turn be retried under this id.
		// Without it the turn still runs; only that retry is lost.
		emit(Event{Event: "notice", Text: "Could not record that this chat was started (" + markErr.Error() + "). This turn continues. If it fails before anything is saved, start a new chat instead of retrying this one."})
	}
	if _, _, overrides := streamLimits(); len(overrides) > 0 {
		emit(Event{Event: "notice", Text: "Provider stream limit override in effect: " + strings.Join(overrides, ", ") + "."})
	}

	systemPrompt := opts.SystemPrompt
	if systemPrompt == "" {
		systemPrompt = BuildSystemPrompt(opts.WorkingDir, opts.Project)
	}
	msgs := []oaMsg{{Role: "system", Content: systemPrompt}}
	tail := prior
	if len(tail) > contextTurnsCap {
		tail = tail[len(tail)-contextTurnsCap:]
	}
	for _, m := range tail {
		// Persisted thinking rows are display record, not request context:
		// the OpenAI role vocabulary has no "thinking", and re-feeding old
		// reasoning burns the small local window.
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		msgs = append(msgs, oaMsg{Role: m.Role, Content: m.Text})
	}
	msgs = append(msgs, oaMsg{Role: "user", Content: opts.Prompt})

	// A tool turn may need several model rounds: assistant tool request ->
	// gated result -> assistant continuation. Bound the loop independently of
	// model output so a confused local model cannot spin forever.
	var reply, thoughts strings.Builder
	inputTokens, outputTokens, usageReported := 0, 0, false
	completed := false
	lastInvalid, invalidRepeats := "", 0
	for round := 0; round < 12; round++ {
		outputBudget := opts.MaxTokens
		if outputBudget <= 0 {
			outputBudget = maxTokens
		}
		requestBody := map[string]any{"model": model, "messages": msgs, "stream": true, "max_tokens": outputBudget}
		if opts.HandleTool != nil {
			requestBody["tools"] = localToolSpecs
			requestBody["tool_choice"] = "auto"
		}
		body, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		// A server that accepts the request and then goes silent must not hold
		// the turn forever: every received line re-arms an idle watchdog, and
		// when it fires the round is cancelled with a named timeout.
		firstByte, idle, _ := streamLimits()
		roundCtx, cancelRound := context.WithCancel(ctx)
		var stalled atomic.Bool
		gotData := false
		watchdog := time.AfterFunc(firstByte, func() { stalled.Store(true); cancelRound() })
		stopWatch := func() { watchdog.Stop(); cancelRound() }
		stalledErr := func() error {
			if !gotData {
				return fmt.Errorf("local server stalled: no response for %s before the first byte (timed out; a cold model load can take minutes, limit %s, override %s); the turn was stopped", firstByte, firstByte, envFirstByteTimeout)
			}
			return fmt.Errorf("local server stalled: no data for %s after the stream began (timed out; limit %s, override %s); the turn was stopped", idle, idle, envIdleTimeout)
		}
		req, err := http.NewRequestWithContext(roundCtx, http.MethodPost, base+"/chat/completions", strings.NewReader(string(body)))
		if err != nil {
			stopWatch()
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range opts.Headers {
			req.Header.Set(k, v)
		}
		if opts.UseExplicitAuth {
			if opts.APIKey != "" {
				req.Header.Set("Authorization", "Bearer "+opts.APIKey)
			}
		} else if k := os.Getenv("COMMANDEM_LOCAL_LLM_KEY"); k != "" {
			req.Header.Set("Authorization", "Bearer "+k)
		}
		client := http.DefaultClient
		if opts.DenyRedirects {
			client = &http.Client{Timeout: 120 * time.Second,
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		}
		resp, err := client.Do(req)
		if err != nil {
			stopWatch()
			if stalled.Load() {
				return stalledErr()
			}
			return fmt.Errorf("local server unreachable at %s: %w", base, err)
		}
		if resp.StatusCode != http.StatusOK {
			defer stopWatch()
			msg := []byte(nil)
			if !opts.RedactErrors {
				msg, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
			}
			_ = resp.Body.Close()
			if opts.RedactErrors {
				return fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
			}
			return fmt.Errorf("local server %s: %s", resp.Status, strings.TrimSpace(string(msg)))
		}

		var split thinkSplitter
		var roundText strings.Builder
		// calls is keyed by a per-message sequence number, not the wire index: a
		// server that reuses an index for a second call (new id, or a new name
		// after complete arguments) must not merge the two (spec U2).
		calls := map[int]*ToolCall{}
		order := []int{}
		wireToSeq := map[int]int{}
		unreadable := 0
		qwenText := qwenToolTextStream{disabled: opts.HandleTool == nil || !qwenToolTextModel(model)}
		visible := func(text string) {
			reply.WriteString(text)
			roundText.WriteString(text)
			emit(Event{Event: "delta", Text: text})
		}
		consume := func(segs []thinkSegment) {
			for _, seg := range segs {
				if seg.Thinking {
					thoughts.WriteString(seg.Text)
					emit(Event{Event: "thinking", Text: seg.Text})
				} else {
					if text := qwenText.feed(seg.Text); text != "" {
						visible(text)
					}
				}
			}
		}
		limited := &io.LimitedReader{R: resp.Body, N: (16 << 20) + 1}
		sc := bufio.NewScanner(limited)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			gotData = true
			watchdog.Reset(idle)
			line := strings.TrimSpace(sc.Text())
			data, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			data = strings.TrimSpace(data)
			if data == "[DONE]" {
				break
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						// content is a string for most servers and an array of parts
						// for some; arguments is a string by spec and an object for
						// some. Both are decoded as raw JSON and normalised, so a
						// shape drift is read or named, never silently dropped.
						Content   json.RawMessage `json:"content"`
						Reasoning string          `json:"reasoning"`
						// vLLM, llama.cpp and LM Studio name the same thing reasoning_content.
						ReasoningContent string `json:"reasoning_content"`
						ToolCalls        []struct {
							Index    int    `json:"index"`
							ID       string `json:"id"`
							Function struct {
								Name      string          `json:"name"`
								Arguments json.RawMessage `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"delta"`
				} `json:"choices"`
				Usage struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal([]byte(data), &chunk) != nil {
				// A chunk that does not fit the shape is reported (a few per round),
				// never dropped without a trace.
				if unreadable++; unreadable <= 3 {
					emit(Event{Event: "notice", Text: fmt.Sprintf("Skipped a provider stream chunk Commandem could not read (%d bytes). If the reply is incomplete, the server's response format differs from the OpenAI-compatible shape.", len(data))})
				}
				continue
			}
			if chunk.Usage.PromptTokens > 0 || chunk.Usage.CompletionTokens > 0 {
				inputTokens += chunk.Usage.PromptTokens
				outputTokens += chunk.Usage.CompletionTokens
				usageReported = true
			}
			for _, c := range chunk.Choices {
				for _, r := range []string{c.Delta.Reasoning, c.Delta.ReasoningContent} {
					if r != "" {
						thoughts.WriteString(r)
						emit(Event{Event: "thinking", Text: r})
					}
				}
				if text, shapeErr := contentText(c.Delta.Content); shapeErr != "" {
					emit(Event{Event: "notice", Text: shapeErr})
				} else if text != "" {
					consume(split.Feed(text))
				}
				for _, part := range c.Delta.ToolCalls {
					args := argumentText(part.Function.Arguments)
					seq, known := wireToSeq[part.Index]
					call := calls[seq]
					if known {
						switch {
						case part.ID != "" && call.ID != "" && part.ID != call.ID:
							known = false // a different call id on a reused index
						case part.ID == "" && part.Function.Name != "" && call.Name != "" && call.Arguments != "" && json.Valid([]byte(call.Arguments)):
							// (only without an id: a chunk repeating the SAME id is the same call)
							known = false // a new name after complete arguments
						}
					}
					if !known {
						seq = len(order)
						call = &ToolCall{}
						calls[seq] = call
						order = append(order, seq)
						wireToSeq[part.Index] = seq
					}
					if part.ID != "" {
						call.ID = part.ID
					}
					switch name := part.Function.Name; {
					case name == "":
					case call.Name == "":
						call.Name = name
					case name == call.Name:
						// A server that repeats the whole name in every chunk: not a second copy.
					default:
						call.Name += name // a name streamed in pieces
					}
					call.Arguments += args
				}
			}
		}
		readErr := sc.Err()
		_ = resp.Body.Close()
		wasStalled := stalled.Load()
		stopWatch()
		if wasStalled {
			return stalledErr()
		}
		if readErr != nil {
			return fmt.Errorf("stream read: %w", readErr)
		}
		if limited.N <= 0 {
			return fmt.Errorf("provider stream exceeds 16 MiB")
		}
		consume(split.Flush())
		if qwenText.candidate && len(order) == 0 {
			if call, ok := qwenToolTextCall(qwenText.pending); ok {
				calls[0] = &call
				order = append(order, 0)
				qwenText.pending = ""
			}
		}
		if qwenText.pending != "" {
			visible(qwenText.pending)
		}

		if len(order) == 0 {
			completed = true
			break
		}
		if opts.HandleTool == nil {
			return fmt.Errorf("the model requested tools on a chat-only turn")
		}
		type orderedCall struct {
			index int
			call  ToolCall
		}
		ordered := make([]orderedCall, 0, len(order))
		usedIDs := map[string]bool{}
		for _, index := range order {
			call := *calls[index]
			if call.ID == "" {
				call.ID = fmt.Sprintf("local-%d-%d", round+1, index)
			}
			// Two calls in one message must not share an id: results are matched
			// to calls by id (spec U3).
			for base, n := call.ID, 2; usedIDs[call.ID]; n++ {
				call.ID = fmt.Sprintf("%s-dup%d", base, n)
			}
			usedIDs[call.ID] = true
			ordered = append(ordered, orderedCall{index: index, call: call})
		}
		toolMsgs := make([]oaToolCall, 0, len(ordered))
		for _, item := range ordered {
			toolMsgs = append(toolMsgs, oaToolCall{ID: item.call.ID, Type: "function", Function: oaFunctionCall{Name: item.call.Name, Arguments: item.call.Arguments}})
		}
		msgs = append(msgs, oaMsg{Role: "assistant", Content: roundText.String(), ToolCalls: toolMsgs})
		executed := 0
		stopName := ""
		for _, item := range ordered {
			call := item.call
			emit(Event{Event: "tool", Tool: call.Name, ToolID: call.ID, ToolInput: call.Arguments})
			var result ToolResult
			if ctx.Err() != nil {
				// Stop between two calls of one message: read-only tools do not
				// look at the context themselves, so the loop must.
				result = ToolResult{Text: "Not run: the turn was stopped before this call.", IsError: true}
			} else if executed >= maxCallsPerMessage {
				// Every call still gets an answer (the provider API requires one per
				// call id), but past the cap it is a named refusal, not an execution.
				result = ToolResult{Text: fmt.Sprintf("Too many tool calls in one message (limit %d): this call was not run. Send at most %d calls per message.", maxCallsPerMessage, maxCallsPerMessage), IsError: true}
			} else {
				executed++
				result = opts.HandleTool(ctx, call)
			}
			if strings.TrimSpace(result.Text) == "" {
				result.Text = "Tool returned no output."
			}
			emit(Event{Event: "tool_result", ToolID: call.ID, Text: result.Text, ToolError: result.IsError})
			msgs = append(msgs, oaMsg{Role: "tool", ToolCallID: call.ID, Content: result.Text})
			// Bounded retry (owner decision 2026-11-13): the same invalid call, in a
			// row, is a model stuck in a loop. The first refusal is the correction;
			// repeating it unchanged will not help, so stop with a named reason.
			if result.IsError && strings.HasPrefix(result.Text, "Invalid ") {
				key := call.Name + "\x00" + call.Arguments
				if key == lastInvalid {
					invalidRepeats++
				} else {
					lastInvalid, invalidRepeats = key, 1
				}
				if invalidRepeats >= maxIdenticalInvalid && stopName == "" {
					stopName = call.Name
				}
			} else {
				lastInvalid, invalidRepeats = "", 0
			}
		}
		if stopName != "" {
			return fmt.Errorf("stopped: the model sent the same invalid %s call %d times in a row (repeated identical invalid tool call); nothing further was run", stopName, invalidRepeats)
		}
	}
	if !completed {
		return fmt.Errorf("local tool loop reached the 12-round safety limit")
	}
	answer := strings.TrimSpace(reply.String())
	thought := strings.TrimSpace(thoughts.String())
	if answer == "" {
		return fmt.Errorf("the model returned an empty reply (model %s)", model)
	}

	// Persist only after a successful reply, so a failed turn leaves the
	// record exactly as it was. Thinking persists as its own row (the
	// resume replay shows it; the request builder filters it back out).
	if !opts.NoPersist {
		if err := Append(opts.WorkingDir, id, "user", opts.Prompt); err != nil {
			return err
		}
		clearIssued(opts.WorkingDir, id) // the session now has a file of its own
		if thought != "" {
			if err := Append(opts.WorkingDir, id, "thinking", thought); err != nil {
				return err
			}
		}
		if err := appendMessage(opts.WorkingDir, id, Msg{Role: "assistant", Text: answer, TS: nowRFC(), Details: activity.Details, EarlierSteps: activity.EarlierSteps, ActivityTruncated: activity.Truncated,
			UsageReported: usageReported, PromptTokens: inputTokens, OutputTokens: outputTokens, Cwd: opts.WorkingDir, Model: model}); err != nil {
			return err
		}
	}
	emit(Event{Event: "message", Role: "assistant", Text: answer})
	result := Event{Event: "result", PromptTokens: inputTokens, OutputTokens: outputTokens}
	if !opts.NoSession {
		result.Session = id
	}
	if usageReported {
		reported := true
		result.UsageReported = &reported
	}
	emit(result)
	return nil
}
