package teamclient

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// The signing client declares the SHA-256 the signature covers, so a server
// can verify before it reads the body; a bodyless request declares the hash
// of an empty body.
func TestSignedRequestsDeclareTheBodyDigest(t *testing.T) {
	var got []http.Header
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, bodies = append(got, r.Header.Clone()), append(bodies, b)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	dev, err := teamkeys.GenerateDevice()
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(srv.URL, dev)
	c.Now = time.Now
	for _, body := range [][]byte{[]byte(`{"a":1}`), nil} {
		if _, err := c.Do(context.Background(), "POST", "/v1/x", body); err != nil {
			t.Fatal(err)
		}
	}
	for i, h := range got {
		sum := sha256.Sum256(bodies[i])
		if want := base64.StdEncoding.EncodeToString(sum[:]); h.Get(headerBodyDigest) != want {
			t.Errorf("request %d: %s = %q, want %q", i, headerBodyDigest, h.Get(headerBodyDigest), want)
		}
	}
}
