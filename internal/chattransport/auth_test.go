package chattransport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestWrongCredentialDoesNotActivateSession(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	_, _, err := f.dial(AttachOptions{Credential: []byte("wrong-private-fixture-credential")})
	expectProblem(t, err, ErrAuth)
	if f.calls() != 0 {
		t.Fatal("unauthenticated client activated the callback")
	}
	if f.server.Status().Generation != 0 {
		t.Fatal("authentication failure acquired ownership")
	}
}

func TestWrongScopeDoesNotActivateSession(t *testing.T) {
	mutations := map[string]func(*Scope){
		"namespace": func(s *Scope) { s.Namespace = "other" },
		"project":   func(s *Scope) { s.Project = "other" },
		"tab":       func(s *Scope) { s.Tab = "other" },
		"provider":  func(s *Scope) { s.Provider = "other" },
		"account":   func(s *Scope) { s.Account = "other" },
		"home":      func(s *Scope) { s.Home = "other" },
		"privacy":   func(s *Scope) { s.Privacy = "other" },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			f := newScopeTransportFixture(t)
			descriptor := f.server.Descriptor()
			mutate(&descriptor.Scope)
			_, _, err := f.dialDescriptor(descriptor, AttachOptions{LookupProcess: f.model.lookup})
			expectProblem(t, err, ErrScope)
			if f.calls() != 0 || f.server.Status().Generation != 0 {
				t.Fatal("wrong scope activated or acquired the session")
			}
		})
	}
}

func TestScopeFixtureMatchingScopeActivatesSession(t *testing.T) {
	f := newScopeTransportFixture(t)
	client, info, err := f.dial(AttachOptions{LookupProcess: f.model.lookup})
	if err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.sessionStarted, "matching scope activated callback") {
		t.FailNow()
	}
	f.synced(client, info)
	if f.calls() != 1 || info.Generation != 1 || f.server.Status().Generation != 1 {
		t.Fatal("matching scope did not acquire exactly one session generation")
	}
}

func TestScopeFixtureLookupDeadlineStillFailsAuthentication(t *testing.T) {
	f := newScopeTransportFixture(t)
	descriptor := f.server.Descriptor()
	descriptor.Scope.Home = "other"
	type lookupReceipt struct {
		pid     int
		bounded bool
	}
	entered := make(chan lookupReceipt, 1)
	returned := make(chan struct{})
	_, _, err := f.dialDescriptor(descriptor, AttachOptions{LookupProcess: func(ctx context.Context, pid int) ProcessStatus {
		_, bounded := ctx.Deadline()
		entered <- lookupReceipt{pid: pid, bounded: bounded}
		<-ctx.Done()
		close(returned)
		return ProcessStatus{State: ProcessUnknown}
	}})
	if !waitChannel(t, returned, "bounded client process lookup returned") {
		t.FailNow()
	}
	select {
	case seen := <-entered:
		if seen.pid != descriptor.Proxy.PID || !seen.bounded {
			t.Fatal("client process lookup did not receive its finite proxy identity treatment")
		}
	default:
		t.Fatal("request refused before the intended client process lookup")
	}
	expectProblem(t, err, ErrAuth)
	if f.calls() != 0 || f.server.Status().Generation != 0 {
		t.Fatal("unverified proxy activated or acquired a session")
	}
}

func TestWrongEpochDoesNotActivateSession(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	descriptor := f.server.Descriptor()
	descriptor.Epoch = "other-proxy-epoch"
	_, _, err := f.dialDescriptor(descriptor, AttachOptions{})
	expectProblem(t, err, ErrEpoch)
	if f.calls() != 0 || f.server.Status().Generation != 0 {
		t.Fatal("wrong epoch activated or acquired the session")
	}
}

func TestUnknownCallerBirthFailsClosed(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	f.model.mu.Lock()
	f.model.states[f.model.next] = ProcessStatus{State: ProcessUnknown}
	f.model.mu.Unlock()
	_, _, err := f.dial(AttachOptions{})
	expectProblem(t, err, ErrAuth)
	if f.calls() != 0 || f.server.Status().Generation != 0 {
		t.Fatal("unknown caller acquired a lease")
	}
}

func TestWrongCallerUIDFailsClosed(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	uid := uint32(os.Getuid()) + 1
	f.model.mu.Lock()
	f.model.nextUID = &uid
	f.model.mu.Unlock()
	_, _, err := f.dial(AttachOptions{})
	expectProblem(t, err, ErrAuth)
	if f.calls() != 0 || f.server.Status().Generation != 0 {
		t.Fatal("foreign UID acquired a lease")
	}
}

func TestClientRejectsUnverifiedServerBeforeAttach(t *testing.T) {
	for _, kind := range []string{"pid", "descriptor-pid", "uid", "birth", "peer-failed", "lookup-unknown"} {
		t.Run(kind, func(t *testing.T) {
			f := newTransportFixture(t, Limits{}, idleSession)
			descriptor := f.server.Descriptor()
			options := AttachOptions{}
			switch kind {
			case "descriptor-pid":
				descriptor.Proxy.PID++
			case "pid":
				options.PeerIdentity = func(*net.UnixConn) (Peer, error) {
					return Peer{UID: descriptor.UID, PID: descriptor.Proxy.PID + 1}, nil
				}
			case "uid":
				options.PeerIdentity = func(*net.UnixConn) (Peer, error) {
					return Peer{UID: descriptor.UID + 1, PID: descriptor.Proxy.PID}, nil
				}
			case "birth":
				options.LookupProcess = func(context.Context, int) ProcessStatus {
					return ProcessStatus{State: ProcessAlive, Birth: "another-server-birth"}
				}
			case "peer-failed":
				options.PeerIdentity = func(*net.UnixConn) (Peer, error) { return Peer{}, errors.New("synthetic peer uncertainty") }
			case "lookup-unknown":
				options.LookupProcess = func(context.Context, int) ProcessStatus { return ProcessStatus{State: ProcessUnknown} }
			}
			_, _, err := f.dialDescriptor(descriptor, options)
			expectProblem(t, err, ErrAuth)
			if f.calls() != 0 || f.server.Status().Generation != 0 {
				t.Fatal("unverified server reached the authenticated activation path")
			}
		})
	}
}

