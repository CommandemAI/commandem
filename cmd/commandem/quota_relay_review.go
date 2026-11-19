package main

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
)

type contextReviewRequiredError struct {
	Reason         string
	ReviewRevision string
}

// contextReviewResumeFactory turns a durable, explicit context decision back
// into the exact quota boundary that was paused. It deliberately does not
// call the exhausted source provider again: its refusal and native session
// were already observed and persisted, and the resumed worktree may live at a
// different path where a provider-native session is not addressable. Feeding
// the typed refusal into the existing failover wrapper keeps transition
// persistence, reviewed payload preparation, provider dispatch, and delivery
// sealing on their one production path.
func contextReviewResumeFactory(run *agents.AgentRun, primary roleRow, fallbacks []roleRow,
	makeTurn func(roleRow) autopilot.TurnFunc,
) (func(roleRow) autopilot.TurnFunc, error) {
	review := run.ContextReview
	if review == nil || review.State != "resolved" {
		return makeTurn, nil
	}
	revision := review.ReviewRevision
	if review.DecisionReviewRevision != "" {
		revision = review.DecisionReviewRevision
	}
	if review.Decision != agents.ContextDecisionTaskOnly && review.Decision != agents.ContextDecisionReviewedMatrix {
		return nil, requireContextReview("context decision is not executable", revision)
	}
	if failoverIdentity(primary) != review.SourceIdentity {
		return nil, requireContextReview("source dispatch changed while review was paused", revision)
	}
	destination := roleRow{}
	if len(fallbacks) > 0 {
		destination = fallbacks[0]
	} else if primary.FallbackAccount != "" {
		destination = primary
		destination.Account, destination.accountHome = primary.FallbackAccount, primary.fallbackHome
		destination.FallbackAccount, destination.fallbackHome = "", ""
	} else {
		return nil, requireContextReview("declared destination is no longer available", revision)
	}
	if failoverIdentity(destination) != review.DestinationIdentity {
		return nil, requireContextReview("destination dispatch changed while review was paused", revision)
	}
	return func(active roleRow) autopilot.TurnFunc {
		if failoverIdentity(active) != failoverIdentity(primary) {
			return makeTurn(active)
		}
		return func(context.Context, string, string) (string, string, float64, error) {
			return "", review.SourceSessionID, 0, &agents.QuotaExhaustedError{
				Provider: primary.Agent, Account: primary.Account, Window: run.QuotaWindow,
				ResetAt: run.QuotaResetAt, Detail: "durable quota refusal resumed after explicit context review",
			}
		}
	}, nil
}

func (e *contextReviewRequiredError) Error() string {
	reason := e.Reason
	if reason == "" {
		reason = "reviewed quota context is unavailable or changed"
	}
	return "context review required: " + reason
}

func requireContextReview(reason, revision string) error {
	return &contextReviewRequiredError{Reason: reason, ReviewRevision: revision}
}

func applyContextReviewPause(run *agents.AgentRun, err error, now time.Time) bool {
	var reviewErr *contextReviewRequiredError
	if run == nil || !errors.As(err, &reviewErr) {
		return false
	}
	sourceIdentity, destinationIdentity := "", ""
	if run.NearLimitRoute != nil {
		sourceIdentity, destinationIdentity = run.NearLimitRoute.SourceIdentity, run.NearLimitRoute.DestinationIdentity
	}
	run.Phase, run.Reason, run.Err = agents.AwaitingContextReview, "context_review_required", reviewErr.Error()
	run.PID, run.ProcStarted, run.EndedAt = 0, "", time.Time{}
	run.ContextReview = &agents.ContextReview{State: "awaiting", Reason: reviewErr.Reason,
		ReviewRevision: reviewErr.ReviewRevision, SourceIdentity: sourceIdentity,
		DestinationIdentity: destinationIdentity, SourceSessionID: run.SessionID, RequestedAt: now.UTC()}
	return true
}

