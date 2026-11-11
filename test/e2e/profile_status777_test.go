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

func init() {
	if os.Getenv("COMMANDEM_PROFILE_STATUS777_RECEIVER") != "e2e" {
		return
	}
	var f profileStatus777Fixture
	data, err := os.ReadFile(os.Getenv("COMMANDEM_PROFILE_STATUS777_FIXTURE"))
	if err != nil || json.Unmarshal(data, &f) != nil {
		os.Exit(91)
	}
	receipt, _ := json.Marshal(profileStatus777Receipt{Args: os.Args[1:], Root: os.Getenv(f.Environment)})
	file, err := os.OpenFile(f.Receipt, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(92)
	}
	_, writeErr := file.Write(append(receipt, '\n'))
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		os.Exit(93)
	}
	fmt.Fprint(os.Stdout, f.Body)
	os.Exit(f.Exit)
}

type profileStatus777Fixture struct {
	Body, Environment, Receipt string
	Exit                       int
}

type profileStatus777Receipt struct {
	Args []string
	Root string
}

func TestProfileStatus777PublicCodex(t *testing.T) {
	t.Parallel()
	for _, route := range []struct {
		name string
		args []string
	}{
		{"account", []string{"account", "--agent", "codex", "status", "--json"}},
		{"model", []string{"model", "--agent", "codex", "--check-account", "--json"}},
	} {
		t.Run(route.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, body, billing string
				known               bool
				exit                int
			}{
				{"chatgpt", "Logged in using ChatGPT\n", "subscription", true, 0},
				{"api_key", "Logged in using an API key - synthetic-key-fragment777\n", "api_credits", true, 0},
				{"unknown", "prefix Logged in using ChatGPT\n", "unknown", false, 0},
				{"native_failure", "synthetic-native-status777", "", false, 7},
			} {
				t.Run(tc.name, func(t *testing.T) {
					c := newCLI(t)
					env, profile, receipt := c.profileStatus777Provider("codex", tc.body, tc.exit)
					stdout, stderr, code := c.runEnv(env, route.args...)
					profileStatus777Delivered(t, receipt, profile, [][]string{{"login", "status"}})
					if tc.exit != 0 {
						profileStatus777Refused(t, code, stdout, stderr)
						return
					}
					r := profileStatus777Report(t, code, stdout, stderr)
					if r["agent"] != "codex" || r["account"] != "default" || r["billing_kind"] != tc.billing {
						t.Error("public Codex status lost selected identity or exact billing evidence")
					}
					login, present := r["logged_in"]
					if !present || (tc.known && login != true) || (!tc.known && login != nil) {
						t.Error("public Codex status must distinguish known native evidence from unknown text")
					}
					profileStatus777Safe(t, r, stdout+stderr)
				})
			}
		})
	}
}

