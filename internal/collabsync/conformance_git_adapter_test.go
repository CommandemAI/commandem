package collabsync

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// gitAdapterConformanceRepo creates a throwaway BARE repository (standing in
// for an ordinary remote such as GitHub) under a temp dir, plus a clone of
// it that NewGitAdapter will exclusively manage. It never touches this
// project's own .git or any real network remote. The clone's local identity
// is configured explicitly rather than relying on the test machine's global
// git config, which may be unset in CI.
func gitAdapterConformanceRepo(t *testing.T) (clone string) {
	t.Helper()
	dir := t.TempDir()
	bare := filepath.Join(dir, "remote.git")
	clone = filepath.Join(dir, "clone")
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "--quiet", "--bare", bare)
	run("clone", "--quiet", bare, clone)
	run("-C", clone, "config", "user.name", "Commandem Test")
	run("-C", clone, "config", "user.email", "commandem-test@example.com")
	run("-C", clone, "config", "commit.gpgsign", "false")
	return clone
}

func gitAdapterConformanceFixture(t *testing.T) ConformanceFixture {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 7, 0, 0, 0, time.UTC)}
	clone := gitAdapterConformanceRepo(t)
	driver, err := NewGitConformanceDriver(clone, "collab", "notes")
	if err != nil {
		t.Fatalf("new generic Git conformance driver: %v", err)
	}
	mapping := GitAdapterMapping()
	binding := Binding{
		ID:             "binding-generic-git-conformance",
		Connection:     ConnectionRef{Provider: GenericGitProvider, Account: "origin", Profile: "default"},
		LocalProjectID: "project-commandem", RemoteContainer: driver.adapter.Repository(),
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: mapping,
	}
	capabilities := GitAdapterCapabilities()
	comment := localCommentChange()
	base := noteChange("note-conformance", "note-r1", "", "base", Provenance{Origin: OriginLocal})
	local := noteChange("note-conformance", "note-r2-local", "note-r1", "local", Provenance{Origin: OriginLocal})
	remote := noteChange("note-conformance", "note-r2-remote", "note-r1", "remote", Provenance{Origin: OriginLocal})
	return ConformanceFixture{
		Name:         "collaboration-generic-git",
		Store:        NewOperationsStore(filepath.Join(dir, "operations.json"), clock),
		Native:       NewNativeStore(filepath.Join(dir, "native.json")),
		Clock:        clock,
		Adapter:      driver,
		Binding:      binding,
		Capabilities: capabilities,
		// No Reference: auth delegates to the clone's already-configured git
		// identity and credential helper, matching validateRequestBinding,
		// which does not require (or forbid) a stored credential reference.
		Credential: CredentialReference{Profile: binding.Connection.Profile},
		Comment:    comment,
		NoteBase:   base,
		NoteLocal:  local,
		NoteRemote: remote,
	}
}

// TestGitAdapterPassesReusableCollaborationConformance is Mission 610's
// conformance proof for the real (non-stub) generic Git adapter: the SAME
// suite Mission 609 proved catches a hostile adapter, unmodified, against a
// real adapter that shells real git commands against a real bare "remote"
// repository -- including the crash-replay and throttled-retry checks that
// specifically exercise pushWithConflictDetection's pull-before-push
// discipline under the engine's own retry/backoff.
func TestGitAdapterPassesReusableCollaborationConformance(t *testing.T) {
	report := RunConformance(context.Background(), gitAdapterConformanceFixture(t))
	if !report.Passed() {
		t.Fatalf("generic Git conformance report failed: %+v", report)
	}
	if report.Provider != GenericGitProvider {
		t.Fatalf("report.Provider = %q, want %q", report.Provider, GenericGitProvider)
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
	seen := map[string]bool{}
	for _, check := range report.Checks {
		seen[check.Name] = true
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("generic Git conformance report is missing check %q", name)
		}
	}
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
