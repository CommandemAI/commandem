package chattransport

import "context"

// sessionLeaseContextKey is private: callers cannot manufacture attachment by
// setting an environment variable, passing a PID, or wrapping an arbitrary ctx.
type sessionLeaseContextKey struct{}

// LeaseStatus observes the SAME managed session's current authenticated link.
// The session serializes replacement, detach and terminal transitions with mu;
// no old link or generation is captured when a callback starts. Attached means a
// current authenticated transport lease, not that a person is viewing a pane.
// Ordinary stdio contexts are unmanaged. This observation does not grant tool
// approval or substitute for the transport's generation/command authorization.
func LeaseStatus(ctx context.Context) (managed bool, attached bool) {
	if ctx == nil {
		return false, false
	}
	s, ok := ctx.Value(sessionLeaseContextKey{}).(*session)
	if !ok || s == nil {
		return false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return true, !s.terminal && s.ctx.Err() == nil && s.current != nil
}

func (s *session) leaseContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, sessionLeaseContextKey{}, s)
}