func TestProfileStatus777PublicGemini(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, method string
	}{
		{"current_oauth", `{"security":{"auth":{"selectedType":"oauth-personal"}}}`, "oauth-personal"},
		{"legacy_key", `{"selectedAuthType":"gemini-api-key"}`, "gemini-api-key"},
		{"malformed", `{"selectedAuthType":42}`, ""},
		{"missing", `{}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			env, ambient, receipt := c.profileStatus777Provider("gemini", "synthetic-unexpected-process777", 87)
			stdout, stderr, code := c.runEnv(env, "account", "--agent", "gemini", "add", "selected777", "--json")
			var created struct{ Agent, Name string }
			if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &created) != nil || created.Agent != "gemini" || created.Name != "selected777" {
				t.Fatal("INVALID: could not create the private selected profile through the real CLI")
			}
			profile := filepath.Join(c.home, "support777", "agent-accounts", "gemini", "selected777")
			selected := filepath.Join(profile, ".gemini", "settings.json")
			profileStatus777Write(t, selected, []byte(tc.body))
			profileStatus777Write(t, filepath.Join(ambient, ".gemini", "settings.json"), []byte(`{"selectedAuthType":"vertex-ai"}`))
			stdout, stderr, code = c.runEnv(env, "account", "--agent", "gemini", "status", "selected777", "--json")
			if _, err := os.Stat(receipt); !os.IsNotExist(err) {
				t.Fatal("Gemini configured status must not invoke any provider")
			}
			if data, err := os.ReadFile(selected); err != nil || string(data) != tc.body {
				t.Fatal("selected settings changed during read-only status")
			}
			r := profileStatus777Report(t, code, stdout, stderr)
			login, present := r["logged_in"]
			if r["agent"] != "gemini" || r["account"] != "selected777" || !present || login != nil || r["billing_kind"] != "unknown" || r["configured"] != (tc.method != "") || r["evidence"] != "profile_settings" {
				t.Error("public Gemini status must report only the exact selected profile's unverified configuration")
			}
			if tc.method != "" && r["method"] != tc.method {
				t.Error("public Gemini status did not preserve the selected method")
			}
			if tc.method == "" {
				if _, exists := r["method"]; exists {
					t.Error("unknown Gemini configuration must omit method")
				}
			}
			profileStatus777Safe(t, r, stdout+stderr)
		})
	}
}

func TestProfileStatus777PublicLegacy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		exit       int
		refuse     bool
	}{
		{"healthy", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","email":"synthetic-native-status777","accessToken":"synthetic-key-fragment777"}`, 0, false},
		{"native_failure", "synthetic-native-status777", 7, true},
		{"malformed", "synthetic-native-status777", 0, true},
		{"logged_out", `{"loggedIn":false,"accessToken":"synthetic-key-fragment777"}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			env, profile, receipt := c.profileStatus777Provider("claude", tc.body, tc.exit)
			stdout, stderr, code := c.runEnv(env, "account", "status", "--json")
			profileStatus777Delivered(t, receipt, profile, [][]string{{"auth", "status"}, {"auth", "status", "--json"}})
			if tc.refuse {
				profileStatus777Refused(t, code, stdout, stderr)
				return
			}
			r := profileStatus777Report(t, code, stdout, stderr)
			if r["logged_in"] != true {
				t.Error("public legacy status lost healthy admitted authentication")
			}
			profileStatus777Safe(t, r, stdout+stderr)
		})
	}
}

func (c *cli) profileStatus777Provider(agent, body string, exit int) ([]string, string, string) {
	c.t.Helper()
	profile := filepath.Join(c.home, "ambient-profile777")
	profileStatus777Write(c.t, filepath.Join(profile, ".fixture"), nil)
	receipt, fixture := filepath.Join(c.home, "receipt777.jsonl"), filepath.Join(c.home, "fixture777.json")
	environment := map[string]string{"codex": "CODEX_HOME", "claude": "CLAUDE_CONFIG_DIR", "gemini": "GEMINI_CLI_HOME"}[agent]
	data, err := json.Marshal(profileStatus777Fixture{Body: body, Environment: environment, Receipt: receipt, Exit: exit})
	if err != nil {
		c.t.Fatal(err)
	}
	profileStatus777Write(c.t, fixture, data)
	bin, err := os.Executable()
	if err != nil {
		c.t.Fatal(err)
	}
	return []string{
		"COMMANDEM_HOME=" + filepath.Join(c.home, "support777"), "PATH=" + filepath.Join(c.home, "empty-bin777"),
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1", "COMMANDEM_NO_STASH_GUARD=1", "COMMANDEM_HOOK_DRYRUN=1",
		"COMMANDEM_" + strings.ToUpper(agent) + "_BIN=" + bin, environment + "=" + profile,
		"COMMANDEM_PROFILE_STATUS777_RECEIVER=e2e", "COMMANDEM_PROFILE_STATUS777_FIXTURE=" + fixture,
	}, profile, receipt
}

func profileStatus777Write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func profileStatus777Delivered(t *testing.T, path, profile string, accepted [][]string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), "\n") != 1 {
		t.Fatal("INVALID: exactly one actual fake receiver call is required")
	}
	var r profileStatus777Receipt
	if json.Unmarshal(data, &r) != nil || r.Root != profile {
		t.Fatal("INVALID: fake receiver did not observe the selected private root")
	}
	for _, args := range accepted {
		if reflect.DeepEqual(r.Args, args) {
			t.Log("delivery guard passed: real CLI, one pinned fake child, exact argv/root")
			return
		}
	}
	t.Fatal("INVALID: fake receiver saw unexpected arguments")
}

func profileStatus777Report(t *testing.T, code int, stdout, stderr string) map[string]any {
	t.Helper()
	if code != 0 || stderr != "" {
		t.Fatalf("requested public status unavailable: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
	}
	var r map[string]any
	if json.Unmarshal([]byte(stdout), &r) != nil || r == nil {
		t.Fatal("status must be exactly one JSON object")
	}
	return r
}

func profileStatus777Refused(t *testing.T, code int, stdout, stderr string) {
	t.Helper()
	if code != 1 || stdout != "" || !strings.Contains(stderr, "sign-in could not be confirmed") {
		t.Errorf("refusal must have code1/clean stdout/fixed cause: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
	}
	profileStatus777Safe(t, nil, stdout+stderr)
}

func profileStatus777Safe(t *testing.T, r map[string]any, output string) {
	t.Helper()
	allowed := map[string]bool{"agent": true, "account": true, "logged_in": true, "billing_kind": true, "method": true, "plan": true, "org_name": true, "configured": true, "evidence": true,
		// Gemini route report (75aa96e5f): key presence only, never the value.
		"key_configured": true, "route": true, "last_auth_failure": true}
	for key := range r {
		if !allowed[key] {
			t.Errorf("native field %q escaped public status projection", key)
		}
	}
	for _, value := range []string{"synthetic-native-status777", "synthetic-key-fragment777", "synthetic-unexpected-process777"} {
		if strings.Contains(output, value) {
			t.Error("native fixture body escaped public status")
		}
	}
}
