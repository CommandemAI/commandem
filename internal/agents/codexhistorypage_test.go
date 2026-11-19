package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sources/codex"
)

func codexHistoryPageStartup(t *testing.T, paged bool) []map[string]any {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "vendor-must-not-run"))
	dir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "page-thread", "cwd": root}})
	prompt, _ := json.Marshal(map[string]any{"type": "event_msg", "timestamp": "2026-11-10T09:15:00.250Z", "payload": map[string]string{"type": "user_message", "message": reseed.Compose("- synthetic seed", "", "") + "visible prompt"}})
	data := string(meta) + "\n" + string(prompt) + "\n" + `{"type":"event_msg","payload":{"type":"agent_message","message":"visible answer"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-fixture-page-thread.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: root, ResumeID: "page-thread", PagedHistoryDisplay: paged}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	return events
}

func TestCodexPagedReplayHealthyStartup(t *testing.T) {
	events := codexHistoryPageStartup(t, true)
	if events[0]["event"] != "hello" || events[0]["resumed"] != "page-thread" || events[len(events)-1]["event"] != "ready" {
		t.Fatalf("startup order: %+v", events)
	}
	var texts []string
	for _, e := range events {
		if e["event"] == "message" {
			texts = append(texts, e["text"].(string))
		}
	}
	if strings.Join(texts, "|") != "visible prompt|visible answer" {
		t.Fatalf("display/seed projection: %q", texts)
	}
}

func TestCodexHistoryReplayKeepsRecordTimestamps(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paged bool
	}{{"paged", true}, {"legacy", false}} {
		t.Run(tc.name, func(t *testing.T) {
			var timestamps []string
			for _, event := range codexHistoryPageStartup(t, tc.paged) {
				if event["event"] == "message" {
					ts, ok := event["ts"].(string)
					if !ok {
						t.Fatal("historical message has no ts field")
					}
					timestamps = append(timestamps, ts)
				}
			}
			want := []string{"2026-11-10T09:15:00.250Z", ""}
			if !reflect.DeepEqual(timestamps, want) {
				t.Fatalf("replay timestamps = %q, want %q", timestamps, want)
			}
		})
	}
}

func TestCodexPagedReplayMetadataAndStableIdentities(t *testing.T) {
	events := codexHistoryPageStartup(t, true)
	metadata := false
	for _, e := range events {
		if e["event"] == "history_page" {
			metadata = true
			page, ok := e["history_page"].(map[string]any)
			if !ok {
				t.Fatal("typed history metadata absent")
			}
			rows, ok := page["rows"].([]any)
			if !ok || len(rows) != 0 {
				t.Fatal("metadata must emit empty array, never duplicate replay or null")
			}
		}
	}
	if !metadata {
		t.Fatal("PAGED_REPLAY_METADATA_MISSING: recent replay has no older-page continuation")
	}
	for _, e := range events {
		if e["event"] == "message" && (e["source_id"] == nil || e["record_revision"] == nil) {
			t.Fatal("PAGED_REPLAY_STABLE_ID_MISSING")
		}
	}
}

func TestCodexPagedWireBoundaryKeepsOnlyDisplayFields(t *testing.T) {
	const display = `{"event":"history_activity","ts":"synthetic-time","role":"assistant","text":"source output","tool":"native-tool","tool_id":"call","tool_input":"source input","file_path":"synthetic-relative-file","tool_error":true,"historical":true,"source_id":"source","record_revision":"revision","message_body_truncated":true,"history_partial":true,"history_activity_kind":"tool_output"}`
	var expected ChatEvent
	if err := json.Unmarshal([]byte(display), &expected); err != nil {
		t.Fatal(err)
	}
	withLiveAuthority := expected
	withLiveAuthority.ConfirmID = "MUST_NOT_CROSS_DISPLAY_BOUNDARY"
	withLiveAuthority.Floor = true
	row := historyDisplayRow(withLiveAuthority)
	got := historyReplayEvent(row)
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("display boundary changed field or carried authority: %+v", got)
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var wantMap, gotMap map[string]any
	if err = json.Unmarshal([]byte(display), &wantMap); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(encoded, &gotMap); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wantMap, gotMap) {
		t.Fatalf("shared wire fields changed: %s", encoded)
	}
}

func TestCodexPagedEmptyEndpointRowsRemainArray(t *testing.T) {
	page := CodexHistoryPageForDisplay(codex.HistoryPage{SchemaVersion: 1, SourceCurrent: true}, "default", "thread")
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	rows, ok := got["rows"].([]any)
	if !ok || len(rows) != 0 {
		t.Fatalf("empty endpoint rows must be []: %s", encoded)
	}
}

func TestCodexPagedDisplayPartialActivityNeverClaimsLegacySuccess(t *testing.T) {
	p := CodexHistoryPageForDisplay(codex.HistoryPage{SchemaVersion: 1, SourceCurrent: true, Rows: []codex.HistoryPageRow{
		{SourceID: "call", RecordRevision: "r1", Kind: "tool_call", Partial: true, Detail: &codex.HistoryDetail{CorrelationID: "native-call", Title: "shell", Text: "synthetic command"}},
		{SourceID: "output", RecordRevision: "r2", Kind: "tool_output", Partial: true, Detail: &codex.HistoryDetail{CorrelationID: "native-call", Output: "unclassified output"}},
	}}, "default", "thread")
	if len(p.Rows) != 2 {
		t.Fatalf("parts lost: %+v", p)
	}
	for _, row := range p.Rows {
		if row.Event != "history_activity" || !row.HistoryPartial || row.HistoryActivityKind == "" || row.ToolID != "native-call" {
			t.Fatalf("source part misrepresented: %+v", row)
		}
	}
	if p.Rows[0].SourceID == p.Rows[1].SourceID {
		t.Fatal("call/output source identities conflated")
	}
}

func TestCodexPagedDisplayBodyLimitIsNotEarlierHistory(t *testing.T) {
	p := CodexHistoryPageForDisplay(codex.HistoryPage{Rows: []codex.HistoryPageRow{{SourceID: "body", RecordRevision: "r", Kind: "message", Role: "assistant", Text: "preview", BodyTruncated: true}}}, "", "thread")
	if p.HasMore || p.NextCursor != "" || !p.BodyPreviewLimited || !p.Rows[0].MessageBodyTruncated || !strings.Contains(p.Rows[0].Text, "[Message truncated for display]") {
		t.Fatalf("body-only limit misrepresented: %+v", p)
	}
}

func TestCodexPagedRepresentationProvenanceAloneDoesNotAddNotice(t *testing.T) {
	p := ChatHistoryPage{Limits: []chathistorywire.HistoryLimit{{Code: "bounded_legacy_representation"}, {Code: "event_representation_excluded"}}}
	if historyPageNeedsLimitDisclosure(p) {
		t.Fatal("representation provenance became intrusive content-loss notice")
	}
	p.Limits = append(p.Limits, chathistorywire.HistoryLimit{Code: "scan_budget_exhausted"})
	if !historyPageNeedsLimitDisclosure(p) {
		t.Fatal("actual scan limit hidden")
	}
}
