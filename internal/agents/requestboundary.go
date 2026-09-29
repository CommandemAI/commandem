package agents

import (
	"context"
	"sync"
)

// ProviderRequestWriteHook observes the narrow boundary after a provider CLI
// process has accepted its argv/stdin request but before any provider response
// (including a native session id) is available. It is carried in context so
// unattended adapters can expose the boundary without changing TurnFunc or the
// interactive chat protocol.
type ProviderRequestWriteHook func() error

type providerRequestWriteKey struct{}

type providerRequestWriteObserver struct {
	once sync.Once
	err  error
	hook ProviderRequestWriteHook
}

// WithProviderRequestWriteHook installs one idempotent write observer. The
// hook is intentionally additive: callers without one preserve prior behavior.
func WithProviderRequestWriteHook(ctx context.Context, hook ProviderRequestWriteHook) context.Context {
	if hook == nil {
		return ctx
	}
	return context.WithValue(ctx, providerRequestWriteKey{}, &providerRequestWriteObserver{hook: hook})
}

// ProviderRequestWritten is called by an adapter immediately after its child
// process starts with the exact request. A hook failure is returned so the
// adapter can stop the child; the caller must still treat the request as
// potentially written because process start preceded durable observation.
func ProviderRequestWritten(ctx context.Context) error {
	observer, _ := ctx.Value(providerRequestWriteKey{}).(*providerRequestWriteObserver)
	if observer == nil || observer.hook == nil {
		return nil
	}
	observer.once.Do(func() { observer.err = observer.hook() })
	return observer.err
}
