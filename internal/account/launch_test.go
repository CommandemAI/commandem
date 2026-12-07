package account

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
)

var (
	ada   = person{sub: "g-ada", email: "ada@example.org"}
	grace = person{sub: "g-grace", email: "grace@example.org"}
)

func accountFiles(t *testing.T, e *env) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(e.cfg.DataDir, "accounts", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func allState(t *testing.T, e *env) string {
	t.Helper()
	var all strings.Builder
	filepath.Walk(e.cfg.DataDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			data, _ := os.ReadFile(path)
			all.Write(data)
		}
		return nil
	})
	return all.String()
}

func TestSignInCreatesOneAccountPerProviderIdentity(t *testing.T) {
	e := newEnv(t)
	for provider, who := range map[string]person{
		ProviderGoogle: ada,
		ProviderGitHub: {sub: "4242", email: "hub@example.org"},
		ProviderApple:  {sub: "001234.abc", email: "x7k2@privaterelay.appleid.com"},
	} {
		u := e.signIn(provider, who)
		me, _ := e.me(u)
		if me.Account.Email != who.email || len(me.Account.Identities) != 1 || me.Account.Identities[0].Provider != provider || me.Session.Kind != "web" {
			t.Fatalf("%s: me = %+v", provider, me)
		}
		if again := e.signIn(provider, who); again.id != u.id {
			t.Fatalf("%s: a second sign-in made a second account", provider)
		}
		if c := u.cookie; !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || !strings.HasPrefix(c.Name, "__Host-") || c.Path != "/" || c.Domain != "" {
			t.Fatalf("%s: session cookie is not locked down: %+v", provider, c)
		}
	}
	if n := len(accountFiles(t, e)); n != 3 {
		t.Fatalf("want 3 accounts, have %d", n)
	}
}

// The launch slice promises to store the account id, verified emails, the
// provider's id, times and session hashes, and nothing else.
func TestStoredFieldsAreExactlyWhatTheNoticeSays(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGitHub, person{sub: "4242", email: "hub@example.org"})
	e.signIn(ProviderApple, person{sub: "001234.abc", email: "relay@privaterelay.appleid.com"})
	for _, file := range accountFiles(t, e) {
		info, _ := os.Stat(file)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s is mode %04o", file, info.Mode().Perm())
		}
		var raw map[string]json.RawMessage
		data, _ := os.ReadFile(file)
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		keys := []string{}
		for k := range raw {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if got := strings.Join(keys, ","); got != "created,emails,id,identities,schema_version,sessions" {
			t.Fatalf("account file holds %s", got)
		}
	}
	state := allState(t, e)
	for _, private := range []string{"A Real", "someone", "192.0.2.1", u.cookie.Value, "firstName"} {
		if strings.Contains(state, private) {
			t.Fatalf("stored state contains %q", private)
		}
	}
	if strings.Contains(e.log.String(), "example.org") {
		t.Fatalf("the server log names an email: %s", e.log)
	}
}

// Sub binding: an email can be handed to someone else at the provider; the
// subject cannot. A second subject asserting a known email gets no account
// and no way into the first one.
func TestSecondSubjectWithKnownEmailIsRefused(t *testing.T) {
	e := newEnv(t)
	first := e.signIn(ProviderGoogle, ada)
	refused(t, e.try(ProviderGoogle, person{sub: "g-impostor", email: ada.email}), "already uses this email")
	refused(t, e.try(ProviderGitHub, person{sub: "77", email: ada.email}), "then link GitHub")
	if len(accountFiles(t, e)) != 1 {
		t.Fatal("the refused sign-ins created an account")
	}
	if me, code := e.me(first); code != http.StatusOK || len(me.Account.Identities) != 1 {
		t.Fatalf("the first account changed: %d %+v", code, me)
	}
}

func TestEmailChangeAtProviderFollowsTheSubject(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	e.signIn(ProviderGoogle, grace)
	moved := e.signIn(ProviderGoogle, person{sub: ada.sub, email: "ada@new.example.org"})
	if me, _ := e.me(moved); moved.id != u.id || me.Account.Email != "ada@new.example.org" || len(me.Account.Emails) != 1 {
		t.Fatalf("email did not follow the subject: %+v", me)
	}
	// The old address is free again, and an address someone else holds is
	// never taken over.
	e.signIn(ProviderGoogle, person{sub: "g-new", email: ada.email})
	taken := e.signIn(ProviderGoogle, person{sub: ada.sub, email: grace.email})
	if me, _ := e.me(taken); taken.id != u.id || me.Account.Email != "ada@new.example.org" {
		t.Fatalf("a held address was taken over: %+v", me)
	}
}

