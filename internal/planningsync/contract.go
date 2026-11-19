// Package planningsync defines the provider-neutral planning projection
// contract and composes it with the shared Connections operations substrate.
// Provider transport remains behind collabsync.CapabilityOperationsAdapter;
// this package does not contain provider-specific request code.
package planningsync

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// ObjectKind is a canonical Commandem planning level.
type ObjectKind string

const (
	KindProject  ObjectKind = "project"
	KindCampaign ObjectKind = "campaign"
	KindMission  ObjectKind = "mission"
	KindTask     ObjectKind = "task"
)

// Field is a canonical planning field. Provider property names belong in a
// MappingProfile, never in PlanningObject.
type Field string

const (
	FieldTitle        Field = "title"
	FieldDescription  Field = "description"
	FieldStatus       Field = "status"
	FieldParent       Field = "parent"
	FieldOrder        Field = "order"
	FieldDue          Field = "due"
	FieldPlannedStart Field = "planned_start"
	FieldPlannedEnd   Field = "planned_end"
	FieldPriority     Field = "priority"
	FieldEstimate     Field = "estimate"
	FieldDependencies Field = "dependencies"
	FieldLabels       Field = "labels"
	FieldAssignee     Field = "assignee"
	FieldDesign       Field = "design"
)

// RelationKind names a typed edge between planning objects.
type RelationKind string

const (
	RelationDependsOn RelationKind = "depends_on"
	RelationBlocks    RelationKind = "blocks"
	RelationRelated   RelationKind = "related"
)

// AuthorityMode identifies which side is allowed to author mapped state.
type AuthorityMode string

const (
	AuthorityLocalPrimary    AuthorityMode = "local_primary"
	AuthorityExternalPrimary AuthorityMode = "external_primary"
	AuthorityBidirectional   AuthorityMode = "bidirectional"
)

// Direction is the data flow enabled for one binding. It remains distinct
// from authority: a bidirectional transport may still be locally authoritative.
type Direction string

const (
	DirectionExport        Direction = "export"
	DirectionImport        Direction = "import"
	DirectionBidirectional Direction = "bidirectional"
)

// Operation is one provider mutation or lifecycle capability.
type Operation string

const (
	OperationCreate     Operation = "create"
	OperationUpdate     Operation = "update"
	OperationArchive    Operation = "archive"
	OperationDelete     Operation = "delete"
	OperationTransition Operation = "transition"
)

// ProjectionMode states how a canonical object is represented remotely. A
// managed block is an adapter-owned region inside a parent field (for example,
// a checklist in an issue body), not an independent remote object.
type ProjectionMode string

const (
	ProjectionObject       ProjectionMode = "object"
	ProjectionProperty     ProjectionMode = "property"
	ProjectionManagedBlock ProjectionMode = "managed_block"
)

// ObjectRef is a durable local planning identity. ID is never a title or a
// display position.
type ObjectRef struct {
	Project string     `json:"project"`
	Kind    ObjectKind `json:"kind"`
	ID      string     `json:"id"`
}

// Relation is a typed local edge. Targets retain their full identity so two
// projects with similar display labels cannot be confused.
type Relation struct {
	Kind   RelationKind `json:"kind"`
	Target ObjectRef    `json:"target"`
}

// PlanningObject is one immutable local revision presented for projection.
// Empty field values are not writes; populated values must be written or
// reported as loss by PreviewProjection.
type PlanningObject struct {
	Ref       ObjectRef        `json:"ref"`
	Parent    *ObjectRef       `json:"parent,omitempty"`
	Revision  string           `json:"revision"`
	Fields    map[Field]string `json:"fields,omitempty"`
	Relations []Relation       `json:"relations,omitempty"`
}

// RemoteObjectRef is an already-bound provider object. It is optional because
// create previews do not have a remote identity yet. When present, Source is
// the exact local object that owns the provider-scoped RemoteKind/RemoteID;
// this prevents a repository-local issue number from being reused for another
// Mission or silently applied to one of its Tasks.
type RemoteObjectRef struct {
	Source     ObjectRef `json:"source"`
	RemoteKind string    `json:"remote_kind"`
	RemoteID   string    `json:"remote_id"`
}

