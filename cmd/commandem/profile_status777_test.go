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
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// The pinned fake is this test executable. Its receiver runs before TestMain,
// so provider arguments cannot enter the test flag parser or launch real CLIs.
func init() {
	if os.Getenv("COMMANDEM_PROFILE_STATUS777_RECEIVER") != "unit" {
		return
	}
	var f status777Fixture
	data, err := os.ReadFile(os.Getenv("COMMANDEM_PROFILE_STATUS777_FIXTURE"))
	if err != nil || json.Unmarshal(data, &f) != nil {
		os.Exit(91)
	}
	receipt, _ := json.Marshal(status777Receipt{Args: os.Args[1:], Root: os.Getenv(f.Environment)})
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

type status777Fixture struct {
	Body, Environment, Receipt string
	Exit                       int
}

type status777Receipt struct {
	Args []string
	Root string
}

func TestCodexStatusBillingKind(t *testing.T) {
	for _, tc := range []struct {
		name, body, billing string
		known               bool
		exit                int
	}{
		{"chatgpt", "Logged in using ChatGPT\n", "subscription", true, 0},
		{"api_key", "Logged in using an API key - synthetic-key-fragment777\n", "api_credits", true, 0},
		{"chatgpt_crlf", "Logged in using ChatGPT\r\n", "subscription", true, 0},
		{"unknown", "synthetic-native-status777\n", "unknown", false, 0},
		{"substring", "warning: Logged in using ChatGPT\n", "unknown", false, 0},
		{"extra_line", "Logged in using ChatGPT\nsynthetic-native-status777\n", "unknown", false, 0},
		{"leading_space", " Logged in using ChatGPT\n", "unknown", false, 0},
		{"empty_key_suffix", "Logged in using an API key - \n", "unknown", false, 0},
		{"control_in_suffix", "Logged in using an API key - synthetic\x1b[0m\n", "unknown", false, 0},
		{"native_failure", "Logged in using ChatGPT\nsynthetic-native-status777\n", "", false, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile, receipt := status777Provider(t, "codex", tc.body, tc.exit)
			code, stdout, stderr := status777Capture(t, func() int {
				return cmdCheckProviderAccountAt(context.Background(), "codex", profile, "fixture-account777")
			})
			status777Delivered(t, receipt, profile, [][]string{{"login", "status"}})
			if tc.exit != 0 {
				status777Refused(t, code, stdout, stderr)
				return
			}
			report := status777Report(t, code, stdout, stderr)
			if report["agent"] != "codex" || report["account"] != "fixture-account777" {
				t.Error("selected provider/account identity changed")
			}
			if report["billing_kind"] != tc.billing {
				t.Errorf("billing_kind=%v, want %s", report["billing_kind"], tc.billing)
			}
			login, present := report["logged_in"]
			if !present || (tc.known && login != true) || (!tc.known && login != nil) {
				t.Error("logged_in must distinguish exact native evidence from unknown output")
			}
			status777Safe(t, report, stdout+stderr)
		})
	}
}

