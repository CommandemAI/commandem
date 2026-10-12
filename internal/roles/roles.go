// Package roles resolves configured task tiers without probing providers or
// spawning agents. Runtime availability and explicit flags belong to callers.
package roles

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type Role string

const (
	Super    Role = "super"
	Worker   Role = "worker"
	Research Role = "research"
	Trivial  Role = "trivial"
)

type Binding struct {
	Agent, Model, Effort string
	// Account and FallbackAccount are non-secret provider Profile names. They
	// travel with the role binding so unattended dispatch can resolve identity
	// without consulting app-only state. The fallback is declarative here;
	// runtime failover remains an explicit, separately receipted operation.
	Account, FallbackAccount string
}

// All returns the built-in roles in display order.
func All() []Role { return []Role{Super, Worker, Research, Trivial} }

func (r Role) Valid() bool {
	for _, known := range All() {
		if r == known {
			return true
		}
	}
	return false
}

// Parse accepts an agent with an optional model. Split only once because model
// identifiers may themselves contain slashes (for example local model paths).
func Parse(value string) (Binding, error) {
	parts := strings.Split(strings.TrimSpace(value), ";")
	value, effort, hasEffort := strings.Cut(parts[0], "@")
	agent, model, _ := strings.Cut(value, "/")
	agent = strings.TrimSpace(agent)
	_, apiProfile := provider.AgentProfileName(agent)
	if !apiProfile {
		agent = strings.ToLower(agent)
	}
	if !apiProfile && agent != "local" && agent != "apple" {
		if _, ok := agentcli.Lookup(agent); !ok {
			return Binding{}, fmt.Errorf("unknown role agent %q (known: %s, local, apple)", agent, strings.Join(agentcli.Names(), ", "))
		}
	}
	if hasEffort && !ValidEffort(agent, effort) {
		return Binding{}, fmt.Errorf("invalid effort %q for %s", effort, agent)
	}
	binding := Binding{Agent: agent, Model: strings.TrimSpace(model), Effort: effort}
	seen := map[string]bool{}
	for _, raw := range parts[1:] {
		key, val, ok := strings.Cut(strings.TrimSpace(raw), "=")
		val = strings.TrimSpace(val)
		if !ok || val == "" || seen[key] {
			return Binding{}, fmt.Errorf("invalid role binding attribute %q", raw)
		}
		seen[key] = true
		switch key {
		case "account":
			binding.Account = val
		case "fallback":
			binding.FallbackAccount = val
		default:
			return Binding{}, fmt.Errorf("unknown role binding attribute %q", key)
		}
	}
	return binding, nil
}

// Resolve selects manifest > global > default. Invalid hand-edited bindings
// are ignored; the writing CLI rejects them. An unknown role has no default.
// The trivial binding describes the preferred provider; availability fallback
// (apple > local > claude/haiku) is a runtime concern, not a settings rewrite.
func Resolve(cfg registry.ProjectConfig, prefs support.Preferences, role Role) (Binding, string) {
	for _, candidate := range []struct{ value, source string }{
		{cfg.Roles[string(role)], "manifest"}, {prefs.Roles[string(role)], "global"},
	} {
		if binding, err := Parse(candidate.value); err == nil {
			return binding, candidate.source
		}
	}
	defaults := map[Role]Binding{
		Super:    {Agent: "claude", Model: "opus"},
		Worker:   {Agent: "claude", Model: "sonnet"},
		Research: {Agent: "claude", Model: "haiku"},
		Trivial:  {Agent: "apple"},
	}
	return defaults[role], "default"
}

func TaskKinds() []string { return []string{"plan", "review", "implement", "research", "trivial"} }
func ValidTask(kind string) bool {
	for _, known := range TaskKinds() {
		if kind == known {
			return true
		}
	}
	return false
}
func ResolveTask(cfg registry.ProjectConfig, prefs support.Preferences, kind string) Role {
	role, _ := ResolveTaskSource(cfg, prefs, kind)
	return role
}
func ResolveTaskSource(cfg registry.ProjectConfig, prefs support.Preferences, kind string) (Role, string) {
	if !ValidTask(kind) {
		return "", "default"
	}
	for _, c := range []struct{ value, source string }{{cfg.RolesTasks[kind], "manifest"}, {prefs.RolesTasks[kind], "global"}} {
		if Role(c.value).Valid() {
			return Role(c.value), c.source
		}
	}
	return map[string]Role{"plan": Super, "review": Super, "implement": Worker, "research": Research, "trivial": Trivial}[kind], "default"
}

