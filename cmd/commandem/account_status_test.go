package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// These are injected fixtures, not certification of live Claude CLI schemas.
// Billing and organization expectations retain the accepted API-first, trimmed
// nonempty/non-none source policy and personal-organization privacy filter.
// Optional metadata type errors must not invalidate the existing auth fields.
func TestClaudeAccountStatusBillingFixtureContract(t *testing.T) {
	cases := []struct {
		name   string
		fields map[string]any
		kind   string
		plan   string
		org    string
	}{
		{"subscription", map[string]any{"subscriptionType": "max", "orgName": "Fixture organization"}, "subscription", "max", "Fixture organization"},
		{"explicit_null_managed_key", map[string]any{"subscriptionType": nil, "apiKeySource": "/login managed key", "orgName": "Fixture organization"}, "api_credits", "", "Fixture organization"},
		{"api_key_precedes_subscription", map[string]any{"subscriptionType": "pro", "apiKeySource": "/login managed key"}, "api_credits", "pro", ""},
		{"unknown_missing_fields", map[string]any{}, "unknown", "", ""},
		{"unknown_null_source", map[string]any{"subscriptionType": nil, "apiKeySource": nil}, "unknown", "", ""},
		{"unknown_empty_source", map[string]any{"subscriptionType": nil, "apiKeySource": ""}, "unknown", "", ""},
		{"nonempty_source_is_api_credits", map[string]any{"subscriptionType": nil, "apiKeySource": "fixture-key-helper"}, "api_credits", "", ""},
		{"trimmed_source_is_api_credits", map[string]any{"subscriptionType": nil, "apiKeySource": " /login managed key "}, "api_credits", "", ""},
		{"missing_subscription_still_api_credits", map[string]any{"apiKeySource": "/login managed key"}, "api_credits", "", ""},
		{"empty_subscription_still_api_credits", map[string]any{"subscriptionType": "", "apiKeySource": "/login managed key"}, "api_credits", "", ""},
		{"empty_org_omitted", map[string]any{"subscriptionType": "pro", "orgName": ""}, "subscription", "pro", ""},
		{"none_source_is_unknown", map[string]any{"subscriptionType": nil, "apiKeySource": "none"}, "unknown", "", ""},
		{"trimmed_casefold_none_preserves_plan", map[string]any{"subscriptionType": "pro", "apiKeySource": " NoNe "}, "subscription", "pro", ""},
		{"blank_source_is_unknown", map[string]any{"subscriptionType": nil, "apiKeySource": " \t "}, "unknown", "", ""},
		{"blank_org_omitted", map[string]any{"subscriptionType": "pro", "orgName": " \t "}, "subscription", "pro", ""},
		{"email_org_omitted", map[string]any{"subscriptionType": "pro", "orgName": "synthetic-email-canary@example.invalid Organization"}, "subscription", "pro", ""},
		{"personal_org_ascii_omitted", map[string]any{"subscriptionType": "pro", "orgName": "synthetic-person-canary's ORGANIZATION"}, "subscription", "pro", ""},
		{"personal_org_curly_omitted", map[string]any{"subscriptionType": "pro", "orgName": "synthetic-person-canary’s Individual Org"}, "subscription", "pro", ""},
		{"safe_org_trimmed", map[string]any{"subscriptionType": "pro", "orgName": " Fixture organization "}, "subscription", "pro", "Fixture organization"},
		{"source_number_preserves_org", map[string]any{"subscriptionType": nil, "apiKeySource": 42, "orgName": "Fixture organization"}, "unknown", "", "Fixture organization"},
		{"source_number_preserves_plan_and_org", map[string]any{"subscriptionType": "pro", "apiKeySource": 42, "orgName": "Fixture organization"}, "subscription", "pro", "Fixture organization"},
		{"source_bool_preserves_org", map[string]any{"subscriptionType": nil, "apiKeySource": true, "orgName": "Fixture organization"}, "unknown", "", "Fixture organization"},
		{"source_bool_preserves_plan_and_org", map[string]any{"subscriptionType": "pro", "apiKeySource": true, "orgName": "Fixture organization"}, "subscription", "pro", "Fixture organization"},
		{"source_object_preserves_org", map[string]any{"subscriptionType": nil, "apiKeySource": map[string]any{"value": "synthetic-optional-source-canary"}, "orgName": "Fixture organization"}, "unknown", "", "Fixture organization"},
		{"source_object_preserves_plan_and_org", map[string]any{"subscriptionType": "pro", "apiKeySource": map[string]any{"value": "synthetic-optional-source-canary"}, "orgName": "Fixture organization"}, "subscription", "pro", "Fixture organization"},
		{"source_array_preserves_org", map[string]any{"subscriptionType": nil, "apiKeySource": []string{"synthetic-optional-source-canary"}, "orgName": "Fixture organization"}, "unknown", "", "Fixture organization"},
		{"source_array_preserves_plan_and_org", map[string]any{"subscriptionType": "pro", "apiKeySource": []string{"synthetic-optional-source-canary"}, "orgName": "Fixture organization"}, "subscription", "pro", "Fixture organization"},
		{"org_number_preserves_api_and_plan", map[string]any{"subscriptionType": "pro", "apiKeySource": "/login managed key", "orgName": 42}, "api_credits", "pro", ""},
		{"org_bool_preserves_api_and_plan", map[string]any{"subscriptionType": "pro", "apiKeySource": "/login managed key", "orgName": true}, "api_credits", "pro", ""},
		{"org_object_preserves_api_and_plan", map[string]any{"subscriptionType": "pro", "apiKeySource": "/login managed key", "orgName": map[string]any{"value": "synthetic-org-name-canary"}}, "api_credits", "pro", ""},
		{"org_array_preserves_api_and_plan", map[string]any{"subscriptionType": "pro", "apiKeySource": "/login managed key", "orgName": []string{"synthetic-org-name-canary"}}, "api_credits", "pro", ""},
		{"both_optional_invalid_no_plan", map[string]any{"subscriptionType": nil, "apiKeySource": 42, "orgName": []string{"synthetic-org-name-canary"}}, "unknown", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := map[string]any{
				"loggedIn": true, "authMethod": "fixture-method",
				"email": "synthetic-email-canary", "orgId": "synthetic-org-id-canary",
				"organization": map[string]any{"name": "synthetic-nested-org-canary", "id": "synthetic-nested-id-canary"},
				"accessToken":  "synthetic-credential-canary",
			}
			for key, value := range tc.fields {
				fixture[key] = value
			}
			body, err := json.Marshal(fixture)
			if err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := accountStatusFixtureCall(t, string(body), 0)
			if code != 0 || stderr != "" {
				t.Fatalf("healthy injected auth status failed: code=%d stderr_bytes=%d", code, len(stderr))
			}
			var report map[string]any
			if err := json.Unmarshal([]byte(stdout), &report); err != nil {
				t.Fatalf("status was not one JSON object: %v", err)
			}
			if report["agent"] != "claude" || report["logged_in"] != true || report["account"] != "fixture-account" || report["method"] != "fixture-method" || report["plan"] != tc.plan {
				t.Error("existing admitted agent/login/account/method/plan fields changed")
			}
			if got, ok := report["billing_kind"].(string); !ok || got != tc.kind {
				t.Errorf("billing_kind=%q present_string=%v, want %q", got, ok, tc.kind)
			}
			if tc.org != "" {
				if report["org_name"] != tc.org {
					t.Error("provider-declared orgName was not projected as org_name")
				}
			} else if _, present := report["org_name"]; present {
				t.Error("org_name must be omitted without a nonempty string orgName")
			}
			accountStatusSafeProjection(t, report, stdout+stderr)
		})
	}
}

