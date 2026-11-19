package planningsync

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func TestAdversarialFakeProviderPassesPureConformance(t *testing.T) {
	fixture := ConformanceFixture{
		Name: "adversarial-fake-v1",
		Source: PlanningObject{
			Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-conformance"},
			Parent:   &ObjectRef{Project: "Commandem", Kind: KindCampaign, ID: "c-portable"},
			Revision: "local:17",
			Fields: map[Field]string{
				FieldTitle:       "Portable planning",
				FieldDescription: "Exercise every pure projection boundary",
				FieldStatus:      "now",
				FieldDue:         "2026-10-02",
				FieldEstimate:    "M",
			},
			Relations: []Relation{
				{Kind: RelationDependsOn, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-foundation"}},
				{Kind: RelationRelated, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-collaboration"}},
			},
		},
		Binding:      testBinding(),
		Capabilities: testCapabilities(),
		Operation:    OperationCreate,
	}

	report := RunConformance(fixture)
	if !report.Passed() {
		for _, check := range report.Checks {
			if !check.Passed {
				t.Errorf("%s: %s", check.Name, check.Detail)
			}
		}
	}
	if len(report.Checks) < 26 {
		t.Fatalf("checks = %d, want at least 26", len(report.Checks))
	}
	wantChecks := []string{
		"concurrent_same_field_edit_is_conflict",
		"delete_vs_edit_is_conflict",
		"concurrent_reparent_is_conflict",
		"multi_object_cycle_is_detected",
		"duplicate_events_in_batch_are_detected",
		"partial_failure_retry_set_is_exact",
		"mapping_migration_is_idempotent",
		"account_and_profile_are_required",
		"local_only_is_default_and_refused",
		"incognito_refuses_durable_sync",
		"private_resource_preservation_is_evidence_bound",
		"outbound_review_binds_audience_fields_and_authority",
	}
	for _, want := range wantChecks {
		if !reportHasPassedCheck(report, want) {
			t.Errorf("missing passing adversarial check %q", want)
		}
	}
	if len(report.Open) != 6 {
		t.Fatalf("open gaps = %+v, want 6 explicit operational gaps", report.Open)
	}
	wantGaps := []string{"live_capability_truthfulness", "durable_event_replay", "concurrent_remote_mutations", "partial_failure_and_retry", "mapping_migrations", "durable_privacy_authority"}
	for i, want := range wantGaps {
		if report.Open[i].Name != want || report.Open[i].Reason == "" {
			t.Fatalf("open[%d] = %+v, want named %q with reason", i, report.Open[i], want)
		}
	}
}

func TestAdversarialMergeClassifiesOnlyRealConflicts(t *testing.T) {
	ref := ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-merge"}
	parent := ObjectRef{Project: "Commandem", Kind: KindCampaign, ID: "c-base"}
	base := adversarialObject{Ref: ref, Parent: &parent, Revision: "base", Fields: map[Field]string{FieldTitle: "old", FieldStatus: "next"}}
	local, _ := cloneValue(base)
	remote, _ := cloneValue(base)
	local.Revision, remote.Revision = "local", "remote"
	local.Fields[FieldTitle] = "new title"
	remote.Fields[FieldStatus] = "now"
	conflicts, err := adversarialConflicts(base, local, remote)
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("independent fields conflicted: conflicts=%+v err=%v", conflicts, err)
	}

	remote.Fields[FieldTitle] = "new title"
	conflicts, err = adversarialConflicts(base, local, remote)
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("identical concurrent value conflicted: conflicts=%+v err=%v", conflicts, err)
	}

	remote.Ref.ID = "other"
	if _, err := adversarialConflicts(base, local, remote); err == nil || !strings.Contains(err.Error(), "identities") {
		t.Fatalf("identity mismatch accepted: %v", err)
	}
}

