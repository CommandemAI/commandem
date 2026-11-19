package githubadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
)

// These are synthetic fixture markers, never actual provider content. In the
// causal witness the code marker occurs only in the runner's MutationError.Code;
// neither reviewed source nor pre-delivery operations bytes contain it.
const (
	privateRunnerCodeFixture  = "provider_private_payload_v1"
	privateRunnerCauseFixture = "fixture_cause_not_for_journal_v1"
)

func TestAdapterFailureCodeKnownRunnerVocabulary(t *testing.T) {
	cases := []struct {
		code string
		kind MutationFailureKind
	}{
		{"invalid_request", MutationFailurePermanent},
		{"login_mismatch", MutationFailurePermanent},
		{"repository_not_eligible", MutationFailurePermanent},
		{"invalid_issue", MutationFailurePermanent},
		{"invalid_reviewed_fields", MutationFailurePermanent},
		{"invalid_patch", MutationFailurePermanent},
		{"invalid_result", MutationFailurePermanent},
		{"invalid_response", MutationFailurePermanent},
		{"cli_unavailable", MutationFailureTransient},
		{"cli_failed", MutationFailureTransient},
		{"rate_limited", MutationFailureRateLimit},
		{"authentication_failed", MutationFailurePermanent},
		{"permission_denied", MutationFailurePermanent},
		{"target_not_found", MutationFailurePermanent},
		{"validation_failed", MutationFailurePermanent},
		{"server_error", MutationFailureTransient},
		{"network_unavailable", MutationFailureTransient},
		{"mutation_failed", MutationFailureTransient},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
				code: tc.code, kind: tc.kind, wantCode: tc.code,
				retryAfter: 37 * time.Second, maxAttempts: 3,
			})
		})
	}
}

func TestAdapterFailureCodePrivacyUnknownRunnerCodes(t *testing.T) {
	cases := []struct {
		name        string
		code        string
		kind        MutationFailureKind
		maxAttempts int
		wrapped     bool
	}{
		{"safe_shaped_transient", privateRunnerCodeFixture, MutationFailureTransient, 3, false},
		{"safe_shaped_rate_limit", privateRunnerCodeFixture, MutationFailureRateLimit, 3, false},
		{"safe_shaped_permanent", privateRunnerCodeFixture, MutationFailurePermanent, 3, false},
		{"safe_shaped_exhausted", privateRunnerCodeFixture, MutationFailureTransient, 1, false},
		{"safe_shaped_wrapped", privateRunnerCodeFixture, MutationFailureTransient, 3, true},
		{"safe_shaped_trimmed", " \t" + privateRunnerCodeFixture + "\n", MutationFailurePermanent, 3, false},
		{"empty", "", MutationFailurePermanent, 3, false},
		{"whitespace", " \t\r\n", MutationFailurePermanent, 3, false},
		{"uppercase", "UNKNOWN_PROVIDER_PAYLOAD", MutationFailurePermanent, 3, false},
		{"internal_space", "unknown provider payload", MutationFailurePermanent, 3, false},
		{"punctuation", "unknown/provider.payload", MutationFailurePermanent, 3, false},
		{"control", "unknown\x00payload", MutationFailurePermanent, 3, false},
		{"too_long", strings.Repeat("x", 65), MutationFailurePermanent, 3, false},
		{"unicode", "unknown_\u00e9", MutationFailurePermanent, 3, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
				code: tc.code, kind: tc.kind, wantCode: "mutation_failed",
				retryAfter: 37 * time.Second, maxAttempts: tc.maxAttempts, wrapped: tc.wrapped,
			})
		})
	}
}

func TestAdapterFailureCodeClassificationControls(t *testing.T) {
	t.Run("recognized_surrounding_whitespace", func(t *testing.T) {
		assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
			code: " \tvalidation_failed\r\n", kind: MutationFailurePermanent,
			wantCode: "validation_failed", retryAfter: 37 * time.Second, maxAttempts: 3,
		})
	})
	t.Run("wrapped_recognized_rate_limit", func(t *testing.T) {
		assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
			code: "rate_limited", kind: MutationFailureRateLimit,
			wantCode: "rate_limited", retryAfter: 37 * time.Second, maxAttempts: 3, wrapped: true,
		})
	})
	for _, code := range []string{"validation_failed", privateRunnerCodeFixture} {
		t.Run("invalid_class_"+code, func(t *testing.T) {
			assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
				code: code, kind: MutationFailureKind("unsupported_fixture_class"),
				wantCode: "invalid_failure_class", retryAfter: 37 * time.Second, maxAttempts: 3,
			})
		})
	}
	t.Run("unclassified_wrapped_error", func(t *testing.T) {
		assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
			unclassified: true, wrapped: true, wantCode: "transport_failed", maxAttempts: 3,
		})
	})
	for _, delay := range []time.Duration{0, -time.Second, 2 * time.Second} {
		t.Run("retry_delay_"+delay.String(), func(t *testing.T) {
			assertAdapterFailureCodeRuntime(t, failureCodeRuntimeCase{
				code: "network_unavailable", kind: MutationFailureTransient,
				wantCode: "network_unavailable", retryAfter: delay, maxAttempts: 3,
			})
		})
	}
}

