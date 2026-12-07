package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

type transitionHandbackResult struct {
	SchemaVersion int                             `json:"schema_version"`
	Offer         continuationrelay.HandbackOffer `json:"offer"`
	Plan          transitionplan.Plan             `json:"plan"`
	Preview       transitionplan.BridgePreview    `json:"preview"`
}

func cmdTransitionHandback(cmd *cobra.Command, jsonOut, acknowledged bool) int {
	runID, _ := cmd.Flags().GetString("run")
	result, err := buildTransitionHandback(strings.TrimSpace(runID), time.Now().UTC(), acknowledged)
	if err != nil {
		if jsonOut {
			_ = emitJSON(map[string]any{"schema_version": transitionplan.BridgeSchemaVersion,
				"error": map[string]any{"code": "handback_unavailable", "message": err.Error()}})
		} else {
			fmt.Fprintln(os.Stderr, "commandem: transition handback:", err)
		}
		return 1
	}
	if jsonOut {
		return emitJSON(result)
	}
	fmt.Printf("Handback %s · review %d fallback-work source\n", result.Offer.RelayID, len(result.Preview.Items))
	fmt.Printf("  %s/%s -> fresh %s/%s\n", result.Offer.Source.Provider, result.Offer.Source.Account,
		result.Offer.Destination.Provider, result.Offer.Destination.Account)
	fmt.Println("  Review required; no provider request was sent.")
	return 0
}