func TestAdversarialCycleCoversParentAndDependencyEdges(t *testing.T) {
	project := "Commandem"
	campaign := ObjectRef{Project: project, Kind: KindCampaign, ID: "campaign"}
	mission := ObjectRef{Project: project, Kind: KindMission, ID: "mission"}
	task := ObjectRef{Project: project, Kind: KindTask, ID: "task"}
	objects := []PlanningObject{
		{Ref: campaign, Revision: "r1", Relations: []Relation{{Kind: RelationDependsOn, Target: task}}},
		{Ref: mission, Parent: &campaign, Revision: "r1"},
		{Ref: task, Parent: &mission, Revision: "r1"},
	}
	cycle := adversarialCycle(objects)
	if len(cycle) != 4 || cycle[0] != cycle[len(cycle)-1] {
		t.Fatalf("mixed parent/dependency cycle = %+v", cycle)
	}

	objects[0].Relations = nil
	if cycle := adversarialCycle(objects); len(cycle) != 0 {
		t.Fatalf("acyclic graph reported cycle: %+v", cycle)
	}
}

func TestAdversarialEventRetryAndMigrationValidation(t *testing.T) {
	if _, err := duplicateEventIDs([]string{"event-1", ""}); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("empty event id accepted: %v", err)
	}
	if _, err := retrySet([]adversarialApplyResult{{OperationID: "operation-1"}, {OperationID: "operation-1"}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate operation result accepted: %v", err)
	}

	binding := testBinding()
	next, _ := cloneValue(binding.Mapping)
	next.Version = "v2"
	migrated, changed, err := migrateMapping(binding, "v1", next)
	if err != nil || !changed {
		t.Fatalf("valid migration failed: changed=%t err=%v", changed, err)
	}
	conflicting, _ := cloneValue(next)
	conflicting.Kinds[KindMission] = KindMapping{RemoteKind: "other", ProjectionMode: ProjectionObject}
	if _, _, err := migrateMapping(migrated, "v1", conflicting); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("same-version content change accepted: %v", err)
	}
	if _, _, err := migrateMapping(binding, "unexpected", next); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong migration source accepted: %v", err)
	}
}

func reportHasPassedCheck(report ConformanceReport, name string) bool {
	for _, check := range report.Checks {
		if check.Name == name {
			return check.Passed
		}
	}
	return false
}

func TestManagedBlockFakePassesPureConformance(t *testing.T) {
	fixture := ConformanceFixture{
		Name: "managed-block-fake-v1",
		Source: PlanningObject{
			Ref:      ObjectRef{Project: "Commandem", Kind: KindTask, ID: "t-conformance"},
			Parent:   &ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-container"},
			Revision: "local:task:5",
			Fields:   map[Field]string{FieldTitle: "Embedded task", FieldStatus: "done"},
			Relations: []Relation{
				{Kind: RelationDependsOn, Target: ObjectRef{Project: "Commandem", Kind: KindTask, ID: "t-earlier"}},
			},
		},
		Binding: Binding{
			ID: "binding-managed", Connection: ConnectionRef{Provider: "fake", Account: "work", Profile: "release"},
			LocalProject: "Commandem", RemoteContainer: "repo", Direction: DirectionBidirectional, Authority: AuthorityLocalPrimary,
			Mapping: MappingProfile{Version: "v1", Kinds: map[ObjectKind]KindMapping{
				KindTask: {
					RemoteKind: "issue", ProjectionMode: ProjectionManagedBlock, ContainerField: "body",
					Fields:    map[Field]string{FieldTitle: "label", FieldStatus: "checked"},
					Relations: map[RelationKind]string{RelationDependsOn: "depends"},
				},
			}},
		},
		Capabilities: Capabilities{Provider: "fake", EvidenceRevision: "fixture-1", Kinds: map[ObjectKind]KindCapability{
			KindTask: {
				RemoteKinds: []string{"issue"}, ProjectionModes: []ProjectionMode{ProjectionManagedBlock},
				Operations: []Operation{OperationCreate}, WritableFields: []string{"body", "label", "checked"},
				WritableRelations: []string{"depends"},
				PrivateResources:  collabsync.Capability{Support: collabsync.SupportSupported},
			},
		}},
		Operation: OperationCreate,
	}

	report := RunConformance(fixture)
	if !report.Passed() {
		for _, check := range report.Checks {
			if !check.Passed {
				t.Errorf("%s: %s", check.Name, check.Detail)
			}
		}
	}
}

