package main

// Operation routes are authorized data, not deferred role instructions. This
// boundary uses only local configuration/catalogs; it never creates a provider,
// dispatches a process, or updates an operation record.
import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/support"
)

type opFrozenRuntime struct {
	Binding   roleRow
	Limits    limitpolicy.Resolved
	Fallbacks []roleRow
}

// Never interpolate a path, provider error or configuration value into these
// errors. The category and concrete owner action are sufficient for recovery.
func opRouteFailure(category, action string) error {
	return fmt.Errorf("operation route %s: %s", category, action)
}

func opRouteEditable(agent string) bool { return agent == "claude" || agent == "codex" }

func opRouteDigest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", opRouteFailure("invalid_evidence", "review the local route configuration and authorize a new draft")
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// opRouteResolveRole mirrors the existing initial task-role resolution, using
// the already loaded preferences and manifest rather than rereading them or
// calling a provider. All demotion inputs are still the authored task.
//
// lane.Theater (theater synergy #5, frozen at plan time -- see Lane.Theater's
// doc comment) inserts a THIRD resolution layer, manifest > theater > global
// > default, so a lane whose own Mission belongs to a theater with a
// declared binding routes through it without the project needing its own
// override. lane.Theater == "" (no theater, or the lane's Agent/Model were
// explicit before this synergy existed) resolves exactly as before.
func opRouteResolveRole(cfg registry.ProjectConfig, prefs support.Preferences, lane operation.Lane) roleRow {
	agent, model := strings.ToLower(strings.TrimSpace(lane.Agent)), strings.TrimSpace(lane.Model)
	role := roles.ResolveTask(cfg, prefs, "implement")
	var demotedEffort string
	if role == roles.Super && agent == "" && model == "" && strings.TrimSpace(lane.Task) != "" {
		estimate := llm.EstimateComplexity(lane.Task)
		next, effort, _ := roles.Demote(role, estimate.Tier, "implement", roles.SuperFloor(cfg, prefs))
		if next != role {
			role, demotedEffort = next, effort
		}
	}
	b, source := roles.ResolveForTheater(cfg, prefs, lane.Theater, role)
	if agent != "" {
		if agent != b.Agent {
			b.Model, b.Effort, b.Account, b.FallbackAccount = "", "", "", ""
		}
		b.Agent = agent
	}
	if model != "" {
		b.Model = model
	}
	if agent != "" || model != "" {
		source = "explicit"
	}
	if demotedEffort != "" {
		b.Effort = demotedEffort
	}
	return roleRow{Role: role, Agent: b.Agent, Model: b.Model, Effort: b.Effort,
		Account: b.Account, FallbackAccount: b.FallbackAccount, Source: source}
}

// A reviewed, current frozen Mission gate is the approved non-Claude floor.
// This does not execute the gate or replace its integration-time evaluation.
func opRouteGateRevision(lane operation.Lane, agent string) (string, error) {
	if lane.GateContract == nil {
		if agent == "claude" {
			return "", nil
		}
		return "", opRouteFailure("reviewed_gate_required", "attach and preflight a reviewed Mission outcome gate before authorizing this non-Claude lane")
	}
	c := lane.GateContract
	if c.Project != lane.Project || (c.MissionRef != "" && c.MissionRef != lane.MissionRef) {
		return "", opRouteFailure("reviewed_gate_identity", "attach the reviewed outcome gate for this exact project and Mission, then replan")
	}
	if !c.Provenance.Reviewed || len(gatecontract.ValidateContract(*c)) != 0 || c.Readiness(time.Now(), opGateMaxAge) != gatecontract.ReadinessPreflighted {
		return "", opRouteFailure("reviewed_gate_invalid", "review and preflight the attached Mission outcome gate, then replan")
	}
	revision, err := c.ComputeRevision()
	if err != nil || c.Revision == "" || revision != c.Revision {
		return "", opRouteFailure("reviewed_gate_stale", "replan using the current reviewed Mission gate")
	}
	return c.Revision, nil
}