func TestGeminiStatusFromSettings(t *testing.T) {
	for _, tc := range []struct {
		name, body, method string
	}{
		{"current_oauth", `{"security":{"auth":{"selectedType":"oauth-personal"}}}`, "oauth-personal"},
		{"current_key", `{"security":{"auth":{"selectedType":"gemini-api-key"}}}`, "gemini-api-key"},
		{"legacy_oauth", `{"selectedAuthType":"oauth-personal"}`, "oauth-personal"},
		{"legacy_key", `{"selectedAuthType":"gemini-api-key"}`, "gemini-api-key"},
		{"contradictory", `{"selectedAuthType":"oauth-personal","security":{"auth":{"selectedType":"gemini-api-key"}}}`, ""},
		{"ill_typed", `{"security":{"auth":{"selectedType":42}}}`, ""},
		{"malformed", `{"security":`, ""},
		{"unknown_selector", `{"selectedAuthType":"synthetic-native-status777"}`, ""},
		{"missing_selector", `{}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile, receipt := status777Provider(t, "gemini", "synthetic-unexpected-process777", 87)
			selected := filepath.Join(profile, ".gemini", "settings.json")
			status777Write(t, selected, []byte(tc.body))
			// Opposite metadata exists only in a different, explicitly private root.
			ambient := filepath.Join(t.TempDir(), "opposite-profile777")
			status777Write(t, filepath.Join(ambient, ".gemini", "settings.json"), []byte(`{"selectedAuthType":"vertex-ai"}`))
			t.Setenv("GEMINI_CLI_HOME", ambient)
			code, stdout, stderr := status777Capture(t, func() int {
				return cmdCheckProviderAccountAt(context.Background(), "gemini", profile, "fixture-account777")
			})
			if _, err := os.Stat(receipt); !os.IsNotExist(err) {
				t.Fatal("Gemini configuration status must not start a process")
			}
			if got, err := os.ReadFile(selected); err != nil || string(got) != tc.body {
				t.Fatal("selected settings fixture changed")
			}
			report := status777Report(t, code, stdout, stderr)
			if report["agent"] != "gemini" || report["account"] != "fixture-account777" || report["billing_kind"] != "unknown" || report["evidence"] != "profile_settings" {
				t.Error("Gemini must report only selected-profile configuration evidence")
			}
			login, present := report["logged_in"]
			if !present || login != nil || report["configured"] != (tc.method != "") {
				t.Error("configuration must not invent authentication or billing evidence")
			}
			if tc.method == "" {
				if _, exists := report["method"]; exists {
					t.Error("unknown/contradictory metadata must omit method")
				}
			} else if report["method"] != tc.method {
				t.Error("selected-profile method was not preserved")
			}
			status777Safe(t, report, stdout+stderr)
		})
	}
}

func TestLegacyStatusNoRawDetail(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		exit       int
		refuse     bool
	}{
		{"healthy", `{"loggedIn":true,"authMethod":"fixture-method","subscriptionType":"pro","email":"synthetic-native-status777","accessToken":"synthetic-key-fragment777"}`, 0, false},
		{"native_failure", `{"loggedIn":true,"accessToken":"synthetic-key-fragment777"}`, 7, true},
		{"malformed", "synthetic-native-status777", 0, true},
		{"logged_out", `{"loggedIn":false,"email":"synthetic-native-status777"}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile, receipt := status777Provider(t, "claude", tc.body, tc.exit)
			t.Setenv("CLAUDE_CONFIG_DIR", profile)
			code, stdout, stderr := status777Capture(t, func() int {
				return cmdLegacyClaudeAccount([]string{"status"}, true, false)
			})
			// Current legacy argv and the existing safe JSON projection argv are
			// both explicit allowed shapes; every actual receipt is still checked.
			status777Delivered(t, receipt, profile, [][]string{{"auth", "status"}, {"auth", "status", "--json"}})
			if tc.refuse {
				status777Refused(t, code, stdout, stderr)
				return
			}
			report := status777Report(t, code, stdout, stderr)
			if report["logged_in"] != true {
				t.Error("healthy legacy status lost admitted sign-in evidence")
			}
			status777Safe(t, report, stdout+stderr)
		})
	}
}

func status777Provider(t *testing.T, agent, body string, exit int) (string, string) {
	t.Helper()
	home := t.TempDir()
	profile := filepath.Join(home, "selected-profile777")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": filepath.Join(home, "support"),
		"PATH": filepath.Join(home, "empty-bin"), "COMMANDEM_NO_ROADMAP_AUTOSYNC": "1", "COMMANDEM_NO_STASH_GUARD": "1",
		"COMMANDEM_PROFILE_STATUS777_RECEIVER": "unit",
	} {
		t.Setenv(key, value)
	}
	environment := map[string]string{"codex": "CODEX_HOME", "claude": "CLAUDE_CONFIG_DIR", "gemini": "GEMINI_CLI_HOME"}[agent]
	receipt := filepath.Join(home, "receipt.jsonl")
	fixture := filepath.Join(home, "fixture.json")
	data, err := json.Marshal(status777Fixture{Body: body, Exit: exit, Environment: environment, Receipt: receipt})
	if err != nil {
		t.Fatal(err)
	}
	status777Write(t, fixture, data)
	t.Setenv("COMMANDEM_PROFILE_STATUS777_FIXTURE", fixture)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_"+strings.ToUpper(agent)+"_BIN", bin)
	return profile, receipt
}

