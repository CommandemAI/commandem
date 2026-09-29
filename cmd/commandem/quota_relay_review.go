package main

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
)

// reviewedRelayHooksForRun activates only an explicit transition-review record
// for this durable run. Absence preserves the shipped task-only path. Presence
// with stale or mismatched evidence fails closed before the fallback provider
// starts; it is never silently downgraded to task-only.
func reviewedRelayHooksForRun(run *agents.AgentRun) relayDeliveryHooks {
	var preparedMu sync.Mutex
	preparedRevisions := map[string]string{}
	return relayDeliveryHooks{
		Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
			record, err := continuationrelay.ReadReviewedRelay(run.RunID)
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, fmt.Errorf("read armed context review: %w", err)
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
	}
}

func prepareReviewedRelayForRun(run *agents.AgentRun, record continuationrelay.ReviewedRelay,
	transition agents.FailoverTransition, from, to roleRow,
) (*reviewedRelayDispatch, error) {
	if run == nil || record.RunID != run.RunID || record.Status != continuationrelay.ReviewedRelayArmed {
		return nil, errors.New("reviewed quota relay is not armed for this run")
	}
	near := run.NearLimitRoute
	if near == nil || near.RuleRevision != run.LimitRuleRevision || record.LimitRuleRevision != run.LimitRuleRevision ||
		record.SourceSignalRevision != near.SourceSignalRevision || record.DestinationSignalRevision != near.DestinationSignalRevision {
		return nil, errors.New("context review required: prepared quota evidence changed")
	}
	if record.Evidence.Plan.Source == nil {
		return nil, errors.New("context review required: reviewed source identity is unavailable")
	}
	source, destination := *record.Evidence.Plan.Source, record.Evidence.Plan.Destination
	if identityDispatchName(source) != failoverIdentity(from) || identityDispatchName(destination) != failoverIdentity(to) ||
		identityDispatchName(source) != near.SourceIdentity || identityDispatchName(destination) != near.DestinationIdentity ||
		source.Session.NativeSessionID != transition.SourceSessionID || source.ProjectID != run.Project || destination.ProjectID != run.Project {
		return nil, errors.New("context review required: quota relay identity changed")
	}
	acknowledged := record.Evidence.Current.DestinationPrivacy.Acknowledged
	current, err := currentBridgeEvidence(record.Evidence.Plan, record.Evidence.Preview, acknowledged)
	if err != nil {
		return nil, fmt.Errorf("context review required: current Matrix or privacy evidence changed: %w", err)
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
		return nil, fmt.Errorf("context review required: %s", reason)
	}
	// The stored artifact and the freshly revalidated renderer must still name
	// the same payload. This check prevents a mutable source from being accepted
	// merely because the new evidence independently forms a valid bridge.
	if resolution.Bridge.PayloadRevision != record.Reviewed.PayloadRevision {
		return nil, errors.New("context review required: reviewed payload changed")
	}
	return &reviewedRelayDispatch{Route: resolution.Route, Bridge: *resolution.Bridge,
		RunID: run.RunID, TurnSequence: contextmanifest.NextSequence(run.RunID)}, nil
}
