// Package transitionplan resolves a provider-neutral conversation transition
// before a client mutates pane or provider state. Resolve is pure: registry,
// provider capability, and Matrix evidence enter through Snapshot.
package transitionplan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

const (
	SchemaVersion = 1

	ReasonModelChange     = "model_change"
	ReasonEffortChange    = "effort_change"
	ReasonAgentChange     = "agent_change"
	ReasonAccountChange   = "account_change"
	ReasonProjectChange   = "project_change"
	ReasonLoadoutChange   = "loadout_change"
	ReasonExplicitHandoff = "explicit_handoff"
	ReasonRecovery        = "recovery"
	ReasonFreshChat       = "fresh_chat"

	IntentBrowse   = "browse"
	IntentContinue = "continue"

	PolicyAuto            = "auto"
	PolicyNativeResume    = "native_resume"
	PolicyMatrixBridge    = "matrix_bridge"
	PolicyEditableHandoff = "editable_handoff"
	PolicyStartClean      = "start_clean"

	PrivacyStandard  = "standard"
	PrivacyIncognito = "incognito"
	PrivacyStrict    = "strict"

	DefaultMaxItems     = 8
	DefaultMaxBytes     = 12_000
	DefaultMaxTokens    = 3_000
	DefaultMaxItemBytes = 4_096
)

type Workspace struct {
	Kind           string `json:"kind"`
	ID             string `json:"id"`
	WorkbenchAgent string `json:"workbench_agent,omitempty"`
}

type SessionIdentity struct {
	Kind            string `json:"kind"`
	MatrixNodeID    string `json:"matrix_node_id,omitempty"`
	NativeSessionID string `json:"native_session_id,omitempty"`
}

type Identity struct {
	ProjectID        string          `json:"project_id"`
	Provider         string          `json:"provider"`
	Account          string          `json:"account"`
	Workspace        Workspace       `json:"workspace"`
	RequestedModel   string          `json:"requested_model,omitempty"`
	ResolvedModel    string          `json:"resolved_model,omitempty"`
	ModelResolution  string          `json:"model_resolution"`
	RequestedEffort  string          `json:"requested_effort,omitempty"`
	ResolvedEffort   string          `json:"resolved_effort,omitempty"`
	EffortResolution string          `json:"effort_resolution"`
	Session          SessionIdentity `json:"session"`
	LoadoutID        string          `json:"loadout_id,omitempty"`
	PaneID           string          `json:"pane_id,omitempty"`
}

type Privacy struct {
	Mode         string `json:"mode"`
	PreflightRef string `json:"preflight_ref,omitempty"`
	Decision     string `json:"decision,omitempty"`
}

type Preference struct {
	FreshPolicy string `json:"fresh_policy,omitempty"`
}

type Budget struct {
	MaxItems     int `json:"max_items"`
	MaxBytes     int `json:"max_bytes"`
	MaxTokens    int `json:"max_tokens"`
	MaxItemBytes int `json:"max_item_bytes"`
}

type Handoff struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Reviewed bool   `json:"reviewed"`
}

type Request struct {
	SchemaVersion   int        `json:"schema_version"`
	TransitionID    string     `json:"transition_id,omitempty"`
	RequestedAt     time.Time  `json:"requested_at,omitempty"`
	Reason          string     `json:"reason"`
	Intent          string     `json:"intent"`
	RequestedPolicy string     `json:"requested_policy"`
	Source          *Identity  `json:"source,omitempty"`
	Destination     Identity   `json:"destination"`
	Privacy         Privacy    `json:"privacy"`
	Preference      Preference `json:"preference,omitempty"`
	Budget          Budget     `json:"budget"`
	Handoff         *Handoff   `json:"handoff,omitempty"`
}

// MarshalJSON omits RequestedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (r Request) MarshalJSON() ([]byte, error) {
	type wire Request
	return json.Marshal(struct {
		wire
		RequestedAt *time.Time `json:"requested_at,omitempty"`
	}{
		wire:        wire(r),
		RequestedAt: wiretime.Ptr(r.RequestedAt),
	})
}

type Capability struct {
	Provider           string `json:"provider"`
	SelectModel        bool   `json:"select_model"`
	SelectEffort       bool   `json:"select_effort"`
	NativeResume       bool   `json:"native_resume"`
	ResumeModelChange  bool   `json:"resume_model_change"`
	ResumeEffortChange bool   `json:"resume_effort_change"`
	AcceptsBridge      bool   `json:"accepts_bridge"`
	EphemeralRetention bool   `json:"ephemeral_retention"`
}

type SessionRecord struct {
	MatrixNodeID    string    `json:"matrix_node_id"`
	NativeSessionID string    `json:"native_session_id"`
	ProjectID       string    `json:"project_id"`
	Provider        string    `json:"provider"`
	Account         string    `json:"account"`
	Workspace       Workspace `json:"workspace"`
	Revision        string    `json:"revision,omitempty"`
	Bytes           int64     `json:"bytes,omitempty"`
	LastActivity    time.Time `json:"last_activity,omitempty"`
	Tombstoned      bool      `json:"tombstoned,omitempty"`
}

// MarshalJSON omits LastActivity when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (s SessionRecord) MarshalJSON() ([]byte, error) {
	type wire SessionRecord
	return json.Marshal(struct {
		wire
		LastActivity *time.Time `json:"last_activity,omitempty"`
	}{
		wire:         wire(s),
		LastActivity: wiretime.Ptr(s.LastActivity),
	})
}

type ProjectRoute struct {
	ProjectID string    `json:"project_id"`
	Workspace Workspace `json:"workspace"`
}

type ProviderProfile struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
}

