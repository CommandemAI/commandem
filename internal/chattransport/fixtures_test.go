package chattransport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

// The server and clients use the production Unix socket and protocol. The
// synthetic peer/three-way process seams model different lease owners without
// claiming OS owner death, a provider subprocess, or desktop adoption.
type transportFixture struct {
	server         *Server
	model          *ownerModel
	ctx            context.Context
	t              *testing.T
	mu             sync.Mutex
	clients        []*Client
	sessionStarted chan struct{}
	sessionExited  chan struct{}
	sessionCalls   int
	sessionWait    sync.WaitGroup
}

type ownerModel struct {
	mu          sync.Mutex
	next        int
	forced      []int
	states      map[int]ProcessStatus
	peers       map[*net.UnixConn]Peer
	nextUID     *uint32
	lookupHook  func(context.Context, int) (ProcessStatus, bool)
	proxyStatus ProcessStatus
}

func newOwnerModel() *ownerModel {
	return &ownerModel{next: 2_000_300_000, states: make(map[int]ProcessStatus), peers: make(map[*net.UnixConn]Peer)}
}

func (m *ownerModel) peer(conn *net.UnixConn) (Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if peer, ok := m.peers[conn]; ok {
		return peer, nil
	}
	pid := m.next
	m.next++
	if len(m.forced) != 0 {
		pid, m.forced = m.forced[0], m.forced[1:]
	}
	uid := uint32(os.Getuid())
	if m.nextUID != nil {
		uid, m.nextUID = *m.nextUID, nil
	}
	peer := Peer{UID: uid, PID: pid}
	m.peers[conn] = peer
	if _, present := m.states[pid]; !present {
		m.states[pid] = ProcessStatus{State: ProcessAlive, Birth: fmt.Sprintf("modeled-birth-%d", pid)}
	}
	return peer, nil
}

func (m *ownerModel) lookup(ctx context.Context, pid int) ProcessStatus {
	if pid == os.Getpid() {
		return m.proxyStatus
	}
	m.mu.Lock()
	hook := m.lookupHook
	status, present := m.states[pid]
	m.mu.Unlock()
	if hook != nil {
		if result, handled := hook(ctx, pid); handled {
			return result
		}
	}
	if present {
		return status
	}
	return ProcessStatus{State: ProcessUnknown}
}

func (m *ownerModel) setHook(hook func(context.Context, int) (ProcessStatus, bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lookupHook = hook
}

func (m *ownerModel) set(pid int, state ProcessState, birth string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[pid] = ProcessStatus{State: state, Birth: birth}
}

func (m *ownerModel) forceNext(pid int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forced = append(m.forced, pid)
}

func newTransportFixture(t *testing.T, limits Limits, session func(context.Context, io.Reader, io.Writer) error, useKernelDefaults ...bool) *transportFixture {
	t.Helper()
	return newTransportFixtureWithProxyLookup(t, limits, session, DefaultProcessLookup, useKernelDefaults...)
}

// Scope tests isolate process-birth scheduling from the server's scope guard.
// Socket credentials still use the real kernel PID/UID; callers must explicitly
// supply the matching modeled client lookup. Other fixtures retain ps defaults.
func newScopeTransportFixture(t *testing.T) *transportFixture {
	t.Helper()
	return newTransportFixtureWithProxyLookup(t, Limits{}, idleSession, func(context.Context, int) ProcessStatus {
		return ProcessStatus{State: ProcessAlive, Birth: "modeled-scope-proxy-birth"}
	})
}

func newTransportFixtureWithProxyLookup(t *testing.T, limits Limits, session func(context.Context, io.Reader, io.Writer) error, proxyLookup func(context.Context, int) ProcessStatus, useKernelDefaults ...bool) *transportFixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("default protected transport identity is currently Darwin only")
	}
	// Darwin Unix socket paths are short. A long test-name or evidence-root
	// TempDir would exceed the kernel pathname bound before testing anything.
	dir, err := os.MkdirTemp("/tmp", "ct-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	f := &transportFixture{t: t, model: newOwnerModel(), ctx: ctx,
		sessionStarted: make(chan struct{}), sessionExited: make(chan struct{})}
	// Existing callers capture real birth before applying synthetic owner bounds.
	f.model.proxyStatus = proxyLookup(ctx, os.Getpid())
	if f.model.proxyStatus.State != ProcessAlive {
		cancel()
		_ = os.RemoveAll(dir)
		t.Fatal("fixture cannot establish its proxy process birth")
	}
	config := Config{Directory: dir,
		Scope:  Scope{Namespace: "fixture", Project: "project", Tab: "tab", Provider: "fixture", Account: "account", Home: "private-fixture-home", Privacy: "standard"},
		Limits: limits, PeerIdentity: f.model.peer, LookupProcess: f.model.lookup,
		Session: func(ctx context.Context, in io.Reader, out io.Writer) error {
			f.sessionWait.Add(1)
			defer f.sessionWait.Done()
			f.mu.Lock()
			f.sessionCalls++
			call := f.sessionCalls
			if f.sessionCalls == 1 {
				close(f.sessionStarted)
			}
			f.mu.Unlock()
			defer func() {
				f.mu.Lock()
				if call == 1 {
					close(f.sessionExited)
				}
				f.mu.Unlock()
			}()
			return session(ctx, in, out)
		}}
	if len(useKernelDefaults) != 0 && useKernelDefaults[0] {
		config.PeerIdentity = nil
		config.LookupProcess = nil
	}
	server, err := NewServer(ctx, config)
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	f.server = server
	t.Cleanup(func() {
		f.mu.Lock()
		clients := append([]*Client(nil), f.clients...)
		f.mu.Unlock()
		for _, client := range clients {
			_ = client.Close()
		}
		cancel()
		closed := make(chan struct{})
		go func() { _ = server.Close(); close(closed) }()
		joined := waitChannel(t, closed, "server Close returned")
		joined = waitChannel(t, server.Done(), "server terminal receipt") && joined
		// This production receipt is registered before callback launch. It closes
		// after callback exit, or after a terminal decision prevents any launch.
		// Waiting on it avoids a WaitGroup-at-zero race with a scheduled callback.
		joined = waitChannel(t, server.CallbackDone(), "registered callback completion") && joined
		f.mu.Lock()
		started := f.sessionCalls > 0
		f.mu.Unlock()
		if started {
			joined = waitChannel(t, f.sessionExited, "cooperative session callback exited") && joined
		}
		callbacks := make(chan struct{})
		go func() { f.sessionWait.Wait(); close(callbacks) }()
		joined = waitChannel(t, callbacks, "all owned session callbacks joined") && joined
		if joined {
			if err := os.RemoveAll(dir); err != nil {
				t.Error(err)
			}
		}
	})
	return f
}

