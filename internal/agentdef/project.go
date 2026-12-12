package agentdef

import (
	"fmt"
	"strings"
)

// Project maps a definition onto one swarm worker's engine (design:
// the swarm agent teams design note (internal) section 4.2). It is PURE: no I/O, no
// mutation of its input, deterministic.
//
// Section 5.1 invariant, by construction: Applied carries no deny-set,
// tool-list, sandbox or web field at all, so no input can express a removal
// from the deny floor or a web lift. The only things a definition can
// contribute are an engine/model/effort choice and a list of field names
// that were honoured. Anything that would restrict or lift (tools.allow,
// allow_web, mcp_servers, subagents, a non-edit permission mode) is either
// honoured as a no-op posture (mode=edit, the default swarm posture) or
// reported as an unhonoured SAFETY field, which the caller must turn into a
// refusal to execute. Fields the design marks UNVERIFIED are refused, never
// claimed.

// FieldClass is the design's section 4.3 class of a definition field.
type FieldClass string

const (
	ClassSafety  FieldClass = "safety"
	ClassQuality FieldClass = "quality"
)

// UnhonouredField is a definition field that cannot be applied to the worker.
type UnhonouredField struct {
	Field  string     `json:"field"`
	Class  FieldClass `json:"class"`
	Reason string     `json:"reason"`
}

// ProjectContext carries the template worker's own explicit fields, which
// take precedence over the definition (section 4.1).
type ProjectContext struct{ ExplicitAgent, ExplicitModel, ExplicitEffort string }

// Applied is the projection result. A non-empty Conflict means the worker is
// refused (Decision 5 and unsupported engines); other fields are then only
// informational.
type Applied struct {
	Engine, Model, Effort string
	// Role and Account are what the definition names. An account selects
	// spend, so it is always reported (design 4.1).
	Role, Account string
	Honoured      []string
	Unhonoured    []UnhonouredField
	Conflict      string
}