type PrivacyProof struct {
	Mode         string `json:"mode"`
	PreflightRef string `json:"preflight_ref"`
	Decision     string `json:"decision"`
	Provider     string `json:"provider"`
	Account      string `json:"account"`
	Acknowledged bool   `json:"acknowledged,omitempty"`
}

type Snapshot struct {
	Now                   time.Time                                    `json:"now"`
	MatrixRevision        string                                       `json:"matrix_revision,omitempty"`
	MatrixState           string                                       `json:"matrix_state,omitempty"`
	MatrixReason          string                                       `json:"matrix_reason,omitempty"`
	MatrixUpdatedAt       time.Time                                    `json:"matrix_updated_at,omitempty"`
	MatrixAgeSeconds      int64                                        `json:"matrix_age_seconds,omitempty"`
	MatrixMissingRoots    []string                                     `json:"matrix_missing_roots,omitempty"`
	ScorerKind            string                                       `json:"scorer_kind,omitempty"`
	ScorerVersion         string                                       `json:"scorer_version,omitempty"`
	DeterministicFallback string                                       `json:"deterministic_fallback,omitempty"`
	SimilarityObservation *contextmanifest.MatrixSimilarityObservation `json:"similarity_observation,omitempty"`
	Capabilities          []Capability                                 `json:"capabilities"`
	Profiles              []ProviderProfile                            `json:"profiles"`
	Projects              []ProjectRoute                               `json:"projects"`
	Sessions              []SessionRecord                              `json:"sessions"`
	Privacy               PrivacyProof                                 `json:"privacy"`
}

// MarshalJSON omits MatrixUpdatedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (s Snapshot) MarshalJSON() ([]byte, error) {
	type wire Snapshot
	return json.Marshal(struct {
		wire
		MatrixUpdatedAt *time.Time `json:"matrix_updated_at,omitempty"`
	}{
		wire:            wire(s),
		MatrixUpdatedAt: wiretime.Ptr(s.MatrixUpdatedAt),
	})
}

type Candidate struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"`
	Source          Identity  `json:"source"`
	EvidenceID      string    `json:"evidence_id,omitempty"`
	Revision        string    `json:"revision,omitempty"`
	State           string    `json:"state"`
	CurrentSource   bool      `json:"current_source,omitempty"`
	Rank            int       `json:"rank,omitempty"`
	Score           *float64  `json:"score,omitempty"`
	ScoreSource     string    `json:"score_source,omitempty"`
	Confidence      string    `json:"confidence"`
	LastActivity    time.Time `json:"last_activity,omitempty"`
	AgeBucket       string    `json:"age_bucket,omitempty"`
	Bytes           int       `json:"bytes,omitempty"`
	TokenEstimate   int       `json:"token_estimate,omitempty"`
	ReasonCodes     []string  `json:"reason_codes"`
	ExclusionReason string    `json:"exclusion_reason,omitempty"`
	Ref             string    `json:"ref,omitempty"`
}

// MarshalJSON omits LastActivity when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (c Candidate) MarshalJSON() ([]byte, error) {
	type wire Candidate
	return json.Marshal(struct {
		wire
		LastActivity *time.Time `json:"last_activity,omitempty"`
	}{
		wire:         wire(c),
		LastActivity: wiretime.Ptr(c.LastActivity),
	})
}

type StructuredError struct {
	Field       string `json:"field,omitempty"`
	Code        string `json:"code"`
	Detail      string `json:"detail"`
	Recoverable bool   `json:"recoverable"`
}

type Decision struct {
	Basis        string   `json:"basis"`
	ReasonCodes  []string `json:"reason_codes"`
	Confidence   string   `json:"confidence"`
	FallbackFrom string   `json:"fallback_from,omitempty"`
}

type NativeResume struct {
	Eligible              bool   `json:"eligible"`
	TargetNativeSessionID string `json:"target_native_session_id,omitempty"`
	TargetMatrixNodeID    string `json:"target_matrix_node_id,omitempty"`
	Reason                string `json:"reason,omitempty"`
}

type Delivery struct {
	Budget
	Retention string `json:"retention"`
}

type Bridge struct {
	Delivery                   Delivery    `json:"delivery"`
	RequiresSourceRevalidation bool        `json:"requires_source_revalidation"`
	Candidates                 []Candidate `json:"candidates"`
}

type MatrixState struct {
	Revision              string                                       `json:"revision,omitempty"`
	State                 string                                       `json:"state,omitempty"`
	Reason                string                                       `json:"reason,omitempty"`
	UpdatedAt             time.Time                                    `json:"updated_at,omitempty"`
	AgeSeconds            int64                                        `json:"age_seconds,omitempty"`
	MissingRoots          []string                                     `json:"missing_roots,omitempty"`
	ScorerKind            string                                       `json:"scorer_kind"`
	ScorerVersion         string                                       `json:"scorer_version"`
	FallbackVersion       string                                       `json:"fallback_version"`
	SimilarityObservation *contextmanifest.MatrixSimilarityObservation `json:"similarity_observation,omitempty"`
}

// MarshalJSON omits UpdatedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (m MatrixState) MarshalJSON() ([]byte, error) {
	type wire MatrixState
	return json.Marshal(struct {
		wire
		UpdatedAt *time.Time `json:"updated_at,omitempty"`
	}{
		wire:      wire(m),
		UpdatedAt: wiretime.Ptr(m.UpdatedAt),
	})
}

type Validation struct {
	MustMatchMatrixRevision string   `json:"must_match_matrix_revision,omitempty"`
	SourceRevisions         []string `json:"source_revisions"`
	DestinationProfile      string   `json:"destination_profile"`
	WorkspaceID             string   `json:"workspace_id"`
}

