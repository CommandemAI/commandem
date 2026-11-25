package agents

import (
	"strings"
	"testing"
)

// parseAgentRunTranscript is a faithful slice of what
// TestProbeRateLimitEvent captured against real claude 2.1.50 in
// plan mode + --output-format stream-json --verbose. Stored as a
// const here so the unit test does not depend on the temp transcript
// path (which is unique per probe run); shape was minimized to the
// four event types parseAgentRun cares about.
const parseAgentRunTranscript = `{"type":"system","subtype":"init","cwd":"/tmp/x","session_id":"sess-abc","tools":["Read"],"model":"claude-opus-4-6","permissionMode":"plan","uuid":"u1"}
{"type":"assistant","message":{"model":"claude-opus-4-6","id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"OK"}],"usage":{"input_tokens":3,"output_tokens":1}},"session_id":"sess-abc","uuid":"u2"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1779300000,"rateLimitType":"five_hour","overageStatus":"allowed","overageResetsAt":1779294000,"isUsingOverage":false},"uuid":"u3","session_id":"sess-abc"}
{"type":"result","subtype":"success","is_error":false,"duration_ms":2563,"num_turns":1,"result":"OK","stop_reason":null,"session_id":"sess-abc","total_cost_usd":0.15,"uuid":"u4"}
`

func TestParseAgentRun_Success(t *testing.T) {
	var recorded []struct {
		project, session string
		ev               ChatEvent
	}
	rec := func(project, session string, ev ChatEvent) {
		recorded = append(recorded, struct {
			project, session string
			ev               ChatEvent
		}{project, session, ev})
	}
	resultText, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(parseAgentRunTranscript), "climber", rec)

	if resultText != "OK" {
		t.Errorf("resultText = %q, want OK", resultText)
	}
	if sessionID != "sess-abc" {
		t.Errorf("sessionID = %q, want sess-abc", sessionID)
	}
	if errMsg != "" {
		t.Errorf("errMsg = %q, want empty", errMsg)
	}

	if len(recorded) != 1 {
		t.Fatalf("rate-limit recorder called %d times, want 1", len(recorded))
	}
	got := recorded[0]
	if got.project != "climber" {
		t.Errorf("recorded project = %q, want climber", got.project)
	}
	// session id must have been captured from the prior `system`
	// init event BEFORE the rate_limit_event fires. This is the
	// load-bearing invariant: a rate_limit_event with a missing
	// session would land unkeyed in the telemetry log.
	if got.session != "sess-abc" {
		t.Errorf("recorded session = %q, want sess-abc (must come from system init)", got.session)
	}
	if got.ev.Event != "ratelimit" {
		t.Errorf("recorded event = %q, want ratelimit", got.ev.Event)
	}
	if got.ev.RateType != "five_hour" {
		t.Errorf("recorded RateType = %q, want five_hour", got.ev.RateType)
	}
	if got.ev.RateStatus != "allowed" {
		t.Errorf("recorded RateStatus = %q, want allowed", got.ev.RateStatus)
	}
}

func TestParseAgentRun_ErrorResult(t *testing.T) {
	// A `result` with is_error=true must surface via the error
	// path the existing mapClaudeEvent emits.
	transcript := `{"type":"system","subtype":"init","session_id":"sess-err"}
{"type":"result","subtype":"error","is_error":true,"result":"out of context","session_id":"sess-err"}
`
	_, sessionID, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "p", nil)
	if errMsg == "" {
		t.Errorf("errMsg empty on is_error result")
	}
	if sessionID != "sess-err" {
		t.Errorf("sessionID = %q, want sess-err", sessionID)
	}
}

