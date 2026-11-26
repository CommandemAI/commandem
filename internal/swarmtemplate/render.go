package swarmtemplate

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type RenderedCaps struct {
	MaxTurns     int     `json:"max_turns"`
	MaxBudgetUSD float64 `json:"max_budget_usd"`
	Fanout       int     `json:"fanout"`
	Verify       string  `json:"verify,omitempty"`
}

type Plan struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Caps        RenderedCaps       `json:"caps"`
	Targets     Targets            `json:"targets"`
	Task        Task               `json:"task"`
	Routing     Routing            `json:"routing"`
	Workers     []Worker           `json:"workers,omitempty"`
	Edges       []Edge             `json:"edges,omitempty"`
	Params      map[string]string  `json:"params,omitempty"`
	Template    *swarm.TemplateRef `json:"template,omitempty"`
	taskSource  *readOnlyTaskSource
}

// Render substitutes only decoded values, so quotes and newlines in a
// parameter cannot inject TOML structure. It never mutates the source template.
func Render(t *Template, params map[string]string) (*Plan, error) {
	if err := validate(t); err != nil {
		return nil, err
	}
	values := make(map[string]string, len(t.Params))
	for k, p := range t.Params {
		value, ok := params[k]
		if !ok {
			value = p.Default
		}
		if p.Required && value == "" {
			return nil, fmt.Errorf("missing required parameter %q", k)
		}
		values[k] = value
	}
	for k := range params {
		if _, ok := t.Params[k]; !ok {
			return nil, fmt.Errorf("undeclared parameter %q", k)
		}
	}
	var renderErr error
	sub := func(s string) string {
		result := placeholderRE.ReplaceAllStringFunc(s, func(token string) string {
			key := strings.TrimSpace(placeholderRE.FindStringSubmatch(token)[1])
			if v, ok := values[key]; ok {
				return v
			}
			return token
		})
		for _, match := range placeholderRE.FindAllStringSubmatch(result, -1) {
			key := strings.TrimSpace(match[1])
			if !reserved[key] && renderErr == nil {
				renderErr = fmt.Errorf("unresolved placeholder %q", key)
			}
		}
		return result
	}
	p := &Plan{Params: values, Name: t.Name, Description: sub(t.Description), Targets: t.Targets, Task: t.Task, Routing: t.Routing, Workers: append([]Worker(nil), t.Workers...), Edges: append([]Edge(nil), t.Edges...)}
	if t.source != nil {
		ref := t.source.Ref()
		p.Template = &ref
	}
	p.Targets.Projects = append([]string(nil), t.Targets.Projects...)
	for i, s := range p.Targets.Projects {
		p.Targets.Projects[i] = sub(s)
	}
	p.Targets.Group = sub(p.Targets.Group)
	p.Targets.Tag = sub(p.Targets.Tag)
	p.Task.Recipe = sub(p.Task.Recipe)
	p.Task.Text = sub(p.Task.Text)
	p.Task.Input = sub(p.Task.Input)
	for _, s := range []*string{&p.Routing.Role, &p.Routing.Agent, &p.Routing.Model, &p.Routing.Effort, &p.Routing.Account, &p.Routing.Loadout, &p.Routing.Tier, &p.Routing.Definition} {
		*s = sub(*s)
	}
	for i := range p.Workers {
		w := &p.Workers[i]
		for _, s := range []*string{&w.Project, &w.Task, &w.Role, &w.Agent, &w.Model, &w.Effort, &w.Account, &w.Loadout, &w.Tier, &w.Verify, &w.Definition} {
			*s = sub(*s)
		}
	}
	if err := checkTier("routing", p.Routing.Tier, false); err != nil {
		return nil, err
	}
	for i := range p.Workers {
		if err := checkTier(fmt.Sprintf("worker %d", i+1), p.Workers[i].Tier, false); err != nil {
			return nil, err
		}
	}
	// A definition declared in the source that renders empty must not become
	// "no definition": that would silently run the worker without it.
	if t.Routing.Definition != "" && p.Routing.Definition == "" {
		return nil, fmt.Errorf("definition slot is empty: routing.definition rendered to an empty value")
	}
	for i := range p.Workers {
		if t.Workers[i].Definition != "" && p.Workers[i].Definition == "" {
			return nil, fmt.Errorf("definition slot is empty: worker %d definition rendered to an empty value", i+1)
		}
	}
	nums := make([]float64, 3)
	for i, cap := range []struct {
		name    string
		value   any
		integer bool
	}{{"max_turns", t.Caps.MaxTurns, true}, {"max_budget_usd", t.Caps.MaxBudgetUSD, false}, {"fanout", t.Caps.Fanout, true}} {
		value := cap.value
		if s, ok := value.(string); ok {
			value = sub(s)
		}
		if renderErr != nil {
			return nil, renderErr
		}
		n, err := number(cap.name, value, cap.integer)
		if err != nil {
			return nil, err
		}
		nums[i] = n
	}
	p.Caps = RenderedCaps{MaxTurns: int(nums[0]), MaxBudgetUSD: nums[1], Fanout: int(nums[2]), Verify: sub(t.Caps.Verify)}
	if renderErr != nil {
		return nil, renderErr
	}
	// Substitution can expand a task beyond bounds or empty its required fields.
	check := *t
	check.Targets = p.Targets
	check.Task = p.Task
	check.Workers = p.Workers
	check.Edges = p.Edges
	check.Routing = p.Routing
	if err := validateDefinitions(&check, false); err != nil {
		return nil, fmt.Errorf("rendered template: %w", err)
	}
	if err := validate(&check); err != nil {
		return nil, fmt.Errorf("rendered template: %w", err)
	}
	p.captureReadOnlyTaskSource(t)
	return p, nil
}