type Plan struct {
	SchemaVersion  int               `json:"schema_version"`
	TransitionID   string            `json:"transition_id"`
	PlanRevision   string            `json:"plan_revision"`
	CreatedAt      time.Time         `json:"created_at"`
	Status         string            `json:"status"`
	Reason         string            `json:"reason"`
	Intent         string            `json:"intent"`
	Source         *Identity         `json:"source,omitempty"`
	Destination    Identity          `json:"destination"`
	Policy         string            `json:"policy"`
	Decision       Decision          `json:"decision"`
	NativeResume   NativeResume      `json:"native_resume"`
	Bridge         Bridge            `json:"bridge"`
	Handoff        *Handoff          `json:"handoff,omitempty"`
	Matrix         MatrixState       `json:"matrix"`
	Privacy        PrivacyProof      `json:"privacy"`
	RequiresReview bool              `json:"requires_review"`
	Warnings       []string          `json:"warnings"`
	Errors         []StructuredError `json:"errors"`
	Validation     Validation        `json:"validation"`
}

type ValidationError struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string { return e.Message }

func invalid(code, field, format string, args ...any) error {
	return &ValidationError{Code: code, Field: field, Message: fmt.Sprintf(format, args...)}
}

// Resolve validates request shape and returns a ready, needs-review, or blocked
// plan. A blocked plan is a valid product result; malformed input returns error.
func Resolve(request Request, snapshot Snapshot) (Plan, error) {
	req := normalizeRequest(request)
	snap := normalizeSnapshot(snapshot)
	req = canonicalizeRequestProfiles(req, snap)
	if err := validateRequest(req); err != nil {
		return Plan{}, err
	}
	route, routeCode := exactProjectRoute(req.Destination, snap.Projects)
	if route != nil {
		req.Destination.Workspace = route.Workspace
	}
	plan := basePlan(req, snap)
	if route == nil {
		code := "project_not_registered"
		if req.Destination.Workspace.Kind == "workbench" {
			code = "workbench_resume_unverified"
		}
		if routeCode != "" {
			code = routeCode
		}
		block(&plan, code, "/destination/workspace", "destination project and workspace route are not registered", true)
		return finish(plan), nil
	}
	capability, ok := capabilityFor(snap, req.Destination.Provider)
	if !ok {
		block(&plan, "provider_unsupported", "/destination/provider", "destination provider has no transition capability contract", true)
		return finish(plan), nil
	}
	if !profileKnown(snap, req.Destination.Provider, req.Destination.Account) {
		block(&plan, "profile_not_found", "/destination/account", "destination provider Profile is not configured", true)
		return finish(plan), nil
	}
	if req.Destination.RequestedModel != "" && req.Destination.RequestedModel != "default" && !capability.SelectModel {
		block(&plan, "provider_unsupported", "/destination/requested_model", "destination provider does not support model selection", true)
		return finish(plan), nil
	}
	if req.Destination.RequestedEffort != "" && req.Destination.RequestedEffort != "default" && !capability.SelectEffort {
		block(&plan, "effort_unsupported", "/destination/requested_effort", "destination provider does not support effort selection", true)
		return finish(plan), nil
	}
	if snap.Privacy.Mode != req.Privacy.Mode || snap.Privacy.Provider != req.Destination.Provider || snap.Privacy.Account != req.Destination.Account || snap.Privacy.PreflightRef == "" {
		block(&plan, "privacy_ack_required", "/privacy", "transition lacks an authoritative privacy preflight for the exact destination", true)
		return finish(plan), nil
	}
	if snap.Privacy.Decision == "block" || snap.Privacy.Decision == "reroute" {
		block(&plan, "privacy_blocked", "/privacy/decision", "privacy preflight blocked this transition", true)
		return finish(plan), nil
	}
	if (snap.Privacy.Decision == "require_ack" || snap.Privacy.Decision == "require_acknowledgement") && !snap.Privacy.Acknowledged {
		block(&plan, "privacy_ack_required", "/privacy/decision", "privacy preflight requires acknowledgement", true)
		return finish(plan), nil
	}
	if (req.Privacy.Mode == PrivacyIncognito || req.Privacy.Mode == PrivacyStrict) && !capability.EphemeralRetention {
		block(&plan, "privacy_provider_unsupported", "/destination/provider", "destination provider has no verified ephemeral retention mode", true)
		return finish(plan), nil
	}

	policy, decision := choosePolicy(req)
	plan.Policy, plan.Decision = policy, decision
	if req.Privacy.Mode != PrivacyStandard && policy == PolicyNativeResume {
		block(&plan, "native_resume_unsupported", "/requested_policy", "private transitions must start a fresh destination session", true)
		return finish(plan), nil
	}
	switch policy {
	case PolicyStartClean:
		makeFresh(&plan)
		plan.Status = "ready"
		if containsString(plan.Decision.ReasonCodes, "matrix_bridge_offer") {
			plan.Warnings = append(plan.Warnings, "matrix_bridge_available")
		}
	case PolicyNativeResume:
		resolveNative(&plan, req, snap, capability)
	case PolicyMatrixBridge:
		resolveBridge(&plan, req, snap, capability)
	case PolicyEditableHandoff:
		resolveHandoff(&plan, req, snap, capability)
	}
	return finish(plan), nil
}

