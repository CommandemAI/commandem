package collabsync

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Acceptance is the existing thirteen-check runtime contract, using the real
// vault constructor, with the live-provider gap preserved. A mismatched
// capability revision must fail before any durable state or namespace write.
func obsidianVaultConformanceFixture(t *testing.T) (ConformanceFixture, string) {
	t.Helper()
	fixture := localMarkdownConformanceFixture(t)
	vault := obsidianFixture(t)
	driver, err := NewObsidianVaultConformanceDriver(vault)
	if err != nil {
		t.Fatal(err)
	}
	fixture.Name = "collaboration-obsidian-vault-files"
	fixture.Adapter = driver
	fixture.Binding.RemoteContainer = driver.adapter.Root()
	return fixture, vault
}

func TestObsidianVaultPassesReusableCollaborationConformance(t *testing.T) {
	fixture, vault := obsidianVaultConformanceFixture(t)
	before := obsidianUnrelatedBytes(t, vault)
	report := RunConformance(context.Background(), fixture)
	if !report.Passed() || report.Fixture != fixture.Name || report.Provider != LocalMarkdownProvider {
		t.Fatalf("Obsidian file conformance report=%+v", report)
	}
	required := []string{
		"capability_discovery_matches_behavioral_fixture",
		"cross_profile_credentials_write_nothing",
		"durable_binding_preserves_account_and_profile",
		"private_resource_auth_matches_capability",
		"reviewed_push_records_exact_content_free_receipt",
		"duplicate_delivery_reuses_operation_without_provider_replay",
		"accepted_write_crash_replay_is_exactly_once_logical_mutation",
		"throttled_partial_outage_retries_only_failed_operation",
		"outbound_deletion_retains_acknowledged_tombstone",
		"pagination_duplicate_replay_and_conflict_are_cursor_atomic",
		"hostile_payload_and_cross_account_provenance_write_nothing",
		"comment_apply_replay_preserves_exact_provenance_identity",
		"concurrent_note_edits_create_durable_non_lww_conflict",
	}
	if len(report.Checks) != len(required) {
		t.Fatalf("conformance check count=%d, want %d", len(report.Checks), len(required))
	}
	for _, name := range required {
		if !conformancePassed(report, name) {
			t.Errorf("required Obsidian file check %q did not pass", name)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" || report.Open[0].Reason == "" {
		t.Fatalf("live application/provider boundary lost: %+v", report.Open)
	}
	driver := fixture.Adapter.(*ObsidianVaultConformanceDriver)
	if driver.adapter.vaultRoot == "" || filepath.Dir(driver.adapter.Root()) != driver.adapter.vaultRoot {
		t.Fatal("conformance skipped the production vault scope")
	}
	assertObsidianUnrelatedBytes(t, vault, before)
}

func TestObsidianVaultConformanceRejectsCapabilityDriftBeforeWrites(t *testing.T) {
	fixture, vault := obsidianVaultConformanceFixture(t)
	fixture.Capabilities.EvidenceRevision += "/unverified"
	report := RunConformance(context.Background(), fixture)
	if report.Passed() || len(report.Checks) != 1 || conformancePassed(report, "capability_discovery_matches_behavioral_fixture") {
		t.Fatalf("mismatched capability evidence passed: %+v", report)
	}
	state, loadReport, err := fixture.Store.Load()
	if err != nil || !loadReport.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("failed discovery wrote state: state=%+v report=%+v err=%v", state, loadReport, err)
	}
	if _, err := os.Stat(filepath.Join(vault, ObsidianManagedFolder)); !os.IsNotExist(err) {
		t.Fatalf("failed discovery created a managed namespace: %v", err)
	}
}

func TestObsidianVaultConformanceConstructorRequiresExistingVault(t *testing.T) {
	ordinary := t.TempDir()
	if _, err := NewObsidianVaultConformanceDriver(ordinary); err == nil {
		t.Fatal("ordinary directory passed the vault constructor")
	}
	if entries, err := os.ReadDir(ordinary); err != nil || len(entries) != 0 {
		t.Fatalf("rejected vault construction wrote files: entries=%v err=%v", entries, err)
	}
	vault := obsidianFixture(t)
	before := obsidianUnrelatedBytes(t, vault)
	if _, err := NewObsidianVaultConformanceDriver(vault); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(vault, ObsidianManagedFolder)); !os.IsNotExist(err) {
		t.Fatalf("valid construction created a namespace: %v", err)
	}
	assertObsidianUnrelatedBytes(t, vault, before)
}
