package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeClaudeAuthStatus pins COMMANDEM_CLAUDE_BIN to a script that prints
// statusJSON for `claude auth status --json` (and records its argv).
func fakeClaudeAuthStatus(t *testing.T, statusJSON string) {
	t.Helper()
	dir := t.TempDir()
	statusFile := filepath.Join(dir, "status.json")
	if err := os.WriteFile(statusFile, []byte(statusJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1 $2 $3\" = \"auth status --json\" ]; then cat " + shellQuoteTest(statusFile) + "; exit 0; fi\n" +
		"exit 9\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
}

func shellQuoteTest(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

const (
	secretEmail = "person@example.com"
	secretOrgID = "0f1e2d3c-org-id-must-not-leak"
)

// TestClaudeAccountBillingKind covers each `claude auth status --json` shape
// through both public surfaces (account status and model --check-account):
// billing_kind is derived, org_name is passed through, and the email and
// organization id never cross the boundary.
func TestClaudeAccountBillingKind(t *testing.T) {
	cases := []struct {
		name, status, wantKind, wantOrg string
	}{
		{"subscription", `{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"` + secretEmail +
			`","orgId":"` + secretOrgID + `","orgName":"Acme Max","subscriptionType":"max"}`, "subscription", "Acme Max"},
		{"console-managed-key", `{"loggedIn":true,"authMethod":"console","apiProvider":"firstParty","apiKeySource":"/login managed key","email":"` + secretEmail +
			`","orgId":"` + secretOrgID + `","orgName":"Acme API","subscriptionType":null}`, "api_credits", "Acme API"},
		{"env-api-key", `{"loggedIn":true,"authMethod":"api_key","apiKeySource":"ANTHROPIC_API_KEY","subscriptionType":null}`, "api_credits", ""},
		{"neither", `{"loggedIn":true,"authMethod":"third_party","apiProvider":"bedrock","subscriptionType":null}`, "unknown", ""},
		{"key-and-plan", `{"loggedIn":true,"authMethod":"claude.ai","apiKeySource":"ANTHROPIC_API_KEY","subscriptionType":"max"}`, "api_credits", ""},
		{"key-source-none", `{"loggedIn":true,"authMethod":"claude.ai","apiKeySource":"none","subscriptionType":null}`, "unknown", ""},
		{"email-org", `{"loggedIn":true,"authMethod":"claude.ai","orgName":"` + secretEmail + `'s Organization","subscriptionType":"pro"}`, "subscription", ""},
		{"name-org", `{"loggedIn":true,"authMethod":"claude.ai","orgName":"Pat Example’s Individual Org","subscriptionType":"pro"}`, "subscription", ""},
		{"name-org-ascii", `{"loggedIn":true,"authMethod":"claude.ai","orgName":"Pat Example's INDIVIDUAL ORG","subscriptionType":"pro"}`, "subscription", ""},
	}
	for _, tc := range cases {
		for _, surface := range [][]string{
			{"account", "--agent", "claude", "status", "--json"},
			{"model", "--agent", "claude", "--check-account"},
		} {
			t.Run(tc.name+"/"+surface[0], func(t *testing.T) {
				t.Setenv("COMMANDEM_HOME", t.TempDir())
				t.Setenv("CLAUDE_CONFIG_DIR", "")
				fakeClaudeAuthStatus(t, tc.status)
				code, out := execVerb(t, surface...)
				if code != 0 {
					t.Fatalf("code=%d out=%s", code, out)
				}
				var report map[string]any
				if err := json.Unmarshal([]byte(out), &report); err != nil {
					t.Fatalf("not JSON: %v: %s", err, out)
				}
				org, hasOrg := report["org_name"]
				if report["billing_kind"] != tc.wantKind || hasOrg != (tc.wantOrg != "") || (hasOrg && org != tc.wantOrg) {
					t.Fatalf("billing_kind=%v org_name=%v, want %s/%q", report["billing_kind"], org, tc.wantKind, tc.wantOrg)
				}
				if strings.Contains(out, secretEmail) || strings.Contains(out, secretOrgID) || strings.Contains(out, "Pat Example") {
					t.Fatalf("identity leaked into output: %s", out)
				}
			})
		}
	}
}

// TestClaudeAccountMalformedStatus: unparseable native output fails the
// check with a non-zero exit and leaves stdout clean.
func TestClaudeAccountMalformedStatus(t *testing.T) {
	for _, surface := range [][]string{
		{"account", "--agent", "claude", "status", "--json"},
		{"model", "--agent", "claude", "--check-account"},
	} {
		t.Run(surface[0], func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			fakeClaudeAuthStatus(t, `{"loggedIn":true,"orgName":`)
			code, stdout := execVerbStdout(t, surface...)
			if code == 0 {
				t.Fatalf("code=0 for malformed status, stdout=%s", stdout)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Fatalf("stdout not clean: %q", stdout)
			}
		})
	}
}

// execVerbStdout is execVerb with stdout captured alone (stderr discarded),
// so a test can assert the --json clean-stdout-on-failure contract.
func execVerbStdout(t *testing.T, args ...string) (code int, stdout string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devnull.Close()
	os.Stdout, os.Stderr = w, devnull
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()

	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()

	w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	stdout = <-done

	var ee *exitErr
	switch {
	case errors.As(runErr, &ee):
		code = ee.code
	case runErr != nil:
		code = 1
	}
	return code, stdout
}