func normalizeRequest(req Request) Request {
	if req.SchemaVersion == 0 {
		req.SchemaVersion = SchemaVersion
	}
	req.Reason = lower(req.Reason)
	req.Intent = lower(req.Intent)
	req.RequestedPolicy = lower(req.RequestedPolicy)
	req.Privacy.Mode = lower(req.Privacy.Mode)
	// Privacy outcome is authoritative snapshot evidence, never a caller claim.
	req.Privacy.PreflightRef = ""
	req.Privacy.Decision = ""
	req.Preference.FreshPolicy = lower(req.Preference.FreshPolicy)
	if req.Intent == "" {
		req.Intent = IntentBrowse
	}
	if req.RequestedPolicy == "" {
		req.RequestedPolicy = PolicyAuto
	}
	if req.Privacy.Mode == "" || req.Privacy.Mode == "normal" {
		req.Privacy.Mode = PrivacyStandard
	}
	if req.Preference.FreshPolicy == "" {
		req.Preference.FreshPolicy = "offer"
	}
	if req.Budget.MaxItems == 0 {
		req.Budget.MaxItems = DefaultMaxItems
	}
	if req.Budget.MaxBytes == 0 {
		req.Budget.MaxBytes = DefaultMaxBytes
	}
	if req.Budget.MaxTokens == 0 {
		req.Budget.MaxTokens = DefaultMaxTokens
	}
	if req.Budget.MaxItemBytes == 0 {
		req.Budget.MaxItemBytes = DefaultMaxItemBytes
	}
	if req.Source != nil {
		normalized := normalizeIdentity(*req.Source)
		req.Source = &normalized
	}
	req.Destination = normalizeIdentity(req.Destination)
	if req.Reason == ReasonExplicitHandoff {
		req.Intent = IntentContinue
	}
	return req
}

func normalizeIdentity(id Identity) Identity {
	id.ProjectID = strings.TrimSpace(id.ProjectID)
	id.Provider = canonicalProviderID(id.Provider)
	id.Account = strings.TrimSpace(id.Account)
	if id.Account == "" && id.Provider != "" {
		id.Account = "default"
	}
	id.Workspace.Kind = lower(id.Workspace.Kind)
	id.Workspace.ID = strings.TrimSpace(id.Workspace.ID)
	id.Workspace.WorkbenchAgent = strings.TrimSpace(id.Workspace.WorkbenchAgent)
	if id.Workspace.Kind == "" {
		id.Workspace.Kind = "main"
	}
	if id.Workspace.ID == "" {
		id.Workspace.ID = id.ProjectID
	}
	id.RequestedModel = strings.TrimSpace(id.RequestedModel)
	id.RequestedEffort = strings.TrimSpace(id.RequestedEffort)
	// Only a later provider session event can prove resolved values. A request
	// may select a value, but may not promote caller-supplied resolution truth.
	id.ResolvedModel = ""
	id.ResolvedEffort = ""
	id.ModelResolution = "provider_default_unknown"
	if id.RequestedModel != "" && id.RequestedModel != "default" {
		id.ModelResolution = "explicit"
	}
	id.EffortResolution = "provider_default_unknown"
	if id.RequestedEffort != "" && id.RequestedEffort != "default" {
		id.EffortResolution = "explicit"
	}
	id.Session.Kind = lower(id.Session.Kind)
	id.Session.MatrixNodeID = strings.TrimSpace(id.Session.MatrixNodeID)
	id.Session.NativeSessionID = strings.TrimSpace(id.Session.NativeSessionID)
	id.LoadoutID = strings.TrimSpace(id.LoadoutID)
	id.PaneID = strings.TrimSpace(id.PaneID)
	if id.Session.Kind == "" {
		if id.Session.NativeSessionID == "" {
			id.Session.Kind = "fresh"
		} else {
			id.Session.Kind = "native"
		}
	}
	return id
}

func normalizeSnapshot(s Snapshot) Snapshot {
	if s.Now.IsZero() {
		s.Now = time.Unix(0, 0).UTC()
	}
	if s.ScorerKind == "" {
		s.ScorerKind = "deterministic"
	}
	if s.ScorerVersion == "" {
		s.ScorerVersion = "matrix-transition-v1"
	}
	if s.DeterministicFallback == "" {
		s.DeterministicFallback = "matrix-deterministic-v1"
	}
	for i := range s.Capabilities {
		s.Capabilities[i].Provider = canonicalProviderID(s.Capabilities[i].Provider)
	}
	for i := range s.Profiles {
		s.Profiles[i].Provider = canonicalProviderID(s.Profiles[i].Provider)
		s.Profiles[i].Account = strings.TrimSpace(s.Profiles[i].Account)
	}
	for i := range s.Sessions {
		s.Sessions[i].Provider = canonicalProviderID(s.Sessions[i].Provider)
		s.Sessions[i].Account = strings.TrimSpace(s.Sessions[i].Account)
		s.Sessions[i].ProjectID = strings.TrimSpace(s.Sessions[i].ProjectID)
		s.Sessions[i].Workspace.Kind = lower(s.Sessions[i].Workspace.Kind)
		s.Sessions[i].Workspace.ID = strings.TrimSpace(s.Sessions[i].Workspace.ID)
		if s.Sessions[i].Account == "" {
			s.Sessions[i].Account = "default"
		}
	}
	for i := range s.Projects {
		s.Projects[i].ProjectID = strings.TrimSpace(s.Projects[i].ProjectID)
		s.Projects[i].Workspace.Kind = lower(s.Projects[i].Workspace.Kind)
		s.Projects[i].Workspace.ID = strings.TrimSpace(s.Projects[i].Workspace.ID)
	}
	s.Privacy.Mode = lower(s.Privacy.Mode)
	s.Privacy.Decision = lower(s.Privacy.Decision)
	s.Privacy.Provider = canonicalProviderID(s.Privacy.Provider)
	s.Privacy.Account = strings.TrimSpace(s.Privacy.Account)
	return s
}

