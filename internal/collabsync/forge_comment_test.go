package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// forgeCommentBinding is the shared local-primary + bidirectional forge binding
// used by the integration tests. Its RemoteContainer names the one GitHub issue
// the native thread mirrors to (owner/repo#issue).
func forgeCommentBinding() Binding {
	return Binding{
		ID:             "binding-forge-github",
		Connection:     ConnectionRef{Provider: ForgeGitHubProvider, Account: "octo", Profile: "focused"},
		LocalProjectID: "project-commandem", RemoteContainer: "octo/commandem#42",
		Direction: DirectionBoth, Authority: AuthorityLocalPrimary,
		Mapping: ForgeGitHubMapping(),
	}
}

func forgeAuthorityFixture(t *testing.T, gh GHRunner) (*AuthorityEngine, *ForgeCommentAdapter, *fakeClock, Binding, Capabilities) {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 13, 0, 0, 0, time.UTC)}
	ops := NewOperationsStore(filepath.Join(dir, "operations.json"), clock)
	native := NewNativeStore(filepath.Join(dir, "native.json"))
	binding := forgeCommentBinding()
	caps := ForgeGitHubCapabilities()
	adapter, err := NewGitHubForgeCommentAdapter("github", gh, filepath.Join(dir, "forge-state"))
	if err != nil {
		t.Fatalf("new forge adapter: %v", err)
	}
	if err := ops.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatalf("save forge binding: %v", err)
	}
	return NewAuthorityEngine(native, ops), adapter, clock, binding, caps
}

// --- Task 7: optional forge capability + clean forge=none disclosure ---