func opCaptureLaneRoute(cfg registry.ProjectConfig, lane operation.Lane) (*operation.AuthorizedRoute, error) {
	live, configSource, err := opRouteProjectConfiguration(cfg)
	if err != nil {
		return nil, err
	}
	// Preserve registry identity; source the policy fields from the live manifest.
	live.Name, live.WorkingDir = cfg.Name, cfg.WorkingDir
	prefs, err := support.LoadPreferences()
	if err != nil {
		return nil, opRouteFailure("settings_unavailable", "repair settings.toml before authorizing")
	}
	row := executionRole(opRouteResolveRole(live, prefs, lane))
	if err := opValidateRouteAgent(row.Agent); err != nil {
		return nil, err
	}
	gateRevision, err := opRouteGateRevision(lane, row.Agent)
	if err != nil {
		return nil, err
	}
	route := operation.AuthorizedRoute{Version: 1, Mode: "resolved_at_dispatch", ConfigurationSource: configSource,
		Binding: operation.RouteBinding{Agent: row.Agent}}
	if !opRouteEditable(row.Agent) {
		// Other adapters retain their existing late resolution and are expressly
		// not editable/frozen. Do not claim unavailable model evidence is valid.
		checked, err := route.WithRevision()
		if err != nil {
			return nil, opRouteFailure("authorization_invalid", "review the selected unattended agent and authorize a new draft")
		}
		return &checked, nil
	}
	route.Mode, route.GateRevision = "frozen", gateRevision
	route.Limits, err = limitpolicy.Resolve(prefs.Limits, live.Limits, limitpolicy.Session{})
	if err != nil {
		return nil, opRouteFailure("limit_policy_invalid", "repair the project's or owner's limits policy before authorizing")
	}
	if len(route.Limits.Failover) > 16 {
		return nil, opRouteFailure("fallback_chain_unrepresentable", "reduce the declared fallback chain to at most sixteen reviewed bindings")
	}
	requested := strings.TrimSpace(lane.Account)
	source := accountSourceFlag
	if requested == "" {
		requested, source = row.Account, accountSourceRole
		if requested == "" {
			requested, source = agentaccount.DefaultName, accountSourceDefault
		}
	}
	primary, _, err := opRouteCaptureBinding(row, requested, source)
	if err != nil {
		return nil, err
	}
	route.Binding = primary
	if row.FallbackAccount != "" {
		fallback, _, err := opRouteCaptureBinding(row, row.FallbackAccount, accountSourceRole)
		if err != nil {
			return nil, err
		}
		if fallback.Agent == primary.Agent && fallback.Account == primary.Account {
			if strings.TrimSpace(lane.Account) == "" {
				return nil, opRouteFailure("fallback_repeats_primary", "choose distinct primary and declared fallback Profiles in the role binding")
			}
			// Existing explicit-account policy clears a role fallback selected as
			// the primary instead of authorizing a retry on that same identity.
		} else {
			route.DeclaredFallback = &fallback
		}
	}
	active := route.Binding
	for _, raw := range route.Limits.Failover {
		kind, value, _ := strings.Cut(strings.TrimSpace(raw), ":")
		nextRow := roleRow{Role: roles.Role(active.Role), Agent: active.Agent, Model: active.Model, Effort: active.Effort}
		account := active.Account
		switch kind {
		case "account":
			account = strings.TrimSpace(value)
		case "model":
			nextRow.Model = strings.TrimSpace(value)
		case "agent":
			agent, selected, _ := strings.Cut(strings.TrimSpace(value), "@")
			nextRow.Agent, account = strings.ToLower(strings.TrimSpace(agent)), strings.TrimSpace(selected)
			nextRow.Model, nextRow.Effort = "", ""
		default:
			return nil, opRouteFailure("fallback_chain_invalid", "repair the declared limits.failover entries before authorizing")
		}
		if !opRouteEditable(nextRow.Agent) || strings.TrimSpace(nextRow.Model) == "" {
			return nil, opRouteFailure("fallback_chain_unrepresentable", "declare a Claude/Codex fallback with a known local model selector before authorizing")
		}
		next, _, err := opRouteCaptureBinding(nextRow, account, accountSourceRole)
		if err != nil {
			return nil, err
		}
		if next.Agent == active.Agent && next.Model == active.Model && next.Effort == active.Effort && next.Account == active.Account {
			return nil, opRouteFailure("fallback_repeats_primary", "remove a limits.failover entry that repeats the active route")
		}
		if next.Agent != "claude" && gateRevision == "" {
			return nil, opRouteFailure("reviewed_gate_required", "attach and preflight a reviewed Mission outcome gate for a non-Claude fallback")
		}
		route.Fallbacks = append(route.Fallbacks, next)
		active = next
	}
	checked, err := route.WithRevision()
	if err != nil {
		return nil, opRouteFailure("authorization_invalid", "review the complete route and authorize a new draft")
	}
	return &checked, nil
}

