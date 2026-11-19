package continuationrelay

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func identities() (transitionplan.Identity, transitionplan.Identity) {
	workspace := transitionplan.Workspace{Kind: "main", ID: "Commandem"}
	source := transitionplan.Identity{ProjectID: "Commandem", Provider: "claude", Account: "work",
		Workspace: workspace, ModelResolution: "observed", EffortResolution: "unknown",
		Session: transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "claude:work:s1", NativeSessionID: "s1"}}
	destination := transitionplan.Identity{ProjectID: "Commandem", Provider: "codex", Account: "backup",
		Workspace: workspace, ModelResolution: "unknown", EffortResolution: "unknown",
		Session: transitionplan.SessionIdentity{Kind: "fresh"}}
	return source, destination
}

func baseRequest() Request {
	source, destination := identities()
	return Request{SchemaVersion: SchemaVersion, RelayID: "relay:test", Trigger: "quota_exhausted",
		Declared: true, QuotaWindow: "five_hour", ResetAt: "2026-09-28T01:00:00Z",
		LimitRuleRevision: "sha256:rule", Source: source, Destination: destination,
		ContextPolicy: PolicyTaskOnly, Unfinished: true}
}

func TestTaskOnlyMakesLossAndHandbackEligibilityDurable(t *testing.T) {
	result := Resolve(baseRequest())
	if result.Route.Status != "ready" || result.Route.ContextState != StateNotTransferred ||
		result.Route.ContextReason != "provider_session_not_portable" ||
		result.Route.Handback.State != "eligible_after_reset" || result.Route.Handback.EligibleAt == "" ||
		result.Route.Handback.Destination.Provider != "claude" || result.Route.Handback.Destination.Session.Kind != "fresh" {
		t.Fatalf("route = %+v", result.Route)
	}
}

func TestRelayRefusesUndeclaredAndCrossWorkspaceSwitches(t *testing.T) {
	request := baseRequest()
	request.Declared = false
	if got := Resolve(request).Route; got.Status != "blocked" || got.Error == nil || got.Error.Code != "relay_not_declared" {
		t.Fatalf("undeclared = %+v", got)
	}
	request = baseRequest()
	request.Destination.Workspace.ID = "Other"
	if got := Resolve(request).Route; got.Status != "blocked" || got.Error == nil || got.Error.Code != "relay_workspace_changed" {
		t.Fatalf("cross workspace = %+v", got)
	}
	request = baseRequest()
	request.Destination.Session = transitionplan.SessionIdentity{Kind: "native", NativeSessionID: "s1"}
	if got := Resolve(request).Route; got.Status != "blocked" || got.Error == nil || got.Error.Code != "relay_identity_invalid" {
		t.Fatalf("native id crossed boundary = %+v", got)
	}
}

func TestRelayWithoutReviewPausesAndUnknownResetCannotPromiseHandback(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy, request.ResetAt = PolicyReviewedMatrix, ""
	result := Resolve(request)
	if result.Route.Status != "needs_review" || result.Route.ContextState != StateAwaitingReview ||
		result.Route.Handback.State != "ineligible" {
		t.Fatalf("route = %+v", result.Route)
	}
}

func TestReviewedMatrixRelayBindsExactPlanAndPayload(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridge := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridge
	result := Resolve(request)
	if result.Route.Status != "ready" || result.Route.ContextState != StateReviewed || result.Bridge == nil ||
		result.Bridge.Payload == "" || result.Route.PayloadRevision != result.Bridge.PayloadRevision ||
		result.Route.TransitionID != bridge.Plan.TransitionID || result.Route.PreviewRevision != bridge.Preview.PreviewRevision {
		t.Fatalf("route=%+v bridge=%+v", result.Route, result.Bridge)
	}

	request.Bridge.Current.MatrixRevision = "sha256:changed"
	stale := Resolve(request)
	if stale.Route.Status != "needs_review" || stale.Route.ContextReason != "bridge_evidence_changed" ||
		stale.Bridge == nil || stale.Bridge.Payload != "" {
		t.Fatalf("stale = %+v bridge=%+v", stale.Route, stale.Bridge)
	}
}

