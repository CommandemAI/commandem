package workflowingress

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestIngressReplayAndRouting(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	dir := filepath.Join(t.TempDir(), "state")
	config := Config{Dir: dir, Source: "website", Project: "fixture-project",
		Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32)}
	h, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	const event = `{"schema_version":1,"id":"one","source":"website","type":"feedback","payload":{"message":"private fixture"}}`
	request := func(h http.Handler, body string, signed bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if signed {
			mac := hmac.New(sha256.New, config.Secret)
			io.WriteString(mac, body)
			r.Header.Set("X-Commandem-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		body   string
		signed bool
		status int
	}{
		{event, false, 401},
		{strings.Replace(event, "website", "foreign", 1), true, 403},
		{strings.Replace(event, `"type":`, `"project":"other","type":`, 1), true, 400},
		{event + "{}", true, 400},
		{event + strings.Repeat(" ", 33000), true, 413},
	} {
		if w := request(h, tc.body, tc.signed); w.Code != tc.status {
			t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body)
		}
	}
	var replies [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i := range replies {
		wg.Go(func() { replies[i] = request(h, event, true) })
	}
	wg.Wait()
	first := replies[0]
	for _, reply := range replies {
		if reply.Code != 202 || reply.Body.String() != first.Body.String() {
			t.Fatalf("concurrent delivery diverged: %d %s", reply.Code, reply.Body)
		}
	}
	if strings.Contains(first.Body.String(), "private fixture") || strings.Contains(first.Body.String(), config.Project) {
		t.Fatalf("receipt exposes private data: %s", first.Body)
	}
	reopened, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if replay := request(reopened, event, true); replay.Body.String() != first.Body.String() {
		t.Fatal("restart did not preserve the original receipt")
	}
	if changed := request(reopened, strings.Replace(event, "private", "changed", 1), true); changed.Code != 409 {
		t.Fatalf("changed event status = %d", changed.Code)
	}
}