// ConnectionRef points at an already-authorized Connections account. It holds
// no credentials.
type ConnectionRef struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Profile  string `json:"profile"`
	Endpoint string `json:"endpoint,omitempty"`
}

// KindCapability describes one canonical kind as advertised by an adapter.
// RemoteKinds and remote field/relation names are provider vocabulary.
type KindCapability struct {
	RemoteKinds       []string            `json:"remote_kinds"`
	ProjectionModes   []ProjectionMode    `json:"projection_modes"`
	Operations        []Operation         `json:"operations"`
	WritableFields    []string            `json:"writable_fields"`
	WritableRelations []string            `json:"writable_relations,omitempty"`
	AllowedValues     map[string][]string `json:"allowed_values,omitempty"`
	SupportsParent    bool                `json:"supports_parent"`
	// PrivateResources reuses the Connections capability vocabulary so a
	// planning adapter cannot invent a more optimistic privacy boolean.
	PrivateResources collabsync.Capability `json:"private_resources"`
}

// Capabilities is an adapter's discovered, evidence-bound planning contract.
type Capabilities struct {
	Provider         string                        `json:"provider"`
	EvidenceRevision string                        `json:"evidence_revision"`
	Kinds            map[ObjectKind]KindCapability `json:"kinds"`
}

// KindMapping maps canonical fields and relations to one advertised provider
// representation. Value mappings make every coercion explicit in the preview.
type KindMapping struct {
	RemoteKind     string                      `json:"remote_kind"`
	ProjectionMode ProjectionMode              `json:"projection_mode"`
	ContainerField string                      `json:"container_field,omitempty"`
	Fields         map[Field]string            `json:"fields,omitempty"`
	Relations      map[RelationKind]string     `json:"relations,omitempty"`
	ValueMappings  map[Field]map[string]string `json:"value_mappings,omitempty"`
}

// MappingProfile is versioned so an approval or receipt can name the exact
// schema used. RequiredFields turn otherwise advisory loss into a blocked plan.
type MappingProfile struct {
	Version        string                     `json:"version"`
	Kinds          map[ObjectKind]KindMapping `json:"kinds"`
	RequiredFields map[ObjectKind][]Field     `json:"required_fields,omitempty"`
}

// Binding selects a connection, remote container, direction, authority, and
// mapping. Operational cursor/revision state belongs to the shared sync store.
type Binding struct {
	ID              string           `json:"id"`
	Connection      ConnectionRef    `json:"connection"`
	LocalProject    string           `json:"local_project"`
	RemoteContainer string           `json:"remote_container"`
	Direction       Direction        `json:"direction"`
	Authority       AuthorityMode    `json:"authority"`
	Mapping         MappingProfile   `json:"mapping"`
	RemoteObject    *RemoteObjectRef `json:"remote_object,omitempty"`
}

// FieldWrite is one exact provider property write shown in the preview.
type FieldWrite struct {
	LocalField  Field  `json:"local_field"`
	RemoteField string `json:"remote_field"`
	Value       string `json:"value"`
}

// RelationWrite is one exact provider relation write shown in the preview.
type RelationWrite struct {
	LocalRelation RelationKind `json:"local_relation"`
	RemoteType    string       `json:"remote_type"`
	Target        ObjectRef    `json:"target"`
}

