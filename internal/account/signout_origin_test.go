package account

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A browser posting the account page's sign-out form sends Origin: null
// because every page carries Referrer-Policy: no-referrer (Fetch standard,
// "append a request Origin header"). Reproduces the 2026-11-27 rehearsal: after
// an Apple form_post sign-in, sign out was refused with 403.
func TestSignOutFormWithNullOriginAfterAppleSignIn(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderApple, ada)

	page := e.do(call{method: "GET", path: "/account", as: u})
	if page.Code != http.StatusOK || page.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("account page: %d, referrer policy %q", page.Code, page.Header().Get("Referrer-Policy"))
	}
	form := url.Values{"csrf": {u.csrf}}
	browser := map[string]string{"Origin": "null", "Sec-Fetch-Site": "same-origin"}

	// Origin null with a wrong token stays refused.
	bad := e.do(call{method: "POST", path: "/auth/logout", as: u, noCSRF: true, form: url.Values{"csrf": {"wrong"}}, header: browser})
	if bad.Code != http.StatusForbidden {
		t.Fatalf("null origin with wrong token: %d", bad.Code)
	}
	// Origin null from a cross-site context stays refused even with the token.
	cross := e.do(call{method: "POST", path: "/auth/logout", as: u, noCSRF: true, form: form,
		header: map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}})
	if cross.Code != http.StatusForbidden {
		t.Fatalf("null origin cross-site: %d", cross.Code)
	}
	// The legitimate form post signs out.
	ok := e.do(call{method: "POST", path: "/auth/logout", as: u, noCSRF: true, form: form, header: browser})
	if ok.Code != http.StatusSeeOther && ok.Code != http.StatusNoContent {
		t.Fatalf("same-site sign out with Origin null: %d %s", ok.Code, ok.Body)
	}
	if _, code := e.me(u); code != http.StatusUnauthorized {
		t.Fatalf("session survived sign out: %d", code)
	}
}

func TestCrossOriginRefusalNamesOriginsAndIsAudited(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	w := e.do(call{method: "POST", path: "/auth/logout", as: u, header: map[string]string{"Origin": "https://evil.example/path?secret=1"}})
	body := w.Body.String()
	if w.Code != http.StatusForbidden || !strings.Contains(body, "https://evil.example") ||
		!strings.Contains(body, testOrigin) || strings.Contains(body, "secret") {
		t.Fatalf("refusal text: %d %q", w.Code, body)
	}
	data := allState(t, e)
	if !strings.Contains(data, "csrf.refused") || !strings.Contains(data, "https://evil.example") {
		t.Fatalf("audit lacks the refusal: %q", data)
	}
}
