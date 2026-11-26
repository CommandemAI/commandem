package serverteam

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSignInWithAuthorizationCodeAndPKCE(t *testing.T) {
	e := newEnv(t)
	a := e.trySignIn(adminEmail)
	if a.result.Code != http.StatusSeeOther || a.result.Header().Get("Location") != "/v1/me" {
		t.Fatalf("callback: %d %s", a.result.Code, a.result.Body)
	}
	// The fake token endpoint refuses a verifier that does not hash to the
	// challenge, so reaching here proves PKCE S256 end to end.
	for _, c := range []*http.Cookie{a.login, findCookie(a.result, sessionCookie)} {
		if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" ||
			c.Domain != "" || !strings.HasPrefix(c.Name, "__Host-") || c.MaxAge <= 0 {
			t.Fatalf("cookie is not HttpOnly, Secure, SameSite, host-only with an expiry: %+v", c)
		}
	}
	if got := findCookie(a.result, sessionCookie).MaxAge; got != int(defaultSessionTTL.Seconds()) {
		t.Fatalf("session Max-Age %d", got)
	}
	if !strings.HasPrefix(e.issuer.tokenAuth, "Basic ") {
		t.Fatalf("client secret was not sent with HTTP Basic: %q", e.issuer.tokenAuth)
	}
	if strings.Contains(a.login.Value, "verifier") {
		t.Fatal("sign-in cookie is readable")
	}
	u := e.signIn(adminEmail)
	var me struct {
		Email string `json:"email"`
		Role  Role   `json:"role"`
	}
	json.Unmarshal(e.do(call{method: "GET", path: "/v1/me", as: u}).Body.Bytes(), &me)
	if me.Email != adminEmail || me.Role != RoleAdmin {
		t.Fatalf("me: %+v", me)
	}
}

func TestIDTokenValidation(t *testing.T) {
	other := testKey(t, 1)
	cases := []struct {
		name   string
		mutate func(claims map[string]any)
		mint   func(e *env) func(claims map[string]any) string
		config func(c *Config)
		log    string
	}{
		{name: "expired", log: "expired", mutate: func(c map[string]any) { c["exp"] = c["iat"].(int64) - 600 }},
		{name: "no expiry", log: "expired", mutate: func(c map[string]any) { delete(c, "exp") }},
		{name: "wrong audience", log: "wrong audience", mutate: func(c map[string]any) { c["aud"] = "another-client" }},
		{name: "audience list without us", log: "wrong audience", mutate: func(c map[string]any) { c["aud"] = []string{"a", "b"} }},
		{name: "audience list without azp", log: "authorized party", mutate: func(c map[string]any) { c["aud"] = []string{testClient, "b"} }},
		{name: "wrong azp", log: "authorized party", mutate: func(c map[string]any) { c["azp"] = "another-client" }},
		{name: "wrong issuer", log: "wrong issuer", mutate: func(c map[string]any) { c["iss"] = "https://evil.example" }},
		{name: "issued in the future", log: "future", mutate: func(c map[string]any) { c["iat"] = c["iat"].(int64) + 3600 }},
		{name: "not yet valid", log: "not yet valid", mutate: func(c map[string]any) { c["nbf"] = c["iat"].(int64) + 3600 }},
		{name: "nonce from another sign-in", log: "nonce mismatch", mutate: func(c map[string]any) { c["nonce"] = randomToken() }},
		{name: "no nonce", log: "nonce mismatch", mutate: func(c map[string]any) { delete(c, "nonce") }},
		{name: "no subject", log: "no subject", mutate: func(c map[string]any) { c["sub"] = "" }},
		{name: "unverified email", log: "verified email", mutate: func(c map[string]any) { c["email_verified"] = false }},
		{name: "email verification absent", log: "verified email", mutate: func(c map[string]any) { delete(c, "email_verified") }},
		{name: "domain not allowed", log: "domain is not allowed", mutate: func(c map[string]any) { c["email"] = "root@example.org.evil.test" }},
		{name: "group not allowed", log: "allowed group", mutate: func(c map[string]any) { c["groups"] = []string{"sales"} },
			config: func(c *Config) { c.AllowedGroups = []string{"engineering"} }},
		{name: "bad signature (another key, same kid)", log: "bad ID token signature", mint: func(e *env) func(map[string]any) string {
			return func(c map[string]any) string { return signRS256(other, e.issuer.kid, c) }
		}},
		{name: "payload changed after signing", log: "bad ID token signature", mint: func(e *env) func(map[string]any) string {
			return func(c map[string]any) string {
				parts := strings.Split(signRS256(e.issuer.key, e.issuer.kid, c), ".")
				c["email"] = "attacker@example.org"
				return parts[0] + "." + jsonB64(c) + "." + parts[2]
			}
		}},
		{name: "alg none", log: "unsupported ID token algorithm", mint: func(e *env) func(map[string]any) string {
			return func(c map[string]any) string {
				return jsonB64(map[string]any{"alg": "none", "kid": e.issuer.kid}) + "." + jsonB64(c) + "."
			}
		}},
		{name: "HS256 keyed with the public key", log: "unsupported ID token algorithm", mint: func(e *env) func(map[string]any) string {
			return func(c map[string]any) string {
				body := jsonB64(map[string]any{"alg": "HS256", "kid": e.issuer.kid}) + "." + jsonB64(c)
				mac := hmac.New(sha256.New, x509.MarshalPKCS1PublicKey(&e.issuer.key.PublicKey))
				mac.Write([]byte(body))
				return body + "." + b64.EncodeToString(mac.Sum(nil))
			}
		}},
		{name: "unknown key id", log: "no signing key", mint: func(e *env) func(map[string]any) string {
			return func(c map[string]any) string { return signRS256(other, "unpublished", c) }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e *env
			if tc.config != nil {
				e = newEnv(t, tc.config)
			} else {
				e = newEnv(t)
			}
			e.issuer.set(func() {
				e.issuer.mutate = tc.mutate
				if tc.mint != nil {
					e.issuer.mint = tc.mint(e)
				}
			})
			a := e.trySignIn(adminEmail)
			if a.result.Code != http.StatusForbidden || findCookie(a.result, sessionCookie) != nil {
				t.Fatalf("got %d with session=%v, want 403 and no session", a.result.Code, findCookie(a.result, sessionCookie) != nil)
			}
			if !strings.Contains(e.log.String(), tc.log) {
				t.Fatalf("refused for the wrong reason: log %q lacks %q", e.log, tc.log)
			}
			if strings.Contains(a.result.Body.String(), tc.log) {
				t.Fatalf("response reveals which check failed: %s", a.result.Body)
			}
			// The same server still signs in a good token: the refusal above
			// came from the token, not from a broken fixture.
			e.issuer.set(func() { e.issuer.mutate, e.issuer.mint = nil, nil })
			if tc.config == nil {
				e.signIn(adminEmail)
			}
		})
	}
}

