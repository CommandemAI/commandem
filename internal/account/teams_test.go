package account

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
	"github.com/CommandemAI/commandem/internal/workflowingress"
)

const teamOrigin = "https://commandem.example.org"

var mallory = person{sub: "g-mallory", email: "mallory@elsewhere.example"}

func teamsOn(c *Config) { c.EnableTeams = true }

// api makes a JSON call as u and decodes the answer.
func (e *env) api(u *user, method, path, body string) (int, map[string]json.RawMessage) {
	w := e.do(call{method: method, path: path, body: body, as: u})
	out := map[string]json.RawMessage{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func field[T any](t *testing.T, from map[string]json.RawMessage, name string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(from[name], &value); err != nil {
		t.Fatalf("field %s: %v (%s)", name, err, from[name])
	}
	return value
}

func (e *env) newOrg(u *user, name string) string {
	e.t.Helper()
	code, out := e.api(u, "POST", "/v1/orgs", fmt.Sprintf(`{"name":%q}`, name))
	if code != http.StatusCreated {
		e.t.Fatalf("create org: %d", code)
	}
	return field[orgView](e.t, out, "org").ID
}

// join invites who's email and has them accept.
func (e *env) join(owner *user, org string, who person, role Role) *user {
	e.t.Helper()
	code, out := e.api(owner, "POST", "/v1/orgs/"+org+"/invites", fmt.Sprintf(`{"email":%q,"role":%q}`, who.email, role))
	if code != http.StatusCreated {
		e.t.Fatalf("invite %s: %d", who.email, code)
	}
	u := e.signIn(ProviderGoogle, who)
	if code, _ := e.api(u, "POST", "/v1/orgs/"+org+"/invites/"+field[inviteView](e.t, out, "invite").ID+"/accept", ""); code != http.StatusOK {
		e.t.Fatalf("accept as %s: %d", who.email, code)
	}
	return u
}

func (e *env) newClient(u *user, org string) clientView {
	e.t.Helper()
	code, out := e.api(u, "POST", "/v1/orgs/"+org+"/clients", `{"name":"Team server","redirect_uris":["`+teamOrigin+`/auth/callback"]}`)
	if code != http.StatusCreated {
		e.t.Fatalf("register client: %d", code)
	}
	client := field[clientView](e.t, out, "client")
	if client.Secret == "" || field[string](e.t, out, "issuer") != e.cfg.PublicURL {
		e.t.Fatalf("client registration: %v", out)
	}
	return client
}

func authorizeQuery(client clientView, verifier string) url.Values {
	return url.Values{"response_type": {"code"}, "client_id": {client.ID}, "redirect_uri": {client.RedirectURIs[0]}, "scope": {"openid email"},
		"state": {"team-state"}, "nonce": {"team-nonce"}, "code_challenge": {s256(verifier)}, "code_challenge_method": {"S256"}}
}

// authorize asks for a code as u and returns the redirect back to the client.
func (e *env) authorize(u *user, q url.Values) (*httptest.ResponseRecorder, url.Values) {
	c := call{method: "GET", path: "/oauth/authorize?" + q.Encode()}
	if u != nil {
		c.cookies = []*http.Cookie{u.cookie}
	}
	w := e.do(c)
	back, _ := url.Parse(w.Header().Get("Location"))
	return w, back.Query()
}

func (e *env) token(form url.Values, basicID, basicSecret string) (int, map[string]json.RawMessage) {
	c := call{method: "POST", path: "/oauth/token", form: form}
	if basicID != "" {
		r := httptest.NewRequest("POST", "/", nil)
		r.SetBasicAuth(url.QueryEscape(basicID), url.QueryEscape(basicSecret))
		c.header = map[string]string{"Authorization": r.Header.Get("Authorization")}
	}
	w := e.do(c)
	out := map[string]json.RawMessage{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func tokenForm(client clientView, code, verifier string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {client.RedirectURIs[0]},
		"client_id": {client.ID}, "client_secret": {client.Secret}, "code_verifier": {verifier}}
}

// verifyWithJWKS checks an ID token against the published key set and
// returns its claims.
func verifyWithJWKS(t *testing.T, e *env, token string) (map[string]any, string) {
	t.Helper()
	var set struct {
		Keys []struct{ Kid, X, Y, Kty, Crv, Alg string }
	}
	json.Unmarshal(e.do(call{method: "GET", path: "/oauth/jwks"}).Body.Bytes(), &set)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", token)
	}
	var header struct{ Alg, Kid string }
	headerJSON, _ := b64.DecodeString(parts[0])
	json.Unmarshal(headerJSON, &header)
	sig, _ := b64.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	for _, key := range set.Keys {
		if key.Kid != header.Kid {
			continue
		}
		x, _ := b64.DecodeString(key.X)
		y, _ := b64.DecodeString(key.Y)
		public := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if header.Alg != "ES256" || len(sig) != 64 || !ecdsa.Verify(public, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
			t.Fatal("ID token signature does not verify against the published key")
		}
		var claims map[string]any
		payload, _ := b64.DecodeString(parts[1])
		json.Unmarshal(payload, &claims)
		return claims, header.Kid
	}
	t.Fatalf("no published key has kid %q", header.Kid)
	return nil, ""
}

// The headline: a real team-mode server, configured only with flags it
// already has, signs people in through the account service as its issuer.
func TestTeamModeServerSignsInThroughTheAccountIssuer(t *testing.T) {
	var handler http.Handler
	live := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(live.Close)
	e := newEnv(t, teamsOn, func(c *Config) { c.PublicURL = live.URL })
	handler = e.srv

	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	client := e.newClient(owner, org)
	member := e.join(owner, org, grace, RoleMember)
	outsider := e.signIn(ProviderGoogle, mallory)

	team := func(requiredOrg string) *serverteam.Server {
		dir := t.TempDir()
		intake, reviews, err := workflowingress.Open(workflowingress.Config{Dir: filepath.Join(dir, "records"), Source: "website",
			Project: "fixture-project", Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32)})
		if err != nil {
			t.Fatal(err)
		}
		httpClient := live.Client()
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		srv, err := serverteam.New(serverteam.Config{PublicURL: teamOrigin, DataDir: dir, Issuer: live.URL, ClientID: client.ID,
			ClientSecret: []byte(client.Secret), SessionKey: bytes.Repeat([]byte("t"), 32),
			RequiredClaims: []string{"org=" + requiredOrg}, AllowedGroups: []string{"owner", "admin", "member"},
			Admins: []string{ada.email}, Ingress: intake, Reviews: reviews, HTTPClient: httpClient, Now: e.clock.Now, Log: e.log})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { srv.Close() })
		return srv
	}
	// signInTo runs the browser's whole trip: team server, account service,
	// back to the team server, which redeems the code over real TLS.
	signInTo := func(srv *serverteam.Server, u *user) (status int, role, email string) {
		t.Helper()
		start := httptest.NewRecorder()
		srv.ServeHTTP(start, httptest.NewRequest("GET", "/auth/login", nil))
		target, err := url.Parse(start.Header().Get("Location"))
		if err != nil || start.Code != http.StatusFound || !strings.HasPrefix(target.String(), live.URL+"/oauth/authorize?") {
			t.Fatalf("team server did not send the browser to the account issuer: %d %s", start.Code, target)
		}
		granted := e.do(call{method: "GET", path: target.RequestURI(), cookies: []*http.Cookie{u.cookie}})
		back, _ := url.Parse(granted.Header().Get("Location"))
		if granted.Code != http.StatusSeeOther || !strings.HasPrefix(back.String(), teamOrigin+"/auth/callback?") {
			t.Fatalf("account issuer did not return to the team server: %d %s", granted.Code, back)
		}
		finish := httptest.NewRequest("GET", back.RequestURI(), nil)
		for _, c := range start.Result().Cookies() {
			finish.AddCookie(c)
		}
		done := httptest.NewRecorder()
		srv.ServeHTTP(done, finish)
		if done.Code != http.StatusSeeOther {
			return done.Code, "", ""
		}
		me := httptest.NewRequest("GET", "/v1/me", nil)
		for _, c := range done.Result().Cookies() {
			me.AddCookie(c)
		}
		seen := httptest.NewRecorder()
		srv.ServeHTTP(seen, me)
		var out struct{ Email, Role string }
		json.Unmarshal(seen.Body.Bytes(), &out)
		return seen.Code, out.Role, out.Email
	}

	srv := team(org)
	if status, role, email := signInTo(srv, owner); status != http.StatusOK || role != "admin" || email != ada.email {
		t.Fatalf("owner at the team server: %d role=%q email=%q (log: %s)", status, role, email, e.log)
	}
	if status, role, email := signInTo(srv, member); status != http.StatusOK || role != "" || email != grace.email {
		t.Fatalf("member at the team server: %d role=%q email=%q", status, role, email)
	}
	// Someone with an account but no membership gets no code, so no session.
	if status, _, _ := signInTo(srv, outsider); status == http.StatusOK {
		t.Fatal("a non-member signed in to the team server")
	}
	// Removal at the account service ends the next sign-in.
	if code, _ := e.api(owner, "DELETE", "/v1/orgs/"+org+"/members/"+member.id, ""); code != http.StatusNoContent {
		t.Fatalf("remove member: %d", code)
	}
	if status, _, _ := signInTo(srv, member); status == http.StatusOK {
		t.Fatal("a removed member signed in to the team server")
	}
	// A team server that requires another organization refuses the token:
	// the org claim is what --required-claim pins.
	if status, _, _ := signInTo(team(strings.Repeat("0", 32)), owner); status != http.StatusForbidden {
		t.Fatalf("team server requiring another org answered %d", status)
	}
	// The organization's audit shows the sign-ins by account id, no email.
	_, out := e.api(owner, "GET", "/v1/orgs/"+org+"/audit", "")
	audit := string(out["entries"])
	if !strings.Contains(audit, `"action":"oidc.token"`) || strings.Contains(audit, "example.org") {
		t.Fatalf("org audit: %s", audit)
	}
}

