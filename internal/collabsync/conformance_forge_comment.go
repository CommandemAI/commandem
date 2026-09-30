package collabsync

import (
	"context"
	"sync"
)

// ForgeCommentConformanceDriver runs the SAME reusable conformance suite
// (RunConformance) against the real *ForgeCommentAdapter -- the optional GitHub
// forge comment mirror -- not a mock of it. Mission 609 task 7 built one
// conformance suite reusable across adapters; Mission 608 task 7 adds a second
// real adapter proven against it. AdversarialFakeAdapter proves the engine
// rejects a hostile provider and LocalMarkdown proves it accepts an honestly
// narrower filesystem adapter; this proves it accepts an honestly narrower
// NETWORK adapter whose transport is the authenticated gh CLI.
//
// Describe and PushCapability delegate to the REAL adapter -- the real gh seam
// (a deterministic fake gh injected by the test), the real idempotency sidecar,
// and the real binding/preview/identity checks run against the actual product
// code, including the exactly-once idempotency dedup on an accepted-write crash
// replay. PullCapability is queue-driven for the same reason as the
// LocalMarkdown driver: several suite checks (a malformed remote payload, a
// remote event with mismatched provenance) simulate a hostile or buggy REMOTE
// provider page arriving over a wire. The real forge adapter's own pull is a
// deliberate outbound-only no-op in this slice, so what this driver proves is
// that the SHARED ENGINE'S defenses against a bad remote apply identically no
// matter which adapter is plugged in underneath.
type ForgeCommentConformanceDriver struct {
	adapter *ForgeCommentAdapter

	mu            sync.Mutex
	pushSeen      map[string]struct{}
	pushCount     int
	pushMutations int
	pullSteps     []fakePullStep
	pullRequests  []CapabilityPullRequest
}

// NewForgeCommentConformanceDriver wraps a real adapter rooted at stateDir (a
// caller-owned, typically temp, directory holding the idempotency sidecar) and
// driven by the supplied gh seam.
func NewForgeCommentConformanceDriver(runner GHRunner, stateDir string) (*ForgeCommentConformanceDriver, error) {
	adapter, err := NewGitHubForgeCommentAdapter(string(ForgePostureGitHub), runner, stateDir)
	if err != nil {
		return nil, err
	}
	return &ForgeCommentConformanceDriver{adapter: adapter, pushSeen: map[string]struct{}{}}, nil
}

func (d *ForgeCommentConformanceDriver) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, connection)
}

func (d *ForgeCommentConformanceDriver) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	result, err := d.adapter.PushCapability(ctx, request)
	if err != nil {
		return result, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pushCount++
	if _, replay := d.pushSeen[request.IdempotencyKey]; !replay {
		d.pushSeen[request.IdempotencyKey] = struct{}{}
		d.pushMutations++
	}
	return result, nil
}

// PullCapability is queue-driven; see the type doc for why.
func (d *ForgeCommentConformanceDriver) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pullRequests = append(d.pullRequests, request)
	if len(d.pullSteps) == 0 {
		return CapabilityPullPage{}, conformanceDeliveryError("unexpected_pull", "no deterministic pull page was queued")
	}
	step := d.pullSteps[0]
	d.pullSteps = d.pullSteps[1:]
	if request.Cursor != step.expectedCursor {
		return CapabilityPullPage{}, conformanceDeliveryError("cursor_mismatch", "pull cursor did not match fixture sequence")
	}
	return step.page, step.failure
}

func (d *ForgeCommentConformanceDriver) QueuePull(expectedCursor string, page CapabilityPullPage, failure error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(page)
	d.pullSteps = append(d.pullSteps, fakePullStep{expectedCursor: expectedCursor, page: cloned, failure: failure})
}

func (d *ForgeCommentConformanceDriver) PullRequests() []CapabilityPullRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(d.pullRequests)
	return cloned
}

func (d *ForgeCommentConformanceDriver) PushCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushCount
}

func (d *ForgeCommentConformanceDriver) PushMutationCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushMutations
}