func TestUnverifiedOrUnusableEmailIsRefused(t *testing.T) {
	e := newEnv(t)
	refused(t, e.try(ProviderGoogle, person{sub: "g1", email: "typed@example.org", unverified: true}), "")
	refused(t, e.try(ProviderApple, person{sub: "a1", email: "typed@example.org", unverified: true}), "")
	refused(t, e.try(ProviderGitHub, person{sub: "5", email: "typed@example.org", unverified: true}), "")
	// A verified address that is not the primary one does not count.
	e.github.emails = []githubEmail{{"side@example.org", false, true}, {"main@example.org", true, false}}
	refused(t, e.try(ProviderGitHub, person{sub: "6", email: "ignored@example.org"}), "")
	e.github.emails = []githubEmail{}
	refused(t, e.try(ProviderGitHub, person{sub: "7", email: "ignored@example.org"}), "")
	e.github.emails = nil
	refused(t, e.try(ProviderGitHub, person{sub: "0", email: "zero@example.org"}), "")
	// Non-ASCII: the Kelvin sign lowercases to "k", the dotted capital I to "i".
	for _, email := range []string{"miKe@example.org", "admİn@example.org", "ada@exämple.org", "not-an-email", ""} {
		refused(t, e.try(ProviderGoogle, person{sub: "g-" + email, email: email}), "")
	}
	if len(accountFiles(t, e)) != 0 {
		t.Fatal("a refused sign-in created an account")
	}
}

func TestCallbackChecks(t *testing.T) {
	e := newEnv(t)
	start := func(provider string) *attempt {
		return e.begin(provider, e.do(call{method: "GET", path: "/auth/login/" + provider}), ada)
	}
	get := func(a *attempt, provider, state string, cookies ...*http.Cookie) {
		t.Helper()
		a.result = e.do(call{method: "GET", path: "/auth/callback/" + provider + "?" + url.Values{"code": {a.code}, "state": {state}}.Encode(), cookies: cookies})
		refused(t, a, "sign-in failed; start again")
	}

	a := start(ProviderGoogle)
	get(a, ProviderGoogle, "wrong-state", a.login)
	a = start(ProviderGoogle)
	get(a, ProviderGoogle, a.query.Get("state")) // no cookie: another browser
	a = start(ProviderGoogle)
	other := start(ProviderGoogle)
	get(a, ProviderGoogle, a.query.Get("state"), other.login)
	// A Google sign-in cannot finish at the GitHub callback.
	// (GitHub would honor the code and verifier here, so only the provider
	// named in the sealed state stops it.)
	a = start(ProviderGoogle)
	e.github.mu.Lock()
	e.github.codes[a.code] = pendingCode{a.query.Get("code_challenge"), "", person{sub: "31337", email: "crossed@example.org"}}
	e.github.mu.Unlock()
	get(a, ProviderGitHub, a.query.Get("state"), a.login)
	// A tampered cookie does not open.
	a = start(ProviderGoogle)
	bad := *a.login
	bad.Value = bad.Value[:len(bad.Value)-2] + "AA"
	get(a, ProviderGoogle, a.query.Get("state"), &bad)
	// Expired.
	a = start(ProviderGoogle)
	e.clock.Advance(loginTTL + time.Second)
	get(a, ProviderGoogle, a.query.Get("state"), a.login)

	// Replay: a completed callback cannot be played again, even with a
	// fresh code for the same pending sign-in.
	done := start(ProviderGoogle)
	if e.finish(done); done.result.Code != http.StatusSeeOther {
		t.Fatalf("sign-in: %d %s", done.result.Code, done.result.Body)
	}
	done.code = e.google.authorize(done.query.Get("code_challenge"), done.query.Get("nonce"), ada)
	e.finish(done)
	refused(t, done, "")
	if !strings.Contains(e.log.String(), "replay") {
		t.Fatalf("the replay was refused for another reason: %s", e.log)
	}

	// ID token checks come from the team mode verifier; prove they are wired.
	for name, mutate := range map[string]func(map[string]any){
		"nonce":    func(c map[string]any) { c["nonce"] = "another" },
		"audience": func(c map[string]any) { c["aud"] = "another-client" },
		"issuer":   func(c map[string]any) { c["iss"] = "https://evil.example" },
		"expiry":   func(c map[string]any) { c["exp"] = e.clock.Now().Add(-time.Hour).Unix() },
		"subject":  func(c map[string]any) { c["sub"] = "" },
	} {
		e.google.set(func() { e.google.mutate = mutate })
		refused(t, e.try(ProviderGoogle, grace), "")
		if e.srv.accounts.byEmail(grace.email) != nil {
			t.Fatalf("a token with a wrong %s created an account", name)
		}
	}
	e.google.set(func() { e.google.mutate = nil })
}