func TestAuthorizeNeverRedirectsToAnUnregisteredPlace(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	client := e.newClient(owner, e.newOrg(owner, "Example Org"))
	verifier := randomToken()

	for name, change := range map[string]func(url.Values){
		"unknown client":       func(q url.Values) { q.Set("client_id", strings.Repeat("a", 32)) },
		"unregistered":         func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") },
		"prefix of registered": func(q url.Values) { q.Set("redirect_uri", client.RedirectURIs[0]+"/x") },
		"with query":           func(q url.Values) { q.Set("redirect_uri", client.RedirectURIs[0]+"?next=https://evil.example") },
		"missing":              func(q url.Values) { q.Del("redirect_uri") },
	} {
		q := authorizeQuery(client, verifier)
		change(q)
		if w, _ := e.authorize(owner, q); w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
			t.Fatalf("%s: %d Location=%q", name, w.Code, w.Header().Get("Location"))
		}
	}
	// With a registered redirect, protocol errors go back to the client, and
	// PKCE with S256 is required.
	for name, change := range map[string]func(url.Values){
		"no PKCE":       func(q url.Values) { q.Del("code_challenge"); q.Del("code_challenge_method") },
		"plain PKCE":    func(q url.Values) { q.Set("code_challenge_method", "plain") },
		"implicit flow": func(q url.Values) { q.Set("response_type", "id_token") },
		"no openid":     func(q url.Values) { q.Set("scope", "email") },
	} {
		q := authorizeQuery(client, verifier)
		change(q)
		w, back := e.authorize(owner, q)
		if w.Code != http.StatusSeeOther || back.Get("error") != "invalid_request" || back.Get("code") != "" || back.Get("state") != "team-state" ||
			!strings.HasPrefix(w.Header().Get("Location"), client.RedirectURIs[0]+"?") {
			t.Fatalf("%s: %d %v", name, w.Code, back)
		}
	}
	// A non-member gets access_denied, never a code.
	outsider := e.signIn(ProviderGoogle, mallory)
	if _, back := e.authorize(outsider, authorizeQuery(client, verifier)); back.Get("error") != "access_denied" || back.Get("code") != "" {
		t.Fatalf("non-member: %v", back)
	}
	// The app's bearer session is not a browser session here.
	if w, _ := e.authorize(&user{cookie: &http.Cookie{Name: sessionCookie, Value: "not-a-session"}}, authorizeQuery(client, verifier)); w.Header().Get("Location") != "/" {
		t.Fatalf("bad session at authorize: %q", w.Header().Get("Location"))
	}

	// Signed out: sign in, then land back on the same request.
	q := authorizeQuery(client, verifier)
	first, _ := e.authorize(nil, q)
	saved := findCookie(first, authzCookie)
	if first.Code != http.StatusSeeOther || first.Header().Get("Location") != "/" || saved == nil {
		t.Fatalf("signed-out authorize: %d %q", first.Code, first.Header().Get("Location"))
	}
	a := e.begin(ProviderGoogle, e.do(call{method: "GET", path: "/auth/login/google"}), ada)
	a.result = e.do(call{method: "GET", path: "/auth/callback/google?" + url.Values{"code": {a.code}, "state": {a.query.Get("state")}}.Encode(),
		cookies: []*http.Cookie{a.login, saved}})
	if got := a.result.Header().Get("Location"); got != "/oauth/authorize?"+q.Encode() {
		t.Fatalf("after sign-in the browser went to %q", got)
	}
	// A cookie this server did not seal sends the browser nowhere special.
	a = e.begin(ProviderGoogle, e.do(call{method: "GET", path: "/auth/login/google"}), ada)
	a.result = e.do(call{method: "GET", path: "/auth/callback/google?" + url.Values{"code": {a.code}, "state": {a.query.Get("state")}}.Encode(),
		cookies: []*http.Cookie{a.login, {Name: authzCookie, Value: b64.EncodeToString([]byte(`{"q":"//evil.example","exp":99999999999999}`))}}})
	if got := a.result.Header().Get("Location"); got != "/account" {
		t.Fatalf("a forged resume cookie sent the browser to %q", got)
	}
}