// ValidEffort mirrors ChatEffortPrefs' provider-specific picker vocabulary.
func ValidEffort(agent, effort string) bool {
	values := []string{"default"}
	switch agent {
	case "claude":
		values = append(values, "low", "medium", "high", "xhigh", "max")
	case "codex":
		values = append(values, "minimal", "low", "medium", "high", "xhigh", "max", "ultra")
	case "antigravity":
		values = append(values, "low", "medium", "high")
	}
	for _, v := range values {
		if v == effort {
			return true
		}
	}
	return false
}
func (b Binding) String() string {
	s := b.Agent
	if b.Model != "" {
		s += "/" + b.Model
	}
	if b.Effort != "" {
		s += "@" + b.Effort
	}
	if b.Account != "" {
		s += ";account=" + b.Account
	}
	if b.FallbackAccount != "" {
		s += ";fallback=" + b.FallbackAccount
	}
	return s
}
func Enforcement(cfg registry.ProjectConfig, prefs support.Preferences) (string, int) {
	mode, cap := prefs.RolesEnforceEdits, prefs.RolesReadCapLines
	if cfg.RolesEnforceEdits != "" {
		mode = cfg.RolesEnforceEdits
	}
	if cfg.RolesReadCapLines != nil {
		cap = *cfg.RolesReadCapLines
	}
	if mode != "delegate" {
		mode = "off"
	}
	return mode, cap
}

// DemotionPolicy resolves the global interactive-chat demotion-handling
// preference and its countdown length, applying the built-in defaults
// (auto, 8s) and defensively clamping a hand-edited out-of-range seconds
// value rather than trusting SavePreferences' validation to have run.
func DemotionPolicy(prefs support.Preferences) (mode string, countdownSeconds int) {
	mode = prefs.RolesDemotionMode
	switch mode {
	case "ask", "never":
	default:
		mode = "auto"
	}
	countdownSeconds = prefs.RolesDemotionCountdownSeconds
	if countdownSeconds <= 0 {
		countdownSeconds = 8
	}
	if countdownSeconds < 3 {
		countdownSeconds = 3
	}
	if countdownSeconds > 30 {
		countdownSeconds = 30
	}
	return mode, countdownSeconds
}

// ModelFamily uses the same short aliases as ChatModelPrefs; full pinned Claude
// IDs belong to their alias family. Other provider IDs compare exactly.
func ModelFamily(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "default" {
		return ""
	}
	for _, family := range []string{"fable", "opus", "sonnet", "haiku"} {
		if m == family || strings.HasPrefix(m, "claude-"+family+"-") {
			return family
		}
	}
	return m
}

// SuperFloor selects the project override, then the global minimum. Unknown
// hand-edited values retain the conservative default.
func SuperFloor(cfg registry.ProjectConfig, prefs support.Preferences) string {
	for _, value := range []string{cfg.RolesSuperFloor, prefs.RolesSuperFloor} {
		switch value {
		case "hard", "moderate", "off":
			return value
		}
	}
	return "hard"
}

// Demote is pure. An omitted floor means hard. Empty effort means retain the
// destination binding's effort; only trivial work overrides it to low.
func Demote(role Role, tier, kind string, floor ...string) (Role, string, string) {
	minimum := "hard"
	if len(floor) > 0 {
		minimum = floor[0]
	}
	if role != Super || minimum == "off" {
		return role, "", ""
	}
	switch tier {
	case "trivial":
		return Trivial, "low", "mechanical request below the super floor"
	case "simple":
		if kind == "implement" {
			return Worker, "", "implementation fits the worker role"
		}
		return Research, "", "read-only work fits the research role"
	case "moderate":
		if minimum == "hard" {
			return Worker, "", "routine work below the hard floor"
		}
	}
	return role, "", ""
}
