package collabsync

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func collaborationConformanceFixture(t *testing.T) ConformanceFixture {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 7, 0, 0, 0, time.UTC)}
	binding := testBinding(ArtifactComment)
	binding.Direction = DirectionBoth
	binding.Authority = AuthorityLocalPrimary
	binding.Mapping.Kinds[ArtifactNote] = testBinding(ArtifactNote).Mapping.Kinds[ArtifactNote]
	capabilities := testCapabilities()
	comment := localCommentChange()
	base := noteChange("note-conformance", "note-r1", "", "base", Provenance{Origin: OriginLocal})
	local := noteChange("note-conformance", "note-r2-local", "note-r1", "local", Provenance{Origin: OriginLocal})
	remote := noteChange("note-conformance", "note-r2-remote", "note-r1", "remote", Provenance{Origin: OriginLocal})
	return ConformanceFixture{
		Name:         "collaboration-adversarial-fake",
		Store:        NewOperationsStore(filepath.Join(dir, "operations.json"), clock),
		Native:       NewNativeStore(filepath.Join(dir, "native.json")),
		Clock:        clock,
		Adapter:      NewAdversarialFakeAdapter(capabilities),
		Binding:      binding,
		Capabilities: capabilities,
		Credential:   CredentialReference{Profile: binding.Connection.Profile, Reference: "CONFORMANCE_TEST_KEY"},
		Comment:      comment,
		NoteBase:     base,
		NoteLocal:    local,
		NoteRemote:   remote,
	}
}

func TestAdversarialFakePassesReusableCollaborationConformance(t *testing.T) {
	report := RunConformance(context.Background(), collaborationConformanceFixture(t))
	if !report.Passed() {
		t.Fatalf("conformance report failed: %+v", report)
	}
	required := []string{
		"capability_discovery_matches_behavioral_fixture",
		"cross_profile_credentials_write_nothing",
		"private_resource_auth_matches_capability",
		"reviewed_push_records_exact_content_free_receipt",
		"duplicate_delivery_reuses_operation_without_provider_replay",
		"throttled_partial_outage_retries_only_failed_operation",
		"outbound_deletion_retains_acknowledged_tombstone",
		"pagination_duplicate_replay_and_conflict_are_cursor_atomic",
		"hostile_payload_and_cross_account_provenance_write_nothing",
		"comment_apply_replay_preserves_exact_provenance_identity",
		"concurrent_note_edits_create_durable_non_lww_conflict",
	}
	for _, name := range required {
		if !conformancePassed(report, name) {
			t.Fatalf("required conformance check %q did not pass: %+v", name, report.Checks)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" {
		t.Fatalf("honest conformance boundary = %+v", report.Open)
	}
}

func TestConformanceRejectsUntruthfulCapabilityDiscovery(t *testing.T) {
	fixture := collaborationConformanceFixture(t)
	fake := fixture.Adapter.(*AdversarialFakeAdapter)
	fake.Capabilities.EvidenceRevision = "different-from-behavioral-fixture"
	report := RunConformance(context.Background(), fixture)
	if report.Passed() || conformancePassed(report, "capability_discovery_matches_behavioral_fixture") {
		t.Fatalf("untruthful capabilities passed: %+v", report)
	}
	state, loadReport, err := fixture.Store.Load()
	if err != nil || !loadReport.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("failed discovery wrote state: state=%+v report=%+v err=%v", state, loadReport, err)
	}
}

func TestConformancePrivateResourceRefusalMatchesUnsupportedClaim(t *testing.T) {
	fixture := collaborationConformanceFixture(t)
	capabilities := fixture.Capabilities
	for kind, resource := range capabilities.Resources {
		resource.Features[FeaturePrivateResources] = Capability{Support: SupportUnsupported, Reason: "fixture deliberately lacks private ACLs"}
		capabilities.Resources[kind] = resource
	}
	fixture.Capabilities = capabilities
	fixture.Adapter = NewAdversarialFakeAdapter(capabilities)
	report := RunConformance(context.Background(), fixture)
	if !report.Passed() || !conformancePassed(report, "private_resource_auth_matches_capability") {
		t.Fatalf("truthful unsupported private-resource fixture failed: %+v", report)
	}
}

func conformancePassed(report ConformanceReport, name string) bool {
	for _, check := range report.Checks {
		if check.Name == name {
			return check.Passed
		}
	}
	return false
}