func status777Write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func status777Capture(t *testing.T, call func() int) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout-")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errout, err := os.CreateTemp(t.TempDir(), "stderr-")
	if err != nil {
		t.Fatal(err)
	}
	defer errout.Close()
	previousOut, previousErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errout
	defer func() { os.Stdout, os.Stderr = previousOut, previousErr }()
	code := call()
	read := func(file *os.File) string {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	return code, read(out), read(errout)
}

func status777Delivered(t *testing.T, path, profile string, accepted [][]string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), "\n") != 1 {
		t.Fatal("INVALID: fake provider must publish exactly one actual delivery receipt")
	}
	var r status777Receipt
	if json.Unmarshal(data, &r) != nil || r.Root != profile {
		t.Fatal("INVALID: fake provider did not receive the exact selected root")
	}
	for _, args := range accepted {
		if reflect.DeepEqual(r.Args, args) {
			t.Log("delivery guard passed: one pinned fake child, exact argv and selected root")
			return
		}
	}
	t.Fatal("INVALID: fake provider received unexpected arguments")
}

func status777Report(t *testing.T, code int, stdout, stderr string) map[string]any {
	t.Helper()
	if code != 0 || stderr != "" {
		t.Fatalf("requested evidence report unavailable: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
	}
	var report map[string]any
	if json.Unmarshal([]byte(stdout), &report) != nil || report == nil {
		t.Fatal("status must be exactly one JSON object")
	}
	return report
}

func status777Refused(t *testing.T, code int, stdout, stderr string) {
	t.Helper()
	if code != 1 || stdout != "" || !strings.Contains(stderr, "sign-in could not be confirmed") {
		t.Errorf("auth refusal requires code1/clean stdout/content-free cause: code=%d stdout_bytes=%d stderr_bytes=%d", code, len(stdout), len(stderr))
	}
	status777Safe(t, nil, stdout+stderr)
}

func status777Safe(t *testing.T, report map[string]any, output string) {
	t.Helper()
	allowed := map[string]bool{"agent": true, "account": true, "logged_in": true, "billing_kind": true, "method": true, "plan": true, "org_name": true, "configured": true, "evidence": true, "key_configured": true, "route": true, "last_auth_failure": true}
	for key := range report {
		if !allowed[key] {
			t.Errorf("native field %q escaped selected status projection", key)
		}
	}
	for _, canary := range []string{"synthetic-native-status777", "synthetic-key-fragment777", "synthetic-unexpected-process777"} {
		if strings.Contains(output, canary) {
			t.Error("raw native fixture data escaped account status")
		}
	}
}

// Live test 2026-11-05: check-account said configured:true while Google
// rejected the account. It must distinguish a configured key from the OAuth
// selection and surface the last recorded auth failure with its time.
func TestGeminiStatusReportsKeyRouteAndLastAuthFailure(t *testing.T) {
	profile, _ := status777Provider(t, "gemini", "unused", 0)
	status777Write(t, filepath.Join(profile, ".gemini", "settings.json"), []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`))
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	at := time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC)
	agents.RecordGeminiIneligibleObservation("IneligibleTierError: This client is no longer supported for Gemini Code Assist", at)
	run := func() map[string]any {
		code, stdout, stderr := status777Capture(t, func() int {
			return cmdCheckProviderAccountAt(context.Background(), "gemini", profile, "")
		})
		return status777Report(t, code, stdout, stderr)
	}
	r := run()
	if r["key_configured"] != false || r["route"] != "oauth-personal" {
		t.Fatalf("OAuth route not distinguished: %v", r)
	}
	f, _ := r["last_auth_failure"].(map[string]any)
	if f["kind"] != "ineligible_account" || f["at"] != at.Format(time.RFC3339) {
		t.Fatalf("last auth failure not surfaced: %v", r)
	}
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	r = run()
	if r["key_configured"] != true || r["route"] != "api_key" {
		t.Fatalf("key route not reported: %v", r)
	}
	if strings.Contains(stdoutOf(r), "fixture-key-value") {
		t.Fatal("key value leaked")
	}
}

func stdoutOf(r map[string]any) string { b, _ := json.Marshal(r); return string(b) }
