package agents

import (
	"strings"
	"testing"
)

// The structured model Claude's stream-json names must reach the run's tally,
// so `doctor --live` compares the model that ACTUALLY ran, not the model's
// self-report (2026-11-22: both accounts asked haiku and "self-reported Sonnet
// 5.5"; nothing but agentautopilot ever called SetActualModel).
func TestClaudeStreamInitModelFeedsTally(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"s1","model":"claude-haiku-4-5-20251001"}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"READY"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"session_id":"s1","result":"READY"}`,
	}, "\n") + "\n"
	tally := &TokenTally{}
	d := parseAgentRunDetailObserved(strings.NewReader(stream), "p", "", nil, nil, tally)
	if d.resultText != "READY" {
		t.Fatalf("result text: %q", d.resultText)
	}
	if got := tally.ActualModel(); got != "claude-haiku-4-5-20251001" {
		t.Fatalf("init event model must reach the tally, got %q", got)
	}
}

func TestClaudeStreamResultModelUsageFeedsTallyWhenNoInit(t *testing.T) {
	stream := `{"type":"result","subtype":"success","is_error":false,"session_id":"s1","result":"ok","modelUsage":{"claude-haiku-4-5-20251001":{"inputTokens":3,"outputTokens":4}}}` + "\n"
	tally := &TokenTally{}
	parseAgentRunDetailObserved(strings.NewReader(stream), "p", "", nil, nil, tally)
	if got := tally.ActualModel(); got != "claude-haiku-4-5-20251001" {
		t.Fatalf("modelUsage key must reach the tally, got %q", got)
	}
}

// Negative control: a stream that names no model leaves the tally empty (the
// doctor then falls back to the soft self-report, never a made-up value).
func TestClaudeStreamWithoutModelLeavesTallyEmpty(t *testing.T) {
	stream := `{"type":"system","subtype":"init","session_id":"s1"}` + "\n" +
		`{"type":"result","subtype":"success","is_error":false,"session_id":"s1","result":"ok"}` + "\n"
	tally := &TokenTally{}
	parseAgentRunDetailObserved(strings.NewReader(stream), "p", "", nil, nil, tally)
	if got := tally.ActualModel(); got != "" {
		t.Fatalf("no structured model: want empty, got %q", got)
	}
}
