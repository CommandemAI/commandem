// Package swarmtemplate stores and renders one-shot swarm designs. It never
// starts work or resolves routing: callers dispatch the reviewed plan through
// the existing swarm launch and role/account seams.
package swarmtemplate

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/swarm"
)

const MaxFileBytes = 64 << 10

type Param struct {
	Required    bool   `toml:"required" json:"required"`
	Default     string `toml:"default" json:"default,omitempty"`
	Description string `toml:"description" json:"description,omitempty"`
}

// Caps keeps numbers or parameterized strings until Render produces typed caps.
type Caps struct {
	MaxTurns     any    `toml:"max_turns,omitempty" json:"max_turns,omitempty"`
	MaxBudgetUSD any    `toml:"max_budget_usd,omitempty" json:"max_budget_usd,omitempty"`
	Fanout       any    `toml:"fanout,omitempty" json:"fanout,omitempty"`
	Verify       string `toml:"verify,omitempty" json:"verify,omitempty"`
}

type Targets struct {
	Projects []string `toml:"projects,omitempty" json:"projects,omitempty"`
	Group    string   `toml:"group,omitempty" json:"group,omitempty"`
	Tag      string   `toml:"tag,omitempty" json:"tag,omitempty"`
}

type Task struct {
	Recipe    string `toml:"recipe,omitempty" json:"recipe,omitempty"`
	Text      string `toml:"text,omitempty" json:"text,omitempty"`
	Decompose bool   `toml:"decompose,omitempty" json:"decompose,omitempty"`
	// Input is the brief a recipe receives as {{input}} (most builtin recipes
	// take their brief that way), the same value `recipe run <name> --all
	// "<brief>"` passes. It is parameterizable like any string field.
	Input string `toml:"input,omitempty" json:"input,omitempty"`
}

type Routing struct {
	Role    string `toml:"role,omitempty" json:"role,omitempty"`
	Agent   string `toml:"agent,omitempty" json:"agent,omitempty"`
	Model   string `toml:"model,omitempty" json:"model,omitempty"`
	Effort  string `toml:"effort,omitempty" json:"effort,omitempty"`
	Account string `toml:"account,omitempty" json:"account,omitempty"`
	Loadout string `toml:"loadout,omitempty" json:"loadout,omitempty"`
	// Tier names a model-pool tier (super, worker, research, trivial) the
	// launcher resolves at preview and spawn when nothing above it fixes the
	// agent. Additive; empty means no pool.
	Tier string `toml:"tier,omitempty" json:"tier,omitempty"`
	// Definition is a default agent-definition reference for workers that set
	// none. Raw string, grammar-checked locally; never resolved here (no I/O).
	Definition string `toml:"definition,omitempty" json:"definition,omitempty"`
}

type Worker struct {
	// ID names the worker for edges. Optional; the default is "w<N>"
	// (1-based position). Additive.
	ID      string `toml:"id,omitempty" json:"id,omitempty"`
	Project string `toml:"project" json:"project"`
	Task    string `toml:"task" json:"task"`
	Role    string `toml:"role,omitempty" json:"role,omitempty"`
	Agent   string `toml:"agent,omitempty" json:"agent,omitempty"`
	Model   string `toml:"model,omitempty" json:"model,omitempty"`
	Effort  string `toml:"effort,omitempty" json:"effort,omitempty"`
	Account string `toml:"account,omitempty" json:"account,omitempty"`
	// Loadout names a saved Loadout (id or name) whose agent/model/effort/
	// account this worker takes; explicit fields above override it.
	Loadout string `toml:"loadout,omitempty" json:"loadout,omitempty"`
	// Tier is this worker's model-pool tier; it outranks the squadron-wide
	// routing fields and tier but not this worker's own fields or Loadout.
	Tier   string `toml:"tier,omitempty" json:"tier,omitempty"`
	Verify string `toml:"verify,omitempty" json:"verify,omitempty"`
	// Leader marks the squad leader (at most one per template). Additive.
	Leader bool `toml:"leader,omitempty" json:"leader,omitempty"`
	// VerifyClass is "deliverable" or "invariant"; empty means derived
	// (see EffectiveVerifyClass). Additive.
	VerifyClass string `toml:"verify_class,omitempty" json:"verify_class,omitempty"`
	// Definition references an agent definition ("project:<slug>" or
	// "library:<slug>[@N]"). Raw string; resolution belongs to other packages.
	Definition string `toml:"definition,omitempty" json:"definition,omitempty"`
}

