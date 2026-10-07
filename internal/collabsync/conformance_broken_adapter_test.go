package collabsync

import (
	"context"
	"fmt"
	"testing"
)

// adversarialFault names exactly one way brokenFakeAdapter deliberately
// misbehaves. Each value maps to one dimension named by Mission 609's
// remaining task ("hostile payloads, duplicate delivery, partial outages,
// auth failure, capability lies") that was not yet proven to make
// RunConformance actually FAIL -- only ever proven to PASS a correctly
// behaving adapter (the honest AdversarialFakeAdapter) or to reject an
// untruthful Describe() response (TestConformanceRejectsUntruthfulCapabilityDiscovery).
// Per the project's "validate the instrument can discriminate" directive, a
// conformance suite that has never been seen to fail against a bad adapter
// is not proven to catch one.
type adversarialFault string

const (
	// faultMalformedPushResult simulates a hostile/broken provider response:
	// the push transport call returns success (no error) but an empty
	// RemoteID, which is not a valid delivered identity.
	faultMalformedPushResult adversarialFault = "malformed_push_result"
	// faultDuplicatesOnReplay simulates an adapter that ignores its own
	// idempotency key and performs a brand new logical mutation on every
	// valid call, exactly the "duplicate delivery" / "partial outage crash
	// replay" bug the shared runtime's exactly-once guarantee exists to
	// catch.
	faultDuplicatesOnReplay adversarialFault = "duplicates_on_replay"
	// faultLiesAboutPrivateAuth simulates a capability lie that Describe()
	// alone cannot catch: the adapter advertises FeaturePrivateResources as
	// supported (so capability discovery matches the fixture), but actually
	// refuses private-visibility writes at push time (an auth failure).
	faultLiesAboutPrivateAuth adversarialFault = "lies_about_private_auth"
)

// brokenFakeAdapter wraps the honest AdversarialFakeAdapter and overrides
// PushCapability to inject exactly one defect named by fault, delegating
// Describe/PullCapability/QueuePull/PullRequests/PushCount/PushMutationCount
// to the embedded adapter unchanged. It exists only to prove RunConformance
// rejects a bad adapter; it is never used as a conformance-passing fixture.
type brokenFakeAdapter struct {
	*AdversarialFakeAdapter
	fault adversarialFault
}

func newBrokenFakeAdapter(capabilities Capabilities, fault adversarialFault) *brokenFakeAdapter {
	return &brokenFakeAdapter{AdversarialFakeAdapter: NewAdversarialFakeAdapter(capabilities), fault: fault}
}

func (a *brokenFakeAdapter) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	switch a.fault {
	case faultMalformedPushResult:
		if _, err := validatedConformancePush(a.Capabilities, request); err != nil {
			return CapabilityPushResult{}, err
		}
		a.mu.Lock()
		a.pushCount++
		a.pushMutations++
		a.mu.Unlock()
		// A hostile/broken remote: claims success but returns no identity at
		// all. The shared runtime must refuse to record this as delivered.
		return CapabilityPushResult{RemoteRevision: "remote:malformed"}, nil
	case faultDuplicatesOnReplay:
		preview, err := validatedConformancePush(a.Capabilities, request)
		if err != nil {
			return CapabilityPushResult{}, err
		}
		a.mu.Lock()
		a.pushCount++
		a.pushMutations++
		mutation := a.pushMutations
		a.mu.Unlock()
		// Deliberately ignore request.IdempotencyKey: every valid call is
		// treated as a brand new remote mutation, even a retry of the exact
		// same bytes after a simulated crash.
		return CapabilityPushResult{RemoteID: fmt.Sprintf("broken-%d", mutation), RemoteRevision: "remote:" + preview.SourceRevision}, nil
	case faultLiesAboutPrivateAuth:
		preview, err := validatedConformancePush(a.Capabilities, request)
		if err != nil {
			return CapabilityPushResult{}, err
		}
		if preview.Egress.Visibility == VisibilityPrivate {
			return CapabilityPushResult{}, conformanceDeliveryError("private_auth_failed", "adapter advertised private-resource support but auth actually failed")
		}
		return a.AdversarialFakeAdapter.PushCapability(ctx, request)
	default:
		return a.AdversarialFakeAdapter.PushCapability(ctx, request)
	}
}

// TestConformanceCatchesABrokenAdapter is the negative-control companion to
// TestAdversarialFakePassesReusableCollaborationConformance. That test proves
// the suite passes a correctly-behaving adapter; this one proves it actually
// FAILS a deliberately broken one, for each named fault, and that the
// failure is isolated to the check tied to that specific defect rather than
// the suite going uniformly red for an unrelated reason.
func TestConformanceCatchesABrokenAdapter(t *testing.T) {
	cases := []struct {
		name          string
		fault         adversarialFault
		mustFail      string
		mustStillPass []string
	}{
		{
			name:     "malformed push result is not recorded as delivered",
			fault:    faultMalformedPushResult,
			mustFail: "reviewed_push_records_exact_content_free_receipt",
		},
		{
			name:          "ignoring idempotency on crash replay is caught as a duplicate mutation",
			fault:         faultDuplicatesOnReplay,
			mustFail:      "accepted_write_crash_replay_is_exactly_once_logical_mutation",
			mustStillPass: []string{"reviewed_push_records_exact_content_free_receipt", "duplicate_delivery_reuses_operation_without_provider_replay"},
		},
		{
			name:          "a private-resource capability lie fails at push time",
			fault:         faultLiesAboutPrivateAuth,
			mustFail:      "reviewed_push_records_exact_content_free_receipt",
			mustStillPass: []string{"capability_discovery_matches_behavioral_fixture", "private_resource_auth_matches_capability"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := collaborationConformanceFixture(t)
			fixture.Adapter = newBrokenFakeAdapter(fixture.Capabilities, tc.fault)
			report := RunConformance(context.Background(), fixture)
			if report.Passed() {
				t.Fatalf("broken adapter (%s) incorrectly passed reusable conformance: %+v", tc.fault, report.Checks)
			}
			if conformancePassed(report, tc.mustFail) {
				t.Fatalf("broken adapter (%s) should have failed %q: %+v", tc.fault, tc.mustFail, report.Checks)
			}
			for _, name := range tc.mustStillPass {
				if !conformancePassed(report, name) {
					t.Fatalf("broken adapter (%s) unexpectedly failed unrelated check %q, so the failure was not isolated: %+v", tc.fault, name, report.Checks)
				}
			}
		})
	}
}