func TestForgeNoneDisclosesCleanlyWithoutConfusingError(t *testing.T) {
	adapter, err := NewGitHubForgeCommentAdapter("none", &stubGH{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, describeErr := adapter.Describe(context.Background(), ConnectionRef{Provider: ForgeGitHubProvider, Account: "octo", Profile: "focused"})
	var unavailable *ForgeUnavailableError
	if !errors.As(describeErr, &unavailable) {
		t.Fatalf("forge=none Describe error = %v, want *ForgeUnavailableError", describeErr)
	}
	// A clean, self-describing disclosure -- names forge="none" and reassures
	// that comments remain local, never a raw/confusing failure.
	msg := describeErr.Error()
	if !strings.Contains(msg, `"none"`) || !strings.Contains(strings.ToLower(msg), "local thread") {
		t.Fatalf("forge=none disclosure is not self-describing: %q", msg)
	}
	disclosure := adapter.Disclosure()
	if disclosure.Available || disclosure.Provider != ForgeGitHubProvider || disclosure.Reason == "" {
		t.Fatalf("forge=none disclosure = %+v", disclosure)
	}
	// A staged push at forge=none fails PERMANENTLY and cleanly -- never confused
	// with a lost comment.
	_, pushErr := adapter.PushCapability(context.Background(), CapabilityPushRequest{})
	var delivery *DeliveryError
	if !errors.As(pushErr, &delivery) || delivery.Kind != FailurePermanent || delivery.Code != "forge_not_configured" {
		t.Fatalf("forge=none push error = %v", pushErr)
	}
}

func TestForgeUnknownForgeDisclosesDistinctlyFromNone(t *testing.T) {
	adapter, err := NewGitHubForgeCommentAdapter("gitlab", &stubGH{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disclosure := adapter.Disclosure()
	if disclosure.Available || disclosure.Forge != "gitlab" {
		t.Fatalf("unknown forge disclosure = %+v", disclosure)
	}
	if !strings.Contains(disclosure.Reason, "gitlab") || !strings.Contains(disclosure.Reason, "no external-comment adapter yet") {
		t.Fatalf("unknown forge reason = %q", disclosure.Reason)
	}
}

func TestForgeGitHubDescribeAdvertisesHonestCommentCapabilities(t *testing.T) {
	for _, forge := range []string{"github", "", "GitHub"} {
		adapter, err := NewGitHubForgeCommentAdapter(forge, &stubGH{}, t.TempDir())
		if err != nil {
			t.Fatalf("forge %q: %v", forge, err)
		}
		caps, describeErr := adapter.Describe(context.Background(), ConnectionRef{Provider: ForgeGitHubProvider, Account: "octo", Profile: "focused"})
		if describeErr != nil {
			t.Fatalf("forge %q describe: %v", forge, describeErr)
		}
		if err := ValidateCapabilities(caps); err != nil {
			t.Fatalf("forge %q capabilities invalid: %v", forge, err)
		}
		if caps.Provider != ForgeGitHubProvider {
			t.Fatalf("forge %q provider = %q", forge, caps.Provider)
		}
		comment, ok := caps.Resources[ArtifactComment]
		if !ok {
			t.Fatalf("forge %q advertises no comment resource", forge)
		}
		if comment.Operations[OperationCreate].Support != SupportSupported {
			t.Fatalf("forge %q does not support comment create", forge)
		}
		// The whole point of task 7: an authenticated private repository works.
		if comment.Features[FeaturePrivateResources].Support != SupportSupported {
			t.Fatalf("forge %q does not advertise private-resource support", forge)
		}
		// Honest narrowness: it does NOT claim notes.
		if _, ok := caps.Resources[ArtifactNote]; ok {
			t.Fatalf("forge %q dishonestly advertises Note capability", forge)
		}
	}
}

// TestForgeCommentErrorClassificationDistinguishesAuthFromMissing is the core
// task-8 CORRECTNESS guard: a private-repository authorization failure (GitHub
// returns it as HTTP 404, masking a repo the token cannot see) must classify as
// an access failure that preserves the local comment, NEVER as a missing/lost
// comment. This test goes RED if 404 is ever mapped to a "not_found"/"missing"
// comment code.
func TestForgeCommentErrorClassificationDistinguishesAuthFromMissing(t *testing.T) {
	cases := []struct {
		name     string
		stderr   string
		wantKind FailureKind
		wantCode string
	}{
		{"unauthenticated_401", "gh: HTTP 401: Bad credentials", FailurePermanent, "forge_not_authenticated"},
		{"not_logged_in", "To get started with GitHub CLI, please run: gh auth login", FailurePermanent, "forge_not_authenticated"},
		{"forbidden_403", "gh: HTTP 403: Forbidden", FailurePermanent, "forge_authorization_denied"},
		{"private_repo_404", "gh: HTTP 404: Not Found (https://api.github.com/repos/octo/private/issues/42/comments)", FailurePermanent, "forge_authorization_denied"},
		{"rate_limited_429", "gh: HTTP 429: rate limit exceeded", FailureRateLimit, "forge_rate_limited"},
		{"server_error_503", "gh: HTTP 503: Service Unavailable", FailureTransient, "forge_server_error"},
		{"generic_failure", "gh: something unexpected", FailureTransient, "forge_cli_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := classifyGHResult(GHResult{Stderr: []byte(tc.stderr), ExitCode: 1})
			var delivery *DeliveryError
			if !errors.As(err, &delivery) {
				t.Fatalf("classify returned %v, want *DeliveryError", err)
			}
			if delivery.Kind != tc.wantKind || delivery.Code != tc.wantCode {
				t.Fatalf("classify %q = kind %q code %q, want kind %q code %q", tc.name, delivery.Kind, delivery.Code, tc.wantKind, tc.wantCode)
			}
			// No classified gh failure may read as a missing/lost local comment.
			low := strings.ToLower(delivery.Error())
			for _, banned := range []string{"comment is missing", "comment not found", "comment was lost", "no such comment"} {
				if strings.Contains(low, banned) {
					t.Fatalf("classify %q message %q reads as a lost comment", tc.name, delivery.Error())
				}
			}
		})
	}
	// A process-start failure (gh absent) is transient and distinct, never a
	// missing comment.
	start := forgeCliUnavailable(errors.New("exec: \"gh\": executable file not found in $PATH"))
	var delivery *DeliveryError
	if !errors.As(start, &delivery) || delivery.Kind != FailureTransient || delivery.Code != "forge_cli_unavailable" {
		t.Fatalf("gh-absent classification = %v", start)
	}
}

// --- Task 8: idempotency dedup (no double-post) ---

func TestForgeCommentIdempotencyPreventsDoublePost(t *testing.T) {
	dir := t.TempDir()
	clock := &fakeClock{now: time.Date(2026, 9, 29, 13, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(dir, "operations.json"), clock)
	binding := forgeCommentBinding()
	caps := ForgeGitHubCapabilities()
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	gh := &stubGH{}
	adapter, err := NewGitHubForgeCommentAdapter("github", gh, filepath.Join(dir, "forge-state"))
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	capBinding, ok := capabilityBinding(state, CollaborationCapability, binding.ID)
	if !ok {
		t.Fatal("forge binding not found")
	}
	source := testCommentSource()
	preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	request := CapabilityPushRequest{Binding: capBinding, Payload: payload, PreviewDigest: preview.Digest, ReviewDigest: "sha256:" + strings.Repeat("a", 64), IdempotencyKey: "idem-forge-crash-window"}

	first, err := adapter.PushCapability(context.Background(), request)
	if err != nil || first.RemoteID == "" {
		t.Fatalf("first push = %+v err=%v", first, err)
	}
	// Exact replay after an accepted-write crash: same provider identity, and NO
	// second gh call -- so the mirror never double-posts a comment.
	second, err := adapter.PushCapability(context.Background(), request)
	if err != nil || second != first {
		t.Fatalf("replay push = %+v err=%v (want %+v)", second, err, first)
	}
	if gh.callCount() != 1 {
		t.Fatalf("gh was called %d times for one idempotent create; want 1 (no double-post)", gh.callCount())
	}

	// Reusing the idempotency key for DIFFERENT reviewed bytes is refused, and
	// still performs no additional gh call.
	drifted := source
	drifted.ID += "-different"
	drifted.Revision += ":different"
	driftedPreview, err := store.Preview(drifted, binding.ID, caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	request.Payload, err = json.Marshal(driftedPreview)
	if err != nil {
		t.Fatal(err)
	}
	request.PreviewDigest = driftedPreview.Digest
	_, err = adapter.PushCapability(context.Background(), request)
	var delivery *DeliveryError
	if !errors.As(err, &delivery) || delivery.Code != "idempotency_collision" {
		t.Fatalf("different-byte replay error = %v, want idempotency_collision", err)
	}
	if gh.callCount() != 1 {
		t.Fatalf("collision performed a gh call: count=%d", gh.callCount())
	}
}

// --- Task 8: local-first failure atomicity through the real mirror path ---

// TestForgeMirrorPrivateRepoAuthFailureKeepsLocalCommentAndNamesAccess is the
// headline task-8 guarantee. A private-repository authorization failure (gh 404)
// must (1) leave the local comment durably saved, (2) surface a distinct access
// failure code, and (3) never be reported as a missing comment.
func TestForgeMirrorPrivateRepoAuthFailureKeepsLocalCommentAndNamesAccess(t *testing.T) {
	gh := &stubGH{respond: func(_ int, _ GHCommand) (GHResult, error) {
		return GHResult{Stderr: []byte("gh: HTTP 404: Not Found (https://api.github.com/repos/octo/private/issues/42/comments)"), ExitCode: 1}, nil
	}}
	engine, adapter, _, binding, caps := forgeAuthorityFixture(t, gh)
	change := localCommentChange()
	input, approval := approvedChange(t, engine, binding, change, caps, OperationCreate)

	// Local-first: the native comment is committed and the mirror is enqueued
	// before any gh attempt.
	result, err := engine.ApplyLocal(binding.ID, change, caps, OperationCreate, input, approval)
	if err != nil || !result.Persisted || result.Outbox == nil {
		t.Fatalf("ApplyLocal = %+v err=%v", result, err)
	}
	native, _, _ := engine.Native.Load()
	if len(native.Comments) != 1 {
		t.Fatalf("local comment not durable after enqueue: %+v", native.Comments)
	}

	// The mirror attempt fails with the authorization code -- NOT a missing
	// comment -- and the local comment is untouched.
	_, found, pushErr := engine.Operations.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
	if !found {
		t.Fatal("no due mirror operation was claimed")
	}
	var delivery *DeliveryError
	if !errors.As(pushErr, &delivery) || delivery.Kind != FailurePermanent || delivery.Code != "forge_authorization_denied" {
		t.Fatalf("mirror push error = %v, want permanent forge_authorization_denied", pushErr)
	}
	low := strings.ToLower(pushErr.Error())
	if !strings.Contains(low, "not lost") {
		t.Fatalf("auth-failure message does not reassure the comment is preserved: %q", pushErr.Error())
	}
	for _, banned := range []string{"comment is missing", "comment not found", "no such comment", "comment was lost"} {
		if strings.Contains(low, banned) {
			t.Fatalf("auth failure misreported as a missing comment: %q", pushErr.Error())
		}
	}

	native, _, _ = engine.Native.Load()
	if len(native.Comments) != 1 || native.Comments[0].Tombstone {
		t.Fatalf("local comment lost or tombstoned after mirror failure: %+v", native.Comments)
	}
	snapshot, err := LoadCollaborationSurface(engine.Operations, engine.Operations.clock.Now())
	if err != nil || len(snapshot.Operations) != 1 {
		t.Fatalf("surface = %+v err=%v", snapshot, err)
	}
	op := snapshot.Operations[0]
	if op.State != DeliveryFailed || op.FailureCode != "forge_authorization_denied" {
		t.Fatalf("mirror operation state = %s code = %q, want failed/forge_authorization_denied", op.State, op.FailureCode)
	}
	if len(snapshot.Receipts) != 1 || snapshot.Receipts[0].FailureCode != "forge_authorization_denied" {
		t.Fatalf("failure receipt = %+v", snapshot.Receipts)
	}
	if len(snapshot.Health) != 1 || snapshot.Health[0].State != "attention" || snapshot.Health[0].Failed != 1 {
		t.Fatalf("mirror health = %+v", snapshot.Health)
	}
}

// TestForgeMirrorTransientFailureRetainsDraftThenDeliversOnce proves a tracker
// failure retains a visible retry state (not a silent drop) and that retrying
// delivers the comment exactly once.
func TestForgeMirrorTransientFailureRetainsDraftThenDeliversOnce(t *testing.T) {
	var nextID int64
	gh := &stubGH{respond: func(callIndex int, _ GHCommand) (GHResult, error) {
		if callIndex == 0 {
			return GHResult{Stderr: []byte("gh: HTTP 503: Service Unavailable"), ExitCode: 1}, nil
		}
		nextID++
		body, _ := json.Marshal(map[string]any{"id": 700 + nextID, "node_id": "IC_x", "updated_at": "2026-09-29T00:00:00Z"})
		return GHResult{Stdout: body, ExitCode: 0}, nil
	}}
	engine, adapter, clock, binding, caps := forgeAuthorityFixture(t, gh)
	change := localCommentChange()
	input, approval := approvedChange(t, engine, binding, change, caps, OperationCreate)
	if result, err := engine.ApplyLocal(binding.ID, change, caps, OperationCreate, input, approval); err != nil || !result.Persisted {
		t.Fatalf("ApplyLocal = %+v err=%v", result, err)
	}

	policy := RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Second, Lease: time.Minute}
	if _, found, pushErr := engine.Operations.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, policy); !found || pushErr == nil {
		t.Fatalf("first mirror push found=%v err=%v (want a transient failure)", found, pushErr)
	}
	snapshot, err := LoadCollaborationSurface(engine.Operations, engine.Operations.clock.Now())
	if err != nil || len(snapshot.Operations) != 1 || snapshot.Operations[0].State != DeliveryRetry {
		t.Fatalf("after transient failure, operation = %+v err=%v (want retry)", snapshot.Operations, err)
	}
	if len(snapshot.Receipts) != 0 {
		t.Fatalf("a retryable failure wrote a terminal receipt: %+v", snapshot.Receipts)
	}
	if native, _, _ := engine.Native.Load(); len(native.Comments) != 1 {
		t.Fatalf("local comment not retained during retry: %+v", native)
	}

	clock.Advance(2 * time.Second)
	if _, found, pushErr := engine.Operations.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, policy); !found || pushErr != nil {
		t.Fatalf("retry mirror push found=%v err=%v (want success)", found, pushErr)
	}
	snapshot, err = LoadCollaborationSurface(engine.Operations, engine.Operations.clock.Now())
	if err != nil || len(snapshot.Operations) != 1 || snapshot.Operations[0].State != DeliveryDone {
		t.Fatalf("after retry, operation = %+v err=%v (want done)", snapshot.Operations, err)
	}
	if snapshot.Operations[0].Attempts != 2 {
		t.Fatalf("delivered comment took %d attempts, want 2", snapshot.Operations[0].Attempts)
	}
	if native, _, _ := engine.Native.Load(); len(native.Comments) != 1 {
		t.Fatalf("retry duplicated the local comment: %+v", native)
	}
	// gh was called exactly twice (one 503, one success) -- the failed attempt
	// created nothing, so there is no double-post.
	if gh.callCount() != 2 {
		t.Fatalf("gh call count = %d, want 2", gh.callCount())
	}
}