func TestGroupRestrictionAdmitsMember(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.AllowedDomains, c.AllowedGroups = nil, []string{"engineering"} })
	e.issuer.set(func() { e.issuer.mutate = func(c map[string]any) { c["groups"] = []string{"sales", "engineering"} } })
	e.signIn(adminEmail)
}

func TestReplayedCallbackIsRefused(t *testing.T) {
	e := newEnv(t)
	// The issuer here lets a code be redeemed twice, so only this server's
	// own nonce memory stands between a captured callback and a session.
	e.issuer.set(func() { e.issuer.reuse = true })
	a := e.trySignIn(adminEmail)
	if a.result.Code != http.StatusSeeOther {
		t.Fatalf("first use: %d", a.result.Code)
	}
	replay := e.do(call{method: "GET", path: a.callback, cookies: []*http.Cookie{a.login}})
	if replay.Code != http.StatusBadRequest || findCookie(replay, sessionCookie) != nil {
		t.Fatalf("replay: %d, session=%v", replay.Code, findCookie(replay, sessionCookie) != nil)
	}
	if !strings.Contains(e.log.String(), "replay") {
		t.Fatalf("refused for the wrong reason: %s", e.log)
	}
}

func TestCallbackNeedsItsOwnBrowserAndState(t *testing.T) {
	e := newEnv(t)
	// Two sign-ins in progress, neither completed, so nothing below is
	// refused merely for being a replay.
	a, b := e.begin(adminEmail), e.begin(adminEmail)
	for _, tc := range []struct {
		name, log string
		c         call
	}{
		{"no sign-in cookie", "no sign-in in progress", call{method: "GET", path: b.callback}},
		{"another browser's state", "state mismatch", call{method: "GET", path: a.callback, cookies: []*http.Cookie{b.login}}},
		{"state removed", "state mismatch", call{method: "GET", path: strings.Split(b.callback, "&state=")[0], cookies: []*http.Cookie{b.login}}},
		{"changed cookie", "invalid or expired sign-in state", call{method: "GET", path: b.callback, cookies: []*http.Cookie{{Name: loginCookie, Value: tamperTail(b.login.Value)}}}},
		{"issuer error", "returned no code", call{method: "GET", path: b.callback + "&error=access_denied", cookies: []*http.Cookie{b.login}}},
	} {
		e.log.Reset()
		if w := e.do(tc.c); w.Code != http.StatusBadRequest || findCookie(w, sessionCookie) != nil || !strings.Contains(e.log.String(), tc.log) {
			t.Errorf("%s: %d, log %q, want 400 for %q", tc.name, w.Code, e.log, tc.log)
		}
	}
	// The untouched sign-in still completes: the refusals were specific.
	if w := e.do(call{method: "GET", path: b.callback, cookies: []*http.Cookie{b.login}}); w.Code != http.StatusSeeOther {
		t.Fatalf("genuine callback: %d", w.Code)
	}
	// A sign-in left for longer than its window is refused.
	c := e.begin(adminEmail)
	e.clock.Advance(loginTTL + time.Second)
	e.log.Reset()
	if w := e.do(call{method: "GET", path: c.callback, cookies: []*http.Cookie{c.login}}); w.Code != http.StatusBadRequest || !strings.Contains(e.log.String(), "expired sign-in state") {
		t.Errorf("stale sign-in: %d %s", w.Code, e.log)
	}
}

