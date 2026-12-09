package agenttransport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const hardFrameBytes = 1024 * 1024
const hardCount = 128

var (
	ErrCommand      = errors.New("stdio JSON-RPC command requires explicit executable and cwd")
	ErrLimit        = errors.New("stdio JSON-RPC resource limit exceeded")
	ErrCorrelation  = errors.New("stdio JSON-RPC response ID was never issued")
	ErrReply        = errors.New("stdio JSON-RPC request is not pending on this connection")
	ErrClosed       = errors.New("stdio JSON-RPC connection closed by caller")
	ErrDisconnected = errors.New("stdio JSON-RPC child output disconnected")
	ErrChildExit    = errors.New("stdio JSON-RPC child exited unsuccessfully")
)

// Limits bound individual frames and in-memory queues/maps. Zero selects the
// documented defaults; negative or above-ceiling values refuse before Start.
type Limits struct {
	MaxFrameBytes   int // default 64 KiB; ceiling 1 MiB, excluding newline
	MaxPending      int // default 32 each for outbound and inbound requests; ceiling 128
	MaxIncoming     int // default 16 queued peer requests/notifications; ceiling 128
	MaxQueuedWrites int // default 16 queued writes; ceiling 128
}

func (l Limits) normalized() (Limits, error) {
	values := []struct {
		value                 *int
		defaultValue, ceiling int
	}{
		{&l.MaxFrameBytes, 64 * 1024, hardFrameBytes},
		{&l.MaxPending, 32, hardCount},
		{&l.MaxIncoming, 16, hardCount},
		{&l.MaxQueuedWrites, 16, hardCount},
	}
	for _, v := range values {
		if *v.value == 0 {
			*v.value = v.defaultValue
		}
		if *v.value < 1 || *v.value > v.ceiling {
			return Limits{}, ErrLimit
		}
	}
	return l, nil
}

// Message is a received request or notification. Its private token/original ID
// bind a response to this exact receipt even if policy code mutates Frame or
// the peer later reuses the same wire ID. It is not an authorization token.
type Message struct {
	Frame
	owner *Conn
	token uint64
}

type response struct {
	result json.RawMessage
	err    error
}
type writeJob struct {
	ctx context.Context
	raw []byte
	ack chan error
}
type peerRequest struct {
	key string
	id  json.RawMessage
}

// Conn owns only its direct child, stdin/stdout and bounded mechanics. Caller
// policy owns launch args/env/stderr/auth/sandbox and all wire method semantics.
type Conn struct {
	cmd          *exec.Cmd
	stdin        *os.File
	stdout       *os.File
	limits       Limits
	incoming     chan Message
	writes       chan writeJob
	stopping     chan struct{}
	done         chan struct{}
	readDone     chan struct{}
	writeDone    chan struct{}
	once         sync.Once
	wg           sync.WaitGroup
	mu           sync.Mutex
	nextID       uint64
	nextPeer     uint64
	pending      map[string]chan response
	peer         map[uint64]peerRequest
	peerIDs      map[string]uint64
	cause        error
	childErr     error
	finalErr     error
	finished     bool
	writingBytes int // one active write, in addition to the bounded queue
}

// Start consumes an unstarted caller-built command with absolute Path and Dir.
// It performs no PATH search or command/env/policy construction. A nil Cmd.Env
// retains ordinary Go inheritance semantics; policy must choose a reviewed env.
// Stderr must be nil or a caller-owned *os.File; external Cmd.Cancel callbacks
// refuse so exec.Cmd cannot add an unowned copying/cancellation goroutine.
// Launch errors retain wrapped Go errors/private caller-selected paths. Only
// RPCError.Error has a content-free formatting guarantee; callers redact any
// launch diagnostics they choose to publish.
// Parent-context cancellation closes pipes and kills/reaps only the direct
// child. It does not deliver an ACP/provider cancellation operation.
func Start(ctx context.Context, cmd *exec.Cmd, limits Limits) (*Conn, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: nil context", ErrCommand)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cmd == nil || !filepath.IsAbs(cmd.Path) || !filepath.IsAbs(cmd.Dir) || cmd.Process != nil || cmd.Stdin != nil || cmd.Stdout != nil || cmd.Cancel != nil {
		return nil, ErrCommand
	}
	if cmd.Stderr != nil {
		if _, directFile := cmd.Stderr.(*os.File); !directFile {
			return nil, fmt.Errorf("%w: stderr must be nil or a caller-owned file", ErrCommand)
		}
	}
	l, err := limits.normalized()
	if err != nil {
		return nil, err
	}
	childIn, parentIn, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("stdio JSON-RPC stdin: %w", err)
	}
	parentOut, childOut, err := os.Pipe()
	if err != nil {
		_ = childIn.Close()
		_ = parentIn.Close()
		return nil, fmt.Errorf("stdio JSON-RPC stdout: %w", err)
	}
	cmd.Stdin, cmd.Stdout = childIn, childOut
	if err = cmd.Start(); err != nil {
		_ = childIn.Close()
		_ = parentIn.Close()
		_ = parentOut.Close()
		_ = childOut.Close()
		return nil, fmt.Errorf("stdio JSON-RPC start: %w", err)
	}
	// The child's inherited handles survive these parent closes. Go's Wait
	// cannot prematurely close our independent read handle while it drains.
	_ = childIn.Close()
	_ = childOut.Close()
	c := &Conn{
		cmd: cmd, stdin: parentIn, stdout: parentOut, limits: l,
		incoming: make(chan Message, l.MaxIncoming), writes: make(chan writeJob, l.MaxQueuedWrites),
		stopping: make(chan struct{}), done: make(chan struct{}), readDone: make(chan struct{}), writeDone: make(chan struct{}),
		pending: make(map[string]chan response), peer: make(map[uint64]peerRequest), peerIDs: make(map[string]uint64),
	}
	c.wg.Add(4)
	go c.readLoop()
	go c.writeLoop()
	go c.waitLoop()
	go func() {
		defer c.wg.Done()
		select {
		case <-ctx.Done():
			c.stop(ctx.Err())
		case <-c.stopping:
		}
	}()
	go func() {
		c.wg.Wait()
		c.mu.Lock()
		c.finalErr = c.cause
		// Explicit close/context cancellation deliberately kills the child;
		// the induced signal is not evidence of an independent child failure.
		if c.childErr != nil && errors.Is(c.cause, ErrDisconnected) {
			c.finalErr = errors.Join(c.finalErr, fmt.Errorf("%w: %w", ErrChildExit, c.childErr))
		}
		c.finished = true
		close(c.incoming)
		close(c.done)
		c.mu.Unlock()
	}()
	return c, nil
}

