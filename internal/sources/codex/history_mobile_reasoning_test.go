package codex

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestMobileHistoryRetainsOpaqueReasoning(t *testing.T) {
	h, err := readHistory(strings.NewReader(`{"type":"response_item","payload":{"type":"reasoning","summary":[],"encrypted_content":"synthetic-opaque-record"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Visible answer"}]}}
`))
	if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != "Visible answer" {
		t.Fatalf("answer changed: %#v, %v", h, err)
	}
	details := h.Messages[0].Details
	if len(details) != 1 || details[0].Kind != "thinking" || details[0].Text != "" {
		t.Fatalf("opaque reasoning must retain one empty activity without exposing opaque bytes: %#v", details)
	}
}

func TestMobileHistoryDeduplicatesSummaryPartsWithinRecord(t *testing.T) {
	h, err := readHistory(strings.NewReader(`{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"Title"},{"text":"Title"},{"text":"Body"},{"text":" Title "},{"text":"repeat\nrepeat"}]}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Visible answer"}]}}
`))
	if err != nil || len(h.Messages) != 1 || len(h.Messages[0].Details) != 1 {
		t.Fatalf("activity missing: %#v, %v", h, err)
	}
	if got := h.Messages[0].Details[0].Text; got != "Title\nBody\n Title \nrepeat\nrepeat" {
		t.Fatalf("only byte-identical summary parts in one record may collapse: %q", got)
	}
}

func TestMobileHistoryPreservesEqualDistinctReasoningRecords(t *testing.T) {
	h, err := readHistory(strings.NewReader(`{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"Same thought"}]}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"tool-1","name":"synthetic_tool","input":"{}"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"tool-1","output":"Synthetic output"}}
{"type":"response_item","payload":{"type":"reasoning","summary":[{"text":"Same thought"}]}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Visible answer"}]}}
`))
	if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != "Visible answer" {
		t.Fatalf("answer changed: %#v, %v", h, err)
	}
	details := h.Messages[0].Details
	if len(details) != 3 || details[0].Kind != "thinking" || details[1].Kind != "tool" || details[2].Kind != "thinking" {
		t.Fatalf("distinct records or tool order changed: %#v", details)
	}
	if details[0].Text != "Same thought" || details[2].Text != "Same thought" || details[1].Output != "Synthetic output" {
		t.Fatalf("distinct content or attached output changed: %#v", details)
	}
}

// Empty records are real activity but must not silently hide the newest call.
// This exercises the actual bounded reader, not a copied admission predicate.
func TestMobileHistoryEmptyReasoningAtDetailLimitKeepsLatestTool(t *testing.T) {
	const emptyReasoning = `{"type":"response_item","payload":{"type":"reasoning","summary":[]}}` + "\n"
	const tail = `{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"boundary-call","name":"synthetic_tool","input":"synthetic input"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"boundary-call","output":"Synthetic latest output"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Synthetic answer"}]}}
`
	h, err := readHistory(strings.NewReader(strings.Repeat(emptyReasoning, historyRows) + tail))
	if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != "Synthetic answer" {
		t.Fatalf("fixture/answer admission changed: messages=%d, err=%v", len(h.Messages), err)
	}
	details := h.Messages[0].Details
	if len(details) > historyRows+1 {
		t.Errorf("detail display must remain bounded: got %d, budget %d content plus one counter", len(details), historyRows)
	}
	calls, quietRows, quietSteps, contentRows := 0, 0, 0, 0
	for _, detail := range details {
		if detail.Kind == "thinking" && detail.Text == "" {
			quietRows++
			quietSteps += mobileLogicalSteps(detail)
		} else {
			contentRows++
		}
		if detail.Kind == "tool" && detail.CorrelationID == "boundary-call" {
			calls++
			if detail.Text != "synthetic input" || detail.Output != "Synthetic latest output" {
				t.Errorf("newest call lost its input/output: input=%t output=%t", detail.Text == "synthetic input", detail.Output == "Synthetic latest output")
			}
		}
	}
	if calls != 1 {
		t.Errorf("latest call and attached output must survive older empty reasoning: got %d calls", calls)
	}
	if quietRows != 1 || quietSteps != historyRows || contentRows != 1 || mobileEarlierSteps(h.Messages[0]) != 0 || h.Truncated {
		t.Errorf("counted quiet records must preserve all logical activity without false truncation: counters=%d quiet=%d content=%d earlier=%d truncated=%t", quietRows, quietSteps, contentRows, mobileEarlierSteps(h.Messages[0]), h.Truncated)
	}
	t.Logf("MOBILE_DETAIL_CAP input_empty=%d input_calls=1 input_outputs=1 displayed=%d retained_calls=%d truncated=%t", historyRows, len(details), calls, h.Truncated)
}

