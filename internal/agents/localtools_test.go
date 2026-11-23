package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

func localToolFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	return t.TempDir()
}

func TestLocalToolEditPromptsAndSavesSharedGrant(t *testing.T) {
	root := localToolFixture(t)
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("old value\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: decisions}
	var events []ChatEvent
	canonicalRoot, _ := filepath.EvalSymlinks(root)
	canonicalPath := filepath.Join(canonicalRoot, "note.txt")
	result := handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "edit-1", Name: "edit_file", Arguments: `{"path":"note.txt","old_text":"old value","new_text":"new value"}`}, func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			if e.Tool != "Edit" || e.FilePath != canonicalPath || !strings.Contains(e.Diff, "new value") {
				t.Fatalf("bad edit card: %+v", e)
			}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow", Scope: "project", Pattern: e.Pattern}
		}
	})
	if result.IsError {
		t.Fatalf("result = %+v", result)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "new value\n" {
		t.Fatalf("file = %q", b)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed to %o", info.Mode().Perm())
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 1 || doc.Grants[0].Provider != "local" || doc.Grants[0].Actions[0].Resource != "note.txt" {
		t.Fatalf("grant = %+v err=%v", doc, err)
	}
	if len(events) < 2 || events[0].Event != "confirm" || events[1].Event != "confirm_resolved" {
		t.Fatalf("events = %+v", events)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[0].Stage != "requested" || evidence[1].Stage != "presented" ||
		evidence[2].Stage != "resolved" || evidence[2].Outcome != "allow" || evidence[2].Source != "desktop_chat" ||
		evidence[2].Scope != "project" || evidence[2].Provider != "local" {
		t.Fatalf("local approval evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestLocalToolUsesCrossProviderGrantWithoutPrompt(t *testing.T) {
	root := localToolFixture(t)
	path := filepath.Join(root, "shared.txt")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	actions, err := policy.GrantFiles(root, []string{"shared.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.AddGrant("fixture", "claude-conversation", "claude", "project", actions); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "local-conversation", approvalDecisions: make(chan decisionLine)}
	var events []ChatEvent
	result := handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "edit-2", Name: "edit_file", Arguments: `{"path":"shared.txt","old_text":"before","new_text":"after"}`}, func(e ChatEvent) { events = append(events, e) })
	if result.IsError {
		t.Fatalf("result = %+v", result)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "after" {
		t.Fatalf("file = %q", b)
	}
	for _, e := range events {
		if e.Event == "confirm" {
			t.Fatalf("cross-provider grant still prompted: %+v", events)
		}
	}
	if len(events) != 1 || !strings.Contains(events[0].Text, "Allowed by shared permission") {
		t.Fatalf("events = %+v", events)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 2 || evidence[1].Stage != "grant_reused" || evidence[1].Scope != "unknown" || evidence[1].Provider != "local" {
		t.Fatalf("local grant-reuse evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestAPIProfileApprovalKeepsProviderSessionAndPseudonymousProfile(t *testing.T) {
	root := localToolFixture(t)
	path := filepath.Join(root, "api.txt")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true,
		approvalConversation: "api-conversation", approvalDecisions: decisions,
		toolGrantProvider: "api:team-profile", approvalSession: func() string { return "api-session-1" }}
	result := handleLocalTool(t.Context(), opts,
		localchat.ToolCall{ID: "api-edit", Name: "edit_file", Arguments: `{"path":"api.txt","old_text":"before","new_text":"after"}`},
		func(event ChatEvent) {
			if event.Event == "confirm" {
				decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "deny"}
			}
		})
	if !result.IsError {
		t.Fatalf("denied API edit result=%+v", result)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[2].Provider != "api" || evidence[2].SessionID != "api-session-1" ||
		!strings.HasPrefix(evidence[2].AccountID, "acct-") || evidence[2].AccountIDKind != "hmac-sha256-v1" {
		t.Fatalf("API approval attribution=%+v stats=%+v", evidence, stats)
	}
	data, _ := os.ReadFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if strings.Contains(string(data), "team-profile") {
		t.Fatalf("API profile leaked into approval journal: %s", data)
	}
}

func TestLocalToolConfinementAndHardFloorFailClosed(t *testing.T) {
	root := localToolFixture(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: make(chan decisionLine)}
	read := handleLocalTool(t.Context(), opts, localchat.ToolCall{Name: "read_file", Arguments: `{"path":"escape"}`}, func(ChatEvent) {})
	if !read.IsError || !strings.Contains(read.Text, "outside-project") {
		t.Fatalf("symlink escape = %+v", read)
	}
	marker := filepath.Join(root, "must-not-exist")
	cmd := `ssh example.invalid; touch ` + marker
	shell := handleLocalTool(t.Context(), opts, localchat.ToolCall{Name: "shell", Arguments: `{"command":` + quotedJSON(cmd) + `}`}, func(e ChatEvent) {
		if e.Event == "confirm" {
			t.Fatal("hard floor reached a card without overrides armed")
		}
	})
	if !shell.IsError || !strings.Contains(shell.Text, "hard guardrail") {
		t.Fatalf("hard floor = %+v", shell)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("denied shell command executed")
	}
}

func TestLocalToolReadIsAutomaticAndBounded(t *testing.T) {
	root := localToolFixture(t)
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := handleLocalTool(t.Context(), ChatOpts{WorkingDir: root}, localchat.ToolCall{Name: "read_file", Arguments: `{"path":"readme.txt","offset":2,"limit":1}`}, func(e ChatEvent) {
		t.Fatalf("read emitted an approval event: %+v", e)
	})
	if result.IsError || result.Text != "2\ttwo\n" {
		t.Fatalf("read = %+v", result)
	}
}

func TestLocalShellRunsOnlyAfterMatchingApproval(t *testing.T) {
	root := localToolFixture(t)
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: decisions}
	confirmCount := 0
	result := handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "shell-1", Name: "shell", Arguments: `{"command":"printf approved"}`}, func(e ChatEvent) {
		if e.Event == "confirm" {
			confirmCount++
			decisions <- decisionLine{ConfirmID: "stale-id", Decision: "allow"}
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow"}
		}
	})
	if result.IsError || result.Text != "approved" || confirmCount != 1 {
		t.Fatalf("result=%+v confirms=%d", result, confirmCount)
	}
	marker := filepath.Join(root, "denied")
	result = handleLocalTool(t.Context(), opts, localchat.ToolCall{ID: "shell-2", Name: "shell", Arguments: `{"command":"touch denied"}`}, func(e ChatEvent) {
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
		}
	})
	if !result.IsError || !strings.Contains(result.Text, "denied by the user") {
		t.Fatalf("denied result=%+v", result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("denied shell command executed")
	}
}

func TestLocalToolTimeoutEvidence(t *testing.T) {
	root := localToolFixture(t)
	if err := os.WriteFile(filepath.Join(root, "timeout.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true,
		approvalConversation: "timeout-conversation", approvalDecisions: make(chan decisionLine), approvalTimeout: time.Millisecond}
	result := handleLocalTool(t.Context(), opts,
		localchat.ToolCall{ID: "timeout-edit", Name: "edit_file", Arguments: `{"path":"timeout.txt","old_text":"before","new_text":"after"}`},
		func(ChatEvent) {})
	if !result.IsError || !strings.Contains(result.Text, "timed out") {
		t.Fatalf("local timeout result=%+v", result)
	}
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(os.Getenv("COMMANDEM_HOME"), "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[2].Stage != "expired" || evidence[2].Outcome != "timeout" || evidence[2].Source != "timeout" {
		t.Fatalf("local timeout evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestWatchedLocalChatOffersToolSchemas(t *testing.T) {
	root := localToolFixture(t)
	witness := make(chan []struct {
		Function struct{ Name string }
	}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Tools []struct {
				Function struct{ Name string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		witness <- request.Tools
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"fixture\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", server.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{WorkingDir: root, Project: "fixture-local", Model: "fixture",
		InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}
	agent, _ := LookupTurnAgent("local")
	if _, err := runAgentTurn(ctx, agent, opts, "", "fixture", func(ChatEvent) {}); err != nil {
		t.Fatal(err)
	}
	select {
	case tools := <-witness:
		names := map[string]bool{}
		for _, tool := range tools {
			names[tool.Function.Name] = true
		}
		if !names["read_file"] || !names["edit_file"] || !names["shell"] {
			t.Fatalf("watched local server did not receive tools: %v", names)
		}
	default:
		t.Fatal("no request received by the local fixture")
	}
}

func TestLocalToolModeBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if !LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) ||
		!LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "acceptEdits"}) ||
		!LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions"}) {
		t.Fatal("watched local tools disabled")
	}
	if LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "plan"}) || LocalToolEnabled(ChatOpts{Mode: "default"}) {
		t.Fatal("plan or unwatched local chat gained tools")
	}
	if LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "default", Unattended: true}) {
		t.Error("a turn marked unattended gained local tools")
	}
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) {
		t.Error("a plugin gained watched local tools")
	}
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if LocalToolEnabled(ChatOpts{InteractiveApproval: true, Mode: "default"}) {
		t.Fatal("unattended local run gained tools")
	}
}

