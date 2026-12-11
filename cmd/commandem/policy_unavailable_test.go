package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func captureStdoutOf(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := fn()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b), code
}

func policyUnavailableEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
}

func captureStderrOf(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	old := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	code := fn()
	w.Close()
	os.Stderr = old
	b, _ := io.ReadAll(r)
	return string(b), code
}

// A corrupt owner policy keeps exit 1 and the stderr diagnostic. The human
// readout says the source is unavailable and never shows shipped defaults or
// guessed rules as if they were the owner's.
func TestPolicyListOwnerUnavailableRefusesAndDoesNotMisstateRules(t *testing.T) {
	policyUnavailableEnv(t)
	if err := os.MkdirAll(filepath.Dir(policy.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	bad := "deny = [\"terraform apply\"]\nunsafe_allow = [\"git push\"]\nallow = [\"unterminated\n"
	if err := os.WriteFile(policy.GlobalPath(), []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	var out string
	errText, code := captureStderrOf(t, func() int {
		var c int
		out, c = captureStdoutOf(t, func() int { return policyList(t.TempDir(), "", false) })
		return c
	})
	if code != 1 || !strings.Contains(errText, "commandem: policy unavailable") || !strings.Contains(errText, "invalid TOML") {
		t.Fatalf("code=%d stderr=%q", code, errText)
	}
	if !strings.Contains(out, "UNAVAILABLE  owner rules") {
		t.Fatalf("readout does not say the owner source is unavailable: %q", out)
	}
	for _, bogus := range []string{"Default-floor", "git push", "(floor)", "never (deny)"} {
		if strings.Contains(out, bogus) {
			t.Fatalf("readout shows %q as if it were the owner's rules: %q", bogus, out)
		}
	}
	// --json keeps the recorded refusal: clean stdout, diagnostic, exit 1.
	out, code = captureStdoutOf(t, func() int { return policyList(t.TempDir(), "", true) })
	if code != 1 || strings.TrimSpace(out) != "" {
		t.Fatalf("json code=%d out=%q", code, out)
	}
	if b, _ := os.ReadFile(policy.GlobalPath()); string(b) != bad {
		t.Fatalf("corrupt owner file was rewritten")
	}
}

// A corrupt project manifest is refused the same way and names the project source.
func TestPolicyListProjectUnavailableRefuses(t *testing.T) {
	policyUnavailableEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("[policy]\nask = [\"unterminated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out string
	errText, code := captureStderrOf(t, func() int {
		var c int
		out, c = captureStdoutOf(t, func() int { return policyList(dir, "p", false) })
		return c
	})
	if code != 1 || !strings.Contains(errText, "commandem: policy unavailable") || !strings.Contains(out, "UNAVAILABLE  project rules") || strings.Contains(out, "Default-floor") {
		t.Fatalf("code=%d stderr=%q out=%q", code, errText, out)
	}
}
