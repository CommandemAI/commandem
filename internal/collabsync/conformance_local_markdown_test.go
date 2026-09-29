package collabsync

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// localMarkdownConformanceFixture mirrors collaborationConformanceFixture
// (conformance_test.go) but plugs in the REAL LocalMarkdownAdapter, wrapped
// by LocalMarkdownConformanceDriver, instead of AdversarialFakeAdapter. The
// binding's Mapping and the fixture's Capabilities must match exactly what
// LocalMarkdownAdapter.Describe reports (RunConformance's first check is a
// reflect.DeepEqual against this), so both come from LocalMarkdownMapping()
// and LocalMarkdownCapabilities() directly rather than a hand-copied literal.
func localMarkdownConformanceFixture(t *testing.T) ConformanceFixture {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 7, 0, 0, 0, time.UTC)}
	collabRoot := filepath.Join(dir, "collab-root")
	driver, err := NewLocalMarkdownConformanceDriver(collabRoot)
	if err != nil {
		t.Fatalf("new Local Markdown conformance driver: %v", err)
	}
	mapping := LocalMarkdownMapping()
	// RemoteContainer must be exactly the adapter's own root: Local Markdown's
	// validateRequestBinding refuses a binding whose container does not
	// filepath.Clean-match the adapter it is called on, so the binding cannot
	// point at a different folder than the one this driver was constructed
	// with.
	binding := Binding{
		ID:             "binding-local-markdown-conformance",
		Connection:     ConnectionRef{Provider: LocalMarkdownProvider, Account: "local", Profile: "default"},
		LocalProjectID: "project-commandem", RemoteContainer: driver.adapter.Root(),
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: mapping,
	}
	capabilities := LocalMarkdownCapabilities()
	comment := localCommentChange()
	base := noteChange("note-conformance", "note-r1", "", "base", Provenance{Origin: OriginLocal})
	local := noteChange("note-conformance", "note-r2-local", "note-r1", "local", Provenance{Origin: OriginLocal})
	remote := noteChange("note-conformance", "note-r2-remote", "note-r1", "remote", Provenance{Origin: OriginLocal})
	return ConformanceFixture{
		Name:         "collaboration-local-markdown",
		Store:        NewOperationsStore(filepath.Join(dir, "operations.json"), clock),
		Native:       NewNativeStore(filepath.Join(dir, "native.json")),
		Clock:        clock,
		Adapter:      driver,
		Binding:      binding,
		Capabilities: capabilities,
		// No Reference: Local Markdown has nothing to authenticate and its own
		// validateRequestBinding refuses a non-empty credential reference,
		// matching how ApplyLocalMarkdownWrite registers a real binding.
		Credential: CredentialReference{Profile: binding.Connection.Profile},
		Comment:    comment,
		NoteBase:   base,
		NoteLocal:  local,
		NoteRemote: remote,
	}
}

// TestLocalMarkdownPassesReusableCollaborationConformance is mission 609
// task 8: the reusable conformance suite (task 7) had only ever proven it
// catches a HOSTILE adapter (AdversarialFakeAdapter). This proves the SAME
// suite, unmodified, passes against Commandem's own real, honestly narrower
// adapter -- Local Markdown correctly declines revision history, remote
// preconditions, webhooks, and deep links, and the suite must accept that
// truthful narrowness rather than demanding universal support.
func TestLocalMarkdownPassesReusableCollaborationConformance(t *testing.T) {
	report := RunConformance(context.Background(), localMarkdownConformanceFixture(t))
	if !report.Passed() {
		t.Fatalf("Local Markdown conformance report failed: %+v", report)
	}
	if report.Provider != LocalMarkdownProvider {
		t.Fatalf("report.Provider = %q, want %q", report.Provider, LocalMarkdownProvider)
	}
	// Same check-name floor conformance_test.go pins for the adversarial
	// fake: a real regression in the shared engine must fail identically
	// for every adapter plugged into it, not just the fake.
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
	seen := map[string]bool{}
	for _, check := range report.Checks {
		seen[check.Name] = true
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("Local Markdown conformance report is missing check %q", name)
		}
	}
	// The driver's own PushCount/PushMutationCount instrumentation is not a
	// separate untested path: "duplicate_delivery_reuses_operation_without_
	// provider_replay" and "accepted_write_crash_replay_is_exactly_once_
	// logical_mutation" above both assert on it directly against the real
	// adapter's own idempotency dedup, through the real preview-signing
	// pipeline -- asserted again here so a regression fails by name, not
	// only inside the aggregate report.
	for _, name := range []string{
		"duplicate_delivery_reuses_operation_without_provider_replay",
		"accepted_write_crash_replay_is_exactly_once_logical_mutation",
	} {
		for _, check := range report.Checks {
			if check.Name == name && !check.Passed {
				t.Errorf("%s failed: %s", name, check.Detail)
			}
		}
	}
}
