package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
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
	// These source records consume the new40-record page but never erase the
	// legacy120 message rows. They are not previously visible tool bubbles.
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

func historyDisplayCompatCLI(t *testing.T, capability string) ([]agents.ChatEvent, []string) {
	t.Helper()
	home := t.TempDir()
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "project")
	profile := filepath.Join(home, "codex-profile")
	for _, path := range []string{project, profile, filepath.Join(home, "state")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CODEX_HOME", profile)
	t.Setenv("COMMANDEM_CHAT_HISTORY_DISPLAY", capability)
	t.Setenv("COMMANDEM_CHAT_APPROVE", "")
	t.Setenv("COMMANDEM_CHAT_AUTONOMY", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_CHAT_HANDOFF_FROM_SESSION", "")
	t.Setenv("COMMANDEM_CHAT_HANDOFF_FROM_AGENT", "")
	t.Setenv("COMMANDEM_CHAT_CONTINUITY_HINT", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	marker := filepath.Join(home, "FORBIDDEN_VENDOR_INVOCATION")
	vendor := filepath.Join(home, "codex-never-invoked")
	script := "#!/bin/sh\nprintf invoked > " + shellQuoteTest(marker) + "\nexit 97\n"
	if err := os.WriteFile(vendor, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", vendor)
	const name = "history-display-compat-fixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: project}); err != nil {
		t.Fatal(err)
	}
	session, texts := historyDisplayCompatRollout(t, profile, project)
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	previous := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = previous }()
	code, output := execVerb(t, "chat", "--agent=codex", "--account=default", "--mode=plan", "--resume="+session, name)
	if code != 0 {
		t.Fatalf("FIXTURE_INVALID_CHAT_ENTRY: code%d output%s", code, output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("FIXTURE_INVALID_PROVIDER_EXECUTED: %v", err)
	}
	var events []agents.ChatEvent
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		} // Real CLI posture stays stderr.
		var event agents.ChatEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if len(events) < 3 || events[0].Event != "hello" || events[1].Event != "session" || events[len(events)-1].Event != "ready" {
		t.Fatalf("FIXTURE_INVALID_REAL_CHAT_BOUNDARIES: %+v", events)
	}
	return events, texts
}

func TestChatHistoryDisplayCapabilityLegacyAndUnknownKeepCoverage(t *testing.T) {
	for _, capability := range []string{"", "1", "pages-v2", " pages-v1 "} {
		t.Run(fmt.Sprintf("value_%q", capability), func(t *testing.T) {
			events, expected := historyDisplayCompatCLI(t, capability)
			var texts []string
			var unsupported []string
			for _, event := range events {
				if event.Event == "message" && event.Historical && strings.TrimSpace(event.Text) != "" {
					texts = append(texts, event.Text)
				}
				if event.Event == "history_activity" || event.Event == "history_page" {
					unsupported = append(unsupported, event.Event)
				}
			}
			if len(unsupported) != 0 || !reflect.DeepEqual(texts, expected) {
				t.Fatalf("LEGACY_DISPLAY_MESSAGE_COVERAGE_REGRESSION: capability%q old-client visible%d want%d", capability, len(texts), len(expected))
			}
		})
	}
}

func TestChatHistoryDisplayCapabilityExactVersionKeepsPagedBranch(t *testing.T) {
	events, _ := historyDisplayCompatCLI(t, "pages-v1")
	activities, pages := 0, 0
	for _, event := range events {
		switch event.Event {
		case "history_activity":
			activities++
			if event.SourceID == "" || event.RecordRevision == "" || !event.Historical {
				t.Fatal("PAGED_DISPLAY_SOURCE_IDENTITY_MISSING")
			}
		case "history_page":
			pages++
			if event.HistoryPage == nil || !event.HistoryPage.HasMore || len(event.HistoryPage.Rows) != 0 {
				t.Fatal("PAGED_DISPLAY_METADATA_MISSING")
			}
		}
	}
	if activities != 40 || pages != 1 {
		t.Fatalf("PAGED_DISPLAY_BRANCH_NOT_DELIVERED: activities%d metadata%d", activities, pages)
	}
}
