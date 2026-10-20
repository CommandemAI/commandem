package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func accountStatusPublicRoutes() []struct {
	name string
	args []string
} {
	return []struct {
		name string
		args []string
	}{
		{"account", []string{"account", "--agent", "claude", "status", "--json"}},
		{"model", []string{"model", "--agent", "claude", "--check-account", "--json"}},
	}
}

func TestAccountStatusClaudeBillingProjection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body string
		kind string
		plan string
		org  string
	}{
		{"subscription", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"max","orgName":"Fixture organization","email":"synthetic-email-canary","orgId":"synthetic-org-id-canary","accessToken":"synthetic-credential-canary"}`, "subscription", "max", "Fixture organization"},
		{"managed_key", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":null,"apiKeySource":"/login managed key","orgName":"Fixture organization"}`, "api_credits", "", "Fixture organization"},
		{"api_precedes_subscription", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","apiKeySource":"/login managed key"}`, "api_credits", "pro", ""},
		{"nonempty_source", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":null,"apiKeySource":"fixture-key-source","organization":{"name":"synthetic-nested-org-canary","id":"synthetic-nested-id-canary"},"email":"synthetic-email-canary","orgId":"synthetic-org-id-canary"}`, "api_credits", "", ""},
		{"trimmed_source_and_org", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","apiKeySource":" /login managed key ","orgName":"  Fixture organization  "}`, "api_credits", "pro", "Fixture organization"},
		{"missing_subscription", `{"loggedIn":true,"authMethod":"fixture-method","apiKeySource":"/login managed key"}`, "api_credits", "", ""},
		{"empty_subscription", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"","apiKeySource":"/login managed key"}`, "api_credits", "", ""},
		{"missing_source", `{"loggedIn":true,"authMethod":"fixture-method"}`, "unknown", "", ""},
		{"null_source_and_org", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":null,"apiKeySource":null,"orgName":null}`, "unknown", "", ""},
		{"empty_source_and_org", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":null,"apiKeySource":"","orgName":""}`, "unknown", "", ""},
		{"none_source_preserves_subscription", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","apiKeySource":" NoNe "}`, "subscription", "pro", ""},
		{"whitespace_source_and_plan", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"  ","apiKeySource":"  ","orgName":"  "}`, "unknown", "  ", ""},
		{"email_org_omitted", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","orgName":"synthetic-private-org-canary@example.invalid"}`, "subscription", "pro", ""},
		{"personal_org_ascii_omitted", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","orgName":" synthetic-private-org-canary's ORGANIZATION "}`, "subscription", "pro", ""},
		{"personal_org_curly_omitted", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","orgName":"synthetic-private-org-canary’s Individual Org"}`, "subscription", "pro", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range accountStatusPublicRoutes() {
				t.Run(route.name, func(t *testing.T) {
					c := newCLI(t)
					stdout, stderr, code := c.accountStatusFixture(tc.body, 0, route.args...)
					assertAccountStatusProjection(t, stdout, stderr, code, tc.kind, tc.plan, tc.org)
				})
			}
		})
	}
}

func TestAccountStatusModelRouteUsesSameSafeProjection(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	stdout, stderr, code := c.accountStatusFixture(`{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":null,"apiKeySource":"/login managed key","orgName":"Fixture organization","email":"synthetic-email-canary","orgId":"synthetic-org-id-canary"}`, 0, "model", "--agent", "claude", "--check-account", "--json")
	assertAccountStatusProjection(t, stdout, stderr, code, "api_credits", "", "Fixture organization")
}

// Each optional field is malformed independently. The other field and admitted
// core metadata must survive; a blanket failure or blanket metadata drop cannot
// satisfy these controls. Values are synthetic and never sent to a provider.
func TestAccountStatusClaudeOptionalMetadataDoesNotInvalidateCore(t *testing.T) {
	t.Parallel()
	values := []struct {
		name string
		json string
	}{
		{"number", `42`},
		{"bool", `true`},
		{"object", `{"name":"synthetic-org-name-canary"}`},
		{"array", `["synthetic-org-name-canary"]`},
	}
	for _, field := range []string{"source", "org"} {
		t.Run(field, func(t *testing.T) {
			for _, value := range values {
				t.Run(value.name, func(t *testing.T) {
					body := fmt.Sprintf(`{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","apiKeySource":%s,"orgName":"Fixture organization"}`, value.json)
					kind, org := "subscription", "Fixture organization"
					if field == "org" {
						body = fmt.Sprintf(`{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","apiKeySource":" /login managed key ","orgName":%s}`, value.json)
						kind, org = "api_credits", ""
					}
					for _, route := range accountStatusPublicRoutes() {
						t.Run(route.name, func(t *testing.T) {
							c := newCLI(t)
							stdout, stderr, code := c.accountStatusFixture(body, 0, route.args...)
							assertAccountStatusProjection(t, stdout, stderr, code, kind, "pro", org)
						})
					}
				})
			}
		})
	}
}

