package account

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Tests for the findings of the 2026-11-24 independent review. Each was
// seen red before its fix.

// M1: an app sign-in someone else started must not reach the app without a
// click on the account host.
func TestM1AppSignInNeedsAClickOnTheAccountHost(t *testing.T) {
	e := newEnv(t, teamsOn)
	attackerVerifier := randomToken()
	link := "/auth/login/google?" + url.Values{"app_challenge": {s256(attackerVerifier)}, "app_state": {"attacker-state-0123456789"}}.Encode()
	a := e.begin(ProviderGoogle, e.do(call{method: "GET", path: link}), ada)
	e.finish(a)

	// The provider vouched for the victim silently. Nothing is handed to the
	// app yet: no commandem:// redirect and no code in flight.
	if loc := a.result.Header().Get("Location"); strings.HasPrefix(loc, "commandem:") || e.srv.appCodes.size() != 0 {
		t.Fatalf("the app was called with no click: %q, codes %d", loc, e.srv.appCodes.size())
	}
	csrf, cookie, page := e.confirmPage(t, a)
	if !strings.Contains(page.Body.String(), ada.email) {
		t.Fatalf("the page does not say who is signing in: %s", page.Body)
	}
	if page.Header().Get("Cache-Control") == "" {
		t.Fatal("the page may be cached")
	}
	if e.srv.appCodes.size() != 0 {
		t.Fatal("viewing the page issued a code")
	}

	for name, w := range map[string]*httptest.ResponseRecorder{
		"no token":          e.clickConfirm("", cookie, nil),
		"wrong token":       e.clickConfirm("x"+csrf, cookie, nil),
		"no cookie":         e.clickConfirm(csrf, nil, nil),
		"another site":      e.clickConfirm(csrf, cookie, map[string]string{"Origin": "https://evil.example"}),
		"cross-site fetch":  e.clickConfirm(csrf, cookie, map[string]string{"Sec-Fetch-Site": "cross-site"}),
		"a forged cookie":   e.clickConfirm(csrf, &http.Cookie{Name: appConfirmCookie, Value: "forged"}, nil),
		"a login cookie":    e.clickConfirm(csrf, &http.Cookie{Name: appConfirmCookie, Value: a.login.Value}, nil),
		"a GET with a link": e.do(call{method: "GET", path: "/auth/app/confirm?csrf=" + csrf + "&confirm=1", cookies: nil}),
	} {
		if loc := w.Header().Get("Location"); strings.HasPrefix(loc, "commandem:") || e.srv.appCodes.size() != 0 {
			t.Fatalf("%s: the app was called (%d %q)", name, w.Code, loc)
		}
	}

	// The real click works once, and trades through PKCE as before.
	w := e.clickConfirm(csrf, cookie, nil)
	back, _ := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || back.Scheme != "commandem" || back.Query().Get("state") != "attacker-state-0123456789" || back.Query().Get("code") == "" {
		t.Fatalf("click: %d %q", w.Code, w.Header().Get("Location"))
	}
	if again := e.clickConfirm(csrf, cookie, nil); strings.HasPrefix(again.Header().Get("Location"), "commandem:") {
		t.Fatal("a second click issued a second code")
	}
	// A confirmation lapses.
	b := e.begin(ProviderGoogle, e.do(call{method: "GET", path: link}), ada)
	e.finish(b)
	csrf2, cookie2, _ := e.confirmPage(t, b)
	e.clock.Advance(loginTTL + time.Second)
	if late := e.clickConfirm(csrf2, cookie2, nil); strings.HasPrefix(late.Header().Get("Location"), "commandem:") {
		t.Fatal("an expired confirmation was accepted")
	}
}

