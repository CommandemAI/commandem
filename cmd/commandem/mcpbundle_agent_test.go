package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// These controls exercise the real Cobra command path. They write only private
// native config fixtures; attaching a bundle must never start an MCP server.
func bundleAgentFixture(t *testing.T) (string, map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex-home"))
	dir := mcpTestProject(t, "bundleagentfixture")
	return dir, map[string]string{
		"claude": filepath.Join(dir, ".mcp.json"),
		"codex":  filepath.Join(home, "codex-home", "config.toml"),
		"gemini": filepath.Join(dir, ".gemini", "settings.json"),
	}
}

type bundleAgentPayload struct {
	Bundle  string   `json:"bundle"`
	Applied bool     `json:"applied"`
	Agents  []string `json:"agents"`
	Members []struct {
		Name    string `json:"name"`
		Applied bool   `json:"applied"`
		Wrote   bool   `json:"wrote"`
		Skipped string `json:"skipped"`
		Results []struct {
			Agent   string `json:"agent"`
			Path    string `json:"path"`
			Scope   string `json:"scope"`
			Preview bool   `json:"preview"`
			Wrote   bool   `json:"wrote"`
			Skipped string `json:"skipped"`
		} `json:"results"`
	} `json:"members"`
}

func bundleAgentDecode(t *testing.T, out string) bundleAgentPayload {
	t.Helper()
	var p bundleAgentPayload
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("bundle JSON: %v\n%s", err, out)
	}
	return p
}

func bundleAgentExpected(flag string) []string {
	switch flag {
	case "all":
		return []string{"claude", "codex", "gemini"}
	case "":
		return []string{"claude"}
	default:
		return []string{flag}
	}
}

func bundleAgentNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("unexpected config %s: stat %v", path, err)
	}
}

func bundleAgentServers(t *testing.T, agent, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("selected %s config missing: %v", agent, err)
	}
	var root map[string]any
	key := "mcpServers"
	if agent == "codex" {
		err = toml.Unmarshal(b, &root)
		key = "mcp_servers"
	} else {
		err = json.Unmarshal(b, &root)
	}
	if err != nil {
		t.Fatalf("selected %s config invalid: %v", agent, err)
	}
	servers, ok := root[key].(map[string]any)
	if !ok {
		t.Fatalf("selected %s config lacks %s", agent, key)
	}
	return servers
}

func TestMCPBundleAgentApplyTargetsOnlySelectedNativeConfigs(t *testing.T) {
	for _, flag := range []string{"gemini", "codex", "all", "", "claude"} {
		t.Run("agent="+flag, func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			args := []string{"mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--apply", "--json"}
			if flag != "" {
				args = append(args, "--agent", flag)
			}
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("bundle delivery exit%d: %s", code, out)
			}
			p := bundleAgentDecode(t, out)
			if p.Bundle != "web-app" || !p.Applied || len(p.Members) != 3 {
				t.Fatalf("bundle command was not delivered: %+v", p)
			}
			t.Logf("MCP_BUNDLE_AGENT command_delivered=true requested=%q apply=true members=%d", flag, len(p.Members))
			want := bundleAgentExpected(flag)
			if !reflect.DeepEqual(p.Agents, want) {
				t.Errorf("selected agents=%v want%v", p.Agents, want)
			}
			for agent, path := range paths {
				selected := false
				for _, a := range want {
					selected = selected || a == agent
				}
				if !selected {
					bundleAgentNoFile(t, path)
					continue
				}
				servers := bundleAgentServers(t, agent, path)
				if len(servers) != 2 {
					t.Errorf("%s servers=%v want exactly two zero-config members", agent, servers)
				}
				for _, name := range []string{"playwright", "chrome-devtools"} {
					spec, ok := servers[name].(map[string]any)
					if !ok || spec["command"] != "npx" {
						t.Errorf("%s/%s absent or incorrect: %v", agent, name, servers[name])
					}
				}
				if _, ok := servers["github-readonly"]; ok {
					t.Error("auth member silently attached")
				}
			}
			for _, m := range p.Members {
				if m.Name == "github-readonly" {
					if m.Skipped == "" {
						t.Error("auth member lacks skip reason")
					}
					continue
				}
				if len(m.Results) != len(want) {
					t.Errorf("%s outcomes=%d want%d", m.Name, len(m.Results), len(want))
				}
				for _, r := range m.Results {
					if !r.Wrote || r.Preview || r.Skipped != "" || r.Path != paths[r.Agent] {
						t.Errorf("untruthful applied outcome: %+v", r)
					}
				}
			}
		})
	}
}

