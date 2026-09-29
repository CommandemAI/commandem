// Package collabsync defines the provider-neutral Notes and Comments contract.
//
// It is deliberately pure. Provider transport, credentials, privacy decisions,
// durable outbox/inbox state, receipts, and conflict persistence belong to the
// shared Connections substrate. Adapters consume an approved Preview rather
// than rebuilding a mapping independently.
package collabsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const SchemaVersion = 1

// TargetKind is a coding object that may own a Note or Comment thread.
// Board Messages and Agent Chat are intentionally absent: they have different
// delivery, unread, quota, and tool-execution semantics.
type TargetKind string

const (
	TargetProject  TargetKind = "project"
	TargetCampaign TargetKind = "campaign"
	TargetMission  TargetKind = "mission"
)

// ArtifactKind separates mutable Note documents from threaded Comments.
type ArtifactKind string

const (
	ArtifactNote    ArtifactKind = "note"
	ArtifactComment ArtifactKind = "comment"
)

type AuthorKind string

const (
	AuthorHuman        AuthorKind = "human"
	AuthorAgent        AuthorKind = "agent"
	AuthorProviderUser AuthorKind = "provider_user"
	AuthorUnknown      AuthorKind = "unknown"
)

type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityProject Visibility = "project"
	VisibilityShared  Visibility = "shared"
)

type Origin string

const (
	OriginLocal    Origin = "local"
	OriginLegacy   Origin = "legacy"
	OriginProvider Origin = "provider"
)

// TargetRef is a durable local identity. Titles and display positions are not
// synchronization keys.
type TargetRef struct {
	Kind        TargetKind `json:"kind"`
	ProjectID   string     `json:"project_id"`
	ObjectID    string     `json:"object_id"`
	DisplayPath string     `json:"display_path,omitempty"`
}

// AuthorRef keeps identity provenance explicit. Provider identities are never
// merged merely because their display labels match.
type AuthorRef struct {
	Kind        AuthorKind `json:"kind"`
	ID          string     `json:"id"`
	DisplayName string     `json:"display_name,omitempty"`
	Provider    string     `json:"provider,omitempty"`
	Account     string     `json:"account,omitempty"`
}

type Provenance struct {
	Origin   Origin `json:"origin"`
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	RemoteID string `json:"remote_id,omitempty"`
}

type AttachmentRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Digest    string `json:"digest"`
}

type MentionRef struct {
	ID     string    `json:"id"`
	Label  string    `json:"label,omitempty"`
	Author AuthorRef `json:"author"`
}

type ReactionRef struct {
	Key   string    `json:"key"`
	Actor AuthorRef `json:"actor"`
}

// NoteDocument is mutable through immutable NoteRevision records.
type NoteDocument struct {
	ID              string     `json:"id"`
	Target          TargetRef  `json:"target"`
	Title           string     `json:"title,omitempty"`
	CurrentRevision string     `json:"current_revision"`
	Visibility      Visibility `json:"visibility"`
	CreatedBy       AuthorRef  `json:"created_by"`
	CreatedAt       time.Time  `json:"created_at"`
}

type NoteRevision struct {
	ID             string          `json:"id"`
	DocumentID     string          `json:"document_id"`
	ParentRevision string          `json:"parent_revision,omitempty"`
	Body           string          `json:"body"`
	BodyHash       string          `json:"body_hash"`
	Author         AuthorRef       `json:"author"`
	CreatedAt      time.Time       `json:"created_at"`
	Provenance     Provenance      `json:"provenance"`
	Mentions       []MentionRef    `json:"mentions,omitempty"`
	Attachments    []AttachmentRef `json:"attachments,omitempty"`
	Tombstone      bool            `json:"tombstone,omitempty"`
}

type CommentThread struct {
	ID         string      `json:"id"`
	Target     TargetRef   `json:"target"`
	Visibility Visibility  `json:"visibility"`
	Watchers   []AuthorRef `json:"watchers,omitempty"`
	Resolved   bool        `json:"resolved,omitempty"`
}

type CommentEntry struct {
	ID          string          `json:"id"`
	ThreadID    string          `json:"thread_id"`
	ParentID    string          `json:"parent_id,omitempty"`
	Revision    string          `json:"revision"`
	Body        string          `json:"body"`
	Author      AuthorRef       `json:"author"`
	CreatedAt   time.Time       `json:"created_at"`
	EditedAt    *time.Time      `json:"edited_at,omitempty"`
	Mentions    []MentionRef    `json:"mentions,omitempty"`
	Reactions   []ReactionRef   `json:"reactions,omitempty"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	Tombstone   bool            `json:"tombstone,omitempty"`
	Provenance  Provenance      `json:"provenance"`
}

// CommentRevision is the immutable body/tombstone history for one local
// CommentEntry. CommentEntry remains the current read model used by adapters;
// revisions prevent edit/delete CRUD from silently replacing prior meaning.
type CommentRevision struct {
	ID             string    `json:"id"`
	CommentID      string    `json:"comment_id"`
	ParentRevision string    `json:"parent_revision,omitempty"`
	Body           string    `json:"body"`
	Author         AuthorRef `json:"author"`
	CreatedAt      time.Time `json:"created_at"`
	Tombstone      bool      `json:"tombstone,omitempty"`
}

// Source is an immutable collaboration revision ready for projection. Use
// SourceFromNote or SourceFromComment so kind-specific invariants are checked.
type Source struct {
	Kind        ArtifactKind    `json:"kind"`
	ID          string          `json:"id"`
	Target      TargetRef       `json:"target"`
	Revision    string          `json:"revision"`
	Title       string          `json:"title,omitempty"`
	Body        string          `json:"body"`
	Visibility  Visibility      `json:"visibility"`
	ParentID    string          `json:"parent_id,omitempty"`
	Mentions    []MentionRef    `json:"mentions,omitempty"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	Reactions   []ReactionRef   `json:"reactions,omitempty"`
	Resolved    bool            `json:"resolved,omitempty"`
	Tombstone   bool            `json:"tombstone,omitempty"`
	Provenance  Provenance      `json:"provenance"`
}

