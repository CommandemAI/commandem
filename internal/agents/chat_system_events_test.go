package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mission m-7d8da19f task 1: system subtypes claude emits that the mapper
// used to drop. Shapes come from the claude 2.1.322 binary's emitters
// (api_retry: attempt, max_retries, retry_delay_ms, error_status, error;
// hook_started/hook_response: hook_id, hook_name, hook_event, outcome, ...).

func systemNote(t *testing.T, raw string) string {
	t.Helper()
	evs := mapClaudeEvent([]byte(raw), time.Unix(0, 0))
	if len(evs) != 1 || evs[0].Event != "message" || evs[0].Role != "system" {
		t.Fatalf("want one system message for %s, got %+v", raw, evs)
	}
	return evs[0].Text
}

func retryNote(t *testing.T, raw string) string {
	t.Helper()
	events := mapClaudeEvent([]byte(raw), time.Unix(0, 0))
	if len(events) != 1 || events[0].Event != "notice" || events[0].NoticeCategory != claudeAPIRetryNoticeCategory {
		t.Fatalf("want one transient retry notice, got %+v", events)
	}
	return events[0].Text
}

func TestSystemAPIRetryShowsAttemptAndWait(t *testing.T) {
	got := retryNote(t, `{"type":"system","subtype":"api_retry","attempt":2,"max_retries":10,"retry_delay_ms":3600,"error_status":529,"error":"overloaded"}`)
	if got != "Retrying the Claude API (attempt 2 of 10, waiting 4s, HTTP 529)" {
		t.Fatalf("api_retry note = %q", got)
	}
	got = retryNote(t, `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":500,"error_status":null,"error":"unknown"}`)
	if got != "Retrying the Claude API (attempt 1 of 10, waiting 1s)" {
		t.Fatalf("api_retry without status = %q", got)
	}
}

func TestSystemAPIRetryNeverEchoesErrorText(t *testing.T) {
	got := retryNote(t, `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":3,"retry_delay_ms":1000,"error":"Bearer sk-ant-secret"}`)
	if strings.Contains(got, "sk-ant") {
		t.Fatalf("error text leaked: %q", got)
	}
}

func TestSystemHookLinesAreCompact(t *testing.T) {
	got := systemNote(t, `{"type":"system","subtype":"hook_started","hook_id":"h1","hook_name":"SessionStart:startup","hook_event":"SessionStart"}`)
	if got != "Hook SessionStart:startup started" {
		t.Fatalf("hook_started = %q", got)
	}
	got = systemNote(t, `{"type":"system","subtype":"hook_response","hook_id":"h1","hook_name":"SessionStart:startup","hook_event":"SessionStart","output":"SECRET-OUTPUT","stdout":"SECRET-OUTPUT","stderr":"","exit_code":0,"outcome":"success"}`)
	if got != "Hook SessionStart:startup finished: success" {
		t.Fatalf("hook_response = %q", got)
	}
	got = systemNote(t, `{"type":"system","subtype":"hook_response","hook_name":"PreToolUse:Bash","exit_code":2,"outcome":"error","stderr":"SECRET"}`)
	if got != "Hook PreToolUse:Bash finished: error (exit 2)" || strings.Contains(got, "SECRET") {
		t.Fatalf("failed hook = %q", got)
	}
}

func TestUnknownSystemSubtypesStayDroppedButAreCounted(t *testing.T) {
	resetSystemSubtypeTrace()
	for i := 0; i < 3; i++ {
		if evs := mapClaudeEvent([]byte(`{"type":"system","subtype":"files_persisted","files":[]}`), time.Unix(0, 0)); len(evs) != 0 {
			t.Fatalf("unknown subtype must stay dropped, got %+v", evs)
		}
	}
	if n := DroppedSystemSubtypes()["files_persisted"]; n != 3 {
		t.Fatalf("trace count = %d, want 3 (%v)", n, DroppedSystemSubtypes())
	}
	// Handled subtypes are not counted as dropped.
	mapClaudeEvent([]byte(`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":2,"retry_delay_ms":1000}`), time.Unix(0, 0))
	if _, ok := DroppedSystemSubtypes()["api_retry"]; ok {
		t.Fatal("api_retry is mapped and must not be counted as dropped")
	}
}

func TestAPIRetryNoticeCategoryMatchesVocab(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		Retry struct {
			NoticeCategory string `json:"notice_category"`
		} `json:"chat_api_retry"`
	}
	if err := json.Unmarshal(raw, &vocab); err != nil {
		t.Fatal(err)
	}
	if vocab.Retry.NoticeCategory != claudeAPIRetryNoticeCategory {
		t.Fatalf("retry notice category in vocab = %q, Go category = %q", vocab.Retry.NoticeCategory, claudeAPIRetryNoticeCategory)
	}
}