// M3: an invite does not outlive the person who made it.
func TestM3InviteDoesNotOutliveItsInviter(t *testing.T) {
	invite := func(e *env, who *user, org string, to person, role Role) string {
		code, out := e.api(who, "POST", "/v1/orgs/"+org+"/invites", fmt.Sprintf(`{"email":%q,"role":%q}`, to.email, role))
		if code != http.StatusCreated {
			t.Fatalf("invite: %d", code)
		}
		return field[inviteView](t, out, "invite").ID
	}
	alt := person{sub: "g-grace-alt", email: "grace-alt@elsewhere.example"}

	t.Run("removed inviter", func(t *testing.T) {
		e := newEnv(t, teamsOn)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Example Org")
		admin := e.join(owner, org, grace, RoleAdmin)
		id := invite(e, admin, org, alt, RoleAdmin)
		if code, _ := e.api(owner, "DELETE", "/v1/orgs/"+org+"/members/"+admin.id, ""); code != http.StatusNoContent {
			t.Fatalf("remove: %d", code)
		}
		altUser := e.signIn(ProviderGoogle, alt)
		if code, _ := e.api(altUser, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code != http.StatusNotFound {
			t.Fatalf("accept after the inviter was removed = %d", code)
		}
	})
	t.Run("demoted inviter", func(t *testing.T) {
		e := newEnv(t, teamsOn)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Example Org")
		admin := e.join(owner, org, grace, RoleAdmin)
		id := invite(e, admin, org, alt, RoleAdmin)
		if code, _ := e.api(owner, "PUT", "/v1/orgs/"+org+"/members/"+admin.id, `{"role":"member"}`); code != http.StatusNoContent {
			t.Fatalf("demote: %d", code)
		}
		altUser := e.signIn(ProviderGoogle, alt)
		if code, _ := e.api(altUser, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code != http.StatusNotFound {
			t.Fatalf("accept after the inviter was demoted = %d", code)
		}
	})
	t.Run("an Admin who stops being an Owner cannot leave an Owner invite", func(t *testing.T) {
		e := newEnv(t, teamsOn)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Example Org")
		co := e.join(owner, org, grace, RoleOwner)
		id := invite(e, co, org, alt, RoleOwner)
		if code, _ := e.api(owner, "PUT", "/v1/orgs/"+org+"/members/"+co.id, `{"role":"admin"}`); code != http.StatusNoContent {
			t.Fatalf("demote: %d", code)
		}
		altUser := e.signIn(ProviderGoogle, alt)
		if code, _ := e.api(altUser, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code != http.StatusNotFound {
			t.Fatalf("an Owner invite from a demoted Owner was accepted: %d", code)
		}
	})
	t.Run("a standing inviter still works", func(t *testing.T) {
		e := newEnv(t, teamsOn)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Example Org")
		admin := e.join(owner, org, grace, RoleAdmin)
		id := invite(e, admin, org, alt, RoleMember)
		altUser := e.signIn(ProviderGoogle, alt)
		if code, _ := e.api(altUser, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code != http.StatusOK {
			t.Fatalf("accept = %d", code)
		}
	})
}

// M5: invite notices cannot be turned into a mail loop.
func TestM5InviteMailIsBounded(t *testing.T) {
	sent := map[string]int{}
	e := newEnv(t, teamsOn, func(c *Config) { c.InviteMailer = func(to, org string) { sent[to]++ } })
	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	for i := 0; i < 50; i++ {
		e.api(owner, "POST", "/v1/orgs/"+org+"/invites", `{"email":"victim@elsewhere.example","role":"member"}`)
	}
	if sent["victim@elsewhere.example"] != 1 {
		t.Fatalf("one address got %d notices from one burst", sent["victim@elsewhere.example"])
	}

	// One address across several organizations is capped per day.
	statuses := []int{}
	for i := 0; i < 5; i++ {
		other := e.newOrg(owner, fmt.Sprintf("Org %d", i))
		code, _ := e.api(owner, "POST", "/v1/orgs/"+other+"/invites", `{"email":"victim@elsewhere.example","role":"member"}`)
		statuses = append(statuses, code)
	}
	if sent["victim@elsewhere.example"] > maxInviteMailPerAddress || statuses[len(statuses)-1] != http.StatusTooManyRequests {
		t.Fatalf("notices %d, statuses %v", sent["victim@elsewhere.example"], statuses)
	}

	// New invites per organization per day are capped too.
	big := e.newOrg(owner, "Big Org")
	refused := 0
	for i := 0; i < maxInvitesPerOrgPerDay+5; i++ {
		code, _ := e.api(owner, "POST", "/v1/orgs/"+big+"/invites", fmt.Sprintf(`{"email":"p%d@elsewhere.example","role":"member"}`, i))
		if code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("an organization can send unlimited new invites in a day")
	}
	// The next day the limits reset.
	e.clock.Advance(25 * time.Hour)
	owner = e.signIn(ProviderGoogle, ada)
	if code, _ := e.api(owner, "POST", "/v1/orgs/"+big+"/invites", `{"email":"fresh@elsewhere.example","role":"member"}`); code != http.StatusCreated {
		t.Fatalf("after a day: %d", code)
	}
}

// M4: an address counts only while a provider has recently vouched for it.
func TestM4StaleVerifiedEmailIsNotTrusted(t *testing.T) {
	longSessions := func(c *Config) { c.SessionTTL = 90 * 24 * time.Hour }
	corp := person{sub: "g-bob", email: "bob@corp.example"}

	t.Run("invite", func(t *testing.T) {
		e := newEnv(t, teamsOn, longSessions)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Corp")
		bob := e.signIn(ProviderGoogle, corp)
		e.clock.Advance(emailFreshFor + 24*time.Hour)
		code, out := e.api(owner, "POST", "/v1/orgs/"+org+"/invites", fmt.Sprintf(`{"email":%q,"role":"member"}`, corp.email))
		if code != http.StatusCreated {
			t.Fatalf("invite: %d", code)
		}
		id := field[inviteView](t, out, "invite").ID
		if code, _ := e.api(bob, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code == http.StatusOK {
			t.Fatal("an address no provider has vouched for in over 30 days accepted an invite")
		} else if code != http.StatusConflict {
			t.Fatalf("want 409 asking for a fresh sign-in, got %d", code)
		}
		// Signing in again with the provider confirms the address.
		bob = e.signIn(ProviderGoogle, corp)
		if code, _ := e.api(bob, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", ""); code != http.StatusOK {
			t.Fatalf("accept after a fresh sign-in: %d", code)
		}
	})

	t.Run("issuer claim", func(t *testing.T) {
		e := newEnv(t, teamsOn, longSessions)
		owner := e.signIn(ProviderGoogle, ada)
		org := e.newOrg(owner, "Corp")
		client := e.newClient(owner, org)
		claimsFor := func(u *user) map[string]any {
			t.Helper()
			verifier := randomToken()
			_, back := e.authorize(u, authorizeQuery(client, verifier))
			status, out := e.token(tokenForm(client, back.Get("code"), verifier), "", "")
			if status != http.StatusOK {
				t.Fatalf("token: %d %v", status, out)
			}
			claims, _ := verifyWithJWKS(t, e, field[string](t, out, "id_token"))
			return claims
		}
		if claims := claimsFor(owner); claims["email_verified"] != true || claims["email"] != ada.email {
			t.Fatalf("a fresh address: %v", claims)
		}
		e.clock.Advance(emailFreshFor + 24*time.Hour)
		claims := claimsFor(owner)
		if claims["email_verified"] == true || claims["email"] != nil {
			t.Fatalf("a stale address was vouched for: %v", claims)
		}
		owner = e.signIn(ProviderGoogle, ada)
		if claims := claimsFor(owner); claims["email_verified"] != true {
			t.Fatalf("after signing in again: %v", claims)
		}
	})

	t.Run("an old record with no time is stale", func(t *testing.T) {
		a := &Account{Emails: []Email{{Address: "x@example.org"}}}
		if a.freshEmail("x@example.org", time.Now()) {
			t.Fatal("a record with no assertion time counts as fresh")
		}
	})
}