func TestAppleReturnsByCrossSitePost(t *testing.T) {
	e := newEnv(t)
	who := person{sub: "001234.abc", email: "x7k2@privaterelay.appleid.com"}
	start := e.do(call{method: "GET", path: "/auth/login/apple"})
	a := e.begin(ProviderApple, start, who)
	if a.query.Get("response_mode") != "form_post" || a.query.Get("scope") != "openid email" {
		t.Fatalf("Apple request: %v", a.query)
	}
	// The pending-state cookie must ride along with Apple's cross-site
	// POST, so it alone is SameSite=None. The Google one stays Lax.
	if a.login.SameSite != http.SameSiteNoneMode || !a.login.Secure || !a.login.HttpOnly {
		t.Fatalf("Apple login cookie: %+v", a.login)
	}
	if g := e.begin(ProviderGoogle, e.do(call{method: "GET", path: "/auth/login/google"}), ada); g.login.SameSite != http.SameSiteLaxMode {
		t.Fatalf("Google login cookie: %+v", g.login)
	}
	// A GET to Apple's callback is refused, and so is a POST whose state is
	// only in the query string.
	answer := url.Values{"code": {a.code}, "state": {a.query.Get("state")}}
	a.result = e.do(call{method: "GET", path: "/auth/callback/apple?" + answer.Encode(), cookies: []*http.Cookie{a.login}})
	refused(t, a, "")
	a = e.begin(ProviderApple, e.do(call{method: "GET", path: "/auth/login/apple"}), who)
	a.result = e.do(call{method: "POST", path: "/auth/callback/apple?" + url.Values{"code": {a.code}, "state": {a.query.Get("state")}}.Encode(),
		form: url.Values{}, cookies: []*http.Cookie{a.login}})
	refused(t, a, "")
	// A forged post without this browser's cookie is refused.
	a = e.begin(ProviderApple, e.do(call{method: "GET", path: "/auth/login/apple"}), who)
	a.result = e.do(call{method: "POST", path: "/auth/callback/apple", form: url.Values{"code": {a.code}, "state": {a.query.Get("state")}}})
	refused(t, a, "")
	// And a POST to a provider that returns by GET is refused.
	g := e.begin(ProviderGoogle, e.do(call{method: "GET", path: "/auth/login/google"}), ada)
	g.result = e.do(call{method: "POST", path: "/auth/callback/google", form: url.Values{"code": {g.code}, "state": {g.query.Get("state")}}, cookies: []*http.Cookie{g.login}})
	refused(t, g, "")

	u := e.signIn(ProviderApple, who)
	if me, _ := e.me(u); me.Account.Email != who.email {
		t.Fatalf("private relay address was not stored as the verified email: %+v", me)
	}
}