func TestMCPBundleAgentPreviewNamesTargetsAndWritesNothing(t *testing.T) {
	for _, flag := range []string{"", "claude", "gemini", "codex", "all"} {
		t.Run("agent="+flag, func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			args := []string{"mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--json"}
			if flag != "" {
				args = append(args, "--agent", flag)
			}
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("preview exit%d: %s", code, out)
			}
			p := bundleAgentDecode(t, out)
			if p.Applied {
				t.Error("preview claims apply")
			}
			want := bundleAgentExpected(flag)
			if !reflect.DeepEqual(p.Agents, want) {
				t.Errorf("preview agents=%v want%v", p.Agents, want)
			}
			for _, m := range p.Members {
				if m.Name == "github-readonly" {
					continue
				}
				if len(m.Results) != len(want) {
					t.Errorf("%s preview has no exact target inventory", m.Name)
				}
				for _, r := range m.Results {
					scope := "project"
					if r.Agent == "codex" {
						scope = "global"
					}
					if r.Path != paths[r.Agent] || r.Scope != scope || !r.Preview || r.Wrote {
						t.Errorf("untruthful preview target: %+v", r)
					}
				}
			}
			for _, path := range paths {
				bundleAgentNoFile(t, path)
			}
			bundleAgentNoFile(t, filepath.Dir(paths["codex"]))
			bundleAgentNoFile(t, filepath.Dir(paths["gemini"]))
		})
	}
}

func TestMCPBundleAgentInvalidRefusesBeforeAnyWrite(t *testing.T) {
	for _, apply := range []bool{false, true} {
		t.Run(map[bool]string{false: "preview", true: "apply"}[apply], func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			args := []string{"mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--agent", "not-an-agent"}
			if apply {
				args = append(args, "--apply")
			}
			code, out := execVerb(t, args...)
			if code != 2 || !strings.Contains(out, "--agent") {
				t.Errorf("expected agent refusal2, got%d: %s", code, out)
			}
			for _, path := range paths {
				bundleAgentNoFile(t, path)
			}
		})
	}
}

