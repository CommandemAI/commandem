package chattransport

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type Server struct {
	ctx          context.Context
	cancel       context.CancelFunc
	cfg          Config
	descriptor   Descriptor
	credential   []byte
	session      *session
	listener     *net.UnixListener
	mu           sync.Mutex
	connections  map[*net.UnixConn]struct{}
	slots        chan struct{}
	next         atomic.Uint64
	closed       bool
	closeOnce    sync.Once
	endpointDone chan struct{}
}

func NewServer(ctx context.Context, cfg Config) (*Server, error) {
	if ctx.Err() != nil || cfg.Session == nil || !cfg.Scope.valid() || !filepath.IsAbs(cfg.Directory) {
		return nil, problem(ErrAuth)
	}
	limits, err := cfg.Limits.normalized()
	if err != nil {
		return nil, err
	}
	cfg.Limits = limits
	if cfg.LookupProcess == nil {
		cfg.LookupProcess = DefaultProcessLookup
	}
	if cfg.PeerIdentity == nil {
		cfg.PeerIdentity = DefaultPeerIdentity
	}
	probe := &session{limits: limits, lookup: cfg.LookupProcess, lookupSlots: make(chan struct{}, limits.MaxClients+1)}
	identity := probe.boundedLookup(ctx, os.Getpid())
	if identity.State != ProcessAlive {
		return nil, problem(ErrAuth)
	}
	if err := privateDirectory(cfg.Directory); err != nil {
		return nil, err
	}
	directory, err := filepath.EvalSymlinks(cfg.Directory)
	if err != nil {
		return nil, err
	}
	cfg.Directory = directory
	var epochBytes [16]byte
	if _, err := rand.Read(epochBytes[:]); err != nil {
		return nil, err
	}
	descriptor := Descriptor{SocketPath: filepath.Join(directory, "session.sock"), CredentialPath: filepath.Join(directory, "credential"),
		Epoch: hex.EncodeToString(epochBytes[:]), Scope: cfg.Scope, Proxy: Owner{PID: os.Getpid(), Birth: identity.Birth}, UID: uint32(os.Geteuid())}
	// Darwin sockaddr_un has a short fixed path field. Refuse truncation.
	if len(descriptor.SocketPath) >= 104 {
		return nil, problem(ErrCapacity)
	}
	for _, path := range []string{descriptor.SocketPath, descriptor.CredentialPath} {
		if _, err := os.Lstat(path); err == nil || !errors.Is(err, os.ErrNotExist) {
			return nil, problem(ErrAuth)
		}
	}
	credential := make([]byte, 32)
	if _, err := rand.Read(credential); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(descriptor.CredentialPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		file.Close()
		return nil, statErr
	}
	descriptor.CredentialIdentity, err = fileIdentity(info)
	if err != nil {
		file.Close()
		return nil, err
	}
	if _, err = file.Write(credential); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		removeOwned(descriptor.CredentialPath, descriptor.CredentialIdentity)
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: descriptor.SocketPath, Net: "unix"})
	if err != nil {
		removeOwned(descriptor.CredentialPath, descriptor.CredentialIdentity)
		return nil, err
	}
	listener.SetUnlinkOnClose(false)
	info, err = os.Lstat(descriptor.SocketPath)
	if err == nil {
		descriptor.SocketIdentity, err = fileIdentity(info)
	}
	if err == nil {
		err = os.Chmod(descriptor.SocketPath, 0o600)
	}
	if err != nil {
		listener.Close()
		removeOwned(descriptor.SocketPath, descriptor.SocketIdentity)
		removeOwned(descriptor.CredentialPath, descriptor.CredentialIdentity)
		return nil, err
	}
	serverCtx, cancelServer := context.WithCancel(ctx)
	s := &Server{ctx: serverCtx, cancel: cancelServer, cfg: cfg, descriptor: descriptor, credential: credential, listener: listener,
		connections: make(map[*net.UnixConn]struct{}), slots: make(chan struct{}, limits.MaxClients), endpointDone: make(chan struct{})}
	s.session = newSession(serverCtx, cfg, descriptor.Epoch)
	s.session.expire = func() { _ = s.Close() }
	go s.accept()
	go func() { <-s.ctx.Done(); s.Close() }()
	return s, nil
}

