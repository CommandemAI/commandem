package providertrace

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sessiontrace"
)

func TestConversationProvidersExposeMessagesAndNameToolGaps(t *testing.T) {
	for _, provider := range []string{"codex", "gemini", "local"} {
		t.Run(provider, func(t *testing.T) {
			start := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
			trace, err := FromConversation(
				providerparity.Identity{Provider: provider, Profile: "named-fixture"},
				sessiongraph.ConvSession{ID: "s1", Source: provider, Title: "fixture", Turns: []sessiongraph.ConvTurn{
					{Role: "user", Text: "inspect", TS: start},
					{Role: "assistant", Text: "done", TS: start.Add(time.Second)},
				}}, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(trace.Events) != 2 || trace.Events[0].Kind != EventPrompt || trace.Events[1].Kind != EventAssistant {
				t.Fatalf("events=%+v", trace.Events)
			}
			if trace.Fidelity.Messages != FidelityObserved || trace.Fidelity.Tools != FidelityUnavailable || trace.Fidelity.Results != FidelityUnavailable {
				t.Fatalf("fidelity=%+v", trace.Fidelity)
			}
			if len(trace.Gaps) != 2 || trace.Start != start || trace.End != start.Add(time.Second) {
				t.Fatalf("gaps/times=%+v %v %v", trace.Gaps, trace.Start, trace.End)
			}
		})
	}
}

func TestConversationTruncationIsNotReportedAsComplete(t *testing.T) {
	trace, err := FromConversation(
		providerparity.Identity{Provider: "codex", Profile: "default"},
		sessiongraph.ConvSession{ID: "s1", Source: "codex"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if trace.Fidelity.Messages != FidelityDegraded || len(trace.Gaps) != 3 {
		t.Fatalf("truncated fidelity=%+v gaps=%+v", trace.Fidelity, trace.Gaps)
	}
}

func TestClaudeTracePreservesToolsButGradesResults(t *testing.T) {
	source := sessiontrace.Trace{
		SessionID: "c1", Title: "fixture",
		Events: []sessiontrace.Event{
			{Kind: "prompt", Detail: "inspect"},
			{Kind: "assistant", Detail: "checking"},
			{Kind: "tool", Tool: "Bash", Detail: "go test ./...", ResultObserved: true, IsError: true, DurMS: 1200},
		},
	}
	trace, err := FromClaude(providerparity.Identity{Provider: "claude", Profile: "default"}, source)
	if err != nil {
		t.Fatal(err)
	}
	if trace.Fidelity.Tools != FidelityObserved || trace.Fidelity.Results != FidelityDegraded || len(trace.Gaps) != 1 {
		t.Fatalf("fidelity=%+v gaps=%+v", trace.Fidelity, trace.Gaps)
	}
	tool := trace.Events[2]
	if tool.Kind != EventTool || tool.Tool != "Bash" || tool.IsError == nil || !*tool.IsError || tool.DurationMS == nil || *tool.DurationMS != 1200 {
		t.Fatalf("tool=%+v", tool)
	}
}

// TestClaudeTracePropagatesFailureKind proves providertrace.Event carries
// sessiontrace's FailureKind through unchanged (FromClaude's one remaining
// conversion step), so a consumer of `trace --json` can distinguish an
// ordinary exit from a real failure without re-deriving it.
func TestClaudeTracePropagatesFailureKind(t *testing.T) {
	source := sessiontrace.Trace{
		SessionID: "c1",
		Events: []sessiontrace.Event{
			{Kind: "tool", Tool: "Bash", ResultObserved: true, IsError: true, FailureKind: "exit"},
			{Kind: "tool", Tool: "Bash", ResultObserved: true, IsError: true, FailureKind: "blocked"},
			{Kind: "tool", Tool: "Bash", ResultObserved: true, IsError: false},
		},
	}
	trace, err := FromClaude(providerparity.Identity{Provider: "claude", Profile: "default"}, source)
	if err != nil {
		t.Fatal(err)
	}
	if len(trace.Events) != 3 {
		t.Fatalf("events = %+v", trace.Events)
	}
	if trace.Events[0].FailureKind != "exit" {
		t.Errorf("event[0].FailureKind = %q, want exit", trace.Events[0].FailureKind)
	}
	if trace.Events[1].FailureKind != "blocked" {
		t.Errorf("event[1].FailureKind = %q, want blocked", trace.Events[1].FailureKind)
	}
	if trace.Events[2].FailureKind != "" {
		t.Errorf("event[2].FailureKind = %q, want empty on a successful result", trace.Events[2].FailureKind)
	}
}

func TestClaudeTraceDoesNotTurnMissingResultIntoSuccess(t *testing.T) {
	trace, err := FromClaude(
		providerparity.Identity{Provider: "claude", Profile: "default"},
		sessiontrace.Trace{SessionID: "c1", Events: []sessiontrace.Event{{Kind: "tool", Tool: "Bash"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(trace.Events) != 1 || trace.Events[0].IsError != nil || trace.Events[0].DurationMS != nil {
		t.Fatalf("missing result was presented as observed: %+v", trace.Events)
	}
}

func TestTraceRefusesImplicitOrCrossProviderIdentity(t *testing.T) {
	if _, err := FromConversation(providerparity.Identity{Provider: "", Profile: "default"}, sessiongraph.ConvSession{ID: "s", Source: "codex"}, false); err == nil {
		t.Fatal("missing provider must fail")
	}
	if _, err := FromConversation(providerparity.Identity{Provider: "codex", Profile: "default"}, sessiongraph.ConvSession{ID: "s", Source: "gemini"}, false); err == nil {
		t.Fatal("cross-provider identity must fail")
	}
	if _, err := FromClaude(providerparity.Identity{Provider: "codex", Profile: "default"}, sessiontrace.Trace{SessionID: "s"}); err == nil {
		t.Fatal("Claude parser relabeled as Codex")
	}
}

func TestTraceWireEncodingNamesFidelity(t *testing.T) {
	trace, err := FromConversation(
		providerparity.Identity{Provider: "gemini", Profile: "default"},
		sessiongraph.ConvSession{ID: "s", Source: "gemini"}, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Trace
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Identity.Provider != "gemini" || decoded.Fidelity.Tools != FidelityUnavailable || decoded.Events == nil {
		t.Fatalf("decoded=%+v", decoded)
	}
}