func TestParseAgentRun_UnknownLinesSkipped(t *testing.T) {
	// Garbage interleaved with valid events must not crash and must
	// not affect the result-text extraction. mapClaudeEvent returns
	// nil for unparseable lines; parseAgentRun must inherit that.
	transcript := `not-json
{"type":"unknown_future_event","data":{"x":1}}
{"type":"result","is_error":false,"result":"final"}
also-not-json
`
	resultText, _, errMsg, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "p", nil)
	if resultText != "final" {
		t.Errorf("resultText = %q, want final", resultText)
	}
	if errMsg != "" {
		t.Errorf("errMsg = %q, want empty", errMsg)
	}
}

func TestParseAgentRun_MultipleRateLimitEvents(t *testing.T) {
	// A long-running claude turn could in principle emit more than
	// one rate_limit_event (token-budget refresh during a session).
	// Every one must be recorded -- the telemetry log is the source
	// of truth for the runner quota gate.
	transcript := `{"type":"system","subtype":"init","session_id":"sess-long"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1779300000,"rateLimitType":"five_hour"},"session_id":"sess-long"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1779300000,"rateLimitType":"five_hour","isUsingOverage":true},"session_id":"sess-long"}
{"type":"result","is_error":false,"result":"done","session_id":"sess-long"}
`
	var n int
	rec := func(_, _ string, _ ChatEvent) { n++ }
	resultText, _, _, _, _, _ := parseAgentRun(
		strings.NewReader(transcript), "p", rec)
	if resultText != "done" {
		t.Errorf("resultText = %q, want done", resultText)
	}
	if n != 2 {
		t.Errorf("recorder called %d times, want 2", n)
	}
}

func TestParseAgentRun_NilRecorderIsSafe(t *testing.T) {
	// runClaude could in principle pass a nil recorder for paths
	// that explicitly opt out of telemetry. nil must be a no-op,
	// not a panic.
	resultText, _, _, _, _, _ := parseAgentRun(
		strings.NewReader(parseAgentRunTranscript), "p", nil)
	if resultText != "OK" {
		t.Errorf("resultText = %q with nil recorder", resultText)
	}
}

func TestWithStreamJSON_PreservesTrailingTask(t *testing.T) {
	base := []string{"-p", "--permission-mode", "plan", "fix the bug"}
	got := withStreamJSON(base)
	if got[len(got)-1] != "fix the bug" {
		t.Errorf("trailing task lost: last arg = %q", got[len(got)-1])
	}
	var sawFormat, sawVerbose bool
	for i, a := range got {
		if a == "--output-format" && i+1 < len(got) && got[i+1] == "stream-json" {
			sawFormat = true
		}
		if a == "--verbose" {
			sawVerbose = true
		}
	}
	if !sawFormat {
		t.Error("--output-format stream-json missing")
	}
	if !sawVerbose {
		t.Error("--verbose missing (stream-json emits full events only with --verbose)")
	}
}

// The "--" end-of-options separator must sit immediately before the prompt,
// AFTER the stream-json flags -- so a prompt starting with "--" (the memory
// seed) is positional, not a flag, and the stream-json flags stay flags. This
// is the A-sweep dogfood regression: putting "--" earlier trapped the
// stream-json splice as positionals and claude ran without stream-json.
func TestWithStreamJSONSeparator(t *testing.T) {
	got := withStreamJSON([]string{"-p", "--permission-mode", "plan", "--- REFERENCE: a seed"})
	if got[len(got)-1] != "--- REFERENCE: a seed" {
		t.Fatalf("prompt must be last, got %q", got[len(got)-1])
	}
	if got[len(got)-2] != "--" {
		t.Fatalf("prompt must be immediately preceded by --, got %q", got[len(got)-2])
	}
	// Every stream-json flag must appear BEFORE the separator (still a flag).
	sepIdx := len(got) - 2
	for i, a := range got {
		if a == "--output-format" || a == "--verbose" {
			if i > sepIdx {
				t.Errorf("%q landed after the -- separator (would be positional)", a)
			}
		}
	}
}

func TestWithStreamJSON_EmptyInput(t *testing.T) {
	got := withStreamJSON(nil)
	if got != nil {
		t.Errorf("empty input should pass through unchanged, got %v", got)
	}
}