// Incoming must be drained by the caller. Queue overflow ends the connection
// rather than blocking the reader and starving response correlation.
func (c *Conn) Incoming() <-chan Message { return c.incoming }

// Done closes once, after pipes close and all read/write/wait workers finish.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err returns nil before Done, and the stable final terminal cause afterward.
// Call success is independent of a child's subsequent nonzero exit.
// Child wait failures join only an EOF/ErrDisconnected first cause. Other
// first causes retain their own error, without multi-cause race attribution.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.finished {
		return nil
	}
	return c.finalErr
}

func (c *Conn) Wait() error { <-c.done; return c.Err() }

// Close is idempotent, closes owned resources and waits for the direct child to
// be reaped. It does not send any provider shutdown/cancellation method.
func (c *Conn) Close() error { c.stop(ErrClosed); <-c.done; return nil }

// Call cancellation removes the local waiter only. Delivery can race that
// cancellation and a peer may continue executing; no remote-stop claim follows.
func (c *Conn) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: nil call context", ErrFrame)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.cause != nil {
		err := c.cause
		c.mu.Unlock()
		return nil, err
	}
	if len(c.pending) >= c.limits.MaxPending || c.nextID == math.MaxUint64 {
		c.mu.Unlock()
		return nil, ErrLimit
	}
	c.nextID++
	id := "transport-" + strconv.FormatUint(c.nextID, 10)
	waiter := make(chan response, 1)
	c.pending["s:"+id] = waiter
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, "s:"+id); c.mu.Unlock() }()
	rawID, _ := json.Marshal(id)
	if err := c.send(ctx, Frame{ID: rawID, Method: method, Params: params}); err != nil {
		return nil, err
	}
	select {
	case r := <-waiter:
		return r.result, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.stopping:
		// A response accepted before terminal publication remains observable.
		select {
		case r := <-waiter:
			return r.result, r.err
		default:
		}
		c.mu.Lock()
		err := c.cause
		c.mu.Unlock()
		return nil, err
	}
}

func (c *Conn) Notify(ctx context.Context, method string, params json.RawMessage) error {
	return c.send(ctx, Frame{Method: method, Params: params})
}

// Respond consumes this exact peer request once and uses its original ID.
// A nil result encodes explicit JSON null. A failed response-send attempt ends
// the connection: retry or authorization semantics belong to provider policy.
func (c *Conn) Respond(ctx context.Context, request Message, result json.RawMessage, peerError *RPCError) error {
	c.mu.Lock()
	if c.cause != nil {
		err := c.cause
		c.mu.Unlock()
		return err
	}
	pending, ok := c.peer[request.token]
	if !ok || request.owner != c || request.token == 0 {
		c.mu.Unlock()
		return ErrReply
	}
	delete(c.peer, request.token)
	delete(c.peerIDs, pending.key)
	c.mu.Unlock()
	if result == nil && peerError == nil {
		result = json.RawMessage("null")
	}
	err := c.send(ctx, Frame{ID: pending.id, Result: result, Error: peerError})
	if err != nil {
		c.stop(fmt.Errorf("stdio JSON-RPC reply failed: %w", err))
	}
	return err
}

