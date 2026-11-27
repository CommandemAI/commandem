package account

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestReferrerPolicyIsSameOrigin(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderApple, ada)
	for _, c := range []call{
		{method: "GET", path: "/account", as: u},
		{method: "GET", path: "/auth/login/google"},
		{method: "GET", path: "/"},
	} {
		if got := e.do(c).Header().Get("Referrer-Policy"); got != "same-origin" {
			t.Fatalf("%s: Referrer-Policy %q", c.path, got)
		}
	}
}

// Under Referrer-Policy same-origin a browser's form POST carries the real
// Origin. After an Apple form_post sign-in, sign out passes; null and foreign
// origins are refused even with a valid token.
func TestSignOutOriginStrictAfterAppleSignIn(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderApple, ada)
	form := url.Values{"csrf": {u.csrf}}
	post := func(origin string) *http.Response {
		h := map[string]string{"Sec-Fetch-Site": "same-origin"}
		if origin != "-" {
			h["Origin"] = origin
		}
		return e.do(call{method: "POST", path: "/auth/logout", as: u, noCSRF: true, form: form, header: h}).Result()
	}
	for _, origin := range []string{"null", "https://evil.example"} {
		if r := post(origin); r.StatusCode != http.StatusForbidden {
			t.Fatalf("Origin %s: %d", origin, r.StatusCode)
		}
	}
	if r := post(testOrigin); r.StatusCode != http.StatusSeeOther && r.StatusCode != http.StatusNoContent {
		t.Fatalf("same-origin sign out: %d", r.StatusCode)
	}
	if _, code := e.me(u); code != http.StatusUnauthorized {
		t.Fatalf("session survived sign out: %d", code)
	}
}

func TestCrossOriginRefusalNamesOriginsAndIsAudited(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	for origin, want := range map[string]string{"https://evil.example/path?secret=1": "https://evil.example", "null": "received Origin null"} {
		w := e.do(call{method: "POST", path: "/auth/logout", as: u, header: map[string]string{"Origin": origin}})
		body := w.Body.String()
		if w.Code != http.StatusForbidden || !strings.Contains(body, want) || !strings.Contains(body, "expected "+testOrigin) || strings.Contains(body, "secret") {
			t.Fatalf("refusal text for %s: %d %q", origin, w.Code, body)
		}
	}
	data := allState(t, e)
	if !strings.Contains(data, "csrf.refused") || !strings.Contains(data, "https://evil.example") {
		t.Fatalf("audit lacks the refusal: %q", data)
	}
}

func TestAppConfirmOriginStrict(t *testing.T) {
	e := newEnv(t, teamsOn)
	link := "/auth/login/google?" + url.Values{"app_challenge": {s256(randomToken())}, "app_state": {"app-state-0123456789"}}.Encode()
	a := e.begin(ProviderGoogle, e.do(call{method: "GET", path: link}), ada)
	e.finish(a)
	csrf, cookie, page := e.confirmPage(t, a)
	if got := page.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("confirm page Referrer-Policy %q", got)
	}
	for _, origin := range []string{"null", "https://evil.example"} {
		w := e.clickConfirm(csrf, cookie, map[string]string{"Origin": origin})
		if w.Code != http.StatusForbidden || e.srv.appCodes.size() != 0 {
			t.Fatalf("Origin %s: %d", origin, w.Code)
		}
	}
	if w := e.clickConfirm(csrf, cookie, nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "commandem:") {
		t.Fatalf("same-origin click: %d %q", w.Code, w.Header().Get("Location"))
	}
}