func TestTokenEndpointChecks(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	client := e.newClient(owner, org)
	other := e.newClient(owner, e.newOrg(owner, "Other Org"))
	member := e.join(owner, org, grace, RoleAdmin)
	verifier := randomToken()
	code := func(u *user) string {
		t.Helper()
		_, back := e.authorize(u, authorizeQuery(client, verifier))
		if back.Get("code") == "" || back.Get("iss") != testOrigin || back.Get("state") != "team-state" {
			t.Fatalf("authorize: %v", back)
		}
		return back.Get("code")
	}
	denied := func(name string, status int, want string, form url.Values, basicID, basicSecret string) {
		t.Helper()
		got, out := e.token(form, basicID, basicSecret)
		if got != status || field[string](t, out, "error") != want || out["id_token"] != nil {
			t.Fatalf("%s: %d %v", name, got, out)
		}
	}

	form := tokenForm(client, code(member), verifier)
	form.Set("client_secret", "wrong")
	denied("wrong secret", http.StatusUnauthorized, "invalid_client", form, "", "")
	form.Del("client_secret")
	denied("no secret", http.StatusUnauthorized, "invalid_client", form, "", "")
	denied("another client's secret", http.StatusUnauthorized, "invalid_client", form, client.ID, other.Secret)
	denied("unknown client", http.StatusUnauthorized, "invalid_client", tokenForm(clientView{ID: "nope", RedirectURIs: client.RedirectURIs, Secret: "x"}, "c", verifier), "", "")

	// A failed client check does not spend the code; everything after does.
	form = tokenForm(client, form.Get("code"), randomToken())
	denied("wrong verifier", http.StatusBadRequest, "invalid_grant", form, "", "")
	denied("code burned by the wrong verifier", http.StatusBadRequest, "invalid_grant", tokenForm(client, form.Get("code"), verifier), "", "")

	form = tokenForm(client, code(member), verifier)
	form.Set("redirect_uri", "https://evil.example/cb")
	denied("wrong redirect", http.StatusBadRequest, "invalid_grant", form, "", "")

	// A code issued to one client is worthless to another, even with that
	// client's own valid secret.
	// (The sibling is in the same organization with the same redirect, so
	// only the code's own client binding stands in the way.)
	sibling := e.newClient(owner, org)
	denied("code for another client", http.StatusBadRequest, "invalid_grant", tokenForm(sibling, code(member), verifier), "", "")
	stolen := tokenForm(other, code(member), verifier)
	stolen.Set("redirect_uri", client.RedirectURIs[0])
	denied("code for another organization's client", http.StatusBadRequest, "invalid_grant", stolen, "", "")

	expired := tokenForm(client, code(member), verifier)
	e.clock.Advance(authCodeTTL + time.Second)
	denied("expired code", http.StatusBadRequest, "invalid_grant", expired, "", "")

	form = tokenForm(client, code(member), verifier)
	form.Set("grant_type", "refresh_token")
	denied("another grant", http.StatusBadRequest, "unsupported_grant_type", form, "", "")

	// Removed between authorize and token: no token.
	late := tokenForm(client, code(member), verifier)
	if status, _ := e.api(owner, "DELETE", "/v1/orgs/"+org+"/members/"+member.id, ""); status != http.StatusNoContent {
		t.Fatalf("remove: %d", status)
	}
	denied("removed before the exchange", http.StatusBadRequest, "invalid_grant", late, "", "")

	// The good path, with the secret in the body and by Basic.
	good := tokenForm(client, code(owner), verifier)
	status, out := e.token(good, "", "")
	if status != http.StatusOK || field[string](t, out, "token_type") != "Bearer" {
		t.Fatalf("token: %d %v", status, out)
	}
	denied("code reuse", http.StatusBadRequest, "invalid_grant", good, "", "")
	claims, _ := verifyWithJWKS(t, e, field[string](t, out, "id_token"))
	want := map[string]any{"iss": testOrigin, "sub": owner.id, "aud": client.ID, "email": ada.email, "email_verified": true, "org": org, "nonce": "team-nonce"}
	for name, value := range want {
		if claims[name] != value {
			t.Fatalf("claim %s = %v, want %v", name, claims[name], value)
		}
	}
	if groups, _ := claims["groups"].([]any); len(groups) != 1 || groups[0] != "owner" {
		t.Fatalf("groups = %v", claims["groups"])
	}
	if life := claims["exp"].(float64) - claims["iat"].(float64); life != idTokenTTL.Seconds() {
		t.Fatalf("ID token lives %v seconds", life)
	}
	basic := tokenForm(client, code(owner), verifier)
	basic.Del("client_secret")
	if status, _ := e.token(basic, client.ID, client.Secret); status != http.StatusOK {
		t.Fatalf("Basic client authentication: %d", status)
	}
	// Removing the client ends it.
	last := tokenForm(client, code(owner), verifier)
	if status, _ := e.api(owner, "DELETE", "/v1/orgs/"+org+"/clients/"+client.ID, ""); status != http.StatusNoContent {
		t.Fatalf("remove client: %d", status)
	}
	denied("removed client", http.StatusUnauthorized, "invalid_client", last, "", "")
	// The secret is stored hashed.
	if strings.Contains(allState(t, e), client.Secret) || strings.Contains(allState(t, e), other.Secret) {
		t.Fatal("a client secret is stored in the clear")
	}
}