// SourceFromNote validates that the revision is the document's current
// revision. Syncing an arbitrary historical revision must be an explicit future
// operation rather than an accidental stale write.
func SourceFromNote(document NoteDocument, revision NoteRevision) (Source, error) {
	if err := ValidateNote(document, revision); err != nil {
		return Source{}, err
	}
	return Source{
		Kind: ArtifactNote, ID: document.ID, Target: document.Target,
		Revision: revision.ID, Title: document.Title, Body: revision.Body,
		Visibility: document.Visibility, Mentions: cloneMentions(revision.Mentions),
		Attachments: cloneAttachments(revision.Attachments), Tombstone: revision.Tombstone,
		Provenance: revision.Provenance,
	}, nil
}

func SourceFromComment(thread CommentThread, entry CommentEntry) (Source, error) {
	if err := ValidateComment(thread, entry); err != nil {
		return Source{}, err
	}
	return Source{
		Kind: ArtifactComment, ID: entry.ID, Target: thread.Target,
		Revision: entry.Revision, Body: entry.Body, Visibility: thread.Visibility,
		ParentID: entry.ParentID, Mentions: cloneMentions(entry.Mentions),
		Attachments: cloneAttachments(entry.Attachments), Reactions: cloneReactions(entry.Reactions),
		Resolved: thread.Resolved, Tombstone: entry.Tombstone, Provenance: entry.Provenance,
	}, nil
}

type AuthorityMode string

const (
	AuthorityLocalPrimary    AuthorityMode = "local_primary"
	AuthorityExternalPrimary AuthorityMode = "external_primary"
	AuthorityBidirectional   AuthorityMode = "bidirectional"
)

type Direction string

const (
	DirectionPush Direction = "push"
	DirectionPull Direction = "pull"
	DirectionBoth Direction = "both"
)

// ConnectionRef identifies an already-authorized Connections account and
// Profile. It deliberately has no credential or token field.
type ConnectionRef struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Profile  string `json:"profile"`
	Endpoint string `json:"endpoint,omitempty"`
}

type Operation string

const (
	OperationRead    Operation = "read"
	OperationCreate  Operation = "create"
	OperationEdit    Operation = "edit"
	OperationDelete  Operation = "delete"
	OperationReply   Operation = "reply"
	OperationReact   Operation = "react"
	OperationResolve Operation = "resolve"
)

// Support is the capability vocabulary fixed by design 608.
type Support string

const (
	SupportSupported   Support = "supported"
	SupportPartial     Support = "partial"
	SupportReadOnly    Support = "read_only"
	SupportWriteOnly   Support = "write_only"
	SupportUnsupported Support = "unsupported"
)

type Field string

const (
	FieldTitle       Field = "title"
	FieldBody        Field = "body"
	FieldVisibility  Field = "visibility"
	FieldParent      Field = "parent"
	FieldMentions    Field = "mentions"
	FieldAttachments Field = "attachments"
	FieldReactions   Field = "reactions"
	FieldResolved    Field = "resolved"
)

// Capability carries the adapter's evidence-backed support statement. A
// non-full state requires a reason so partial or unavailable behavior cannot
// collapse into an optimistic boolean.
type Capability struct {
	Support Support `json:"support"`
	Reason  string  `json:"reason,omitempty"`
}

type FieldCapability struct {
	Capability
	AllowedValues []string `json:"allowed_values,omitempty"`
}

// Feature covers behavior that is not an ordinary content field or mutation.
// Keeping these in the evidence-bound descriptor lets UI and engine code
// refuse unavailable controls before a provider request is attempted.
type Feature string

const (
	FeatureRevisionHistory  Feature = "revision_history"
	FeaturePreconditions    Feature = "optimistic_preconditions"
	FeatureReactions        Feature = "reactions"
	FeatureMentions         Feature = "mentions"
	FeatureAttachments      Feature = "attachments"
	FeaturePermissions      Feature = "permissions"
	FeatureWatchers         Feature = "watchers"
	FeatureWebhooks         Feature = "webhooks"
	FeatureCursors          Feature = "cursors"
	FeatureOfflineWrites    Feature = "offline_writes"
	FeaturePrivateResources Feature = "private_resources"
	FeatureIdempotency      Feature = "idempotency"
	FeatureTombstones       Feature = "deletion_tombstones"
	FeatureRichText         Feature = "portable_rich_text"
	FeatureDeepLinks        Feature = "deep_links"
)

type ResourceCapability struct {
	RemoteKinds []string                   `json:"remote_kinds"`
	Operations  map[Operation]Capability   `json:"operations"`
	Fields      map[string]FieldCapability `json:"fields"`
	Features    map[Feature]Capability     `json:"features,omitempty"`
}

// Capabilities is evidence-bound and schema-versioned. EvidenceRevision is a
// provider/API date, version, or conformance-result digest, never a bare claim.
type Capabilities struct {
	SchemaVersion    int                                 `json:"schema_version"`
	Provider         string                              `json:"provider"`
	EvidenceRevision string                              `json:"evidence_revision"`
	Resources        map[ArtifactKind]ResourceCapability `json:"resources"`
}