// Coercion records an explicit reviewed value translation. It prevents a
// status/priority/estimate mapping from disappearing inside adapter code.
type Coercion struct {
	Field  Field  `json:"field"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// LossSeverity separates a visible advisory omission from a write-blocking
// loss selected by identity/hierarchy rules or RequiredFields.
type LossSeverity string

const (
	LossAdvisory LossSeverity = "advisory"
	LossBlocking LossSeverity = "blocking"
)

// Loss names exactly what the projection cannot represent.
type Loss struct {
	Field    Field        `json:"field"`
	Relation RelationKind `json:"relation,omitempty"`
	Target   *ObjectRef   `json:"target,omitempty"`
	Severity LossSeverity `json:"severity"`
	Reason   string       `json:"reason"`
}

// Preview is the deterministic result approved before an outbound operation.
// Digest binds approval to these exact ordered bytes.
type Preview struct {
	BindingID          string                `json:"binding_id"`
	Connection         ConnectionRef         `json:"connection"`
	Source             ObjectRef             `json:"source"`
	SourceRevision     string                `json:"source_revision"`
	Operation          Operation             `json:"operation"`
	RemoteKind         string                `json:"remote_kind"`
	RemoteObject       *RemoteObjectRef      `json:"remote_object,omitempty"`
	ProjectionMode     ProjectionMode        `json:"projection_mode"`
	Container          *ObjectRef            `json:"container,omitempty"`
	ContainerField     string                `json:"container_field,omitempty"`
	RemoteContainer    string                `json:"remote_container"`
	Direction          Direction             `json:"direction"`
	Authority          AuthorityMode         `json:"authority"`
	MappingVersion     string                `json:"mapping_version"`
	CapabilityEvidence string                `json:"capability_evidence"`
	PrivateResources   collabsync.Capability `json:"private_resources"`
	Writes             []FieldWrite          `json:"writes"`
	Relations          []RelationWrite       `json:"relations"`
	Coercions          []Coercion            `json:"coercions"`
	Losses             []Loss                `json:"losses"`
	Blocked            bool                  `json:"blocked"`
	Digest             string                `json:"digest"`
}

// PreviewProjection validates a binding against current capabilities and
// returns a stable, complete account of every populated local value. Provider
// I/O must consume the approved preview rather than re-projecting independently.
func PreviewProjection(source PlanningObject, binding Binding, caps Capabilities, operation Operation) (Preview, error) {
	if err := validateSource(source); err != nil {
		return Preview{}, err
	}
	if err := ValidateBinding(binding); err != nil {
		return Preview{}, err
	}
	if err := ValidateCapabilities(caps); err != nil {
		return Preview{}, err
	}
	if caps.Provider != binding.Connection.Provider {
		return Preview{}, fmt.Errorf("capabilities provider %q does not match connection provider %q", caps.Provider, binding.Connection.Provider)
	}
	if binding.LocalProject != source.Ref.Project {
		return Preview{}, fmt.Errorf("binding project %q does not match source project %q", binding.LocalProject, source.Ref.Project)
	}
	if binding.Direction == DirectionImport {
		return Preview{}, fmt.Errorf("binding %q is import-only; outbound %q is refused", binding.ID, operation)
	}
	if binding.Authority == AuthorityExternalPrimary {
		return Preview{}, fmt.Errorf("binding %q is external-primary; direct outbound %q is refused", binding.ID, operation)
	}

	mapping, ok := binding.Mapping.Kinds[source.Ref.Kind]
	if !ok {
		return Preview{}, fmt.Errorf("mapping has no %s kind", source.Ref.Kind)
	}
	capability, ok := caps.Kinds[source.Ref.Kind]
	if !ok {
		return Preview{}, fmt.Errorf("provider %q advertises no %s capability", caps.Provider, source.Ref.Kind)
	}
	if !containsString(capability.RemoteKinds, mapping.RemoteKind) {
		return Preview{}, fmt.Errorf("remote kind %q is not advertised for %s", mapping.RemoteKind, source.Ref.Kind)
	}
	if !containsProjectionMode(capability.ProjectionModes, mapping.ProjectionMode) {
		return Preview{}, fmt.Errorf("projection mode %q is not advertised for %s as %q", mapping.ProjectionMode, source.Ref.Kind, mapping.RemoteKind)
	}
	if mapping.ProjectionMode != ProjectionObject && source.Parent == nil {
		return Preview{}, fmt.Errorf("projection mode %q requires a parent container", mapping.ProjectionMode)
	}
	if mapping.ProjectionMode != ProjectionObject && !containsString(capability.WritableFields, mapping.ContainerField) {
		return Preview{}, fmt.Errorf("container field %q is not advertised as writable for %s", mapping.ContainerField, source.Ref.Kind)
	}
	if !containsOperation(capability.Operations, operation) {
		return Preview{}, fmt.Errorf("operation %q is not advertised for %s as %q", operation, source.Ref.Kind, mapping.RemoteKind)
	}
	if binding.RemoteObject != nil {
		// An object projection owns its own remote object. An embedded
		// projection (property/managed block) mutates its exact parent remote
		// object. Keeping both cases in the reviewed RemoteObjectRef prevents a
		// provider adapter from resolving a title or local ordinal after review.
		target := source.Ref
		if mapping.ProjectionMode != ProjectionObject {
			target = *source.Parent
		}
		if operation == OperationCreate && mapping.ProjectionMode == ProjectionObject {
			return Preview{}, fmt.Errorf("binding %q already owns remote %s %q; create is refused", binding.ID, binding.RemoteObject.RemoteKind, binding.RemoteObject.RemoteID)
		}
		if binding.RemoteObject.Source != target {
			return Preview{}, fmt.Errorf("binding %q remote object belongs to %s/%s, not target %s/%s", binding.ID, binding.RemoteObject.Source.Kind, binding.RemoteObject.Source.ID, target.Kind, target.ID)
		}
		if binding.RemoteObject.RemoteKind != mapping.RemoteKind {
			return Preview{}, fmt.Errorf("binding %q remote object kind %q does not match mapped kind %q", binding.ID, binding.RemoteObject.RemoteKind, mapping.RemoteKind)
		}
	}

	preview := Preview{
		BindingID:          binding.ID,
		Connection:         binding.Connection,
		Source:             source.Ref,
		SourceRevision:     source.Revision,
		Operation:          operation,
		RemoteKind:         mapping.RemoteKind,
		RemoteObject:       cloneRemoteObject(binding.RemoteObject),
		ProjectionMode:     mapping.ProjectionMode,
		ContainerField:     mapping.ContainerField,
		RemoteContainer:    binding.RemoteContainer,
		Direction:          binding.Direction,
		Authority:          binding.Authority,
		MappingVersion:     binding.Mapping.Version,
		CapabilityEvidence: caps.EvidenceRevision,
		PrivateResources:   capability.PrivateResources,
		Writes:             []FieldWrite{},
		Relations:          []RelationWrite{},
		Coercions:          []Coercion{},
		Losses:             []Loss{},
	}
	if mapping.ProjectionMode != ProjectionObject {
		container := *source.Parent
		preview.Container = &container
	}

	required := requiredFieldSet(binding.Mapping.RequiredFields[source.Ref.Kind])
	// A title is the portable identity label for a created remote planning
	// object. Losing it would create an unrecognizable object even when a user
	// forgot to mark it required explicitly.
	if operation == OperationCreate {
		required[FieldTitle] = true
		if strings.TrimSpace(source.Fields[FieldTitle]) == "" {
			preview.addLoss(FieldTitle, "a created planning object requires a local title", true, "", nil)
		}
	}

	fields := populatedFields(source.Fields)
	if source.Parent != nil && mapping.ProjectionMode == ProjectionObject {
		fields = append(fields, FieldParent)
		sortFields(fields)
	}
	for _, field := range fields {
		value := source.Fields[field]
		if field == FieldParent {
			value = source.Parent.ID
			if !capability.SupportsParent {
				preview.addLoss(field, "provider object kind does not support a parent", true, "", nil)
				continue
			}
		}
		remoteField := strings.TrimSpace(mapping.Fields[field])
		if remoteField == "" {
			preview.addLoss(field, "field has no provider mapping", required[field] || field == FieldParent, "", nil)
			continue
		}
		if !containsString(capability.WritableFields, remoteField) {
			preview.addLoss(field, fmt.Sprintf("mapped provider field %q is not writable", remoteField), required[field] || field == FieldParent, "", nil)
			continue
		}
		if values, configured := mapping.ValueMappings[field]; configured {
			mapped, exists := values[value]
			if !exists {
				preview.addLoss(field, fmt.Sprintf("value %q has no configured provider mapping", value), required[field], "", nil)
				continue
			}
			if mapped != value {
				preview.Coercions = append(preview.Coercions, Coercion{Field: field, From: value, To: mapped, Reason: "saved value mapping"})
			}
			value = mapped
		}
		if allowed := capability.AllowedValues[remoteField]; len(allowed) > 0 && !containsString(allowed, value) {
			preview.addLoss(field, fmt.Sprintf("provider field %q does not advertise value %q", remoteField, value), required[field], "", nil)
			continue
		}
		preview.Writes = append(preview.Writes, FieldWrite{LocalField: field, RemoteField: remoteField, Value: value})
	}

	relations := append([]Relation(nil), source.Relations...)
	sort.Slice(relations, func(i, j int) bool { return relationLess(relations[i], relations[j]) })
	for _, relation := range relations {
		remoteType := strings.TrimSpace(mapping.Relations[relation.Kind])
		if remoteType == "" {
			target := relation.Target
			preview.addLoss(FieldDependencies, "relation has no provider mapping", required[FieldDependencies], relation.Kind, &target)
			continue
		}
		if !containsString(capability.WritableRelations, remoteType) {
			target := relation.Target
			preview.addLoss(FieldDependencies, fmt.Sprintf("mapped provider relation %q is not writable", remoteType), required[FieldDependencies], relation.Kind, &target)
			continue
		}
		preview.Relations = append(preview.Relations, RelationWrite{LocalRelation: relation.Kind, RemoteType: remoteType, Target: relation.Target})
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

// VerifyApprovalDigest proves that an approval names the exact preview that is
// about to be consumed. It deliberately has no replay store: durable approval
// consumption and duplicate-event suppression belong to Mission 609's shared
// synchronization substrate.
func VerifyApprovalDigest(preview Preview, approvedDigest string) error {
	if err := ValidatePreviewIntegrity(preview); err != nil {
		return err
	}
	if !validDigest(approvedDigest) {
		return fmt.Errorf("planning approval digest is malformed")
	}
	if subtle.ConstantTimeCompare([]byte(preview.Digest), []byte(approvedDigest)) != 1 {
		return fmt.Errorf("planning approval does not match this preview")
	}
	return nil
}

// ValidatePreviewIntegrity verifies the projection's self-digest without
// treating that digest as a separate human approval. Review surfaces use this
// before constructing the larger privacy/authority proof.
func ValidatePreviewIntegrity(preview Preview) error {
	if preview.Blocked {
		return fmt.Errorf("planning preview is blocked by %d loss(es)", len(preview.Losses))
	}
	want, err := previewDigest(preview)
	if err != nil {
		return err
	}
	if !validDigest(want) || !validDigest(preview.Digest) {
		return fmt.Errorf("planning approval digest is malformed")
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(preview.Digest)) != 1 {
		return fmt.Errorf("planning preview changed after its digest was computed")
	}
	for _, loss := range preview.Losses {
		if loss.Severity == LossBlocking {
			return fmt.Errorf("planning preview is blocked by a declared blocking loss")
		}
	}
	return nil
}

// ValidateBinding checks provider-neutral binding invariants without requiring
// network access or adapter code.
func ValidateBinding(binding Binding) error {
	if strings.TrimSpace(binding.ID) == "" {
		return fmt.Errorf("binding id is required")
	}
	if strings.TrimSpace(binding.Connection.Provider) == "" {
		return fmt.Errorf("connection provider is required")
	}
	if strings.TrimSpace(binding.Connection.Account) == "" {
		return fmt.Errorf("connection account is required")
	}
	if strings.TrimSpace(binding.Connection.Profile) == "" {
		return fmt.Errorf("connection Profile is required")
	}
	if err := validateEndpoint(binding.Connection.Endpoint); err != nil {
		return err
	}
	if strings.TrimSpace(binding.LocalProject) == "" {
		return fmt.Errorf("local project is required")
	}
	if strings.TrimSpace(binding.RemoteContainer) == "" {
		return fmt.Errorf("remote container is required")
	}
	if !validDirection(binding.Direction) {
		return fmt.Errorf("invalid direction %q", binding.Direction)
	}
	if !validAuthority(binding.Authority) {
		return fmt.Errorf("invalid authority %q", binding.Authority)
	}
	if strings.TrimSpace(binding.Mapping.Version) == "" {
		return fmt.Errorf("mapping version is required")
	}
	if len(binding.Mapping.Kinds) == 0 {
		return fmt.Errorf("mapping must contain at least one kind")
	}
	if binding.RemoteObject != nil {
		remote := binding.RemoteObject
		if strings.TrimSpace(remote.Source.Project) == "" || !validKind(remote.Source.Kind) || strings.TrimSpace(remote.Source.ID) == "" {
			return fmt.Errorf("bound remote object requires a valid source identity")
		}
		if remote.Source.Project != binding.LocalProject {
			return fmt.Errorf("bound remote object project %q does not match binding project %q", remote.Source.Project, binding.LocalProject)
		}
		if strings.TrimSpace(remote.RemoteKind) == "" || strings.TrimSpace(remote.RemoteID) == "" {
			return fmt.Errorf("bound remote object kind and id are required")
		}
		mapping, ok := binding.Mapping.Kinds[remote.Source.Kind]
		if !ok {
			return fmt.Errorf("bound remote object source kind %q has no mapping", remote.Source.Kind)
		}
		if mapping.RemoteKind != remote.RemoteKind {
			return fmt.Errorf("bound remote object kind %q does not match mapped kind %q", remote.RemoteKind, mapping.RemoteKind)
		}
	}
	for kind, mapping := range binding.Mapping.Kinds {
		if !validKind(kind) {
			return fmt.Errorf("mapping contains invalid kind %q", kind)
		}
		if strings.TrimSpace(mapping.RemoteKind) == "" {
			return fmt.Errorf("mapping for %s requires a remote kind", kind)
		}
		if !validProjectionMode(mapping.ProjectionMode) {
			return fmt.Errorf("mapping for %s contains invalid projection mode %q", kind, mapping.ProjectionMode)
		}
		if mapping.ProjectionMode == ProjectionObject && strings.TrimSpace(mapping.ContainerField) != "" {
			return fmt.Errorf("object mapping for %s must not declare a container field", kind)
		}
		if mapping.ProjectionMode != ProjectionObject && strings.TrimSpace(mapping.ContainerField) == "" {
			return fmt.Errorf("%s mapping for %s requires a container field", mapping.ProjectionMode, kind)
		}
		seenRemoteFields := make(map[string]Field, len(mapping.Fields))
		for field, remoteField := range mapping.Fields {
			if !validField(field) {
				return fmt.Errorf("mapping for %s contains invalid field %q", kind, field)
			}
			remoteField = strings.TrimSpace(remoteField)
			if remoteField == "" {
				continue
			}
			if prior, exists := seenRemoteFields[remoteField]; exists && prior != field {
				return fmt.Errorf("mapping for %s maps both %s and %s to remote field %q", kind, prior, field, remoteField)
			}
			seenRemoteFields[remoteField] = field
		}
		for field, values := range mapping.ValueMappings {
			if !validField(field) {
				return fmt.Errorf("value mapping for %s contains invalid field %q", kind, field)
			}
			if strings.TrimSpace(mapping.Fields[field]) == "" {
				return fmt.Errorf("value mapping for %s.%s requires a remote field mapping", kind, field)
			}
			for local, remote := range values {
				if strings.TrimSpace(local) == "" || strings.TrimSpace(remote) == "" {
					return fmt.Errorf("value mapping for %s.%s contains an empty local or remote value", kind, field)
				}
			}
		}
		if err := validateRequiredFields(kind, binding.Mapping.RequiredFields[kind]); err != nil {
			return err
		}
	}
	for kind, fields := range binding.Mapping.RequiredFields {
		if _, exists := binding.Mapping.Kinds[kind]; !exists {
			return fmt.Errorf("required fields name unmapped kind %q", kind)
		}
		if err := validateRequiredFields(kind, fields); err != nil {
			return err
		}
	}
	return nil
}

func cloneRemoteObject(remote *RemoteObjectRef) *RemoteObjectRef {
	if remote == nil {
		return nil
	}
	copy := *remote
	return &copy
}

// ValidateCapabilities refuses internally contradictory adapter descriptors
// before any binding or object can be projected through them.
func ValidateCapabilities(caps Capabilities) error {
	if strings.TrimSpace(caps.Provider) == "" {
		return fmt.Errorf("capabilities provider is required")
	}
	if strings.TrimSpace(caps.EvidenceRevision) == "" {
		return fmt.Errorf("capabilities evidence revision is required")
	}
	if len(caps.Kinds) == 0 {
		return fmt.Errorf("provider %q advertises no planning kinds", caps.Provider)
	}
	for kind, capability := range caps.Kinds {
		if !validKind(kind) {
			return fmt.Errorf("capabilities contain invalid kind %q", kind)
		}
		if err := uniqueNonEmpty("remote kind", capability.RemoteKinds); err != nil {
			return fmt.Errorf("%s capability: %w", kind, err)
		}
		if len(capability.RemoteKinds) == 0 {
			return fmt.Errorf("%s capability advertises no remote kinds", kind)
		}
		seenProjectionModes := make(map[ProjectionMode]bool, len(capability.ProjectionModes))
		for _, mode := range capability.ProjectionModes {
			if !validProjectionMode(mode) {
				return fmt.Errorf("%s capability contains invalid projection mode %q", kind, mode)
			}
			if seenProjectionModes[mode] {
				return fmt.Errorf("%s capability contains duplicate projection mode %q", kind, mode)
			}
			seenProjectionModes[mode] = true
		}
		if len(capability.ProjectionModes) == 0 {
			return fmt.Errorf("%s capability advertises no projection modes", kind)
		}
		seenOperations := make(map[Operation]bool, len(capability.Operations))
		for _, operation := range capability.Operations {
			if !validOperation(operation) {
				return fmt.Errorf("%s capability contains invalid operation %q", kind, operation)
			}
			if seenOperations[operation] {
				return fmt.Errorf("%s capability contains duplicate operation %q", kind, operation)
			}
			seenOperations[operation] = true
		}
		if err := uniqueNonEmpty("writable field", capability.WritableFields); err != nil {
			return fmt.Errorf("%s capability: %w", kind, err)
		}
		if err := uniqueNonEmpty("writable relation", capability.WritableRelations); err != nil {
			return fmt.Errorf("%s capability: %w", kind, err)
		}
		if err := collabsync.ValidateCapability(capability.PrivateResources); err != nil {
			return fmt.Errorf("%s private resources: %w", kind, err)
		}
		for remoteField, values := range capability.AllowedValues {
			if !containsString(capability.WritableFields, remoteField) {
				return fmt.Errorf("%s capability declares values for non-writable field %q", kind, remoteField)
			}
			if err := uniqueNonEmpty("allowed value", values); err != nil {
				return fmt.Errorf("%s capability field %q: %w", kind, remoteField, err)
			}
		}
	}
	return nil
}

func validateSource(source PlanningObject) error {
	if strings.TrimSpace(source.Ref.Project) == "" {
		return fmt.Errorf("source project is required")
	}
	if !validKind(source.Ref.Kind) {
		return fmt.Errorf("invalid source kind %q", source.Ref.Kind)
	}
	if strings.TrimSpace(source.Ref.ID) == "" {
		return fmt.Errorf("source durable id is required")
	}
	if strings.TrimSpace(source.Revision) == "" {
		return fmt.Errorf("source revision is required")
	}
	if _, exists := source.Fields[FieldParent]; exists {
		return fmt.Errorf("source parent must use Parent, not the ordinary fields map")
	}
	if _, exists := source.Fields[FieldDependencies]; exists {
		return fmt.Errorf("source dependencies must use Relations, not the ordinary fields map")
	}
	for field := range source.Fields {
		if !validField(field) {
			return fmt.Errorf("source contains invalid field %q", field)
		}
	}
	if source.Parent != nil {
		if strings.TrimSpace(source.Parent.ID) == "" || !validKind(source.Parent.Kind) {
			return fmt.Errorf("source parent must have a durable id and valid kind")
		}
		if source.Parent.Project != source.Ref.Project {
			return fmt.Errorf("source parent project %q does not match source project %q", source.Parent.Project, source.Ref.Project)
		}
	}
	seenRelations := make(map[string]bool, len(source.Relations))
	for _, relation := range source.Relations {
		if !validRelation(relation.Kind) {
			return fmt.Errorf("invalid relation kind %q", relation.Kind)
		}
		if strings.TrimSpace(relation.Target.Project) == "" || strings.TrimSpace(relation.Target.ID) == "" || !validKind(relation.Target.Kind) {
			return fmt.Errorf("relation %q has an invalid target", relation.Kind)
		}
		if relation.Target == source.Ref {
			return fmt.Errorf("relation %q creates a self-cycle for %s", relation.Kind, source.Ref.ID)
		}
		key := string(relation.Kind) + "\x00" + relation.Target.Project + "\x00" + string(relation.Target.Kind) + "\x00" + relation.Target.ID
		if seenRelations[key] {
			return fmt.Errorf("duplicate relation %q to %s", relation.Kind, relation.Target.ID)
		}
		seenRelations[key] = true
	}
	return nil
}

func (preview *Preview) addLoss(field Field, reason string, blocking bool, relation RelationKind, target *ObjectRef) {
	severity := LossAdvisory
	if blocking {
		severity = LossBlocking
	}
	preview.Losses = append(preview.Losses, Loss{Field: field, Relation: relation, Target: target, Severity: severity, Reason: reason})
}

func previewDigest(preview Preview) (string, error) {
	preview.Digest = ""
	raw, err := json.Marshal(preview)
	if err != nil {
		return "", fmt.Errorf("marshal planning preview: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func validDigest(digest string) bool {
	if len(digest) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(digest, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(digest, "sha256:"))
	return err == nil
}

func validateEndpoint(endpoint string) error {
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

func validateRequiredFields(kind ObjectKind, fields []Field) error {
	seen := make(map[Field]bool, len(fields))
	for _, field := range fields {
		if !validField(field) {
			return fmt.Errorf("required fields for %s contain invalid field %q", kind, field)
		}
		if seen[field] {
			return fmt.Errorf("required fields for %s contain duplicate field %q", kind, field)
		}
		seen[field] = true
	}
	return nil
}

func populatedFields(fields map[Field]string) []Field {
	out := make([]Field, 0, len(fields))
	for field, value := range fields {
		if strings.TrimSpace(value) != "" {
			out = append(out, field)
		}
	}
	sortFields(out)
	return out
}

func sortFields(fields []Field) {
	sort.Slice(fields, func(i, j int) bool {
		ri, iKnown := fieldRank[fields[i]]
		rj, jKnown := fieldRank[fields[j]]
		if iKnown && jKnown && ri != rj {
			return ri < rj
		}
		if iKnown != jKnown {
			return iKnown
		}
		return fields[i] < fields[j]
	})
}

var fieldRank = func() map[Field]int {
	ordered := []Field{
		FieldTitle, FieldDescription, FieldStatus, FieldParent, FieldOrder,
		FieldDue, FieldPlannedStart, FieldPlannedEnd, FieldPriority,
		FieldEstimate, FieldDependencies, FieldLabels, FieldAssignee, FieldDesign,
	}
	out := make(map[Field]int, len(ordered))
	for i, field := range ordered {
		out[field] = i
	}
	return out
}()

func relationLess(a, b Relation) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	if a.Target.Project != b.Target.Project {
		return a.Target.Project < b.Target.Project
	}
	if a.Target.Kind != b.Target.Kind {
		return a.Target.Kind < b.Target.Kind
	}
	return a.Target.ID < b.Target.ID
}

func requiredFieldSet(fields []Field) map[Field]bool {
	out := make(map[Field]bool, len(fields))
	for _, field := range fields {
		out[field] = true
	}
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsOperation(values []Operation, want Operation) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsProjectionMode(values []ProjectionMode, want ProjectionMode) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func uniqueNonEmpty(label string, values []string) error {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s cannot be empty", label)
		}
		if seen[value] {
			return fmt.Errorf("duplicate %s %q", label, value)
		}
		seen[value] = true
	}
	return nil
}

func validKind(kind ObjectKind) bool {
	switch kind {
	case KindProject, KindCampaign, KindMission, KindTask:
		return true
	default:
		return false
	}
}

func validField(field Field) bool {
	_, ok := fieldRank[field]
	return ok
}

func validRelation(kind RelationKind) bool {
	switch kind {
	case RelationDependsOn, RelationBlocks, RelationRelated:
		return true
	default:
		return false
	}
}

func validOperation(operation Operation) bool {
	switch operation {
	case OperationCreate, OperationUpdate, OperationArchive, OperationDelete, OperationTransition:
		return true
	default:
		return false
	}
}

func validProjectionMode(mode ProjectionMode) bool {
	switch mode {
	case ProjectionObject, ProjectionProperty, ProjectionManagedBlock:
		return true
	default:
		return false
	}
}

func validDirection(direction Direction) bool {
	switch direction {
	case DirectionExport, DirectionImport, DirectionBidirectional:
		return true
	default:
		return false
	}
}

func validAuthority(authority AuthorityMode) bool {
	switch authority {
	case AuthorityLocalPrimary, AuthorityExternalPrimary, AuthorityBidirectional:
		return true
	default:
		return false
	}
}