// Opt-in authenticated-equivalent smoke for the user's loopback model server:
// no cloud key or spend. It bypasses the project single-flight lock so it can
// validate the provider while another watched chat owns the project lock.
func TestLiveLocalToolRead(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_LOCAL_TOOLS") != "1" {
		t.Skip("set COMMANDEM_LIVE_LOCAL_TOOLS=1 to exercise an installed local model")
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// Drain the async approval-lifecycle writer (recordApproval ->
	// interactionevents' process-wide defaultApprovalQueue) before this
	// test's own temp HOME is torn down -- the same race
	// TestPermGateRegistryAndSocketDecision hit, below runLocalToolTurn's
	// own recordApproval calls (localtools.go).
	t.Cleanup(interactionevents.FlushApprovalJournal)
	root := t.TempDir()
	marker := "local-tool-marker-413"
	if err := os.WriteFile(filepath.Join(root, "marker.txt"), []byte(marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := os.Getenv("COMMANDEM_LIVE_LOCAL_MODEL")
	if model == "" {
		model = "qwen3:8b"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var events []ChatEvent
	_, err := runLocalToolTurn(ctx, ChatOpts{
		Project: "live-local", WorkingDir: root, Model: model, Mode: "default",
		InteractiveApproval: true, approvalConversation: "live-local-conversation", approvalDecisions: decisions,
	}, "", "Use the read_file tool to read marker.txt, then reply with the marker only.", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
		}
	})
	if err != nil {
		t.Fatalf("live local tool turn: %v; events=%+v", err, events)
	}
	var sawTool, sawResult, sawMarker bool
	for _, e := range events {
		sawTool = sawTool || (e.Event == "tool" && e.Tool == "read_file")
		sawResult = sawResult || (e.Event == "tool_result" && strings.Contains(e.Text, marker))
		sawMarker = sawMarker || (e.Event == "message" && strings.Contains(e.Text, marker))
	}
	if !sawTool || !sawResult || !sawMarker {
		t.Fatalf("local model did not complete the tool round-trip: %+v", events)
	}
}

func TestLiveLocalToolEditApproval(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_LOCAL_TOOLS") != "1" {
		t.Skip("set COMMANDEM_LIVE_LOCAL_TOOLS=1 to exercise an installed local model")
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// See TestLiveLocalToolRead above: drain the async approval-lifecycle
	// writer before this test's own temp HOME is torn down.
	t.Cleanup(interactionevents.FlushApprovalJournal)
	root := t.TempDir()
	path := filepath.Join(root, "marker.txt")
	if err := os.WriteFile(path, []byte("before-413\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	model := os.Getenv("COMMANDEM_LIVE_LOCAL_MODEL")
	if model == "" {
		model = "qwen3:8b"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var events []ChatEvent
	_, err := runLocalToolTurn(ctx, ChatOpts{
		Project: "live-local", WorkingDir: root, Model: model, Mode: "default",
		InteractiveApproval: true, approvalConversation: "live-local-conversation", approvalDecisions: decisions,
	}, "", "Use edit_file to replace the exact text before-413 with after-413 in marker.txt, then report completion.", func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "allow"}
		}
	})
	if err != nil {
		t.Fatalf("live local edit turn: %v; events=%+v", err, events)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "after-413\n" {
		t.Fatalf("approved edit content=%q err=%v events=%+v", b, err, events)
	}
	var sawConfirm, sawResolved, sawResult bool
	for _, e := range events {
		sawConfirm = sawConfirm || (e.Event == "confirm" && e.Tool == "Edit")
		sawResolved = sawResolved || (e.Event == "confirm_resolved")
		sawResult = sawResult || (e.Event == "tool_result" && !e.ToolError)
	}
	if !sawConfirm || !sawResolved || !sawResult {
		t.Fatalf("approval lifecycle incomplete: %+v", events)
	}
}

func quotedJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestLocalSearchFallbackMatchesPathGlobs(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"root.go", "src/one.go", "src/deep/two.go", "docs/not-go.md"} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("fixture search needle\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		glob string
		want string
	}{
		{"**/*.go", "root.go\nsrc/deep/two.go\nsrc/one.go"},
		{"src/**/*.go", "src/deep/two.go\nsrc/one.go"},
		{"src/*.go", "src/one.go"},
		{"*.go", "root.go\nsrc/deep/two.go\nsrc/one.go"},
	} {
		t.Run(tc.glob, func(t *testing.T) {
			result := localSearchFallback(t.Context(), root, "fixture search needle", tc.glob)
			want := strings.Split(tc.want, "\n")
			lines := strings.Split(strings.TrimSpace(result.Text), "\n")
			if result.IsError || len(lines) != len(want) {
				t.Fatalf("wrong matches for %q: %s", tc.glob, result.Text)
			}
			for _, path := range want {
				if !strings.Contains("\n"+result.Text, "\n"+path+":1:") {
					t.Errorf("missing %s in %q", path, result.Text)
				}
			}
		})
	}
}
