// Package continuationrelay resolves an explicit context policy when a typed
// provider quota event moves unfinished work to a declared fallback identity.
// It is pure: lifecycle code owns persistence, provider spawn, and delivery.
package continuationrelay

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const SchemaVersion = 1

const (
	PolicyTaskOnly       = "task_only"
	PolicyReviewedMatrix = "reviewed_matrix"
	PolicyStartClean     = "start_clean"

	StateNotTransferred    = "not_transferred"
	StateAwaitingReview    = "awaiting_review"
	StateReviewed          = "reviewed"
	StateDeliveryUncertain = "delivery_uncertain"
	StateDelivered         = "delivered"
	StateNotNeeded         = "not_needed"
)

type BridgeEvidence struct {
	Plan    transitionplan.Plan                  `json:"plan"`
	Preview transitionplan.BridgePreview         `json:"preview"`
	Review  transitionplan.BridgeReview          `json:"review"`
	Current transitionplan.CurrentBridgeEvidence `json:"current"`
}

type Request struct {
	SchemaVersion     int                     `json:"schema_version"`
	RelayID           string                  `json:"relay_id"`
	Trigger           string                  `json:"trigger"`
	Declared          bool                    `json:"declared"`
	QuotaWindow       string                  `json:"quota_window,omitempty"`
	ResetAt           string                  `json:"reset_at,omitempty"`
	LimitRuleRevision string                  `json:"limit_rule_revision"`
	Source            transitionplan.Identity `json:"source"`
	Destination       transitionplan.Identity `json:"destination"`
	ContextPolicy     string                  `json:"context_policy"`
	Unfinished        bool                    `json:"unfinished"`
	Bridge            *BridgeEvidence         `json:"bridge,omitempty"`
}

type Handback struct {
	State       string                  `json:"state"`
	EligibleAt  string                  `json:"eligible_at,omitempty"`
	Destination transitionplan.Identity `json:"destination"`
	Policy      string                  `json:"policy,omitempty"`
}

type Route struct {
	SchemaVersion        int                             `json:"schema_version"`
	RelayID              string                          `json:"relay_id"`
	Status               string                          `json:"status"`
	Trigger              string                          `json:"trigger"`
	Source               transitionplan.Identity         `json:"source"`
	Destination          transitionplan.Identity         `json:"destination"`
	QuotaWindow          string                          `json:"quota_window,omitempty"`
	ResetAt              string                          `json:"reset_at,omitempty"`
	LimitRuleRevision    string                          `json:"limit_rule_revision"`
	ContextPolicy        string                          `json:"context_policy"`
	ContextState         string                          `json:"context_state"`
	ContextReason        string                          `json:"context_reason"`
	TransitionID         string                          `json:"transition_id,omitempty"`
	PlanRevision         string                          `json:"plan_revision,omitempty"`
	PreviewRevision      string                          `json:"preview_revision,omitempty"`
	PayloadRevision      string                          `json:"payload_revision,omitempty"`
	ReviewRevision       string                          `json:"review_revision,omitempty"`
	RequestWrittenAt     string                          `json:"request_written_at,omitempty"`
	ManifestID           string                          `json:"manifest_id,omitempty"`
	DestinationSessionID string                          `json:"destination_session_id,omitempty"`
	Handback             Handback                        `json:"handback"`
	Error                *transitionplan.StructuredError `json:"error,omitempty"`
}

type Resolution struct {
	Route  Route                          `json:"route"`
	Bridge *transitionplan.ReviewedBridge `json:"bridge,omitempty"`
}

