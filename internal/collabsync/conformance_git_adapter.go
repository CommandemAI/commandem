package collabsync

import (
	"context"
	"encoding/json"
	"errors"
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
// real tree reconciliation is covered by git_adapter_shipping_test.go.
// This driver adds a current precondition to the generic suite's Preview
// payload; exact durable product selection and review are independently tested
// by git_delivery_test.go. What this driver proves is that the shared engine's
// defenses against a bad remote apply identically no matter which adapter
// is plugged in underneath -- including one that talks to a real remote
// over `git fetch`/`git push`.
type GitConformanceDriver struct {
	adapter *GitAdapter

	mu            sync.Mutex
	pushSeen      map[string]struct{}
	preconditions map[string]string
	requests      map[string]string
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
	return &GitConformanceDriver{adapter: adapter, pushSeen: map[string]struct{}{}, preconditions: map[string]string{}, requests: map[string]string{}}, nil
}

func (d *GitConformanceDriver) Describe(ctx context.Context, connection ConnectionRef) (Capabilities, error) {
	return d.adapter.Describe(ctx, connection)
}

func (d *GitConformanceDriver) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	request, err := d.reviewRequest(ctx, request)
	if err != nil {
		return CapabilityPushResult{}, err
	}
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

// The provider-neutral suite supplies plain Preview and Binding values. This
// test driver captures one real precondition per exact request; it never
// refreshes that baseline on replay. The product uses Prepare/ApplyGitDelivery.
func (d *GitConformanceDriver) reviewRequest(ctx context.Context, request CapabilityPushRequest) (CapabilityPushRequest, error) {
	preview, err := validatedConformancePush(GitAdapterCapabilities(), request)
	if err != nil {
		return request, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	digest := rawDigest(mustJSON(request))
	if prior, exists := d.requests[request.IdempotencyKey]; exists && prior != digest {
		return request, errors.New("Git conformance request changed under its idempotency key")
	}
	var binding Binding
	if json.Unmarshal(request.Binding.Contract, &binding) != nil {
		return request, errors.New("Git conformance binding is invalid")
	}
	request.Binding = gitCapabilityBinding(binding, d.adapter.selection())
	expected, exists := d.preconditions[request.IdempotencyKey]
	if !exists {
		expected, err = d.adapter.expectedRevision(ctx, request.Binding, preview.SourceKind, preview.SourceID)
		if err != nil {
			return request, err
		}
		d.preconditions[request.IdempotencyKey], d.requests[request.IdempotencyKey] = expected, digest
	}
	request.Payload = mustJSON(gitDeliveryPayload{Preview: preview, ExpectedRevision: expected, SelectionDigest: rawDigest(mustJSON(d.adapter.selection()))})
	return request, nil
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
