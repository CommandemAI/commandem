package planningsync

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// ConformanceFixture describes one fully representable planning projection.
// Provider adapters can reuse it to prove that their declared capabilities and
// saved mappings obey the provider-neutral contract before any transport runs.
type ConformanceFixture struct {
	Name         string
	Source       PlanningObject
	Binding      Binding
	Capabilities Capabilities
	Operation    Operation
}

// ConformanceCheck is one deterministic pure-contract assertion.
type ConformanceCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// ConformanceGap names behavior this pure harness cannot honestly certify.
// These gaps require Mission 609's shared durable sync substrate or a live,
// opt-in provider fixture.
type ConformanceGap struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ConformanceReport separates proven pure-contract behavior from operational
// behavior that remains open. A green report is not a live provider badge.
type ConformanceReport struct {
	Fixture  string             `json:"fixture"`
	Provider string             `json:"provider"`
	Checks   []ConformanceCheck `json:"checks"`
	Open     []ConformanceGap   `json:"open"`
}

// Passed reports whether every runnable pure-contract check passed.
func (report ConformanceReport) Passed() bool {
	if len(report.Checks) == 0 {
		return false
	}
	for _, check := range report.Checks {
		if !check.Passed {
			return false
		}
	}
	return true
}

// RunConformance exercises adversarial mutations against the same pure
// projection seam provider adapters consume. It intentionally does not fake a
// queue, cursor, webhook, retry loop, or remote API.
func RunConformance(fixture ConformanceFixture) ConformanceReport {
	report := ConformanceReport{
		Fixture:  fixture.Name,
		Provider: fixture.Capabilities.Provider,
		Checks:   []ConformanceCheck{},
		Open:     operationalConformanceGaps(),
	}
	if strings.TrimSpace(fixture.Name) == "" {
		report.add("fixture_identity", false, "fixture name is required")
	} else {
		report.add("fixture_identity", true, "")
	}

	if err := ValidateCapabilities(fixture.Capabilities); err != nil {
		report.add("capability_descriptor_consistency", false, err.Error())
	} else {
		report.add("capability_descriptor_consistency", true, "")
	}
	if err := ValidateBinding(fixture.Binding); err != nil {
		report.add("binding_consistency", false, err.Error())
	} else {
		report.add("binding_consistency", true, "")
	}

	baseline, baselineErr := PreviewProjection(fixture.Source, fixture.Binding, fixture.Capabilities, fixture.Operation)
	if baselineErr != nil {
		report.add("baseline_projection", false, baselineErr.Error())
	} else if baseline.Blocked || len(baseline.Losses) != 0 {
		report.add("baseline_projection", false, fmt.Sprintf("fixture must be fully representable; blocked=%t losses=%d", baseline.Blocked, len(baseline.Losses)))
	} else {
		report.add("baseline_projection", true, "")
	}
	if baselineErr != nil {
		return report
	}

	repeated, err := PreviewProjection(fixture.Source, fixture.Binding, fixture.Capabilities, fixture.Operation)
	report.add("deterministic_projection", err == nil && reflect.DeepEqual(baseline, repeated), errorDetail(err, "repeated projection changed"))

	operationCaps, err := cloneValue(fixture.Capabilities)
	if err != nil {
		report.add("advertised_operation_enforced", false, err.Error())
	} else {
		kind := operationCaps.Kinds[fixture.Source.Ref.Kind]
		kind.Operations = removeOperation(kind.Operations, fixture.Operation)
		operationCaps.Kinds[fixture.Source.Ref.Kind] = kind
		_, err = PreviewProjection(fixture.Source, fixture.Binding, operationCaps, fixture.Operation)
		report.add("advertised_operation_enforced", err != nil && strings.Contains(err.Error(), "not advertised"), errorDetail(err, "unadvertised operation was accepted"))
	}

	modeCaps, err := cloneValue(fixture.Capabilities)
	if err != nil {
		report.add("advertised_projection_mode_enforced", false, err.Error())
	} else {
		mapping := fixture.Binding.Mapping.Kinds[fixture.Source.Ref.Kind]
		kind := modeCaps.Kinds[fixture.Source.Ref.Kind]
		kind.ProjectionModes = removeProjectionMode(kind.ProjectionModes, mapping.ProjectionMode)
		modeCaps.Kinds[fixture.Source.Ref.Kind] = kind
		_, err = PreviewProjection(fixture.Source, fixture.Binding, modeCaps, fixture.Operation)
		report.add("advertised_projection_mode_enforced", err != nil && strings.Contains(err.Error(), "projection mode"), errorDetail(err, "unadvertised projection mode was accepted"))
	}

	fieldCaps, err := cloneValue(fixture.Capabilities)
	if err != nil {
		report.add("advertised_fields_enforced", false, err.Error())
	} else {
		fieldBinding, _ := cloneValue(fixture.Binding)
		mapping := fieldBinding.Mapping.Kinds[fixture.Source.Ref.Kind]
		remoteTitle := mapping.Fields[FieldTitle]
		if fieldBinding.Mapping.RequiredFields == nil {
			fieldBinding.Mapping.RequiredFields = make(map[ObjectKind][]Field)
		}
		fieldBinding.Mapping.RequiredFields[fixture.Source.Ref.Kind] = append(fieldBinding.Mapping.RequiredFields[fixture.Source.Ref.Kind], FieldTitle)
		kind := fieldCaps.Kinds[fixture.Source.Ref.Kind]
		kind.WritableFields = removeString(kind.WritableFields, remoteTitle)
		fieldCaps.Kinds[fixture.Source.Ref.Kind] = kind
		preview, projectionErr := PreviewProjection(fixture.Source, fieldBinding, fieldCaps, fixture.Operation)
		passed := projectionErr == nil && preview.Blocked && hasLoss(preview, FieldTitle, "", LossBlocking)
		report.add("advertised_fields_enforced", passed, errorDetail(projectionErr, "removing title capability did not produce a blocking loss"))
	}

	if fixture.Source.Parent == nil {
		report.add("hierarchy_loss_visible", false, "fixture must include a parent")
	} else {
		mapping := fixture.Binding.Mapping.Kinds[fixture.Source.Ref.Kind]
		if mapping.ProjectionMode != ProjectionObject {
			parentless, cloneErr := cloneValue(fixture.Source)
			if cloneErr != nil {
				report.add("hierarchy_loss_visible", false, cloneErr.Error())
			} else {
				parentless.Parent = nil
				_, projectionErr := PreviewProjection(parentless, fixture.Binding, fixture.Capabilities, fixture.Operation)
				passed := projectionErr != nil && strings.Contains(projectionErr.Error(), "requires a parent")
				report.add("hierarchy_loss_visible", passed, errorDetail(projectionErr, "embedded representation accepted no parent"))
			}
		} else {
			hierarchyCaps, cloneErr := cloneValue(fixture.Capabilities)
			if cloneErr != nil {
				report.add("hierarchy_loss_visible", false, cloneErr.Error())
			} else {
				kind := hierarchyCaps.Kinds[fixture.Source.Ref.Kind]
				kind.SupportsParent = false
				hierarchyCaps.Kinds[fixture.Source.Ref.Kind] = kind
				preview, projectionErr := PreviewProjection(fixture.Source, fixture.Binding, hierarchyCaps, fixture.Operation)
				passed := projectionErr == nil && preview.Blocked && hasLoss(preview, FieldParent, "", LossBlocking)
				report.add("hierarchy_loss_visible", passed, errorDetail(projectionErr, "unsupported parent did not produce a blocking loss"))
			}
		}
	}

	if len(fixture.Source.Relations) == 0 {
		report.add("relation_loss_visible", false, "fixture must include at least one relation")
	} else {
		relationCaps, cloneErr := cloneValue(fixture.Capabilities)
		if cloneErr != nil {
			report.add("relation_loss_visible", false, cloneErr.Error())
		} else {
			kind := relationCaps.Kinds[fixture.Source.Ref.Kind]
			kind.WritableRelations = nil
			relationCaps.Kinds[fixture.Source.Ref.Kind] = kind
			preview, projectionErr := PreviewProjection(fixture.Source, fixture.Binding, relationCaps, fixture.Operation)
			passed := projectionErr == nil
			for _, relation := range fixture.Source.Relations {
				passed = passed && hasLoss(preview, FieldDependencies, relation.Kind, "")
			}
			report.add("relation_loss_visible", passed, errorDetail(projectionErr, "unsupported relations were not all disclosed"))
		}
	}

	importBinding, _ := cloneValue(fixture.Binding)
	importBinding.Direction = DirectionImport
	_, err = PreviewProjection(fixture.Source, importBinding, fixture.Capabilities, fixture.Operation)
	report.add("import_direction_refuses_outbound", err != nil && strings.Contains(err.Error(), "import-only"), errorDetail(err, "import-only binding accepted outbound projection"))

	externalBinding, _ := cloneValue(fixture.Binding)
	externalBinding.Authority = AuthorityExternalPrimary
	_, err = PreviewProjection(fixture.Source, externalBinding, fixture.Capabilities, fixture.Operation)
	report.add("external_authority_refuses_direct_outbound", err != nil && strings.Contains(err.Error(), "external-primary"), errorDetail(err, "external-primary binding accepted direct outbound projection"))

	if len(fixture.Source.Relations) > 0 {
		duplicateSource, _ := cloneValue(fixture.Source)
		duplicateSource.Relations = append(duplicateSource.Relations, duplicateSource.Relations[0])
		_, err = PreviewProjection(duplicateSource, fixture.Binding, fixture.Capabilities, fixture.Operation)
		report.add("duplicate_relation_identity_refused", err != nil && strings.Contains(err.Error(), "duplicate relation"), errorDetail(err, "duplicate relation was projected twice"))
	}

	replay, replayErr := PreviewProjection(fixture.Source, fixture.Binding, fixture.Capabilities, fixture.Operation)
	changedSource, _ := cloneValue(fixture.Source)
	changedSource.Revision += ":changed"
	changed, changedErr := PreviewProjection(changedSource, fixture.Binding, fixture.Capabilities, fixture.Operation)
	replayPassed := replayErr == nil && changedErr == nil && replay.Digest == baseline.Digest && changed.Digest != baseline.Digest
	report.add("replay_identity_is_stable_and_revision_bound", replayPassed, firstError(replayErr, changedErr, "replay identity was unstable or revision-insensitive"))

	approvalErr := VerifyApprovalDigest(baseline, baseline.Digest)
	tampered, _ := cloneValue(baseline)
	tampered.RemoteContainer += "-other"
	tamperErr := VerifyApprovalDigest(tampered, baseline.Digest)
	digestOpaque := validDigest(baseline.Digest) && !strings.Contains(baseline.Digest, fixture.Binding.Connection.Account) && !strings.Contains(baseline.Digest, fixture.Binding.RemoteContainer)
	report.add("approval_digest_is_exact_and_opaque", approvalErr == nil && tamperErr != nil && digestOpaque, firstError(approvalErr, nil, "tampered or non-opaque approval digest was accepted"))

	identityBinding, _ := cloneValue(fixture.Binding)
	identityBinding.Connection.Account += "-other"
	identityBinding.Connection.Profile += "-other"
	identityPreview, identityErr := PreviewProjection(fixture.Source, identityBinding, fixture.Capabilities, fixture.Operation)
	report.add("account_and_profile_are_approval_bound", identityErr == nil && identityPreview.Digest != baseline.Digest, errorDetail(identityErr, "account/Profile change did not change approval identity"))

	privateBinding, _ := cloneValue(fixture.Binding)
	privateBinding.Connection.Endpoint = "https://provider.invalid/api?access_token=do-not-record"
	_, err = PreviewProjection(fixture.Source, privateBinding, fixture.Capabilities, fixture.Operation)
	privatePassed := err != nil && strings.Contains(err.Error(), "must not contain") && !strings.Contains(err.Error(), "do-not-record")
	report.add("secret_bearing_endpoint_refused_without_echo", privatePassed, errorDetail(err, "secret-bearing endpoint was accepted or echoed"))

	profileless, _ := cloneValue(fixture.Binding)
	profileless.Connection.Profile = ""
	profileErr := ValidateBinding(profileless)
	report.add("account_and_profile_are_required", profileErr != nil && strings.Contains(profileErr.Error(), "Profile"), errorDetail(profileErr, "binding without a Profile was accepted"))

	privacyInput := PrivacyReviewInput{
		ProjectPolicy:         privacy.ProjectPolicy{Classification: privacy.ClassificationInternal},
		ProviderPosture:       privacy.StatusLocal,
		SourceVisibility:      collabsync.VisibilityProject,
		DestinationVisibility: collabsync.VisibilityProject,
	}
	localReview, localErr := ReviewOutbound(baseline, privacyInput)
	report.add("local_only_is_default_and_refused", localErr == nil && localReview.SyncPosture == SyncPostureLocalOnly && !localReview.Allowed && containsDenial(localReview.Denials, "local-only"), errorDetail(localErr, "zero-value sync posture allowed outbound sync"))

	privacyInput.SyncPosture = SyncPostureBound
	privacyInput.PrivacyMode = privacy.ModeIncognito
	incognitoReview, incognitoErr := ReviewOutbound(baseline, privacyInput)
	report.add("incognito_refuses_durable_sync", incognitoErr == nil && !incognitoReview.Allowed && containsDenial(incognitoReview.Denials, "Incognito"), errorDetail(incognitoErr, "Incognito allowed durable sync"))

	privacyInput.PrivacyMode = privacy.ModeStandard
	privacyInput.SourceVisibility = collabsync.VisibilityPrivate
	privacyInput.DestinationVisibility = collabsync.VisibilityPrivate
	privateReview, privateErr := ReviewOutbound(baseline, privacyInput)
	unprovenPreview, _ := cloneValue(baseline)
	unprovenPreview.PrivateResources = collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "private preservation unavailable"}
	unprovenPreview.Digest, _ = previewDigest(unprovenPreview)
	unprovenReview, unprovenErr := ReviewOutbound(unprovenPreview, privacyInput)
	privatePassed = privateErr == nil && privateReview.Allowed && unprovenErr == nil && !unprovenReview.Allowed && containsDenial(unprovenReview.Denials, "does not prove private-resource")
	report.add("private_resource_preservation_is_evidence_bound", privatePassed, firstError(privateErr, unprovenErr, "private capability evidence did not control authorization"))

	privacyInput.SourceVisibility = collabsync.VisibilityProject
	privacyInput.DestinationVisibility = collabsync.VisibilityProject
	outboundReview, outboundErr := ReviewOutbound(baseline, privacyInput)
	approvalErr = VerifyOutboundApproval(outboundReview, outboundReview.Digest)
	reviewJSON, reviewJSONErr := json.Marshal(outboundReview)
	audiencePassed := outboundErr == nil && approvalErr == nil && reviewJSONErr == nil && outboundReview.Allowed &&
		outboundReview.Audience.Provider == baseline.Connection.Provider &&
		outboundReview.Audience.Account == baseline.Connection.Account &&
		outboundReview.Audience.Profile == baseline.Connection.Profile &&
		outboundReview.Audience.RemoteContainer == baseline.RemoteContainer &&
		reflect.DeepEqual(outboundReview.Writes, baseline.Writes) &&
		reflect.DeepEqual(outboundReview.Relations, baseline.Relations) &&
		(strings.TrimSpace(baseline.Connection.Endpoint) == "" || !strings.Contains(string(reviewJSON), baseline.Connection.Endpoint))
	report.add("outbound_review_binds_audience_fields_and_authority", audiencePassed, firstError(outboundErr, approvalErr, "outbound review lost audience, fields, authority, or endpoint safety"))

	baseState := adversarialObject{
		Ref: fixture.Source.Ref, Parent: fixture.Source.Parent,
		Fields: fixture.Source.Fields, Revision: "base:1",
	}
	localEdit, _ := cloneValue(baseState)
	remoteEdit, _ := cloneValue(baseState)
	localEdit.Revision, remoteEdit.Revision = "local:2", "remote:2"
	localEdit.Fields[FieldTitle] = "local title"
	remoteEdit.Fields[FieldTitle] = "remote title"
	conflicts, conflictErr := adversarialConflicts(baseState, localEdit, remoteEdit)
	report.add("concurrent_same_field_edit_is_conflict", conflictErr == nil && hasAdversarialConflict(conflicts, "concurrent_field_edit", FieldTitle), errorDetail(conflictErr, "concurrent title edits did not produce a field conflict"))

	remoteDelete, _ := cloneValue(baseState)
	remoteDelete.Revision, remoteDelete.Deleted = "remote:deleted", true
	deleteConflicts, deleteErr := adversarialConflicts(baseState, localEdit, remoteDelete)
	report.add("delete_vs_edit_is_conflict", deleteErr == nil && hasAdversarialConflict(deleteConflicts, "remote_delete_local_edit", ""), errorDetail(deleteErr, "remote deletion overwrote a local edit"))

	if fixture.Source.Parent == nil {
		report.add("concurrent_reparent_is_conflict", false, "fixture must include a parent")
	} else {
		localParent, _ := cloneValue(baseState)
		remoteParent, _ := cloneValue(baseState)
		localParent.Revision, remoteParent.Revision = "local:parent", "remote:parent"
		localParent.Parent = &ObjectRef{Project: fixture.Source.Ref.Project, Kind: fixture.Source.Parent.Kind, ID: fixture.Source.Parent.ID + "-local"}
		remoteParent.Parent = &ObjectRef{Project: fixture.Source.Ref.Project, Kind: fixture.Source.Parent.Kind, ID: fixture.Source.Parent.ID + "-remote"}
		parentConflicts, parentErr := adversarialConflicts(baseState, localParent, remoteParent)
		report.add("concurrent_reparent_is_conflict", parentErr == nil && hasAdversarialConflict(parentConflicts, "concurrent_reparent", FieldParent), errorDetail(parentErr, "different concurrent parents did not produce a conflict"))
	}

	cycleObjects := adversarialCycleFixture(fixture.Source.Ref)
	cycle := adversarialCycle(cycleObjects)
	report.add("multi_object_cycle_is_detected", len(cycle) == 4 && cycle[0] == cycle[len(cycle)-1], "three-object dependency cycle was not returned as a closed path")

	duplicates, duplicateErr := duplicateEventIDs([]string{"evt-b", "evt-a", "evt-b", "evt-a"})
	report.add("duplicate_events_in_batch_are_detected", duplicateErr == nil && reflect.DeepEqual(duplicates, []string{"evt-a", "evt-b"}), errorDetail(duplicateErr, "duplicate event identities were not returned deterministically"))

	retry, retryErr := retrySet([]adversarialApplyResult{
		{OperationID: "operation-3", Succeeded: false},
		{OperationID: "operation-1", Succeeded: true},
		{OperationID: "operation-2", Succeeded: false},
	})
	report.add("partial_failure_retry_set_is_exact", retryErr == nil && reflect.DeepEqual(retry, []string{"operation-2", "operation-3"}), errorDetail(retryErr, "partial failure retry set included a success or omitted a failure"))

	nextMapping, _ := cloneValue(fixture.Binding.Mapping)
	nextMapping.Version += ":next"
	migrated, migrationChanged, migrationErr := migrateMapping(fixture.Binding, fixture.Binding.Mapping.Version, nextMapping)
	repeatedMigration, repeatedChanged, repeatedMigrationErr := migrateMapping(migrated, fixture.Binding.Mapping.Version, nextMapping)
	migrationPassed := migrationErr == nil && repeatedMigrationErr == nil && migrationChanged && !repeatedChanged && reflect.DeepEqual(migrated, repeatedMigration)
	report.add("mapping_migration_is_idempotent", migrationPassed, firstError(migrationErr, repeatedMigrationErr, "repeating the same mapping migration changed the binding"))

	return report
}