func (f *transportFixture) dial(options AttachOptions) (*Client, AttachInfo, error) {
	return f.dialDescriptor(f.server.Descriptor(), options)
}

func (f *transportFixture) dialDescriptor(descriptor Descriptor, options AttachOptions) (*Client, AttachInfo, error) {
	client, info, err := Dial(f.ctx, descriptor, options)
	if client != nil {
		f.mu.Lock()
		f.clients = append(f.clients, client)
		f.mu.Unlock()
	}
	return client, info, err
}

func (f *transportFixture) attached() (*Client, AttachInfo) {
	f.t.Helper()
	client, info, err := f.dial(AttachOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	if !waitChannel(f.t, f.sessionStarted, "authenticated first attachment started callback") {
		f.t.FailNow()
	}
	return client, info
}

func (f *transportFixture) synced(client *Client, info AttachInfo) {
	f.t.Helper()
	if info.Barrier > 0 {
		if _, err := client.Events(f.ctx, info.Floor-1, int(info.Limits.JournalEvents)); err != nil {
			f.t.Fatal(err)
		}
	}
	if err := client.Synced(f.ctx, info.Barrier); err != nil {
		f.t.Fatal(err)
	}
}

func (f *transportFixture) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessionCalls
}

func waitChannel(t *testing.T, channel <-chan struct{}, why string) bool {
	t.Helper()
	select {
	case <-channel:
		return true
	case <-time.After(3 * time.Second):
		t.Error("missing owned fixture receipt: " + why)
		return false
	}
}

func awaitStatus(t *testing.T, server *Server, predicate func(Status) bool, why string) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := server.Status()
		if predicate(status) {
			return status
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("missing production status treatment: " + why)
	return Status{}
}

func expectProblem(t *testing.T, err error, code string) {
	t.Helper()
	var problem *ProtocolError
	if !errors.As(err, &problem) {
		t.Fatalf("error type %T, expected protocol code %s", err, code)
	}
	if problem.Code != code {
		t.Fatalf("protocol code %q, want %q", problem.Code, code)
	}
}

func idleSession(ctx context.Context, _ io.Reader, _ io.Writer) error { <-ctx.Done(); return ctx.Err() }

func (f *transportFixture) replaceDetached(a *Client, previous AttachInfo) (*Client, AttachInfo) {
	f.t.Helper()
	if err := a.Close(); err != nil {
		f.t.Fatal(err)
	}
	awaitStatus(f.t, f.server, func(s Status) bool { return s.Detached }, "old wire connection detached")
	f.model.set(previous.Owner.PID, ProcessDead, "")
	b, next, err := f.dial(AttachOptions{ExpectedGeneration: previous.Generation, Offset: previous.Floor - 1})
	if err != nil {
		f.t.Fatal(err)
	}
	return b, next
}