func opRouteCaptureBinding(row roleRow, account, source string) (operation.RouteBinding, roleRow, error) {
	if !opRouteEditable(row.Agent) {
		return operation.RouteBinding{}, roleRow{}, opRouteFailure("agent_not_editable", "select Claude or Codex for an editable route")
	}
	var profile agentaccount.Profile
	var err error
	if source == accountSourceEnv || (source == accountSourceDefault && strings.EqualFold(account, agentaccount.DefaultName)) {
		// Repeating ambient mapping at revalidation binds the environment as
		// well as the canonical name. An env switch cannot silently authorize
		// a different Profile, even when both names remain registered.
		profile, err = agentaccount.ResolveAmbientInspection(row.Agent)
	} else {
		profile, err = agentaccount.ResolveInspection(row.Agent, account)
	}
	if err != nil {
		return operation.RouteBinding{}, roleRow{}, opRouteFailure("profile_unavailable", "select an existing unambiguous Profile in the local agent account registry")
	}
	home, err := filepath.EvalSymlinks(profile.Home)
	if err != nil || !filepath.IsAbs(home) {
		return operation.RouteBinding{}, roleRow{}, opRouteFailure("profile_home_unavailable", "repair the selected Profile's existing home before authorizing")
	}
	home = filepath.Clean(home)
	inherited := strings.EqualFold(profile.Name, agentaccount.DefaultName) && profile.RuntimeHome(row.Agent) == ""
	if !inherited && source == accountSourceDefault {
		source = accountSourceEnv
	}
	binding := operation.RouteBinding{Role: string(row.Role), Agent: row.Agent, Model: strings.TrimSpace(row.Model), Effort: row.Effort,
		Account: profile.Name, AccountSource: source, InheritedDefault: inherited}
	binding.ProfileBinding, err = opRouteDigest(struct {
		Version                       string
		Provider, Name, CanonicalHome string
		InheritedDefault              bool
	}{"commandem.operation.profile-binding/v1", row.Agent, profile.Name, home, inherited})
	if err != nil {
		return operation.RouteBinding{}, roleRow{}, err
	}
	binding.Efforts, binding.ModelSource, binding.ModelFetchedAt, err = opRouteModelEvidence(row.Agent, profile.Home, binding.Model, binding.Effort)
	if err != nil {
		return operation.RouteBinding{}, roleRow{}, err
	}
	binding.ModelEvidence, err = opRouteDigest(struct {
		Version                  string
		Provider, Account, Model string
		Efforts                  []string
	}{"commandem.operation.model-evidence/v1", binding.Agent, binding.Account, binding.Model, binding.Efforts})
	if err != nil {
		return operation.RouteBinding{}, roleRow{}, err
	}
	row.Account, row.AccountSource, row.Source = profile.Name, source, "authorized"
	row.accountHome = home
	if inherited {
		row.accountHome = ""
	}
	row.FallbackAccount, row.fallbackHome = "", ""
	return binding, row, nil
}