func validateRequest(req Request) error {
	if req.SchemaVersion != SchemaVersion {
		return invalid("unsupported_schema", "/schema_version", "transition schema is unsupported")
	}
	if strings.TrimSpace(req.TransitionID) == "" {
		return invalid("invalid_identity", "/transition_id", "transition_id is required")
	}
	if err := validateOpaqueID("/transition_id", req.TransitionID, 96, false); err != nil {
		return err
	}
	if !strings.HasPrefix(req.TransitionID, "transition:") {
		return invalid("invalid_identity", "/transition_id", "transition_id has an unsupported format")
	}
	if req.Destination.ProjectID == "" || req.Destination.Provider == "" {
		return invalid("invalid_identity", "/destination", "destination project and provider are required")
	}
	if err := validateIdentity("/destination", req.Destination); err != nil {
		return err
	}
	if req.Source != nil {
		if err := validateIdentity("/source", *req.Source); err != nil {
			return err
		}
	}
	if !oneOf(req.Destination.Workspace.Kind, "main", "workbench") {
		return invalid("invalid_identity", "/destination/workspace/kind", "workspace kind must be main or workbench")
	}
	if !oneOf(req.Reason, ReasonModelChange, ReasonEffortChange, ReasonAgentChange, ReasonAccountChange, ReasonProjectChange, ReasonLoadoutChange, ReasonExplicitHandoff, ReasonRecovery, ReasonFreshChat) {
		return invalid("invalid_enum", "/reason", "transition reason is unsupported")
	}
	if !oneOf(req.Intent, IntentBrowse, IntentContinue) {
		return invalid("invalid_enum", "/intent", "transition intent is unsupported")
	}
	if !oneOf(req.RequestedPolicy, PolicyAuto, PolicyNativeResume, PolicyMatrixBridge, PolicyEditableHandoff, PolicyStartClean) {
		return invalid("invalid_enum", "/requested_policy", "transition policy is unsupported")
	}
	if !oneOf(req.Privacy.Mode, PrivacyStandard, PrivacyIncognito, PrivacyStrict) {
		return invalid("invalid_enum", "/privacy/mode", "privacy mode is unsupported")
	}
	if !oneOf(req.Preference.FreshPolicy, "offer", PolicyMatrixBridge, PolicyStartClean) {
		return invalid("invalid_enum", "/preference/fresh_policy", "fresh_policy must be offer, matrix_bridge, or start_clean")
	}
	if req.Budget.MaxItems < 1 || req.Budget.MaxItems > DefaultMaxItems || req.Budget.MaxBytes < 1 || req.Budget.MaxBytes > DefaultMaxBytes || req.Budget.MaxTokens < 1 || req.Budget.MaxTokens > DefaultMaxTokens || req.Budget.MaxItemBytes < 1 || req.Budget.MaxItemBytes > DefaultMaxItemBytes || req.Budget.MaxItemBytes > req.Budget.MaxBytes {
		return invalid("budget_invalid", "/budget", "budget may lower but not exceed the 8 item / 12000 byte / 3000 token / 4096 item-byte ceiling")
	}
	if req.Handoff != nil {
		if err := validateOpaqueID("/handoff/id", req.Handoff.ID, 128, false); err != nil {
			return err
		}
		if err := validateOpaqueID("/handoff/revision", req.Handoff.Revision, 128, false); err != nil {
			return err
		}
	}
	return nil
}

func basePlan(req Request, s Snapshot) Plan {
	retention := "durable"
	if req.Privacy.Mode != PrivacyStandard {
		retention = "ephemeral"
	}
	return Plan{
		SchemaVersion: SchemaVersion, TransitionID: req.TransitionID, CreatedAt: s.Now,
		Status: "blocked", Reason: req.Reason, Intent: req.Intent, Source: req.Source,
		Destination: req.Destination, Policy: PolicyStartClean,
		Decision: Decision{Basis: "safe_fallback", ReasonCodes: []string{}, Confidence: "unknown"},
		Bridge:   Bridge{Delivery: Delivery{Budget: req.Budget, Retention: retention}, Candidates: []Candidate{}},
		Handoff:  req.Handoff,
		Matrix:   MatrixState{Revision: s.MatrixRevision, State: s.MatrixState, Reason: s.MatrixReason, UpdatedAt: s.MatrixUpdatedAt, AgeSeconds: s.MatrixAgeSeconds, MissingRoots: s.MatrixMissingRoots, ScorerKind: s.ScorerKind, ScorerVersion: s.ScorerVersion, FallbackVersion: s.DeterministicFallback, SimilarityObservation: contextmanifest.NormalizeMatrixSimilarityObservation(s.SimilarityObservation)},
		Privacy:  s.Privacy,
		Warnings: []string{}, Errors: []StructuredError{},
		Validation: Validation{MustMatchMatrixRevision: s.MatrixRevision, SourceRevisions: []string{}, DestinationProfile: req.Destination.Account, WorkspaceID: req.Destination.Workspace.ID},
	}
}