func TestMobileHistoryNearDetailLimitToolResultsStayWithinAnswerBoundary(t *testing.T) {
	const emptyReasoning = `{"type":"response_item","payload":{"type":"reasoning","summary":[]}}` + "\n"
	const tail = `{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"boundary-call","name":"synthetic_tool","input":"first input"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"boundary-call","output":"First synthetic output"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"First synthetic answer"}]}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"boundary-call","name":"synthetic_tool","input":"second input"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"boundary-call","output":"Second synthetic output"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Second synthetic answer"}]}}
`
	h, err := readHistory(strings.NewReader(strings.Repeat(emptyReasoning, historyRows-1) + tail))
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("two answer boundaries must be admitted: messages=%d, err=%v", len(h.Messages), err)
	}
	if h.Truncated {
		t.Error("a fitting detail budget must not falsely report truncation")
	}
	for index, want := range []struct{ answer, input, output string }{
		{"First synthetic answer", "first input", "First synthetic output"},
		{"Second synthetic answer", "second input", "Second synthetic output"},
	} {
		message := h.Messages[index]
		if message.Text != want.answer || len(message.Details) > historyRows+1 {
			t.Errorf("answer %d text/bound changed", index)
		}
		calls := 0
		for _, detail := range message.Details {
			if detail.Kind == "tool" {
				calls++
				if detail.CorrelationID != "boundary-call" || detail.Text != want.input || detail.Output != want.output {
					t.Errorf("answer %d output crossed its call boundary: identity=%t input=%t output=%t", index, detail.CorrelationID == "boundary-call", detail.Text == want.input, detail.Output == want.output)
				}
			}
		}
		if calls != 1 {
			t.Errorf("answer %d retained %d calls, want 1", index, calls)
		}
	}
	if len(h.Messages[0].Details) != 2 || len(h.Messages[1].Details) != 1 {
		t.Errorf("healthy pending reset changed: first=%d second=%d", len(h.Messages[0].Details), len(h.Messages[1].Details))
	}
	if mobileLogicalSteps(h.Messages[0].Details[0]) != historyRows-1 || mobileEarlierSteps(h.Messages[0]) != 0 || mobileEarlierSteps(h.Messages[1]) != 0 {
		t.Error("quiet aggregation count or per-answer omitted count changed")
	}
	t.Logf("MOBILE_DETAIL_CAP_HEALTHY first_empty=%d answers=2 same_call_id_reused=true truncated=%t", historyRows-1, h.Truncated)
}

// Reflection keeps this regression executable on the pre-field reader: a
// missing field is a semantic absence, not a compile-failure substitute.
func mobileEarlierSteps(message HistoryMessage) int {
	field := reflect.ValueOf(message).FieldByName("EarlierSteps")
	if !field.IsValid() || field.Kind() != reflect.Int {
		return -1
	}
	return int(field.Int())
}

func mobileLogicalSteps(detail HistoryDetail) int {
	field := reflect.ValueOf(detail).FieldByName("StepCount")
	if field.IsValid() && field.Kind() == reflect.Int && field.Int() > 0 {
		return int(field.Int())
	}
	return 1
}

func mobileHistoryRecord(b *strings.Builder, payload map[string]any) {
	raw, err := json.Marshal(map[string]any{"type": "response_item", "payload": payload})
	if err != nil {
		panic(err)
	}
	b.Write(raw)
	b.WriteByte('\n')
}

