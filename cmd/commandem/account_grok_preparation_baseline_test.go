//go:build darwin || linux

package main

// Tests use existing command helpers/APIs. No real Terminal,
// provider executable, native status, or paid turn is part of this design.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agents"
)

func cmdGrokPrepR1New(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	home, supportDir := filepath.Join(root, "home"), filepath.Join(root, "support")
	for _, dir := range []string{home, supportDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("POLARIS_HOME", "")
	for _, key := range []string{"GROK_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
	}
	return supportDir
}

func cmdGrokPrepR1Pending(t *testing.T, label string, code int, output string) {
	t.Helper()
	lower := strings.ToLower(output)
	if code == 0 || !strings.Contains(lower, "grok") || !(strings.Contains(lower, "pending") || strings.Contains(lower, "unqualified") || strings.Contains(lower, "not qualified")) {
		t.Fatalf("%s: code=%d fixed_qualification_refusal_missing output=%q", label, code, output)
	}
}

func TestGrokPreparationNativeAccountOperationsRefuseBeforeResolution(t *testing.T) {
	supportDir := cmdGrokPrepR1New(t)
	dir := filepath.Join(supportDir, "agent-accounts", "grok")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "accounts.json")
	raw := []byte("{malformed-registry-synthetic-canary")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	original := openProviderSignIn
	calls := 0
	openProviderSignIn = func(string, string, actions.SignInOptions) int { calls++; return 91 }
	t.Cleanup(func() { openProviderSignIn = original })
	// Positive observer control: it can detect delivery to this seam. This
	// intentionally calls only the test's Go closure, never a native process.
	openProviderSignIn("synthetic-observer", "", actions.SignInOptions{})
	if calls != 1 {
		t.Fatal("INVALID Terminal seam observer cannot discriminate")
	}
	calls = 0
	for _, verb := range []string{"logout", "privacy"} {
		for _, name := range []string{"", agentaccount.DefaultName, "Synthetic"} {
			args := []string{"account", "--agent", "grok", verb}
			if name != "" {
				args = append(args, name)
			}
			code, out := execVerb(t, args...)
			cmdGrokPrepR1Pending(t, "GROK_NATIVE_ACCOUNT_REFUSAL_BEFORE_RESOLUTION", code, out)
			if calls != 0 {
				t.Fatalf("GROK_NATIVE_ACCOUNT_ZERO_TERMINAL_INVOCATIONS: verb=%s calls=%d", verb, calls)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(raw) {
				t.Fatalf("GROK_NATIVE_ACCOUNT_NO_REGISTRY_MUTATION: %v", err)
			}
			if strings.Contains(strings.ToLower(out), "gemini logout") || strings.Contains(out, "malformed-registry-synthetic-canary") {
				t.Fatal("GROK_NATIVE_ACCOUNT_FIXED_CONTENT_FREE_REASON")
			}
		}
	}
}

func TestGrokPreparationCLIOnlyMetadata(t *testing.T) {
	supportDir := cmdGrokPrepR1New(t)
	code, out := execVerb(t, "account", "--agent", "grok", "add", "synthetic-cli")
	if code != 0 {
		t.Fatalf("GROK_CLI_METADATA_ADD_SUPPORTED: code=%d output=%q", code, out)
	}
	lower := strings.ToLower(out)
	// Named Grok accounts are native now (login opens `grok login` under the
	// account's own GROK_HOME), but add must not claim the sign-in is verified.
	if !strings.Contains(lower, "login synthetic-cli") || !strings.Contains(lower, "grok_home") || !strings.Contains(lower, "not verified") {
		t.Fatalf("GROK_CLI_ADD_POINTS_AT_LOGIN_WITHOUT_CLAIMING_VERIFICATION: output=%q", out)
	}
	p, err := agentaccount.Resolve("grok", "synthetic-cli")
	if err != nil {
		t.Fatalf("GROK_CLI_SELECTED_PROFILE: %v", err)
	}
	wantRoot := filepath.Join(supportDir, "agent-accounts", "grok", "synthetic-cli")
	if p.Home != wantRoot {
		t.Fatal("GROK_CLI_MANAGED_ROOT")
	}
	marker := filepath.Join(p.Home, "vendor-owned-marker")
	if err := os.WriteFile(marker, []byte("opaque-synthetic-state"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, "account", "--agent", "grok", "list", "--json")
	if code != 0 {
		t.Fatalf("GROK_CLI_METADATA_LIST: code=%d output=%q", code, out)
	}
	var report struct {
		Agent    string `json:"agent"`
		Accounts []struct {
			Name    string `json:"name"`
			Managed bool   `json:"managed"`
			DataUse struct {
				Status string `json:"status"`
			} `json:"data_use"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("GROK_CLI_JSON_PROFILE_LIST: %v", err)
	}
	if report.Agent != "grok" || len(report.Accounts) != 1 || report.Accounts[0].Name != p.Name || !report.Accounts[0].Managed || report.Accounts[0].DataUse.Status != "unknown" {
		t.Fatalf("GROK_CLI_METADATA_IS_NOT_AUTH_STATUS: report=%+v", report)
	}
	if strings.Contains(out, p.Home) || strings.Contains(out, "opaque-synthetic-state") {
		t.Fatal("GROK_CLI_SAFE_METADATA_PROJECTION")
	}
	before, err := os.ReadFile(filepath.Join(supportDir, "agent-accounts", "grok", "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	code, _ = execVerb(t, "account", "--agent", "grok", "copy", "synthetic-cli")
	if code == 0 {
		t.Fatal("GROK_CLI_COPY_UNSUPPORTED")
	}
	after, err := os.ReadFile(filepath.Join(supportDir, "agent-accounts", "grok", "accounts.json"))
	if err != nil || string(before) != string(after) {
		t.Fatal("GROK_CLI_COPY_NO_REGISTRY_MUTATION")
	}
	code, out = execVerb(t, "account", "--agent", "grok", "remove", "synthetic-cli")
	if code != 0 {
		t.Fatalf("GROK_CLI_METADATA_REMOVE: code=%d output=%q", code, out)
	}
	raw, err := os.ReadFile(marker)
	if err != nil || string(raw) != "opaque-synthetic-state" {
		t.Fatal("GROK_CLI_REMOVE_PRESERVES_VENDOR_ROOT")
	}
}

// TestGrokPreparationPublicDispatchAndModelSignInActive. Renamed and
// flipped AGAIN (Mission m-0dbd288f grok-signin follow-up, 2026-10-30, owner
// request: "just add Grok sign-in to Commandem first, then I'll test
// through it"). The PREVIOUS flip (2026-10-29) made
// LookupTurnAgent/agentcli.Lookup active for "grok" but pinned that the
// native sign-in CONSTRUCTOR (ProviderSignInCommandWith) still rejected --
// correct for that step, not a permanent invariant. `commandem model
// --agent grok --sign-in`/`--check-account` now wires the real `grok login`
// flow (providerSignInExecutable's grok case + grokbin.EnvAt) and a
// credential-file-presence/mtime check (agentaccount.GrokStatus) --
// deliberately SCOPED to this one model-surface path, independent of
// `commandem account --agent grok login/status`, which stays
// qualification-pending (asserted below, unchanged from
// TestGrokPreparationNativeAccountOperationsRefuseBeforeResolution above).
// No real grok binary runs here -- COMMANDEM_GROK_BIN pins a fake one, and
// the owner performs the actual sign-in separately.
func TestGrokPreparationPublicDispatchAndModelSignInActive(t *testing.T) {
	cmdGrokPrepR1New(t)
	// These are static lookups, not executable discovery or starts.
	if _, ok := agents.LookupTurnAgent("grok"); !ok {
		t.Fatal("GROK_PUBLIC_TURN_LOOKUP_NOW_ACTIVE")
	}
	if _, ok := agentcli.Lookup("grok"); !ok {
		t.Fatal("GROK_PUBLIC_TERMINAL_LOOKUP_NOW_ACTIVE")
	}
	if _, ok := agents.LookupTurnAgent("codex"); !ok {
		t.Fatal("INVALID known chat registry opposite")
	}
	if _, ok := agentcli.Lookup("codex"); !ok {
		t.Fatal("INVALID known Terminal registry opposite")
	}
	// The model-surface sign-in constructor now resolves a real argv against
	// a fake binary -- never a live process, and never the real grok CLI.
	fakeGrok := filepath.Join(t.TempDir(), "grok")
	if err := os.WriteFile(fakeGrok, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", fakeGrok)
	got, err := actions.ProviderSignInCommandWith("grok", "/synthetic-owned-root", actions.SignInOptions{})
	if err != nil {
		t.Fatalf("GROK_NATIVE_SIGNIN_CONSTRUCTOR_NOW_ACTIVE: %v", err)
	}
	if !strings.Contains(got, "GROK_HOME=/synthetic-owned-root") || !strings.HasSuffix(got, "'login'") {
		t.Fatalf("GROK_NATIVE_SIGNIN_ARGV: %q", got)
	}
	// `account --agent grok login` is native now (Mission 1139); stub the
	// Terminal seam so the test never opens a real Terminal.
	original := openProviderSignIn
	opened := 0
	openProviderSignIn = func(string, string, actions.SignInOptions) int { opened++; return 0 }
	t.Cleanup(func() { openProviderSignIn = original })
	if code, out := execVerb(t, "account", "--agent", "grok", "login"); code != 0 || opened != 1 {
		t.Fatalf("GROK_ACCOUNT_LOGIN_ACTIVE: code=%d opened=%d output=%q", code, opened, out)
	}
}

func TestGrokPreparationRetryAccountDoesNotStage(t *testing.T) {
	cmdGrokPrepR1New(t)
	// A literal registry fixture avoids calling Add, so this boundary control
	// can be run before support and after it with exactly the same source.
	supportDir := os.Getenv("COMMANDEM_HOME")
	selected := filepath.Join(supportDir, "selected")
	if err := os.MkdirAll(selected, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(supportDir, "agent-accounts", "grok", "accounts.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"profiles": []agentaccount.Profile{{Name: "Destination", Home: selected, Managed: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	source := &agents.AgentRun{Agent: "grok", Account: "default", RunID: "grok-preparation-terminal-source", Project: "Synthetic", Task: "Continue owned fixture", Phase: agents.Failed, EnqueuedAt: time.Now().Add(-time.Minute), EndedAt: time.Now(), Err: "synthetic closed source"}
	if err := store.PutRun(source); err != nil {
		t.Fatal(err)
	}
	before := len(store.ListRuns())
	code, out := execVerb(t, "retry", "--run", source.RunID, "--account", "Destination", "--json")
	if code == 0 {
		t.Fatalf("GROK_RETRY_ACCOUNT_UNAVAILABLE: queued unattended metadata route output=%q", out)
	}
	reloaded, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.ListRuns()) != before {
		t.Fatal("GROK_RETRY_ACCOUNT_NO_NEW_RUN")
	}
	got := reloaded.GetRun(source.RunID)
	if got == nil || got.Phase != agents.Failed || got.Account != source.Account || got.Err != source.Err {
		t.Fatal("GROK_RETRY_SOURCE_PRESERVED")
	}
}
