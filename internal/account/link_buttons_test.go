package account

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var linkFormRe = regexp.MustCompile(`<form method="post" action="(/auth/link/[a-z]+)"><input type="hidden" name="csrf" value="([^"]+)"><button>([^<]+)</button></form>`)

func TestAccountPageListsLinkedAndOffersTheRest(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	body := e.do(call{method: "GET", path: "/account", cookies: []*http.Cookie{u.cookie}}).Body.String()

	forms := linkFormRe.FindAllStringSubmatch(body, -1)
	got := map[string]string{}
	for _, f := range forms {
		if f[2] != u.csrf {
			t.Errorf("%s form carries csrf %q, want the session token", f[1], f[2])
		}
		got[f[1]] = html.UnescapeString(f[3])
	}
	want := map[string]string{"/auth/link/github": "Link GitHub", "/auth/link/apple": "Link Apple"}
	if len(got) != len(want) {
		t.Fatalf("link forms %v, want %v", got, want)
	}
	for action, label := range want {
		if got[action] != label {
			t.Errorf("form %s labeled %q, want %q", action, got[action], label)
		}
	}
	if !strings.Contains(body, "Linked: Google") {
		t.Error("the linked provider is not listed as linked")
	}
	if strings.Contains(body, "Link Google") || strings.Contains(body, "/auth/link/google") {
		t.Error("a linked provider still has a link button")
	}
}

func TestAccountPageHasNoLinkSectionWhenEverythingIsLinked(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	for _, p := range []struct {
		name string
		who  person
	}{{ProviderGitHub, person{sub: "4242", email: "ada@users.example.org"}}, {ProviderApple, person{sub: "a77", email: "ada@icloud.example.org"}}} {
		a := e.begin(p.name, e.do(call{method: "POST", path: "/auth/link/" + p.name, as: u}), p.who)
		if e.finish(a); a.result.Code != http.StatusSeeOther {
			t.Fatalf("link %s: %d %s", p.name, a.result.Code, a.result.Body)
		}
	}
	body := e.do(call{method: "GET", path: "/account", cookies: []*http.Cookie{u.cookie}}).Body.String()
	for _, label := range []string{"Linked: Google", "Linked: GitHub", "Linked: Apple"} {
		if !strings.Contains(body, label) {
			t.Errorf("page lacks %q", label)
		}
	}
	if strings.Contains(body, "/auth/link/") || strings.Contains(body, "Add another way") {
		t.Error("page still offers linking with every provider linked")
	}
}

// The test posts the form the page actually rendered, the way a browser does:
// same-origin carries its real Origin; null and foreign origins are refused.
func TestRenderedLinkFormOriginIsStrict(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	body := e.do(call{method: "GET", path: "/account", cookies: []*http.Cookie{u.cookie}}).Body.String()
	m := linkFormRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no link form on the account page")
	}
	post := func(origin string) *http.Response {
		return e.do(call{method: "POST", path: m[1], cookies: []*http.Cookie{u.cookie}, noCSRF: true,
			form: url.Values{"csrf": {m[2]}}, header: map[string]string{"Origin": origin, "Sec-Fetch-Site": "same-origin"}}).Result()
	}
	for _, origin := range []string{"null", "https://evil.example", "http://" + strings.TrimPrefix(testOrigin, "https://")} {
		if r := post(origin); r.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: %d, want 403", origin, r.StatusCode)
		}
	}
	r := post(testOrigin)
	if r.StatusCode != http.StatusFound && r.StatusCode != http.StatusSeeOther {
		t.Fatalf("same-origin link post: %d, want a redirect to the provider", r.StatusCode)
	}
}