type Template struct {
	Name        string           `toml:"name" json:"name"`
	Description string           `toml:"description,omitempty" json:"description,omitempty"`
	Params      map[string]Param `toml:"params,omitempty" json:"params,omitempty"`
	Caps        Caps             `toml:"caps" json:"caps"`
	Targets     Targets          `toml:"targets,omitempty" json:"targets,omitempty"`
	Task        Task             `toml:"task,omitempty" json:"task,omitempty"`
	Routing     Routing          `toml:"routing,omitempty" json:"routing,omitempty"`
	Workers     []Worker         `toml:"worker,omitempty" json:"workers,omitempty"`
	Edges       []Edge           `toml:"edge,omitempty" json:"edges,omitempty"`
	source      *Version
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// definitionRE is the reference grammar from the Teams preview contract. It is
// deliberately local: this package must not import internal/agentdef. The
// "project:x@2" combination is allowed by the regexp and refused separately.
var definitionRE = regexp.MustCompile(`^(project|library):[a-z0-9-]+(@[1-9][0-9]*)?$`)
var paramRE = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// placeholderRE matches only identifier-shaped placeholders (letters,
// digits, underscore, hyphen; optional surrounding spaces). Anything else in
// braces, such as `{{ .Values.image }}` in a task about templating code, is
// literal text, as it is for the recipe engine.
var placeholderRE = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_-]+)\s*\}\}`)
var reserved = map[string]bool{"project": true, "cwd": true, "input": true, "diff": true, "staged": true, "status": true, "files": true}

func validateName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("invalid template name %q: use 1-64 lowercase letters, digits or hyphens, starting with a letter or digit", name)
	}
	return nil
}

// Parse rejects unknown keys, including scheduling, before any plan can spend.
func Parse(data []byte) (*Template, error) {
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("template exceeds %d bytes", MaxFileBytes)
	}
	var t Template
	md, err := toml.Decode(string(data), &t)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	for _, key := range md.Undecoded() {
		for _, part := range key {
			if part == "schedule" {
				return nil, fmt.Errorf("templates cannot self-start: schedule is not supported")
			}
		}
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return nil, fmt.Errorf("unknown template key %s", keys[0])
	}
	if len(t.Workers) > 0 && (md.IsDefined("targets") || md.IsDefined("task")) {
		return nil, fmt.Errorf("template must use either worker tables or targets and task, never both")
	}
	// A declared definition key must carry a value. TOML cannot tell an
	// absent key from definition = "" after decode, so count the keys.
	declared, filled := 0, 0
	for _, key := range md.Keys() {
		if len(key) == 2 && (key[0] == "worker" || key[0] == "routing") && key[1] == "definition" {
			declared++
		}
	}
	if t.Routing.Definition != "" {
		filled++
	}
	for _, w := range t.Workers {
		if w.Definition != "" {
			filled++
		}
	}
	if declared != filled {
		return nil, fmt.Errorf("definition slot is empty: a declared definition key has no value (remove the key to run without a definition)")
	}
	if err := validate(&t); err != nil {
		return nil, err
	}
	return &t, nil
}

func validate(t *Template) error {
	if t == nil {
		return fmt.Errorf("template is nil")
	}
	if err := validateName(t.Name); err != nil {
		return err
	}
	for name := range t.Params {
		if reserved[name] {
			return fmt.Errorf("parameter %q is reserved for recipe rendering", name)
		}
		if !paramRE.MatchString(name) {
			return fmt.Errorf("invalid parameter name %q", name)
		}
	}
	leaders := 0
	for _, w := range t.Workers {
		if w.Leader {
			leaders++
		}
	}
	if leaders > 1 {
		return fmt.Errorf("template has %d squad leaders; at most one", leaders)
	}
	if len(t.Workers) > swarm.MaxWorkers {
		return fmt.Errorf("template exceeds %d workers", swarm.MaxWorkers)
	}
	if len(t.Workers) > 0 {
		if len(t.Targets.Projects) > 0 || t.Targets.Group != "" || t.Targets.Tag != "" || t.Task != (Task{}) {
			return fmt.Errorf("template must use either worker tables or targets and task, never both")
		}
		for i, w := range t.Workers {
			if strings.TrimSpace(w.Project) == "" || strings.TrimSpace(w.Task) == "" {
				return fmt.Errorf("worker %d needs a project and task", i+1)
			}
			if len(w.Task) > swarm.MaxTaskBytes {
				return fmt.Errorf("worker %d task exceeds %d bytes", i+1, swarm.MaxTaskBytes)
			}
		}
	} else {
		count := 0
		if t.Task.Recipe != "" {
			count++
		}
		if t.Task.Text != "" {
			count++
		}
		if t.Task.Decompose {
			count++
		}
		if count != 1 {
			return fmt.Errorf("task requires exactly one of recipe, text or decompose")
		}
		if len(t.Targets.Projects) == 0 && strings.TrimSpace(t.Targets.Group) == "" && strings.TrimSpace(t.Targets.Tag) == "" {
			return fmt.Errorf("template requires targets")
		}
	}
	if err := validateEdges(t.Workers, t.Edges); err != nil {
		return err
	}
	if err := checkTier("routing", t.Routing.Tier, true); err != nil {
		return err
	}
	for i, w := range t.Workers {
		if err := checkTier(fmt.Sprintf("worker %d", i+1), w.Tier, true); err != nil {
			return err
		}
	}
	if err := validateDefinitions(t, true); err != nil {
		return err
	}
	for _, cap := range []struct {
		name    string
		value   any
		integer bool
	}{{"max_turns", t.Caps.MaxTurns, true}, {"max_budget_usd", t.Caps.MaxBudgetUSD, false}, {"fanout", t.Caps.Fanout, true}} {
		if s, ok := cap.value.(string); ok && placeholderRE.MatchString(s) {
			continue
		}
		if _, err := number(cap.name, cap.value, cap.integer); err != nil {
			return err
		}
	}
	return nil
}

// tiers mirrors roles.Role (super, worker, research, trivial); the package
// keeps its own list so it stays free of I/O dependencies.
var tiers = map[string]bool{"super": true, "worker": true, "research": true, "trivial": true}

// checkTier validates one tier value. A value still holding a placeholder is
// checked after substitution (Render).
func checkTier(where, tier string, deferPlaceholders bool) error {
	if tier == "" || tiers[tier] || (deferPlaceholders && placeholderRE.MatchString(tier)) {
		return nil
	}
	return fmt.Errorf("%s: unknown tier %q (want super, worker, research or trivial)", where, tier)
}

// checkDefinition validates one reference. A value still holding a placeholder
// is checked after substitution (Render), like parameterized caps.
func checkDefinition(where, ref string, deferPlaceholders bool) error {
	if ref == "" {
		return nil
	}
	if deferPlaceholders && placeholderRE.MatchString(ref) {
		return nil
	}
	if !definitionRE.MatchString(ref) {
		return fmt.Errorf("%s: invalid definition reference %q (want project:<slug> or library:<slug>[@N])", where, ref)
	}
	if strings.HasPrefix(ref, "project:") && strings.Contains(ref, "@") {
		return fmt.Errorf("%s: project definitions cannot be version-pinned: %q", where, ref)
	}
	return nil
}

func validateDefinitions(t *Template, deferPlaceholders bool) error {
	if err := checkDefinition("routing", t.Routing.Definition, deferPlaceholders); err != nil {
		return err
	}
	any := t.Routing.Definition != ""
	for i, w := range t.Workers {
		if err := checkDefinition(fmt.Sprintf("worker %d", i+1), w.Definition, deferPlaceholders); err != nil {
			return err
		}
		any = any || w.Definition != ""
	}
	if !any {
		return nil
	}
	loadout := t.Routing.Loadout != ""
	for _, w := range t.Workers {
		loadout = loadout || w.Loadout != ""
	}
	if loadout {
		return fmt.Errorf("definition cannot be combined with a Loadout (routing.loadout or worker loadout)")
	}
	if t.Task.Decompose {
		return fmt.Errorf("definition cannot be combined with task.decompose")
	}
	return nil
}

func number(name string, value any, integer bool) (float64, error) {
	if value == nil {
		return 0, nil
	}
	var s string
	switch v := value.(type) {
	case string:
		s = v
	case int:
		s = strconv.Itoa(v)
	case int64:
		s = strconv.FormatInt(v, 10)
	case float64:
		s = strconv.FormatFloat(v, 'g', -1, 64)
	default:
		return 0, fmt.Errorf("%s must be a non-negative number", name)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0, fmt.Errorf("%s must be a finite non-negative number", name)
	}
	if integer && (math.Trunc(n) != n || n >= math.Ldexp(1, strconv.IntSize-1)) {
		return 0, fmt.Errorf("%s must be a non-negative integer in range", name)
	}
	return n, nil
}
