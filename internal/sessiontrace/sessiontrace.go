// Package sessiontrace reconstructs a structured, replayable timeline from a
// claude session transcript: messages and every tool the agent ran
// (with its key argument, whether it errored, and how long it took). It is the
// "what did the agent actually do" inspector -- the data the power-user agent
// community gets from a hosted tracing UI, recovered natively from the on-disk
// jsonl commandem already reads.
//
// The transcript is claude's own format, an EXTERNAL contract: an assistant
// message carries tool_use content blocks (id/name/input); the matching
// tool_result comes back on a later user-role message keyed by tool_use_id.
// Parse walks both and stitches them, so a result's error status and latency
// attach to the call that produced them. Re-verify the block shapes on a claude
// upgrade (the same caution as sessiongraph / the chat proxy).
package sessiontrace

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// maxEvents bounds memory on a multi-thousand-turn transcript. Counts in the
// Trace summary stay exact (accumulated as we stream); only the per-event slice
// is capped, and the verb tails it anyway.
const maxEvents = 50000

// Event is one entry in the timeline: a prompt you sent or a tool the agent ran.
type Event struct {
	Seq            int       `json:"seq"`
	TS             time.Time `json:"ts,omitempty"`
	Role           string    `json:"role"`             // "user" | "assistant"
	Kind           string    `json:"kind"`             // "prompt" | "assistant" | "tool"
	Tool           string    `json:"tool,omitempty"`   // tool name when Kind=="tool"
	Detail         string    `json:"detail,omitempty"` // prompt head, or the tool's key arg
	ResultObserved bool      `json:"result_observed,omitempty"`
	IsError        bool      `json:"is_error,omitempty"`
	// FailureKind classifies an errored tool result (IsError true) into the
	// same closed vocabulary the live chat transcript carries
	// (agents.FailureKind / ClassifyToolFailure in toolfailure.go): exit/
	// blocked/denied/sandbox/timeout/not_found/error. Set only when
	// IsError is true -- owner's-eye audit evidence (CLAUDE.md, 2026-10-13:
	// ~109/120 sampled failures were ordinary command exits) found `trace`
	// painting every one of those identically to a real denial/sandbox
	// block, because this field didn't exist. Never invents a new signal:
	// it's the exact same classifier over the exact same tool_result text
	// the chat proxy already parses.
	FailureKind string        `json:"failure_kind,omitempty"`
	Dur         time.Duration `json:"-"`                // call -> result latency (tool events)
	DurMS       int64         `json:"dur_ms,omitempty"` // same, JSON-friendly
}

// MarshalJSON omits TS when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (e Event) MarshalJSON() ([]byte, error) {
	type wire Event
	return json.Marshal(struct {
		wire
		TS *time.Time `json:"ts,omitempty"`
	}{
		wire: wire(e),
		TS:   wiretime.Ptr(e.TS),
	})
}

// Trace is a parsed session: its events plus exact aggregate counts.
type Trace struct {
	SessionID  string         `json:"session_id"`
	Title      string         `json:"title,omitempty"`
	Start      time.Time      `json:"start,omitempty"`
	End        time.Time      `json:"end,omitempty"`
	Prompts    int            `json:"prompts"`
	ToolCalls  int            `json:"tool_calls"`
	Errors     int            `json:"errors"`
	ToolCounts map[string]int `json:"tool_counts,omitempty"`
	Events     []Event        `json:"events"`
}

// MarshalJSON omits Start/End when zero -- both struct tags already said
// `,omitempty`, which never fires for a plain time.Time field.
func (t Trace) MarshalJSON() ([]byte, error) {
	type wire Trace
	return json.Marshal(struct {
		wire
		Start *time.Time `json:"start,omitempty"`
		End   *time.Time `json:"end,omitempty"`
	}{
		wire:  wire(t),
		Start: wiretime.Ptr(t.Start),
		End:   wiretime.Ptr(t.End),
	})
}

// Duration is the wall-clock span of the session (first to last timestamped event).
func (t Trace) Duration() time.Duration {
	if t.Start.IsZero() || t.End.IsZero() || t.End.Before(t.Start) {
		return 0
	}
	return t.End.Sub(t.Start)
}

// Parse reconstructs the timeline from a session jsonl at path. id is the
// session id (the filename stem).
func Parse(path, id string) (Trace, error) {
	f, err := os.Open(path)
	if err != nil {
		return Trace{}, err
	}
	defer f.Close()
	return parseReader(f, id)
}

