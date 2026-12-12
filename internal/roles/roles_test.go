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

// TestResolveForTheaterPrecedence is theater synergy #5's own precedence
// test (the operation runner design note (internal)'s extracted theater primitive +
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 5):
// manifest > theater > global > default, with the theater layer only ever
// consulted when an EXPLICIT theater name is passed in (never derived or
// guessed by this function).
func TestResolveForTheaterPrecedence(t *testing.T) {
	prefs := support.Preferences{
		Roles: map[string]string{"worker": "claude/sonnet"},
		RolesByTheater: map[string]map[string]string{
			"web-presence": {"worker": "codex/gpt-5"},
		},
	}
	cfg := registry.ProjectConfig{}

	// No theater named: identical to Resolve (global wins, since manifest
	// is empty) -- zero behavior change for every caller that predates
	// theaters.
	if got, source := ResolveForTheater(cfg, prefs, "", Worker); got != (Binding{Agent: "claude", Model: "sonnet"}) || source != "global" {
		t.Fatalf("no theater: %+v %s", got, source)
	}
	if got, source := Resolve(cfg, prefs, Worker); got != (Binding{Agent: "claude", Model: "sonnet"}) || source != "global" {
		t.Fatalf("Resolve must equal ResolveForTheater(\"\", ...): %+v %s", got, source)
	}

	// A declared theater with a binding wins over global, and the source
	// names it explicitly -- "theater:<name>" -- so a caller can disclose
	// WHICH layer actually won.
	got, source := ResolveForTheater(cfg, prefs, "web-presence", Worker)
	if got != (Binding{Agent: "codex", Model: "gpt-5"}) || source != "theater:web-presence" {
		t.Fatalf("theater: %+v %s", got, source)
	}

	// An unknown/undeclared theater name falls through to global, same as
	// no theater at all -- an op lane in a theater with no declared
	// binding must not refuse or error, just inherit the global default.
	got, source = ResolveForTheater(cfg, prefs, "undeclared-theater", Worker)
	if got != (Binding{Agent: "claude", Model: "sonnet"}) || source != "global" {
		t.Fatalf("undeclared theater: %+v %s", got, source)
	}

	// The project's own manifest override still wins over the theater
	// layer -- "manifest > theater", never the reverse.
	cfg.Roles = map[string]string{"worker": "gemini/flash"}
	got, source = ResolveForTheater(cfg, prefs, "web-presence", Worker)
	if got != (Binding{Agent: "gemini", Model: "flash"}) || source != "manifest" {
		t.Fatalf("manifest over theater: %+v %s", got, source)
	}

	// An invalid (unparseable) manifest override is skipped in favor of
	// the theater, same as the existing manifest/global fallthrough.
	cfg.Roles["worker"] = "invalid/model"
	got, source = ResolveForTheater(cfg, prefs, "web-presence", Worker)
	if got != (Binding{Agent: "codex", Model: "gpt-5"}) || source != "theater:web-presence" {
		t.Fatalf("invalid manifest falls through to theater: %+v %s", got, source)
	}

	// An invalid theater binding is skipped in favor of global, mirroring
	// the existing invalid-manifest-falls-through-to-global behavior.
	cfg.Roles = nil
	prefs.RolesByTheater["web-presence"] = map[string]string{"worker": "invalid/model"}
	got, source = ResolveForTheater(cfg, prefs, "web-presence", Worker)
	if got != (Binding{Agent: "claude", Model: "sonnet"}) || source != "global" {
		t.Fatalf("invalid theater falls through to global: %+v %s", got, source)
	}

	// Theater name matching is case-insensitive (trimmed), mirroring every
	// other fleet-wide theater/tag/group comparison.
	prefs.RolesByTheater["web-presence"] = map[string]string{"worker": "codex/gpt-5"}
	got, source = ResolveForTheater(cfg, prefs, "  Web-Presence  ", Worker)
	if got != (Binding{Agent: "codex", Model: "gpt-5"}) || source != "theater:Web-Presence" {
		t.Fatalf("case-insensitive theater lookup: %+v %s", got, source)
	}
}

// TestResolveForTheaterMultipleTheatersStayIndependent proves the
// multi-theater behavior this synergy must get right: two different
// theaters' role tables never bleed into each other, and a lane routed
// under one theater is unaffected by what another theater declares for
// the SAME role name.
func TestResolveForTheaterMultipleTheatersStayIndependent(t *testing.T) {
	prefs := support.Preferences{
		RolesByTheater: map[string]map[string]string{
			"web-presence":  {"worker": "codex/gpt-5"},
			"data-platform": {"worker": "local/vendor-model", "super": "claude/opus"},
		},
	}
	cfg := registry.ProjectConfig{}

	if got, source := ResolveForTheater(cfg, prefs, "web-presence", Worker); got != (Binding{Agent: "codex", Model: "gpt-5"}) || source != "theater:web-presence" {
		t.Fatalf("web-presence worker: %+v %s", got, source)
	}
	if got, source := ResolveForTheater(cfg, prefs, "data-platform", Worker); got != (Binding{Agent: "local", Model: "vendor-model"}) || source != "theater:data-platform" {
		t.Fatalf("data-platform worker: %+v %s", got, source)
	}
	// data-platform declares a super binding; web-presence does not --
	// resolving super under web-presence must fall through to default,
	// never leak data-platform's binding across theater names.
	defaultSuper := Binding{Agent: "claude", Model: "opus"}
	if got, source := ResolveForTheater(cfg, prefs, "web-presence", Super); got != defaultSuper || source != "default" {
		t.Fatalf("web-presence super must not inherit data-platform's binding: %+v %s", got, source)
	}
	if got, source := ResolveForTheater(cfg, prefs, "data-platform", Super); got != (Binding{Agent: "claude", Model: "opus"}) || source != "theater:data-platform" {
		t.Fatalf("data-platform super: %+v %s", got, source)
	}
}