func buildTransitionHandback(runID string, observedAt time.Time, acknowledged bool) (transitionHandbackResult, error) {
	if runID == "" {
		return transitionHandbackResult{}, errors.New("--run is required")
	}
	store, err := agents.LoadStore()
	if err != nil {
		return transitionHandbackResult{}, err
	}
	run := store.GetRun(runID)
	if run == nil {
		return transitionHandbackResult{}, errors.New("run does not exist")
	}
	if run.Phase == agents.Done {
		return transitionHandbackResult{}, errors.New("fallback work is complete; handback is not needed")
	}
	if run.Phase == agents.Running || run.Phase == agents.Planning || run.Phase == agents.Executing {
		return transitionHandbackResult{}, errors.New("fallback is between stable turn boundaries")
	}
	var forward agents.FailoverTransition
	for i := len(run.FailoverHistory) - 1; i >= 0; i-- {
		if run.FailoverHistory[i].ContextState == continuationrelay.StateDelivered && run.FailoverHistory[i].RelayID != "" {
			forward = run.FailoverHistory[i]
			break
		}
	}
	if forward.RelayID == "" {
		return transitionHandbackResult{}, errors.New("run has no delivered reviewed quota relay")
	}
	delivery, err := continuationrelay.ReadDelivery(forward.RelayID)
	if err != nil {
		return transitionHandbackResult{}, errors.New("forward delivery evidence is unavailable")
	}
	forwardReview, err := continuationrelay.ReadReviewedRelay(run.RunID)
	if err != nil || forwardReview.Status != continuationrelay.ReviewedRelayDelivered ||
		forwardReview.DeliveredRelayID != forward.RelayID {
		return transitionHandbackResult{}, errors.New("forward reviewed transition evidence is unavailable")
	}
	configs, err := registry.Load()
	if err != nil {
		return transitionHandbackResult{}, err
	}
	idx := loadMatrixIndex(matrixIndexPath())
	ensureMatrixFresh(matrixOriginBridge, idx, configs, matrixFreshBudget)
	if !idx.present || idx.Projection == nil || !idx.Projection.IndexUpdatedAt.Equal(idx.UpdatedAt) {
		return transitionHandbackResult{}, errors.New("Matrix must be refreshed before offering handback")
	}
	source := delivery.Route.Destination
	source.Session = transitionplan.SessionIdentity{Kind: "native",
		MatrixNodeID:    sessiongraph.MatrixNodeID(source.Provider, source.Account, delivery.Route.DestinationSessionID),
		NativeSessionID: delivery.Route.DestinationSessionID}
	entry, unique := exactBridgeEntry(bridgeEntriesByNode(idx, configs)[source.Session.MatrixNodeID], source, "", configs)
	if !unique {
		return transitionHandbackResult{}, errors.New("delivered fallback session is missing or ambiguous in Matrix")
	}
	revision, err := matrixDigest(entry.Path)
	if err != nil || revision != entry.Digest {
		return transitionHandbackResult{}, errors.New("fallback transcript changed after Matrix indexing; refresh Matrix")
	}
	visible, workTurns, workRevision, err := bridgeHandbackVisibleText(entry)
	if err != nil {
		return transitionHandbackResult{}, err
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		return transitionHandbackResult{}, errors.New("handback limit settings are unavailable")
	}
	projectLimits := support.LimitsConfig{}
	if manifest, manifestErr := registry.LoadManifest(entry.CWD); manifestErr == nil {
		projectLimits = manifest.Limits
	}
	rule, err := limitpolicy.Resolve(prefs.Limits, projectLimits, limitpolicy.Session{})
	if err != nil || rule.Revision != run.LimitRuleRevision {
		return transitionHandbackResult{}, errors.New("handback limit rule changed since the quota relay")
	}
	original := delivery.Route.Source
	originalRole, err := bindStoredDispatchAccount(roleRow{Agent: original.Provider, Account: original.Account,
		Model: original.RequestedModel, Effort: original.RequestedEffort}, original.Account)
	if err != nil {
		return transitionHandbackResult{}, errors.New("original provider account is unavailable")
	}
	readCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	resetSignal := liveQuotaSignals.read(readCtx, originalRole, observedAt, rule.HandbackSignalAge())
	resetAt, _ := time.Parse(time.RFC3339, delivery.Route.Handback.EligibleAt)
	reset := limitpolicy.EvaluateHandback(rule, failoverIdentity(originalRole), run.QuotaWindow, resetAt, resetSignal, observedAt)
	if reset.State != "offer" {
		return transitionHandbackResult{}, errors.New("handback reset is unproven: " + reset.Reason)
	}
	offer, err := continuationrelay.NewHandbackOffer(delivery, run.RunID, source, revision, workRevision, workTurns, reset)
	if err != nil {
		return transitionHandbackResult{}, err
	}
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, Reason: "agent_change", Intent: "continue",
		RequestedPolicy: transitionplan.PolicyMatrixBridge, Source: &source, Destination: offer.Destination,
		Privacy: transitionplan.Privacy{Mode: forwardReview.Evidence.Plan.Privacy.Mode},
		Budget:  forwardReview.Evidence.Plan.Bridge.Delivery.Budget}
	id, err := newTransitionID()
	if err != nil {
		return transitionHandbackResult{}, err
	}
	request.TransitionID = id
	snapshot, err := transitionSnapshot(request, acknowledged)
	if err != nil {
		return transitionHandbackResult{}, err
	}
	plan, err := transitionplan.Resolve(request, snapshot)
	if err != nil || plan.Status != "needs_review" || plan.Policy != transitionplan.PolicyMatrixBridge {
		if err != nil {
			return transitionHandbackResult{}, err
		}
		return transitionHandbackResult{}, errors.New("fresh reverse Matrix transition is unavailable")
	}
	candidate := bridgeCandidate(source, entry, "handoff", true, nil, "deterministic",
		[]string{"handback_unseen_work", "after_forward_delivery"})
	candidate.EvidenceID = handbackEvidencePrefix + delivery.RelayID
	plan, err = transitionplan.AttachBridgeCandidates(plan, []transitionplan.Candidate{candidate})
	if err != nil {
		return transitionHandbackResult{}, err
	}
	proof, err := bridgePrivacyProof(plan, source, entry.CWD, visible, acknowledged)
	if err != nil {
		return transitionHandbackResult{}, err
	}
	preview, err := transitionplan.BuildBridgePreview(plan, []transitionplan.BridgeSource{{Candidate: candidate,
		Title: "Fallback work since quota relay", VisibleText: visible, Privacy: proof}})
	if err != nil {
		return transitionHandbackResult{}, err
	}
	offer, err = continuationrelay.BindHandbackPreview(offer, plan, preview)
	if err != nil {
		return transitionHandbackResult{}, err
	}
	if _, err := continuationrelay.WriteHandbackOffer(offer); err != nil {
		return transitionHandbackResult{}, err
	}
	return transitionHandbackResult{SchemaVersion: transitionplan.BridgeSchemaVersion, Offer: offer, Plan: plan, Preview: preview}, nil
}