type failureCodeRuntimeCase struct {
	code         string
	kind         MutationFailureKind
	wantCode     string
	retryAfter   time.Duration
	maxAttempts  int
	wrapped      bool
	unclassified bool
}

func assertAdapterFailureCodeRuntime(t *testing.T, tc failureCodeRuntimeCase) {
	t.Helper()
	var runnerFailure error = &MutationError{
		Kind: tc.kind, Code: tc.code, RetryAfter: tc.retryAfter,
		Cause: errors.New(privateRunnerCauseFixture),
	}
	if tc.unclassified {
		runnerFailure = errors.New(privateRunnerCauseFixture)
	}
	if tc.wrapped {
		runnerFailure = fmt.Errorf("fixture transport wrapper: %w", runnerFailure)
	}
	runner := &mutationFixtureRunner{err: runnerFailure}
	adapter, runtime, preview, review := adapterRuntimeFixture(t, runner, planningsync.KindMission, planningsync.ProjectionObject)
	saved, created, err := runtime.SaveOutboundReview(planningsync.SaveReviewRequest{
		SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview,
		Review: review, ApprovedDigest: review.Digest,
	})
	if err != nil || !created {
		t.Fatalf("save actual reviewed operation: created=%v err=%v", created, err)
	}
	op, created, err := runtime.EnqueueOutbound(planningsync.EnqueueReviewRequest{
		SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: review.Digest,
	})
	if err != nil || !created {
		t.Fatalf("enqueue actual reviewed operation: created=%v err=%v", created, err)
	}
	baseline, err := os.ReadFile(runtime.Operations.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{privateRunnerCodeFixture, privateRunnerCauseFixture} {
		if bytes.Contains(baseline, []byte(marker)) {
			t.Fatal("private runner fixture marker already occurs in reviewed baseline")
		}
	}
	delivered, found, err := runtime.Operations.RunNextCapabilityPush(context.Background(), planningsync.RuntimeCapability, adapter, collabsync.RetryPolicy{
		MaxAttempts: tc.maxAttempts, BaseDelay: 5 * time.Second, MaxDelay: time.Minute,
	})
	if !found || delivered.ID != op.ID || len(runner.requests) != 1 {
		t.Fatalf("actual runner treatment not delivered: found=%v same_operation=%v calls=%d", found, delivered.ID == op.ID, len(runner.requests))
	}
	var delivery *collabsync.DeliveryError
	if !errors.As(err, &delivery) {
		t.Fatalf("actual runner failure did not return a typed DeliveryError: %v", err)
	}
	wantKind, wantRetryAfter := collabsync.FailureTransient, tc.retryAfter
	if tc.unclassified {
		wantRetryAfter = 0
	} else {
		switch tc.kind {
		case MutationFailureTransient:
		case MutationFailureRateLimit:
			wantKind = collabsync.FailureRateLimit
		case MutationFailurePermanent:
			wantKind = collabsync.FailurePermanent
		default:
			wantKind, wantRetryAfter = collabsync.FailurePermanent, 0
		}
	}
	if delivery.Kind != wantKind || delivery.RetryAfter != wantRetryAfter {
		t.Errorf("failure scheduling changed: kind=%s delay=%s want_kind=%s want_delay=%s", delivery.Kind, delivery.RetryAfter, wantKind, wantRetryAfter)
	}
	if delivery.Code != tc.wantCode {
		t.Errorf("returned failure code is not the expected adapter-owned code: got=%q want=%q", delivery.Code, tc.wantCode)
	}
	if strings.Contains(err.Error(), privateRunnerCauseFixture) || strings.Contains(err.Error(), privateRunnerCodeFixture) {
		t.Error("returned error exposed synthetic private runner content")
	}
	state, _, err := runtime.Operations.Load()
	if err != nil || len(state.CapabilityOutbox) != 1 {
		t.Fatalf("reload actual persisted failure: outbox_count=%d err=%v", len(state.CapabilityOutbox), err)
	}
	failed := state.CapabilityOutbox[0]
	terminal := wantKind == collabsync.FailurePermanent || tc.maxAttempts == 1
	wantState := collabsync.DeliveryRetry
	if terminal {
		wantState = collabsync.DeliveryFailed
	}
	if failed.ID != op.ID || failed.State != wantState || failed.Attempts != 1 || failed.LeaseID != "" || !failed.LeaseExpiresAt.IsZero() {
		t.Errorf("persisted delivery lifecycle changed: same_operation=%v state=%s attempts=%d lease_cleared=%v", failed.ID == op.ID, failed.State, failed.Attempts, failed.LeaseID == "" && failed.LeaseExpiresAt.IsZero())
	}
	if failed.LastFailureCode != tc.wantCode {
		t.Errorf("persisted outbox failure code is not the expected adapter-owned code: got=%q want=%q", failed.LastFailureCode, tc.wantCode)
	}
	if terminal {
		if !failed.NextAttemptAt.IsZero() || len(state.CapabilityReceipts) != 1 {
			t.Errorf("terminal failure scheduling or receipt changed: retry_zero=%v receipts=%d", failed.NextAttemptAt.IsZero(), len(state.CapabilityReceipts))
		} else {
			receipt := state.CapabilityReceipts[0]
			if receipt.OperationID != op.ID || receipt.Status != string(collabsync.DeliveryFailed) || receipt.FailureCode != tc.wantCode {
				t.Errorf("persisted terminal receipt lost exact operation or adapter-owned failure code: same_operation=%v status=%s code=%q", receipt.OperationID == op.ID, receipt.Status, receipt.FailureCode)
			}
		}
	} else {
		delay := 5 * time.Second
		if wantRetryAfter > delay {
			delay = wantRetryAfter
		}
		if !failed.NextAttemptAt.Equal(failed.UpdatedAt.Add(delay)) || len(state.CapabilityReceipts) != 0 {
			t.Errorf("retry failure scheduling or receipts changed: exact_delay=%v receipts=%d", failed.NextAttemptAt.Equal(failed.UpdatedAt.Add(delay)), len(state.CapabilityReceipts))
		}
		if wantKind == collabsync.FailureRateLimit {
			if len(state.Checkpoints) != 1 || !state.Checkpoints[0].RateLimitedUntil.Equal(failed.NextAttemptAt) {
				t.Error("rate-limit checkpoint did not retain the actual retry deadline")
			}
		}
	}
	snapshot, err := runtime.Snapshot()
	if err != nil || len(snapshot.Operations) != 1 {
		t.Fatalf("read actual public runtime snapshot: operations=%d err=%v", len(snapshot.Operations), err)
	}
	publicOperation := snapshot.Operations[0]
	wantPublicStatus := planningsync.OperationQueued
	if terminal {
		wantPublicStatus = planningsync.OperationFailed
	}
	if publicOperation.BindingID != op.BindingID || publicOperation.Source == nil || *publicOperation.Source != preview.Source || publicOperation.SourceRevision != preview.SourceRevision || publicOperation.PreviewDigest != op.PreviewDigest || publicOperation.Status != wantPublicStatus {
		t.Error("public runtime snapshot lost the delivered operation identity or failure state")
	}
	if terminal {
		if len(snapshot.Receipts) != 1 {
			t.Errorf("public terminal receipt count=%d want=1", len(snapshot.Receipts))
		} else if len(state.CapabilityReceipts) == 1 {
			publicReceipt, durableReceipt := snapshot.Receipts[0], state.CapabilityReceipts[0]
			// The public receipt intentionally omits FailureCode. Assert the
			// exposed causal identity against the exact durable failure receipt.
			if publicReceipt.ID != durableReceipt.ID || publicReceipt.BindingID != op.BindingID || publicReceipt.Status != string(collabsync.DeliveryFailed) || publicReceipt.PreviewDigest != op.PreviewDigest {
				t.Error("public runtime snapshot lost the exact durable failure receipt")
			}
		}
	} else if len(snapshot.Receipts) != 0 {
		t.Error("public runtime snapshot added a terminal receipt for a retry")
	}
	publicBytes := mustJSON(t, snapshot)
	actualBytes, err := os.ReadFile(runtime.Operations.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{privateRunnerCodeFixture, privateRunnerCauseFixture} {
		if bytes.Contains(actualBytes, []byte(marker)) || strings.Contains(string(mustJSON(t, failed)), marker) || strings.Contains(string(mustJSON(t, state.CapabilityReceipts)), marker) || bytes.Contains(publicBytes, []byte(marker)) {
			t.Error("actual persisted operations or runtime snapshots contain synthetic private runner content")
		}
	}
	t.Logf("actual_runner_calls=%d typed_failure=true state=%s persisted_bytes=%d terminal=%v", len(runner.requests), failed.State, len(actualBytes), terminal)
}