func TestInviteIsClaimedOnlyByItsVerifiedEmail(t *testing.T) {
	var mailed []string
	e := newEnv(t, teamsOn, func(c *Config) { c.InviteMailer = func(to, org string) { mailed = append(mailed, to+" "+org) } })
	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	invite := func(as *user, email string, role Role) (int, string) {
		code, out := e.api(as, "POST", "/v1/orgs/"+org+"/invites", fmt.Sprintf(`{"email":%q,"role":%q}`, email, role))
		if code != http.StatusCreated {
			return code, ""
		}
		return code, field[inviteView](t, out, "invite").ID
	}
	accept := func(u *user, id string) int {
		code, _ := e.api(u, "POST", "/v1/orgs/"+org+"/invites/"+id+"/accept", "")
		return code
	}
	_, id := invite(owner, "Grace@Example.org", RoleMember)
	if len(mailed) != 1 || mailed[0] != grace.email+" Example Org" {
		t.Fatalf("invite notice: %v", mailed)
	}
	// Someone else who learns the invite id cannot use it.
	thief := e.signIn(ProviderGoogle, mallory)
	if code := accept(thief, id); code != http.StatusNotFound {
		t.Fatalf("invite accepted by the wrong email: %d", code)
	}
	if code, _ := e.api(thief, "GET", "/v1/orgs/"+org, ""); code != http.StatusNotFound {
		t.Fatalf("the wrong email got into the organization: %d", code)
	}
	invited := e.signIn(ProviderGoogle, grace)
	_, mine := e.api(invited, "GET", "/v1/invites", "")
	if list := field[[]inviteView](t, mine, "invites"); len(list) != 1 || list[0].ID != id || list[0].OrgName != "Example Org" {
		t.Fatalf("my invites: %v", list)
	}
	if _, theirs := e.api(thief, "GET", "/v1/invites", ""); len(field[[]inviteView](t, theirs, "invites")) != 0 {
		t.Fatal("an invite is listed for the wrong account")
	}
	if code := accept(invited, id); code != http.StatusOK {
		t.Fatalf("accept: %d", code)
	}
	if code := accept(invited, id); code != http.StatusNotFound {
		t.Fatalf("an invite was used twice: %d", code)
	}

	// Expired and revoked invites are gone.
	late := e.signIn(ProviderGoogle, person{sub: "g-late", email: "late@example.org"})
	_, id = invite(owner, "late@example.org", RoleMember)
	e.clock.Advance(inviteTTL + time.Second)
	if code := accept(late, id); code != http.StatusNotFound {
		t.Fatalf("expired invite accepted: %d", code)
	}
	_, id = invite(owner, "late@example.org", RoleMember)
	if code, _ := e.api(owner, "DELETE", "/v1/orgs/"+org+"/invites/"+id, ""); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	if code := accept(late, id); code != http.StatusNotFound {
		t.Fatalf("revoked invite accepted: %d", code)
	}
	// A new invite to the same address replaces the old one.
	_, old := invite(owner, "late@example.org", RoleMember)
	_, id = invite(owner, "late@example.org", RoleAdmin)
	if code := accept(late, old); code != http.StatusNotFound {
		t.Fatalf("a replaced invite still works: %d", code)
	}
	if code := accept(late, id); code != http.StatusOK {
		t.Fatalf("accept replacement: %d", code)
	}

	// Who may invite whom, and what counts as an address.
	if code, _ := invite(invited, "new@example.org", RoleMember); code != http.StatusForbidden {
		t.Fatalf("a Member invited someone: %d", code)
	}
	if code, _ := invite(late, "new@example.org", RoleOwner); code != http.StatusForbidden {
		t.Fatalf("an Admin offered Owner: %d", code)
	}
	if code, _ := invite(thief, "new@example.org", RoleMember); code != http.StatusNotFound {
		t.Fatalf("an outsider invited someone: %d", code)
	}
	for _, bad := range []string{"miKe@example.org", "not-an-email", ""} {
		if code, _ := invite(owner, bad, RoleMember); code != http.StatusBadRequest {
			t.Fatalf("invite to %q: %d", bad, code)
		}
	}
	if code, _ := invite(owner, "new@example.org", "superuser"); code != http.StatusBadRequest {
		t.Fatalf("invite with an unknown role: %d", code)
	}
	// An invite never lowers a role someone already holds.
	_, id = invite(owner, ada.email, RoleMember)
	if code := accept(owner, id); code != http.StatusOK {
		t.Fatalf("owner accepts a lower invite: %d", code)
	}
	if _, out := e.api(owner, "GET", "/v1/orgs/"+org, ""); field[orgView](t, out, "org").Role != RoleOwner {
		t.Fatal("an invite lowered the Owner's role")
	}
}