// Adapter is the narrow provider boundary. The engine owns persistence,
// retries, privacy decisions, and conflicts; an adapter only describes its
// evidenced capability, pulls bounded canonical changes, and applies an exact
// approved preview. This prevents a provider implementation from bypassing the
// loss preview or becoming a second outbox.
type Adapter interface {
	Describe(context.Context, ConnectionRef) (Capabilities, error)
	Pull(context.Context, PullRequest) (PullPage, error)
	Push(context.Context, Preview) (PushResult, error)
}

type PullRequest struct {
	Binding Binding `json:"binding"`
	Cursor  string  `json:"cursor,omitempty"`
	Limit   int     `json:"limit"`
}

// RemoteChange is canonicalized but not trusted. The engine must verify that
// EventID, remote identity, connection, and target all match the binding before
// persisting or indexing Source.
type RemoteChange struct {
	EventID        string `json:"event_id"`
	RemoteID       string `json:"remote_id"`
	RemoteRevision string `json:"remote_revision"`
	Source         Source `json:"source"`
}

type PullPage struct {
	Changes    []RemoteChange `json:"changes"`
	NextCursor string         `json:"next_cursor,omitempty"`
	Complete   bool           `json:"complete"`
}

// PushResult contains only durable provider identities. The engine combines it
// with Preview.Digest and its own operation id in a content-safe receipt.
type PushResult struct {
	EventID        string `json:"event_id,omitempty"`
	RemoteID       string `json:"remote_id"`
	RemoteRevision string `json:"remote_revision,omitempty"`
	NextCursor     string `json:"next_cursor,omitempty"`
}

type KindMapping struct {
	RemoteKind    string                      `json:"remote_kind"`
	Fields        map[Field]string            `json:"fields,omitempty"`
	ValueMappings map[Field]map[string]string `json:"value_mappings,omitempty"`
	Required      []Field                     `json:"required,omitempty"`
}

type MappingProfile struct {
	Version string                       `json:"version"`
	Kinds   map[ArtifactKind]KindMapping `json:"kinds"`
}

// Binding contains only durable references and policy selections. Cursor,
// retry, idempotency, receipt, and conflict state belong to the shared sync
// store rather than the mapping contract.
type Binding struct {
	ID              string         `json:"id"`
	Connection      ConnectionRef  `json:"connection"`
	LocalProjectID  string         `json:"local_project_id"`
	RemoteContainer string         `json:"remote_container"`
	Direction       Direction      `json:"direction"`
	Authority       AuthorityMode  `json:"authority"`
	Mapping         MappingProfile `json:"mapping"`
}

type FieldWrite struct {
	LocalField  Field  `json:"local_field"`
	RemoteField string `json:"remote_field"`
	Value       string `json:"value"`
}

