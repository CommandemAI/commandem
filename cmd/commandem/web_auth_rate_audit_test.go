package main

import (
	"net/http"
	"testing"
)

func TestAuditWebFailedAuthenticationIsRateLimited(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.Rate = 2 })
	for i := 0; i < 3; i++ {
		w := webReq(t, s, http.MethodGet, "/api/projects", "wrong-token", "")
		want := http.StatusUnauthorized
		if i == 2 {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Errorf("failed auth attempt %d: status=%d want=%d", i+1, w.Code, want)
		}
	}
}