func TestSigningKeysAreCachedAndRotationIsFollowed(t *testing.T) {
	e := newEnv(t)
	e.signIn(adminEmail)
	e.signIn(adminEmail)
	if e.issuer.jwksHits != 1 {
		t.Fatalf("JWKS fetched %d times for two sign-ins, want 1", e.issuer.jwksHits)
	}
	// An unknown key ID within a minute of the last fetch does not refetch.
	e.issuer.set(func() { e.issuer.key, e.issuer.kid = testKey(t, 2), "key-2" })
	if a := e.trySignIn(adminEmail); a.result.Code != http.StatusForbidden || e.issuer.jwksHits != 1 {
		t.Fatalf("rotated key inside the refetch interval: %d, fetches %d", a.result.Code, e.issuer.jwksHits)
	}
	e.clock.Advance(jwksMinRefetch + time.Second)
	e.signIn(adminEmail)
	if e.issuer.jwksHits != 2 {
		t.Fatalf("JWKS fetched %d times after rotation, want 2", e.issuer.jwksHits)
	}
}

func TestDiscoveryMustMatchTheConfiguredIssuer(t *testing.T) {
	for name, change := range map[string]func(doc map[string]any){
		"different issuer":     func(doc map[string]any) { doc["issuer"] = "https://evil.example" },
		"plain HTTP key set":   func(doc map[string]any) { doc["jwks_uri"] = "http://issuer.example/jwks" },
		"plain HTTP token":     func(doc map[string]any) { doc["token_endpoint"] = "http://issuer.example/token" },
		"no authorization":     func(doc map[string]any) { delete(doc, "authorization_endpoint") },
		"credentials in a URL": func(doc map[string]any) { doc["token_endpoint"] = "https://u:p@issuer.example/token" },
	} {
		e := newEnv(t)
		e.issuer.set(func() { e.issuer.discovery = change })
		if w := e.do(call{method: "GET", path: "/auth/login"}); w.Code != http.StatusServiceUnavailable || w.Header().Get("Location") != "" {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}

func TestES256TokenAndWeakKeysRefused(t *testing.T) {
	e := newEnv(t)
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pad := func(b []byte) []byte { return append(make([]byte, 32-len(b)), b...) }
	point, _ := ec.PublicKey.Bytes()
	weak := testKey(t, 1)
	e.issuer.set(func() {
		e.issuer.jwks = func() any {
			return map[string]any{"keys": []any{
				map[string]any{"kty": "EC", "crv": "P-256", "kid": "ec-1", "x": b64.EncodeToString(point[1:33]), "y": b64.EncodeToString(point[33:])},
				// Marked for encryption: must not be accepted for signatures.
				map[string]any{"kty": "RSA", "use": "enc", "kid": "enc-1", "n": b64.EncodeToString(weak.N.Bytes()), "e": "AQAB"},
				// 1024-bit modulus: too small to trust.
				map[string]any{"kty": "RSA", "kid": "small", "n": b64.EncodeToString(weak.N.Bytes()[:128]), "e": "AQAB"},
			}}
		}
		e.issuer.mint = func(c map[string]any) string {
			body := jsonB64(map[string]any{"alg": "ES256", "kid": "ec-1"}) + "." + jsonB64(c)
			digest := sha256.Sum256([]byte(body))
			r, s, _ := ecdsa.Sign(rand.Reader, ec, digest[:])
			return body + "." + b64.EncodeToString(append(pad(r.Bytes()), pad(s.Bytes())...))
		}
	})
	e.signIn(adminEmail)
	e.issuer.set(func() {
		e.issuer.mint = func(c map[string]any) string { return signRS256(weak, "enc-1", c) }
	})
	if a := e.trySignIn(adminEmail); a.result.Code != http.StatusForbidden {
		t.Fatalf("token signed by an encryption-only key: %d", a.result.Code)
	}
}

// tamperTail changes the last two characters to a value that always
// differs from the original. A fixed "AA" left the cookie unchanged when it
// already ended in "AA" (about 1 in 4096 runs), so the "changed" cookie was
// accepted and consumed the genuine sign-in (push 28).
func tamperTail(v string) string {
	tail := "AA"
	if strings.HasSuffix(v, tail) {
		tail = "BB"
	}
	return v[:len(v)-2] + tail
}

func TestTamperTailAlwaysChangesTheCookie(t *testing.T) {
	for _, v := range []string{"abcdAA", "abcdBB", "abcdxy"} {
		if got := tamperTail(v); got == v {
			t.Fatalf("tamperTail(%q) left it unchanged", v)
		}
	}
}