func choosePolicy(req Request) (string, Decision) {
	if req.RequestedPolicy != PolicyAuto {
		return req.RequestedPolicy, Decision{Basis: "user_explicit", ReasonCodes: []string{"explicit_policy"}, Confidence: "observed"}
	}
	if req.Privacy.Mode != PrivacyStandard || req.Reason == ReasonFreshChat {
		return PolicyStartClean, Decision{Basis: "safe_fallback", ReasonCodes: []string{"fresh_destination"}, Confidence: "observed"}
	}
	switch req.Reason {
	case ReasonExplicitHandoff:
		return PolicyEditableHandoff, Decision{Basis: "user_explicit", ReasonCodes: []string{"explicit_handoff"}, Confidence: "observed"}
	case ReasonModelChange, ReasonEffortChange, ReasonLoadoutChange, ReasonRecovery:
		return PolicyNativeResume, Decision{Basis: "exact_identity", ReasonCodes: []string{"same_owner_change"}, Confidence: "observed"}
	case ReasonProjectChange:
		if req.Intent == IntentContinue {
			return PolicyMatrixBridge, Decision{Basis: "user_explicit", ReasonCodes: []string{"cross_project_continue"}, Confidence: "observed"}
		}
		if req.Destination.Session.NativeSessionID != "" {
			return PolicyNativeResume, Decision{Basis: "restored_destination", ReasonCodes: []string{"project_browse_restore"}, Confidence: "observed"}
		}
	case ReasonAgentChange, ReasonAccountChange:
		if req.Intent == IntentContinue {
			return PolicyMatrixBridge, Decision{Basis: "user_explicit", ReasonCodes: []string{"owner_change_continue"}, Confidence: "observed"}
		}
		if req.Preference.FreshPolicy == PolicyMatrixBridge {
			return PolicyMatrixBridge, Decision{Basis: "saved_preference", ReasonCodes: []string{"saved_matrix_bridge"}, Confidence: "observed"}
		}
		if req.Preference.FreshPolicy == "offer" {
			return PolicyStartClean, Decision{Basis: "safe_fallback", ReasonCodes: []string{"matrix_bridge_offer"}, Confidence: "observed"}
		}
	}
	return PolicyStartClean, Decision{Basis: "safe_fallback", ReasonCodes: []string{"ordinary_switch_no_context"}, Confidence: "observed"}
}

func resolveNative(plan *Plan, req Request, snap Snapshot, cap Capability) {
	if !cap.NativeResume {
		nativeFailure(plan, req, "native_resume_unsupported", "/destination/provider", "destination provider does not support native resume")
		return
	}
	if req.Reason == ReasonAgentChange || req.Reason == ReasonAccountChange {
		nativeFailure(plan, req, "cross_account_resume_forbidden", "/reason", "provider or account changes must start a fresh destination session")
		return
	}
	if req.Intent == IntentContinue && req.Reason == ReasonProjectChange {
		nativeFailure(plan, req, "continue_existing_session_ambiguous", "/destination/session", "Continue this task must use a fresh destination; open the destination session as a separate browse action")
		return
	}
	if req.Reason == ReasonModelChange && !cap.ResumeModelChange {
		nativeFailure(plan, req, "model_resume_unsupported", "/destination/requested_model", "destination provider cannot change model while resuming")
		return
	}
	if req.Reason == ReasonEffortChange && !cap.ResumeEffortChange {
		nativeFailure(plan, req, "effort_unsupported", "/destination/requested_effort", "destination provider cannot change effort while resuming")
		return
	}
	match, code := exactDestinationSession(req.Destination, snap.Sessions)
	if match == nil {
		detail := "destination native session is not proven for the exact project, provider, Profile, and workspace"
		if code == "ambiguous_native_session" {
			detail = "destination native session identity is ambiguous"
		}
		nativeFailure(plan, req, code, "/destination/session", detail)
		return
	}
	if (req.Reason == ReasonModelChange || req.Reason == ReasonEffortChange || req.Reason == ReasonLoadoutChange || req.Reason == ReasonRecovery) && (req.Source == nil || !sameOwnerAndSession(*req.Source, req.Destination)) {
		nativeFailure(plan, req, "session_identity_mismatch", "/source", "resume requires the same exact source and destination owner and native session")
		return
	}
	plan.Status = "ready"
	plan.NativeResume = NativeResume{Eligible: true, TargetNativeSessionID: match.NativeSessionID, TargetMatrixNodeID: match.MatrixNodeID, Reason: "exact_index_record"}
	plan.Destination.ProjectID = match.ProjectID
	plan.Destination.Provider = match.Provider
	plan.Destination.Account = match.Account
	plan.Destination.Workspace = match.Workspace
	plan.Destination.Session = SessionIdentity{Kind: "native", MatrixNodeID: match.MatrixNodeID, NativeSessionID: match.NativeSessionID}
	plan.Validation.SourceRevisions = append(plan.Validation.SourceRevisions, match.Revision)
}

func nativeFailure(plan *Plan, req Request, code, field, detail string) {
	if req.RequestedPolicy == PolicyAuto {
		plan.Policy = PolicyStartClean
		plan.Status = "ready"
		plan.Decision = Decision{Basis: "safe_fallback", ReasonCodes: []string{code}, Confidence: "observed", FallbackFrom: PolicyNativeResume}
		plan.Warnings = append(plan.Warnings, code)
		makeFresh(plan)
		return
	}
	block(plan, code, field, detail, true)
}