func opRouteModelEvidence(agent, home, model, effort string) ([]string, string, string, error) {
	if strings.TrimSpace(model) == "" {
		return nil, "", "", opRouteFailure("model_unresolved", "select a known model from this Profile's local catalog before authorizing")
	}
	var models []string
	var byModel map[string][]string
	var source, fetched string
	switch agent {
	case "claude":
		catalog, err := claudesrc.ModelsAt(home)
		if err != nil {
			return nil, "", "", opRouteFailure("model_catalog_unavailable", "refresh the selected Claude Profile's local model catalog and select a known model")
		}
		models, byModel, source = catalog.Models, catalog.Efforts, "claude:cache/model-catalog/*-cc.json"
		if catalog.FetchedAt != 0 {
			fetched = strconv.FormatInt(catalog.FetchedAt, 10)
		}
	case "codex":
		catalog, err := codexsrc.ModelsAt(home)
		if err != nil {
			return nil, "", "", opRouteFailure("model_catalog_unavailable", "refresh the selected Codex Profile's local model catalog and select a known model")
		}
		models, byModel, source, fetched = catalog.Models, catalog.Efforts, "codex:models_cache.json", catalog.FetchedAt
	default:
		return nil, "", "", opRouteFailure("model_catalog_unsupported", "use an editable Claude or Codex route")
	}
	found := false
	for _, candidate := range models {
		found = found || candidate == model
	}
	if !found {
		return nil, "", "", opRouteFailure("model_not_in_catalog", "refresh this Profile's local model catalog and select an admitted model selector")
	}
	values := make([]string, 0, len(byModel[model]))
	seen := map[string]bool{}
	for _, value := range byModel[model] {
		if value != "" && !seen[value] {
			values, seen[value] = append(values, value), true
		}
	}
	sort.Strings(values)
	if effort != "" && !seen[effort] {
		return nil, "", "", opRouteFailure("model_effort_not_admitted", "select an effort admitted by the selected model's local catalog")
	}
	return values, source, fetched, nil
}

// Revalidation never resolves a role, current preferences, or a new fallback.
// Catalog timestamp and unrelated entries are descriptive, not authorization.
func opRevalidateLaneRoute(cfg registry.ProjectConfig, route *operation.AuthorizedRoute) (opFrozenRuntime, error) {
	var runtime opFrozenRuntime
	if route == nil || route.Validate() != nil || (route.ConfigurationSource != "manifest" && route.ConfigurationSource != "registry_only_no_manifest") {
		return runtime, opRouteFailure("authorization_missing_or_invalid", "review a new draft and authorize its route before dispatch")
	}
	if route.Mode != "frozen" {
		return runtime, opRouteFailure("route_not_frozen", "this adapter remains resolved at dispatch and must use its unchanged late-resolution path")
	}
	if err := route.Limits.Validate(); err != nil {
		return runtime, opRouteFailure("frozen_limit_policy_invalid", "authorize a new draft with a valid limit policy")
	}
	revalidate := func(binding operation.RouteBinding) (roleRow, error) {
		row := roleRow{Role: roles.Role(binding.Role), Agent: binding.Agent, Model: binding.Model, Effort: binding.Effort}
		actual, resolved, err := opRouteCaptureBinding(row, binding.Account, binding.AccountSource)
		if err != nil {
			return roleRow{}, err
		}
		if actual.ProfileBinding != binding.ProfileBinding || actual.Account != binding.Account || actual.InheritedDefault != binding.InheritedDefault {
			return roleRow{}, opRouteFailure("stale_profile_binding", "the selected Profile namespace changed; review and authorize a new draft")
		}
		if actual.ModelEvidence != binding.ModelEvidence || actual.ModelSource != binding.ModelSource {
			return roleRow{}, opRouteFailure("stale_model_evidence", "the selected model or admitted effort vocabulary changed; refresh the local catalog and authorize a new draft")
		}
		return resolved, nil
	}
	primary, err := revalidate(route.Binding)
	if err != nil {
		return runtime, err
	}
	if route.DeclaredFallback != nil {
		fallback, err := revalidate(*route.DeclaredFallback)
		if err != nil {
			return runtime, err
		}
		primary.FallbackAccount, primary.fallbackHome = fallback.Account, fallback.accountHome
	}
	for _, binding := range route.Fallbacks {
		fallback, err := revalidate(binding)
		if err != nil {
			return runtime, err
		}
		runtime.Fallbacks = append(runtime.Fallbacks, fallback)
	}
	runtime.Binding, runtime.Limits = primary, route.Limits
	return runtime, nil
}

