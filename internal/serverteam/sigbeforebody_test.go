package serverteam

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// countingBody serves an endless-looking body and records how much of it
// the server consumed.
type countingBody struct {
	left int64
	read int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > c.left {
		n = c.left
	}
	for i := int64(0); i < n; i++ {
		p[i] = 'x'
	}
	c.left -= n
	c.read += n
	return int(n), nil
}

func (c *countingBody) Close() error { return nil }

// A request that declares its body digest and names a KNOWN device with a
// forged signature is refused 401 before any of its body is read, whatever
// the body size: not consumed, and not a 413.
func TestForgedSignatureWithDigestForKnownDeviceIsRefusedBeforeBodyIsRead(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	dev := e.enrollDevice(admin)
	path := "/v1/workspaces/aaaaaaaaaaaaaaaa/root" // route cap is 4 KiB
	huge := []byte(strings.Repeat("x", 1<<20))
	good, err := dev.SignRequest(testOrigin, "PUT", path, huge, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := SignedBodyHeaders(good, huge)
	h[headerSignature] = base64.StdEncoding.EncodeToString(make([]byte, 64)) // forged
	body := &countingBody{left: 1 << 20}
	r := httptest.NewRequest("PUT", path, body)
	for k, v := range h {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.srv.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("forged signature with digest, known device, 1 MiB body: %d %s, want 401", w.Code, w.Body)
	}
	if body.read != 0 {
		t.Fatalf("server read %d body bytes before refusing a forged signature", body.read)
	}
}

// A body that does not match the digest the signature covered is refused
// (401) although the signature itself verified. The route is reachable by
// this device: the same root pin again is a 204, a different one a 409, so
// anything but 401 means the mismatch got through to the handler.
func TestBodyNotMatchingSignedDigestIsRefused(t *testing.T) {
	m, ts := newC2World(t)
	e, od := m.e, ts.owner
	path := wsPath(ts, "/root")
	other, _ := teamkeys.GenerateRoot()
	same, _ := json.Marshal(map[string]any{"root_pub": ts.root.Public()})
	diff, _ := json.Marshal(map[string]any{"root_pub": other.Public()})
	if w := e.signed(od, "PUT", path, string(same)); w.Code != http.StatusNoContent {
		t.Fatalf("control, matching digest: %d %s, want 204", w.Code, w.Body)
	}
	sig, err := od.SignRequest(testOrigin, "PUT", path, same, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	w := e.do(call{method: "PUT", path: path, body: string(diff), header: SignedBodyHeaders(sig, same)})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("signed digest of one body, a different body sent: %d %s, want 401", w.Code, w.Body)
	}
}

// Legacy clients send no digest header. A valid legacy signed request keeps
// working, and an oversize legacy body is still a 413 (the old order: capped
// read, then verify).
func TestLegacySignedRequestWithoutDigestHeader(t *testing.T) {
	m, ts := newC2World(t)
	e, od := m.e, ts.owner
	path := wsPath(ts, "/root")
	same, _ := json.Marshal(map[string]any{"root_pub": ts.root.Public()})
	sig, err := od.SignRequest(testOrigin, "PUT", path, same, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if w := e.do(call{method: "PUT", path: path, body: string(same), header: SignedRequestHeaders(sig)}); w.Code != http.StatusNoContent {
		t.Fatalf("legacy valid signed request: %d %s, want 204", w.Code, w.Body)
	}
	huge := strings.Repeat("x", 1<<20)
	sig, _ = od.SignRequest(testOrigin, "PUT", path, []byte(huge), e.clock.Now())
	if w := e.do(call{method: "PUT", path: path, body: huge, header: SignedRequestHeaders(sig)}); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("legacy oversize body: %d, want 413", w.Code)
	}
	// A legacy request whose body was altered still fails the signature.
	sig, _ = od.SignRequest(testOrigin, "PUT", path, same, e.clock.Now())
	if w := e.do(call{method: "PUT", path: path, body: string(same) + " ", header: SignedRequestHeaders(sig)}); w.Code != http.StatusUnauthorized {
		t.Fatalf("legacy altered body: %d, want 401", w.Code)
	}
}
