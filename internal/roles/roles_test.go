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
	if got, err := Parse(" CLAUDE/opus "); err != nil || got != (Binding{Agent: "claude", Model: "opus"}) {
		t.Fatalf("normalized: %+v %v", got, err)
	}
	for _, value := range []string{"", "unknown/opus", "/opus"} {
		if _, err := Parse(value); err == nil {
			t.Errorf("accepted invalid binding %q", value)
		}
	}
	defaults := []Binding{{Agent: "claude", Model: "opus"}, {Agent: "claude", Model: "sonnet"}, {Agent: "claude", Model: "haiku"}, {Agent: "apple", Model: ""}}
	for i, role := range All() {
		got, source := Resolve(registry.ProjectConfig{}, support.Preferences{}, role)
		if got != defaults[i] || source != "default" {
			t.Fatalf("%s: %+v %s", role, got, source)
		}
	}
	prefs := support.Preferences{Roles: map[string]string{"worker": "codex/gpt-5-codex"}}
	cfg := registry.ProjectConfig{Roles: map[string]string{"worker": "gemini/flash"}}
	if got, source := Resolve(registry.ProjectConfig{}, prefs, Worker); got != (Binding{Agent: "codex", Model: "gpt-5-codex"}) || source != "global" {
		t.Fatalf("global: %+v %s", got, source)
	}
	if got, source := Resolve(cfg, prefs, Worker); got != (Binding{Agent: "gemini", Model: "flash"}) || source != "manifest" {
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

func TestRolesParseEffort(t *testing.T) {
	for _, value := range []string{"claude/opus@medium", "claude/sonnet@high", "codex/gpt-5-codex@xhigh", "claude/opus"} {
		got, err := Parse(value)
		if err != nil || got.String() != value {
			t.Fatalf("Parse(%q) = %+v, %v", value, got, err)
		}
		if value == "claude/opus" && got.Effort != "" {
			t.Fatal("omitted effort must stay empty")
		}
	}
	if _, err := Parse("claude/opus@bogus"); err == nil {
		t.Fatal("accepted bad effort")
	}
}

func TestRolesParseAPIProfileAgent(t *testing.T) {
	got, err := Parse("api:TeamCase/vendor/model")
	if err != nil || got != (Binding{Agent: "api:TeamCase", Model: "vendor/model"}) {
		t.Fatalf("Parse API profile = %+v, %v", got, err)
	}
	if _, err := Parse("api:bad name/model"); err == nil {
		t.Fatal("accepted invalid API profile agent")
	}
	if _, err := Parse("api:TeamCase/model@high"); err == nil {
		t.Fatal("accepted non-portable effort for API profile")
	}
}

func TestRolesParseAccountBinding(t *testing.T) {
	value := "codex/gpt-5-codex@high;account=work;fallback=personal"
	got, err := Parse(value)
	if err != nil || got.String() != value || got.Account != "work" || got.FallbackAccount != "personal" {
		t.Fatalf("Parse(%q) = %+v, %v", value, got, err)
	}
	for _, bad := range []string{
		"codex@great;account=", "codex;unknown=work", "codex;account=work;account=again",
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted invalid binding %q", bad)
		}
	}
}

func TestRolesResolveTask(t *testing.T) {
	defaults := map[string]Role{"plan": Super, "review": Super, "implement": Worker, "research": Research, "trivial": Trivial}
	for kind, fallback := range defaults {
		for _, tc := range []struct {
			name, manifest, global string
			want                   Role
			source                 string
		}{
			{"default", "", "", fallback, "default"},
			{"global", "", "worker", Worker, "global"},
			{"manifest", "super", "worker", Super, "manifest"},
			{"invalid manifest", "nonesuch", "research", Research, "global"},
			{"invalid global", "", "nonesuch", fallback, "default"},
			{"both invalid", "nonesuch", "nonesuch", fallback, "default"},
			{"manifest over invalid global", "trivial", "nonesuch", Trivial, "manifest"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				cfg := registry.ProjectConfig{RolesTasks: map[string]string{kind: tc.manifest}}
				prefs := support.Preferences{RolesTasks: map[string]string{kind: tc.global}}
				got, source := ResolveTaskSource(cfg, prefs, kind)
				if got != tc.want || source != tc.source {
					t.Fatalf("got %q/%s, want %q/%s", got, source, tc.want, tc.source)
				}
				if got := ResolveTask(cfg, prefs, kind); got != tc.want {
					t.Fatalf("ResolveTask = %q, want %q", got, tc.want)
				}
			})
		}
	}
	cfg := registry.ProjectConfig{RolesTasks: map[string]string{"unknown": "super"}}
	prefs := support.Preferences{RolesTasks: map[string]string{"unknown": "worker"}}
	if got, source := ResolveTaskSource(cfg, prefs, "unknown"); got != "" || source != "default" {
		t.Fatalf("unknown: %q/%s", got, source)
	}
	if got := ResolveTask(cfg, prefs, "unknown"); got != "" {
		t.Fatalf("unknown: %q", got)
	}
}