func TestLinkAddsAProviderOnlyFromASignedInSession(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	hub := person{sub: "4242", email: "ada@users.example.org"}

	// Starting a link is a state change: another site must not be able to
	// attach its own provider account to this person's.
	if w := e.do(call{method: "POST", path: "/auth/link/github", as: u, noCSRF: true}); w.Code != http.StatusForbidden {
		t.Fatalf("link without the CSRF token: %d", w.Code)
	}
	if w := e.do(call{method: "POST", path: "/auth/link/github", as: u, header: map[string]string{"Origin": "https://evil.example"}}); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin link: %d", w.Code)
	}
	if w := e.do(call{method: "GET", path: "/auth/link/github", as: u}); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("link by GET: %d", w.Code)
	}
	if w := e.do(call{method: "POST", path: "/auth/link/github"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("link signed out: %d", w.Code)
	}

	// The plain HTML form carries the token as a field.
	a := e.begin(ProviderGitHub, e.do(call{method: "POST", path: "/auth/link/github", form: url.Values{"csrf": {u.csrf}},
		cookies: []*http.Cookie{u.cookie}, header: map[string]string{"Origin": testOrigin}}), hub)
	if e.finish(a); a.result.Code != http.StatusSeeOther || a.result.Header().Get("Location") != "/account" {
		t.Fatalf("link: %d %s", a.result.Code, a.result.Body)
	}
	me, _ := e.me(u)
	if len(me.Account.Identities) != 2 || len(me.Account.Emails) != 2 || me.Account.Email != ada.email {
		t.Fatalf("after link: %+v", me)
	}
	if viaHub := e.signIn(ProviderGitHub, hub); viaHub.id != u.id {
		t.Fatal("signing in with the linked provider reached another account")
	}

	// An identity that already belongs to someone cannot be linked away.
	other := e.signIn(ProviderGoogle, grace)
	a = e.begin(ProviderGitHub, e.do(call{method: "POST", path: "/auth/link/github", as: other}), hub)
	e.finish(a)
	refused(t, a, "already belongs to another Commandem account")
	// Nor can a new identity bring an email someone else holds.
	a = e.begin(ProviderGitHub, e.do(call{method: "POST", path: "/auth/link/github", as: other}), person{sub: "99", email: ada.email})
	e.finish(a)
	refused(t, a, "belongs to another Commandem account")
	if me, _ := e.me(other); len(me.Account.Identities) != 1 {
		t.Fatalf("refused link changed the account: %+v", me)
	}

	// Signing out cancels a link in flight.
	a = e.begin(ProviderApple, e.do(call{method: "POST", path: "/auth/link/apple", as: other}), person{sub: "a9", email: "g@privaterelay.appleid.com"})
	if w := e.do(call{method: "POST", path: "/auth/logout", as: other}); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", w.Code)
	}
	e.finish(a)
	refused(t, a, "")
	if acct := e.srv.accounts.get(other.id); len(acct.Identities) != 1 {
		t.Fatal("a link finished after its session ended")
	}
}

func TestSignOutEndsTheSessionOnTheServer(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	second := e.signIn(ProviderGoogle, ada)
	if w := e.do(call{method: "POST", path: "/auth/logout", as: u, noCSRF: true}); w.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF: %d", w.Code)
	}
	if w := e.do(call{method: "POST", path: "/auth/logout", as: u}); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", w.Code)
	}
	// The cookie value is still in the attacker's hands; the server refuses it.
	if _, code := e.me(u); code != http.StatusUnauthorized {
		t.Fatalf("a signed-out cookie still works: %d", code)
	}
	if _, code := e.me(second); code != http.StatusOK {
		t.Fatalf("signing out one browser ended another: %d", code)
	}
	e.restart()
	if _, code := e.me(u); code != http.StatusUnauthorized {
		t.Fatalf("a signed-out cookie works after a restart: %d", code)
	}
	if _, code := e.me(second); code != http.StatusOK {
		t.Fatalf("a session did not survive a restart: %d", code)
	}
	e.clock.Advance(defaultSessionTTL + time.Second)
	if _, code := e.me(second); code != http.StatusUnauthorized {
		t.Fatalf("an expired session still works: %d", code)
	}
}

