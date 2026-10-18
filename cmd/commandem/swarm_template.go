package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"github.com/CommandemAI/commandem/internal/workspace"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func init() {
	swarmActions["template"] = swarmAction{run: swarmTemplateAction, usage: "swarm template [ls|show NAME|history NAME|save NAME (--file F|--from FULL_ID)|rm NAME --yes] [--json]"}
	swarmActions["run"] = swarmAction{run: swarmTemplateRun, usage: "swarm run NAME [--version N] [--param k=v ...] [--json] (preview only)"}
}

// Validate explicitly supplied flags, not their shared defaults. In particular,
// an explicit false launch flag is still a request for an unavailable surface.
func swarmTemplateFlags(cmd *cobra.Command, allowed ...string) error {
	for _, name := range []string{"execute", "detach"} {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("swarm template execution is not implemented (S8b): --%s is unavailable", name)
		}
	}
	accept := map[string]bool{"json": true}
	for _, name := range allowed {
		accept[name] = true
	}
	var invalid string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if !accept[f.Name] && invalid == "" {
			invalid = f.Name
		}
	})
	if invalid != "" {
		return fmt.Errorf("swarm template: --%s does not apply to this action", invalid)
	}
	return nil
}
func swarmTemplateMutationAllowed() error {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return fmt.Errorf("swarm template mutation is refused inside an unattended agent or plugin invocation")
	}
	return nil
}
func swarmTemplateAction(cmd *cobra.Command, args []string) int {
	action := "ls"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	var allowed []string
	switch action {
	case "ls", "history":
	case "show":
		allowed = []string{"version"}
	case "save":
		allowed = []string{"file", "from"}
	case "rm":
		allowed = []string{"yes"}
	default:
		return swarmError(cmd, fmt.Errorf("unknown swarm template action %q; use ls, show, history, save or rm", action))
	}
	if err := swarmTemplateFlags(cmd, allowed...); err != nil {
		return swarmError(cmd, err)
	}
	want := 1
	if action == "ls" {
		want = 0
	}
	if len(args) != want {
		return swarmUsage(cmd, "template")
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	store := swarmtemplate.Open()
	switch action {
	case "ls":
		rows, err := store.ListReadOnly()
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "templates", rows)
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tLATEST USABLE\tREVISION\tPROBLEMS")
		for _, row := range rows {
			fmt.Fprintf(w, "%s\t%d\t%s\t%d\n", row.Name, row.Latest.Version, row.Latest.Revision, len(row.Problems))
		}
		if err = w.Flush(); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "show":
		version, _ := cmd.Flags().GetInt("version")
		_, v, raw, err := store.LoadReadOnly(args[0], version)
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "template", struct {
				swarmtemplate.Version
				Content string `json:"content"`
			}{v, string(raw)})
		}
		if _, err = fmt.Fprint(cmd.OutOrStdout(), string(raw)); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "history":
		versions, problems, err := store.HistoryReadOnly(args[0])
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "template_history", struct {
				Name     string                         `json:"name"`
				Versions []swarmtemplate.Version        `json:"versions"`
				Problems []swarmtemplate.VersionProblem `json:"problems"`
			}{args[0], versions, problems})
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "VERSION\tREVISION\tSTATUS")
		for _, v := range versions {
			fmt.Fprintf(w, "%d\t%s\tusable\n", v.Version, v.Revision)
		}
		for _, p := range problems {
			fmt.Fprintf(w, "%d\t\tunusable: %s\n", p.Version, swarmSingleLine(p.Error))
		}
		if err = w.Flush(); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "save":
		if err := swarmTemplateMutationAllowed(); err != nil {
			return swarmError(cmd, err)
		}
		path, _ := cmd.Flags().GetString("file")
		id, _ := cmd.Flags().GetString("from")
		fileSet, fromSet := cmd.Flags().Changed("file"), cmd.Flags().Changed("from")
		if fileSet == fromSet {
			return swarmError(cmd, fmt.Errorf("swarm template save requires exactly one of --file or --from"))
		}
		if (fileSet && path == "") || (fromSet && id == "") {
			return swarmError(cmd, fmt.Errorf("swarm template save source must be nonempty"))
		}
		var raw []byte
		var err error
		if fromSet {
			raw, err = swarmTemplateFromSource(args[0], id)
		} else {
			raw, err = swarmTemplateSource(path)
		}
		if err != nil {
			return swarmError(cmd, err)
		}
		v, err := store.Save(args[0], raw)
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "template_saved", v)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Saved template %s version %d (%s)\n", v.Name, v.Version, v.Revision)
		return 0
	case "rm":
		if err := swarmTemplateMutationAllowed(); err != nil {
			return swarmError(cmd, err)
		}
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes {
			return swarmError(cmd, fmt.Errorf("swarm template rm requires --yes"))
		}
		if err := store.Remove(args[0]); err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "template_removed", struct {
				Name    string `json:"name"`
				Removed bool   `json:"removed"`
			}{args[0], true})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Removed template %s (already absent is unchanged)\n", args[0])
		return 0
	}
	return swarmUsage(cmd, "template")
}

