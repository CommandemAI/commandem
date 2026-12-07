package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/ownereye"
	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/providertrace"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

func writeReplayClaudeSession(t *testing.T, workingDir, id, prompt string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claudesrc.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"type":"user","timestamp":"2026-09-27T10:00:00Z","message":{"role":"user","content":%q}}
{"type":"assistant","timestamp":"2026-09-27T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"tool-1","name":"Bash","input":{"command":"go test ./..."}}]}}
{"type":"user","timestamp":"2026-09-27T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-1","is_error":false}]}}
`, prompt)
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeReplayGeminiSession(t *testing.T, home, workingDir, id, prompt string) {
	t.Helper()
	root := filepath.Join(home, ".gemini", "tmp", "replay-project")
	if err := os.MkdirAll(filepath.Join(root, "chats"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".project_root"), []byte(workingDir), 0o600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"sessionId":%q,"kind":"chat"}
{"$set":{"messages":[{"timestamp":"2026-09-27T10:00:00Z","type":"user","content":[{"text":%q}]},{"timestamp":"2026-09-27T10:00:01Z","type":"model","content":[{"text":"Gemini checked"}]}]}}
`, id, prompt)
	if err := os.WriteFile(filepath.Join(root, "chats", "session-"+id+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func buildProviderReplay(t *testing.T, project, provider, account, sessionID string) replaySnapshot {
	t.Helper()
	now := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	runID := "replay-" + provider + "-" + strings.ReplaceAll(account, "_", "-")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: runID, SessionID: sessionID, Project: project, Agent: provider, Account: account,
		Task: "inspect transcript", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second), EndedAt: now.Add(3 * time.Second)}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: runID, Project: project, Agent: provider, Account: account,
		Task: run.Task, Kind: "runner", Reason: "done", SessionID: sessionID, FinishedAt: run.EndedAt}); err != nil {
		t.Fatal(err)
	}
	got, err := buildReplay(nil, runID, 500)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestReplayProjectsProviderTraceForAllFourProviders(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		project, workingDir := registerTraceFixture(t)
		writeReplayClaudeSession(t, workingDir, "replay-claude", "inspect Claude replay")
		got := buildProviderReplay(t, project, "claude", "default", "replay-claude")
		assertReplayTrace(t, got, "claude", "default", "replay-claude", "inspect Claude replay", providertrace.FidelityObserved)
		if !hasReplayKind(got, "tool") || !hasReplayKind(got, "tool_result") {
			t.Fatalf("Claude Replay lost observed tool/result status: %+v", got.Events)
		}
		if !hasReplayLimit(got, "provider_results_trace_degraded") {
			t.Fatalf("Claude omitted degraded result-body limit: %+v", got.Limits)
		}
	})

	t.Run("codex", func(t *testing.T) {
		project, workingDir := registerTraceFixture(t)
		writeCodexAccountSession(t, filepath.Join(os.Getenv("HOME"), ".codex"), workingDir, "replay-codex")
		got := buildProviderReplay(t, project, "codex", "default", "replay-codex")
		assertReplayTrace(t, got, "codex", "default", "replay-codex", "prompt from replay-codex", providertrace.FidelityUnavailable)
	})

	t.Run("gemini", func(t *testing.T) {
		project, workingDir := registerTraceFixture(t)
		writeReplayGeminiSession(t, os.Getenv("HOME"), workingDir, "replay-gemini", "inspect Gemini replay")
		got := buildProviderReplay(t, project, "gemini", "default", "replay-gemini")
		assertReplayTrace(t, got, "gemini", "default", "replay-gemini", "inspect Gemini replay", providertrace.FidelityUnavailable)
	})

	t.Run("local", func(t *testing.T) {
		project, workingDir := registerTraceFixture(t)
		if err := localchat.Append(workingDir, "replay-local", "user", "inspect local replay"); err != nil {
			t.Fatal(err)
		}
		if err := localchat.Append(workingDir, "replay-local", "assistant", "local checked"); err != nil {
			t.Fatal(err)
		}
		got := buildProviderReplay(t, project, "local", "default", "replay-local")
		assertReplayTrace(t, got, "local", "default", "replay-local", "inspect local replay", providertrace.FidelityUnavailable)
	})
}

