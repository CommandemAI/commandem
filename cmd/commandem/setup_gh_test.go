package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

func setupGHFixture777(t *testing.T) (string, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake free-status executable; Windows native probe not qualified")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	bin := filepath.Join(root, "bin")
	support := filepath.Join(home, "commandem")
	config := filepath.Join(home, "gh-config")
	delivery := filepath.Join(root, "delivery")
	for _, dir := range []string{home, bin, support, config, filepath.Join(support, "agent-accounts", "claude")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{filepath.Join(support, "agent-accounts", "claude", "accounts.json"): "poisoned agent registry", filepath.Join(support, "codex_accounts.json"): "poisoned agent registry", filepath.Join(support, "gemini_accounts.json"): "poisoned agent registry", filepath.Join(support, "receipts.jsonl"): "poisoned receipt", filepath.Join(config, "hosts.yml"): "SYNTHETIC PRIVATE CONFIG"} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
printf '%s\n' "$@" "$HOME" "$GH_CONFIG_DIR" > "$SETUP_GH_DELIVERY"
printf '%s' "$SETUP_GH_OUTPUT"
printf 'SYNTHETIC-STDERR-CANARY' >&2
exit "${SETUP_GH_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("GH_CONFIG_DIR", config)
	t.Setenv("PATH", bin)
	t.Setenv("SETUP_GH_DELIVERY", delivery)
	t.Setenv("SETUP_GH_EXIT", "0")
	t.Setenv("SETUP_GH_OUTPUT", `{"hosts":{"private-host.invalid":[{"active":true,"host":"private-host.invalid","state":"success","login":"private@example.invalid","token":"ghp-SYNTHETIC-CANARY"}]}}`)
	return home, config, delivery
}

func TestSetupGHOptInInventory(t *testing.T) {
	home, config, delivery := setupGHFixture777(t)
	before := setupRemediationTree(t, home, "")
	code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "gh")
	if code != 0 {
		t.Fatalf("explicit GH inventory feature absent or failed: code=%d stderr=%s", code, stderr)
	}
	var report setupstate.InventoryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 1 || report.InventoryScope != "forge.github" || len(report.Items) != 1 {
		t.Fatalf("unexpected scoped report=%+v", report)
	}
	item := report.Items[0]
	if item.ID != "forge.github" || item.Kind != "forge" || item.Vendor != "github" || item.Profile != "" || item.State != "ok" || item.Reason != "gh_active_status_success" || item.BillingKind != "unknown" || item.Posture != "unknown" || item.Fix != "" || item.Configured != nil || item.Evidence.LastRealUseOKAt != nil || item.Evidence.LastRealUseState != "unknown" || !item.Evidence.Free || item.Evidence.CheckedAt.IsZero() || item.Evidence.Probe != "gh auth status --json hosts --active" {
		t.Fatalf("incorrect authored metadata=%+v", item)
	}
	if !reflect.DeepEqual(report.OmittedKinds, []string{"agent", "api", "local", "infra", "device", "permission"}) {
		t.Fatal("other kinds not disclosed")
	}
	raw, err := os.ReadFile(delivery)
	if err != nil {
		t.Fatal("instrument invalid: no fake delivery")
	}
	if string(raw) != "auth\nstatus\n--json\nhosts\n--active\n"+home+"\n"+config+"\n" {
		t.Fatal("exact argv/native environment not delivered")
	}
	for _, canary := range []string{"private-host.invalid", "private@example.invalid", "ghp-SYNTHETIC", "STDERR-CANARY", home, config} {
		if strings.Contains(out+stderr, canary) {
			t.Fatal("native private content escaped")
		}
	}
	if !reflect.DeepEqual(before, setupRemediationTree(t, home, "")) {
		t.Fatal("private input/support tree changed")
	}
}

