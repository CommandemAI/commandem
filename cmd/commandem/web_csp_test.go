package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The served web client carries the full policy from
// docs/design-web-client.md section 4.4, with no unsafe-inline.
const wantWebCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'self'"

func TestWebClientContentSecurityPolicy(t *testing.T) {
	roleFixture(t, "")
	server := newTestWebServer(t)
	for _, c := range []struct{ path, token string }{
		{"/", ""}, {"/app.js", ""}, {"/api/status", ""}, {"/api/health", "test-web-token"},
	} {
		w := webReq(t, server, http.MethodGet, c.path, c.token, "")
		if got := w.Header().Get("Content-Security-Policy"); got != wantWebCSP {
			t.Errorf("%s: CSP = %q, want %q", c.path, got, wantWebCSP)
		}
		if strings.Contains(w.Header().Get("Content-Security-Policy"), "unsafe-") {
			t.Errorf("%s: policy must not contain unsafe-*", c.path)
		}
	}
}

// The policy is only safe to hold while the shell stays free of inline code.
// Fail here, not in a user's browser, if someone adds an inline script, an
// inline style, or an event-handler attribute to the served HTML.
func TestWebClientShellHasNoInlineCode(t *testing.T) {
	html := webDashboardHTML
	if regexp.MustCompile(`(?i)<script(\s[^>]*)?>\s*[^<\s]`).MatchString(html) {
		t.Error("inline <script> body in the web shell")
	}
	if regexp.MustCompile(`(?i)<style\b`).MatchString(html) {
		t.Error("inline <style> in the web shell")
	}
	if regexp.MustCompile(`(?i)\sstyle\s*=`).MatchString(html) {
		t.Error("style attribute in the web shell")
	}
	if regexp.MustCompile(`(?i)\son[a-z]+\s*=`).MatchString(html) {
		t.Error("event-handler attribute in the web shell")
	}
}
