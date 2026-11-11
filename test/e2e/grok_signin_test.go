package e2e

// EXPERIMENTAL Grok Build sign-in (Mission m-0dbd288f grok-signin follow-up,
// owner request 2026-10-30): the blackbox counterpart to
// internal/actions's and internal/agentaccount's package-level tests,
// driving the REAL BUILT commandem binary's flag parsing + account
// resolution for `model --agent grok --sign-in`/`--check-account`. No real
// `grok` binary, network call, browser, or credential is involved -- every
// case here pins COMMANDEM_GROK_BIN to a fake script or checks a synthetic
// credential-cache file's existence only.

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGrokCheckAccountReportsCredentialFilePresence proves --check-account
// never shells out to grok at all (it's a pure filesystem stat): a present
// auth.json reads logged_in=true, an absent one reads logged_in=false, and
// neither depends on COMMANDEM_GROK_BIN being set.
func TestGrokCheckAccountReportsCredentialFilePresence(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	grokHome := filepath.Join(c.home, "grok-state")
	if err := os.MkdirAll(grokHome, 0700); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := c.runEnv([]string{"GROK_HOME=" + grokHome},
		"model", "--agent", "grok", "--check-account")
	if code != 0 || stderr != "" {
		t.Fatalf("logged-out check-account: code=%d stderr=%q", code, stderr)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("check-account did not emit one JSON object: %v (%q)", err, out)
	}
	if report["agent"] != "grok" || report["logged_in"] != false {
		t.Fatalf("absent-credential report = %+v, want agent=grok logged_in=false", report)
	}
	if _, ok := report["method"]; ok {
		t.Error("a logged-out report must not claim a sign-in method")
	}

	if err := os.WriteFile(filepath.Join(grokHome, "auth.json"), []byte(`{"secret":"never-read"}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = c.runEnv([]string{"GROK_HOME=" + grokHome},
		"model", "--agent", "grok", "--check-account")
	if code != 0 || stderr != "" {
		t.Fatalf("logged-in check-account: code=%d stderr=%q", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("check-account did not emit one JSON object: %v (%q)", err, out)
	}
	if report["agent"] != "grok" || report["logged_in"] != true || report["method"] != "credential_file" {
		t.Fatalf("present-credential report = %+v, want agent=grok logged_in=true method=credential_file", report)
	}
	if strings.Contains(out, "never-read") {
		t.Fatal("the credential file's own content leaked into the report")
	}
}

// With no GROK_HOME and no --account, check-account must not error (it
// used to, via agentaccount.Resolve's loud "no inferred default" refusal --
// correct for `account --agent grok`, wrong for a bare model-surface check
// with nothing selected). It falls back to the documented ~/.grok default.
func TestGrokCheckAccountWithNoSelectedProfileFallsBackHonestly(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("model", "--agent", "grok", "--check-account")
	if code != 0 {
		t.Fatalf("implicit-default check-account must not refuse: code=%d stderr=%q out=%q", code, stderr, out)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("check-account did not emit one JSON object: %v (%q)", err, out)
	}
	if report["agent"] != "grok" || report["logged_in"] != false {
		t.Fatalf("fresh HOME with no ~/.grok must report logged_in=false, got %+v", report)
	}
}

// TestGrokSignInEmbeddedExecsResolvedBinary proves `--sign-in --embedded`
// really execs into the resolved grok binary with the "login" argv, through
// the real built CLI's full flag-parsing + actions.RunProviderSignInAt path
// -- syscall.Exec replaces the subprocess's image in place, so the fake
// script's own stdout/exit code is what this test observes.
func TestGrokSignInEmbeddedExecsResolvedBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	fake := filepath.Join(c.home, "fake-grok")
	writeF(t, fake, "#!/bin/sh\necho \"GROK_SIGNIN:$1\"\nexit 3\n")
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	out, _, code := c.runEnv([]string{"COMMANDEM_GROK_BIN=" + fake},
		"model", "--agent", "grok", "--sign-in", "--embedded")
	if code != 3 {
		t.Fatalf("exit code = %d, want the exec'd fake binary's own 3", code)
	}
	if out != "GROK_SIGNIN:login\n" {
		t.Fatalf("stdout = %q, want the fake binary's own output proving the real login argv", out)
	}
}

// An unavailable grok binary must fail cleanly and name the fix, never
// silently fall back to another agent or hang. Builds its own env (rather
// than c.runEnv's append-to-baseEnv, which would leave a REAL PATH entry
// ahead of this override and risk resolving the machine's actual grok) --
// the same deliberate pattern TestGrokChatRealCLIUnavailableBinary uses.
func TestGrokSignInEmbeddedUnavailableBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	cmd := exec.Command(binPath, "model", "--agent", "grok", "--sign-in", "--embedded")
	// c.home holds no file named "grok"; the empty fallback list hides a real
	// /opt/homebrew/bin/grok, which would otherwise start a live `grok login`.
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + c.home, "COMMANDEM_GROK_FALLBACK_DIRS="}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("an unavailable grok binary must not report success")
	}
	if !strings.Contains(stderr.String(), "grok") {
		t.Fatalf("refusal did not name the provider: %q", stderr.String())
	}
}