func TestSetupGHProjectionUnknownAndCheck(t *testing.T) {
	at := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		state, reason string
		attention     bool
	}{
		{"ok", "gh_active_status_success", false}, {"needs_setup", "gh_no_configured_hosts", true},
		{"unknown", "gh_active_status_error", true}, {"unknown", "gh_active_status_timeout", true}, {"unknown", "gh_status_invalid", true}, {"unknown", "gh_probe_unavailable", true}, {"unknown", "gh_probe_failed", true}, {"unknown", "gh_probe_cancelled", true}, {"unknown", "gh_probe_timeout", true},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			r := setupGHInventoryReport(setupstate.GHStatusEvidence{State: tc.state, Reason: tc.reason}, at)
			if len(r.Items) != 1 || r.Items[0].State != tc.state || r.Items[0].Reason != tc.reason || r.NeedsAttention() != tc.attention {
				t.Fatalf("authored pair lost=%+v", r)
			}
			if setupAgentReportCurrent(r) {
				t.Fatal("forge report admitted as agent health")
			}
			if !strings.HasPrefix(setupGHInventoryText(r), "GitHub setup inventory (active known-host entries; other forges and setup kinds not checked)\n") {
				t.Fatal("scope text dishonest")
			}
		})
	}
	for _, e := range []setupstate.GHStatusEvidence{{State: "ok", Reason: "gh_active_status_error"}, {State: "unknown", Reason: "gh_active_status_success"}, {State: "ok", Reason: "native private failure text"}, {State: "not_used", Reason: "future"}} {
		r := setupGHInventoryReport(e, at)
		if r.Items[0].State != "unknown" || r.Items[0].Reason != "gh_status_invalid" || !r.NeedsAttention() {
			t.Fatalf("unrecognized evidence admitted=%+v", r)
		}
	}
}

func TestSetupGHFakeOutcomeModes(t *testing.T) {
	for _, tc := range []struct {
		name, input, exit, state, reason string
		code                             int
	}{
		{"zero_error", `{"hosts":{"x":[{"active":true,"host":"x","state":"error"}]}}`, "0", "unknown", "gh_active_status_error", 1},
		{"empty", `{"hosts":{}}`, "0", "needs_setup", "gh_no_configured_hosts", 1},
		{"timeout_state", `{"hosts":{"x":[{"active":true,"host":"x","state":"timeout"}]}}`, "0", "unknown", "gh_active_status_timeout", 1},
		{"malformed", `{"hosts":null}`, "0", "unknown", "gh_status_invalid", 1},
		{"nonzero_healthy", `{"hosts":{"x":[{"active":true,"host":"x","state":"success"}]}}`, "7", "unknown", "gh_probe_failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, _, delivery := setupGHFixture777(t)
			t.Setenv("SETUP_GH_OUTPUT", tc.input)
			t.Setenv("SETUP_GH_EXIT", tc.exit)
			before := setupRemediationTree(t, home, "")
			code, out, errout := setupFixtureCall(t, "--json", "--check", "--only", "gh")
			var r setupstate.InventoryReport
			if code != tc.code || errout != "" || json.Unmarshal([]byte(out), &r) != nil || len(r.Items) != 1 || r.Items[0].State != tc.state || r.Items[0].Reason != tc.reason {
				t.Fatalf("incorrect status code=%d report=%+v", code, r)
			}
			if _, err := os.Stat(delivery); err != nil {
				t.Fatal("instrument invalid: no fake delivery")
			}
			code, _, _ = setupFixtureCall(t, "--json", "--only", "gh")
			if code != 0 {
				t.Fatal("JSON read turned unconfirmed evidence into command failure")
			}
			code, text, errout := setupFixtureCall(t, "--check", "--only", "gh")
			if code != tc.code || errout != "" || !strings.HasPrefix(text, "GitHub setup inventory") || strings.Contains(text, "Agent setup inventory") {
				t.Fatal("Text/check scope lost")
			}
			if !reflect.DeepEqual(before, setupRemediationTree(t, home, "")) {
				t.Fatal("private tree changed")
			}
		})
	}
	t.Run("unavailable", func(t *testing.T) {
		home, _, receipt := setupGHFixture777(t)
		t.Setenv("PATH", filepath.Join(home, "absent"))
		code, out, stderr := setupFixtureCall(t, "--json", "--check", "--only", "gh")
		if code != 1 || stderr != "" || !strings.Contains(out, `"reason": "gh_probe_unavailable"`) {
			t.Fatal("missing executable was not unknown")
		}
		if _, err := os.Stat(receipt); !os.IsNotExist(err) {
			t.Fatal("missing executable launched child")
		}
	})
}

func TestSetupGHRefusesBeforeNewProbe(t *testing.T) {
	_, _, receipt := setupGHFixture777(t)
	for _, args := range [][]string{{"--only", "gh"}, {"--json", "--only", "gh,agents"}, {"--json", "--only", "agents,gh"}, {"--json", "--only", "gh,gh"}, {"--json", "--only", "GH"}, {"--json", "--only", "forge"}, {"--json", "--only", "forge.github"}, {"--json", "--only", "gh,"}, {"--json", "--only", ",gh"}, {"--json", "--only", "gh", "extra"}} {
		code, out, _ := setupFixtureCall(t, args...)
		if code != 2 || out != "" {
			t.Fatalf("unsupported scope admitted: %q", args)
		}
		if _, err := os.Stat(receipt); !os.IsNotExist(err) {
			t.Fatal("refusal launched new GH probe")
		}
	}
}