func TestConformanceReportDoesNotClaimInvalidProviderPassed(t *testing.T) {
	fixture := ConformanceFixture{
		Name:         "contradictory-fake",
		Source:       PlanningObject{Ref: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-1"}, Revision: "r1", Fields: map[Field]string{FieldTitle: "Title"}},
		Binding:      testBinding(),
		Capabilities: testCapabilities(),
		Operation:    OperationCreate,
	}
	kind := fixture.Capabilities.Kinds[KindMission]
	kind.WritableFields = append(kind.WritableFields, "summary")
	fixture.Capabilities.Kinds[KindMission] = kind

	report := RunConformance(fixture)
	if report.Passed() {
		t.Fatal("contradictory provider descriptor passed conformance")
	}
	if report.Checks[1].Name != "capability_descriptor_consistency" || report.Checks[1].Passed {
		t.Fatalf("capability check = %+v", report.Checks[1])
	}
}

func TestVerifyApprovalDigestRejectsBlockedStaleAndWrongApprovals(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-approval"},
		Revision: "r1",
		Fields:   map[Field]string{FieldTitle: "Approval boundary"},
	}
	preview, err := PreviewProjection(source, testBinding(), testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyApprovalDigest(preview, preview.Digest); err != nil {
		t.Fatalf("matching approval refused: %v", err)
	}

	stale := preview
	stale.Writes = append([]FieldWrite(nil), preview.Writes...)
	stale.Writes[0].Value = "changed after review"
	if err := VerifyApprovalDigest(stale, preview.Digest); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale preview error = %v", err)
	}
	if err := VerifyApprovalDigest(preview, "sha256:"+strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong approval error = %v", err)
	}

	blockedBinding := testBinding()
	delete(blockedBinding.Mapping.Kinds[KindMission].Fields, FieldTitle)
	blocked, err := PreviewProjection(source, blockedBinding, testCapabilities(), OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyApprovalDigest(blocked, blocked.Digest); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("blocked approval error = %v", err)
	}
}

func TestProjectionRefusesExternalAuthorityAndSecretEndpoint(t *testing.T) {
	source := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-authority"},
		Revision: "r1",
		Fields:   map[Field]string{FieldTitle: "Authority boundary"},
	}
	binding := testBinding()
	binding.Authority = AuthorityExternalPrimary
	if _, err := PreviewProjection(source, binding, testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "external-primary") {
		t.Fatalf("external-primary error = %v", err)
	}

	binding = testBinding()
	binding.Connection.Endpoint = "https://person:secret@provider.invalid/api?token=secret#private"
	if _, err := PreviewProjection(source, binding, testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "must not contain") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret endpoint error = %v", err)
	}
}

func TestSourceRefusesDuplicateAndSelfRelations(t *testing.T) {
	base := PlanningObject{
		Ref:      ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-source"},
		Revision: "r1",
		Fields:   map[Field]string{FieldTitle: "Relation identity"},
	}
	target := Relation{Kind: RelationDependsOn, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-other"}}
	duplicate := base
	duplicate.Relations = []Relation{target, target}
	if _, err := PreviewProjection(duplicate, testBinding(), testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "duplicate relation") {
		t.Fatalf("duplicate relation error = %v", err)
	}

	self := base
	self.Relations = []Relation{{Kind: RelationDependsOn, Target: base.Ref}}
	if _, err := PreviewProjection(self, testBinding(), testCapabilities(), OperationCreate); err == nil || !strings.Contains(err.Error(), "self-cycle") {
		t.Fatalf("self-cycle error = %v", err)
	}
}

func TestBindingRejectsUnknownAndDuplicateRequiredFields(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Binding)
		want string
	}{
		{"unknown mapped field", func(binding *Binding) {
			mapping := binding.Mapping.Kinds[KindMission]
			mapping.Fields["mystery"] = "mystery"
			binding.Mapping.Kinds[KindMission] = mapping
		}, "invalid field"},
		{"unknown required field", func(binding *Binding) {
			binding.Mapping.RequiredFields[KindMission] = []Field{"mystery"}
		}, "invalid field"},
		{"duplicate required field", func(binding *Binding) {
			binding.Mapping.RequiredFields[KindMission] = []Field{FieldStatus, FieldStatus}
		}, "duplicate field"},
		{"unknown required kind", func(binding *Binding) {
			binding.Mapping.RequiredFields["unknown"] = []Field{FieldStatus}
		}, "unmapped kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binding := testBinding()
			tc.edit(&binding)
			if err := ValidateBinding(binding); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
