package githubadapter

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
)

const Provider = "github"

// MutationRequest is the complete, already-reviewed GitHub planning mutation
// presented to an injected transport. It intentionally contains no credential
// value or credential reference. A later production runner may resolve the
// durable account/Profile through Connections; this first slice proves the
// consumption contract with an inert fixture only.
type MutationRequest struct {
	SchemaVersion  int                           `json:"schema_version"`
	Repository     string                        `json:"repository"`
	Account        string                        `json:"account"`
	Profile        string                        `json:"profile"`
	Source         planningsync.ObjectRef        `json:"source"`
	SourceRevision string                        `json:"source_revision"`
	Operation      planningsync.Operation        `json:"operation"`
	RemoteKind     string                        `json:"remote_kind"`
	RemoteObject   *planningsync.RemoteObjectRef `json:"remote_object,omitempty"`
	ProjectionMode planningsync.ProjectionMode   `json:"projection_mode"`
	Container      *planningsync.ObjectRef       `json:"container,omitempty"`
	ContainerField string                        `json:"container_field,omitempty"`
	Writes         []planningsync.FieldWrite     `json:"writes"`
	Relations      []planningsync.RelationWrite  `json:"relations"`
	PreviewDigest  string                        `json:"preview_digest"`
	ReviewDigest   string                        `json:"review_digest"`
	IdempotencyKey string                        `json:"idempotency_key"`
}

// MutationResult is deliberately content-free. Provider response bodies,
// titles, labels, and issue text never enter the shared receipt journal.
type MutationResult struct {
	RemoteID       string `json:"remote_id"`
	RemoteRevision string `json:"remote_revision,omitempty"`
}

type MutationRunner interface {
	RunMutation(context.Context, MutationRequest) (MutationResult, error)
}

type MutationFailureKind string

const (
	MutationFailureTransient MutationFailureKind = "transient"
	MutationFailureRateLimit MutationFailureKind = "rate_limit"
	MutationFailurePermanent MutationFailureKind = "permanent"
)

// MutationError lets an injected transport classify provider/command errors.
// Only the adapter-owned failure vocabulary reaches durable codes or receipts;
// unknown codes become mutation_failed, and the original cause is not retained.
type MutationError struct {
	Kind       MutationFailureKind
	Code       string
	RetryAfter time.Duration
	Cause      error
}

func (e *MutationError) Error() string {
	if e == nil || e.Cause == nil {
		return "GitHub planning mutation failed"
	}
	return e.Cause.Error()
}

