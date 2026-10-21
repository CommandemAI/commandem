package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

func setupVendorFixture777(t *testing.T) (home, bin string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake free-status executable; Windows native probe not qualified")
	}
	root := t.TempDir()
	home = filepath.Join(root, "home")
	bin = filepath.Join(root, "bin")
	for _, dir := range []string{home, bin} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("PATH", bin)
	for _, name := range []string{"COMMANDEM_NOTION_TOKEN", "COMMANDEM_LINEAR_API_KEY"} {
		t.Setenv(name, "")
	}
	return home, bin
}

// ---- wrangler ----

func TestSetupWranglerNotInstalled(t *testing.T) {
	setupVendorFixture777(t)
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "wrangler")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.InventoryScope != "infra.wrangler" || len(report.Items) != 1 {
		t.Fatalf("report=%+v", report)
	}
	item := report.Items[0]
	if item.ID != "infra.wrangler" || item.Kind != "infra" || item.Vendor != "wrangler" || item.State != "not_configured" || item.Reason != "wrangler_not_installed" || item.Fix == "" {
		t.Fatalf("item=%+v", item)
	}
	if !reflect.DeepEqual(report.OmittedKinds, []string{"agent", "api", "local", "forge", "device", "permission"}) {
		t.Fatal("other kinds not disclosed")
	}
}

func TestSetupWranglerOptInInventory(t *testing.T) {
	home, bin := setupVendorFixture777(t)
	delivery := filepath.Join(home, "delivery")
	script := `#!/bin/sh
printf '%s\n' "$@" > "` + delivery + `"
printf '%s' "$WRANGLER_FAKE_OUTPUT"
exit "${WRANGLER_FAKE_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(bin, "wrangler"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WRANGLER_FAKE_OUTPUT", `{"loggedIn":true,"authType":"OAuth Token","email":"private@example.invalid","accounts":[{"id":"ACCOUNT_CANARY"}]}`)
	t.Setenv("WRANGLER_FAKE_EXIT", "0")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "wrangler")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.State != "ok" || item.Reason != "wrangler_whoami_logged_in" || item.Fix != "" || item.Evidence.Probe != "wrangler whoami --json" {
		t.Fatalf("item=%+v", item)
	}
	raw, err := os.ReadFile(delivery)
	if err != nil || string(raw) != "whoami\n--json\n" {
		t.Fatal("instrument invalid: exact argv not delivered (never login, never show-token)")
	}
	for _, canary := range []string{"private@example.invalid", "ACCOUNT_CANARY"} {
		if strings.Contains(out+stderr, canary) {
			t.Fatal("native identity detail escaped")
		}
	}

	// Signed-out case: nonzero exit with a parseable {"loggedIn":false} body
	// is itself a valid outcome per wrangler's own documented contract.
	t.Setenv("WRANGLER_FAKE_OUTPUT", `{"loggedIn":false}`)
	t.Setenv("WRANGLER_FAKE_EXIT", "1")
	code, out, stderr = setupFixtureCall(t, "--json", "--check", "--only", "wrangler")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item = report.Items[0]
	if item.State != "needs_attention" || item.Reason != "wrangler_whoami_logged_out" || item.Fix != "wrangler login" {
		t.Fatalf("item=%+v", item)
	}
}

// ---- notion ----

func TestSetupNotionNotConfiguredNeverRequests(t *testing.T) {
	setupVendorFixture777(t)
	requested := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requested = true }))
	defer server.Close()
	old := notionBaseURL
	notionBaseURL = server.URL
	defer func() { notionBaseURL = old }()
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "notion")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	if requested {
		t.Fatal("an unconfigured token must never issue a request")
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.ID != "infra.notion" || item.Vendor != "notion" || item.State != "not_configured" || item.Reason != "notion_token_not_configured" || !strings.Contains(item.Fix, "COMMANDEM_NOTION_TOKEN") {
		t.Fatalf("item=%+v", item)
	}
}

func TestSetupNotionOptInInventory(t *testing.T) {
	setupVendorFixture777(t)
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/users/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"object":"user","id":"SYNTHETIC_USER_CANARY"}`))
	}))
	defer server.Close()
	old := notionBaseURL
	notionBaseURL = server.URL
	defer func() { notionBaseURL = old }()
	t.Setenv("COMMANDEM_NOTION_TOKEN", "secret_SYNTHETIC_TOKEN_CANARY")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "notion")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	if gotAuth != "Bearer secret_SYNTHETIC_TOKEN_CANARY" {
		t.Fatalf("token not sent as a bearer credential: %q", gotAuth)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.State != "ok" || item.Reason != "notion_users_me_ok" {
		t.Fatalf("item=%+v", item)
	}
	if strings.Contains(out+stderr, "SYNTHETIC_TOKEN_CANARY") || strings.Contains(out+stderr, "SYNTHETIC_USER_CANARY") {
		t.Fatal("token or native identity detail escaped")
	}
}

func TestSetupNotionUnauthorized(t *testing.T) {
	setupVendorFixture777(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	old := notionBaseURL
	notionBaseURL = server.URL
	defer func() { notionBaseURL = old }()
	t.Setenv("COMMANDEM_NOTION_TOKEN", "bad-token")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "notion")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.State != "needs_attention" || item.Reason != "notion_unauthorized" || !strings.Contains(item.Fix, "COMMANDEM_NOTION_TOKEN") {
		t.Fatalf("item=%+v", item)
	}
}

// ---- linear ----

func TestSetupLinearNotConfiguredNeverRequests(t *testing.T) {
	setupVendorFixture777(t)
	requested := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requested = true }))
	defer server.Close()
	old := linearBaseURL
	linearBaseURL = server.URL
	defer func() { linearBaseURL = old }()
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "linear")
	if code != 1 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	if requested {
		t.Fatal("an unconfigured API key must never issue a request")
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.ID != "infra.linear" || item.Vendor != "linear" || item.State != "not_configured" || item.Reason != "linear_api_key_not_configured" || !strings.Contains(item.Fix, "COMMANDEM_LINEAR_API_KEY") {
		t.Fatalf("item=%+v", item)
	}
}

func TestSetupLinearOptInInventory(t *testing.T) {
	setupVendorFixture777(t)
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"viewer":{"id":"SYNTHETIC_VIEWER_CANARY"}}}`))
	}))
	defer server.Close()
	old := linearBaseURL
	linearBaseURL = server.URL
	defer func() { linearBaseURL = old }()
	t.Setenv("COMMANDEM_LINEAR_API_KEY", "lin_api_SYNTHETIC_CANARY")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "linear")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s out=%s", code, stderr, out)
	}
	if gotAuth != "lin_api_SYNTHETIC_CANARY" {
		t.Fatalf("key must be sent bare (no Bearer prefix) per Linear's own convention: %q", gotAuth)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	item := report.Items[0]
	if item.State != "ok" || item.Reason != "linear_viewer_ok" {
		t.Fatalf("item=%+v", item)
	}
	if strings.Contains(out+stderr, "SYNTHETIC_CANARY") {
		t.Fatal("key or native identity detail escaped")
	}
}

func TestSetupVendorSelectorsNeverAdmitBareOnly(t *testing.T) {
	setupVendorFixture777(t)
	for _, args := range [][]string{{"--only", "wrangler"}, {"--only", "notion"}, {"--only", "linear"}} {
		code, out, _ := setupFixtureCall(t, args...)
		if code != 2 || out != "" {
			t.Fatalf("unconfirmed/unconfigured invocation without --json/--check admitted: %q", args)
		}
	}
}