func Resolve(request Request) Resolution {
	route := Route{SchemaVersion: SchemaVersion, RelayID: request.RelayID, Status: "blocked",
		Trigger: request.Trigger, Source: request.Source, Destination: request.Destination,
		QuotaWindow: request.QuotaWindow, ResetAt: request.ResetAt,
		LimitRuleRevision: request.LimitRuleRevision, ContextPolicy: request.ContextPolicy,
		Handback: Handback{State: "ineligible"}}
	block := func(code, detail string) Resolution {
		route.Error = &transitionplan.StructuredError{Code: code, Detail: detail, Recoverable: true}
		return Resolution{Route: route}
	}
	if request.SchemaVersion != SchemaVersion || request.RelayID == "" || request.Trigger != "quota_exhausted" {
		return block("relay_request_invalid", "relay schema, identity, or trigger is invalid")
	}
	if !request.Declared || request.LimitRuleRevision == "" {
		return block("relay_not_declared", "quota relay is not authorized by a pinned limit rule")
	}
	if !sourceIdentityComplete(request.Source) || !freshDestinationComplete(request.Destination) {
		return block("relay_identity_invalid", "relay requires an exact source and fresh destination identity")
	}
	if request.Source.ProjectID != request.Destination.ProjectID || request.Source.Workspace != request.Destination.Workspace {
		return block("relay_workspace_changed", "quota relay cannot change project or workspace")
	}
	if request.Source.Provider == request.Destination.Provider && request.Source.Account == request.Destination.Account {
		return block("native_route_preferred", "same-owner transitions must use native resume or the existing model route")
	}
	if request.ResetAt != "" {
		if reset, err := time.Parse(time.RFC3339, request.ResetAt); err != nil || reset.IsZero() {
			return block("relay_reset_invalid", "provider reset time is not valid RFC3339")
		}
	}
	if request.Unfinished && request.ResetAt != "" {
		target := request.Source
		target.Session = transitionplan.SessionIdentity{Kind: "fresh"}
		route.Handback = Handback{State: "eligible_after_reset", EligibleAt: request.ResetAt,
			Destination: target, Policy: PolicyReviewedMatrix}
	}

	switch request.ContextPolicy {
	case PolicyTaskOnly:
		route.Status, route.ContextState, route.ContextReason = "ready", StateNotTransferred, "provider_session_not_portable"
		return Resolution{Route: route}
	case PolicyStartClean:
		route.Status, route.ContextState, route.ContextReason = "ready", StateNotNeeded, "owner_selected_start_clean"
		return Resolution{Route: route}
	case PolicyReviewedMatrix:
		if request.Bridge == nil {
			route.Status, route.ContextState, route.ContextReason = "needs_review", StateAwaitingReview, "bridge_review_missing"
			return Resolution{Route: route}
		}
		if request.Bridge.Plan.Source == nil || !sameRelayIdentity(*request.Bridge.Plan.Source, request.Source) ||
			!sameRelayIdentity(request.Bridge.Plan.Destination, request.Destination) {
			return block("bridge_identity_changed", "reviewed bridge does not bind the exact relay identities")
		}
		reviewed := transitionplan.RenderReviewedBridge(request.Bridge.Plan, request.Bridge.Preview,
			request.Bridge.Review, request.Bridge.Current)
		if reviewed.Status != "ready" {
			route.Status, route.ContextState = "needs_review", StateAwaitingReview
			route.ContextReason = "bridge_evidence_changed"
			if reviewed.Error != nil && strings.Contains(reviewed.Error.Code, "privacy") {
				route.ContextReason = "bridge_privacy_blocked"
			}
			return Resolution{Route: route, Bridge: &reviewed}
		}
		if reviewed.Payload == "" {
			route.ContextPolicy, route.Status, route.ContextState, route.ContextReason =
				PolicyStartClean, "ready", StateNotNeeded, "owner_selected_start_clean"
			return Resolution{Route: route, Bridge: &reviewed}
		}
		route.Status, route.ContextState, route.ContextReason = "ready", StateReviewed, "exact_reviewed_matrix_bridge"
		route.TransitionID = request.Bridge.Plan.TransitionID
		route.PlanRevision = request.Bridge.Plan.PlanRevision
		route.PreviewRevision = request.Bridge.Preview.PreviewRevision
		route.PayloadRevision = reviewed.PayloadRevision
		return Resolution{Route: route, Bridge: &reviewed}
	default:
		return block("relay_policy_invalid", "quota relay context policy is unsupported")
	}
}

func sourceIdentityComplete(identity transitionplan.Identity) bool {
	return identity.ProjectID != "" && identity.Provider != "" && identity.Account != "" &&
		identity.Workspace.Kind != "" && identity.Workspace.ID != "" &&
		identity.Session.Kind == "native" && identity.Session.MatrixNodeID != "" && identity.Session.NativeSessionID != ""
}

func freshDestinationComplete(identity transitionplan.Identity) bool {
	return identity.ProjectID != "" && identity.Provider != "" && identity.Account != "" &&
		identity.Workspace.Kind != "" && identity.Workspace.ID != "" && identity.Session.Kind == "fresh" &&
		identity.Session.MatrixNodeID == "" && identity.Session.NativeSessionID == ""
}

func sameRelayIdentity(a, b transitionplan.Identity) bool {
	return a.ProjectID == b.ProjectID && a.Provider == b.Provider && a.Account == b.Account &&
		a.Workspace == b.Workspace && a.Session == b.Session
}