func swarmTemplateSource(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect explicit template source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("template --file source must be a regular file")
	}
	if info.Size() > swarmtemplate.MaxFileBytes {
		return nil, fmt.Errorf("template source exceeds %d bytes", swarmtemplate.MaxFileBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open explicit template source: %w", err)
	}
	opened, statErr := f.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		_ = f.Close()
		return nil, fmt.Errorf("template source changed identity before read")
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, swarmtemplate.MaxFileBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, fmt.Errorf("read template source: %w", err)
	}
	if len(raw) > swarmtemplate.MaxFileBytes {
		return nil, fmt.Errorf("template source exceeds %d bytes", swarmtemplate.MaxFileBytes)
	}
	return raw, nil
}

// swarmTemplateFromSource observes exactly one bounded record. Observation can
// tolerate future schemas; conversion cannot silently reinterpret them.
func swarmTemplateFromSource(name, id string) ([]byte, error) {
	s, err := swarm.Open().LoadReadOnly(id)
	if err != nil {
		return nil, err
	}
	if s.SchemaVersion < 0 || s.SchemaVersion > swarm.CurrentSchemaVersion {
		return nil, fmt.Errorf("swarm template source schema %d is unsupported (known versions: 0 through %d)", s.SchemaVersion, swarm.CurrentSchemaVersion)
	}
	// Removed rows still consume the source-input bound, although conversion
	// intentionally excludes them from the reusable roster.
	if len(s.Workers) > swarm.MaxWorkers {
		return nil, fmt.Errorf("swarm template source exceeds %d workers including removed rows", swarm.MaxWorkers)
	}
	surviving := 0
	for i, w := range s.Workers {
		switch w.State {
		case swarm.WorkerRemoved:
			continue
		case swarm.WorkerPending, swarm.WorkerLaunched:
		default:
			return nil, fmt.Errorf("swarm template source worker %d has an unsupported or missing state", i+1)
		}
		surviving++
		if strings.TrimSpace(w.Project) == "" {
			return nil, fmt.Errorf("swarm template source worker %d needs a project", i+1)
		}
		if strings.TrimSpace(w.Task) == "" || len(w.Task) > swarm.MaxTaskBytes {
			return nil, fmt.Errorf("swarm template source worker %d needs a nonblank task of at most %d bytes", i+1, swarm.MaxTaskBytes)
		}
		if w.Surface != "" && w.Surface != "local" {
			return nil, fmt.Errorf("swarm template source worker %d uses an unsupported surface (only local is representable)", i+1)
		}
		if w.Loadout != "" {
			return nil, fmt.Errorf("swarm template source worker %d uses an unsupported per-worker loadout", i+1)
		}
	}
	if surviving == 0 {
		return nil, fmt.Errorf("swarm template source needs at least one surviving worker")
	}
	// The shipped converter validates NAME and the final bounded TOML. This is a
	// declared projection for owner editing, not a run-state backup or a promise
	// of literal task delivery by a later template renderer.
	return swarmtemplate.FromSwarm(s, name)
}