func privateDirectory(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err = os.Mkdir(path, 0o700); err != nil {
			return err
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	identity, err := fileIdentity(info)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || identity.UID != uint32(os.Geteuid()) {
		return problem(ErrAuth)
	}
	return nil
}

func checkedFile(path string, expected FileIdentity, mode os.FileMode) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, problem(ErrAuth)
	}
	identity, err := fileIdentity(info)
	if err != nil || identity != expected || info.Mode().Perm() != 0o600 {
		return nil, problem(ErrAuth)
	}
	if mode == os.ModeSocket {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, problem(ErrAuth)
		}
	} else if !info.Mode().IsRegular() {
		return nil, problem(ErrAuth)
	}
	return info, nil
}

func removeOwned(path string, expected FileIdentity) {
	info, err := os.Lstat(path)
	if err != nil {
		return
	}
	identity, err := fileIdentity(info)
	if err == nil && identity == expected && expected.Inode != 0 {
		_ = os.Remove(path)
	}
}

func (s *Server) Descriptor() Descriptor { return s.descriptor }
func (s *Server) Status() Status         { return s.session.status() }
func (s *Server) Done() <-chan struct{}  { return s.session.done }

// EndpointDone closes after Close's owned listener/connection closure and
// inode-scoped cleanup operations return. Errors from those existing operations
// are not reported by Close, so this receipt does not prove artifact absence.
// It is neither a serve-handler join nor the callback's exit receipt.
func (s *Server) EndpointDone() <-chan struct{} { return s.endpointDone }

// CallbackDone closes after the registered callback returns, or after shutdown
// before any callback launch. This is separate from the terminal decision.
func (s *Server) CallbackDone() <-chan struct{} { return s.session.callbackDone }
func (s *Server) Err() error                    { return s.session.error() }

// Close requests cancellation and closes owned I/O. Done is a terminal
// decision, not a join receipt for a callback which ignores context and EOF.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		s.session.finish(problem(ErrStopped))
		s.mu.Lock()
		s.closed = true
		_ = s.listener.Close()
		for conn := range s.connections {
			_ = conn.Close()
		}
		s.mu.Unlock()
		removeOwned(s.descriptor.SocketPath, s.descriptor.SocketIdentity)
		removeOwned(s.descriptor.CredentialPath, s.descriptor.CredentialIdentity)
		close(s.endpointDone)
	})
	return nil
}

func (s *Server) accept() {
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			return
		}
		select {
		case s.slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			conn.Close()
			<-s.slots
			return
		}
		s.connections[conn] = struct{}{}
		s.mu.Unlock()
		go s.serve(conn, s.next.Add(1))
	}
}

func (s *Server) peer(ctx context.Context, conn *net.UnixConn) (Peer, error) {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Limits.LookupTimeout)
	defer cancel()
	select {
	case s.session.lookupSlots <- struct{}{}:
	case <-ctx.Done():
		return Peer{}, problem(ErrAuth)
	}
	type answer struct {
		peer Peer
		err  error
	}
	result := make(chan answer, 1)
	go func() {
		defer func() { <-s.session.lookupSlots }()
		peer, err := s.cfg.PeerIdentity(conn)
		result <- answer{peer, err}
	}()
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

func responseError(err error) frame {
	var value *ProtocolError
	if !errors.As(err, &value) {
		value = &ProtocolError{Code: ErrAuth}
	}
	return frame{Kind: "error", Error: value}
}