func mobileHistoryAnswer(b *strings.Builder, text string) {
	mobileHistoryRecord(b, map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": text}}})
}

func TestMobileHistoryContentWindowRetainsNewest120(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 130; i++ {
		marker := fmt.Sprintf("content-%03d", i)
		if i%2 == 0 {
			mobileHistoryRecord(&b, map[string]any{"type": "reasoning", "summary": []map[string]string{{"text": marker}}})
		} else {
			id := fmt.Sprintf("call-%03d", i)
			mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call", "call_id": id, "name": "synthetic_tool", "input": marker})
			mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call_output", "call_id": id, "output": "output-" + marker})
		}
	}
	mobileHistoryAnswer(&b, "Synthetic answer")
	h, err := readHistory(strings.NewReader(b.String()))
	if err != nil || len(h.Messages) != 1 {
		t.Fatalf("fixture/answer admission: messages=%d err=%v", len(h.Messages), err)
	}
	message := h.Messages[0]
	if len(message.Details) != historyRows {
		t.Errorf("content window=%d want %d", len(message.Details), historyRows)
	}
	if mobileEarlierSteps(message) != 10 || !h.Truncated {
		t.Errorf("content eviction disclosure earlier=%d truncated=%t", mobileEarlierSteps(message), h.Truncated)
	}
	for j, detail := range message.Details {
		i := j + 10
		marker := fmt.Sprintf("content-%03d", i)
		if detail.Text != marker {
			t.Errorf("position %d retained %q want newest marker %q", j, detail.Text, marker)
		}
		if i%2 == 1 && (detail.CorrelationID != fmt.Sprintf("call-%03d", i) || detail.Output != "output-"+marker) {
			t.Errorf("retained call %d identity/output changed", i)
		}
	}
}

func TestMobileHistoryEvictionRebindsExactToolOutput(t *testing.T) {
	var b strings.Builder
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call", "call_id": "reused", "name": "synthetic_tool", "input": "evicted call"})
	for i := 0; i < 120; i++ {
		mobileHistoryRecord(&b, map[string]any{"type": "reasoning", "summary": []map[string]string{{"text": fmt.Sprintf("reason-%03d", i)}}})
	}
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call_output", "call_id": "reused", "output": "late evicted output"})
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call", "call_id": "reused", "name": "synthetic_tool", "input": "new retained call"})
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call_output", "call_id": "reused", "output": "new retained output"})
	mobileHistoryAnswer(&b, "First answer")
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call", "call_id": "reused", "name": "synthetic_tool", "input": "second answer call"})
	mobileHistoryRecord(&b, map[string]any{"type": "custom_tool_call_output", "call_id": "reused", "output": "second answer output"})
	mobileHistoryAnswer(&b, "Second answer")
	h, err := readHistory(strings.NewReader(b.String()))
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("fixture/answer admission: messages=%d err=%v", len(h.Messages), err)
	}
	first := h.Messages[0]
	if len(first.Details) != historyRows || mobileEarlierSteps(first) != 2 || !h.Truncated {
		t.Errorf("eviction bound/disclosure details=%d earlier=%d truncated=%t", len(first.Details), mobileEarlierSteps(first), h.Truncated)
	}
	retained := 0
	for _, detail := range first.Details {
		if detail.Kind != "tool" && detail.Output != "" {
			t.Error("evicted output attached to a shifted non-call detail")
		}
		if detail.Output == "late evicted output" {
			t.Error("evicted call output survived without its exact retained call")
		}
		if detail.Kind == "tool" {
			retained++
			if detail.CorrelationID != "reused" || detail.Text != "new retained call" || detail.Output != "new retained output" {
				t.Errorf("reused identity rebound incorrectly: %#v", detail)
			}
		}
	}
	if retained != 1 {
		t.Errorf("retained calls=%d want1", retained)
	}
	second := h.Messages[1]
	if mobileEarlierSteps(second) != 0 || len(second.Details) != 1 || second.Details[0].Text != "second answer call" || second.Details[0].Output != "second answer output" {
		t.Errorf("second-answer reset crossed boundaries: %#v", second)
	}
}