// Project computes how def applies to a worker dispatched on engine.
func Project(def *Definition, engine string, ctx ProjectContext) Applied {
	a := Applied{Engine: engine}
	if def == nil {
		a.Conflict = "worker has no readable definition"
		return a
	}
	engine = strings.TrimSpace(engine)
	switch engine {
	case "claude", "codex", "gemini", "antigravity", "local":
	default:
		a.Conflict = fmt.Sprintf("engine %q has no definition projection row (definitions apply to claude, codex, gemini, antigravity and local only)", engine)
		return a
	}
	if want := string(def.Routing.Engine); want != "" {
		if ctx.ExplicitAgent != "" && ctx.ExplicitAgent != want {
			a.Conflict = fmt.Sprintf("worker sets agent %q but definition %q names engine %q; remove one of them", ctx.ExplicitAgent, def.Slug, want)
			return a
		}
		if want != engine {
			a.Conflict = fmt.Sprintf("worker resolves to engine %q but definition %q names engine %q; remove one of them", engine, def.Slug, want)
			return a
		}
		a.Honoured = append(a.Honoured, "routing.engine")
	} else if ctx.ExplicitAgent != "" && ctx.ExplicitAgent != engine {
		a.Conflict = fmt.Sprintf("worker sets agent %q but resolves to engine %q", ctx.ExplicitAgent, engine)
		return a
	}

	safety := func(field, reason string) {
		a.Unhonoured = append(a.Unhonoured, UnhonouredField{Field: field, Class: ClassSafety, Reason: reason})
	}
	quality := func(field, reason string) {
		a.Unhonoured = append(a.Unhonoured, UnhonouredField{Field: field, Class: ClassQuality, Reason: reason})
	}
	// Engines whose unattended floor was not verified in the design (section
	// 13) refuse every safety-class field, including an otherwise benign one.
	unverifiedFloor := engine == "antigravity" || engine == "local"

	// model.id with same-engine explicit override.
	model, modelNote := def.Model.ID, "model.id"
	if ctx.ExplicitModel != "" {
		model = ctx.ExplicitModel
		modelNote = "model.id (overridden by worker model " + ctx.ExplicitModel + ")"
	}
	if model != "" {
		if engine != "claude" && looksLikeClaudeModel(model) {
			a.Conflict = fmt.Sprintf("model %q is a claude model but the worker engine is %q", model, engine)
			return a
		}
		a.Model = model
		a.Honoured = append(a.Honoured, modelNote)
	}
	// model.effort.
	effort, effortNote := def.Model.Effort, "model.effort"
	if ctx.ExplicitEffort != "" {
		effort = ctx.ExplicitEffort
		effortNote = "model.effort (overridden by worker effort " + ctx.ExplicitEffort + ")"
	}
	if effort != "" {
		ok := false
		switch engine {
		case "claude":
			ok = effort == "low" || effort == "medium" || effort == "high" || effort == "xhigh" || effort == "max"
		case "codex":
			// The code disagrees with itself about xhigh/max/ultra on codex
			// (agentproxy.go says Claude-only; chat.go and roles.ValidEffort
			// accept them "depending on model"), and the installed codex CLI
			// does not validate model_reasoning_effort at config load, so
			// only the vendor's core scale is claimed.
			ok = effort == "minimal" || effort == "low" || effort == "medium" || effort == "high"
		case "antigravity":
			ok = effort == "low" || effort == "medium" || effort == "high"
		}
		if ok {
			a.Effort = effort
			a.Honoured = append(a.Honoured, effortNote)
		} else {
			reason := fmt.Sprintf("engine %s does not accept effort %q", engine, effort)
			if engine == "codex" {
				reason = fmt.Sprintf("codex effort %q is model-dependent and could not be verified without a model call; only minimal, low, medium and high are claimed", effort)
			}
			quality("model.effort", reason)
		}
	}
	if def.Model.Speed != "" {
		quality("model.speed", "no dispatch consumer for model.speed")
	}
	if def.Model.InferenceGeo != "" {
		quality("model.inference_geo", "no dispatch consumer for model.inference_geo")
	}
	if def.Routing.Role != "" {
		a.Role = def.Routing.Role
		a.Honoured = append(a.Honoured, "routing.role")
	}
	if def.Routing.Account != "" {
		a.Account = def.Routing.Account
		a.Honoured = append(a.Honoured, "routing.account")
	}
	if strings.TrimSpace(def.System) != "" {
		a.Honoured = append(a.Honoured, "system (task preamble in the worker goal, not a system-role instruction)")
	}

	// Safety class.
	if len(def.Tools.Allow) > 0 {
		if engine == "claude" {
			safety("tools.allow", "claude tool narrowing mechanism is unverified (design spike S0); refusing rather than claiming it is honoured")
		} else {
			safety("tools.allow", fmt.Sprintf("engine %s has no per-tool allowlist surface", engine))
		}
	}
	if len(def.Tools.Custom) > 0 {
		safety("tools.custom", "custom tools cannot be applied to a swarm worker")
	}
	switch def.Permissions.Mode {
	case PermissionEdit:
		if unverifiedFloor {
			safety("permissions.mode", fmt.Sprintf("mode edit on %s is refused: its unattended floor is not verified", engine))
		} else {
			a.Honoured = append(a.Honoured, "permissions.mode")
		}
	case PermissionPlan:
		safety("permissions.mode", "mode plan needs per-worker permission plumbing that is not built (or, on antigravity and local, a floor that is not verified); refusing rather than running the worker with edit rights")
	case PermissionAsk:
		safety("permissions.mode", "mode ask cannot run in an unattended swarm worker (no human to ask). Fix: set permissions.mode to \"edit\" in the definition, or use a different definition")
	case "":
		safety("permissions.mode", "no permission mode is set, which is treated like ask: an unattended swarm worker has no human to ask. Fix: set permissions.mode to \"edit\" in the definition")
	default:
		safety("permissions.mode", fmt.Sprintf("unknown permission mode %q", def.Permissions.Mode))
	}
	if def.Permissions.AllowWeb {
		safety("permissions.allow_web", "web access lifts part of the deny floor; swarm workers never lift it (refused in v1)")
	}
	if len(def.MCPServers) > 0 {
		safety("mcp_servers", "per-worker MCP scoping is not wired for swarm workers; refusing rather than ignoring the scope allowlist")
	}
	if m := def.Multiagent; m != nil {
		if g := m.Subagents; g != nil && (g.Enabled || len(g.Agents) > 0) {
			safety("multiagent.subagents", "nested subagent spawn is unmeasured for swarm workers (refused in v1)")
		}
		if g := m.Workflows; g != nil && g.Enabled {
			quality("multiagent.workflows", "workflows are ignored: swarm run --execute cannot be nested")
		}
		if ad := m.Advisor; ad != nil && ad.Enabled {
			quality("multiagent.advisor", "the existing escalation hook neither follows nor is changed by the definition's advisor flag")
		}
	}

	// Quality class.
	if len(def.Skills) > 0 {
		quality("skills", "skills are not applied to swarm workers in v1")
	}
	if def.Properties.Schedule != nil {
		quality("properties.schedule", "schedules never execute for swarm workers")
	}
	if def.Properties.Artifact != nil {
		quality("properties.artifact", "artifact declarations are not applied to swarm workers")
	}
	if o := def.Properties.Outcome; o != nil && o.Goal != "" {
		quality("properties.outcome.goal", "the outcome goal is not applied; the worker goal is the template task")
	}
	if o := def.Properties.Outcome; o != nil && o.Gate != "" {
		quality("properties.outcome.gate", "swarm verification is the template's verify command; an outcome gate is a different contract")
	}
	return a
}

func looksLikeClaudeModel(id string) bool {
	l := strings.ToLower(id)
	return strings.HasPrefix(l, "claude") || strings.Contains(l, "opus") || strings.Contains(l, "sonnet") || strings.Contains(l, "haiku")
}