func TestRolesAndTheLastOwner(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	admin := e.join(owner, org, grace, RoleAdmin)
	member := e.join(owner, org, person{sub: "g-m", email: "member@example.org"}, RoleMember)
	setRole := func(as *user, target *user, role Role) int {
		code, _ := e.api(as, "PUT", "/v1/orgs/"+org+"/members/"+target.id, fmt.Sprintf(`{"role":%q}`, role))
		return code
	}
	remove := func(as *user, target *user) int {
		code, _ := e.api(as, "DELETE", "/v1/orgs/"+org+"/members/"+target.id, "")
		return code
	}
	for name, got := range map[string]int{
		"last Owner demotes self":  setRole(owner, owner, RoleAdmin),
		"last Owner leaves":        remove(owner, owner),
		"Admin demotes the Owner":  setRole(admin, owner, RoleMember),
		"Admin removes the Owner":  remove(admin, owner),
		"Admin makes self Owner":   setRole(admin, admin, RoleOwner),
		"Member promotes self":     setRole(member, member, RoleAdmin),
		"Member removes the Admin": remove(member, admin),
		"Member deletes the org":   func() int { c, _ := e.api(member, "DELETE", "/v1/orgs/"+org, ""); return c }(),
		"Admin deletes the org":    func() int { c, _ := e.api(admin, "DELETE", "/v1/orgs/"+org, ""); return c }(),
		"Member registers a client": func() int {
			c, _ := e.api(member, "POST", "/v1/orgs/"+org+"/clients", `{"name":"x","redirect_uris":["https://x.example/cb"]}`)
			return c
		}(),
		"Member reads the audit": func() int { c, _ := e.api(member, "GET", "/v1/orgs/"+org+"/audit", ""); return c }(),
	} {
		if got != http.StatusForbidden && got != http.StatusConflict {
			t.Fatalf("%s: %d", name, got)
		}
	}
	if o := e.srv.teams.orgs.get(org); o.owners() != 1 || o.role(owner.id) != RoleOwner || o.role(admin.id) != RoleAdmin || len(o.Members) != 3 {
		t.Fatalf("a refused change changed the organization: %+v", o.Members)
	}
	// Clients must be exact https URLs.
	for _, uri := range []string{"http://team.example/cb", "https://team.example/cb#frag", "https://user:pw@team.example/cb", "commandem://x", "https://team.example/cb?x=1", ""} {
		if code, _ := e.api(owner, "POST", "/v1/orgs/"+org+"/clients", fmt.Sprintf(`{"name":"x","redirect_uris":[%q]}`, uri)); code != http.StatusBadRequest {
			t.Fatalf("client with redirect %q: %d", uri, code)
		}
	}
	// What is allowed.
	if code := setRole(admin, member, RoleAdmin); code != http.StatusNoContent {
		t.Fatalf("Admin promotes a Member: %d", code)
	}
	if code := remove(member, member); code != http.StatusNoContent {
		t.Fatalf("a person leaves: %d", code)
	}
	if code := setRole(owner, admin, RoleOwner); code != http.StatusNoContent {
		t.Fatalf("Owner makes a second Owner: %d", code)
	}
	// With two Owners the last-Owner rule is out of the way, so these are
	// refused by role alone.
	second := e.join(owner, org, person{sub: "g-a2", email: "admin2@example.org"}, RoleAdmin)
	if code := remove(second, owner); code != http.StatusForbidden {
		t.Fatalf("an Admin removed one of two Owners: %d", code)
	}
	if code := setRole(second, owner, RoleMember); code != http.StatusForbidden {
		t.Fatalf("an Admin demoted one of two Owners: %d", code)
	}
	if code := remove(owner, second); code != http.StatusNoContent {
		t.Fatalf("Owner removes an Admin: %d", code)
	}
	if code := remove(owner, owner); code != http.StatusNoContent {
		t.Fatalf("an Owner leaves once there is another: %d", code)
	}
	e.restart()
	if o := e.srv.teams.orgs.get(org); o == nil || len(o.Members) != 1 || o.role(admin.id) != RoleOwner {
		t.Fatalf("after a restart: %+v", o)
	}
}