func TestStartCleanReviewCarriesNoPayload(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridge := reviewedBridgeFixture(t, request.Source, request.Destination)
	bridge.Review.SelectedIDs = nil
	bridge.Review.StartClean = true
	request.Bridge = &bridge
	result := Resolve(request)
	if result.Route.Status != "ready" || result.Route.ContextPolicy != PolicyStartClean ||
		result.Route.ContextState != StateNotNeeded || result.Bridge == nil || result.Bridge.Payload != "" {
		t.Fatalf("start clean = %+v bridge=%+v", result.Route, result.Bridge)
	}
}

func reviewedBridgeFixture(t *testing.T, source, destination transitionplan.Identity) BridgeEvidence {
	t.Helper()
	snapshot := transitionplan.Snapshot{Now: time.Date(2026, 9, 27, 20, 0, 0, 0, time.UTC),
		MatrixRevision: "sha256:matrix", MatrixState: "cached", MatrixReason: "cached_snapshot",
		ScorerKind: "deterministic", ScorerVersion: "matrix-deterministic-v1", DeterministicFallback: "matrix-deterministic-v1",
		Capabilities: []transitionplan.Capability{{Provider: destination.Provider, AcceptsBridge: true}},
		Profiles:     []transitionplan.ProviderProfile{{Provider: source.Provider, Account: source.Account}, {Provider: destination.Provider, Account: destination.Account}},
		Projects:     []transitionplan.ProjectRoute{{ProjectID: source.ProjectID, Workspace: source.Workspace}},
		Sessions: []transitionplan.SessionRecord{{MatrixNodeID: source.Session.MatrixNodeID, NativeSessionID: source.Session.NativeSessionID,
			ProjectID: source.ProjectID, Provider: source.Provider, Account: source.Account, Workspace: source.Workspace, Revision: "sha256:source"}},
		Privacy: transitionplan.PrivacyProof{Mode: transitionplan.PrivacyStandard, PreflightRef: "sha256:dest",
			Decision: "allow", Provider: destination.Provider, Account: destination.Account}}
	plan, err := transitionplan.Resolve(transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion,
		TransitionID: "transition:relay", Reason: transitionplan.ReasonAgentChange, Intent: transitionplan.IntentContinue,
		RequestedPolicy: transitionplan.PolicyMatrixBridge, Source: &source, Destination: destination,
		Privacy: transitionplan.Privacy{Mode: transitionplan.PrivacyStandard}, Preference: transitionplan.Preference{FreshPolicy: "offer"},
		Budget: transitionplan.Budget{MaxItems: 1, MaxBytes: 4096, MaxTokens: 1024, MaxItemBytes: 2048}}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	candidate := transitionplan.Candidate{ID: "candidate:source", Kind: "session", Source: source,
		Revision: "sha256:source", State: "eligible", CurrentSource: true, Confidence: "observed",
		Bytes: 100, TokenEstimate: 25, ReasonCodes: []string{"current_source"}}
	plan, err = transitionplan.AttachBridgeCandidates(plan, []transitionplan.Candidate{candidate})
	if err != nil {
		t.Fatal(err)
	}
	candidate = plan.Bridge.Candidates[0]
	privacy := transitionplan.BridgePrivacyProof{OriginProject: source.ProjectID, OriginWorkspace: source.Workspace,
		DestinationProvider: destination.Provider, DestinationAccount: destination.Account, Mode: transitionplan.PrivacyStandard,
		PreflightRef: "sha256:source-privacy", Decision: "allow"}
	preview, err := transitionplan.BuildBridgePreview(plan, []transitionplan.BridgeSource{{Candidate: candidate,
		Title: "Source", VisibleText: "user: continue\nassistant: work in progress", Privacy: privacy}})
	if err != nil {
		t.Fatal(err)
	}
	review := transitionplan.BridgeReview{SchemaVersion: transitionplan.BridgeSchemaVersion,
		TransitionID: plan.TransitionID, PlanRevision: plan.PlanRevision, PreviewRevision: preview.PreviewRevision,
		SelectedIDs: []string{candidate.ID}}
	current := transitionplan.CurrentBridgeEvidence{MatrixRevision: plan.Matrix.Revision,
		Candidates:    map[string]transitionplan.Candidate{candidate.ID: candidate},
		PrivacyProofs: map[string]transitionplan.BridgePrivacyProof{candidate.ID: privacy}, DestinationPrivacy: plan.Privacy}
	return BridgeEvidence{Plan: plan, Preview: preview, Review: review, Current: current}
}
