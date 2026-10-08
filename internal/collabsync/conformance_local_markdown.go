package collabsync

import (
	"context"
	"fmt"
	"path/filepath"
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
	// A test-only defective push can be injected without replacing the real
	// discovery, root or durable-ledger observation boundary.
	pushDelegate CapabilityOperationsAdapter

	mu            sync.Mutex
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
	return &LocalMarkdownConformanceDriver{adapter: adapter}, nil
}

func (d *LocalMarkdownConformanceDriver) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, connection)
}

func (d *LocalMarkdownConformanceDriver) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	// Count the inner adapter's durable accepted-push ledger, not the outer
	// request key. An adapter that changes the key on replay must remain
	// observable to the same suite. This counts logical ledger mutations;
	// it makes no claim about physical file writes. The fixture owns this
	// isolated root, and the mutex serializes its before/push/after boundary.
	d.mu.Lock()
	defer d.mu.Unlock()
	indexPath := filepath.Join(d.adapter.Root(), localMarkdownIndexName)
	before, err := loadLocalMarkdownIndex(indexPath)
	if err != nil {
		return CapabilityPushResult{}, fmt.Errorf("inspect Local Markdown conformance ledger before push: %w", err)
	}
	delegate := d.pushDelegate
	if delegate == nil {
		delegate = d.adapter
	}
	result, err := delegate.PushCapability(ctx, request)
	if err != nil {
		return result, err
	}
	d.pushCount++
	after, err := loadLocalMarkdownIndex(indexPath)
	if err != nil {
		return result, fmt.Errorf("inspect Local Markdown conformance ledger after push: %w", err)
	}
	if len(after.Pushes) < len(before.Pushes) {
		return result, fmt.Errorf("Local Markdown conformance accepted-push ledger shrank")
	}
	d.pushMutations += len(after.Pushes) - len(before.Pushes)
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
