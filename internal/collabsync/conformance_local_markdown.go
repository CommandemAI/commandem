package collabsync

import (
	"context"
	"sync"
)

// LocalMarkdownConformanceDriver runs the SAME reusable conformance suite
// (RunConformance) against Commandem's own shipped Local Markdown adapter,
// not a mock of it. Mission 609 task 7 built one conformance suite reusable
// across adapters; until this file, it had only ever been exercised against
// AdversarialFakeAdapter. That proves the engine rejects a hostile provider,
// but never proved the suite passes against a real, honestly-narrower
// adapter (Local Markdown correctly advertises revision history, remote
// preconditions, webhooks, and deep links as unsupported).
//
// Describe and PushCapability delegate to the REAL *LocalMarkdownAdapter --
// real temp-dir files are read and written, and idempotency/identity/binding
// checks run against the actual product code. PullCapability is queue-driven
// like AdversarialFakeAdapter's, for one explicit reason: several of the
// suite's pull checks (a malformed remote payload, a remote event with
// mismatched provenance) simulate a hostile or buggy REMOTE PROVIDER
// response arriving over a wire. Local Markdown has no wire -- it reads its
// own previously-written files back -- so fabricating "a malformed pull from
// my own trusted filesystem" would not be proving anything real. Local
// Markdown's own file-parsing pull path already has direct coverage in
// local_markdown_watch*_test.go; what this driver proves is that the
// SHARED ENGINE'S defenses against a bad remote apply identically no matter
// which adapter is plugged in underneath.
type LocalMarkdownConformanceDriver struct {
	adapter *LocalMarkdownAdapter

	mu            sync.Mutex
	pushSeen      map[string]struct{}
	pushCount     int
	pushMutations int
	pullSteps     []fakePullStep
	pullRequests  []CapabilityPullRequest
}

// NewLocalMarkdownConformanceDriver wraps a real adapter rooted at dir (a
// caller-owned, typically temp, directory -- the same constructor the
// product uses).
func NewLocalMarkdownConformanceDriver(dir string) (*LocalMarkdownConformanceDriver, error) {
	adapter, err := NewLocalMarkdownAdapter(dir)
	if err != nil {
		return nil, err
	}
	return &LocalMarkdownConformanceDriver{adapter: adapter, pushSeen: map[string]struct{}{}}, nil
}

func (d *LocalMarkdownConformanceDriver) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, connection)
}

func (d *LocalMarkdownConformanceDriver) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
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
func (d *LocalMarkdownConformanceDriver) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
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

func (d *LocalMarkdownConformanceDriver) QueuePull(expectedCursor string, page CapabilityPullPage, failure error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(page)
	d.pullSteps = append(d.pullSteps, fakePullStep{expectedCursor: expectedCursor, page: cloned, failure: failure})
}

func (d *LocalMarkdownConformanceDriver) PullRequests() []CapabilityPullRequest {
	d.mu.Lock()
	defer d.mu.Unlock()
	cloned, _ := cloneConformanceValue(d.pullRequests)
	return cloned
}

func (d *LocalMarkdownConformanceDriver) PushCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushCount
}

func (d *LocalMarkdownConformanceDriver) PushMutationCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pushMutations
}