func assertReplayTrace(t *testing.T, got replaySnapshot, provider, profile, sessionID, prompt string, toolFidelity providertrace.Fidelity) {
	t.Helper()
	if got.TranscriptTrace == nil {
		t.Fatalf("missing normalized transcript trace: source=%+v limits=%+v", got.Sources["transcript"], got.Limits)
	}
	trace := got.TranscriptTrace
	if trace.Identity.Provider != provider || trace.Identity.Profile != profile || trace.SessionID != sessionID || trace.Fidelity.Tools != toolFidelity {
		t.Fatalf("trace identity/fidelity = %+v", trace)
	}
	foundPrompt := false
	for _, event := range got.Events {
		if event.Source == "transcript" && event.Kind == "prompt" && event.Summary == prompt && event.Ref != nil && event.Ref.ID == sessionID {
			foundPrompt = true
		}
	}
	if !foundPrompt || got.Sources["transcript"].Count == 0 || got.Sources["transcript"].Error != "" {
		t.Fatalf("transcript projection missing: events=%+v source=%+v", got.Events, got.Sources["transcript"])
	}
	if provider != "claude" && (!hasReplayLimit(got, "provider_tools_trace_unavailable") || !hasReplayLimit(got, "provider_results_trace_unavailable")) {
		t.Fatalf("message-only provider gaps missing: %+v", got.Limits)
	}
}

func hasReplayKind(snapshot replaySnapshot, kind string) bool {
	for _, event := range snapshot.Events {
		if event.Source == "transcript" && event.Kind == kind {
			return true
		}
	}
	return false
}

func hasReplayLimit(snapshot replaySnapshot, code string) bool {
	for _, limit := range snapshot.Limits {
		if limit.Code == code {
			return true
		}
	}
	return false
}

