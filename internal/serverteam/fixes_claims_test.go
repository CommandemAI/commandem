package serverteam

import (
	"net/http"
	"strings"
	"testing"
)

// F1: the Google issuer signs in personal accounts on a company address, so
// an email-domain list alone does not prove organization membership there.
func TestGoogleIssuerNeedsTheHostedDomainClaim(t *testing.T) {
	e := newEnv(t)
	e.srv.Close()
	e.srv = nil
	start := func(change func(*Config)) error {
		cfg := e.cfg
		cfg.Issuer = "https://accounts.google.com"
		change(&cfg)
		srv, err := New(cfg)
		if err == nil {
			srv.Close()
		}
		return err
	}
	if err := start(func(*Config) {}); err == nil || !strings.Contains(err.Error(), "--required-claim hd=") {
		t.Fatalf("Google issuer with only an email-domain list: %v, want a refusal that names --required-claim hd=", err)
	}
	if err := start(func(c *Config) { c.RequiredClaims = []string{"locale=en"} }); err == nil {
		t.Fatal("Google issuer started with a required claim that is not hd")
	}
	if err := start(func(c *Config) { c.RequiredClaims = []string{"hd=example.org"} }); err != nil {
		t.Fatalf("Google issuer with hd required: %v", err)
	}
	for _, bad := range [][]string{{"hd"}, {"=example.org"}, {"hd="}, {"hd=a.example", "hd=b.example"}} {
		if err := start(func(c *Config) { c.RequiredClaims = bad }); err == nil || !strings.Contains(err.Error(), "--required-claim") {
			t.Errorf("required claims %q: %v, want a refusal", bad, err)
		}
	}
	e.restart()
}

func TestRequiredClaimIsCheckedAtSignIn(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.RequiredClaims = []string{"hd=example.org"} })
	for name, hd := range map[string]any{"no hd (a personal account)": nil, "another organization": "other.example",
		"a list": []string{"example.org"}, "a prefix": "example.organic"} {
		e.issuer.set(func() {
			e.issuer.mutate = func(claims map[string]any) {
				if hd != nil {
					claims["hd"] = hd
				}
			}
		})
		if a := e.trySignIn(adminEmail); a.result.Code != http.StatusForbidden || findCookie(a.result, sessionCookie) != nil {
			t.Errorf("%s: %d, want 403 and no session", name, a.result.Code)
		}
	}
	if !strings.Contains(e.log.String(), `required claim "hd"`) {
		t.Fatalf("log does not name the cause: %s", e.log)
	}
	e.issuer.set(func() { e.issuer.mutate = func(claims map[string]any) { claims["hd"] = "example.org" } })
	e.signIn(adminEmail)
}
