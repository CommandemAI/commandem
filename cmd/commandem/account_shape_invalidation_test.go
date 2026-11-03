package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agents"
)

func shapeTestEnv(t *testing.T, logoutOK bool, statusJSON string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	dir := t.TempDir()
	status := filepath.Join(dir, "status.json")
	if err := os.WriteFile(status, []byte(statusJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	logout := "exit 9"
	if logoutOK {
		logout = "exit 0"
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1 $2 $3\" = \"auth status --json\" ]; then cat " + shellQuoteTest(status) + "; exit 0; fi\n" +
		"if [ \"$1 $2\" = \"auth logout\" ]; then " + logout + "; fi\n" +
		"exit 9\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	orig := openProviderSignIn
	openProviderSignIn = func(string, string, actions.SignInOptions) int { return 0 }
	t.Cleanup(func() { openProviderSignIn = orig })
}

func seedShape(t *testing.T, account string) {
	t.Helper()
	w := map[string]agents.RateWindowUsage{"seven_day": {UsedPercentage: 1, ResetsAt: time.Now().Add(time.Hour).Unix()}}
	agents.ObserveClaudeWindows(account, w, 0, time.Now())
	if _, err := os.Stat(agents.ClaudeWindowShapePath(account)); err != nil {
		t.Fatalf("seed for %q wrote no evidence: %v", account, err)
	}
}

func shapeGone(t *testing.T, account string) bool {
	t.Helper()
	_, err := os.Stat(agents.ClaudeWindowShapePath(account))
	return os.IsNotExist(err)
}

// Sign-in and sign-out end an evidence epoch: a different login may have a
// different plan, and the old absences must not describe it.
func TestAccountSignInOutRemoveInvalidateWindowShape(t *testing.T) {
	shapeTestEnv(t, true, `{"loggedIn":true}`)
	if code, out := execVerb(t, "account", "--agent", "claude", "add", "work"); code != 0 {
		t.Fatalf("add: %d %s", code, out)
	}
	for _, c := range []struct {
		name    string
		account string
		args    []string
	}{
		{"named login", "work", []string{"account", "--agent", "claude", "login", "work"}},
		{"named logout", "work", []string{"account", "--agent", "claude", "logout", "work"}},
		{"named remove", "work", []string{"account", "--agent", "claude", "remove", "work"}},
		{"legacy console login", "default", []string{"account", "login", "--console"}},
		{"legacy logout", "default", []string{"account", "logout"}},
	} {
		seedShape(t, c.account)
		if code, out := execVerb(t, c.args...); code != 0 {
			t.Fatalf("%s: code=%d %s", c.name, code, out)
		}
		if !shapeGone(t, c.account) {
			t.Errorf("%s left window-shape evidence behind", c.name)
		}
	}
}

func TestFailedLogoutKeepsWindowShapeEvidence(t *testing.T) {
	shapeTestEnv(t, false, `{"loggedIn":true}`)
	seedShape(t, "default")
	if code, _ := execVerb(t, "account", "logout"); code == 0 {
		t.Fatal("fake logout should fail")
	}
	if shapeGone(t, "default") {
		t.Fatal("a failed logout must not discard evidence")
	}
}

// check-account feeds the verbatim plan; a change starts a new epoch.
func TestCheckAccountPlanChangeStartsNewShapeEpoch(t *testing.T) {
	shapeTestEnv(t, true, `{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"max"}`)
	run := func() {
		if code, out := execVerb(t, "model", "--agent", "claude", "--check-account"); code != 0 {
			t.Fatalf("check-account: %d %s", code, out)
		}
	}
	run()
	seedShape(t, "default")
	run()
	if agents.LoadWindowShape("default", time.Now()).Observations != 1 {
		t.Fatal("an unchanged plan must keep the evidence")
	}
	bin := os.Getenv("COMMANDEM_CLAUDE_BIN")
	status := filepath.Join(filepath.Dir(bin), "status.json")
	if err := os.WriteFile(status, []byte(`{"loggedIn":true,"authMethod":"claude.ai","subscriptionType":"ultra"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	if s := agents.LoadWindowShape("default", time.Now()); s.Observations != 0 || s.Plan != "ultra" {
		t.Fatalf("plan change must start a new epoch carrying the verbatim plan: %+v", s)
	}
}