type Coercion struct {
	Field  Field  `json:"field"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type LossSeverity string

const (
	LossAdvisory LossSeverity = "advisory"
	LossBlocking LossSeverity = "blocking"
)

type Loss struct {
	Field     Field        `json:"field,omitempty"`
	Operation Operation    `json:"operation,omitempty"`
	Severity  LossSeverity `json:"severity"`
	LossClass string       `json:"loss_class"`
	Reason    string       `json:"reason"`
}

// EgressContext is the content-free input shared privacy/receipt machinery
// needs before provider I/O. It names audience shape but never body text,
// filenames, mention labels, or credentials.
type EgressContext struct {
	Provider       string       `json:"provider"`
	Account        string       `json:"account"`
	Profile        string       `json:"profile"`
	ProjectID      string       `json:"project_id"`
	ArtifactKind   ArtifactKind `json:"artifact_kind"`
	Visibility     Visibility   `json:"visibility"`
	HasAttachments bool         `json:"has_attachments"`
	HasMentions    bool         `json:"has_mentions"`
}

// Preview is the complete deterministic outbound mapping. Its digest binds a
// future approval, outbox operation, provider response, and receipt to the
// exact source revision and writes reviewed here.
type Preview struct {
	SchemaVersion   int           `json:"schema_version"`
	BindingID       string        `json:"binding_id"`
	Connection      ConnectionRef `json:"connection"`
	SourceKind      ArtifactKind  `json:"source_kind"`
	SourceID        string        `json:"source_id"`
	SourceRevision  string        `json:"source_revision"`
	Target          TargetRef     `json:"target"`
	Operation       Operation     `json:"operation"`
	RemoteKind      string        `json:"remote_kind"`
	RemoteContainer string        `json:"remote_container"`
	Direction       Direction     `json:"direction"`
	Authority       AuthorityMode `json:"authority"`
	MappingVersion  string        `json:"mapping_version"`
	Writes          []FieldWrite  `json:"writes"`
	Coercions       []Coercion    `json:"coercions"`
	Losses          []Loss        `json:"losses"`
	Egress          EgressContext `json:"egress"`
	Blocked         bool          `json:"blocked"`
	Digest          string        `json:"digest"`
}

// PreviewProjection validates current capability evidence and emits every
// outbound value or an explicit loss. Provider I/O must consume the approved
// preview; independently recomputing the mapping would break review binding.
func PreviewProjection(source Source, binding Binding, caps Capabilities, operation Operation) (Preview, error) {
	if err := validateSource(source); err != nil {
		return Preview{}, err
	}
	if err := ValidateBinding(binding); err != nil {
		return Preview{}, err
	}
	if err := ValidateCapabilities(caps); err != nil {
		return Preview{}, err
	}
	if !validOperation(operation) {
		return Preview{}, fmt.Errorf("invalid operation %q", operation)
	}
	if !outboundOperation(operation) {
		return Preview{}, fmt.Errorf("operation %q is not an outbound mapping operation", operation)
	}
	if !operationForKind(operation, source.Kind) {
		return Preview{}, fmt.Errorf("operation %q is invalid for %s", operation, source.Kind)
	}
	if operation == OperationCreate && source.Kind == ArtifactComment && strings.TrimSpace(source.ParentID) != "" {
		return Preview{}, fmt.Errorf("a Comment with a parent must use the reply operation")
	}
	if caps.Provider != binding.Connection.Provider {
		return Preview{}, fmt.Errorf("capabilities provider %q does not match connection provider %q", caps.Provider, binding.Connection.Provider)
	}
	if source.Target.ProjectID != binding.LocalProjectID {
		return Preview{}, fmt.Errorf("binding project %q does not match source project %q", binding.LocalProjectID, source.Target.ProjectID)
	}
	if binding.Direction == DirectionPull {
		return Preview{}, fmt.Errorf("binding %q is pull-only; outbound %q is refused", binding.ID, operation)
	}

	mapping, ok := binding.Mapping.Kinds[source.Kind]
	if !ok {
		return Preview{}, fmt.Errorf("mapping has no %s kind", source.Kind)
	}
	resource, ok := caps.Resources[source.Kind]
	if !ok {
		return Preview{}, fmt.Errorf("provider %q advertises no %s capability", caps.Provider, source.Kind)
	}
	if !containsString(resource.RemoteKinds, mapping.RemoteKind) {
		return Preview{}, fmt.Errorf("remote kind %q is not advertised for %s", mapping.RemoteKind, source.Kind)
	}
	opCapability, ok := resource.Operations[operation]
	if !ok || !writable(opCapability.Support) {
		state := SupportUnsupported
		if ok {
			state = opCapability.Support
		}
		return Preview{}, fmt.Errorf("operation %q is %s for %s as %q", operation, state, source.Kind, mapping.RemoteKind)
	}

	preview := Preview{
		SchemaVersion: SchemaVersion, BindingID: binding.ID, Connection: binding.Connection,
		SourceKind: source.Kind, SourceID: source.ID, SourceRevision: source.Revision,
		Target: source.Target, Operation: operation, RemoteKind: mapping.RemoteKind,
		RemoteContainer: binding.RemoteContainer, Direction: binding.Direction,
		Authority: binding.Authority, MappingVersion: binding.Mapping.Version,
		Writes: []FieldWrite{}, Coercions: []Coercion{}, Losses: []Loss{},
		Egress: EgressContext{
			Provider: binding.Connection.Provider, Account: binding.Connection.Account,
			Profile: binding.Connection.Profile, ProjectID: source.Target.ProjectID,
			ArtifactKind: source.Kind, Visibility: source.Visibility,
			HasAttachments: len(source.Attachments) > 0, HasMentions: len(source.Mentions) > 0,
		},
	}
	if opCapability.Support == SupportPartial {
		preview.addLoss("partial_capability", Field(""), operation, false, opCapability.Reason)
	}

	required := requiredFieldSet(mapping.Required)
	if operation == OperationCreate || operation == OperationEdit || operation == OperationReply {
		required[FieldVisibility] = true
		required[FieldBody] = true
	}
	if operation == OperationReply {
		required[FieldParent] = true
		if source.Kind != ArtifactComment || strings.TrimSpace(source.ParentID) == "" {
			preview.addLoss("missing_required_value", FieldParent, operation, true, "a reply requires a parent comment id")
		}
	}
	if operation == OperationReact {
		required[FieldReactions] = true
		if len(source.Reactions) == 0 {
			preview.addLoss("missing_required_value", FieldReactions, operation, true, "a reaction operation requires at least one reaction")
		}
	}
	if operation == OperationResolve {
		required[FieldResolved] = true
	}

	for _, value := range sourceFieldValues(source, operation) {
		remoteField := strings.TrimSpace(mapping.Fields[value.Field])
		if remoteField == "" {
			preview.addLoss("unmapped_field", value.Field, "", required[value.Field], "field has no provider mapping")
			continue
		}
		fieldCapability, ok := resource.Fields[remoteField]
		if !ok || !writable(fieldCapability.Support) {
			state := SupportUnsupported
			if ok {
				state = fieldCapability.Support
			}
			preview.addLoss("unsupported_field", value.Field, "", required[value.Field], fmt.Sprintf("provider field %q is %s", remoteField, state))
			continue
		}

		mappedValue := value.Value
		if values, configured := mapping.ValueMappings[value.Field]; configured {
			translated, exists := values[mappedValue]
			if !exists {
				preview.addLoss("unmapped_value", value.Field, "", required[value.Field], fmt.Sprintf("value %q has no configured provider mapping", mappedValue))
				continue
			}
			if translated != mappedValue {
				preview.Coercions = append(preview.Coercions, Coercion{Field: value.Field, From: mappedValue, To: translated, Reason: "saved value mapping"})
			}
			mappedValue = translated
		}
		if len(fieldCapability.AllowedValues) > 0 && !containsString(fieldCapability.AllowedValues, mappedValue) {
			preview.addLoss("disallowed_value", value.Field, "", required[value.Field], fmt.Sprintf("provider field %q does not advertise value %q", remoteField, mappedValue))
			continue
		}
		preview.Writes = append(preview.Writes, FieldWrite{LocalField: value.Field, RemoteField: remoteField, Value: mappedValue})
		if fieldCapability.Support == SupportPartial {
			preview.addLoss("partial_field", value.Field, "", false, fieldCapability.Reason)
		}
	}

	for _, field := range sortedRequired(required) {
		if !sourceHasField(source, operation, field) && !previewHasLoss(preview.Losses, field) {
			preview.addLoss("missing_required_value", field, "", true, "required field has no source value")
		}
	}
	for _, loss := range preview.Losses {
		if loss.Severity == LossBlocking {
			preview.Blocked = true
			break
		}
	}
	digest, err := previewDigest(preview)
	if err != nil {
		return Preview{}, err
	}
	preview.Digest = digest
	return preview, nil
}

// ValidatePreviewForPush is the last pure check before an outbox worker hands
// a preview to Adapter.Push. It refuses blocked or tampered previews; runtime
// privacy approval and idempotency checks remain the engine's responsibility.
func ValidatePreviewForPush(preview Preview) error {
	if preview.SchemaVersion <= 0 || preview.SchemaVersion > SchemaVersion {
		return fmt.Errorf("unsupported preview schema version %d", preview.SchemaVersion)
	}
	if preview.Blocked {
		return fmt.Errorf("preview %q is blocked by mapping loss", preview.BindingID)
	}
	if strings.TrimSpace(preview.BindingID) == "" || strings.TrimSpace(preview.SourceID) == "" || strings.TrimSpace(preview.SourceRevision) == "" {
		return fmt.Errorf("preview binding, source id, and source revision are required")
	}
	if strings.TrimSpace(preview.Digest) == "" {
		return fmt.Errorf("preview digest is required")
	}
	want, err := previewDigest(preview)
	if err != nil {
		return err
	}
	if preview.Digest != want {
		return fmt.Errorf("preview digest mismatch")
	}
	return nil
}

func ValidateNote(document NoteDocument, revision NoteRevision) error {
	if strings.TrimSpace(document.ID) == "" {
		return fmt.Errorf("note document id is required")
	}
	if err := validateTarget(document.Target); err != nil {
		return fmt.Errorf("note target: %w", err)
	}
	if !validVisibility(document.Visibility) {
		return fmt.Errorf("invalid note visibility %q", document.Visibility)
	}
	if err := validateAuthor(document.CreatedBy); err != nil {
		return fmt.Errorf("note creator: %w", err)
	}
	if document.CreatedAt.IsZero() {
		return fmt.Errorf("note created_at is required")
	}
	if strings.TrimSpace(revision.ID) == "" || strings.TrimSpace(revision.DocumentID) == "" {
		return fmt.Errorf("note revision id and document id are required")
	}
	if revision.DocumentID != document.ID {
		return fmt.Errorf("note revision document %q does not match %q", revision.DocumentID, document.ID)
	}
	if document.CurrentRevision != revision.ID {
		return fmt.Errorf("note revision %q is not current revision %q", revision.ID, document.CurrentRevision)
	}
	if strings.TrimSpace(revision.BodyHash) == "" {
		return fmt.Errorf("note body hash is required")
	}
	if err := validateAuthor(revision.Author); err != nil {
		return fmt.Errorf("note revision author: %w", err)
	}
	if revision.CreatedAt.IsZero() {
		return fmt.Errorf("note revision created_at is required")
	}
	if err := validateProvenance(revision.Provenance); err != nil {
		return fmt.Errorf("note revision provenance: %w", err)
	}
	return validatePortableRefs(revision.Mentions, revision.Attachments, nil)
}

func ValidateComment(thread CommentThread, entry CommentEntry) error {
	if strings.TrimSpace(thread.ID) == "" {
		return fmt.Errorf("comment thread id is required")
	}
	if err := validateTarget(thread.Target); err != nil {
		return fmt.Errorf("comment target: %w", err)
	}
	if !validVisibility(thread.Visibility) {
		return fmt.Errorf("invalid comment visibility %q", thread.Visibility)
	}
	for _, watcher := range thread.Watchers {
		if err := validateAuthor(watcher); err != nil {
			return fmt.Errorf("comment watcher: %w", err)
		}
	}
	if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.ThreadID) == "" || strings.TrimSpace(entry.Revision) == "" {
		return fmt.Errorf("comment entry id, thread id, and revision are required")
	}
	if entry.ThreadID != thread.ID {
		return fmt.Errorf("comment entry thread %q does not match %q", entry.ThreadID, thread.ID)
	}
	if err := validateAuthor(entry.Author); err != nil {
		return fmt.Errorf("comment author: %w", err)
	}
	if entry.CreatedAt.IsZero() {
		return fmt.Errorf("comment created_at is required")
	}
	if entry.EditedAt != nil && entry.EditedAt.Before(entry.CreatedAt) {
		return fmt.Errorf("comment edited_at precedes created_at")
	}
	if err := validateProvenance(entry.Provenance); err != nil {
		return fmt.Errorf("comment provenance: %w", err)
	}
	return validatePortableRefs(entry.Mentions, entry.Attachments, entry.Reactions)
}

func ValidateBinding(binding Binding) error {
	if strings.TrimSpace(binding.ID) == "" {
		return fmt.Errorf("binding id is required")
	}
	if strings.TrimSpace(binding.Connection.Provider) == "" || strings.TrimSpace(binding.Connection.Account) == "" || strings.TrimSpace(binding.Connection.Profile) == "" {
		return fmt.Errorf("connection provider, account, and Profile are required")
	}
	if err := validateConnectionEndpoint(binding.Connection.Endpoint); err != nil {
		return err
	}
	if strings.TrimSpace(binding.LocalProjectID) == "" || strings.TrimSpace(binding.RemoteContainer) == "" {
		return fmt.Errorf("local project id and remote container are required")
	}
	if !validDirection(binding.Direction) {
		return fmt.Errorf("invalid direction %q", binding.Direction)
	}
	if !validAuthority(binding.Authority) {
		return fmt.Errorf("invalid authority %q", binding.Authority)
	}
	if binding.Authority == AuthorityExternalPrimary && binding.Direction == DirectionPush {
		return fmt.Errorf("external-primary binding cannot be push-only")
	}
	if strings.TrimSpace(binding.Mapping.Version) == "" || len(binding.Mapping.Kinds) == 0 {
		return fmt.Errorf("mapping version and at least one kind are required")
	}
	for kind, mapping := range binding.Mapping.Kinds {
		if !validArtifactKind(kind) {
			return fmt.Errorf("mapping contains invalid artifact kind %q; only note and comment are allowed", kind)
		}
		if strings.TrimSpace(mapping.RemoteKind) == "" {
			return fmt.Errorf("mapping for %s requires a remote kind", kind)
		}
		seenRemote := map[string]Field{}
		for field, remote := range mapping.Fields {
			if !validFieldForKind(field, kind) {
				return fmt.Errorf("field %q is invalid for %s", field, kind)
			}
			remote = strings.TrimSpace(remote)
			if remote == "" {
				continue
			}
			if prior, exists := seenRemote[remote]; exists && prior != field {
				return fmt.Errorf("mapping for %s maps both %s and %s to remote field %q", kind, prior, field, remote)
			}
			seenRemote[remote] = field
		}
		seenRequired := map[Field]bool{}
		for _, field := range mapping.Required {
			if !validFieldForKind(field, kind) {
				return fmt.Errorf("required field %q is invalid for %s", field, kind)
			}
			if seenRequired[field] {
				return fmt.Errorf("required field %q is duplicated for %s", field, kind)
			}
			seenRequired[field] = true
		}
		for field, values := range mapping.ValueMappings {
			if strings.TrimSpace(mapping.Fields[field]) == "" {
				return fmt.Errorf("value mapping for %s.%s requires a remote field mapping", kind, field)
			}
			for local, remote := range values {
				if strings.TrimSpace(local) == "" || strings.TrimSpace(remote) == "" {
					return fmt.Errorf("value mapping for %s.%s contains an empty value", kind, field)
				}
			}
		}
	}
	return nil
}

func validateConnectionEndpoint(endpoint string) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("connection endpoint is invalid")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("connection endpoint must not contain credentials, query, or fragment")
	}
	if parsed.Scheme != "" && parsed.Host == "" {
		return fmt.Errorf("connection endpoint with scheme %q requires a host", parsed.Scheme)
	}
	return nil
}

func ValidateCapabilities(caps Capabilities) error {
	if caps.SchemaVersion <= 0 || caps.SchemaVersion > SchemaVersion {
		return fmt.Errorf("unsupported capability schema version %d", caps.SchemaVersion)
	}
	if strings.TrimSpace(caps.Provider) == "" || strings.TrimSpace(caps.EvidenceRevision) == "" {
		return fmt.Errorf("capabilities provider and evidence revision are required")
	}
	if len(caps.Resources) == 0 {
		return fmt.Errorf("provider %q advertises no collaboration resources", caps.Provider)
	}
	for kind, resource := range caps.Resources {
		if !validArtifactKind(kind) {
			return fmt.Errorf("capabilities contain invalid artifact kind %q; Board Messages and Agent Chat are not collaboration artifacts", kind)
		}
		if err := uniqueNonEmpty("remote kind", resource.RemoteKinds); err != nil {
			return fmt.Errorf("%s capability: %w", kind, err)
		}
		if len(resource.RemoteKinds) == 0 {
			return fmt.Errorf("%s capability advertises no remote kinds", kind)
		}
		for operation, capability := range resource.Operations {
			if !validOperation(operation) {
				return fmt.Errorf("%s capability contains invalid operation %q", kind, operation)
			}
			if err := validateCapability(capability); err != nil {
				return fmt.Errorf("%s operation %s: %w", kind, operation, err)
			}
		}
		for remoteField, capability := range resource.Fields {
			if strings.TrimSpace(remoteField) == "" {
				return fmt.Errorf("%s capability contains an empty remote field", kind)
			}
			if err := validateCapability(capability.Capability); err != nil {
				return fmt.Errorf("%s field %s: %w", kind, remoteField, err)
			}
			if err := uniqueNonEmpty("allowed value", capability.AllowedValues); err != nil {
				return fmt.Errorf("%s field %s: %w", kind, remoteField, err)
			}
		}
		for feature, capability := range resource.Features {
			if !validFeature(feature) {
				return fmt.Errorf("%s capability contains invalid feature %q", kind, feature)
			}
			if err := validateCapability(capability); err != nil {
				return fmt.Errorf("%s feature %s: %w", kind, feature, err)
			}
		}
	}
	return nil
}

func validateSource(source Source) error {
	if !validArtifactKind(source.Kind) {
		return fmt.Errorf("invalid artifact kind %q; only note and comment are syncable, not Board Messages or Agent Chat", source.Kind)
	}
	if strings.TrimSpace(source.ID) == "" || strings.TrimSpace(source.Revision) == "" {
		return fmt.Errorf("source id and revision are required")
	}
	if err := validateTarget(source.Target); err != nil {
		return err
	}
	if !validVisibility(source.Visibility) {
		return fmt.Errorf("invalid visibility %q", source.Visibility)
	}
	if source.Kind == ArtifactNote && (source.ParentID != "" || len(source.Reactions) > 0 || source.Resolved) {
		return fmt.Errorf("a Note cannot carry Comment parent, reaction, or resolution semantics")
	}
	if source.Kind == ArtifactComment && source.Title != "" {
		return fmt.Errorf("a Comment cannot carry a Note title")
	}
	if err := validateProvenance(source.Provenance); err != nil {
		return err
	}
	return validatePortableRefs(source.Mentions, source.Attachments, source.Reactions)
}

func validateTarget(target TargetRef) error {
	if !validTargetKind(target.Kind) {
		return fmt.Errorf("invalid target kind %q; Notes and Comments attach only to projects, Campaigns, or Missions", target.Kind)
	}
	if strings.TrimSpace(target.ProjectID) == "" || strings.TrimSpace(target.ObjectID) == "" {
		return fmt.Errorf("target project id and object id are required")
	}
	return nil
}

func validateAuthor(author AuthorRef) error {
	if !validAuthorKind(author.Kind) || strings.TrimSpace(author.ID) == "" {
		return fmt.Errorf("author kind and stable id are required")
	}
	if author.Kind == AuthorProviderUser && (strings.TrimSpace(author.Provider) == "" || strings.TrimSpace(author.Account) == "") {
		return fmt.Errorf("provider author requires provider and account")
	}
	return nil
}

func validateProvenance(provenance Provenance) error {
	if provenance.Origin != OriginLocal && provenance.Origin != OriginLegacy && provenance.Origin != OriginProvider {
		return fmt.Errorf("invalid provenance origin %q", provenance.Origin)
	}
	if provenance.Origin == OriginProvider && (strings.TrimSpace(provenance.Provider) == "" || strings.TrimSpace(provenance.Account) == "" || strings.TrimSpace(provenance.RemoteID) == "") {
		return fmt.Errorf("provider provenance requires provider, account, and remote id")
	}
	return nil
}

func validatePortableRefs(mentions []MentionRef, attachments []AttachmentRef, reactions []ReactionRef) error {
	for _, mention := range mentions {
		if strings.TrimSpace(mention.ID) == "" {
			return fmt.Errorf("mention id is required")
		}
		if err := validateAuthor(mention.Author); err != nil {
			return fmt.Errorf("mention author: %w", err)
		}
	}
	for _, attachment := range attachments {
		if strings.TrimSpace(attachment.ID) == "" || strings.TrimSpace(attachment.Name) == "" || strings.TrimSpace(attachment.Digest) == "" || attachment.SizeBytes < 0 {
			return fmt.Errorf("attachment id, name, non-negative size, and digest are required")
		}
	}
	for _, reaction := range reactions {
		if strings.TrimSpace(reaction.Key) == "" {
			return fmt.Errorf("reaction key is required")
		}
		if err := validateAuthor(reaction.Actor); err != nil {
			return fmt.Errorf("reaction actor: %w", err)
		}
	}
	return nil
}

type sourceFieldValue struct {
	Field Field
	Value string
}

func sourceFieldValues(source Source, operation Operation) []sourceFieldValue {
	switch operation {
	case OperationDelete:
		return nil
	case OperationReact:
		if len(source.Reactions) == 0 {
			return nil
		}
		return []sourceFieldValue{{Field: FieldReactions, Value: canonicalJSON(sortedReactions(source.Reactions))}}
	case OperationResolve:
		return []sourceFieldValue{{Field: FieldResolved, Value: strconv.FormatBool(source.Resolved)}}
	}
	values := []sourceFieldValue{{Field: FieldBody, Value: source.Body}, {Field: FieldVisibility, Value: string(source.Visibility)}}
	if source.Kind == ArtifactNote && source.Title != "" {
		values = append(values, sourceFieldValue{Field: FieldTitle, Value: source.Title})
	}
	if operation == OperationReply && source.Kind == ArtifactComment && source.ParentID != "" {
		values = append(values, sourceFieldValue{Field: FieldParent, Value: source.ParentID})
	}
	if len(source.Mentions) > 0 {
		values = append(values, sourceFieldValue{Field: FieldMentions, Value: canonicalJSON(sortedMentions(source.Mentions))})
	}
	if len(source.Attachments) > 0 {
		values = append(values, sourceFieldValue{Field: FieldAttachments, Value: canonicalJSON(sortedAttachments(source.Attachments))})
	}
	sort.SliceStable(values, func(i, j int) bool { return fieldOrder(values[i].Field) < fieldOrder(values[j].Field) })
	return values
}

func (preview *Preview) addLoss(class string, field Field, operation Operation, blocking bool, reason string) {
	severity := LossAdvisory
	if blocking {
		severity = LossBlocking
	}
	preview.Losses = append(preview.Losses, Loss{Field: field, Operation: operation, Severity: severity, LossClass: class, Reason: reason})
}

func previewDigest(preview Preview) (string, error) {
	preview.Digest = ""
	b, err := json.Marshal(preview)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func canonicalJSON(value any) string {
	b, _ := json.Marshal(value)
	return string(b)
}

func sourceHasField(source Source, operation Operation, field Field) bool {
	for _, value := range sourceFieldValues(source, operation) {
		if value.Field == field {
			return true
		}
	}
	return false
}

func previewHasLoss(losses []Loss, field Field) bool {
	for _, loss := range losses {
		if loss.Field == field {
			return true
		}
	}
	return false
}

func requiredFieldSet(fields []Field) map[Field]bool {
	out := make(map[Field]bool, len(fields)+2)
	for _, field := range fields {
		out[field] = true
	}
	return out
}

func sortedRequired(required map[Field]bool) []Field {
	out := make([]Field, 0, len(required))
	for field := range required {
		out = append(out, field)
	}
	sort.Slice(out, func(i, j int) bool { return fieldOrder(out[i]) < fieldOrder(out[j]) })
	return out
}

func fieldOrder(field Field) int {
	order := map[Field]int{
		FieldTitle: 0, FieldBody: 1, FieldVisibility: 2, FieldParent: 3,
		FieldMentions: 4, FieldAttachments: 5, FieldReactions: 6, FieldResolved: 7,
	}
	if value, ok := order[field]; ok {
		return value
	}
	return len(order)
}

func sortedMentions(in []MentionRef) []MentionRef {
	out := cloneMentions(in)
	sort.Slice(out, func(i, j int) bool {
		return strings.Join([]string{out[i].ID, string(out[i].Author.Kind), out[i].Author.Provider, out[i].Author.Account, out[i].Author.ID}, "\x00") <
			strings.Join([]string{out[j].ID, string(out[j].Author.Kind), out[j].Author.Provider, out[j].Author.Account, out[j].Author.ID}, "\x00")
	})
	return out
}

func sortedAttachments(in []AttachmentRef) []AttachmentRef {
	out := cloneAttachments(in)
	sort.Slice(out, func(i, j int) bool {
		return strings.Join([]string{out[i].ID, out[i].Digest, out[i].Name, strconv.FormatInt(out[i].SizeBytes, 10)}, "\x00") <
			strings.Join([]string{out[j].ID, out[j].Digest, out[j].Name, strconv.FormatInt(out[j].SizeBytes, 10)}, "\x00")
	})
	return out
}

func sortedReactions(in []ReactionRef) []ReactionRef {
	out := cloneReactions(in)
	sort.Slice(out, func(i, j int) bool {
		return strings.Join([]string{out[i].Key, string(out[i].Actor.Kind), out[i].Actor.Provider, out[i].Actor.Account, out[i].Actor.ID}, "\x00") <
			strings.Join([]string{out[j].Key, string(out[j].Actor.Kind), out[j].Actor.Provider, out[j].Actor.Account, out[j].Actor.ID}, "\x00")
	})
	return out
}

func cloneMentions(in []MentionRef) []MentionRef          { return append([]MentionRef(nil), in...) }
func cloneAttachments(in []AttachmentRef) []AttachmentRef { return append([]AttachmentRef(nil), in...) }
func cloneReactions(in []ReactionRef) []ReactionRef       { return append([]ReactionRef(nil), in...) }

func validateCapability(capability Capability) error {
	if !validSupport(capability.Support) {
		return fmt.Errorf("invalid support state %q", capability.Support)
	}
	if capability.Support != SupportSupported && strings.TrimSpace(capability.Reason) == "" {
		return fmt.Errorf("support state %q requires a reason", capability.Support)
	}
	return nil
}

// ValidateCapability exposes the shared Connections support-state contract to
// sibling capabilities such as Planning Sync. One vocabulary and validator
// prevents private-resource support from drifting between content types.
func ValidateCapability(capability Capability) error {
	return validateCapability(capability)
}

func uniqueNonEmpty(label string, values []string) error {
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return fmt.Errorf("%s is empty", label)
		}
		if seen[value] {
			return fmt.Errorf("duplicate %s %q", label, value)
		}
		seen[value] = true
	}
	return nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func writable(support Support) bool {
	return support == SupportSupported || support == SupportPartial || support == SupportWriteOnly
}

func validTargetKind(kind TargetKind) bool {
	return kind == TargetProject || kind == TargetCampaign || kind == TargetMission
}

func validArtifactKind(kind ArtifactKind) bool {
	return kind == ArtifactNote || kind == ArtifactComment
}

func validAuthorKind(kind AuthorKind) bool {
	return kind == AuthorHuman || kind == AuthorAgent || kind == AuthorProviderUser || kind == AuthorUnknown
}

func validVisibility(visibility Visibility) bool {
	return visibility == VisibilityPrivate || visibility == VisibilityProject || visibility == VisibilityShared
}

func validDirection(direction Direction) bool {
	return direction == DirectionPush || direction == DirectionPull || direction == DirectionBoth
}

func validAuthority(authority AuthorityMode) bool {
	return authority == AuthorityLocalPrimary || authority == AuthorityExternalPrimary || authority == AuthorityBidirectional
}

func validOperation(operation Operation) bool {
	return operation == OperationRead || operation == OperationCreate || operation == OperationEdit || operation == OperationDelete || operation == OperationReply || operation == OperationReact || operation == OperationResolve
}

func outboundOperation(operation Operation) bool {
	return operation != OperationRead && validOperation(operation)
}

func operationForKind(operation Operation, kind ArtifactKind) bool {
	if kind == ArtifactNote {
		return operation == OperationCreate || operation == OperationEdit || operation == OperationDelete
	}
	return kind == ArtifactComment && outboundOperation(operation)
}

func validSupport(support Support) bool {
	return support == SupportSupported || support == SupportPartial || support == SupportReadOnly || support == SupportWriteOnly || support == SupportUnsupported
}

func validFeature(feature Feature) bool {
	switch feature {
	case FeatureRevisionHistory, FeaturePreconditions, FeatureReactions,
		FeatureMentions, FeatureAttachments, FeaturePermissions, FeatureWatchers,
		FeatureWebhooks, FeatureCursors, FeatureOfflineWrites,
		FeaturePrivateResources, FeatureIdempotency, FeatureTombstones,
		FeatureRichText, FeatureDeepLinks:
		return true
	default:
		return false
	}
}

func validFieldForKind(field Field, kind ArtifactKind) bool {
	switch field {
	case FieldBody, FieldVisibility, FieldMentions, FieldAttachments:
		return true
	case FieldTitle:
		return kind == ArtifactNote
	case FieldParent, FieldReactions, FieldResolved:
		return kind == ArtifactComment
	default:
		return false
	}
}
