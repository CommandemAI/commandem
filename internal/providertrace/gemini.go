package providertrace

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

const geminiTraceEvents = 2000
const geminiTraceTextRunes = 8000

// ReadGemini projects the folded saved message/tool schema. The caller's
// selected Profile/project is revalidated by the archive reader. A saved
// response body is an observation, never a certificate of execution status.
func ReadGemini(identity providerparity.Identity, path, sessionID, workingDir, profileHome string) (Trace, error) {
	if err := validateIdentityAndSession(identity, sessionID); err != nil {
		return Trace{}, err
	}
	if identity.Provider != "gemini" {
		return Trace{}, errors.New("Gemini trace requires the gemini provider identity")
	}
	archive, err := gemini.ReadArchiveAt(profileHome, workingDir, path, sessionID)
	if err != nil {
		return Trace{}, err
	}
	trace := Trace{SchemaVersion: SchemaVersion, Identity: identity, SessionID: sessionID,
		Fidelity: FidelityReport{Messages: FidelityObserved, Tools: FidelityUnavailable, Results: FidelityUnavailable}, Events: []Event{}}
	degraded := archive.Degraded
	gap := func(area, reason string) {
		for _, g := range trace.Gaps {
			if g.Area == area && g.Reason == reason {
				return
			}
		}
		trace.Gaps = append(trace.Gaps, Gap{Area: area, Reason: reason})
	}
	for _, reason := range archive.Gaps {
		gap("messages", reason)
	}
	capText := func(text string) string {
		runes := []rune(text)
		if len(runes) > geminiTraceTextRunes {
			degraded = true
			return string(runes[:geminiTraceTextRunes]) + "\n[trace text truncated]"
		}
		return text
	}
	appendEvent := func(event Event) {
		if len(trace.Events) >= geminiTraceEvents {
			degraded = true
			return
		}
		event.Sequence = len(trace.Events) + 1
		event.Text, event.Tool, event.ToolDetail = capText(event.Text), capText(event.Tool), capText(event.ToolDetail)
		trace.Events = append(trace.Events, event)
		includeTime(&trace, event.Timestamp)
	}
	parseTime := func(raw string) time.Time {
		if raw == "" {
			return time.Time{}
		}
		ts, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			degraded = true
			gap("messages", "a saved timestamp is malformed; execution chronology is unavailable")
		}
		return ts
	}
	type savedCall struct {
		ID, Name, Timestamp string
		Args, Result        json.RawMessage
	}
	declaredCalls, declaredOutputs := map[string]int{}, map[string]int{}
	for _, raw := range archive.Messages {
		var message struct {
			ID, Type, Timestamp string
			Content, ToolCalls  json.RawMessage
		}
		if geminiDecodeSavedFields(raw, &message, "id", "type", "timestamp", "content", "toolCalls") != nil {
			degraded = true
			continue
		}
		ts := parseTime(message.Timestamp)
		kind := EventKind("")
		switch message.Type {
		case "user":
			kind = EventPrompt
		case "gemini", "model":
			kind = EventAssistant
		default:
			if len(message.ToolCalls) > 0 {
				degraded = true
				gap("tools", "a tool array occurs in an unsupported saved message type")
			}
			continue
		}
		text, ok := geminiMessageText(message.Content)
		if !ok {
			degraded = true
			gap("messages", "saved message content has an unsupported encoding")
		}
		if strings.TrimSpace(text) != "" {
			appendEvent(Event{Kind: kind, Timestamp: ts, Text: text})
			if trace.Title == "" && kind == EventPrompt {
				trace.Title = capText(text)
			}
		}
		if len(message.ToolCalls) == 0 || bytes.Equal(bytes.TrimSpace(message.ToolCalls), []byte("null")) {
			continue
		}
		if message.Type != "gemini" {
			degraded = true
			gap("tools", "tool calls are not attached to a saved Gemini message")
			continue
		}
		var records []json.RawMessage
		if json.Unmarshal(message.ToolCalls, &records) != nil || records == nil {
			degraded = true
			gap("tools", "a saved tool-call array is malformed")
			continue
		}
		if len(records) > geminiTraceEvents {
			records = records[:geminiTraceEvents]
			degraded = true
		}
		calls := make([]savedCall, 0, len(records))
		for _, record := range records {
			var call savedCall
			if geminiDecodeSavedFields(record, &call, "id", "name", "timestamp", "args", "result") != nil {
				degraded = true
				gap("tools", "a saved tool call is malformed")
				continue
			}
			declaredCalls[call.ID]++
			if strings.TrimSpace(call.Name) == "" {
				degraded = true
				gap("tools", "a saved tool call has no observed name")
				continue
			}
			input := ""
			if !geminiJSONObject(call.Args) {
				gap("tools", "a saved tool call has no supported argument object")
			} else {
				input = string(call.Args)
			}
			appendEvent(Event{Kind: EventTool, Timestamp: parseTime(call.Timestamp), Tool: call.Name, CallID: call.ID, ToolDetail: input})
			calls = append(calls, call)
		}
		// A history update may copy a parallel response array to every call.
		// Project only the exact matching response, never every array member.
		for _, call := range calls {
			var parts []json.RawMessage
			if json.Unmarshal(call.Result, &parts) != nil || parts == nil || len(parts) == 0 {
				gap("results", "a saved tool call has no supported observed response parts")
				continue
			}
			matched := false
			for _, part := range parts {
				var envelope struct {
					FunctionResponse json.RawMessage
				}
				var response struct {
					ID, Name string
					Response json.RawMessage
				}
				if geminiDecodeSavedFields(part, &envelope, "functionResponse") != nil ||
					geminiDecodeSavedFields(envelope.FunctionResponse, &response, "id", "name", "response") != nil {
					degraded = true
					gap("results", "a saved response part uses an unsupported encoding")
					continue
				}
				if response.ID != call.ID || strings.TrimSpace(response.ID) == "" {
					continue
				}
				// Identity competition is ambiguous even if one response has a
				// missing or different name. Count it before exact-name admission.
				declaredOutputs[call.ID]++
				if response.Name != call.Name {
					continue
				}
				matched = true
				if !geminiJSONObject(response.Response) {
					gap("results", "a matching saved response has no supported observed body")
					continue
				}
				appendEvent(Event{Kind: EventToolResult, Timestamp: parseTime(call.Timestamp), CallID: call.ID, Text: string(response.Response)})
			}
			if !matched {
				gap("results", "a saved result has no exact call-ID and tool-name match")
			}
		}
	}
	calls, outputs := map[string][]int{}, map[string][]int{}
	for i, event := range trace.Events {
		if event.Kind == EventTool {
			calls[event.CallID] = append(calls[event.CallID], i)
			trace.Fidelity.Tools = FidelityObserved
		}
		if event.Kind == EventToolResult {
			outputs[event.CallID] = append(outputs[event.CallID], i)
			trace.Fidelity.Results = FidelityDegraded
		}
	}
	for id, indexes := range outputs {
		call := calls[id]
		if degraded || strings.TrimSpace(id) == "" || declaredCalls[id] != 1 || declaredOutputs[id] != 1 || len(call) != 1 || len(indexes) != 1 || call[0] >= indexes[0] {
			gap("results", "a saved response has no unique preceding call in complete admitted evidence")
			continue
		}
		trace.Events[indexes[0]].ResultOf = call[0] + 1
		trace.Events[indexes[0]].Tool = trace.Events[call[0]].Tool
	}
	for id, indexes := range calls {
		if len(indexes) != 1 || len(outputs[id]) != 1 || trace.Events[outputs[id][0]].ResultOf == 0 {
			gap("results", "a saved call has no uniquely paired observed response")
		}
	}
	if trace.Fidelity.Tools == FidelityUnavailable {
		gap("tools", "no supported tool-call observation exists in the retained saved messages")
	}
	if trace.Fidelity.Results == FidelityUnavailable {
		gap("results", "no supported tool-response observation exists in the retained saved messages")
	} else {
		gap("results", "saved response bodies are observed; execution success, failure and duration remain unknown")
	}
	if degraded {
		trace.Fidelity.Messages = FidelityDegraded
		if trace.Fidelity.Tools == FidelityObserved {
			trace.Fidelity.Tools = FidelityDegraded
		}
		gap("messages", "the selected archive or projection is bounded, malformed or unsupported")
		gap("tools", "missing or ambiguous saved evidence prevents complete tool coverage")
		gap("results", "missing or ambiguous saved evidence prevents unique result attribution")
	}
	for _, g := range trace.Gaps {
		if g.Area == "tools" && trace.Fidelity.Tools == FidelityObserved {
			trace.Fidelity.Tools = FidelityDegraded
		}
	}
	return trace, nil
}

func geminiJSONObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{' && json.Valid(raw)
}

// Official saved schema fields are case-sensitive. encoding/json's default
// struct matching would let ID/Name shadow id/name. Reject such aliases only
// at interpreted schema levels; arbitrary response bodies remain opaque.
func geminiDecodeSavedFields(raw json.RawMessage, target any, fields ...string) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil || members == nil {
		return errors.New("unsupported saved Gemini object")
	}
	for key := range members {
		for _, field := range fields {
			if key != field && strings.EqualFold(key, field) {
				return errors.New("ambiguous saved Gemini field")
			}
		}
	}
	return json.Unmarshal(raw, target)
}

// Mirrored user functionResponse parts are not display turns or a second
// result source. Only their enclosing Gemini tool record owns result pairing.
func geminiMessageText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", true
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, true
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || parts == nil {
		return "", false
	}
	var texts []string
	for _, rawPart := range parts {
		var part struct {
			Text             *string
			FunctionResponse json.RawMessage
		}
		if geminiDecodeSavedFields(rawPart, &part, "text", "functionResponse") != nil {
			return strings.Join(texts, ""), false
		}
		if part.Text != nil {
			texts = append(texts, *part.Text)
		} else if len(part.FunctionResponse) == 0 {
			return strings.Join(texts, ""), false
		}
	}
	return strings.Join(texts, ""), true
}
