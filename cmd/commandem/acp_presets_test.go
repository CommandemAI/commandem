package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// These controls use only the existing Cobra execution helpers. They compile
// before preset support exists; the absent flags must be semantic RED, never a
// missing production Go symbol. Every executable is an owned invocation trap.
type acpPresetExpected struct {
	id, label, command string
	args               []string
}

var acpPresetExpectations = []acpPresetExpected{
	{"cursor", "Cursor", "cursor-agent", []string{"acp"}},
	{"copilot", "GitHub Copilot", "copilot", []string{"--acp"}},
	{"opencode", "OpenCode", "opencode", []string{"acp"}},
}

type acpPresetTestFixture struct {
	home, bin, marker string
}

func newACPPresetTestFixture(t *testing.T) acpPresetTestFixture {
	t.Helper()
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	marker := filepath.Join(home, "provider-invoked")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal("fixture: cannot create owned executable directory")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_ACP_PRESET_TRAP", marker)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const trap = "#!/bin/sh\nprintf 'invoked\\n' >> \"$COMMANDEM_ACP_PRESET_TRAP\"\nexit 91\n"
	for _, item := range acpPresetExpectations {
		if err := os.WriteFile(filepath.Join(bin, item.command), []byte(trap), 0o700); err != nil {
			t.Fatal("fixture: cannot write owned invocation trap")
		}
	}
	return acpPresetTestFixture{home: home, bin: bin, marker: marker}
}

func (f acpPresetTestFixture) requireNoInvocation(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Fatal("ACP_PRESET_PROCESS_INVOKED: passive declaration/registration executed an owned provider trap")
	}
}

func (f acpPresetTestFixture) requireNoRegistry(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.home, "support", "acp_agents.toml")); !os.IsNotExist(err) {
		t.Fatal("ACP_PRESET_REGISTRY_MUTATED: refused/read-only request created a registry")
	}
}

func acpPresetRequireRefusal(t *testing.T, f acpPresetTestFixture, reason string, args ...string) {
	t.Helper()
	code, combined := execVerb(t, args...)
	if code == 0 || strings.TrimSpace(combined) == "" ||
		strings.Contains(combined, "unknown flag") || !strings.Contains(strings.ToLower(combined), reason) {
		t.Fatalf("ACP_PRESET_HANDLER_REFUSAL_REQUIRED: exit=%d expected diagnostic category=%s", code, reason)
	}
	// The existing helper captures stdout alone. Repeat only an explicitly
	// refused, non-mutating request, so stderr cannot conceal dirty JSON output.
	stdoutCode, stdout := execVerbStdout(t, args...)
	if stdoutCode == 0 || stdout != "" {
		t.Fatalf("ACP_PRESET_ERROR_STDOUT_DIRTY: exit=%d stdout_bytes=%d", stdoutCode, len(stdout))
	}
	f.requireNoInvocation(t)
	f.requireNoRegistry(t)
}