func (e *MutationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Adapter consumes Planning's shared capability envelope. NewAdapter requires
// explicit write-capable evidence; read-only discovery cannot construct one.
// There is intentionally no concrete live GitHub mutation runner in this
// slice, so production remains on the bespoke app-wins bridge.
type Adapter struct {
	runner       MutationRunner
	capabilities planningsync.Capabilities
	mu           sync.Mutex
	idempotency  map[string][sha256.Size]byte
}

func NewAdapter(runner MutationRunner, capabilities planningsync.Capabilities) (*Adapter, error) {
	if runner == nil {
		return nil, errors.New("GitHub planning mutation runner is required")
	}
	if err := planningsync.ValidateCapabilities(capabilities); err != nil {
		return nil, fmt.Errorf("invalid GitHub planning write evidence: %w", err)
	}
	if capabilities.Provider != Provider {
		return nil, errors.New("GitHub planning write evidence belongs to another provider")
	}
	hasWrite := false
	for _, capability := range capabilities.Kinds {
		if len(capability.Operations) > 0 {
			hasWrite = true
			break
		}
	}
	if !hasWrite {
		return nil, errors.New("GitHub planning adapter requires an explicitly proven write operation")
	}
	clone, err := cloneCapabilities(capabilities)
	if err != nil {
		return nil, err
	}
	return &Adapter{runner: runner, capabilities: clone, idempotency: make(map[string][sha256.Size]byte)}, nil
}

func (a *Adapter) DescribePlanning(_ context.Context, connection planningsync.ConnectionRef) (planningsync.Capabilities, error) {
	if a == nil || a.runner == nil {
		return planningsync.Capabilities{}, errors.New("GitHub planning adapter is required")
	}
	if connection.Provider != Provider || strings.TrimSpace(connection.Account) == "" || strings.TrimSpace(connection.Profile) == "" {
		return planningsync.Capabilities{}, errors.New("GitHub planning connection identity is incomplete")
	}
	return cloneCapabilities(a.capabilities)
}

func (a *Adapter) PushCapability(ctx context.Context, request collabsync.CapabilityPushRequest) (collabsync.CapabilityPushResult, error) {
	mutation, err := a.validatePush(request)
	if err != nil {
		return collabsync.CapabilityPushResult{}, permanent("invalid_reviewed_operation", err)
	}
	if err := a.rememberIdempotency(request.IdempotencyKey, request.Payload); err != nil {
		return collabsync.CapabilityPushResult{}, permanent("idempotency_collision", err)
	}
	result, err := a.runner.RunMutation(ctx, mutation)
	if err != nil {
		return collabsync.CapabilityPushResult{}, classifyMutationError(err)
	}
	if strings.TrimSpace(result.RemoteID) == "" {
		return collabsync.CapabilityPushResult{}, permanent("invalid_result", errors.New("GitHub mutation result has no remote identity"))
	}
	if mutation.RemoteObject != nil && result.RemoteID != mutation.RemoteObject.RemoteID {
		return collabsync.CapabilityPushResult{}, permanent("retargeted_result", errors.New("GitHub mutation result changed the reviewed remote identity"))
	}
	return collabsync.CapabilityPushResult{RemoteID: result.RemoteID, RemoteRevision: result.RemoteRevision}, nil
}

func (a *Adapter) rememberIdempotency(key string, payload []byte) error {
	digest := sha256.Sum256(payload)
	a.mu.Lock()
	defer a.mu.Unlock()
	if prior, exists := a.idempotency[key]; exists && prior != digest {
		return errors.New("GitHub idempotency key was reused for different reviewed bytes")
	}
	a.idempotency[key] = digest
	return nil
}

func (a *Adapter) PullCapability(context.Context, collabsync.CapabilityPullRequest) (collabsync.CapabilityPullPage, error) {
	return collabsync.CapabilityPullPage{}, permanent("pull_unimplemented", errors.New("GitHub Planning pull remains on the bespoke app-wins bridge"))
}

func (a *Adapter) validatePush(request collabsync.CapabilityPushRequest) (MutationRequest, error) {
	if a == nil || a.runner == nil {
		return MutationRequest{}, errors.New("GitHub planning adapter is required")
	}
	if request.Binding.Capability != planningsync.RuntimeCapability || request.Binding.Provider != Provider || request.Binding.Account == "" || request.Binding.Profile == "" || request.IdempotencyKey == "" {
		return MutationRequest{}, errors.New("invalid Planning capability identity")
	}
	if request.Binding.CapabilityRevision != a.capabilities.EvidenceRevision {
		return MutationRequest{}, errors.New("durable binding does not match the adapter write evidence")
	}
	var binding planningsync.Binding
	if err := json.Unmarshal(request.Binding.Contract, &binding); err != nil {
		return MutationRequest{}, errors.New("durable GitHub planning binding is unreadable")
	}
	if err := planningsync.ValidateBinding(binding); err != nil {
		return MutationRequest{}, err
	}
	if binding.ID != request.Binding.ID || binding.Connection.Provider != request.Binding.Provider || binding.Connection.Account != request.Binding.Account || binding.Connection.Profile != request.Binding.Profile || binding.LocalProject != request.Binding.LocalProject || binding.RemoteContainer != request.Binding.RemoteContainer || string(binding.Direction) != request.Binding.Direction || string(binding.Authority) != request.Binding.Authority || binding.Mapping.Version != request.Binding.MappingVersion || !request.Binding.PushEnabled {
		return MutationRequest{}, errors.New("durable GitHub planning binding envelope is inconsistent")
	}
	if binding.Authority != planningsync.AuthorityLocalPrimary {
		return MutationRequest{}, errors.New("GitHub compatibility adapter requires app-wins local authority")
	}
	var envelope planningsync.ReviewedEnvelope
	if err := json.Unmarshal(request.Payload, &envelope); err != nil {
		return MutationRequest{}, errors.New("reviewed GitHub planning payload is unreadable")
	}
	if err := planningsync.ValidateReviewedEnvelope(envelope, request.PreviewDigest, request.ReviewDigest); err != nil {
		return MutationRequest{}, err
	}
	preview := envelope.Preview
	if preview.BindingID != binding.ID || preview.Connection != binding.Connection || preview.Source.Project != binding.LocalProject || preview.RemoteContainer != binding.RemoteContainer || preview.Direction != binding.Direction || preview.Authority != binding.Authority || preview.MappingVersion != binding.Mapping.Version || preview.CapabilityEvidence != a.capabilities.EvidenceRevision {
		return MutationRequest{}, errors.New("reviewed GitHub operation does not match the durable binding")
	}
	mapping, ok := binding.Mapping.Kinds[preview.Source.Kind]
	if !ok || mapping.RemoteKind != preview.RemoteKind || mapping.ProjectionMode != preview.ProjectionMode || mapping.ContainerField != preview.ContainerField {
		return MutationRequest{}, errors.New("reviewed GitHub operation does not match the durable mapping")
	}
	capability, ok := a.capabilities.Kinds[preview.Source.Kind]
	if !ok || !containsOperation(capability.Operations, preview.Operation) || !containsString(capability.RemoteKinds, preview.RemoteKind) || !containsProjection(capability.ProjectionModes, preview.ProjectionMode) {
		return MutationRequest{}, errors.New("reviewed GitHub operation is not proven by adapter evidence")
	}
	target := preview.Source
	if preview.ProjectionMode != planningsync.ProjectionObject {
		if preview.Container == nil {
			return MutationRequest{}, errors.New("embedded GitHub operation has no reviewed parent container")
		}
		target = *preview.Container
	}
	if preview.RemoteObject == nil {
		return MutationRequest{}, errors.New("GitHub compatibility operation has no reviewed remote target")
	}
	if preview.RemoteObject.Source != target || preview.RemoteObject.RemoteKind != preview.RemoteKind || binding.RemoteObject == nil || *binding.RemoteObject != *preview.RemoteObject {
		return MutationRequest{}, errors.New("reviewed GitHub operation retargets the durable remote object")
	}
	if preview.Operation == planningsync.OperationCreate && preview.ProjectionMode == planningsync.ProjectionObject {
		return MutationRequest{}, errors.New("GitHub create conflicts with an existing durable remote object")
	}
	for _, write := range preview.Writes {
		if mapping.Fields[write.LocalField] != write.RemoteField || !containsString(capability.WritableFields, write.RemoteField) {
			return MutationRequest{}, errors.New("reviewed GitHub write is outside adapter evidence")
		}
	}
	for _, relation := range preview.Relations {
		if mapping.Relations[relation.LocalRelation] != relation.RemoteType || !containsString(capability.WritableRelations, relation.RemoteType) {
			return MutationRequest{}, errors.New("reviewed GitHub relation is outside adapter evidence")
		}
	}
	return MutationRequest{
		SchemaVersion: envelope.SchemaVersion, Repository: binding.RemoteContainer, Account: binding.Connection.Account, Profile: binding.Connection.Profile,
		Source: preview.Source, SourceRevision: preview.SourceRevision, Operation: preview.Operation, RemoteKind: preview.RemoteKind,
		RemoteObject: cloneRemote(preview.RemoteObject), ProjectionMode: preview.ProjectionMode, Container: cloneObject(preview.Container), ContainerField: preview.ContainerField,
		Writes: append([]planningsync.FieldWrite(nil), preview.Writes...), Relations: append([]planningsync.RelationWrite(nil), preview.Relations...),
		PreviewDigest: request.PreviewDigest, ReviewDigest: request.ReviewDigest, IdempotencyKey: request.IdempotencyKey,
	}, nil
}

func classifyMutationError(err error) error {
	var mutation *MutationError
	if !errors.As(err, &mutation) {
		return &collabsync.DeliveryError{Kind: collabsync.FailureTransient, Code: "transport_failed", Cause: errors.New("GitHub planning transport failed")}
	}
	code := mutationFailureCode(mutation.Code)
	kind := collabsync.FailureTransient
	switch mutation.Kind {
	case MutationFailureRateLimit:
		kind = collabsync.FailureRateLimit
	case MutationFailurePermanent:
		kind = collabsync.FailurePermanent
	case MutationFailureTransient:
	default:
		return permanent("invalid_failure_class", errors.New("GitHub mutation runner returned an invalid failure class"))
	}
	return &collabsync.DeliveryError{Kind: kind, Code: code, RetryAfter: mutation.RetryAfter, Cause: errors.New("GitHub planning mutation failed")}
}

// Syntax alone cannot make an injected code content-free: provider text can
// consist entirely of lowercase letters and underscores. Keep the concrete CLI
// vocabulary and the existing injected transport code, without accepting new
// runner strings as durable metadata. New classifications need explicit review.
func mutationFailureCode(code string) string {
	code = strings.TrimSpace(code)
	switch code {
	case "invalid_request", "login_mismatch", "repository_not_eligible",
		"invalid_issue", "invalid_reviewed_fields", "invalid_patch", "invalid_result",
		"invalid_response", "cli_unavailable", "cli_failed", "rate_limited",
		"authentication_failed", "permission_denied", "target_not_found",
		"validation_failed", "server_error", "network_unavailable", "mutation_failed":
		return code
	default:
		return "mutation_failed"
	}
}

func permanent(code string, cause error) error {
	return &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: code, Cause: cause}
}

func cloneCapabilities(value planningsync.Capabilities) (planningsync.Capabilities, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return planningsync.Capabilities{}, err
	}
	var clone planningsync.Capabilities
	if err := json.Unmarshal(raw, &clone); err != nil {
		return planningsync.Capabilities{}, err
	}
	return clone, nil
}

func cloneRemote(value *planningsync.RemoteObjectRef) *planningsync.RemoteObjectRef {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func cloneObject(value *planningsync.ObjectRef) *planningsync.ObjectRef {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func containsOperation(values []planningsync.Operation, value planningsync.Operation) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func containsProjection(values []planningsync.ProjectionMode, value planningsync.ProjectionMode) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
