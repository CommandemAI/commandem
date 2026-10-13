package chattransport

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Client struct {
	conn      *net.UnixConn
	reader    *bufio.Reader
	info      AttachInfo
	mu        sync.Mutex
	closed    chan struct{}
	closeOnce sync.Once
}

// Broken trusted test callbacks are bounded independently of their willingness
// to honor context. The cap prevents repeated timed-out callbacks from growing
// an unbounded set of authorization goroutines.
var dialAuthSlots = make(chan struct{}, 16)

func dialLookup(ctx context.Context, fn func(context.Context, int) ProcessStatus, pid int) ProcessStatus {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	select {
	case dialAuthSlots <- struct{}{}:
	case <-ctx.Done():
		return ProcessStatus{State: ProcessUnknown}
	}
	result := make(chan ProcessStatus, 1)
	go func() { defer func() { <-dialAuthSlots }(); result <- fn(ctx, pid) }()
	select {
	case value := <-result:
		if ctx.Err() != nil || (value.State == ProcessAlive && strings.TrimSpace(value.Birth) == "") {
			return ProcessStatus{State: ProcessUnknown}
		}
		return value
	case <-ctx.Done():
		return ProcessStatus{State: ProcessUnknown}
	}
}

func dialPeer(ctx context.Context, fn func(*net.UnixConn) (Peer, error), conn *net.UnixConn) (Peer, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	select {
	case dialAuthSlots <- struct{}{}:
	case <-ctx.Done():
		return Peer{}, problem(ErrAuth)
	}
	type answer struct {
		peer Peer
		err  error
	}
	result := make(chan answer, 1)
	go func() { defer func() { <-dialAuthSlots }(); peer, err := fn(conn); result <- answer{peer, err} }()
	select {
	case value := <-result:
		if ctx.Err() != nil {
			return Peer{}, problem(ErrAuth)
		}
		return value.peer, value.err
	case <-ctx.Done():
		return Peer{}, problem(ErrAuth)
	}
}

// Dial authenticates the proxy before reading or sending its bearer credential.
// The descriptor must come from a protected discovery record. Device/inode,
// UID, peer PID and birth checks reject a replaced endpoint; none is inferred
// from an unverified wire reply. Same-UID hostile code with the capability is
// outside this local capability threat model.
func Dial(ctx context.Context, descriptor Descriptor, options AttachOptions) (*Client, AttachInfo, error) {
	if !descriptor.Scope.valid() {
		return nil, AttachInfo{}, problem(ErrScope)
	}
	if descriptor.Epoch == "" {
		return nil, AttachInfo{}, problem(ErrEpoch)
	}
	if !filepath.IsAbs(descriptor.SocketPath) || !filepath.IsAbs(descriptor.CredentialPath) ||
		descriptor.Proxy.PID <= 0 || strings.TrimSpace(descriptor.Proxy.Birth) == "" || descriptor.UID != uint32(os.Geteuid()) ||
		descriptor.SocketIdentity.UID != descriptor.UID || descriptor.CredentialIdentity.UID != descriptor.UID {
		return nil, AttachInfo{}, problem(ErrAuth)
	}
	if err := privateDirectoryExisting(filepath.Dir(descriptor.SocketPath)); err != nil {
		return nil, AttachInfo{}, err
	}
	if _, err := checkedFile(descriptor.SocketPath, descriptor.SocketIdentity, os.ModeSocket); err != nil {
		return nil, AttachInfo{}, err
	}
	if _, err := checkedFile(descriptor.CredentialPath, descriptor.CredentialIdentity, 0); err != nil {
		return nil, AttachInfo{}, err
	}
	connectCtx, cancel := context.WithTimeout(ctx, DefaultLimits().RequestTimeout)
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(connectCtx, "unix", descriptor.SocketPath)
	if err != nil {
		return nil, AttachInfo{}, err
	}
	conn, ok := connection.(*net.UnixConn)
	if !ok {
		connection.Close()
		return nil, AttachInfo{}, problem(ErrAuth)
	}
	fail := func(err error) (*Client, AttachInfo, error) { conn.Close(); return nil, AttachInfo{}, err }
	peerFn := options.PeerIdentity
	if peerFn == nil {
		peerFn = DefaultPeerIdentity
	}
	lookup := options.LookupProcess
	if lookup == nil {
		lookup = DefaultProcessLookup
	}
	peer, err := dialPeer(connectCtx, peerFn, conn)
	if err != nil || peer.PID != descriptor.Proxy.PID || peer.UID != descriptor.UID {
		return fail(problem(ErrAuth))
	}
	identity := dialLookup(connectCtx, lookup, peer.PID)
	if identity.State != ProcessAlive || identity.Birth != descriptor.Proxy.Birth {
		return fail(problem(ErrAuth))
	}
	credential, err := readProtectedCredential(descriptor)
	if err != nil {
		return fail(err)
	}
	if options.Credential != nil {
		credential = append([]byte(nil), options.Credential...)
	}
	c := &Client{conn: conn, reader: bufio.NewReaderSize(conn, 4096), closed: make(chan struct{}), info: AttachInfo{Limits: DefaultLimits()}}
	response, err := c.call(connectCtx, frame{Kind: "attach", Epoch: descriptor.Epoch, Scope: descriptor.Scope,
		Credential: credential, Generation: options.ExpectedGeneration, Offset: options.Offset})
	if err != nil {
		return fail(err)
	}
	if response.Kind != "attached" || response.Attach == nil || response.Attach.Epoch != descriptor.Epoch ||
		response.Attach.Generation != options.ExpectedGeneration+1 {
		return fail(problem(ErrFrame))
	}
	limits, err := response.Attach.Limits.normalized()
	if err != nil {
		return fail(err)
	}
	c.info = *response.Attach
	c.info.Limits = limits
	go c.keepalive()
	return c, c.info, nil
}

