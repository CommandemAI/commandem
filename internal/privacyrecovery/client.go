package privacyrecovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	MaxWorkerRequestBytes  = 4 << 10
	MaxWorkerResponseBytes = 512 << 10
	WorkerBudget           = 2 * time.Second
	WorkerCleanupBudget    = 250 * time.Millisecond
)

type Operation string

const (
	OperationList            Operation = "list"
	OperationPublish         Operation = "publish"
	OperationReview          Operation = "review"
	OperationReviewEphemeral Operation = "review-ephemeral"
)

// The request carries no executable, path, argv, mode, prompt or approval.
type Request struct {
	Operation  Operation  `json:"operation"`
	Episode    *Episode   `json:"episode,omitempty"`
	ID         string     `json:"id,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
}
type Response struct {
	SchemaVersion int       `json:"schema_version"`
	Episodes      []Episode `json:"episodes,omitempty"`
	Episode       *Episode  `json:"episode,omitempty"`
	Reason        Reason    `json:"reason,omitempty"`
	Unknown       bool      `json:"unknown,omitempty"`
}

func DecodeRequest(body []byte) (Request, error) {
	var r Request
	if len(body) > MaxWorkerRequestBytes || DecodeStrictJSON(body, &r) != nil {
		return r, ErrDescriptor
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return r, ErrDescriptor
	}
	switch r.Operation {
	case OperationList:
		if !exactKeys(body, "operation") {
			return r, ErrDescriptor
		}
	case OperationPublish:
		if !exactKeys(body, "operation", "episode") || !validEpisodeImage(fields["episode"]) {
			return r, ErrDescriptor
		}
	case OperationReview:
		if !exactKeys(body, "operation", "id", "reviewed_at") {
			return r, ErrDescriptor
		}
	case OperationReviewEphemeral:
		if !exactKeys(body, "operation", "id", "reviewed_at", "episode") || !validEpisodeImage(fields["episode"]) {
			return r, ErrDescriptor
		}
	}
	return r, r.validate()
}
func validEpisodeImage(body []byte) bool {
	if !exactKeys(body, "descriptor", "publication", "reason", "review_state", "reviewed_at") {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return false
	}
	return exactKeys(fields["descriptor"], "schema_version", "id", "project", "created_at", "kind", "scope", "audit_failed", "retention")
}

func DecodeResponse(body []byte) (Response, error) {
	var r Response
	if len(body) > MaxWorkerResponseBytes || DecodeStrictJSON(body, &r) != nil || r.validate() != nil {
		return r, ErrDescriptor
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields["schema_version"] == nil {
		return r, ErrDescriptor
	}
	if raw, ok := fields["episode"]; ok && !validEpisodeImage(raw) {
		return r, ErrDescriptor
	}
	if raw, ok := fields["episodes"]; ok {
		var rows []json.RawMessage
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &rows) != nil {
			return r, ErrDescriptor
		}
		for _, row := range rows {
			if !validEpisodeImage(row) {
				return r, ErrDescriptor
			}
		}
	}
	return r, nil
}
func (r Request) validate() error {
	if len(r.ID) > 28 || len(r.Operation) > 24 {
		return ErrDescriptor
	}
	validTime := r.ReviewedAt != nil && !r.ReviewedAt.IsZero()
	switch r.Operation {
	case OperationList:
		if r.Episode != nil || r.ID != "" || r.ReviewedAt != nil {
			return ErrDescriptor
		}
	case OperationPublish:
		if r.Episode == nil || r.ID != "" || r.ReviewedAt != nil || r.Episode.Validate() != nil || r.Episode.Publication != Saved || r.Episode.ReviewState != Unreviewed {
			return ErrDescriptor
		}
	case OperationReview:
		if r.Episode != nil || !validID(r.ID) || !validTime {
			return ErrDescriptor
		}
	case OperationReviewEphemeral:
		if r.Episode == nil || !validTime || r.Episode.Validate() != nil || r.Episode.Publication != InMemory || r.ID != r.Episode.Descriptor.ID {
			return ErrDescriptor
		}
	default:
		return ErrDescriptor
	}
	return nil
}

func validReason(r Reason) bool {
	switch r {
	case NoReason, Busy, Deadline, UnsafeSource, CorruptSource, UnsupportedSchema, Capacity, IOFailed, IdentityFailed, InvalidDescriptor, WorkerUnresolved:
		return true
	}
	return false
}
func (r Response) validate() error {
	if r.SchemaVersion != SchemaVersion || !validReason(r.Reason) || len(r.Episodes) > MaxStoreRecords || (r.Unknown && r.Reason == NoReason) {
		return ErrDescriptor
	}
	if r.Reason != NoReason && (r.Episode != nil || len(r.Episodes) != 0) {
		return ErrDescriptor
	}
	if r.Episode != nil && (r.Episode.Validate() != nil || len(r.Episodes) != 0) {
		return ErrDescriptor
	}
	seen := map[string]bool{}
	for _, e := range r.Episodes {
		if e.Validate() != nil || e.Publication != Saved || seen[e.Descriptor.ID] {
			return ErrDescriptor
		}
		seen[e.Descriptor.ID] = true
	}
	return nil
}
func EncodeResponse(r Response) ([]byte, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(r)
	if len(body)+1 > MaxWorkerResponseBytes {
		return nil, ErrDescriptor
	}
	return body, err
}

type workerResult struct {
	body    []byte
	err     error
	started bool
}
type workerManager struct {
	mu         sync.Mutex
	active     bool
	unresolved bool
	generation uint64
	run        func(context.Context, string, []byte, Operation) workerResult
}

var sharedWorkerManager workerManager
var defaultWorkerClient = Client{manager: &sharedWorkerManager, root: support.CurrentDir}

// Client owns a finite parent-side wait. The one process-wide slot remains
// occupied after an unknown result until the original worker actually returns.
// There is no cross-restart reaper: a parent exiting while its child is stuck
// cannot promise cleanup, durability or a later acknowledgement.
type Client struct {
	manager    *workerManager
	executable string
	root       func() string
}

func DefaultClient() *Client { return &defaultWorkerClient }
func failureResponse(reason Reason, unknown bool) Response {
	return Response{SchemaVersion: SchemaVersion, Reason: reason, Unknown: unknown}
}
func (c *Client) Do(ctx context.Context, r Request) Response {
	root := ""
	if r.Operation != OperationReviewEphemeral && c != nil && c.root != nil {
		root = c.root()
	}
	return c.DoAt(ctx, root, r)
}

// DoAt receives a root captured by the trusted parent at the failed check.
// It is not a path accepted from request JSON. The pure reducer ignores it.
func (c *Client) DoAt(ctx context.Context, root string, r Request) Response {
	if r.validate() != nil {
		return failureResponse(InvalidDescriptor, false)
	}
	body, err := json.Marshal(r)
	if err != nil {
		return failureResponse(InvalidDescriptor, false)
	}
	if _, err = DecodeRequest(body); err != nil {
		return failureResponse(InvalidDescriptor, false)
	}
	if ctx == nil || ctx.Err() != nil {
		return failureResponse(Deadline, false)
	}
	m := &sharedWorkerManager
	if c != nil && c.manager != nil {
		m = c.manager
	}
	if !m.mu.TryLock() {
		return failureResponse(Busy, false)
	}
	if m.active {
		unknown := m.unresolved
		m.mu.Unlock()
		if unknown {
			return failureResponse(WorkerUnresolved, true)
		}
		return failureResponse(Busy, false)
	}
	m.active = true
	m.unresolved = false
	m.generation++
	generation := m.generation
	m.mu.Unlock()
	budget := WorkerBudget
	if r.Operation == OperationReviewEphemeral {
		budget = 250 * time.Millisecond
		root = ""
	}
	child, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result := make(chan workerResult, 1)
	go func() {
		var out workerResult
		if m.run != nil {
			out = m.run(child, root, body, r.Operation)
		} else {
			out = c.runWorker(child, root, body, r.Operation)
		}
		m.mu.Lock()
		if m.generation == generation {
			m.active = false
			m.unresolved = false
		}
		m.mu.Unlock()
		result <- out
	}()
	var out workerResult
	select {
	case out = <-result:
	case <-child.Done():
		cancel()
		timer := time.NewTimer(WorkerCleanupBudget)
		defer timer.Stop()
		select {
		case out = <-result:
			return failureResponse(Deadline, out.started && r.Operation != OperationList && r.Operation != OperationReviewEphemeral)
		case <-timer.C:
			m.mu.Lock()
			if m.active && m.generation == generation {
				m.unresolved = true
			}
			m.mu.Unlock()
			return failureResponse(WorkerUnresolved, true)
		}
	}
	if out.err != nil {
		return failureResponse(IOFailed, out.started && r.Operation != OperationList && r.Operation != OperationReviewEphemeral)
	}
	response, decodeErr := DecodeResponse(out.body)
	if decodeErr != nil {
		return failureResponse(IOFailed, r.Operation == OperationPublish || r.Operation == OperationReview)
	}
	if response.Reason == NoReason {
		switch r.Operation {
		case OperationList:
			if response.Episode != nil {
				return failureResponse(IOFailed, false)
			}
		default:
			if response.Episode == nil {
				return failureResponse(IOFailed, true)
			}
			if r.Operation == OperationPublish || r.Operation == OperationReviewEphemeral {
				if !SameDescriptor(response.Episode.Descriptor, r.Episode.Descriptor) {
					return failureResponse(IOFailed, true)
				}
			}
			if r.ID != "" && response.Episode.Descriptor.ID != r.ID {
				return failureResponse(IOFailed, true)
			}
			if r.Operation == OperationReview || r.Operation == OperationReviewEphemeral {
				if response.Episode.ReviewState != Reviewed {
					return failureResponse(IOFailed, true)
				}
			}
			if r.Operation == OperationPublish || r.Operation == OperationReview {
				if response.Episode.Descriptor.Retention != Standard || response.Episode.Publication != Saved {
					return failureResponse(IOFailed, true)
				}
			}
			if r.Operation == OperationReviewEphemeral {
				expected, err := ReviewEphemeral(*r.Episode, r.ID, *r.ReviewedAt)
				if err != nil || response.Episode.Publication != expected.Publication || response.Episode.Reason != expected.Reason || response.Episode.ReviewedAt == nil || !response.Episode.ReviewedAt.Equal(*expected.ReviewedAt) {
					return failureResponse(IOFailed, false)
				}
			}
		}
	}
	return response
}

type cappedWorkerBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedWorkerBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.Len()
	if len(p) > remaining {
		p = p[:remaining]
		b.overflow = true
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}
func (c *Client) runWorker(ctx context.Context, root string, body []byte, op Operation) workerResult {
	path := ""
	if c != nil {
		path = c.executable
	}
	if path == "" {
		var err error
		path, err = os.Executable()
		if err != nil {
			return workerResult{err: ErrIdentity}
		}
	}
	cmd := exec.CommandContext(ctx, path, "__privacy-recovery", string(op))
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
	if op != OperationReviewEphemeral {
		cmd.Env = append(cmd.Env, "COMMANDEM_PRIVACY_RECOVERY_ROOT="+root)
	}
	cmd.Stdin = bytes.NewReader(body)
	out := &cappedWorkerBuffer{limit: MaxWorkerResponseBytes}
	stderr := &cappedWorkerBuffer{limit: 1024}
	cmd.Stdout = out
	cmd.Stderr = stderr
	cmd.WaitDelay = 100 * time.Millisecond
	if err := cmd.Start(); err != nil {
		return workerResult{err: err}
	}
	err := cmd.Wait()
	if out.overflow || stderr.overflow {
		err = errors.New("worker output limit")
	}
	return workerResult{body: out.Bytes(), err: err, started: true}
}
