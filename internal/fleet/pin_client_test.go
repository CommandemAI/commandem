package fleet

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/CommandemAI/commandem/internal/tlscert"
)

// A node whose certificate does not match the registered pin must fail the
// handshake before any request is written, so the bearer token never reaches
// it. The handler counts every request and every Authorization header.
func TestClientForWrongPinNeverSendsTheToken(t *testing.T) {
	var reqs, authed atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		if r.Header.Get("Authorization") != "" {
			authed.Add(1)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	wrong := tlscert.PinPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32))

	n := Node{Name: "box", BaseURL: srv.URL, Token: "secret-token", Pin: wrong}
	if _, err := fetchQueue(context.Background(), n); err == nil {
		t.Fatal("a node with the wrong pin was reached")
	}
	if reqs.Load() != 0 || authed.Load() != 0 {
		t.Fatalf("the server saw %d requests, %d with the token", reqs.Load(), authed.Load())
	}

	// Control: the right pin does reach the server, with the token, so the
	// assertions above can fail.
	n.Pin = tlscert.Pin(srv.Certificate())
	if _, err := fetchQueue(context.Background(), n); err != nil {
		t.Fatalf("the right pin was refused: %v", err)
	}
	if reqs.Load() != 1 || authed.Load() != 1 {
		t.Fatalf("right pin: %d requests, %d with the token", reqs.Load(), authed.Load())
	}
}
