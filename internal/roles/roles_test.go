package roles

import (
	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"testing"
)

func TestRolesParseAndResolve(t *testing.T) {
	for _, agent := range append(agentcli.Names(), "local", "apple") {
		for _, suffix := range []string{"", "/", "/vendor/model:latest"} {
			got, err := Parse(agent + suffix)
			if err != nil || got.Agent != agent {
				t.Fatalf("Parse(%q): %+v, %v", agent+suffix, got, err)
			}
			if suffix == "/vendor/model:latest" && got.Model != "vendor/model:latest" {
				t.Fatal(got)
			}
		}
	}
	if got, err := Parse(" CLAUDE/opus "); err != nil || got != (Binding{"claude", "opus"}) {
		t.Fatalf("normalized: %+v %v", got, err)
	}
	for _, value := range []string{"", "unknown/opus", "/opus"} {
		if _, err := Parse(value); err == nil {
			t.Errorf("accepted invalid binding %q", value)
		}
	}
	defaults := []Binding{{"claude", "opus"}, {"claude", "sonnet"}, {"claude", "haiku"}, {"apple", ""}}
	for i, role := range All() {
		got, source := Resolve(registry.ProjectConfig{}, support.Preferences{}, role)
		if got != defaults[i] || source != "default" {
			t.Fatalf("%s: %+v %s", role, got, source)
		}
	}
	prefs := support.Preferences{Roles: map[string]string{"worker": "codex/gpt-5-codex"}}
	cfg := registry.ProjectConfig{Roles: map[string]string{"worker": "gemini/flash"}}
	if got, source := Resolve(registry.ProjectConfig{}, prefs, Worker); got != (Binding{"codex", "gpt-5-codex"}) || source != "global" {
		t.Fatalf("global: %+v %s", got, source)
	}
	if got, source := Resolve(cfg, prefs, Worker); got != (Binding{"gemini", "flash"}) || source != "manifest" {
		t.Fatalf("manifest: %+v %s", got, source)
	}
	cfg.Roles["worker"] = "invalid/model"
	if got, source := Resolve(cfg, prefs, Worker); got.Agent != "codex" || source != "global" {
		t.Fatalf("invalid manifest: %+v %s", got, source)
	}
	prefs.Roles["worker"] = "invalid/model"
	if got, source := Resolve(cfg, prefs, Worker); got != defaults[1] || source != "default" {
		t.Fatalf("invalid global: %+v %s", got, source)
	}
}
