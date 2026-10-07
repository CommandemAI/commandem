package collabsync

import (
	"context"
	"sync"
)

// GitConformanceDriver runs the SAME reusable conformance suite
// (RunConformance) against the real *GitAdapter, mirroring
// LocalMarkdownConformanceDriver's split: Describe and PushCapability
// delegate to the real adapter (real git commands against a real temp-dir
// repository and a real temp-dir "remote"), while PullCapability is
// queue-driven for the same reason local_markdown's driver gives --
// several of the suite's pull checks simulate a hostile or buggy REMOTE
// PROVIDER response arriving over a wire, and Generic Git's own
// file-parsing pull path already has direct coverage in
// git_adapter_test.go. What this driver proves is that the shared engine's
// defenses against a bad remote apply identically no matter which adapter
// is plugged in underneath -- including one that talks to a real remote
// over `git fetch`/`git push`.
type GitConformanceDriver struct {
	adapter *GitAdapter

	mu            sync.Mutex
	pushSeen      map[string]struct{}
	pushCount     int
	pushMutations int
	pullSteps     []fakePullStep
	pullRequests  []CapabilityPullRequest
}

// NewGitConformanceDriver wraps a real adapter rooted at the given clone,
// branch, and namespace -- the same constructors the product uses.
func NewGitConformanceDriver(repository, branch, namespace string) (*GitConformanceDriver, error) {
	adapter, err := NewGitAdapter(repository, branch, namespace)
	if err != nil {
		return nil, err
	}
	return &GitConformanceDriver{adapter: adapter, pushSeen: map[string]struct{}{}}, nil
}

func (d *GitConformanceDriver) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, connection)
}

func (d *GitConformanceDriver) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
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
func (d *GitConformanceDriver) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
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

func (d *GitConformanceDriver) QueuePull(expectedCursor string, page CapabilityPullPage, failure error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(page)
	d.pullSteps = append(d.pullSteps, fakePullStep{expectedCursor: expectedCursor, page: cloned, failure: failure})
}

func (d *GitConformanceDriver) PullRequests() []CapabilityPullRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(d.pullRequests)
	return cloned
}

func (d *GitConformanceDriver) PushCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushCount
}

func (d *GitConformanceDriver) PushMutationCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushMutations
}
