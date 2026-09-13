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
// NO TOOLS in this layer, deliberately: a raw model API has no sandbox, so
// tool execution lands only with the gated tool loop (phase 413), where
// commandem is the sole executor and every call faces the policy gate.
package localchat

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Msg is one persisted conversation turn.
type Msg struct {
	Role string `json:"role"`
	Text string `json:"text"`
	TS   string `json:"ts"`
}

// History is a bounded read of a session.
type History struct {
	Messages  []Msg
	Truncated bool
}

const (
	// historyReplayCap bounds a resume's replay, like the codex/gemini
	// adapters bound theirs.
	historyReplayCap = 200
	// contextTurnsCap bounds how many prior turns ride in the request. The
	// full record stays on disk; the request carries a tail.
	contextTurnsCap = 40
	// systemPromptCap bounds the injected CLAUDE.md. Small on purpose: local
	// windows are small (the on-device 4096-token lesson), and a read cap is
	// not a render cap -- here it IS the request budget.
	systemPromptCap = 8000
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
func NewSessionID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Append persists one turn (atomic line append via the store primitive).
func Append(workingDir, id, role, text string) error {
	line, err := json.Marshal(Msg{Role: role, Text: text,
		TS: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return store.AppendLine(sessionPath(workingDir, id), line, 0o600)
}

// ReadHistory returns a bounded tail of a session. A missing file is an
// error: a resume of an id that has no record must be REPORTED, never a
// silent fresh start (the codex adapter's contract).
func ReadHistory(workingDir, id string) (History, error) {
	f, err := os.Open(sessionPath(workingDir, id))
	if err != nil {
		return History{}, err
	}
	defer f.Close()
	var all []Msg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var m Msg
		if json.Unmarshal(sc.Bytes(), &m) == nil && m.Role != "" {
			all = append(all, m) // torn trailing lines skip, per the jsonl doctrine
		}
	}
	h := History{Messages: all}
	if len(all) > historyReplayCap {
		h.Messages = all[len(all)-historyReplayCap:]
		h.Truncated = true
	}
	return h, nil
}

// ListSessions names a working dir's sessions, newest first (the id embeds
// the timestamp, so lexical order is temporal order).
func ListSessions(workingDir string) []string {
	entries, err := os.ReadDir(sessionsDir(workingDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".jsonl"); ok {
			out = append(out, n)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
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
	var b strings.Builder
	fmt.Fprintf(&b, "You are a coding assistant working in the project %q (directory %s). Be concise and concrete.\n", project, workingDir)
	if raw, err := os.ReadFile(filepath.Join(workingDir, "CLAUDE.md")); err == nil {
		doc := string(raw)
		if len(doc) > systemPromptCap {
			doc = doc[:systemPromptCap] + "\n... (project guide truncated to fit the model's context window)"
		}
		b.WriteString("\nProject guide and standing directives:\n\n")
		b.WriteString(doc)
	}
	return b.String()
}

// event mirrors the agents.ChatEvent fields this engine emits. Declared
// locally so localchat does not import internal/agents (the agents package
// imports localchat for history replay; a shared struct would cycle). The
// field names/tags MUST match agents.ChatEvent -- pinned by
// TestLocalTurnEventShapeMatchesChatEvent in internal/agents.
type event struct {
	Event   string `json:"event"`
	Ts      string `json:"ts,omitempty"`
	Text    string `json:"text,omitempty"`
	Role    string `json:"role,omitempty"`
	Session string `json:"session_id,omitempty"`
}

func nowRFC() string { return time.Now().UTC().Format(time.RFC3339) }

// TurnOpts drives one RunTurn.
type TurnOpts struct {
	WorkingDir string
	Project    string
	ResumeID   string // "" = new session
	Model      string // "" = the server's first model
	Prompt     string
	BaseURL    string // "" = ResolveServer
}

// RunTurn executes ONE chat turn against the local server, streaming
// ChatEvent-shaped JSONL to w: session, delta*, message, result. It persists
// the user prompt and the assistant reply to the session file. This is the
// body of the hidden `local-turn` verb, which is what makes the local agent
// an ordinary TurnAgent subprocess.
func RunTurn(ctx context.Context, w io.Writer, opts TurnOpts) error {
	enc := json.NewEncoder(w)
	emit := func(e event) { e.Ts = nowRFC(); _ = enc.Encode(e) }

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
	var prior []Msg
	if id == "" {
		id = NewSessionID()
	} else {
		h, err := ReadHistory(opts.WorkingDir, id)
		if err != nil {
			return fmt.Errorf("cannot resume local session %s: %w", id, err)
		}
		prior = h.Messages
	}
	emit(event{Event: "session", Session: id})

	type oaMsg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	msgs := []oaMsg{{Role: "system", Content: BuildSystemPrompt(opts.WorkingDir, opts.Project)}}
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

	body, err := json.Marshal(map[string]any{
		"model": model, "messages": msgs, "stream": true, "max_tokens": maxTokens,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		base+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if k := os.Getenv("COMMANDEM_LOCAL_LLM_KEY"); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("local server unreachable at %s: %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("local server %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}

	// SSE stream: `data: {chunk}` lines, terminated by `data: [DONE]`. A
	// reasoning model's in-band <think> blocks stream as THINKING events and
	// never reach the reply (thinkSplitter -- reasoning is record, shown as
	// a thinking row, exactly like claude's).
	var reply, thoughts strings.Builder
	var split thinkSplitter
	consume := func(segs []thinkSegment) {
		for _, seg := range segs {
			if seg.Thinking {
				thoughts.WriteString(seg.Text)
				emit(event{Event: "thinking", Text: seg.Text})
			} else {
				reply.WriteString(seg.Text)
				emit(event{Event: "delta", Text: seg.Text})
			}
		}
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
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
					Content string `json:"content"`
					// Servers disagree on where reasoning lives: newer
					// ollama puts it in a separate `reasoning` field (live
					// qwen3 smoke, 2026-09-13: zero in-band <think>), while
					// llama.cpp/LM Studio leave it in-band for the splitter.
					// Both land as thinking events.
					Reasoning string `json:"reasoning"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue // unknown chunk shapes degrade to no-ops, per doctrine
		}
		for _, c := range chunk.Choices {
			if c.Delta.Reasoning != "" {
				thoughts.WriteString(c.Delta.Reasoning)
				emit(event{Event: "thinking", Text: c.Delta.Reasoning})
			}
			if c.Delta.Content != "" {
				consume(split.Feed(c.Delta.Content))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("stream read: %w", err)
	}
	consume(split.Flush())
	answer := strings.TrimSpace(reply.String())
	thought := strings.TrimSpace(thoughts.String())
	if answer == "" {
		return fmt.Errorf("the model returned an empty reply (model %s)", model)
	}

	// Persist only after a successful reply, so a failed turn leaves the
	// record exactly as it was. Thinking persists as its own row (the
	// resume replay shows it; the request builder filters it back out).
	if err := Append(opts.WorkingDir, id, "user", opts.Prompt); err != nil {
		return err
	}
	if thought != "" {
		if err := Append(opts.WorkingDir, id, "thinking", thought); err != nil {
			return err
		}
	}
	if err := Append(opts.WorkingDir, id, "assistant", answer); err != nil {
		return err
	}
	emit(event{Event: "message", Role: "assistant", Text: answer})
	emit(event{Event: "result", Session: id})
	return nil
}
