package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func auditFrameHeaders(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("missing framing guard: X-Frame-Options=%q", got)
	}
	if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
		t.Errorf("missing ancestor guard: CSP=%q", got)
	}
}

func TestAuditWebPublicAndErrorResponsesRejectFrames(t *testing.T) {
	roleFixture(t, "")
	server := newTestWebServer(t)
	for _, c := range []struct {
		path, token string
		status      int
	}{
		{"/", "", http.StatusOK}, {"/healthz", "", http.StatusNoContent},
		{"/api/status", "", http.StatusUnauthorized}, {"/api/health", "test-web-token", http.StatusOK},
	} {
		t.Run(c.path+c.token, func(t *testing.T) {
			w := webReq(t, server, http.MethodGet, c.path, c.token, "")
			if w.Code != c.status {
				t.Fatalf("route treatment: status=%d want=%d", w.Code, c.status)
			}
			auditFrameHeaders(t, w)
		})
	}
}

func TestAuditControlPublicAndErrorResponsesRejectFrames(t *testing.T) {
	server, _ := newTestServer(t)
	for _, c := range []struct {
		path, token string
		status      int
	}{
		{"/healthz", "", http.StatusNoContent}, {"/v1/verbs", "", http.StatusUnauthorized},
		{"/v1/verbs", "secret-token", http.StatusOK},
	} {
		t.Run(c.path+c.token, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, c.path, nil)
			if c.token != "" {
				r.Header.Set("Authorization", "Bearer "+c.token)
			}
			w := httptest.NewRecorder()
			server.ServeHTTP(w, r)
			if w.Code != c.status {
				t.Fatalf("route treatment: status=%d want=%d", w.Code, c.status)
			}
			auditFrameHeaders(t, w)
		})
	}
}