func (c *Client) Close() error {
	c.closeOnce.Do(func() { close(c.closed); _ = c.conn.Close() })
	return nil
}

func (c *Client) call(ctx context.Context, request frame) (frame, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.closed:
		return frame{}, problem(ErrStopped)
	default:
	}
	if ctx.Err() != nil {
		return frame{}, ctx.Err()
	}
	deadline := time.Now().Add(c.info.Limits.RequestTimeout)
	if value, ok := ctx.Deadline(); ok && value.Before(deadline) {
		deadline = value
	}
	_ = c.conn.SetDeadline(deadline)
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = c.conn.SetDeadline(time.Now()); close(interrupted) })
	defer func() {
		if !stop() {
			<-interrupted
		}
		_ = c.conn.SetDeadline(time.Time{})
	}()
	if err := writeFrame(c.conn, request, c.info.Limits.FrameBytes); err != nil {
		c.Close()
		return frame{}, err
	}
	response, err := readFrame(c.reader, c.info.Limits.FrameBytes)
	if err != nil {
		c.Close()
		if ctx.Err() != nil {
			return frame{}, ctx.Err()
		}
		return frame{}, err
	}
	if response.Error != nil {
		return response, response.Error
	}
	if response.Kind != "ok" && response.Kind != "attached" {
		c.Close()
		return frame{}, problem(ErrFrame)
	}
	return response, nil
}

func (c *Client) keepalive() {
	period := c.info.Limits.DetachedTTL / 3
	if period < time.Millisecond {
		period = time.Millisecond
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), c.info.Limits.RequestTimeout)
			_, err := c.call(ctx, frame{Kind: "ping", Generation: c.info.Generation})
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (c *Client) Events(ctx context.Context, after uint64, limit int) ([]Event, error) {
	value, err := c.call(ctx, frame{Kind: "events", Generation: c.info.Generation, Offset: after, Limit: limit})
	return value.Events, err
}
func (c *Client) Synced(ctx context.Context, barrier uint64) error {
	_, err := c.call(ctx, frame{Kind: "synced", Generation: c.info.Generation, Barrier: barrier})
	return err
}
func (c *Client) Submit(ctx context.Context, ordinal uint64, payload json.RawMessage) (Receipt, error) {
	value, err := c.call(ctx, frame{Kind: "submit", Generation: c.info.Generation, Ordinal: ordinal, Payload: payload})
	if err != nil {
		return Receipt{}, err
	}
	if value.Receipt == nil {
		return Receipt{}, problem(ErrFrame)
	}
	return *value.Receipt, nil
}

// Ack asserts that the caller has durably checkpointed state through offset.
// This package cannot verify a desktop checkpoint or synthesize UI state.
func (c *Client) Ack(ctx context.Context, offset uint64) error {
	_, err := c.call(ctx, frame{Kind: "ack", Generation: c.info.Generation, Offset: offset})
	return err
}
func (c *Client) Stop(ctx context.Context) error {
	_, err := c.call(ctx, frame{Kind: "stop", Generation: c.info.Generation})
	return err
}