// reviewedRelayHooksForRun activates only an explicit transition-review record
// for this durable run. Absence preserves the shipped task-only path. Presence
// with stale or mismatched evidence fails closed before the fallback provider
// starts; it is never silently downgraded to task-only.
func reviewedRelayHooksForRun(run *agents.AgentRun, persistState ...func(agents.FailoverTransition) error) relayDeliveryHooks {
	var preparedMu sync.Mutex
	preparedRevisions := map[string]string{}
	return relayDeliveryHooks{
		Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
			if review := run.ContextReview; review != nil && review.State == "resolved" &&
				review.Decision == agents.ContextDecisionTaskOnly {
				return nil, nil
			}
			record, err := continuationrelay.ReadReviewedRelay(run.RunID)
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, requireContextReview("armed review could not be read", "")
			}
			if record.Status == continuationrelay.ReviewedRelayDelivered {
				return nil, nil
			}
			if review := run.ContextReview; review != nil && review.State == "resolved" {
				switch review.Decision {
				case agents.ContextDecisionReviewedMatrix:
					if review.DecisionReviewRevision != record.ReviewRevision {
						return nil, requireContextReview("selected review changed before execution", record.ReviewRevision)
					}
				}
			}
			prepared, err := prepareReviewedRelayForRun(run, record, transition, from, to)
			if err == nil && prepared != nil {
				preparedMu.Lock()
				preparedRevisions[prepared.Route.RelayID] = record.ReviewRevision
				preparedMu.Unlock()
			}
			return prepared, err
		},
		OnSealed: func(transition agents.FailoverTransition) error {
			preparedMu.Lock()
			revision := preparedRevisions[transition.RelayID]
			delete(preparedRevisions, transition.RelayID)
			preparedMu.Unlock()
			if revision == "" {
				return errors.New("reviewed quota relay acceptance has no prepared review revision")
			}
			_, err := continuationrelay.MarkReviewedRelayDelivered(run.RunID, transition.RelayID, revision)
			return err
		},
		OnState: func(transition agents.FailoverTransition) error {
			if len(persistState) > 0 && persistState[0] != nil {
				return persistState[0](transition)
			}
			return nil
		},
		OnUncertain: func(transition agents.FailoverTransition) error {
			return requireContextReview("provider request was written but destination acceptance is unknown", transition.ReviewRevision)
		},
	}
}

func prepareReviewedRelayForRun(run *agents.AgentRun, record continuationrelay.ReviewedRelay,
	transition agents.FailoverTransition, from, to roleRow,
) (*reviewedRelayDispatch, error) {
	if run == nil || record.RunID != run.RunID || record.Status != continuationrelay.ReviewedRelayArmed {
		return nil, requireContextReview("reviewed quota relay is not armed for this run", record.ReviewRevision)
	}
	near := run.NearLimitRoute
	if near == nil || near.RuleRevision != run.LimitRuleRevision || record.LimitRuleRevision != run.LimitRuleRevision ||
		record.SourceSignalRevision != near.SourceSignalRevision || record.DestinationSignalRevision != near.DestinationSignalRevision {
		return nil, requireContextReview("prepared quota evidence changed", record.ReviewRevision)
	}
	if record.Evidence.Plan.Source == nil {
		return nil, requireContextReview("reviewed source identity is unavailable", record.ReviewRevision)
	}
	source, destination := *record.Evidence.Plan.Source, record.Evidence.Plan.Destination
	if identityDispatchName(source) != failoverIdentity(from) || identityDispatchName(destination) != failoverIdentity(to) ||
		identityDispatchName(source) != near.SourceIdentity || identityDispatchName(destination) != near.DestinationIdentity ||
		source.Session.NativeSessionID != transition.SourceSessionID || source.ProjectID != run.Project || destination.ProjectID != run.Project {
		return nil, requireContextReview("quota relay identity changed", record.ReviewRevision)
	}
	acknowledged := record.Evidence.Current.DestinationPrivacy.Acknowledged
	current, err := currentBridgeEvidence(record.Evidence.Plan, record.Evidence.Preview, acknowledged)
	if err != nil {
		return nil, requireContextReview("current Matrix or privacy evidence changed", record.ReviewRevision)
	}
	bridge := record.Evidence
	bridge.Current = current
	resolution := continuationrelay.Resolve(continuationrelay.Request{
		SchemaVersion: continuationrelay.SchemaVersion, RelayID: transition.RelayID,
		Trigger: "quota_exhausted", Declared: true, QuotaWindow: run.QuotaWindow,
		ResetAt: transition.HandbackAfter, LimitRuleRevision: run.LimitRuleRevision,
		Source: source, Destination: destination, ContextPolicy: continuationrelay.PolicyReviewedMatrix,
		Unfinished: true, Bridge: &bridge,
	})
	if resolution.Route.Status != "ready" || resolution.Route.ContextState != continuationrelay.StateReviewed ||
		resolution.Bridge == nil || resolution.Bridge.Payload == "" {
		reason := resolution.Route.ContextReason
		if resolution.Route.Error != nil {
			reason = resolution.Route.Error.Code
		}
		return nil, requireContextReview(reason, record.ReviewRevision)
	}
	// The stored artifact and the freshly revalidated renderer must still name
	// the same payload. This check prevents a mutable source from being accepted
	// merely because the new evidence independently forms a valid bridge.
	if resolution.Bridge.PayloadRevision != record.Reviewed.PayloadRevision {
		return nil, requireContextReview("reviewed payload changed", record.ReviewRevision)
	}
	return &reviewedRelayDispatch{Route: resolution.Route, Bridge: *resolution.Bridge,
		RunID: run.RunID, TurnSequence: contextmanifest.NextSequence(run.RunID),
		ReviewRevision: record.ReviewRevision}, nil
}
