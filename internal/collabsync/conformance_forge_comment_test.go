package collabsync

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// stubGH is the deterministic, race-safe fake `gh` seam used by every forge
// comment test. By default it answers a comment create/edit with an
// incrementing GitHub-shaped id and exit 0; `respond` overrides that to
// simulate an error result (non-zero exit + stderr) or a process-start failure
// (a non-nil error). It records every invocation so a test can assert the
// number of real gh calls (the dedup / no-double-post proof).
type stubGH struct {
	mu      sync.Mutex
	calls   []GHCommand
	nextID  int64
	respond func(callIndex int, cmd GHCommand) (GHResult, error)
}

func (s *stubGH) Run(_ context.Context, cmd GHCommand) (GHResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := len(s.calls)
	s.calls = append(s.calls, cmd)
	if s.respond != nil {
		return s.respond(idx, cmd)
	}
	s.nextID++
	body, _ := json.Marshal(map[string]any{
		"id":         s.nextID,
		"node_id":    fmt.Sprintf("IC_node_%d", s.nextID),
		"updated_at": "2026-09-29T00:00:00Z",
		"html_url":   fmt.Sprintf("https://github.com/octo/commandem/issues/42#issuecomment-%d", s.nextID),
	})
	return GHResult{Stdout: body, ExitCode: 0}, nil
}

func (s *stubGH) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func forgeCommentConformanceFixture(t *testing.T) ConformanceFixture {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 7, 0, 0, 0, time.UTC)}
	driver, err := NewForgeCommentConformanceDriver(&stubGH{}, filepath.Join(dir, "forge-state"))
	if err != nil {
		t.Fatalf("new forge comment conformance driver: %v", err)
	}
	binding := Binding{
		ID:             "binding-forge-github-conformance",
		Connection:     ConnectionRef{Provider: ForgeGitHubProvider, Account: "octo", Profile: "default"},
		LocalProjectID: "project-commandem", RemoteContainer: "octo/commandem#42",
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: ForgeGitHubMapping(),
	}
	comment := localCommentChange()
	base := noteChange("note-conformance", "note-r1", "", "base", Provenance{Origin: OriginLocal})
	local := noteChange("note-conformance", "note-r2-local", "note-r1", "local", Provenance{Origin: OriginLocal})
	remote := noteChange("note-conformance", "note-r2-remote", "note-r1", "remote", Provenance{Origin: OriginLocal})
	return ConformanceFixture{
		Name:         "collaboration-forge-github",
		Store:        NewOperationsStore(filepath.Join(dir, "operations.json"), clock),
		Native:       NewNativeStore(filepath.Join(dir, "native.json")),
		Clock:        clock,
		Adapter:      driver,
		Binding:      binding,
		Capabilities: ForgeGitHubCapabilities(),
		// gh owns its own authentication, so the binding carries no credential
		// reference (matching how validateRequestBinding treats it).
		Credential: CredentialReference{Profile: binding.Connection.Profile},
		Comment:    comment,
		NoteBase:   base,
		NoteLocal:  local,
		NoteRemote: remote,
	}
}

// TestForgeCommentPassesReusableCollaborationConformance is Mission 608 task 7:
// the GitHub forge comment adapter is a second real (network) adapter proven
// against the SAME unmodified reusable suite that the adversarial fake and Local
// Markdown pass. It confirms the shared engine accepts an honestly narrower
// forge adapter (comments only; no notes, reactions, webhooks, or attachments)
// and that its idempotency dedup is exactly-once even across an accepted-write
// crash replay.
func TestForgeCommentPassesReusableCollaborationConformance(t *testing.T) {
	report := RunConformance(context.Background(), forgeCommentConformanceFixture(t))
	if !report.Passed() {
		t.Fatalf("forge comment conformance report failed: %+v", report)
	}
	if report.Provider != ForgeGitHubProvider {
		t.Fatalf("report.Provider = %q, want %q", report.Provider, ForgeGitHubProvider)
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
	for _, name := range required {
		if !conformancePassed(report, name) {
			t.Fatalf("required conformance check %q did not pass: %+v", name, report.Checks)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" {
		t.Fatalf("honest conformance boundary = %+v", report.Open)
	}
}

// TestForgeCommentConformanceRejectsUntruthfulDiscovery proves the same suite
// still convicts a forge adapter whose discovery lies, and that the failed
// discovery writes no state -- the negative control that keeps the passing run
// above honest.
func TestForgeCommentConformanceRejectsUntruthfulDiscovery(t *testing.T) {
	fixture := forgeCommentConformanceFixture(t)
	fixture.Capabilities.EvidenceRevision = "different-from-real-forge-fixture"
	report := RunConformance(context.Background(), fixture)
	if report.Passed() || conformancePassed(report, "capability_discovery_matches_behavioral_fixture") {
		t.Fatalf("untruthful forge discovery passed: %+v", report)
	}
	state, loadReport, err := fixture.Store.Load()
	if err != nil || !loadReport.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("failed discovery wrote state: state=%+v report=%+v err=%v", state, loadReport, err)
	}
}