// Every organization route answers a non-member exactly as it answers for
// an organization that does not exist, and none of them writes a line into
// the organization's audit file.
func TestOutsiderLearnsNothingAndWritesNothing(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	org := e.newOrg(owner, "Example Org")
	client := e.newClient(owner, org)
	_, out := e.api(owner, "POST", "/v1/orgs/"+org+"/invites", `{"email":"someone@example.org","role":"member"}`)
	invite := field[inviteView](t, out, "invite").ID
	outsider := e.signIn(ProviderGoogle, mallory)
	auditFile := filepath.Join(e.cfg.DataDir, "audit", "orgs", org, "audit.jsonl")
	before, _ := os.ReadFile(auditFile)

	missing := strings.Repeat("0", 32)
	routes := []struct{ method, path, body string }{
		{"GET", "/v1/orgs/%s", ""},
		{"DELETE", "/v1/orgs/%s", ""},
		{"POST", "/v1/orgs/%s/invites", `{"email":"x@example.org","role":"member"}`},
		{"DELETE", "/v1/orgs/%s/invites/" + invite, ""},
		{"POST", "/v1/orgs/%s/invites/" + invite + "/accept", ""},
		{"PUT", "/v1/orgs/%s/members/" + owner.id, `{"role":"member"}`},
		{"DELETE", "/v1/orgs/%s/members/" + owner.id, ""},
		{"DELETE", "/v1/orgs/%s/members/" + outsider.id, ""},
		{"POST", "/v1/orgs/%s/clients", `{"name":"x","redirect_uris":["https://x.example/cb"]}`},
		{"DELETE", "/v1/orgs/%s/clients/" + client.ID, ""},
		{"GET", "/v1/orgs/%s/audit", ""},
	}
	// Every signed-in /v1/orgs/{org} route is in the list above.
	if registered := strings.Count(readSource(t, "teams.go"), `/v1/orgs/{org}`); registered != len(routes)-1 {
		t.Fatalf("%d organization routes are registered and %d are checked here: add the new route to this test", registered, len(routes)-1)
	}
	for _, route := range routes {
		real := e.do(call{method: route.method, path: fmt.Sprintf(route.path, org), body: route.body, as: outsider})
		none := e.do(call{method: route.method, path: fmt.Sprintf(route.path, missing), body: route.body, as: outsider})
		if real.Code != http.StatusNotFound || real.Code != none.Code || real.Body.String() != none.Body.String() {
			t.Fatalf("%s %s: real org %d %q, missing org %d %q", route.method, route.path, real.Code, real.Body, none.Code, none.Body)
		}
	}
	for _, path := range []string{"/v1/orgs/../" + org, "/v1/orgs/" + strings.ToUpper(org), "/v1/orgs/" + org + "%2f..%2f" + missing} {
		if w := e.do(call{method: "GET", path: path, as: outsider}); w.Code == http.StatusOK {
			t.Fatalf("%s answered 200", path)
		}
	}
	if _, listed := e.api(outsider, "GET", "/v1/orgs", ""); len(field[[]orgView](t, listed, "orgs")) != 0 {
		t.Fatal("an outsider's organization list is not empty")
	}
	if after, _ := os.ReadFile(auditFile); !bytes.Equal(before, after) {
		t.Fatalf("an outsider wrote to the organization's audit file:\n%s", after[len(before):])
	}
	if o := e.srv.teams.orgs.get(org); len(o.Members) != 1 || len(o.Invites) != 1 || len(o.Clients) != 1 {
		t.Fatalf("an outsider changed the organization: %+v", o)
	}
	// The organization's own audit names accounts by id, never by email.
	if strings.Contains(string(before), "example.org") || !strings.Contains(string(before), `"action":"invite.create"`) {
		t.Fatalf("org audit: %s", before)
	}
	// State-changing calls still need the CSRF token.
	if w := e.do(call{method: "POST", path: "/v1/orgs", body: `{"name":"x"}`, as: owner, noCSRF: true}); w.Code != http.StatusForbidden {
		t.Fatalf("create org without CSRF: %d", w.Code)
	}
}

func readSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSigningKeyRotation(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	client := e.newClient(owner, e.newOrg(owner, "Example Org"))
	verifier := randomToken()
	mint := func() string {
		t.Helper()
		// Sessions end before keys rotate, so sign in again as needed.
		if _, code := e.me(owner); code != http.StatusOK {
			owner = e.signIn(ProviderGoogle, ada)
		}
		_, back := e.authorize(owner, authorizeQuery(client, verifier))
		status, out := e.token(tokenForm(client, back.Get("code"), verifier), "", "")
		if status != http.StatusOK {
			t.Fatalf("token: %d %v", status, out)
		}
		return field[string](t, out, "id_token")
	}
	published := func() int {
		var set struct{ Keys []json.RawMessage }
		json.Unmarshal(e.do(call{method: "GET", path: "/oauth/jwks"}).Body.Bytes(), &set)
		return len(set.Keys)
	}
	_, first := verifyWithJWKS(t, e, mint())
	keyPath := filepath.Join(e.cfg.DataDir, "keys", "signing.json")
	if info, err := os.Stat(keyPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("signing key file: %v", err)
	}
	if jwks := e.do(call{method: "GET", path: "/oauth/jwks"}).Body.String(); strings.Contains(jwks, `"d"`) || strings.Contains(jwks, "pkcs8") {
		t.Fatalf("the key set publishes private material: %s", jwks)
	}
	e.restart()
	if _, kid := verifyWithJWKS(t, e, mint()); kid != first || published() != 1 {
		t.Fatal("a restart changed the signing key")
	}
	e.clock.Advance(keyRotateAge + time.Minute)
	_, second := verifyWithJWKS(t, e, mint())
	if second == first || published() != 2 {
		t.Fatalf("after %s: kid %s -> %s, %d keys published", keyRotateAge, first, second, published())
	}
	e.clock.Advance(keyRetireKeep + time.Minute)
	if published() != 1 {
		t.Fatalf("a retired key is still published after %s", keyRetireKeep)
	}
	// The key file is never quarantined or replaced when it cannot be read.
	e.srv.Close()
	e.srv = nil
	good, _ := os.ReadFile(keyPath)
	os.WriteFile(keyPath, []byte("{"), 0o600)
	if srv, err := New(e.cfg); err == nil {
		srv.Close()
		t.Fatal("started with an unreadable signing key file")
	}
	os.WriteFile(keyPath, good, 0o600)
	os.Chmod(keyPath, 0o644)
	if srv, err := New(e.cfg); err == nil {
		srv.Close()
		t.Fatal("started with a readable signing key file")
	}
	os.Chmod(keyPath, 0o600)
	e.restart()
	// The discovery document names this origin and only what is supported.
	var doc map[string]any
	json.Unmarshal(e.do(call{method: "GET", path: "/.well-known/openid-configuration"}).Body.Bytes(), &doc)
	if doc["issuer"] != testOrigin || doc["jwks_uri"] != testOrigin+"/oauth/jwks" || doc["token_endpoint"] != testOrigin+"/oauth/token" ||
		doc["authorization_endpoint"] != testOrigin+"/oauth/authorize" || fmt.Sprint(doc["code_challenge_methods_supported"]) != "[S256]" {
		t.Fatalf("discovery: %v", doc)
	}
}