func resolveBridge(plan *Plan, req Request, snap Snapshot, cap Capability) {
	makeFresh(plan)
	savedPreference := req.RequestedPolicy == PolicyAuto && req.Preference.FreshPolicy == PolicyMatrixBridge
	if req.Intent != IntentContinue && !savedPreference {
		block(plan, "cross_project_context_requires_continue", "/intent", "Matrix context requires explicit continue intent", true)
		return
	}
	if req.Source == nil || req.Source.Session.NativeSessionID == "" {
		block(plan, "source_revalidation_failed", "/source/session", "Matrix bridge requires an exact source session", true)
		return
	}
	if req.Destination.Session.NativeSessionID != "" {
		block(plan, "continue_existing_session_ambiguous", "/destination/session", "Continue this task must target a fresh destination; open the saved destination session as a separate Browse action", true)
		return
	}
	if !cap.AcceptsBridge {
		block(plan, "provider_unsupported", "/destination/provider", "destination provider cannot accept a bounded context bridge", true)
		return
	}
	source, code := exactDestinationSession(*req.Source, snap.Sessions)
	if source == nil {
		if savedPreference {
			plan.Policy = PolicyStartClean
			plan.Status = "ready"
			plan.Decision = Decision{Basis: "safe_fallback", ReasonCodes: []string{code}, Confidence: "observed", FallbackFrom: PolicyMatrixBridge}
			plan.Warnings = append(plan.Warnings, code)
			return
		}
		block(plan, code, "/source/session", "source session is not proven for the exact project, provider, Profile, and workspace", true)
		return
	}
	plan.Source.ProjectID = source.ProjectID
	plan.Source.Provider = source.Provider
	plan.Source.Account = source.Account
	plan.Source.Workspace = source.Workspace
	plan.Source.Session = SessionIdentity{Kind: "native", MatrixNodeID: source.MatrixNodeID, NativeSessionID: source.NativeSessionID}
	plan.Validation.SourceRevisions = append(plan.Validation.SourceRevisions, source.Revision)
	plan.Status, plan.RequiresReview = "needs_review", true
	plan.Bridge.RequiresSourceRevalidation = true
}

func resolveHandoff(plan *Plan, req Request, snap Snapshot, cap Capability) {
	makeFresh(plan)
	if req.Reason != ReasonExplicitHandoff || req.Intent != IntentContinue {
		block(plan, "handoff_missing", "/reason", "editable handoff requires explicit_handoff and continue intent", true)
		return
	}
	if req.Source == nil || req.Source.Session.NativeSessionID == "" || req.Handoff == nil || req.Handoff.ID == "" || req.Handoff.Revision == "" {
		block(plan, "handoff_missing", "/handoff", "editable handoff requires a source session and versioned handoff capsule", true)
		return
	}
	if !cap.AcceptsBridge {
		block(plan, "provider_unsupported", "/destination/provider", "destination provider cannot accept an editable handoff", true)
		return
	}
	source, code := exactDestinationSession(*req.Source, snap.Sessions)
	if source == nil {
		block(plan, code, "/source/session", "handoff source is not proven for the exact project, provider, Profile, and workspace", true)
		return
	}
	plan.Source.ProjectID = source.ProjectID
	plan.Source.Provider = source.Provider
	plan.Source.Account = source.Account
	plan.Source.Workspace = source.Workspace
	plan.Source.Session = SessionIdentity{Kind: "native", MatrixNodeID: source.MatrixNodeID, NativeSessionID: source.NativeSessionID}
	plan.Validation.SourceRevisions = append(plan.Validation.SourceRevisions, source.Revision)
	plan.RequiresReview = !req.Handoff.Reviewed
	if req.Handoff.Reviewed {
		plan.Status = "ready"
	} else {
		plan.Status = "needs_review"
		plan.Warnings = append(plan.Warnings, "handoff_unreviewed")
	}
}

func exactDestinationSession(dest Identity, sessions []SessionRecord) (*SessionRecord, string) {
	if dest.Session.NativeSessionID == "" {
		return nil, "session_not_found"
	}
	var matches []SessionRecord
	for _, record := range sessions {
		if record.Tombstoned || record.NativeSessionID != dest.Session.NativeSessionID || record.ProjectID != dest.ProjectID || record.Provider != dest.Provider || record.Account != dest.Account || record.Workspace.Kind != dest.Workspace.Kind || record.Workspace.ID != dest.Workspace.ID {
			continue
		}
		if dest.Session.MatrixNodeID != "" && record.MatrixNodeID != dest.Session.MatrixNodeID {
			continue
		}
		matches = append(matches, record)
	}
	if len(matches) == 0 {
		return nil, "session_identity_mismatch"
	}
	if len(matches) > 1 {
		return nil, "ambiguous_native_session"
	}
	return &matches[0], ""
}

func sameOwnerAndSession(a, b Identity) bool {
	return a.ProjectID == b.ProjectID && a.Provider == b.Provider && a.Account == b.Account && a.Workspace.Kind == b.Workspace.Kind && a.Workspace.ID == b.Workspace.ID && a.Session.NativeSessionID != "" && a.Session.NativeSessionID == b.Session.NativeSessionID && (a.Session.MatrixNodeID == "" || b.Session.MatrixNodeID == "" || a.Session.MatrixNodeID == b.Session.MatrixNodeID)
}

func makeFresh(plan *Plan) {
	plan.Destination.Session = SessionIdentity{Kind: "fresh"}
	plan.NativeResume = NativeResume{Eligible: false, Reason: "fresh_destination"}
}

func block(plan *Plan, code, field, detail string, recoverable bool) {
	plan.Status = "blocked"
	plan.Errors = append(plan.Errors, StructuredError{Field: field, Code: code, Detail: detail, Recoverable: recoverable})
}

func finish(plan Plan) Plan {
	if plan.Decision.ReasonCodes == nil {
		plan.Decision.ReasonCodes = []string{}
	}
	if plan.Validation.SourceRevisions == nil {
		plan.Validation.SourceRevisions = []string{}
	}
	if plan.Bridge.Candidates == nil {
		plan.Bridge.Candidates = []Candidate{}
	}
	plan.PlanRevision = ""
	b, _ := json.Marshal(plan)
	sum := sha256.Sum256(b)
	plan.PlanRevision = "sha256:" + hex.EncodeToString(sum[:])
	return plan
}

