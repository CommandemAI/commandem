package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
)

func TestContextReviewResumeSkipsExhaustedSourceAndUsesExistingFailoverBoundary(t *testing.T) {
	primary := roleRow{Agent: "claude", Account: "work", Model: "opus"}
	fallback := roleRow{Agent: "codex", Account: "backup", Model: "gpt"}
	run := &agents.AgentRun{QuotaWindow: "five_hour", QuotaResetAt: "2026-09-29T05:00:00Z",
		ContextReview: &agents.ContextReview{State: "resolved", Decision: agents.ContextDecisionTaskOnly,
			SourceIdentity: failoverIdentity(primary), DestinationIdentity: failoverIdentity(fallback),
			SourceSessionID: "source-native"}}
	var calls []string
	base := func(active roleRow) autopilot.TurnFunc {
		return func(context.Context, string, string) (string, string, float64, error) {
			calls = append(calls, failoverIdentity(active))
			return "continued", "destination-native", 0, nil
		}
	}
	makeTurn, err := contextReviewResumeFactory(run, primary, []roleRow{fallback}, base)
	if err != nil {
		t.Fatal(err)
	}
	turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil,
		reviewedRelayHooksForRun(run))
	out, session, _, err := turn(t.Context(), "durable task", "")
	if err != nil || out != "continued" || session != "destination-native" {
		t.Fatalf("out=%q session=%q err=%v", out, session, err)
	}
	if len(calls) != 1 || calls[0] != failoverIdentity(fallback) {
		t.Fatalf("provider calls=%v, exhausted source must not be called again", calls)
	}
	if len(state.History) != 1 || state.History[0].SourceSessionID != "source-native" ||
		state.History[0].ContextPolicy != continuationrelay.PolicyTaskOnly {
		t.Fatalf("transition=%+v", state.History)
	}
}

func TestContextReviewResumeFailsClosedWhenFrozenRouteChanges(t *testing.T) {
	primary := roleRow{Agent: "claude", Account: "work", Model: "opus"}
	fallback := roleRow{Agent: "codex", Account: "other", Model: "gpt"}
	run := &agents.AgentRun{ContextReview: &agents.ContextReview{State: "resolved",
		Decision: agents.ContextDecisionReviewedMatrix, ReviewRevision: "sha256:old",
		SourceIdentity: failoverIdentity(primary), DestinationIdentity: "codex/gpt@reviewed"}}
	if _, err := contextReviewResumeFactory(run, primary, []roleRow{fallback}, func(roleRow) autopilot.TurnFunc { return nil }); err == nil || !strings.Contains(err.Error(), "destination dispatch changed") {
		t.Fatalf("changed route err=%v", err)
	}
}

func TestReviewedRelayHookPreservesTaskOnlyWhenNoExactReviewExists(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	run := &agents.AgentRun{RunID: "no-review"}
	hooks := reviewedRelayHooksForRun(run)
	prepared, err := hooks.Prepare(agents.FailoverTransition{RelayID: "relay-1"},
		roleRow{Agent: "claude", Account: "primary"}, roleRow{Agent: "codex", Account: "spare"})
	if err != nil || prepared != nil {
		t.Fatalf("missing optional review prepared=%+v err=%v", prepared, err)
	}
}

func TestApproveCancelResolvesAwaitingContextReviewWithoutProviderSpawn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "cancel-review", Project: "P", Phase: agents.AwaitingContextReview,
		ContextReview: &agents.ContextReview{State: "awaiting", Reason: "bridge_evidence_changed"}}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "approve", "--run", run.RunID, "--context", "cancel")
	if code != 0 || !strings.Contains(output, "cancelled at context review") {
		t.Fatalf("cancel code=%d output=%s", code, output)
	}
	reloaded, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.GetRun(run.RunID)
	if got == nil || got.Phase != agents.Killed || got.ContextReview == nil ||
		got.ContextReview.Decision != agents.ContextDecisionCancel {
		t.Fatalf("cancelled run = %+v", got)
	}
}

func TestContextReviewErrorParksRunWithContentFreeEvidence(t *testing.T) {
	now := time.Date(2026, 9, 29, 6, 30, 0, 0, time.UTC)
	run := &agents.AgentRun{RunID: "pause-review", Phase: agents.Executing, SessionID: "native-source", PID: 42,
		NearLimitRoute: &agents.NearLimitRoute{SourceIdentity: "claude@work", DestinationIdentity: "codex@spare"}}
	err := requireContextReview("bridge privacy changed", "sha256:review")
	if !applyContextReviewPause(run, err, now) {
		t.Fatal("typed review error did not park")
	}
	if run.Phase != agents.AwaitingContextReview || run.PID != 0 || run.ContextReview == nil ||
		run.ContextReview.ReviewRevision != "sha256:review" || run.ContextReview.SourceSessionID != "native-source" ||
		run.ContextReview.SourceIdentity != "claude@work" || run.ContextReview.DestinationIdentity != "codex@spare" ||
		!run.ContextReview.RequestedAt.Equal(now) {
		t.Fatalf("parked run = %+v", run)
	}
	if applyContextReviewPause(run, errors.New("transport failed"), now) {
		t.Fatal("ordinary error was misclassified as context review")
	}
}
