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

func TestMission603ProviderSentinelMatrix(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	primary := roleRow{Agent: "claude", Model: "opus", Account: "work"}
	fallback := roleRow{Agent: "codex", Model: "gpt", Account: "backup"}
	const sourceOnly = "SOURCE-ONLY-SENTINEL"
	t.Run("task-only cannot see source-only evidence", func(t *testing.T) {
		var fallbackTask string
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(_ context.Context, task, _ string) (string, string, float64, error) {
				if active.Agent == primary.Agent {
					return sourceOnly, "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				fallbackTask = task
				return "fallback cannot infer source-only evidence", "fallback-native", 0, nil
			}
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil)
		result, session, _, err := turn(t.Context(), "ORIGINAL-TASK", "source-native")
		if err != nil || result == "" || session != "fallback-native" {
			t.Fatalf("task-only fallback result=%q session=%q err=%v", result, session, err)
		}
		if fallbackTask != "ORIGINAL-TASK" || strings.Contains(fallbackTask, sourceOnly) {
			t.Fatalf("task-only request silently inherited source context: %q", fallbackTask)
		}
		if len(state.History) != 1 || state.History[0].ContextPolicy != continuationrelay.PolicyTaskOnly ||
			state.History[0].ContextState != continuationrelay.StateNotTransferred || state.History[0].ManifestID != "" {
			t.Fatalf("task-only evidence = %+v", state.History)
		}
	})

	t.Run("reviewed bridge carries exact source-only evidence", func(t *testing.T) {
		var fallbackTask string
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(ctx context.Context, task, _ string) (string, string, float64, error) {
				if active.Agent == primary.Agent {
					return sourceOnly, "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				fallbackTask = task
				if err := agents.ProviderRequestWritten(ctx); err != nil {
					return "", "", 0, err
				}
				return "fallback used reviewed evidence", "fallback-reviewed-native", 0, nil
			}
		}
		hooks := relayDeliveryHooks{
			Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
				prepared := reviewedRelayDispatchFixture(transition, from, to,
					"<commandem_matrix_bridge>"+sourceOnly+"</commandem_matrix_bridge>")
				return &prepared, nil
			},
			Now: func() time.Time { return time.Date(2026, 9, 29, 9, 30, 0, 0, time.UTC) },
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
		_, session, _, err := turn(t.Context(), "ORIGINAL-TASK", "source-native")
		if err != nil || session != "fallback-reviewed-native" || !strings.Contains(fallbackTask, sourceOnly) ||
			fallbackTask == "ORIGINAL-TASK" || len(state.History) != 1 ||
			state.History[0].ContextState != continuationrelay.StateDelivered || state.History[0].ManifestID == "" {
			t.Fatalf("reviewed task=%q session=%q err=%v history=%+v", fallbackTask, session, err, state.History)
		}
	})
}

func TestMission603DeliveryUncertaintyMatrix(t *testing.T) {
	primary := roleRow{Agent: "claude", Model: "opus", Account: "work"}
	fallback := roleRow{Agent: "codex", Model: "gpt", Account: "backup"}
	fallbackCalls := 0
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(ctx context.Context, _ string, _ string) (string, string, float64, error) {
			if active.Agent == primary.Agent {
				return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
			}
			fallbackCalls++
			if err := agents.ProviderRequestWritten(ctx); err != nil {
				return "", "", 0, err
			}
			return "", "", 0, errors.New("transport EOF after write")
		}
	}
	hooks := relayDeliveryHooks{
		Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
			prepared := reviewedRelayDispatchFixture(transition, from, to, "<commandem_matrix_bridge>REVIEWED</commandem_matrix_bridge>")
			return &prepared, nil
		},
		OnUncertain: func(transition agents.FailoverTransition) error {
			return requireContextReview("provider request acceptance unknown", transition.ReviewRevision)
		},
		Now: func() time.Time { return time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC) },
	}
	turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
	_, _, _, err := turn(t.Context(), "ORIGINAL-TASK", "source-native")
	var reviewErr *contextReviewRequiredError
	if !errors.As(err, &reviewErr) || fallbackCalls != 1 || len(state.History) != 1 ||
		state.History[0].ContextState != continuationrelay.StateDeliveryUncertain ||
		state.History[0].ContextReason != "provider_request_written_acceptance_unknown" ||
		state.History[0].RequestWrittenAt == "" || state.History[0].ManifestID != "" ||
		state.History[0].DestinationSessionID != "" {
		t.Fatalf("uncertain err=%v calls=%d history=%+v", err, fallbackCalls, state.History)
	}
	// A relaunch with no sealed delivery record cannot upgrade or retry the
	// ambiguous request. The persisted uncertainty is returned byte-for-byte.
	recovered, changed, recoverErr := recoverDeliveredRelayHistory("Commandem", state.History)
	if recoverErr != nil || changed || len(recovered) != 1 || recovered[0] != state.History[0] || fallbackCalls != 1 {
		t.Fatalf("uncertain recovery=%+v changed=%v err=%v calls=%d", recovered, changed, recoverErr, fallbackCalls)
	}
}
