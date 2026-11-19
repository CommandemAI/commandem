package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const credentialE2EValue = "E2E_SYNTHETIC_CREDENTIAL_VALUE_91c4"

// Covers credential-grant --agent/--for, credential-check --agent, the
// presence-required route through a fake helper (never the real Keychain),
// credential-store, and credential-audit.
func TestCredentialHardeningVerbs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("CredProject")
	dir := t.TempDir()
	stored := filepath.Join(dir, "stored")
	helper := filepath.Join(dir, "helper")
	script := "#!/bin/sh\ncase \"$1\" in\n selfcheck) [ -z \"$E2E_SELFCHECK_FAIL\" ];;\n read) printf '" + credentialE2EValue + "\\n';;\n write) cat > '" + stored + "';;\nesac\n"
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_KEYCHAIN_HELPER=" + helper}
	run := func(want int, args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != want {
			t.Fatalf("%v: exit %d want %d: %s %s", args, code, want, out, stderr)
		}
		if strings.Contains(out+stderr, credentialE2EValue) {
			t.Fatalf("%v: value escaped", args)
		}
		return out
	}
	// A failing self-check hides the option: add refuses, capabilities says so.
	failEnv := append([]string{"E2E_SELFCHECK_FAIL=1"}, env...)
	if _, stderr, code := c.runEnv(failEnv, "provider", "credential-add", "vault-key", "--credential-ref", "keychain:e2e-fixture", "--presence", "required", "--json"); code == 0 || !strings.Contains(stderr, "presence_helper_unavailable") {
		t.Fatalf("add with a failing self-check: exit %d %q", code, stderr)
	}
	if out, _, _ := c.runEnv(failEnv, "provider", "credential-capabilities", "--json"); !strings.Contains(out, `"available": false`) {
		t.Fatalf("capabilities with a failing self-check: %s", out)
	}
	if out := run(0, "provider", "credential-capabilities", "--json"); !strings.Contains(out, `"available": true`) {
		t.Fatalf("capabilities with a healthy helper: %s", out)
	}
	if out := run(0, "provider", "credential-list"); strings.Contains(out, "vault-key") {
		t.Fatalf("a refused add left state: %s", out)
	}
	run(0, "provider", "credential-add", "vault-key", "--credential-ref", "keychain:e2e-fixture", "--presence", "required", "--json")
	run(1, "provider", "credential-add", "bad", "--credential-ref", "op://v/i/f", "--presence", "required", "--json")
	run(0, "provider", "credential-grant", "vault-key", "--for-project", "CredProject", "--agent", "claude", "--agent", "codex", "--for", "1h", "--json")
	run(1, "provider", "credential-grant", "vault-key", "--for-project", "CredProject", "--agent", "cursor", "--json")

	var routes []struct {
		Presence string `json:"presence"`
		Grants   []struct {
			Agents    []string `json:"agents"`
			ExpiresAt string   `json:"expires_at"`
		} `json:"grants"`
	}
	if err := json.Unmarshal([]byte(run(0, "provider", "credential-list")), &routes); err != nil || len(routes) != 1 ||
		routes[0].Presence != "required" || len(routes[0].Grants) != 1 || len(routes[0].Grants[0].Agents) != 2 || routes[0].Grants[0].ExpiresAt == "" {
		t.Fatalf("list lost the additive fields: %+v %v", routes, err)
	}

	// Stored through the helper's stdin, never argv.
	storeCmd := exec.Command(binPath, "provider", "credential-store", "vault-key")
	storeCmd.Env = append(baseEnv(c.home), env...)
	storeCmd.Stdin = strings.NewReader(credentialE2EValue + "\n")
	if out, err := storeCmd.CombinedOutput(); err != nil || strings.Contains(string(out), credentialE2EValue) {
		t.Fatalf("store: %v %s", err, out)
	}
	if b, _ := os.ReadFile(stored); !strings.Contains(string(b), credentialE2EValue) {
		t.Fatal("helper did not receive the value on stdin")
	}

	check := func(want int, agent string) map[string]any {
		t.Helper()
		args := []string{"provider", "credential-check", "vault-key", "--for-project", "CredProject", "--json"}
		if agent != "" {
			args = append(args, "--agent", agent)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(run(want, args...)), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := check(0, "claude"); got["status"] != "resolved" {
		t.Fatalf("granted agent: %v", got)
	}
	if got := check(1, "gemini"); got["reason"] != "agent_not_granted" {
		t.Fatalf("other agent: %v", got)
	}
	// A plugin or agent run may not manage or read credentials at all.
	out, _, code := c.runEnv(append(env, "COMMANDEM_PLUGIN=1"), "provider", "credential-check", "vault-key", "--for-project", "CredProject", "--agent", "claude", "--json")
	if code == 0 || strings.Contains(out, credentialE2EValue) {
		t.Fatalf("plugin run was allowed to manage credentials: %d", code)
	}

	var audit struct {
		Reads []struct {
			Name, Project, Agent, Outcome, Reason string
		} `json:"reads"`
	}
	if err := json.Unmarshal([]byte(run(0, "provider", "credential-audit", "--json")), &audit); err != nil || len(audit.Reads) != 2 {
		t.Fatalf("audit: %+v %v", audit, err)
	}
	if audit.Reads[0].Agent != "claude" || audit.Reads[0].Outcome != "resolved" || audit.Reads[1].Reason != "agent_not_granted" || audit.Reads[1].Project != "CredProject" {
		t.Fatalf("audit rows: %+v", audit.Reads)
	}
	if got := run(0, "provider", "credential-audit", "--since", "1h", "--json"); !strings.Contains(got, "agent_not_granted") {
		t.Fatal("since window dropped a recent read")
	}
	run(1, "provider", "credential-audit", "--since", "soon", "--json")
}