func TestSetupGHNotAdmittedByAgentModes(t *testing.T) {
	home, _, receipt := setupGHFixture777(t)
	support := filepath.Join(home, "commandem")
	for _, path := range []string{filepath.Join(support, "agent-accounts", "claude", "accounts.json"), filepath.Join(support, "codex_accounts.json")} {
		if err := os.WriteFile(path, []byte(`{"profiles":[]}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fake := filepath.Join(filepath.Dir(home), "agent-status")
	script := `#!/bin/sh
case "$1" in auth) printf '{"loggedIn":true}' ;; login) printf 'Logged in using ChatGPT\n' ;; *) exit 90 ;; esac
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"COMMANDEM_CLAUDE_BIN": fake, "COMMANDEM_CODEX_BIN": fake, "CLAUDE_CONFIG_DIR": filepath.Join(home, "claude"), "CODEX_HOME": filepath.Join(home, "codex"), "GEMINI_CLI_HOME": filepath.Join(home, "gemini"), "COMMANDEM_NO_STASH_GUARD": ""} {
		t.Setenv(key, value)
	}
	before := setupRemediationTree(t, home, "")
	for _, selector := range []string{"", "agent", "agents", "claude", "codex", "gemini", "agent.claude.default", "agent.codex.default", "agent.gemini.default"} {
		args := []string{"--json"}
		if selector != "" {
			args = append(args, "--only", selector)
		}
		code, out, stderr := setupFixtureCall(t, args...)
		var r setupstate.InventoryReport
		if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &r) != nil || r.InventoryScope != "agents" || !reflect.DeepEqual(r.OmittedKinds, []string{"api", "local", "forge", "infra", "device", "permission"}) {
			t.Fatalf("agent compatibility lost selector=%q", selector)
		}
		if _, err := os.Stat(receipt); !os.IsNotExist(err) {
			t.Fatal("agent mode admitted new GH probe")
		}
	}
	if !reflect.DeepEqual(before, setupRemediationTree(t, home, "")) {
		t.Fatal("agent mode changed private state")
	}
}

func TestSetupGHDispatchCancellationJoinsStartedChild(t *testing.T) {
	home, _, receipt := setupGHFixture777(t)
	dir := filepath.Dir(receipt)
	ready, pidfile := filepath.Join(dir, "ready"), filepath.Join(dir, "pid")
	bin := filepath.Join(dir, "bin", "gh")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$SETUP_GH_DELIVERY"
printf '%s\n' "$$" > "$SETUP_GH_PID"
printf 'started\n' > "$SETUP_GH_READY"
exec /bin/sleep 30
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SETUP_GH_PID", pidfile)
	t.Setenv("SETUP_GH_READY", ready)
	if err := exec.Command("/usr/bin/mkfifo", ready).Run(); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenFile(ready, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var b [8]byte
		if _, err := reader.Read(b[:]); err == nil {
			cancel()
		}
	}()
	defer func() { reader.Close(); <-done }()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"setup"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetContext(ctx)
	if err := cmd.ParseFlags([]string{"--json", "--check", "--only", "gh"}); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(dir, "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stderr, err := os.CreateTemp(dir, "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	before := setupRemediationTree(t, home, "")
	code := cmdSetup(cmd, nil)
	if code != 1 {
		t.Fatalf("cancel code=%d", code)
	}
	if _, err := out.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var report setupstate.InventoryReport
	if err := json.NewDecoder(out).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 1 || report.Items[0].Reason != "gh_probe_cancelled" || report.Items[0].State != "unknown" {
		t.Fatal("started cancellation not projected")
	}
	pid, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal("instrument invalid: no exact-child receipt")
	}
	if err := exec.Command("/bin/kill", "-0", strings.TrimSpace(string(pid))).Run(); err == nil {
		t.Fatal("instrument inconclusive: child PID still present")
	}
	argv, err := os.ReadFile(receipt)
	if err != nil || string(argv) != "auth\nstatus\n--json\nhosts\n--active\n" {
		t.Fatal("instrument invalid: exact dispatch not delivered")
	}
	if !reflect.DeepEqual(before, setupRemediationTree(t, home, "")) {
		t.Fatal("cancel changed private tree")
	}
}