func capabilityFor(s Snapshot, provider string) (Capability, bool) {
	for _, capability := range s.Capabilities {
		if capability.Provider == provider {
			return capability, true
		}
	}
	return Capability{}, false
}

func exactProjectRoute(identity Identity, routes []ProjectRoute) (*ProjectRoute, string) {
	var matches []ProjectRoute
	for _, route := range routes {
		if route.ProjectID == identity.ProjectID && route.Workspace.Kind == identity.Workspace.Kind && route.Workspace.ID == identity.Workspace.ID {
			matches = append(matches, route)
		}
	}
	if len(matches) == 0 {
		return nil, ""
	}
	if len(matches) > 1 {
		return nil, "workspace_route_ambiguous"
	}
	match := matches[0]
	if identity.Workspace.WorkbenchAgent != "" && identity.Workspace.WorkbenchAgent != match.Workspace.WorkbenchAgent {
		return nil, "workbench_identity_mismatch"
	}
	return &match, ""
}

func profileKnown(snapshot Snapshot, provider, account string) bool {
	_, ok := canonicalProfile(snapshot, provider, account)
	return ok
}

func canonicalizeRequestProfiles(req Request, snapshot Snapshot) Request {
	if account, ok := canonicalProfile(snapshot, req.Destination.Provider, req.Destination.Account); ok {
		req.Destination.Account = account
	}
	if req.Source != nil {
		if account, ok := canonicalProfile(snapshot, req.Source.Provider, req.Source.Account); ok {
			req.Source.Account = account
		}
	}
	return req
}

func canonicalProfile(snapshot Snapshot, provider, account string) (string, bool) {
	for _, profile := range snapshot.Profiles {
		if profile.Provider != provider {
			continue
		}
		if strings.HasPrefix(provider, "api:") {
			if profile.Account == account {
				return profile.Account, true
			}
			continue
		}
		if strings.EqualFold(profile.Account, account) {
			return profile.Account, true
		}
	}
	return "", false
}

// SortCandidates freezes the deterministic Task 4 ordering contract now.
func SortCandidates(candidates []Candidate) {
	stateOrder := map[string]int{"selected": 0, "eligible": 1, "excluded": 2}
	confidenceOrder := map[string]int{"observed": 0, "inferred": 1, "unknown": 2}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if stateOrder[a.State] != stateOrder[b.State] {
			return stateOrder[a.State] < stateOrder[b.State]
		}
		if a.CurrentSource != b.CurrentSource {
			return a.CurrentSource
		}
		if confidenceOrder[a.Confidence] != confidenceOrder[b.Confidence] {
			return confidenceOrder[a.Confidence] < confidenceOrder[b.Confidence]
		}
		if a.Score != nil || b.Score != nil {
			if a.Score == nil {
				return false
			}
			if b.Score == nil {
				return true
			}
			if *a.Score != *b.Score {
				return *a.Score > *b.Score
			}
		}
		if !a.LastActivity.Equal(b.LastActivity) {
			return a.LastActivity.After(b.LastActivity)
		}
		ak := strings.Join([]string{a.Source.Provider, a.Source.Account, a.Source.ProjectID, a.Source.Session.NativeSessionID, a.EvidenceID, a.ID}, "\x00")
		bk := strings.Join([]string{b.Source.Provider, b.Source.Account, b.Source.ProjectID, b.Source.Session.NativeSessionID, b.EvidenceID, b.ID}, "\x00")
		return ak < bk
	})
	for i := range candidates {
		if candidates[i].State != "excluded" {
			candidates[i].Rank = i + 1
		}
	}
}

func lower(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func canonicalProviderID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 4 && strings.EqualFold(value[:4], "api:") {
		return "api:" + value[4:]
	}
	return strings.ToLower(value)
}

func validateIdentity(prefix string, id Identity) error {
	for _, field := range []struct {
		path       string
		value      string
		max        int
		allowEmpty bool
	}{
		{prefix + "/project_id", id.ProjectID, 128, false},
		{prefix + "/provider", id.Provider, 128, false},
		{prefix + "/account", id.Account, 64, false},
		{prefix + "/workspace/id", id.Workspace.ID, 128, false},
		{prefix + "/workspace/workbench_agent", id.Workspace.WorkbenchAgent, 64, true},
		{prefix + "/session/matrix_node_id", id.Session.MatrixNodeID, 256, true},
		{prefix + "/session/native_session_id", id.Session.NativeSessionID, 256, true},
		{prefix + "/loadout_id", id.LoadoutID, 128, true},
		{prefix + "/pane_id", id.PaneID, 128, true},
	} {
		if err := validateOpaqueID(field.path, field.value, field.max, field.allowEmpty); err != nil {
			return err
		}
	}
	for _, field := range []struct{ path, value string }{
		{prefix + "/requested_model", id.RequestedModel},
		{prefix + "/requested_effort", id.RequestedEffort},
	} {
		if len(field.value) > 128 || strings.IndexFunc(field.value, unsupportedControl) >= 0 {
			return invalid("invalid_identity", field.path, "identity field contains unsupported characters")
		}
	}
	return nil
}

func validateOpaqueID(field, value string, max int, allowEmpty bool) error {
	if value == "" {
		if allowEmpty {
			return nil
		}
		return invalid("invalid_identity", field, "identity field is required")
	}
	if len(value) > max || strings.ContainsAny(value, "/\\") || strings.IndexFunc(value, unsupportedControl) >= 0 {
		return invalid("invalid_identity", field, "identity field contains unsupported characters")
	}
	return nil
}

func unsupportedControl(r rune) bool { return r < 0x20 || r == 0x7f }

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