func TestMCPBundleAgentAllReportsPartialCorruptTargetWithoutClobber(t *testing.T) {
	_, paths := bundleAgentFixture(t)
	corrupt := []byte("[mcp_servers.broken\n")
	if err := os.MkdirAll(filepath.Dir(paths["codex"]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths["codex"], corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--agent", "all", "--apply", "--json")
	if code != 0 {
		t.Fatalf("existing bundle partial-status contract exit%d: %s", code, out)
	}
	p := bundleAgentDecode(t, out)
	for _, m := range p.Members {
		if m.Name == "github-readonly" {
			continue
		}
		if len(m.Results) != 3 {
			t.Errorf("%s missing per-agent partial outcomes", m.Name)
		}
		for _, r := range m.Results {
			if r.Agent == "codex" {
				if r.Wrote || r.Skipped == "" {
					t.Errorf("corruption not refused: %+v", r)
				}
			} else if !r.Wrote {
				t.Errorf("healthy target not independently written: %+v", r)
			}
		}
	}
	got, err := os.ReadFile(paths["codex"])
	if err != nil || string(got) != string(corrupt) {
		t.Errorf("corrupt selected config changed: %v", err)
	}
	for _, a := range []string{"claude", "gemini"} {
		if len(bundleAgentServers(t, a, paths[a])) != 2 {
			t.Errorf("healthy %s missing writes", a)
		}
	}
}

func TestMCPBundleAgentReapplyAndForcePreserveUnrelatedAndNonselected(t *testing.T) {
	for _, agent := range []string{"claude", "gemini", "codex"} {
		t.Run(agent, func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			for a, path := range paths {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				seed := `{"other":"keep","mcpServers":{"mine":{"command":"keep"},"playwright":{"command":"original"}}}` + "\n"
				if a == "codex" {
					seed = "other = \"keep\"\n[mcp_servers.mine]\ncommand = \"keep\"\n[mcp_servers.playwright]\ncommand = \"original\"\n"
				}
				if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := map[string]string{}
			for a, path := range paths {
				b, _ := os.ReadFile(path)
				before[a] = string(b)
			}
			for _, force := range []bool{false, true} {
				args := []string{"mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--agent", agent, "--apply", "--json"}
				if force {
					args = append(args, "--force")
				}
				code, out := execVerb(t, args...)
				if code != 0 {
					t.Fatalf("apply exit%d: %s", code, out)
				}
				servers := bundleAgentServers(t, agent, paths[agent])
				want := "original"
				if force {
					want = "npx"
				}
				if servers["playwright"].(map[string]any)["command"] != want {
					t.Errorf("force%t selected existing server wrong", force)
				}
				if servers["mine"].(map[string]any)["command"] != "keep" {
					t.Error("unrelated server clobbered")
				}
				b, _ := os.ReadFile(paths[agent])
				if !strings.Contains(string(b), "other") || !strings.Contains(string(b), "keep") {
					t.Error("unrelated top-level key lost")
				}
				for a, path := range paths {
					if a != agent {
						b, _ := os.ReadFile(path)
						if string(b) != before[a] {
							t.Errorf("nonselected %s changed", a)
						}
					}
				}
			}
		})
	}
}

func TestMCPBundleAgentAuthFollowupKeepsRequestedAgent(t *testing.T) {
	for _, agent := range []string{"gemini", "codex", "all"} {
		t.Run(agent, func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			code, out := execVerb(t, "mcp", "add", "bundleagentfixture", "--bundle", "data", "--agent", agent, "--apply", "--json")
			if code != 0 {
				t.Fatalf("auth-only existing bundle contract exit%d: %s", code, out)
			}
			p := bundleAgentDecode(t, out)
			if len(p.Members) != 2 {
				t.Fatalf("auth-only member delivery=%d", len(p.Members))
			}
			for _, m := range p.Members {
				if m.Wrote || !strings.Contains(m.Skipped, "--agent "+agent) {
					t.Errorf("followup loses target or claims write: %+v", m)
				}
			}
			for _, path := range paths {
				bundleAgentNoFile(t, path)
			}
		})
	}
}

func TestMCPBundleAgentSingleCorruptTargetRemainsUnchanged(t *testing.T) {
	_, paths := bundleAgentFixture(t)
	corrupt := []byte(`{"mcpServers":BROKEN`)
	if err := os.MkdirAll(filepath.Dir(paths["gemini"]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths["gemini"], corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--agent", "gemini", "--apply", "--json")
	if code != 0 {
		t.Fatalf("existing bundle error-reporting status changed: exit%d: %s", code, out)
	}
	p := bundleAgentDecode(t, out)
	for _, m := range p.Members {
		if m.Name == "github-readonly" {
			continue
		}
		if m.Wrote || len(m.Results) != 1 {
			t.Errorf("untruthful corrupt target outcome: %+v", m)
			continue
		}
		if r := m.Results[0]; r.Agent != "gemini" || r.Wrote || r.Skipped == "" {
			t.Errorf("corruption not refused: %+v", r)
		}
	}
	got, err := os.ReadFile(paths["gemini"])
	if err != nil || string(got) != string(corrupt) {
		t.Errorf("corrupt target changed: %v", err)
	}
	bundleAgentNoFile(t, paths["claude"])
	bundleAgentNoFile(t, paths["codex"])
}

func TestMCPBundleAgentCodexTextDisclosesGlobalPreviewAndApply(t *testing.T) {
	for _, apply := range []bool{false, true} {
		t.Run(map[bool]string{false: "preview", true: "apply"}[apply], func(t *testing.T) {
			_, paths := bundleAgentFixture(t)
			args := []string{"mcp", "add", "bundleagentfixture", "--bundle", "web-app", "--agent", "codex"}
			if apply {
				args = append(args, "--apply")
			}
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("bundle exit%d: %s", code, out)
			}
			if !strings.Contains(out, "GLOBAL") || !strings.Contains(out, paths["codex"]) || !strings.Contains(out, "[codex]") {
				t.Errorf("selected global target not disclosed: %s", out)
			}
			if !apply {
				for _, path := range paths {
					bundleAgentNoFile(t, path)
				}
			}
		})
	}
}
