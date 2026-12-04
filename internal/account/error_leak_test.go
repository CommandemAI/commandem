package account

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// Deleting an account first takes the person out of their organizations. When
// the store cannot remove an organization file, the OS error (with the file's
// path) used to be written back as the 409 body. The response must be a fixed
// message; only the deliberate only-owner refusal is shown to the person.
func TestAccountDeleteStoreFailureHidesPath(t *testing.T) {
	e := newEnv(t, teamsOn)
	u := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(u, "Solo")
	file := filepath.Join(e.cfg.DataDir, "orgs", org+".json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	// A non-empty directory where the file was makes os.Remove fail with an
	// error that names the path.
	if err := os.MkdirAll(filepath.Join(file, "blocker"), 0o700); err != nil {
		t.Fatal(err)
	}
	w := e.do(call{method: http.MethodPost, path: "/v1/account/delete", body: `{"confirm":"delete"}`, as: u})
	if w.Code < 400 {
		t.Fatalf("fixture did not fail the delete: %d %q", w.Code, w.Body.String())
	}
	if f := errleak.Check(w.Body.String(), e.cfg.DataDir, org); len(f) != 0 {
		t.Fatalf("account delete leaks %v: %q", f, w.Body.String())
	}
}

// teams.fail maps a handful of known errors to their person-facing sentences.
// An error that wraps one of them (a store failure around errForbidden, say)
// must still answer with the fixed sentence, never the wrapped text.
func TestTeamsFailNeverEchoesAWrappedError(t *testing.T) {
	for name, err := range map[string]error{
		"forbidden":  fmt.Errorf("%w: open /Users/someone/orgs/x.json: permission denied", errForbidden),
		"last owner": fmt.Errorf("%w: write /var/folders/ab/org.json: disk full", errLastOwner),
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			(&teams{}).fail(w, err)
			if w.Code < 400 {
				t.Fatalf("status %d", w.Code)
			}
			if f := errleak.Check(w.Body.String()); len(f) != 0 {
				t.Fatalf("teams.fail leaks %v: %q", f, w.Body.String())
			}
		})
	}
}