func (report *ConformanceReport) add(name string, passed bool, detail string) {
	if passed {
		detail = ""
	}
	report.Checks = append(report.Checks, ConformanceCheck{Name: name, Passed: passed, Detail: detail})
}

func operationalConformanceGaps() []ConformanceGap {
	return []ConformanceGap{
		{Name: "live_capability_truthfulness", Reason: "requires an opt-in provider fixture against the remote API"},
		{Name: "durable_event_replay", Reason: "the pure suite detects duplicate ids within a batch; suppression across batches, process restarts, and cursors belongs to Mission 609"},
		{Name: "concurrent_remote_mutations", Reason: "the pure suite classifies edit/delete/reparent conflicts and graph cycles; atomic re-check and persistence require the shared revision/conflict store"},
		{Name: "partial_failure_and_retry", Reason: "the pure suite derives an exact retry set; provider transport, durable outbox, backoff, and retry receipts belong to Mission 609"},
		{Name: "mapping_migrations", Reason: "the pure suite proves one mapping rewrite is idempotent; durable history, rollback, legacy data, and provider fixtures remain required"},
		{Name: "durable_privacy_authority", Reason: "the pure suite reviews local-only, Incognito, visibility, exact audience/fields, account/Profile, authority, and capability evidence; Mission 609 must persist and enforce the approved proof atomically at dispatch"},
	}
}