func TestAccountStatusClaudeFailuresDoNotExposeNativeBody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		body string
		exit int
	}{
		{"native_failure", `{"loggedIn":true,"email":"synthetic-email-canary","accessToken":"synthetic-credential-canary"}`, 7},
		{"malformed_status", "synthetic-auth-body-canary", 0},
		{"logged_out", `{"loggedIn":false,"email":"synthetic-email-canary"}`, 0},
		{"ill_typed_login", `{"loggedIn":"true","accessToken":"synthetic-credential-canary"}`, 0},
		{"ill_typed_core_method", `{"loggedIn":true,"authMethod":42}`, 0},
		{"ill_typed_core_plan", `{"loggedIn":true,"subscriptionType":42}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range accountStatusPublicRoutes() {
				t.Run(route.name, func(t *testing.T) {
					c := newCLI(t)
					stdout, stderr, code := c.accountStatusFixture(tc.body, tc.exit, route.args...)
					if code != 1 || stdout != "" || !strings.Contains(stderr, "sign-in could not be confirmed") {
						t.Errorf("refusal must retain exit1/empty stdout/truthful status: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
					}
					assertAccountStatusPrivateCanariesAbsent(t, stdout+stderr)
				})
			}
		})
	}
}

func (c *cli) accountStatusFixture(body string, exit int, args ...string) (string, string, int) {
	c.t.Helper()
	profile := filepath.Join(c.home, "fixture-profile")
	supportDir := filepath.Join(c.home, "support")
	for _, dir := range []string{profile, supportDir} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			c.t.Fatal(err)
		}
	}
	arguments := filepath.Join(c.home, "arguments.txt")
	calls := filepath.Join(c.home, "calls.txt")
	profileReceipt := filepath.Join(c.home, "profile.txt")
	quote := func(text string) string { return "'" + strings.ReplaceAll(text, "'", "'\\''") + "'" }
	script := fmt.Sprintf("#!/bin/sh\numask 077\nprintf 'called\\n' >> %s\nprintf '%%s\\n' \"$@\" > %s\nprintf '%%s' \"${CLAUDE_CONFIG_DIR-}\" > %s\n/bin/cat <<'COMMANDEM_ACCOUNT_STATUS_FIXTURE'\n%s\nCOMMANDEM_ACCOUNT_STATUS_FIXTURE\n", quote(calls), quote(arguments), quote(profileReceipt), body)
	if exit != 0 {
		script += "printf '%s\\n' 'synthetic-auth-body-canary' >&2\n"
	}
	script += fmt.Sprintf("exit %d\n", exit)
	bin := filepath.Join(c.home, "fake-claude-status")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		c.t.Fatal(err)
	}
	stdout, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + supportDir, "COMMANDEM_CLAUDE_BIN=" + bin, "CLAUDE_CONFIG_DIR=" + profile, "COMMANDEM_NO_ROADMAP_AUTOSYNC=1", "COMMANDEM_HOOK_DRYRUN=1"}, args...)
	read := func(path string) string {
		c.t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			c.t.Fatalf("fake auth receiver did not publish delivery receipt: %v", err)
		}
		return string(data)
	}
	if got := strings.Split(strings.TrimSuffix(read(arguments), "\n"), "\n"); !reflect.DeepEqual(got, []string{"auth", "status", "--json"}) {
		c.t.Fatalf("fake auth receiver arguments=%v", got)
	}
	if read(calls) != "called\n" || read(profileReceipt) != profile {
		c.t.Fatal("fake auth receiver must observe one exact call and selected private profile root")
	}
	return stdout, stderr, code
}

func assertAccountStatusProjection(t *testing.T, stdout, stderr string, code int, kind, plan, org string) {
	t.Helper()
	if code != 0 || stderr != "" {
		t.Fatalf("healthy injected auth status failed: code=%d stderr_bytes=%d", code, len(stderr))
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("status was not one JSON object: %v", err)
	}
	if report["agent"] != "claude" || report["logged_in"] != true || report["account"] != "default" || report["method"] != "fixture-method" || report["plan"] != plan {
		t.Error("existing admitted agent/login/account/method/plan fields changed")
	}
	if got, ok := report["billing_kind"].(string); !ok || got != kind {
		t.Errorf("billing_kind=%q present_string=%v, want %q", got, ok, kind)
	}
	if org != "" {
		if report["org_name"] != org {
			t.Error("provider-declared orgName was not projected as org_name")
		}
	} else if _, present := report["org_name"]; present {
		t.Error("org_name must be omitted without a nonempty string orgName")
	}
	allowed := map[string]bool{"agent": true, "logged_in": true, "account": true, "method": true, "plan": true, "billing_kind": true, "org_name": true}
	for key := range report {
		if !allowed[key] {
			t.Errorf("unapproved native status field %q escaped the projection", key)
		}
	}
	assertAccountStatusPrivateCanariesAbsent(t, stdout+stderr)
}

func assertAccountStatusPrivateCanariesAbsent(t *testing.T, output string) {
	t.Helper()
	for _, canary := range []string{"synthetic-email-canary", "synthetic-org-id-canary", "synthetic-nested-org-canary", "synthetic-nested-id-canary", "synthetic-credential-canary", "synthetic-auth-body-canary", "synthetic-org-name-canary", "synthetic-private-org-canary"} {
		if strings.Contains(output, canary) {
			t.Error("nonprojected private fixture data escaped account status")
		}
	}
}