// parseReader is the pure core of Parse: it folds a claude session JSONL stream
// into a Trace (prompts, tool calls + their results paired by tool_use_id, error
// counts, durations). Total -- malformed lines are skipped and an orphan
// tool_result is bounds-checked against the events slice -- so a corrupt or
// truncated transcript yields a partial Trace rather than a panic. Split out so
// the fold is fuzzable without a temp file.
func parseReader(r io.Reader, id string) (Trace, error) {
	tr := Trace{SessionID: id, ToolCounts: map[string]int{}}
	pending := map[string]int{} // tool_use_id -> index into tr.Events (awaiting result)
	seq := 0

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var tl struct {
			Type      string          `json:"type"`
			Title     string          `json:"title"`
			Timestamp string          `json:"timestamp"`
			Message   json.RawMessage `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)

		switch tl.Type {
		case "ai-title":
			if tl.Title != "" {
				tr.Title = tl.Title
			}
			continue
		case "user", "assistant":
			// fallthrough to block handling below
		default:
			continue
		}

		if !ts.IsZero() {
			if tr.Start.IsZero() {
				tr.Start = ts
			}
			tr.End = ts
		}

		blocks, plain := decodeContent(tl.Message)

		// Plain user and assistant turns are causal messages. Tool-bearing
		// assistant records continue into block handling below so calls and
		// results retain their stable identities.
		if plain != "" && len(blocks) == 0 {
			seq++
			kind, role := "assistant", "assistant"
			if tl.Type == "user" {
				kind, role = "prompt", "user"
				tr.Prompts++
			}
			if len(tr.Events) < maxEvents {
				tr.Events = append(tr.Events, Event{
					Seq: seq, TS: ts, Role: role, Kind: kind, Detail: trunc(plain, 120),
				})
			}
			continue
		}

		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				seq++
				tr.ToolCalls++
				tr.ToolCounts[b.Name]++
				ev := Event{
					Seq: seq, TS: ts, Role: "assistant", Kind: "tool",
					Tool: b.Name, Detail: summarizeInput(b.Name, b.Input),
				}
				if len(tr.Events) < maxEvents {
					tr.Events = append(tr.Events, ev)
					if b.ID != "" {
						pending[b.ID] = len(tr.Events) - 1
					}
				}
			case "tool_result":
				idx, ok := pending[b.ToolUseID]
				if !ok || idx >= len(tr.Events) {
					continue
				}
				tr.Events[idx].ResultObserved = true
				if b.IsError {
					tr.Events[idx].IsError = true
					tr.Events[idx].FailureKind = agents.ClassifyToolFailure(toolResultText(b.Content), nil)
					tr.Errors++
				}
				if !ts.IsZero() && !tr.Events[idx].TS.IsZero() && ts.After(tr.Events[idx].TS) {
					d := ts.Sub(tr.Events[idx].TS)
					tr.Events[idx].Dur = d
					tr.Events[idx].DurMS = d.Milliseconds()
				}
				delete(pending, b.ToolUseID)
			}
		}
	}
	return tr, sc.Err()
}

// block is a decoded content block (tool_use or tool_result).
type block struct {
	Type      string          `json:"type"`
	Name      string          `json:"name"`        // tool_use
	ID        string          `json:"id"`          // tool_use
	Input     json.RawMessage `json:"input"`       // tool_use
	ToolUseID string          `json:"tool_use_id"` // tool_result
	IsError   bool            `json:"is_error"`    // tool_result
	Content   json.RawMessage `json:"content"`     // tool_result: string or []{type,text}
}

// decodeContent returns the tool_use/tool_result blocks of a message and, for a
// plain-text message, its text. A message is either a string content or a list
// of typed blocks (claude's two content encodings).
func decodeContent(raw json.RawMessage) (blocks []block, text string) {
	var env struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &env) != nil || len(env.Content) == 0 {
		return nil, ""
	}
	var s string
	if json.Unmarshal(env.Content, &s) == nil {
		return nil, s
	}
	var bs []block
	if json.Unmarshal(env.Content, &bs) != nil {
		return nil, ""
	}
	for _, b := range bs {
		if b.Type == "tool_use" || b.Type == "tool_result" {
			blocks = append(blocks, b)
		}
	}
	// With no tool blocks, this is a plain message: pull its text (the prompt head).
	if len(blocks) == 0 {
		var tb []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		var texts []string
		if json.Unmarshal(env.Content, &tb) == nil {
			for _, b := range tb {
				if b.Type == "text" && b.Text != "" {
					texts = append(texts, b.Text)
				}
			}
		}
		return nil, strings.TrimSpace(strings.Join(texts, " "))
	}
	return blocks, ""
}

// toolResultText renders a tool_result's `content` to plain text only, for
// classification purposes. Mirrors agents.flattenToolResult's text branch
// (string content, or an array of typed blocks) WITHOUT its image
// materialization -- a trace scan walks many historical transcripts and must
// stay read-only, never writing cached image files to disk for a result
// nobody asked to view inline. Images collapse to nothing here (classification
// never depends on them); the live chat proxy remains the one surface that
// renders them.
func toolResultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// summarizeInput renders the one representative argument of a tool call -- the
// command for Bash, the path for a file tool, the pattern for a search -- so the
// timeline reads like a log of intent, not opaque tool names.
func summarizeInput(tool string, input json.RawMessage) string {
	if len(input) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if s, ok := v.(string); ok && s != "" {
					return s
				}
			}
		}
		return ""
	}
	var s string
	switch tool {
	case "Bash":
		s = pick("command")
	case "Read", "Write", "Edit", "NotebookEdit":
		s = pick("file_path", "notebook_path")
	case "Grep", "Glob":
		s = pick("pattern")
	case "Agent", "Task", "Workflow":
		s = pick("description", "prompt")
	case "WebFetch":
		s = pick("url")
	case "WebSearch", "ToolSearch":
		s = pick("query")
	case "Skill":
		s = pick("skill")
	default:
		// fall back to the first short string field, alphabetical for determinism.
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if v, ok := m[k].(string); ok && v != "" {
				s = v
				break
			}
		}
	}
	return trunc(s, 100)
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); n >= 0 && len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}