// WorkerDefinition returns worker i's effective definition reference: its own,
// else the routing default, else "". Out-of-range i yields "". Pure; no I/O.
func (p *Plan) WorkerDefinition(i int) string {
	if p == nil || i < 0 || i >= len(p.Workers) {
		return ""
	}
	if d := p.Workers[i].Definition; d != "" {
		return d
	}
	return p.Routing.Definition
}

// TaskFor uses the existing recipe engine with the destination project's
// context, never the launching project's context. Explicit rosters select
// their own tasks and therefore are not rendered by this shared-task method.
func (p *Plan) TaskFor(project, cwd string, getRecipe func(string) (recipe.Recipe, error)) (string, error) {
	if p == nil {
		return "", fmt.Errorf("plan is nil")
	}
	if p.Task.Decompose {
		return "", fmt.Errorf("decompose tasks are planned by conduct, not rendered")
	}
	text := p.Task.Text
	if p.Task.Recipe != "" {
		if getRecipe == nil {
			return "", fmt.Errorf("recipe getter is required for %q", p.Task.Recipe)
		}
		r, err := getRecipe(p.Task.Recipe)
		if err != nil {
			return "", fmt.Errorf("get recipe %q: %w", p.Task.Recipe, err)
		}
		text = r.Template
	}
	if text == "" {
		return "", fmt.Errorf("plan has no shared task")
	}
	return p.renderTask(text, project, cwd)
}

func (p *Plan) renderTask(text, project, cwd string) (string, error) {
	custom := p.Params
	aliases := map[string]string{}
	nextAlias := 0
	for _, match := range placeholderRE.FindAllStringSubmatch(text, -1) {
		key := strings.TrimSpace(match[1])
		_, declared := p.Params[key]
		if !reserved[key] && !declared {
			return "", fmt.Errorf("unresolved placeholder %q", key)
		}
		if !declared || !strings.Contains(key, "-") || aliases[key] != "" {
			continue
		}
		if len(aliases) == 0 {
			custom = make(map[string]string, len(p.Params))
			for name, value := range p.Params {
				custom[name] = value
			}
		}
		// The recipe matcher excludes hyphens. Bridge only declared keys to
		// unused recipe identifiers, never substitute their values into text:
		// the recipe engine's single pass must keep returned values opaque.
		for {
			alias := fmt.Sprintf("swarm_param_%d", nextAlias)
			nextAlias++
			if _, exists := custom[alias]; exists {
				continue
			}
			aliases[key] = alias
			custom[alias] = p.Params[key]
			break
		}
	}
	if len(aliases) > 0 {
		text = placeholderRE.ReplaceAllStringFunc(text, func(token string) string {
			key := strings.TrimSpace(placeholderRE.FindStringSubmatch(token)[1])
			if alias := aliases[key]; alias != "" {
				return "{{" + alias + "}}"
			}
			return token
		})
	}
	result := recipe.Render(text, recipe.Vars{Project: project, CWD: cwd, Input: p.Task.Input, Custom: custom})
	if len(result) > swarm.MaxTaskBytes {
		return "", fmt.Errorf("rendered task exceeds %d bytes", swarm.MaxTaskBytes)
	}
	return result, nil
}