func TestDeleteRemovesEverything(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	second := e.signIn(ProviderGoogle, ada)
	keep := e.signIn(ProviderGoogle, grace)
	for _, c := range []call{
		{method: "POST", path: "/v1/account/delete", body: `{"confirm":"delete"}`, as: u, noCSRF: true},
		{method: "POST", path: "/v1/account/delete", body: `{"confirm":"yes"}`, as: u},
		{method: "POST", path: "/v1/account/delete", body: `{}`, as: u},
		{method: "POST", path: "/v1/account/delete", form: url.Values{"csrf": {u.csrf}}, cookies: []*http.Cookie{u.cookie}},
		{method: "POST", path: "/v1/account/delete", form: url.Values{"confirm": {"delete"}, "csrf": {keep.csrf}}, cookies: []*http.Cookie{u.cookie}},
	} {
		if w := e.do(c); w.Code != http.StatusForbidden && w.Code != http.StatusBadRequest {
			t.Fatalf("unconfirmed delete: %d", w.Code)
		}
	}
	if len(accountFiles(t, e)) != 2 {
		t.Fatal("an unconfirmed delete removed an account")
	}
	w := e.do(call{method: "POST", path: "/v1/account/delete", form: url.Values{"confirm": {"delete"}, "csrf": {u.csrf}}, cookies: []*http.Cookie{u.cookie}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?deleted=1" {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	landed := e.do(call{method: "GET", path: "/?deleted=1"})
	if !strings.Contains(landed.Body.String(), "Your Commandem account is deleted. Its sign-in links no longer work.") {
		t.Fatal("the page after delete does not say the account is deleted")
	}
	if strings.Contains(e.do(call{method: "GET", path: "/"}).Body.String(), "Your Commandem account is deleted.") {
		t.Fatal("the create page says an account was deleted when the flag is absent")
	}
	for _, old := range []*user{u, second} {
		if _, code := e.me(old); code != http.StatusUnauthorized {
			t.Fatalf("a deleted account's session works: %d", code)
		}
	}
	// Nothing that names the person is left: not in state, not in the audit log.
	if state := allState(t, e); strings.Contains(state, ada.email) || strings.Contains(state, ada.sub) {
		t.Fatalf("deleted account left traces: %s", state)
	}
	if state := allState(t, e); !strings.Contains(state, `"action":"account.delete"`) || !strings.Contains(state, u.id) {
		t.Fatal("the deletion is not in the audit log")
	}
	e.restart()
	if e.srv.accounts.count() != 1 {
		t.Fatal("the deleted account came back after a restart")
	}
	// The email is free: the same person can start again and gets a new id.
	if again := e.signIn(ProviderGoogle, ada); again.id == u.id {
		t.Fatal("a new account reused the deleted id")
	}
}

func appSignIn(t *testing.T, e *env, who person, verifier string) (*attempt, url.Values) {
	t.Helper()
	start := e.do(call{method: "GET", path: "/auth/login/google?" + url.Values{"app_challenge": {s256(verifier)}, "app_state": {"app-state-0123456789"}}.Encode()})
	a := e.begin(ProviderGoogle, start, who)
	e.finish(a)
	if findCookie(a.result, sessionCookie) != nil {
		t.Fatal("an app sign-in also signed the browser in")
	}
	// The person confirms on the account host before the app is called.
	w := e.confirmApp(t, a)
	back, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || err != nil || back.Scheme != "commandem" || back.Host != "account" || back.Path != "/callback" {
		t.Fatalf("app sign-in did not return to the app: %d %q", w.Code, w.Header().Get("Location"))
	}
	return a, back.Query()
}

var csrfField = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// confirmPage follows the redirect to the confirmation page and returns the
// page's form token and the cookie the click must carry.
func (e *env) confirmPage(t *testing.T, a *attempt) (string, *http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	if a.result.Code != http.StatusSeeOther || a.result.Header().Get("Location") != "/auth/app/confirm" {
		t.Fatalf("an app sign-in must stop at the confirmation page, got %d %q", a.result.Code, a.result.Header().Get("Location"))
	}
	cookie := findCookie(a.result, appConfirmCookie)
	if cookie == nil {
		t.Fatal("no confirmation cookie")
	}
	page := e.do(call{method: "GET", path: "/auth/app/confirm", cookies: []*http.Cookie{cookie}})
	m := csrfField.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || m == nil {
		t.Fatalf("confirmation page: %d %s", page.Code, page.Body)
	}
	return m[1], cookie, page
}

func (e *env) clickConfirm(csrf string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{"Origin": e.cfg.PublicURL, "Sec-Fetch-Site": "same-origin"}
	for k, v := range headers {
		h[k] = v
	}
	var cookies []*http.Cookie
	if cookie != nil {
		cookies = []*http.Cookie{cookie}
	}
	return e.do(call{method: "POST", path: "/auth/app/confirm", form: url.Values{"csrf": {csrf}}, cookies: cookies, header: h})
}

func (e *env) confirmApp(t *testing.T, a *attempt) *httptest.ResponseRecorder {
	t.Helper()
	csrf, cookie, _ := e.confirmPage(t, a)
	return e.clickConfirm(csrf, cookie, nil)
}

func TestAppSignInTradesACodeForABearerSession(t *testing.T) {
	e := newEnv(t)
	verifier := randomToken()
	_, back := appSignIn(t, e, ada, verifier)
	if back.Get("state") != "app-state-0123456789" || back.Get("code") == "" {
		t.Fatalf("app redirect: %v", back)
	}
	exchange := func(code, verifier string) (int, string) {
		body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": verifier})
		w := e.do(call{method: "POST", path: "/auth/app/token", body: string(body)})
		var out struct {
			Token   string      `json:"token"`
			Account accountView `json:"account"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code == http.StatusOK && out.Account.Email != ada.email {
			t.Fatalf("token response: %s", w.Body)
		}
		return w.Code, out.Token
	}
	// Another app that caught the redirect has the code but not the verifier.
	if code, _ := exchange(back.Get("code"), randomToken()); code != http.StatusBadRequest {
		t.Fatalf("wrong verifier: %d", code)
	}
	// A wrong guess burns the code.
	if code, _ := exchange(back.Get("code"), verifier); code != http.StatusBadRequest {
		t.Fatalf("code reuse after a failed try: %d", code)
	}
	_, back = appSignIn(t, e, ada, verifier)
	status, token := exchange(back.Get("code"), verifier)
	if status != http.StatusOK || token == "" {
		t.Fatalf("exchange: %d", status)
	}
	if code, _ := exchange(back.Get("code"), verifier); code != http.StatusBadRequest {
		t.Fatalf("code reuse: %d", code)
	}
	_, back = appSignIn(t, e, ada, verifier)
	e.clock.Advance(appCodeTTL + time.Second)
	if code, _ := exchange(back.Get("code"), verifier); code != http.StatusBadRequest {
		t.Fatalf("expired code: %d", code)
	}

	app := &user{bearer: token}
	me, code := e.me(app)
	if code != http.StatusOK || me.Session.Kind != "app" || me.CSRF != "" || me.Account.Email != ada.email {
		t.Fatalf("bearer me: %d %+v", code, me)
	}
	// A browser cookie's value is not a bearer token, and the reverse.
	web := e.signIn(ProviderGoogle, ada)
	if _, code := e.me(&user{bearer: web.cookie.Value}); code != http.StatusUnauthorized {
		t.Fatalf("cookie value accepted as bearer: %d", code)
	}
	if _, code := e.me(&user{cookie: &http.Cookie{Name: sessionCookie, Value: token}}); code != http.StatusUnauthorized {
		t.Fatalf("bearer token accepted as cookie: %d", code)
	}
	// Malformed app requests never reach a provider.
	for _, q := range []string{"app_challenge=short&app_state=app-state-0123456789", "app_challenge=" + s256("v") + "&app_state=a%20b", "app_state=app-state-0123456789"} {
		if w := e.do(call{method: "GET", path: "/auth/login/google?" + q}); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, w.Code)
		}
	}
	// Linking is a browser action behind the CSRF check, not an API call.
	if w := e.do(call{method: "POST", path: "/auth/link/github", as: app}); w.Code != http.StatusBadRequest {
		t.Fatalf("link by bearer token: %d", w.Code)
	}
	// Sign out and delete work from the app, with no CSRF token to carry.
	if w := e.do(call{method: "POST", path: "/auth/logout", as: app}); w.Code != http.StatusNoContent {
		t.Fatalf("app sign out: %d", w.Code)
	}
	if _, code := e.me(app); code != http.StatusUnauthorized {
		t.Fatalf("signed-out bearer works: %d", code)
	}
	_, back = appSignIn(t, e, ada, verifier)
	_, token = exchange(back.Get("code"), verifier)
	if w := e.do(call{method: "POST", path: "/v1/account/delete", body: `{"confirm":"delete"}`, as: &user{bearer: token}}); w.Code != http.StatusNoContent {
		t.Fatalf("app delete: %d %s", w.Code, w.Body)
	}
	if len(accountFiles(t, e)) != 0 {
		t.Fatal("app delete left the account")
	}
}

func TestSignUpLimits(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.SignupsPerHour = 2 })
	e.signIn(ProviderGoogle, ada)
	e.signIn(ProviderGoogle, grace)
	refused(t, e.try(ProviderGoogle, person{sub: "g-3", email: "three@example.org"}), "Sign-ups are paused")
	e.signIn(ProviderGoogle, ada) // people who have an account still sign in
	e.clock.Advance(time.Hour)
	e.signIn(ProviderGoogle, person{sub: "g-3", email: "three@example.org"})

	total := newEnv(t, func(c *Config) { c.MaxAccounts = 1 })
	total.signIn(ProviderGoogle, ada)
	refused(t, total.try(ProviderGoogle, grace), "Sign-ups are paused")
	total.signIn(ProviderGoogle, ada)

	// Sessions per account are bounded; the oldest goes first.
	first := e.signIn(ProviderGoogle, grace)
	for i := 0; i < maxSessions; i++ {
		e.clock.Advance(time.Second)
		e.signIn(ProviderGoogle, grace)
	}
	if _, code := e.me(first); code != http.StatusUnauthorized {
		t.Fatalf("the oldest session outlived the limit: %d", code)
	}
	if acct := e.srv.accounts.get(first.id); len(acct.Sessions) != maxSessions {
		t.Fatalf("%d sessions stored", len(acct.Sessions))
	}
}

func TestAddressRateLimitAndNoStoredAddress(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.IPRate = 5 })
	last := 0
	for i := 0; i < 6; i++ {
		last = e.do(call{method: "GET", path: "/", remote: "198.51.100.7:4000"}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("sixth request from one address: %d", last)
	}
	if w := e.do(call{method: "GET", path: "/", remote: "198.51.100.8:4000"}); w.Code != http.StatusOK {
		t.Fatalf("another address was limited too: %d", w.Code)
	}
	a := e.begin(ProviderGoogle, e.do(call{method: "GET", path: "/auth/login/google", remote: "203.0.113.9:1"}), ada)
	a.result = e.do(call{method: "GET", path: "/auth/callback/google?" + url.Values{"code": {a.code}, "state": {a.query.Get("state")}}.Encode(),
		cookies: []*http.Cookie{a.login}, remote: "203.0.113.9:1"})
	if a.result.Code != http.StatusSeeOther {
		t.Fatalf("sign-in: %d", a.result.Code)
	}
	if state := allState(t, e) + e.log.String(); strings.Contains(state, "203.0.113") || strings.Contains(state, "198.51.100") {
		t.Fatal("an address was stored or logged")
	}
}

func TestOneInstancePerDataDirectory(t *testing.T) {
	e := newEnv(t)
	if _, err := New(e.cfg); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second instance started on the same data directory: %v", err)
	}
	e.srv.Close()
	e.srv = nil
	e.restart()
}

func TestRefusesToStartOnBadState(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	e.signIn(ProviderGoogle, grace)
	file := filepath.Join(e.cfg.DataDir, "accounts", u.id+".json")
	e.srv.Close()
	e.srv = nil
	start := func() error {
		srv, err := New(e.cfg)
		if err == nil {
			srv.Close()
		}
		return err
	}

	marker := filepath.Join(e.cfg.DataDir, serverteam.RestoreMarker)
	os.WriteFile(marker, nil, 0o600)
	if err := start(); err == nil || !strings.Contains(err.Error(), "unfinished restore") {
		t.Fatalf("started on an unfinished restore: %v", err)
	}
	os.Remove(marker)

	os.Chmod(file, 0o644)
	if err := start(); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("started on a readable account file: %v", err)
	}
	os.Chmod(file, 0o600)

	good, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(good), `"schema_version": 1`, `"schema_version": 2`, 1)), 0o600)
	if err := start(); err == nil || !strings.Contains(err.Error(), "newer than this server") {
		t.Fatalf("started on a newer schema: %v", err)
	}

	// A corrupt file is set aside, never overwritten, and read as absent.
	os.WriteFile(file, []byte(`{"schema_version": 1, "id": `), 0o600)
	e.restart()
	if e.srv.accounts.count() != 1 || e.srv.accounts.get(u.id) != nil {
		t.Fatal("a corrupt account file was loaded")
	}
	if kept, _ := filepath.Glob(file + "*corrupt*"); len(kept) != 1 {
		t.Fatalf("the corrupt file was not quarantined: %v", kept)
	}
	if _, code := e.me(u); code != http.StatusUnauthorized {
		t.Fatalf("a quarantined account still signs in: %d", code)
	}
}

func TestBackupAndVerifiedRestore(t *testing.T) {
	e := newEnv(t)
	u := e.signIn(ProviderGoogle, ada)
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := serverteam.Backup(e.cfg.DataDir, archive); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "restored")
	if _, err := serverteam.Restore(archive, fresh); err != nil {
		t.Fatal(err)
	}
	e.srv.Close()
	e.srv = nil
	e.cfg.DataDir = fresh
	e.restart()
	if me, code := e.me(u); code != http.StatusOK || me.Account.ID != u.id {
		t.Fatalf("the restored server does not know the account: %d", code)
	}

	// A damaged archive leaves a directory the server refuses to start on.
	data, _ := os.ReadFile(archive)
	damaged := filepath.Join(t.TempDir(), "damaged.tar.gz")
	os.WriteFile(damaged, data[:len(data)-12], 0o600)
	broken := filepath.Join(t.TempDir(), "broken")
	if _, err := serverteam.Restore(damaged, broken); err == nil {
		t.Fatal("a truncated archive restored without an error")
	}
	cfg := e.cfg
	cfg.DataDir = broken
	if srv, err := New(cfg); err == nil {
		srv.Close()
		t.Fatal("the server started on a failed restore")
	}
}

func TestConfigIsRefusedWhenIncomplete(t *testing.T) {
	e := newEnv(t)
	e.srv.Close()
	e.srv = nil
	for name, change := range map[string]func(*Config){
		"http origin":       func(c *Config) { c.PublicURL = "http://account.example.test" },
		"origin with path":  func(c *Config) { c.PublicURL = testOrigin + "/x" },
		"short key":         func(c *Config) { c.SessionKey = []byte("short") },
		"no provider":       func(c *Config) { c.Google, c.Apple, c.GitHub = nil, nil, nil },
		"http issuer":       func(c *Config) { c.Google.Issuer = "http://accounts.example" },
		"google no secret":  func(c *Config) { c.Google.ClientSecret = nil },
		"apple no key":      func(c *Config) { c.Apple.AppleKeyPEM = nil },
		"apple static":      func(c *Config) { c.Apple.ClientSecret = []byte("x") },
		"github http":       func(c *Config) { c.GitHub.APIURL = "http://api.example" },
		"proxy no header":   func(c *Config) { c.BehindProxy = true },
		"header no proxy":   func(c *Config) { c.ProxyIPHeader = "X-Real-IP" },
		"session too long":  func(c *Config) { c.SessionTTL = 365 * 24 * time.Hour },
		"no data directory": func(c *Config) { c.DataDir = "" },
	} {
		cfg := e.cfg
		google, apple, github := *e.cfg.Google, *e.cfg.Apple, *e.cfg.GitHub
		cfg.Google, cfg.Apple, cfg.GitHub = &google, &apple, &github
		change(&cfg)
		if srv, err := New(cfg); err == nil {
			srv.Close()
			t.Fatalf("%s: started", name)
		}
	}
}

func TestLaunchSliceHasNoTeamRoutesAndPlainPages(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/.well-known/openid-configuration", "/oauth/jwks", "/oauth/authorize", "/v1/orgs", "/v1/invites"} {
		if w := e.do(call{method: "GET", path: path}); w.Code != http.StatusNotFound {
			t.Fatalf("%s answers %d with teams off", path, w.Code)
		}
	}
	home := e.do(call{method: "GET", path: "/"})
	for _, want := range []string{"/auth/login/apple", "/auth/login/google", "/auth/login/github", "optional", "We do not receive or store your prompts", "privacy@commandem.ai"} {
		if !strings.Contains(home.Body.String(), want) {
			t.Fatalf("home page lacks %q", want)
		}
	}
	u := e.signIn(ProviderGoogle, ada)
	page := e.do(call{method: "GET", path: "/account", cookies: []*http.Cookie{u.cookie}})
	for _, want := range []string{ada.email, u.id, u.csrf, "/auth/link/github", "/auth/link/apple", "Delete account"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Fatalf("account page lacks %q", want)
		}
	}
	if strings.Contains(page.Body.String(), "/auth/link/google") {
		t.Fatal("account page offers to link a provider that is already linked")
	}
	for _, body := range []string{home.Body.String(), page.Body.String(), PrivacyNotice} {
		if strings.ContainsAny(body, "—–") {
			t.Fatal("a page contains a dash character")
		}
	}
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP: %q", csp)
	}
	if w := e.do(call{method: "GET", path: "/account"}); w.Code != http.StatusSeeOther {
		t.Fatalf("signed-out account page: %d", w.Code)
	}
	// With one provider configured, only that one is offered.
	only := newEnv(t, func(c *Config) { c.Apple, c.GitHub = nil, nil })
	if w := only.do(call{method: "GET", path: "/auth/login/github"}); w.Code != http.StatusNotFound {
		t.Fatalf("login at a provider that is not configured: %d", w.Code)
	}
}