func (s *Server) serve(conn *net.UnixConn, id uint64) {
	var link *lease
	defer func() {
		if link != nil {
			s.session.detach(link)
		}
		conn.Close()
		s.mu.Lock()
		delete(s.connections, conn)
		s.mu.Unlock()
		<-s.slots
	}()
	ctx, cancel := context.WithTimeout(s.ctx, s.cfg.Limits.RequestTimeout)
	defer cancel()
	_ = conn.SetDeadline(time.Now().Add(s.cfg.Limits.RequestTimeout))
	reader := bufio.NewReaderSize(conn, 4096)
	request, err := readConnFrame(reader, conn, s.cfg.Limits.FrameBytes, s.cfg.Limits.RequestTimeout, s.cfg.Limits.RequestTimeout)
	if err != nil {
		return
	}
	reply := func(value frame) error {
		_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.Limits.RequestTimeout))
		return writeFrame(conn, value, s.cfg.Limits.FrameBytes)
	}
	if request.Kind != "attach" || len(request.Credential) != len(s.credential) || subtle.ConstantTimeCompare(request.Credential, s.credential) != 1 {
		_ = reply(responseError(problem(ErrAuth)))
		return
	}
	if request.Epoch != s.descriptor.Epoch {
		_ = reply(responseError(problem(ErrEpoch)))
		return
	}
	if request.Scope != s.cfg.Scope {
		_ = reply(responseError(problem(ErrScope)))
		return
	}
	peer, err := s.peer(ctx, conn)
	if err != nil || peer.UID != s.descriptor.UID || peer.PID <= 0 {
		_ = reply(responseError(problem(ErrAuth)))
		return
	}
	identity := s.session.boundedLookup(ctx, peer.PID)
	if identity.State != ProcessAlive {
		_ = reply(responseError(problem(ErrAuth)))
		return
	}
	var info AttachInfo
	link, info, err = s.session.attach(ctx, Owner{PID: peer.PID, Birth: identity.Birth}, id, request.Generation, request.Offset)
	if err != nil {
		_ = reply(responseError(err))
		return
	}
	if err = reply(frame{Kind: "attached", Attach: &info}); err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Time{})
	for {
		// Client keepalive maintains an idle lease; stalled/partial frames have
		// a finite deadline rather than pinning a socket forever.
		request, err = readConnFrame(reader, conn, s.cfg.Limits.FrameBytes, s.cfg.Limits.DetachedTTL, s.cfg.Limits.RequestTimeout)
		if err != nil {
			return
		}
		value := frame{Kind: "ok"}
		stop := false
		switch request.Kind {
		case "events":
			value.Events, err = s.session.pull(link, request.Generation, request.Offset, request.Limit)
		case "synced":
			err = s.session.synchronize(link, request.Generation, request.Barrier)
		case "ack":
			err = s.session.ack(link, request.Generation, request.Offset)
		case "submit":
			var receipt Receipt
			receipt, err = s.session.submit(link, request.Generation, request.Ordinal, request.Payload)
			if err == nil {
				value.Receipt = &receipt
			}
		case "ping":
			s.session.mu.Lock()
			err = s.session.checkLocked(link, request.Generation, false)
			s.session.mu.Unlock()
		case "stop":
			err = s.session.stop(link, request.Generation)
			stop = err == nil
		default:
			err = problem(ErrFrame)
		}
		if err != nil {
			value = responseError(err)
		}
		if reply(value) != nil {
			return
		}
		if stop {
			s.Close()
			return
		}
	}
}

func readConnFrame(reader *bufio.Reader, conn *net.UnixConn, limit int, idle, completion time.Duration) (frame, error) {
	if err := conn.SetReadDeadline(time.Now().Add(idle)); err != nil {
		return frame{}, err
	}
	if _, err := reader.Peek(1); err != nil {
		return frame{}, err
	}
	if err := conn.SetReadDeadline(time.Now().Add(completion)); err != nil {
		return frame{}, err
	}
	return readFrame(reader, limit)
}

func readProtectedCredential(descriptor Descriptor) ([]byte, error) {
	if filepath.Dir(descriptor.CredentialPath) != filepath.Dir(descriptor.SocketPath) {
		return nil, problem(ErrAuth)
	}
	if err := privateDirectoryExisting(filepath.Dir(descriptor.SocketPath)); err != nil {
		return nil, err
	}
	if _, err := checkedFile(descriptor.SocketPath, descriptor.SocketIdentity, os.ModeSocket); err != nil {
		return nil, err
	}
	if _, err := checkedFile(descriptor.CredentialPath, descriptor.CredentialIdentity, 0); err != nil {
		return nil, err
	}
	file, err := openCredential(descriptor.CredentialPath)
	if err != nil {
		return nil, problem(ErrAuth)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, problem(ErrAuth)
	}
	identity, err := fileIdentity(info)
	if err != nil || identity != descriptor.CredentialIdentity || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, problem(ErrAuth)
	}
	value, err := io.ReadAll(io.LimitReader(file, 33))
	if err != nil || len(value) != 32 {
		return nil, problem(ErrAuth)
	}
	return value, nil
}

func privateDirectoryExisting(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return problem(ErrAuth)
	}
	identity, err := fileIdentity(info)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || identity.UID != uint32(os.Geteuid()) {
		return problem(ErrAuth)
	}
	return nil
}