func TestDeletingAnAccountLeavesItsOrganizations(t *testing.T) {
	e := newEnv(t, teamsOn)
	owner := e.signIn(ProviderGoogle, ada)
	shared := e.newOrg(owner, "Shared Org")
	alone := e.newOrg(owner, "Solo Org")
	member := e.join(owner, shared, grace, RoleMember)
	remove := func(u *user) int {
		code, _ := e.api(u, "POST", "/v1/account/delete", `{"confirm":"delete"}`)
		return code
	}
	if w := e.do(call{method: "POST", path: "/v1/account/delete", body: `{"confirm":"delete"}`, as: owner}); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "only Owner of Shared Org") {
		t.Fatalf("the only Owner of a shared organization deleted their account: %d %s", w.Code, w.Body)
	}
	if e.srv.accounts.get(owner.id) == nil || e.srv.teams.orgs.get(alone) == nil {
		t.Fatal("a refused deletion removed something")
	}
	if code := remove(member); code != http.StatusNoContent {
		t.Fatalf("member deletes account: %d", code)
	}
	if o := e.srv.teams.orgs.get(shared); len(o.Members) != 1 {
		t.Fatalf("a deleted account is still a member: %+v", o.Members)
	}
	if code := remove(owner); code != http.StatusNoContent {
		t.Fatalf("owner deletes account once alone: %d", code)
	}
	if e.srv.teams.orgs.get(shared) != nil || e.srv.teams.orgs.get(alone) != nil {
		t.Fatal("organizations outlived their last member")
	}
	if state := allState(t, e); strings.Contains(state, "example.org") || strings.Contains(state, "Solo Org") {
		t.Fatalf("deleted accounts and organizations left traces: %s", state)
	}
	// Limits.
	u := e.signIn(ProviderGoogle, ada)
	for i := 0; i < maxOrgsPerAccount; i++ {
		e.newOrg(u, fmt.Sprintf("Org %d", i))
	}
	if code, _ := e.api(u, "POST", "/v1/orgs", `{"name":"One more"}`); code != http.StatusConflict {
		t.Fatalf("organization limit: %d", code)
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", 81), "bad\u0000name"} {
		if code, _ := e.api(u, "POST", "/v1/orgs", fmt.Sprintf(`{"name":%q}`, name)); code != http.StatusBadRequest {
			t.Fatalf("organization named %q: %d", name, code)
		}
	}
}
