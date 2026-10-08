package collabsync

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

// The real adapter handles discovery and HTTP pushes. As with the existing
// Local Markdown/Git drivers, queued pulls inject canonical hostile-provider
// cases into the shared engine. Direct tests separately exercise real DAV
// listing, GETs, pagination, provenance, and durable cursor refusal.
type webDAVConformanceDriver struct {
	adapter      *WebDAVManagedFilesAdapter
	server       *webDAVFixtureServer
	mu           sync.Mutex
	pushCount    int
	pullSteps    []fakePullStep
	pullRequests []CapabilityPullRequest
}

func (d *webDAVConformanceDriver) Describe(ctx context.Context, c ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, c)
}
func (d *webDAVConformanceDriver) PushCapability(ctx context.Context, r CapabilityPushRequest) (CapabilityPushResult, error) {
	result, err := d.adapter.PushCapability(ctx, r)
	if err == nil {
		d.mu.Lock()
		d.pushCount++
		d.mu.Unlock()
	}
	return result, err
}
func (d *webDAVConformanceDriver) PushCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushCount
}
func (d *webDAVConformanceDriver) PushMutationCount() int {
	d.server.mu.Lock()
	defer d.server.mu.Unlock()
	return d.server.mutations
}
func (d *webDAVConformanceDriver) QueuePull(cursor string, page CapabilityPullPage, failure error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	owned, _ := cloneConformanceValue(page)
	d.pullSteps = append(d.pullSteps, fakePullStep{expectedCursor: cursor, page: owned, failure: failure})
}
func (d *webDAVConformanceDriver) PullRequests() []CapabilityPullRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	owned, _ := cloneConformanceValue(d.pullRequests)
	return owned
}
func (d *webDAVConformanceDriver) PullCapability(_ context.Context, r CapabilityPullRequest) (CapabilityPullPage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pullRequests = append(d.pullRequests, r)
	if len(d.pullSteps) == 0 {
		return CapabilityPullPage{}, conformanceDeliveryError("unexpected_pull", "no WebDAV conformance pull was queued")
	}
	step := d.pullSteps[0]
	d.pullSteps = d.pullSteps[1:]
	if r.Cursor != step.expectedCursor {
		return CapabilityPullPage{}, conformanceDeliveryError("cursor_mismatch", "WebDAV conformance cursor does not match")
	}
	return step.page, step.failure
}

func TestWebDAVManagedFilesPassesReusableCollaborationConformance(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	driver := &webDAVConformanceDriver{adapter: f.adapter, server: f.server}
	fixture := ConformanceFixture{Name: "collaboration-webdav-managed-files", Store: NewOperationsStore(filepath.Join(t.TempDir(), "conformance-operations.json"), f.clock), Native: NewNativeStore(filepath.Join(t.TempDir(), "native.json")), Clock: f.clock, Adapter: driver, Binding: f.binding, Capabilities: f.caps, Credential: f.config.Credential, Comment: localCommentChange(), NoteBase: noteChange("webdav-note", "base", "", "base", Provenance{Origin: OriginLocal}), NoteLocal: noteChange("webdav-note", "local", "base", "local", Provenance{Origin: OriginLocal}), NoteRemote: noteChange("webdav-note", "remote", "base", "remote", Provenance{Origin: OriginLocal})}
	report := RunConformance(context.Background(), fixture)
	if !report.Passed() {
		t.Fatalf("WebDAV conformance failed: %+v", report)
	}
	required := []string{"capability_discovery_matches_behavioral_fixture", "cross_profile_credentials_write_nothing", "durable_binding_preserves_account_and_profile", "private_resource_auth_matches_capability", "reviewed_push_records_exact_content_free_receipt", "duplicate_delivery_reuses_operation_without_provider_replay", "accepted_write_crash_replay_is_exactly_once_logical_mutation", "throttled_partial_outage_retries_only_failed_operation", "outbound_deletion_retains_acknowledged_tombstone", "pagination_duplicate_replay_and_conflict_are_cursor_atomic", "hostile_payload_and_cross_account_provenance_write_nothing", "comment_apply_replay_preserves_exact_provenance_identity", "concurrent_note_edits_create_durable_non_lww_conflict"}
	if report.Provider != WebDAVManagedFilesProvider || len(report.Checks) != len(required) {
		t.Fatalf("unexpected conformance scope: %+v", report)
	}
	seen := map[string]bool{}
	for _, check := range report.Checks {
		seen[check.Name] = check.Passed
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("required delivered check missing/failed: %s", name)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" {
		t.Fatalf("live certification gap was lost: %+v", report.Open)
	}
}