// WorkerTask renders an explicit roster task for its destination project.
func (p *Plan) WorkerTask(i int, project, cwd string) (string, error) {
	if p == nil {
		return "", fmt.Errorf("plan is nil")
	}
	if i < 0 || i >= len(p.Workers) {
		return "", fmt.Errorf("worker index %d out of range", i)
	}
	return p.renderTask(p.Workers[i].Task, project, cwd)
}

// readOnlyTaskSource records raw task provenance separately from the rendered
// display fields. The snapshot owns its mutable data and has no provenance.
type readOnlyTaskSource struct {
	task     string
	workers  []string
	rendered Plan
}

func (p *Plan) captureReadOnlyTaskSource(t *Template) {
	source := &readOnlyTaskSource{task: t.Task.Text, workers: make([]string, len(t.Workers))}
	for i, w := range t.Workers {
		source.workers[i] = w.Task
	}
	snapshot := *p
	snapshot.taskSource = nil
	if p.Params != nil {
		snapshot.Params = make(map[string]string, len(p.Params))
		for k, v := range p.Params {
			snapshot.Params[k] = v
		}
	}
	if p.Targets.Projects != nil {
		snapshot.Targets.Projects = make([]string, len(p.Targets.Projects))
		copy(snapshot.Targets.Projects, p.Targets.Projects)
	}
	if p.Workers != nil {
		snapshot.Workers = make([]Worker, len(p.Workers))
		copy(snapshot.Workers, p.Workers)
	}
	if p.Template != nil {
		ref := *p.Template
		snapshot.Template = &ref
	}
	source.rendered = snapshot
	p.taskSource = source
}

func (p *Plan) checkedReadOnlyTaskSource() (*readOnlyTaskSource, error) {
	if p == nil || p.taskSource == nil {
		return nil, fmt.Errorf("read-only task requires original Render provenance")
	}
	current := *p
	current.taskSource = nil
	if !reflect.DeepEqual(current, p.taskSource.rendered) {
		return nil, fmt.Errorf("read-only task plan changed after Render")
	}
	return p.taskSource, nil
}

// TaskForReadOnly renders source-aware task text without invoking Git context.
// A recipe getter is caller-supplied; its own IO remains the caller's duty.
// Manual, JSON-roundtripped and mutated plans have no admitted provenance.
func (p *Plan) TaskForReadOnly(project, cwd string, getRecipe func(string) (recipe.Recipe, error)) (string, error) {
	source, err := p.checkedReadOnlyTaskSource()
	if err != nil {
		return "", err
	}
	if p.Task.Decompose {
		return "", fmt.Errorf("decompose tasks are planned by conduct, not rendered")
	}
	text := source.task
	if p.Task.Recipe != "" {
		if getRecipe == nil {
			return "", fmt.Errorf("recipe getter is required for %q", p.Task.Recipe)
		}
		r, err := getRecipe(p.Task.Recipe)
		if err != nil {
			return "", fmt.Errorf("get recipe %q: %w", p.Task.Recipe, err)
		}
		if _, err := p.checkedReadOnlyTaskSource(); err != nil {
			return "", err
		}
		text = r.Template
	}
	if text == "" {
		return "", fmt.Errorf("plan has no shared task")
	}
	return p.renderReadOnlyTask(text, project, cwd)
}

// WorkerTaskReadOnly renders one original roster task without Git context.
func (p *Plan) WorkerTaskReadOnly(i int, project, cwd string) (string, error) {
	source, err := p.checkedReadOnlyTaskSource()
	if err != nil {
		return "", err
	}
	if i < 0 || i >= len(source.workers) {
		return "", fmt.Errorf("worker index %d out of range", i)
	}
	return p.renderReadOnlyTask(source.workers[i], project, cwd)
}

func (p *Plan) renderReadOnlyTask(text, project, cwd string) (string, error) {
	for _, match := range placeholderRE.FindAllStringSubmatch(text, -1) {
		key := strings.TrimSpace(match[1])
		switch key {
		case "diff", "staged", "status", "files":
			return "", fmt.Errorf("read-only task cannot request Git context %q", key)
		}
	}
	return p.renderTask(text, project, cwd)
}
