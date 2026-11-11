//go:build darwin || linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

type claudeEndpointFixture struct {
	sessionsPageIntegrationFixture
	selectedHome, foreignHome, selectedPath string
	expected                                []string
}

func writeClaudeEndpoint(t *testing.T, home, work, id string, records []string) string {
	t.Helper()
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(records, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func claudeEndpointMessage(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b)
}
func newClaudeEndpointFixture(t *testing.T) claudeEndpointFixture {
	t.Helper()
	base := newSessionsPageIntegrationFixture(t, 1) // existing private roots+vendor tripwire
	chosen, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("claude", "other")
	if err != nil {
		t.Fatal(err)
	}
	f := claudeEndpointFixture{sessionsPageIntegrationFixture: base, selectedHome: chosen.Home, foreignHome: other.Home}
	var records []string
	for i := 0; i < 237; i++ {
		if i == 100 {
			blocks := []map[string]any{}
			for j := 0; j < 123; j++ {
				if j == 42 {
					blocks = append(blocks, map[string]any{"type": "tool_use", "name": "FixtureTool", "id": "call-42", "input": map[string]string{"command": "fixture"}})
					f.expected = append(f.expected, "tool_call:FixtureTool:call-42")
				} else {
					v := fmt.Sprintf("block-%03d", j)
					blocks = append(blocks, map[string]any{"type": "thinking", "thinking": v})
					f.expected = append(f.expected, "thinking:"+v)
				}
			}
			b, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}})
			records = append(records, string(b))
			records = append(records, `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-42","content":"fixture-error-output","is_error":true}]}}`)
			f.expected = append(f.expected, "tool_output:fixture-error-output:call-42:true")
		}
		text := fmt.Sprintf("turn-%04d", i)
		records = append(records, claudeEndpointMessage(text))
		f.expected = append(f.expected, "message:"+text)
	}
	f.selectedPath = writeClaudeEndpoint(t, chosen.Home, f.project, "claude-pages", records)
	for _, location := range []struct{ home, work, id, body string }{{chosen.Home, f.project, "distractor", "different-session"}, {other.Home, f.project, "claude-pages", "different-profile"}, {chosen.Home, f.otherProject, "claude-pages", "different-project"}, {filepath.Join(base.home, "claude"), f.project, "claude-pages", "default-profile"}} {
		writeClaudeEndpoint(t, location.home, location.work, location.id, []string{claudeEndpointMessage(location.body)})
	}
	return f
}
func readClaudeEndpoint(t *testing.T, project, account, session, before string) (int, sessionsPageIntegrationEnvelope) {
	t.Helper()
	args := []string{"sessions", project, "--view", "--page", "--json", "--agent", "claude", "--account", account, "--session", session, "--limit", "40"}
	if before != "" {
		args = append(args, "--before", before)
	}
	code, out := execVerbStdout(t, args...)
	var v sessionsPageIntegrationEnvelope
	if json.Unmarshal([]byte(out), &v) != nil || v.SchemaVersion != 1 {
		t.Fatalf("invalid actual Cobra envelope: %s", out)
	}
	return code, v
}
func requireClaudeEndpoint(t *testing.T, project, account, session, before string) chathistorywire.HistoryPage {
	t.Helper()
	code, v := readClaudeEndpoint(t, project, account, session, before)
	if code != 0 || v.Error != nil || v.Page == nil {
		t.Fatalf("actual Claude endpoint refused: code%d error%+v", code, v.Error)
	}
	page := *v.Page
	if page.Provider != "claude" || page.Account != account || page.Session != session || page.Representation != "claude_jsonl" || !page.SourceCurrent {
		t.Fatal("wire scope/representation changed")
	}
	return page
}
func TestClaudeHistoryEndpointReachesBeginningWithEveryBlock(t *testing.T) {
	f := newClaudeEndpointFixture(t)
	original, err := os.ReadFile(f.selectedPath)
	if err != nil {
		t.Fatal(err)
	}
	cursor := ""
	seenCursors := map[string]bool{}
	var rows []chathistorywire.HistoryRow
	activityHeavyPageSeen := false
	for count := 0; ; count++ {
		if count > 32 {
			t.Fatal("page chain failed to finish")
		}
		page := requireClaudeEndpoint(t, "PageA", "work", "claude-pages", cursor)
		conversations := 0
		for _, row := range page.Rows {
			if row.Event == "message" && (row.Role == "user" || row.Role == "assistant") {
				conversations++
			}
		}
		if conversations > 40 || len(page.Rows) > 400 || page.Accounting.SourceBytes > 1<<20 || page.Accounting.DecodedRecords > 4096 {
			t.Fatal("conversational or raw per-page bound escaped")
		}
		activityHeavyPageSeen = activityHeavyPageSeen || len(page.Rows) > 40
		rows = append(page.Rows, rows...)
		if !page.HasMore {
			if page.NextCursor != "" {
				t.Fatal("EOF cursor")
			}
			break
		}
		if page.NextCursor == "" || seenCursors[page.NextCursor] {
			t.Fatal("older source blocked/repeated")
		}
		seenCursors[page.NextCursor] = true
		cursor = page.NextCursor
	}
	if !activityHeavyPageSeen {
		t.Fatal("FIXTURE_INVALID: endpoint never exercised a page larger than the conversational quota")
	}
	ids := map[string]bool{}
	var labels []string
	for _, row := range rows {
		if !row.Historical || row.SourceID == "" || row.RecordRevision == "" || ids[row.SourceID] {
			t.Fatal("source identity lost/duplicated")
		}
		ids[row.SourceID] = true
		label := row.Event + ":" + row.Text
		if row.Event == "history_activity" {
			if !row.HistoryPartial {
				t.Fatal("tool lifecycle falsely complete")
			}
			switch row.HistoryActivityKind {
			case "thinking":
				label = "thinking:" + row.Text
			case "tool_call":
				label = "tool_call:" + row.Tool + ":" + row.ToolID
			case "tool_output":
				label = fmt.Sprintf("tool_output:%s:%s:%v", row.Text, row.ToolID, row.ToolError)
			default:
				t.Fatal("unknown activity")
			}
		}
		labels = append(labels, label)
	}
	if !reflect.DeepEqual(labels, f.expected) || len(rows) != 361 {
		t.Fatalf("true beginning/block inventory mismatch: got%d want%d", len(rows), len(f.expected))
	}
	after, err := os.ReadFile(f.selectedPath)
	if err != nil || string(after) != string(original) {
		t.Fatal("endpoint changed source")
	}
	t.Logf("actual_Cobra_Claude_pages=true rows=%d earliest=%s source_ids=%d fake_vendor_calls=0", len(rows), rows[0].Text, len(ids))
}
func TestClaudeHistoryEndpointRejectsForeignAndStaleCursors(t *testing.T) {
	for _, kind := range []string{"malformed", "project", "profile", "session", "shrunk", "replaced", "witness"} {
		t.Run(kind, func(t *testing.T) {
			f := newClaudeEndpointFixture(t)
			first := requireClaudeEndpoint(t, "PageA", "work", "claude-pages", "")
			project, account, session, before, want := "PageA", "work", "claude-pages", first.NextCursor, "invalid_cursor"
			switch kind {
			case "malformed":
				before = "not-a-cursor"
			case "project":
				project = "PageB"
			case "profile":
				account = "other"
			case "session":
				session = "distractor"
			case "shrunk":
				info, err := os.Stat(f.selectedPath)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(f.selectedPath, info.Size()-1); err != nil {
					t.Fatal(err)
				}
				want = "refresh_required"
			case "replaced":
				data, err := os.ReadFile(f.selectedPath)
				if err != nil {
					t.Fatal(err)
				}
				name := f.selectedPath + ".replacement"
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(name, f.selectedPath); err != nil {
					t.Fatal(err)
				}
				want = "refresh_required"
			case "witness":
				// Modify same-size bytes immediately before this actual cursor's
				// boundary, not an unrelated suffix outside its witness.
				data, err := os.ReadFile(f.selectedPath)
				if err != nil {
					t.Fatal(err)
				}
				changed := strings.Replace(string(data), "turn-0196", "TURN-0196", 1)
				if changed == string(data) {
					t.Fatal("invalid witness fixture")
				}
				if err := os.WriteFile(f.selectedPath, []byte(changed), 0600); err != nil {
					t.Fatal(err)
				}
				want = "refresh_required"
			}
			code, v := readClaudeEndpoint(t, project, account, session, before)
			if code == 0 || v.Page != nil || v.Error == nil || v.Error.Code != want || v.Error.Reason == "" {
				t.Fatalf("refusal %s: code%d value%+v want%s", kind, code, v, want)
			}
		})
	}
}
func TestClaudeHistoryEndpointAppendPreservesOlderCursor(t *testing.T) {
	f := newClaudeEndpointFixture(t)
	first := requireClaudeEndpoint(t, "PageA", "work", "claude-pages", "")
	older := requireClaudeEndpoint(t, "PageA", "work", "claude-pages", first.NextCursor)
	file, err := os.OpenFile(f.selectedPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(claudeEndpointMessage("appended") + "\n")
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	after := requireClaudeEndpoint(t, "PageA", "work", "claude-pages", first.NextCursor)
	if !reflect.DeepEqual(older.Rows, after.Rows) {
		t.Fatal("append changed earlier cursor rows")
	}
}
