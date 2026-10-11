package providertrace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

const codexTraceBytes = 8 * 1024 * 1024
const codexTraceLineBytes = 1024 * 1024
const codexTraceEvents = 2000
const codexTraceTextRunes = 8000

// ReadCodex reads bounded saved observations, never starting a provider. The
// caller selects the path inside the exact Profile; metadata is revalidated
// here against its indexed session and project before any events are returned.
func ReadCodex(identity providerparity.Identity, path, sessionID, workingDir string) (Trace, error) {
	if err := validateIdentityAndSession(identity, sessionID); err != nil {
		return Trace{}, err
	}
	if identity.Provider != "codex" {
		return Trace{}, errors.New("Codex trace requires the codex provider identity")
	}
	f, err := os.Open(path)
	if err != nil {
		return Trace{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, codexTraceBytes+1))
	if err != nil {
		return Trace{}, err
	}
	bounded := len(data) > codexTraceBytes
	if bounded {
		data = data[:codexTraceBytes]
		if n := bytes.LastIndexByte(data, '\n'); n >= 0 {
			data = data[:n+1]
		} else {
			data = nil
		}
	}
	trace := Trace{SchemaVersion: SchemaVersion, Identity: identity, SessionID: sessionID,
		Fidelity: FidelityReport{Messages: FidelityObserved, Tools: FidelityUnavailable, Results: FidelityUnavailable}, Events: []Event{}}
	gap := func(area, reason string) {
		for _, g := range trace.Gaps {
			if g.Area == area && g.Reason == reason {
				return
			}
		}
		trace.Gaps = append(trace.Gaps, Gap{Area: area, Reason: reason})
	}
	capText := func(text string) string {
		r := []rune(text)
		if len(r) > codexTraceTextRunes {
			bounded = true
			return string(r[:codexTraceTextRunes]) + "\n[trace text truncated]"
		}
		return text
	}
	var fallback []Event
	appendEvent := func(event Event) {
		if len(trace.Events) >= codexTraceEvents {
			bounded = true
			return
		}
		event.Text, event.ToolDetail = capText(event.Text), capText(event.ToolDetail)
		trace.Events = append(trace.Events, event)
	}
	var malformed, modernMessages bool
	declaredCalls, declaredOutputs := map[string]int{}, map[string]int{}
	unverifiedIDs := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 4096), codexTraceLineBytes)
	lineNumber := 0
	for sc.Scan() {
		lineNumber++
		var line struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Payload   struct {
				Type, ID, Cwd, Role, Message, Name string
				Input, Arguments                   *string
				CallID                             string `json:"call_id"`
				Content                            []struct{ Type, Text string }
				Output                             json.RawMessage
			}
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			if lineNumber == 1 {
				return Trace{}, errors.New("selected Codex transcript has invalid session metadata")
			}
			malformed = true
			continue
		}
		p := line.Payload
		if lineNumber == 1 || line.Type == "session_meta" {
			if line.Type != "session_meta" || p.ID != sessionID || !sameCodexProject(p.Cwd, workingDir) {
				return Trace{}, errors.New("selected Codex transcript no longer matches its indexed session or project identity")
			}
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)
		if line.Timestamp != "" && ts.IsZero() {
			malformed = true
		}
		event := Event{Sequence: lineNumber, Timestamp: ts}
		if line.Type == "event_msg" && (p.Type == "user_message" || p.Type == "agent_message") {
			event.Kind, event.Text = EventAssistant, capText(p.Message)
			if p.Type == "user_message" {
				event.Kind = EventPrompt
			}
			if len(fallback) < codexTraceEvents {
				fallback = append(fallback, event)
			} else {
				bounded = true
			}
			continue
		}
		if line.Type != "response_item" {
			continue
		}
		switch p.Type {
		case "message":
			if p.Role != "user" && p.Role != "assistant" {
				continue
			}
			modernMessages = true
			event.Kind = EventAssistant
			if p.Role == "user" {
				event.Kind = EventPrompt
			}
			var parts []string
			for _, part := range p.Content {
				if part.Type == "input_text" || part.Type == "output_text" {
					parts = append(parts, part.Text)
				}
			}
			event.Text = strings.Join(parts, "\n")
			appendEvent(event)
		case "function_call", "custom_tool_call":
			declaredCalls[p.CallID]++
			if strings.TrimSpace(p.Name) == "" {
				gap("tools", "a tool call has no observed name")
				continue
			}
			event.Kind, event.Tool, event.CallID = EventTool, capText(p.Name), p.CallID
			input := p.Input
			if p.Type == "function_call" {
				input = p.Arguments
			}
			if input == nil {
				gap("tools", "a tool call has no observed input")
			} else {
				event.ToolDetail = *input
			}
			appendEvent(event)
		case "function_call_output", "custom_tool_call_output":
			declaredOutputs[p.CallID]++
			text, ok := codexResultText(p.Output)
			if !ok {
				gap("results", "a tool output body is absent or uses an unsupported encoding")
				continue
			}
			event.Kind, event.CallID, event.Text = EventToolResult, p.CallID, text
			appendEvent(event)
		default:
			if strings.Contains(p.Type, "call") {
				if p.CallID != "" {
					unverifiedIDs[p.CallID] = true
				}
				if p.ID != "" {
					unverifiedIDs[p.ID] = true
				}
				gap("tools", "the archive contains an unsupported tool record type")
			}
		}
	}
	if lineNumber == 0 {
		return Trace{}, errors.New("selected Codex transcript has no session metadata")
	}
	if sc.Err() != nil {
		bounded = true
	}
	if !modernMessages {
		// Event-only transcripts interleave by archive position, not timestamp.
		// Position is carried separately below when choosing representations.
		trace.Events = append(trace.Events, fallback...)
		sort.SliceStable(trace.Events, func(i, j int) bool { return trace.Events[i].Sequence < trace.Events[j].Sequence })
	}
	if len(trace.Events) > codexTraceEvents {
		trace.Events = trace.Events[:codexTraceEvents]
		bounded = true
	}
	calls, outputs := map[string][]int{}, map[string][]int{}
	for i := range trace.Events {
		e := &trace.Events[i]
		e.Sequence = i + 1
		includeTime(&trace, e.Timestamp)
		if trace.Title == "" && e.Kind == EventPrompt {
			trace.Title = e.Text
		}
		if e.Kind == EventTool {
			calls[e.CallID] = append(calls[e.CallID], i)
			trace.Fidelity.Tools = FidelityObserved
		}
		if e.Kind == EventToolResult {
			outputs[e.CallID] = append(outputs[e.CallID], i)
			trace.Fidelity.Results = FidelityDegraded
		}
	}
	for id, indexes := range outputs {
		c := calls[id]
		if malformed || unverifiedIDs[id] || strings.TrimSpace(id) == "" || declaredCalls[id] != 1 || declaredOutputs[id] != 1 || len(c) != 1 || len(indexes) != 1 || c[0] >= indexes[0] {
			gap("results", "a tool output has no unique preceding call with the exact nonempty call ID")
			continue
		}
		e := &trace.Events[indexes[0]]
		e.ResultOf = c[0] + 1
		e.Tool = trace.Events[c[0]].Tool
	}
	for id, indexes := range calls {
		if strings.TrimSpace(id) == "" || len(indexes) != 1 || len(outputs[id]) != 1 || trace.Events[outputs[id][0]].ResultOf == 0 {
			gap("results", "a tool call has no uniquely paired observed output")
		}
	}
	if trace.Fidelity.Tools == FidelityUnavailable {
		gap("tools", "no supported tool-call observation exists in the retained archive")
	}
	if trace.Fidelity.Results == FidelityUnavailable {
		gap("results", "no supported tool-output observation exists in the retained archive")
	} else {
		gap("results", "output bodies are observed; execution success, failure and duration remain unknown")
	}
	if malformed {
		bounded = true
		gap("messages", "malformed archive records or timestamps were omitted or unavailable")
	}
	if bounded {
		trace.Fidelity.Messages = FidelityDegraded
		if trace.Fidelity.Tools == FidelityObserved {
			trace.Fidelity.Tools = FidelityDegraded
		}
		gap("messages", "the archive read exceeded a byte, line, event or text bound, or contained malformed evidence")
		gap("tools", "tool evidence may be missing from the bounded or malformed archive read")
		gap("results", "result evidence may be missing from the bounded or malformed archive read")
	}
	for _, g := range trace.Gaps {
		if g.Area == "tools" && trace.Fidelity.Tools == FidelityObserved {
			trace.Fidelity.Tools = FidelityDegraded
		}
	}
	return trace, nil
}

func sameCodexProject(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}

func codexResultText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, true
	}
	var parts []struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil || parts == nil {
		return "", false
	}
	var texts []string
	for _, p := range parts {
		if p.Type != "text" || p.Text == nil {
			return "", false
		}
		texts = append(texts, *p.Text)
	}
	return strings.Join(texts, "\n"), true
}
