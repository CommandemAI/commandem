package main

import (
	"strings"
	"testing"
)

func TestRemoteMCPTokenWithOnlyInvalidToolsFailsClosed(t *testing.T) {
	f := newRemoteFixture(t)
	st, _ := loadRemoteMCPTokens()
	for i := range st.Tokens {
		if st.Tokens[i].Name == "alpha-agent" {
			st.Tokens[i].Tools = []string{"commandem_open", "bogus", "plugin_x"}
		}
	}
	if err := saveRemoteMCPTokens(st); err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", f.alpha, toolCall("commandem_status", `{}`), nil)
	if rec.Code != 401 {
		t.Fatalf("a token whose tools are all invalid must be refused, got %d", rec.Code)
	}
}

func TestRemoteMCPUnauthenticatedFloodCannotExhaustATokenBudget(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	// Behind a tunnel every client shares one source address. A flood with no
	// valid token must not lock out the real client.
	limited := 0
	for i := 0; i < 400; i++ {
		if rec := f.do("POST", "cmdmcp_guess", body, nil); rec.Code == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("unauthenticated failures are not rate limited at all")
	}
	if rec := f.do("POST", f.alpha, body, nil); rec.Code != 200 {
		t.Fatalf("valid token locked out by an unauthenticated flood: %d", rec.Code)
	}
}

func TestRemoteMCPAuthenticatedTrafficIsLimitedPerToken(t *testing.T) {
	f := newRemoteFixture(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	got429 := false
	for i := 0; i < remoteMCPRatePerMin+20; i++ {
		if rec := f.do("POST", f.alpha, body, nil); rec.Code == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("a valid token is not rate limited")
	}
	if rec := f.do("POST", f.beta, body, nil); rec.Code != 200 {
		t.Fatalf("one token's budget must not drain another's: %d", rec.Code)
	}
}

func TestRemoteMCPUnauthenticatedCallerLearnsNothingFromGates(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	// A bad Origin without a token is 401, not 403 (no gate oracle).
	if rec := f.do("POST", "", body, map[string]string{"Origin": "https://evil.example"}); rec.Code != 401 {
		t.Fatalf("bad origin, no token: want 401 got %d", rec.Code)
	}
	// The 403 "disabled" gate also answers after auth.
	f.srv.allowDispatch = false
	if rec := f.do("POST", "", body, nil); rec.Code != 401 {
		t.Fatalf("disabled, no token: want 401 got %d", rec.Code)
	}
	// An authenticated caller does see the gates.
	if rec := f.do("POST", f.alpha, body, nil); rec.Code != 403 {
		t.Fatalf("disabled, valid token: want 403 got %d", rec.Code)
	}
	f.srv.allowDispatch = true
	if rec := f.do("POST", f.alpha, body, map[string]string{"Origin": "https://evil.example"}); rec.Code != 403 {
		t.Fatalf("bad origin, valid token: want 403 got %d", rec.Code)
	}
}

func TestRemoteMCPExposureRefusesPlainHTTPOffLoopback(t *testing.T) {
	cases := []struct {
		name                                  string
		loopback, external, insecure, withTLS bool
		wantErr                               bool
	}{
		{"loopback plain ok", true, false, false, false, false},
		{"external needs the flag", false, false, false, true, true},
		{"external plain http refused", false, true, false, false, true},
		{"external with tls ok", false, true, false, true, false},
		{"external explicit insecure ok", false, true, true, false, false},
	}
	for _, c := range cases {
		err := remoteMCPExposureError(c.loopback, c.external, c.insecure, c.withTLS)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", c.name, err, c.wantErr)
		}
	}
	if err := remoteMCPExposureError(false, true, false, false); err == nil || !strings.Contains(err.Error(), "--insecure-http") {
		t.Errorf("refusal must name the opt-out: %v", err)
	}
}
