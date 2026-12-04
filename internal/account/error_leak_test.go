package account

import (
	"errors"
	"net/http"
	"testing"

	"github.com/CommandemAI/commandem/internal/errleak"
)

// /healthz is unauthenticated. When the signing-file check fails, the cause
// (which can be an OS error naming a key file path) must stay in the log: the
// response keeps its stable prefix and a fixed reason.
func TestAccountHealthHidesSigningCheckCause(t *testing.T) {
	cause := errors.New("open /Users/someone/.commandem/session.key: permission denied")
	e := newEnv(t, func(c *Config) { c.CheckSigningFiles = func() error { return cause } })
	w := e.do(call{method: http.MethodGet, path: "/healthz"})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("fixture did not fail the health check: %d %q", w.Code, w.Body.String())
	}
	if f := errleak.Check(w.Body.String(), "session.key"); len(f) != 0 {
		t.Fatalf("healthz leaks %v: %q", f, w.Body.String())
	}
}