func (c *Conn) send(ctx context.Context, f Frame) error {
	if ctx == nil {
		return fmt.Errorf("%w: nil send context", ErrFrame)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := EncodeFrame(f, c.limits.MaxFrameBytes)
	if err != nil {
		return err
	}
	job := writeJob{ctx: ctx, raw: raw, ack: make(chan error, 1)}
	c.mu.Lock()
	if c.cause != nil {
		err = c.cause
		c.mu.Unlock()
		return err
	}
	select {
	case c.writes <- job:
		c.mu.Unlock()
	default:
		c.mu.Unlock()
		return ErrLimit
	}
	select {
	case err = <-job.ack:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.stopping:
		// A peer can reply and exit before the writer acknowledges a full
		// write. Wait for the writer, since it may also skip queued jobs.
		select {
		case err = <-job.ack:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.writeDone:
			select {
			case err = <-job.ack:
			default:
				err = ErrDisconnected
			}
		}
	}
	if err != nil {
		// Preserve the first published cause across pipe errors and shutdown.
		c.mu.Lock()
		if c.cause != nil {
			err = c.cause
		}
		c.mu.Unlock()
	}
	return err
}

func (c *Conn) writeLoop() {
	defer c.wg.Done()
	defer close(c.writeDone)
	for {
		select {
		case <-c.stopping:
			return
		case job := <-c.writes:
			if err := job.ctx.Err(); err != nil {
				job.ack <- err
				continue
			}
			c.mu.Lock()
			// A ready queue can win the select even after stop publishes
			// its cause. Admit the write under the same lock as stop.
			if c.cause != nil {
				c.mu.Unlock()
				return
			}
			c.writingBytes = len(job.raw)
			c.mu.Unlock()
			n, err := c.stdin.Write(job.raw)
			c.mu.Lock()
			c.writingBytes = 0
			c.mu.Unlock()
			if err == nil && n != len(job.raw) {
				err = io.ErrShortWrite
			}
			job.ack <- err
			if err != nil {
				c.stop(fmt.Errorf("stdio JSON-RPC write: %w", err))
				return
			}
		}
	}
}

func (c *Conn) readLoop() {
	defer c.wg.Done()
	defer close(c.readDone)
	r := bufio.NewReaderSize(c.stdout, min(c.limits.MaxFrameBytes+1, 4096))
	for {
		raw, err := readFrame(r, c.limits.MaxFrameBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = ErrDisconnected
			}
			c.stop(err)
			return
		}
		f, err := DecodeFrame(raw, c.limits.MaxFrameBytes)
		if err != nil {
			c.stop(err)
			return
		}
		if f.Method == "" {
			err = c.deliverResponse(f)
		} else {
			err = c.deliverIncoming(f)
		}
		if err != nil {
			c.stop(err)
			return
		}
	}
}

func (c *Conn) deliverResponse(f Frame) error {
	key, err := idKey(f.ID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cause != nil {
		return c.cause
	}
	if waiter, ok := c.pending[key]; ok {
		delete(c.pending, key)
		r := response{result: f.Result}
		if f.Error != nil {
			r.err = f.Error
		}
		waiter <- r
		return nil
	}
	// Generated IDs are consecutive, never reused and never numeric. This
	// bounded sequence replaces an unbounded completed/canceled tombstone map.
	if strings.HasPrefix(key, "s:transport-") {
		suffix := strings.TrimPrefix(key, "s:transport-")
		n, parseErr := strconv.ParseUint(suffix, 10, 64)
		if parseErr == nil && n > 0 && n <= c.nextID && strconv.FormatUint(n, 10) == suffix {
			return nil
		}
	}
	return ErrCorrelation
}

func (c *Conn) deliverIncoming(f Frame) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cause != nil {
		return c.cause
	}
	m := Message{Frame: f}
	if f.ID != nil {
		key, err := idKey(f.ID)
		if err != nil {
			return err
		}
		if _, duplicate := c.peerIDs[key]; duplicate {
			return fmt.Errorf("%w: duplicate active peer request ID", ErrReply)
		}
		if len(c.peer) >= c.limits.MaxPending || c.nextPeer == math.MaxUint64 {
			return ErrLimit
		}
		c.nextPeer++
		m.owner, m.token = c, c.nextPeer
		c.peer[m.token] = peerRequest{key: key, id: append(json.RawMessage(nil), f.ID...)}
		c.peerIDs[key] = m.token
	}
	select {
	case c.incoming <- m:
		return nil
	default:
		return ErrLimit
	}
}

func (c *Conn) stop(cause error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.cause = cause
		for key, waiter := range c.pending {
			waiter <- response{err: cause}
			delete(c.pending, key)
		}
		clear(c.peer)
		clear(c.peerIDs)
		close(c.stopping)
		c.mu.Unlock()
		_ = c.stdin.Close()
		_ = c.stdout.Close()
		_ = c.cmd.Process.Kill()
	})
}

func (c *Conn) waitLoop() {
	defer c.wg.Done()
	err := c.cmd.Wait()
	c.mu.Lock()
	c.childErr = err
	c.mu.Unlock()
	// Give the reader a bounded opportunity to consume trailing envelopes.
	// An inherited stdout handle cannot hold the transport open indefinitely
	// after the owned direct child exits. No descendant is killed or certified.
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-c.readDone:
	case <-c.stopping:
	case <-timer.C:
		c.stop(ErrDisconnected)
	}
}