type swarmTemplatePreviewWorker struct {
	Project       string                `json:"project"`
	Task          string                `json:"task"`
	Routing       swarmtemplate.Routing `json:"routing"`
	Verify        string                `json:"verify,omitempty"`
	RoutingStatus string                `json:"routing_status"`
}
type swarmTemplatePreview struct {
	Source             swarm.TemplateRef            `json:"source"`
	Description        string                       `json:"description,omitempty"`
	Parameters         map[string]string            `json:"parameters"`
	Caps               swarmtemplate.RenderedCaps   `json:"caps"`
	Routing            swarmtemplate.Routing        `json:"routing"`
	Workers            []swarmTemplatePreviewWorker `json:"workers"`
	ExecutionAvailable bool                         `json:"execution_available"`
	ExecutionBoundary  string                       `json:"execution_boundary"`
}

func swarmTemplateRun(cmd *cobra.Command, args []string) int {
	if err := swarmTemplateFlags(cmd, "version", "param"); err != nil {
		return swarmError(cmd, err)
	}
	if len(args) != 1 {
		return swarmUsage(cmd, "run")
	}
	version, _ := cmd.Flags().GetInt("version")
	if version < 0 {
		return swarmError(cmd, fmt.Errorf("template version must be non-negative"))
	}
	values, _ := cmd.Flags().GetStringArray("param")
	params := map[string]string{}
	for _, value := range values {
		k, v, ok := strings.Cut(value, "=")
		if !ok || k == "" {
			return swarmError(cmd, fmt.Errorf("template parameter must be k=v"))
		}
		if _, exists := params[k]; exists {
			return swarmError(cmd, fmt.Errorf("duplicate template parameter %q", k))
		}
		params[k] = v
	}
	t, v, _, err := swarmtemplate.Open().LoadReadOnly(args[0], version)
	if err != nil {
		return swarmError(cmd, err)
	}
	p, err := swarmtemplate.Render(t, params)
	if err != nil {
		return swarmError(cmd, err)
	}
	if p.Task.Decompose {
		return swarmError(cmd, fmt.Errorf("template decompose is not implemented: S8a preview never invokes a planning model"))
	}
	result, err := swarmTemplatePreviewPlan(p, v)
	if err != nil {
		return swarmError(cmd, err)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return swarmJSON(cmd, "swarm_plan", result)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Template %s v%d (%s) - preview only; execution unavailable (S8b)\nDeclared routing is unvalidated; no providers or checks were invoked.\nDeclared caps: turns=%d budget_usd=%g fanout=%d\n", result.Source.Name, result.Source.Version, result.Source.Revision, result.Caps.MaxTurns, result.Caps.MaxBudgetUSD, result.Caps.Fanout)
	for i, w := range result.Workers {
		fmt.Fprintf(cmd.OutOrStdout(), "%d. %s [routing: %s] %s\n", i+1, w.Project, w.RoutingStatus, w.Task)
	}
	return 0
}
func swarmTemplatePreviewPlan(p *swarmtemplate.Plan, v swarmtemplate.Version) (swarmTemplatePreview, error) {
	result := swarmTemplatePreview{Source: v.Ref(), Description: p.Description, Parameters: p.Params, Caps: p.Caps, Routing: p.Routing, Workers: []swarmTemplatePreviewWorker{}, ExecutionBoundary: "S8b execution is not implemented"}
	if result.Parameters == nil {
		result.Parameters = map[string]string{}
	}
	configs, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		return result, fmt.Errorf("read template destination registry: %w", err)
	}
	if len(invalid) > 0 {
		return result, fmt.Errorf("template destination registry has invalid project records; preview refused")
	}
	exact := func(name string) (registry.ProjectConfig, error) {
		var matches []registry.ProjectConfig
		for _, c := range configs {
			if strings.EqualFold(name, c.Name) {
				matches = append(matches, c)
			}
		}
		if len(matches) != 1 {
			return registry.ProjectConfig{}, fmt.Errorf("template destination %q must match exactly one registered project (matched %d)", name, len(matches))
		}
		return matches[0], nil
	}
	appendWorker := func(c registry.ProjectConfig, task string, r swarmtemplate.Routing, verify string) {
		result.Workers = append(result.Workers, swarmTemplatePreviewWorker{Project: c.Name, Task: task, Routing: r, Verify: verify, RoutingStatus: "unvalidated"})
	}
	if len(p.Workers) > 0 {
		for i, w := range p.Workers {
			c, err := exact(w.Project)
			if err != nil {
				return result, err
			}
			task, err := p.WorkerTaskReadOnly(i, c.Name, c.WorkingDir)
			if err != nil {
				return result, err
			}
			route := p.Routing
			for _, field := range []struct {
				dst *string
				src string
			}{{&route.Role, w.Role}, {&route.Agent, w.Agent}, {&route.Model, w.Model}, {&route.Effort, w.Effort}, {&route.Account, w.Account}} {
				if field.src != "" {
					*field.dst = field.src
				}
			}
			verify := p.Caps.Verify
			if w.Verify != "" {
				verify = w.Verify
			}
			appendWorker(c, task, route, verify)
		}
	} else {
		selected := []registry.ProjectConfig{}
		if len(p.Targets.Projects) > 0 {
			for _, name := range p.Targets.Projects {
				c, err := exact(name)
				if err != nil {
					return result, err
				}
				selected = append(selected, c)
			}
		} else if p.Targets.Tag != "" || p.Targets.Group != "" {
			members, err := workspace.MemberNamesReadOnly()
			if err != nil {
				return result, fmt.Errorf("template preview workspace scope: %w", err)
			}
			// Group definitions are one typed snapshot. Smart filters require
			// facts/health and are deliberately unavailable in this preview.
			// Do not preflight FindGroup then let another reader select again.
			var groupMembers map[string]bool
			if p.Targets.Group != "" {
				groups, err := registry.LoadGroups()
				if err != nil {
					return result, fmt.Errorf("read template group registry: %w", err)
				}
				var group registry.Group
				matched := 0
				for _, candidate := range groups {
					if strings.EqualFold(candidate.Name, p.Targets.Group) {
						group = candidate
						matched++
					}
				}
				if matched != 1 {
					return result, fmt.Errorf("template group %q must match exactly one registered group (matched %d)", p.Targets.Group, matched)
				}
				if group.Filter != "" {
					return result, fmt.Errorf("template preview smart group %q is unsupported: facts-based selection is unavailable", group.Name)
				}
				groupMembers = make(map[string]bool, len(group.Members))
				for _, name := range group.Members {
					groupMembers[name] = true
				}
			}
			for _, c := range configs {
				if p.Targets.Tag != "" && !containsFold(c.Tags, p.Targets.Tag) {
					continue
				}
				if groupMembers != nil && !groupMembers[c.Name] {
					continue
				}
				if members != nil && !members[c.Name] {
					continue
				}
				selected = append(selected, c)
			}
		} else {
			return result, fmt.Errorf("template preview has no explicit targets")
		}
		if len(selected) == 0 {
			return result, fmt.Errorf("template preview selected no projects")
		}
		if len(selected) > swarm.MaxWorkers {
			return result, fmt.Errorf("template preview exceeds %d workers", swarm.MaxWorkers)
		}
		for _, c := range selected {
			task, err := p.TaskForReadOnly(c.Name, c.WorkingDir, recipe.Get)
			if err != nil {
				return result, err
			}
			appendWorker(c, task, p.Routing, p.Caps.Verify)
		}
	}
	return result, nil
}