func containsDenial(denials []string, want string) bool {
	for _, denial := range denials {
		if strings.Contains(denial, want) {
			return true
		}
	}
	return false
}

func hasAdversarialConflict(conflicts []adversarialConflict, class string, field Field) bool {
	for _, conflict := range conflicts {
		if conflict.Class == class && (field == "" || conflict.Field == field) {
			return true
		}
	}
	return false
}

func adversarialCycleFixture(seed ObjectRef) []PlanningObject {
	first := ObjectRef{Project: seed.Project, Kind: KindMission, ID: "cycle-a"}
	second := ObjectRef{Project: seed.Project, Kind: KindMission, ID: "cycle-b"}
	third := ObjectRef{Project: seed.Project, Kind: KindMission, ID: "cycle-c"}
	return []PlanningObject{
		{Ref: first, Revision: "r1", Relations: []Relation{{Kind: RelationDependsOn, Target: second}}},
		{Ref: second, Revision: "r1", Relations: []Relation{{Kind: RelationDependsOn, Target: third}}},
		{Ref: third, Revision: "r1", Relations: []Relation{{Kind: RelationDependsOn, Target: first}}},
	}
}

func hasLoss(preview Preview, field Field, relation RelationKind, severity LossSeverity) bool {
	for _, loss := range preview.Losses {
		if loss.Field == field && (relation == "" || loss.Relation == relation) && (severity == "" || loss.Severity == severity) {
			return true
		}
	}
	return false
}

func removeOperation(values []Operation, remove Operation) []Operation {
	out := make([]Operation, 0, len(values))
	for _, value := range values {
		if value != remove {
			out = append(out, value)
		}
	}
	return out
}

func removeString(values []string, remove string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != remove {
			out = append(out, value)
		}
	}
	return out
}

func removeProjectionMode(values []ProjectionMode, remove ProjectionMode) []ProjectionMode {
	out := make([]ProjectionMode, 0, len(values))
	for _, value := range values {
		if value != remove {
			out = append(out, value)
		}
	}
	return out
}

func cloneValue[T any](value T) (T, error) {
	var clone T
	raw, err := json.Marshal(value)
	if err != nil {
		return clone, err
	}
	if err := json.Unmarshal(raw, &clone); err != nil {
		return clone, err
	}
	return clone, nil
}

func errorDetail(err error, fallback string) string {
	if err != nil {
		return err.Error()
	}
	return fallback
}

func firstError(first, second error, fallback string) string {
	if first != nil {
		return first.Error()
	}
	if second != nil {
		return second.Error()
	}
	return fallback
}