func TestDisconnectedLiveOrUnknownOwnerIsNotReplaced(t *testing.T) {
	for _, state := range []ProcessState{ProcessAlive, ProcessUnknown} {
		t.Run(map[ProcessState]string{ProcessAlive: "live", ProcessUnknown: "unknown"}[state], func(t *testing.T) {
			f := newTransportFixture(t, Limits{}, idleSession)
			a, initial := f.attached()
			f.synced(a, initial)
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "old client actually detached")
			f.model.set(initial.Owner.PID, state, initial.Owner.Birth)
			_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
			code := ErrOwnerLive
			if state == ProcessUnknown {
				code = ErrOwnerUnknown
			}
			expectProblem(t, err, code)
			status := f.server.Status()
			if status.Generation != initial.Generation || status.Owner != initial.Owner || f.calls() != 1 {
				t.Fatal("failed owner proof changed the lease or restarted the callback")
			}
		})
	}
}

func TestDefaultKernelPeerAuthenticatesThisProcess(t *testing.T) {
	// Configure both defaults before the server starts accepting; immutable
	// production config is never mutated underneath its auth goroutines.
	f := newTransportFixture(t, Limits{}, idleSession, true)
	a, info := f.attached()
	f.synced(a, info)
	if info.Owner.PID != os.Getpid() || info.Owner.Birth != f.server.Descriptor().Proxy.Birth {
		t.Fatal("default authentication did not bind to the actual kernel peer birth")
	}
}

func TestUnverifiedEndpointReceivesNoCredentialBytes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("default mutual peer authentication is currently Darwin only")
	}
	dir, err := os.MkdirTemp("/tmp", "ct-auth-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	birth := DefaultProcessLookup(ctx, os.Getpid())
	if birth.State != ProcessAlive {
		_ = os.RemoveAll(dir)
		t.Fatal("fixture real server birth unavailable")
	}
	socket, credential := filepath.Join(dir, "session.sock"), filepath.Join(dir, "credential")
	if err := os.WriteFile(credential, bytes.Repeat([]byte("c"), 32), 0600); err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := os.Chmod(socket, 0600); err != nil {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	socketInfo, err := os.Lstat(socket)
	if err != nil {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	socketID, err := fileIdentity(socketInfo)
	if err != nil {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	credentialInfo, err := os.Lstat(credential)
	if err != nil {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	credentialID, err := fileIdentity(credentialInfo)
	if err != nil {
		_ = listener.Close()
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	type receipt struct {
		byteCount int
		err       error
	}
	result := make(chan receipt, 1)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		conn, err := listener.AcceptUnix()
		if err != nil {
			result <- receipt{err: err}
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		data, err := io.ReadAll(io.LimitReader(conn, 4096))
		result <- receipt{byteCount: len(data), err: err}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		if waitChannel(t, joined, "owned unverified endpoint reader joined") {
			if err := os.RemoveAll(dir); err != nil {
				t.Error(err)
			}
		}
	})
	descriptor := Descriptor{SocketPath: socket, CredentialPath: credential, Epoch: "unverified-endpoint-fixture",
		Scope: Scope{Namespace: "fixture", Project: "project", Tab: "tab", Provider: "fixture", Account: "account", Home: "private-fixture-home", Privacy: "standard"},
		Proxy: Owner{PID: os.Getpid(), Birth: birth.Birth}, UID: uint32(os.Geteuid()), SocketIdentity: socketID, CredentialIdentity: credentialID}
	type lookupReceipt struct {
		pid            int
		finiteDeadline bool
	}
	lookupSeen := make(chan lookupReceipt, 1)
	client, _, err := Dial(ctx, descriptor, AttachOptions{LookupProcess: func(ctx context.Context, pid int) ProcessStatus {
		_, finite := ctx.Deadline()
		lookupSeen <- lookupReceipt{pid: pid, finiteDeadline: finite}
		return ProcessStatus{State: ProcessUnknown}
	}})
	if client != nil {
		_ = client.Close()
		t.Fatal("unverified endpoint returned an authenticated client")
	}
	expectProblem(t, err, ErrAuth)
	select {
	case treatment := <-lookupSeen:
		if treatment.pid != descriptor.Proxy.PID || !treatment.finiteDeadline {
			t.Fatal("client did not deliver the finite actual-proxy birth uncertainty treatment")
		}
	default:
		t.Fatal("endpoint rejected before the intended proxy birth lookup treatment")
	}
	select {
	case seen := <-result:
		if seen.err != nil {
			t.Fatalf("endpoint read did not finish with actual EOF: %v", seen.err)
		}
		if seen.byteCount != 0 {
			t.Fatalf("unverified endpoint received %d bytes before mutual authentication", seen.byteCount)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("endpoint wire receipt missing")
	}
}