func TestACPPresetCatalogDeclaration(t *testing.T) {
	f := newACPPresetTestFixture(t)
	code, output := execVerb(t, "acp", "ls", "--presets", "--json")
	if code != 0 {
		t.Fatalf("ACP_PRESET_CATALOG_REQUIRED: versioned passive preset listing exit=%d", code)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || len(envelope) != 2 {
		t.Fatal("ACP_PRESET_CATALOG_ENVELOPE_REQUIRED: expected only schema_version and presets")
	}
	var version int
	if err := json.Unmarshal(envelope["schema_version"], &version); err != nil || version != 1 {
		t.Fatal("ACP_PRESET_SCHEMA_REQUIRED: schema_version must be1")
	}
	var rows []struct {
		ID                  string   `json:"id"`
		Label               string   `json:"label"`
		Command             string   `json:"command"`
		Args                []string `json:"args"`
		NativeQualification string   `json:"native_qualification"`
		DocumentationURL    string   `json:"documentation_url"`
	}
	if err := json.Unmarshal(envelope["presets"], &rows); err != nil || len(rows) != len(acpPresetExpectations) {
		t.Fatal("ACP_PRESET_ROWS_REQUIRED: expected exactly three explicit preset declarations")
	}
	for i, want := range acpPresetExpectations {
		got := rows[i]
		if got.ID != want.id || got.Label != want.label || got.Command != want.command || !reflect.DeepEqual(got.Args, want.args) {
			t.Errorf("ACP_PRESET_LAUNCH_DECLARATION_CHANGED: row%d", i)
		}
		if got.NativeQualification != "unverified" || !strings.HasPrefix(got.DocumentationURL, "https://") {
			t.Errorf("ACP_PRESET_QUALIFICATION_OVERCLAIM: row%d", i)
		}
	}
	f.requireNoInvocation(t)
	f.requireNoRegistry(t)
}

func TestACPPresetLegacyListHealthy(t *testing.T) {
	f := newACPPresetTestFixture(t)
	code, output := execVerb(t, "acp", "ls", "--json")
	if code != 0 || strings.TrimSpace(output) != `{"agents":[]}` {
		t.Fatalf("legacy ACP profile listing changed: exit=%d", code)
	}
	f.requireNoInvocation(t)
	f.requireNoRegistry(t)
}

func TestACPPresetManualRegistrationHealthy(t *testing.T) {
	f := newACPPresetTestFixture(t)
	command := filepath.Join(f.bin, "cursor-agent")
	code, output := execVerb(t, "acp", "add", "owned-manual", "--command", command,
		"--label", "Owned manual", "--arg", "manual-argument", "--sandbox", "confined", "--json")
	if code != 0 {
		t.Fatalf("existing manual ACP registration failed: exit=%d", code)
	}
	var response struct {
		Agent struct {
			Name    string   `json:"name"`
			Command string   `json:"command"`
			Label   string   `json:"label"`
			Args    []string `json:"args"`
			Sandbox string   `json:"sandbox"`
		} `json:"agent"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil ||
		response.Agent.Name != "owned-manual" || response.Agent.Command != command ||
		response.Agent.Label != "Owned manual" || response.Agent.Sandbox != "confined" ||
		!reflect.DeepEqual(response.Agent.Args, []string{"manual-argument"}) {
		t.Fatal("legacy manual ACP registration wire changed")
	}
	f.requireNoInvocation(t)
}

func TestACPPresetCatalogIgnoresCorruptProfileRegistry(t *testing.T) {
	f := newACPPresetTestFixture(t)
	support := filepath.Join(f.home, "support")
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal("fixture: support mkdir failed")
	}
	file := filepath.Join(support, "acp_agents.toml")
	const corrupt = "not valid toml {{{"
	if err := os.WriteFile(file, []byte(corrupt), 0o600); err != nil {
		t.Fatal("fixture: corrupt registry seed failed")
	}
	code, output := execVerb(t, "acp", "ls", "--presets", "--json")
	if code != 0 {
		t.Fatalf("ACP_PRESET_METADATA_MUST_NOT_LOAD_PROFILE_REGISTRY: exit=%d", code)
	}
	var response struct {
		SchemaVersion int               `json:"schema_version"`
		Presets       []json.RawMessage `json:"presets"`
	}
	if err := json.Unmarshal([]byte(output), &response); err != nil || response.SchemaVersion != 1 || len(response.Presets) != 3 {
		t.Fatal("ACP_PRESET_METADATA_ENVELOPE_REQUIRED")
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != corrupt {
		t.Fatal("ACP_PRESET_METADATA_MUTATED_PROFILE_REGISTRY")
	}
	f.requireNoInvocation(t)
}

func TestACPSetupReportFindsPresetBinariesOutsideGUIPath(t *testing.T) {
	f := newACPPresetTestFixture(t)
	local := filepath.Join(f.home, ".local", "bin")
	if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.bin, local); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	for _, item := range acpPresetExpectations {
		t.Run(item.id, func(t *testing.T) {
			code, output := execVerb(t, "setup", "agents", "--agent", item.id, "--json")
			var report setupAgentsReport
			if err := json.Unmarshal([]byte(output), &report); code != 0 || err != nil || len(report.Agents) != 1 {
				t.Fatalf("setup report: exit=%d error=%v", code, err)
			}
			if !report.Agents[0].Installed || report.Agents[0].OnPath {
				t.Fatalf("expected an installed preset outside GUI PATH: %+v", report.Agents[0])
			}
			if code, output := execVerb(t, "acp", "add", item.id, "--preset", item.id, "--sandbox", "none", "--json"); code != 0 {
				t.Fatalf("register preset outside GUI PATH: %d, %s", code, output)
			}
			if item.id == "copilot" {
				code, output = execVerb(t, "setup", "agents", "--agent", item.id, "--install", "--plan", "--json")
				report = setupAgentsReport{}
				if err := json.Unmarshal([]byte(output), &report); code != 0 || err != nil ||
					report.Install != nil || len(report.Agents) != 1 || !report.Agents[0].Installed {
					t.Fatalf("already-installed Copilot must return the installed row without a plan: %d, %s", code, output)
				}
			}
		})
	}
}

func TestACPPresetRegistration(t *testing.T) {
	for _, item := range acpPresetExpectations {
		t.Run(item.id, func(t *testing.T) {
			f := newACPPresetTestFixture(t)
			name := "owned-" + item.id
			code, output := execVerb(t, "acp", "add", name, "--preset", item.id, "--sandbox", "confined", "--json")
			if code != 0 {
				t.Fatalf("ACP_PRESET_REGISTRATION_REQUIRED: %s exit=%d", item.id, code)
			}
			var wire struct {
				Agent struct {
					Name        string            `json:"name"`
					Label       string            `json:"label"`
					Command     string            `json:"command"`
					Args        []string          `json:"args"`
					Env         map[string]string `json:"env"`
					Sandbox     string            `json:"sandbox"`
					EgressHosts []string          `json:"egress_hosts"`
				} `json:"agent"`
			}
			if err := json.Unmarshal([]byte(output), &wire); err != nil {
				t.Fatal("ACP_PRESET_PROFILE_JSON_REQUIRED")
			}
			got := wire.Agent
			if got.Name != name || got.Label != item.label || got.Command != item.command ||
				!reflect.DeepEqual(got.Args, item.args) || got.Sandbox != "confined" {
				t.Fatal("ACP_PRESET_PROFILE_MUST_MATCH_DECLARED_ARGV_LABEL_AND_EXPLICIT_SANDBOX")
			}
			if got.EgressHosts == nil || len(got.EgressHosts) != 0 || len(got.Env) != 0 {
				t.Fatal("ACP_PRESET_MUST_NOT_INVENT_NETWORK_OR_AUTH_ENV")
			}
			code, listed := execVerb(t, "acp", "ls", "--json")
			var legacy struct {
				Agents []struct {
					Name      string `json:"name"`
					Available bool   `json:"available"`
				} `json:"agents"`
			}
			if err := json.Unmarshal([]byte(listed), &legacy); err != nil || code != 0 ||
				len(legacy.Agents) != 1 || legacy.Agents[0].Name != name || !legacy.Agents[0].Available {
				t.Fatal("ACP_PRESET_REGISTRATION_NOT_VISIBLE_AS_ONE_SAVED_PROFILE")
			}
			f.requireNoInvocation(t)
		})
	}
}

func TestACPPresetExplicitNoneStaysExplicit(t *testing.T) {
	f := newACPPresetTestFixture(t)
	code, output := execVerb(t, "acp", "add", "owned-none", "--preset", "cursor", "--sandbox", "none", "--json")
	if code != 0 {
		t.Fatalf("ACP_PRESET_EXPLICIT_POSTURE_REQUIRED: exit=%d", code)
	}
	var wire struct {
		Agent struct {
			Sandbox string `json:"sandbox"`
		} `json:"agent"`
	}
	if err := json.Unmarshal([]byte(output), &wire); err != nil || wire.Agent.Sandbox != "none" {
		t.Fatal("ACP_PRESET_EXPLICIT_NONE_CHANGED")
	}
	f.requireNoInvocation(t)
}

func TestACPPresetRegistrationRefusals(t *testing.T) {
	for _, item := range []struct {
		name, reason string
		args         []string
	}{
		{"unknown", "preset", []string{"acp", "add", "owned", "--preset", "unknown-fixture", "--sandbox", "confined", "--json"}},
		{"empty", "preset", []string{"acp", "add", "owned", "--preset=", "--sandbox", "confined", "--json"}},
		{"missing-sandbox", "sandbox", []string{"acp", "add", "owned", "--preset", "cursor", "--json"}},
		{"invalid-sandbox", "sandbox", []string{"acp", "add", "owned", "--preset", "cursor", "--sandbox", "auto", "--json"}},
		{"command-conflict", "command", []string{"acp", "add", "owned", "--preset", "cursor", "--command", "copilot", "--sandbox", "confined", "--json"}},
		{"empty-command-conflict", "command", []string{"acp", "add", "owned", "--preset", "cursor", "--command=", "--sandbox", "confined", "--json"}},
		{"arg-conflict", "arg", []string{"acp", "add", "owned", "--preset", "cursor", "--arg", "--unreviewed", "--sandbox", "confined", "--json"}},
		{"empty-arg-conflict", "arg", []string{"acp", "add", "owned", "--preset", "cursor", "--arg=", "--sandbox", "confined", "--json"}},
		{"preset-on-ls", "preset", []string{"acp", "ls", "--preset", "cursor", "--json"}},
		{"preset-on-rm", "preset", []string{"acp", "rm", "owned", "--preset", "cursor", "--json"}},
		{"presets-on-rm", "presets", []string{"acp", "rm", "owned", "--presets", "--json"}},
		{"presets-on-add", "presets", []string{"acp", "add", "owned", "--presets", "--sandbox", "confined", "--json"}},
		{"none-with-egress", "egress", []string{"acp", "add", "owned", "--preset", "cursor", "--sandbox", "none", "--egress-host", ".example.invalid", "--json"}},
	} {
		t.Run(item.name, func(t *testing.T) {
			f := newACPPresetTestFixture(t)
			acpPresetRequireRefusal(t, f, item.reason, item.args...)
		})
	}
}

func TestACPPresetMissingBinaryRefuses(t *testing.T) {
	f := newACPPresetTestFixture(t)
	if err := os.Remove(filepath.Join(f.bin, "cursor-agent")); err != nil {
		t.Fatal("fixture: cannot remove owned unavailable-command fixture")
	}
	// No fallback to any owner-installed binary outside this owned PATH.
	t.Setenv("PATH", f.bin)
	acpPresetRequireRefusal(t, f, "not found", "acp", "add", "owned", "--preset", "cursor", "--sandbox", "confined", "--json")
}

func TestACPPresetRegistrationSelfGate(t *testing.T) {
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(key, func(t *testing.T) {
			f := newACPPresetTestFixture(t)
			t.Setenv(key, "1")
			acpPresetRequireRefusal(t, f, "refused inside", "acp", "add", "owned", "--preset", "cursor", "--sandbox", "confined", "--json")
		})
	}
}

// The parent proves the invocation trap discriminates: its owned child must
// fail the SAME zero-invocation assertion after one deliberate fake probe.
// This is a fake process only, not a vendor --version/help or provider turn.
func TestACPPresetNoExecSentinelDiscriminates(t *testing.T) {
	f := newACPPresetTestFixture(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("fixture: cannot resolve own test executable")
	}
	cmd := exec.Command(executable, "-test.run=^TestACPPresetNoExecSentinelProbe$", "-test.count=1")
	cmd.Env = append(os.Environ(), "COMMANDEM_ACP_PRESET_SENTINEL_ROLE=probe")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "ACP_PRESET_PROCESS_INVOKED") {
		t.Fatal("ACP_PRESET_SENTINEL_INVALID: deliberate fake probe did not trigger the zero-invocation assertion")
	}
	if _, statErr := os.Stat(f.marker); statErr != nil {
		t.Fatal("ACP_PRESET_SENTINEL_INVALID: expected fake invocation marker absent")
	}
	t.Log("Owned fake probe produced the named zero-invocation assertion RED in the separate child.")
}

func TestACPPresetNoExecSentinelProbe(t *testing.T) {
	if os.Getenv("COMMANDEM_ACP_PRESET_SENTINEL_ROLE") != "probe" {
		return
	}
	marker := os.Getenv("COMMANDEM_ACP_PRESET_TRAP")
	if marker == "" {
		t.Fatal("ACP_PRESET_SENTINEL_INVALID: missing owned marker path")
	}
	_ = exec.Command("cursor-agent", "--deliberate-fixture-probe").Run()
	acpPresetTestFixture{marker: marker}.requireNoInvocation(t)
}