// opValidateRouteAgent reads only the current local adapter/Profile declaration.
// It never resolves role preferences or credentials. Repeat at authorization
// commit and dispatch so a removed late-bound declaration cannot be substituted.
func opValidateRouteAgent(agent string) error {
	if _, err := resolveAutopilotAgent(agent); err != nil {
		return opRouteFailure("unknown_agent", "select a registered unattended agent before authorizing")
	}
	if err := refuseToollessUnattended(agent); err != nil {
		return opRouteFailure("toolless_agent", err.Error())
	}
	if err := refuseUnverifiedSandboxEngine(agent, engineSurfaceFanout); err != nil {
		return opRouteFailure("unverified_sandbox_agent", err.Error())
	}
	if strings.HasPrefix(strings.ToLower(agent), "api:") {
		name, valid := provider.AgentProfileName(agent)
		if !valid {
			return opRouteFailure("unknown_api_profile", "select an exactly registered API provider Profile before authorizing")
		}
		if _, err := provider.Get(name); err != nil {
			return opRouteFailure("unknown_api_profile", "repair or select the exactly registered API provider Profile before authorizing")
		}
	}
	return nil
}

// opRouteProjectConfiguration preserves registered projects without a manifest.
// An actual scoped open must prove absence; parser error text is never used to
// widen that fallback. Existing parser semantics remain in registry.LoadManifest.
func opRouteProjectConfiguration(cfg registry.ProjectConfig) (registry.ProjectConfig, string, error) {
	deny := func() (registry.ProjectConfig, string, error) {
		return registry.ProjectConfig{}, "", opRouteFailure("project_configuration_unavailable", "repair the registered project's readable in-root commandem.toml before authorizing")
	}
	rootPath, err := filepath.EvalSymlinks(cfg.WorkingDir)
	if err != nil {
		return deny()
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return deny()
	}
	defer root.Close()
	_, leafErr := root.Lstat(registry.ManifestName)
	// Stat under the retained root before opening: a FIFO/device must not
	// make this read-only inspection wait for a peer. Scoped Stat also
	// refuses an escaping link; a dangling leaf is not genuine absence.
	target, targetErr := root.Stat(registry.ManifestName)
	if targetErr == nil && !target.Mode().IsRegular() {
		return deny()
	}
	if targetErr != nil && !(os.IsNotExist(targetErr) && os.IsNotExist(leafErr)) {
		return deny()
	}
	f, err := root.Open(registry.ManifestName)
	if err != nil {
		if os.IsNotExist(err) && os.IsNotExist(leafErr) {
			return cfg, "registry_only_no_manifest", nil
		}
		return deny()
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return deny()
	}
	live, err := registry.LoadManifest(rootPath)
	if err != nil {
		return deny()
	}
	// Reject changed file identity/metadata or a path that now escapes the
	// retained root. This is a checked local observation, not an arbitrary
	// concurrent-writer or credential-authenticity guarantee.
	current, err := root.Open(registry.ManifestName)
	if err != nil {
		return deny()
	}
	after, statErr := current.Stat()
	closeErr := current.Close()
	if statErr != nil || closeErr != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return deny()
	}
	return live, "manifest", nil
}