func TestClaudeAccountStatusFailuresRemainTruthfulAndContentFree(t *testing.T) {
	cases := []struct {
		name string
		body string
		exit int
	}{
		{"native_failure", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","accessToken":"synthetic-credential-canary"}`, 9},
		{"malformed_json", "not-json synthetic-auth-body-canary", 0},
		{"logged_out", `{"loggedIn":false,"email":"synthetic-email-canary"}`, 0},
		{"ill_typed_login", `{"loggedIn":"true","accessToken":"synthetic-credential-canary"}`, 0},
		{"ill_typed_existing_method", `{"loggedIn":true,"authMethod":42}`, 0},
		{"ill_typed_existing_plan", `{"loggedIn":true,"subscriptionType":42}`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := accountStatusFixtureCall(t, tc.body, tc.exit)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "sign-in could not be confirmed") {
				t.Errorf("auth refusal must retain exit1/empty stdout/truthful status: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
			}
			accountStatusNoPrivateCanaries(t, stdout+stderr)
		})
	}
}

func accountStatusFixtureCall(t *testing.T, body string, exit int) (int, string, string) {
	t.Helper()
	home := t.TempDir()
	profile := filepath.Join(home, "fixture-profile")
	supportDir := filepath.Join(home, "support")
	for _, path := range []string{profile, supportDir} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	arguments := filepath.Join(home, "arguments.txt")
	calls := filepath.Join(home, "calls.txt")
	profileReceipt := filepath.Join(home, "profile.txt")
	quote := func(text string) string { return "'" + strings.ReplaceAll(text, "'", "'\\''") + "'" }
	script := fmt.Sprintf("#!/bin/sh\numask 077\nprintf 'called\\n' >> %s\nprintf '%%s\\n' \"$@\" > %s\nprintf '%%s' \"${CLAUDE_CONFIG_DIR-}\" > %s\n/bin/cat <<'COMMANDEM_ACCOUNT_STATUS_FIXTURE'\n%s\nCOMMANDEM_ACCOUNT_STATUS_FIXTURE\n", quote(calls), quote(arguments), quote(profileReceipt), body)
	if exit != 0 {
		script += "printf '%s\\n' 'synthetic-auth-body-canary' >&2\n"
	}
	script += fmt.Sprintf("exit %d\n", exit)
	bin := filepath.Join(home, "fake-claude-status")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	t.Setenv("COMMANDEM_NO_ROADMAP_AUTOSYNC", "1")
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
	stdoutFile, err := os.CreateTemp(home, "stdout-")
	if err != nil {
		t.Fatal(err)
	}
	defer stdoutFile.Close()
	stderrFile, err := os.CreateTemp(home, "stderr-")
	if err != nil {
		t.Fatal(err)
	}
	defer stderrFile.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdoutFile, stderrFile
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := cmdCheckProviderAccountAt(context.Background(), "claude", profile, "fixture-account")
	read := func(file *os.File) string {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	readPath := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("fake auth receiver did not publish delivery receipt: %v", err)
		}
		return string(data)
	}
	if got := strings.Split(strings.TrimSuffix(readPath(arguments), "\n"), "\n"); !reflect.DeepEqual(got, []string{"auth", "status", "--json"}) {
		t.Fatalf("fake auth receiver arguments=%v", got)
	}
	if readPath(calls) != "called\n" || readPath(profileReceipt) != profile {
		t.Fatal("fake auth receiver must observe one exact call and the requested private profile root")
	}
	return code, read(stdoutFile), read(stderrFile)
}

func accountStatusSafeProjection(t *testing.T, report map[string]any, output string) {
	t.Helper()
	allowed := map[string]bool{"agent": true, "logged_in": true, "account": true, "method": true, "plan": true, "billing_kind": true, "org_name": true}
	for key := range report {
		if !allowed[key] {
			t.Errorf("unapproved native status field %q escaped the projection", key)
		}
	}
	accountStatusNoPrivateCanaries(t, output)
}

func accountStatusNoPrivateCanaries(t *testing.T, output string) {
	t.Helper()
	for _, canary := range []string{"synthetic-email-canary", "synthetic-org-id-canary", "synthetic-nested-org-canary", "synthetic-nested-id-canary", "synthetic-credential-canary", "synthetic-auth-body-canary", "synthetic-org-name-canary", "synthetic-optional-source-canary", "synthetic-person-canary"} {
		if strings.Contains(output, canary) {
			t.Error("nonprojected private fixture data escaped account status")
		}
	}
}
