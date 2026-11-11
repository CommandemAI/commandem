package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/codex"
)

func historyDisplayCompatRollout(t *testing.T, home, workingDir string) (string, []string) {
	t.Helper()
	const session = "display-compat-thread"
	dir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	appendJSON := func(value any) {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		body.Write(data)
		body.WriteByte('\n')
	}
	appendJSON(map[string]any{"type": "session_meta", "payload": map[string]string{"id": session, "cwd": workingDir}})
	texts := make([]string, 120)
	for i := range texts {
		texts[i] = fmt.Sprintf("retained-message-%03d", i)
		role := "assistant"
		if i%2 == 0 {
			role = "user"
		}
		appendJSON(map[string]any{"type": "response_item", "payload": map[string]any{
			"type": "message", "role": role, "content": []map[string]string{{"type": "output_text", "text": texts[i]}},
		}})
	}
	// These source records occupy raw budget without consuming the40-message
	// conversational quota or erasing legacy120 message rows.
	for i := 0; i < 40; i++ {
		appendJSON(map[string]any{"type": "response_item", "payload": map[string]string{
			"type": "custom_tool_call", "call_id": fmt.Sprintf("synthetic-call-%03d", i),
			"name": "synthetic_tool", "input": fmt.Sprintf("synthetic-input-%03d", i),
		}})
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-fixture-"+session+".jsonl"), []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return session, texts
}

func TestCodexHistoryDisplayCompatibilitySourceOpposites(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	session, texts := historyDisplayCompatRollout(t, root, root)
	legacy, err := codex.ReadHistoryAt(root, root, session)
	if err != nil {
		t.Fatal(err)
	}
	var actual []string
	for _, message := range legacy.Messages {
		actual = append(actual, message.Text)
	}
	if !reflect.DeepEqual(actual, texts) {
		t.Fatalf("FIXTURE_INVALID_LEGACY_MESSAGE_INVENTORY: got%d want%d", len(actual), len(texts))
	}
	page, err := codex.ReadHistoryPageAt(root, root, session, codex.HistoryPageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 80 || !page.HasMore {
		t.Fatalf("PAGED_CONVERSATION_QUOTA: rows%d hasMore%v", len(page.Rows), page.HasMore)
	}
	var conversation []string
	tools := 0
	for _, row := range page.Rows {
		switch row.Kind {
		case "message":
			conversation = append(conversation, row.Text)
		case "tool_call":
			tools++
		default:
			t.Fatalf("unexpected saved source kind%q", row.Kind)
		}
	}
	if tools != 40 || !reflect.DeepEqual(conversation, texts[80:]) {
		t.Fatalf("CONVERSATIONAL_TAIL_COVERAGE: messages%d tools%d", len(conversation), tools)
	}
	// The actual display adapter must preserve all80 raw identities, rather
	// than silently reapplying the old40-row cap after source pagination.
	display := CodexHistoryPageForDisplay(page, "default", session)
	if len(display.Rows) != len(page.Rows) {
		t.Fatal("display adapter clipped the conversational page")
	}
	for i, row := range display.Rows {
		if row.SourceID != page.Rows[i].SourceID || row.RecordRevision != page.Rows[i].RecordRevision {
			t.Fatal("display adapter changed saved source identity")
		}
	}
}

func TestCodexHistoryDisplayCompatibilityZeroOptsKeepsLegacyCoverage(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "private-state"))
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "vendor-must-never-run"))
	// Direct library callers must not acquire a client capability from ambient
	// environment. Only cmdChat translates the exact version into typed opts.
	t.Setenv("COMMANDEM_CHAT_HISTORY_DISPLAY", "pages-v1")
	session, expected := historyDisplayCompatRollout(t, root, root)
	var output strings.Builder
	err = ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{
		Project: "compat-fixture", WorkingDir: root, AgentHome: root, Account: "default", ResumeID: session,
	}, strings.NewReader(""), &output)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	var kinds []string
	var unsupported []string
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var event ChatEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, event.Event)
		if event.Event == "message" && event.Historical && strings.TrimSpace(event.Text) != "" {
			texts = append(texts, event.Text)
		}
		if event.Event == "history_activity" || event.Event == "history_page" {
			unsupported = append(unsupported, event.Event)
		}
	}
	if len(kinds) < 3 || kinds[0] != "hello" || kinds[1] != "session" || kinds[len(kinds)-1] != "ready" {
		t.Fatalf("FIXTURE_INVALID_STARTUP_BOUNDARIES: %v", kinds)
	}
	if len(unsupported) != 0 || !reflect.DeepEqual(texts, expected) {
		t.Fatalf("LEGACY_DISPLAY_MESSAGE_COVERAGE_REGRESSION: old-client visible%d want%d", len(texts), len(expected))
	}
}