func TestReplaySessionIdentityCannotCrossProfiles(t *testing.T) {
	project, workingDir := registerTraceFixture(t)
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, filepath.Join(os.Getenv("HOME"), ".codex"), workingDir, "same-native")
	dir := filepath.Join(named.Home, "sessions", "2026", "09", "21")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:00:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":\"named Replay owner\"}}\n", "same-native", workingDir)
	if err := os.WriteFile(filepath.Join(dir, "rollout-test-same-native.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// The parent process is deliberately bound to the other Profile. Replay
	// must follow the persisted receipt owner, not this environment.
	t.Setenv("CODEX_HOME", filepath.Join(os.Getenv("HOME"), ".codex"))
	got := buildProviderReplay(t, project, "codex", "work", "same-native")
	assertReplayTrace(t, got, "codex", "work", "same-native", "named Replay owner", providertrace.FidelityUnavailable)
	for _, event := range got.Events {
		if event.Source == "transcript" && strings.Contains(event.Summary, "prompt from same-native") {
			t.Fatalf("default Profile transcript crossed into named Replay: %+v", event)
		}
	}
}

func TestReplayDoesNotTurnReceiptMetadataIntoTranscriptEvidence(t *testing.T) {
	project, _ := registerTraceFixture(t)
	got := buildProviderReplay(t, project, "codex", "default", "receipt-only-session")
	if got.TranscriptTrace != nil || got.Sources["transcript"].Error == "" || !hasReplayLimit(got, "transcript_unavailable") {
		t.Fatalf("receipt-only join was not disclosed: trace=%+v source=%+v limits=%+v", got.TranscriptTrace, got.Sources["transcript"], got.Limits)
	}
	for _, event := range got.Events {
		if event.Source == "transcript" {
			t.Fatalf("receipt metadata became transcript evidence: %+v", event)
		}
	}
}

func TestReplayProviderTraceJSONIsAdditiveForExistingConsumers(t *testing.T) {
	project, workingDir := registerTraceFixture(t)
	writeCodexAccountSession(t, filepath.Join(os.Getenv("HOME"), ".codex"), workingDir, "json-additive")
	got := buildProviderReplay(t, project, "codex", "default", "json-additive")
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"transcript_trace"`) || !strings.Contains(string(raw), `"profile":"default"`) {
		t.Fatalf("normalized trace absent from Replay JSON: %s", raw)
	}
	// This mirrors the existing native decoder's selected fields: unknown
	// top-level keys remain additive and the causal timeline stays readable.
	var legacy struct {
		Events []replayEvent `json:"events"`
		Limits []replayLimit `json:"limits"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil || len(legacy.Events) == 0 || len(legacy.Limits) == 0 {
		t.Fatalf("legacy Replay consumer compatibility: events=%d limits=%d err=%v", len(legacy.Events), len(legacy.Limits), err)
	}
}

func TestReplayDoesNotInventToolResultFromUnpairedCall(t *testing.T) {
	trace := providertrace.Trace{
		Identity:  providerparity.Identity{Provider: "claude", Profile: "default"},
		SessionID: "unpaired",
		Fidelity: providertrace.FidelityReport{
			Messages: providertrace.FidelityObserved,
			Tools:    providertrace.FidelityObserved,
			Results:  providertrace.FidelityDegraded,
		},
		Gaps:   []providertrace.Gap{{Area: "results", Reason: "the tool call has no paired result"}},
		Events: []providertrace.Event{{Sequence: 1, Kind: providertrace.EventTool, Tool: "Bash", ToolDetail: "go test ./..."}},
	}
	var events []replayEvent
	var limits []replayLimit
	projectProviderTrace("unpaired-run", trace, func(event replayEvent) { events = append(events, event) }, &limits)
	if len(events) != 1 || events[0].Kind != "tool" || events[0].Detail["result_observed"] != false {
		t.Fatalf("unpaired projection = %+v", events)
	}
	if len(limits) != 1 || limits[0].Code != "provider_results_trace_degraded" {
		t.Fatalf("unpaired limits = %+v", limits)
	}
}

// TestReplayDistinguishesOrdinaryFromRealFailureKind pins the toolfail2
// port (ba2fd0fe/4e4791ae/671104b6): Replay must carry the SAME closed
// FailureKind vocabulary trace/sessiontrace/chat/owner-eye already use
// (agents.ClassifyToolFailure, surfaced here via providertrace.Event.
// FailureKind), not collapse every IsError=true tool result to one
// undifferentiated "failed" label. Before this port, projectProviderTrace
// read only the boolean IsError and never looked at FailureKind at all, so
// an ordinary "usage" exit (the harness's sleep-chain guard, an unread-
// before-Edit precondition -- see toolfailure.go) rendered identically to a
// real policy/sandbox/timeout denial.
func TestReplayDistinguishesOrdinaryFromRealFailureKind(t *testing.T) {
	trace := providertrace.Trace{
		Identity:  providerparity.Identity{Provider: "claude", Profile: "default"},
		SessionID: "failure-kinds",
		Fidelity: providertrace.FidelityReport{
			Messages: providertrace.FidelityObserved,
			Tools:    providertrace.FidelityObserved,
			Results:  providertrace.FidelityDegraded,
		},
		Events: []providertrace.Event{
			{Sequence: 1, Kind: providertrace.EventTool, Tool: "Edit", IsError: boolp(true), FailureKind: "usage"},
			{Sequence: 2, Kind: providertrace.EventTool, Tool: "Bash", IsError: boolp(true), FailureKind: "blocked"},
		},
	}
	var events []replayEvent
	var limits []replayLimit
	projectProviderTrace("failure-kind-run", trace, func(event replayEvent) { events = append(events, event) }, &limits)

	usageResult := findReplayEvent(events, "run:failure-kind-run:transcript:1:result")
	blockedResult := findReplayEvent(events, "run:failure-kind-run:transcript:2:result")
	if usageResult == nil || blockedResult == nil {
		t.Fatalf("missing synthetic tool_result events: %+v", events)
	}

	if usageResult.Detail["failure_kind"] != "usage" {
		t.Fatalf("ordinary tool_result lost its failure_kind: %+v", usageResult.Detail)
	}
	if !ownereye.OrdinaryFailureKinds[usageResult.Detail["failure_kind"].(string)] {
		t.Fatalf("usage must classify as ordinary: %+v", usageResult.Detail)
	}
	if strings.Contains(usageResult.Summary, "failed") {
		t.Fatalf("an ordinary usage exit must not read as a failure in Replay's summary: %q", usageResult.Summary)
	}

	if blockedResult.Detail["failure_kind"] != "blocked" {
		t.Fatalf("real denial lost its failure_kind: %+v", blockedResult.Detail)
	}
	if ownereye.OrdinaryFailureKinds[blockedResult.Detail["failure_kind"].(string)] {
		t.Fatalf("blocked must NOT classify as ordinary: %+v", blockedResult.Detail)
	}
	if !strings.Contains(blockedResult.Summary, "failed") {
		t.Fatalf("a real policy denial must still read as a failure in Replay's summary: %q", blockedResult.Summary)
	}
}

func findReplayEvent(events []replayEvent, id string) *replayEvent {
	for i := range events {
		if events[i].ID == id {
			return &events[i]
		}
	}
	return nil
}

func TestReplayRefusesCrossProviderOwnerWithoutDestinationProfile(t *testing.T) {
	_, _, err := replayTranscriptOwner(
		agents.AgentRun{Agent: "claude", Account: "work"},
		agents.Receipt{Agent: "codex"},
	)
	if err == nil || !strings.Contains(err.Error(), "without stamping the destination account") {
		t.Fatalf("cross-provider incomplete owner err=%v", err)
	}
}
