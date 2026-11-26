package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
	"github.com/CommandemAI/commandem/internal/workspace"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func init() {
	swarmActions["template"] = swarmAction{run: swarmTemplateAction, usage: "swarm template [ls|show NAME|history NAME|save NAME (--file F [--edges-mermaid M]|--from FULL_ID)|graph NAME|export NAME --mermaid|rm NAME --yes|default PROJECT [NAME|--clear]] [--json]"}
	swarmActions["run"] = swarmAction{run: swarmTemplateRun, usage: "swarm run NAME [--version N] [--param k=v ...] [--execute --yes] [--json]"}
}

// Validate explicitly supplied flags, not their shared defaults. In particular,
// an explicit false launch flag is still a request for an unavailable surface.
func swarmTemplateFlags(cmd *cobra.Command, allowed ...string) error {
	for _, name := range []string{"execute", "detach"} {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("swarm template management does not accept --%s (execution flags are unavailable for this action)", name)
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
		allowed = []string{"file", "from", "edges-mermaid"}
	case "graph":
		allowed = []string{"version"}
	case "export":
		allowed = []string{"version", "mermaid"}
	case "rm":
		allowed = []string{"yes"}
	case "default":
		allowed = []string{"clear", "primary"}
	default:
		return swarmError(cmd, fmt.Errorf("unknown swarm template action %q; use ls, show, history, graph, export, save, rm or default", action))
	}
	if err := swarmTemplateFlags(cmd, allowed...); err != nil {
		return swarmError(cmd, err)
	}
	want := 1
	if action == "ls" {
		want = 0
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if action == "default" {
		return swarmTemplateDefault(cmd, args, asJSON)
	}
	if len(args) != want {
		return swarmUsage(cmd, "template")
	}
	store := swarmtemplate.Open()
	switch action {
	case "ls":
		rows, err := store.ListReadOnlyWithBuiltins()
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "templates", rows)
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tLATEST USABLE\tREVISION\tPROBLEMS\tSOURCE")
		for _, row := range rows {
			source := "user"
			if row.Builtin {
				source = "built-in"
			} else if row.ShadowsBuiltin {
				source = "user (shadows built-in)"
			}
			fmt.Fprintf(w, "%s\t%d\t%s\t%d\t%s\n", row.Name, row.Latest.Version, row.Latest.Revision, len(row.Problems), source)
		}
		if err = w.Flush(); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "show":
		version, _ := cmd.Flags().GetInt("version")
		t, v, raw, err := store.LoadReadOnlyOrBuiltin(args[0], version)
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			// definition is the parsed template (additive), so an editor never
			// parses TOML itself.
			return swarmJSON(cmd, "template", struct {
				swarmtemplate.Version
				Content    string                  `json:"content"`
				Definition *swarmtemplate.Template `json:"definition"`
			}{v, string(raw), t})
		}
		if _, err = fmt.Fprint(cmd.OutOrStdout(), string(raw)); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "graph", "export":
		version, _ := cmd.Flags().GetInt("version")
		t, v, _, err := store.LoadReadOnlyOrBuiltin(args[0], version)
		if err != nil {
			return swarmError(cmd, err)
		}
		g := t.Graph()
		if action == "graph" {
			if asJSON {
				return swarmJSON(cmd, "graph", g)
			}
			return swarmTemplateGraphText(cmd, g)
		}
		if mm, _ := cmd.Flags().GetBool("mermaid"); !mm {
			return swarmError(cmd, fmt.Errorf("swarm template export requires --mermaid (the only export format)"))
		}
		text, err := g.Mermaid()
		if err != nil {
			return swarmError(cmd, err)
		}
		if asJSON {
			return swarmJSON(cmd, "mermaid", struct {
				Name    string `json:"name"`
				Version int    `json:"version"`
				Text    string `json:"text"`
			}{v.Name, v.Version, text})
		}
		if _, err = fmt.Fprint(cmd.OutOrStdout(), text); err != nil {
			return swarmError(cmd, err)
		}
		return 0
	case "history":
		versions, problems, err := store.HistoryReadOnlyOrBuiltin(args[0])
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
		if cmd.Flags().Changed("edges-mermaid") {
			if raw, err = swarmTemplateApplyMermaid(cmd, args[0], raw, fileSet); err != nil {
				return swarmError(cmd, err)
			}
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
		if swarmtemplate.IsBuiltin(args[0]) {
			if _, statErr := os.Lstat(filepath.Join(store.Dir(), args[0])); statErr != nil {
				return swarmError(cmd, fmt.Errorf("template %q %w", args[0], swarmtemplate.ErrBuiltinRemove))
			}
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

// swarmTemplateDefault reads or writes a project's default squadron template
// (the additive `squadron_template` key in its commandem.toml). The name must
// resolve to a built-in or saved template before it is recorded; the write
// reuses the manifest transaction and the cross-worktree refusal.
func swarmTemplateGraphText(cmd *cobra.Command, g swarmtemplate.Graph) int {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NODE\tLAYER\tORDER\tX\tY")
	for _, n := range g.Nodes {
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\n", n.ID, n.Layer, n.Order, n.X, n.Y)
	}
	fmt.Fprintln(w, "\nFROM\tKIND\tTO\tNOTE")
	for _, e := range g.Edges {
		note := e.Label
		if e.Implied {
			note = "implied"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", e.From, e.Kind, e.To, swarmSingleLine(note))
	}
	if err := w.Flush(); err != nil {
		return swarmError(cmd, err)
	}
	return 0
}

// swarmTemplateApplyMermaid replaces the edge list of the saved source with
// the Mermaid file's edges; the file must parse as the exported subset.
func swarmTemplateApplyMermaid(cmd *cobra.Command, name string, raw []byte, haveFile bool) ([]byte, error) {
	if !haveFile {
		return nil, fmt.Errorf("swarm template save --edges-mermaid needs --file (the template whose edges it replaces)")
	}
	path, _ := cmd.Flags().GetString("edges-mermaid")
	src, err := swarmTemplateSource(path)
	if err != nil {
		return nil, err
	}
	t, err := swarmtemplate.Parse(raw)
	if err != nil {
		return nil, err
	}
	edges, err := swarmtemplate.ImportMermaid(t, string(src))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return swarmtemplate.ReplaceEdges(raw, edges)
}

func swarmTemplateDefault(cmd *cobra.Command, args []string, asJSON bool) int {
	clear, _ := cmd.Flags().GetBool("clear")
	if len(args) < 1 || len(args) > 2 || (clear && len(args) != 1) {
		return swarmUsage(cmd, "template")
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	write := clear || len(args) == 2
	if write {
		if err := swarmTemplateMutationAllowed(); err != nil {
			return swarmError(cmd, err)
		}
		name := ""
		if !clear {
			name = strings.TrimSpace(args[1])
			if _, _, _, err := swarmtemplate.Open().LoadReadOnlyOrBuiltin(name, 0); err != nil {
				return swarmError(cmd, fmt.Errorf("cannot make %q the default for %s: %w", name, p.Name, err))
			}
		}
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
			return code
		}
		if err := registry.UpdateManifestFields(p.WorkingDir, func(f *registry.ManifestFields) error {
			f.SquadronTemplate = name
			return nil
		}); err != nil {
			return swarmError(cmd, err)
		}
	}
	f, err := registry.ReadManifestFields(p.WorkingDir)
	if err != nil {
		return swarmError(cmd, err)
	}
	if asJSON {
		return swarmJSON(cmd, "template_default", struct {
			Project  string `json:"project"`
			Template string `json:"template"`
		}{p.Name, f.SquadronTemplate})
	}
	if f.SquadronTemplate == "" {
		fmt.Fprintf(cmd.OutOrStdout(), "%s has no default squadron template\n", p.Name)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "%s default squadron template: %s\n", p.Name, f.SquadronTemplate)
	}
	return 0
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
	// Leader is true for the template's squad leader (additive).
	Leader bool `json:"leader,omitempty"`
	// Definition fields are set only when the worker resolves an Agent Builder
	// definition; all omitempty so a template without one is byte-identical.
	Definition *agentdef.DefinitionPin    `json:"definition,omitempty"`
	Applied    *swarmTemplateApplied      `json:"applied,omitempty"`
	Honoured   []string                   `json:"honoured,omitempty"`
	Unhonoured []agentdef.UnhonouredField `json:"unhonoured,omitempty"`
	// LoadoutApplied is set only when a Loadout reaches this worker.
	LoadoutApplied *swarmTemplateLoadoutView `json:"loadout_applied,omitempty"`
	// Orders is the worker's handoff brief (team_briefs on or preview).
	Orders *swarmTemplateOrdersView `json:"orders,omitempty"`
	// PoolChoice is set only when a tier supplied this worker's route: the
	// chosen agent, model and account, the reason and every candidate
	// considered (additive).
	PoolChoice *swarmTemplatePoolChoice `json:"pool_choice,omitempty"`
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
	PlanRevision       string                       `json:"plan_revision,omitempty"`
	ExecutionBlockers  []string                     `json:"execution_blockers,omitempty"`
	// LoadoutBlockers lists Loadout settings an unattended worker cannot
	// honor (privacy, unsupported permission mode). Execution refuses on any.
	LoadoutBlockers []string `json:"loadout_blockers,omitempty"`
	// PoolNote says a model pool file was unreadable and defaults were used
	// (additive).
	PoolNote string `json:"pool_note,omitempty"`
}

func swarmTemplateRun(cmd *cobra.Command, args []string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	if err := swarmTemplateRunFlags(cmd, execute); err != nil {
		return swarmError(cmd, err)
	}
	if len(args) != 1 {
		return swarmUsage(cmd, "run")
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if execute {
		if err := swarmTemplateMutationAllowed(); err != nil {
			return swarmError(cmd, err)
		}
		yes, _ := cmd.Flags().GetBool("yes")
		if !yes && (asJSON || !stdinIsInteractive()) {
			return swarmError(cmd, fmt.Errorf("swarm run --execute requires --yes in JSON or non-interactive mode"))
		}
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
	t, v, _, err := swarmtemplate.Open().LoadReadOnlyOrBuiltin(args[0], version)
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
	compiled, err := swarmTemplateCompilePlan(p, v)
	if err != nil {
		return swarmError(cmd, err)
	}
	result := compiled.preview
	if execute {
		return swarmTemplateExecute(cmd, compiled)
	}
	if asJSON {
		return swarmJSON(cmd, "swarm_plan", result)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Template %s v%d (%s) - preview only; %s\nDeclared routing is unvalidated; no providers or checks were invoked.\nDeclared caps: turns=%d budget_usd=%g fanout=%d\n", result.Source.Name, result.Source.Version, result.Source.Revision, result.ExecutionBoundary, result.Caps.MaxTurns, result.Caps.MaxBudgetUSD, result.Caps.Fanout)
	for i, w := range result.Workers {
		lead := ""
		if w.Leader {
			lead = " (squad leader)"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%d. %s%s [routing: %s] %s\n", i+1, w.Project, lead, w.RoutingStatus, w.Task)
		swarmTemplatePrintDefinition(cmd.OutOrStdout(), w)
		swarmTemplatePrintLoadout(cmd.OutOrStdout(), w)
		swarmTemplatePrintTier(cmd.OutOrStdout(), w)
		swarmTemplatePrintOrders(cmd.OutOrStdout(), w)
	}
	if result.PoolNote != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "Model pools: %s\n", result.PoolNote)
	}
	for _, b := range result.LoadoutBlockers {
		fmt.Fprintf(cmd.OutOrStdout(), "Execution would be refused (Loadout): %s\n", b)
	}
	if result.PlanRevision != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "plan_revision: %s\n", result.PlanRevision)
		fmt.Fprintf(cmd.OutOrStdout(), "Execution: BLOCKED (%s)\n", result.ExecutionBoundary)
		for _, b := range result.ExecutionBlockers {
			fmt.Fprintf(cmd.OutOrStdout(), "  safety-class unhonoured: %s\n", b)
		}
	}
	return 0
}

type swarmTemplateCompiled struct {
	preview     swarmTemplatePreview
	assignments []projectAssignment
	// poolReasons is the tier choice line per worker (empty where none),
	// recorded on the swarm worker and squadron member at launch.
	poolReasons []string
	// briefs is the Orders actually sent per worker (nil where the task went
	// unchanged), stored at launch.
	briefs []*deliveredOrders
}

func swarmTemplatePreviewPlan(p *swarmtemplate.Plan, v swarmtemplate.Version) (swarmTemplatePreview, error) {
	compiled, err := swarmTemplateCompilePlan(p, v)
	return compiled.preview, err
}
func swarmTemplateCompilePlan(p *swarmtemplate.Plan, v swarmtemplate.Version) (compiled swarmTemplateCompiled, err error) {
	result := swarmTemplatePreview{Source: v.Ref(), Description: p.Description, Parameters: p.Params, Caps: p.Caps, Routing: p.Routing, Workers: []swarmTemplatePreviewWorker{}, ExecutionAvailable: true, ExecutionBoundary: "requires --execute+confirmation+dispatch validation"}
	defer func() { compiled.preview = result }()
	loadouts := &swarmTemplateLoadouts{}
	tiers := &swarmTemplateTiers{}
	gateEvidence := &swarmTemplateGateEvidence{}
	defer func() { result.PoolNote = tiers.note }()
	if result.Parameters == nil {
		result.Parameters = map[string]string{}
	}
	configs, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		return compiled, fmt.Errorf("read template destination registry: %w", err)
	}
	if len(invalid) > 0 {
		return compiled, fmt.Errorf("template destination registry has invalid project records; preview refused")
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
	appendWorker := func(c registry.ProjectConfig, task string, r, explicit swarmtemplate.Routing, verify, defRef string, lv *swarmTemplateLoadoutView, mode loadout.Mode, lerr error, pc *swarmTemplatePoolChoice) error {
		def, err := swarmTemplateResolveDefinition(len(result.Workers), defRef, c, r, explicit)
		if err != nil {
			return err
		}
		route := &initialWorkerRoute{role: r.Role, agent: r.Agent, account: r.Account, model: r.Model, effort: r.Effort, verify: verify}
		if lv != nil {
			route.loadout, route.readOnly = lv.Name, mode.ReadOnly
			if lerr != nil {
				result.LoadoutBlockers = append(result.LoadoutBlockers, fmt.Sprintf("worker %d: %v", len(result.Workers)+1, lerr))
			}
		}
		idx := -1
		if len(p.Workers) > 0 {
			idx = len(result.Workers)
		}
		orders, dispatched := swarmTemplateBuildOrders(p, idx, task, mode.ReadOnly, verify, c, gateEvidence)
		compiled.assignments = append(compiled.assignments, projectAssignment{proj: c, task: dispatched, route: route})
		result.Workers = append(result.Workers, swarmTemplatePreviewWorker{Project: c.Name, Task: task, Routing: r, Verify: verify, RoutingStatus: "unvalidated", LoadoutApplied: lv, PoolChoice: pc, Orders: orders})
		reason := ""
		if pc != nil {
			reason = pc.Reason
		}
		compiled.poolReasons = append(compiled.poolReasons, reason)
		compiled.briefs = append(compiled.briefs, deliveredFrom(orders, dispatched))
		if def != nil {
			last := &result.Workers[len(result.Workers)-1]
			last.Definition, last.Applied, last.Honoured, last.Unhonoured = &def.Pin, &def.Applied, def.Honoured, def.Unhonoured
		}
		return nil
	}
	if len(p.Workers) > 0 {
		for i, w := range p.Workers {
			c, err := exact(w.Project)
			if err != nil {
				return compiled, err
			}
			task, err := p.WorkerTaskReadOnly(i, c.Name, c.WorkingDir)
			if err != nil {
				return compiled, err
			}
			worker := w
			route, lv, mode, lerr, pc, terr := swarmTemplateApplyRouting(loadouts, tiers, p.Routing, &worker, i+1)
			if terr != nil {
				return compiled, terr
			}
			if lv == nil && lerr != nil {
				return compiled, fmt.Errorf("template worker %d: %w", i+1, lerr)
			}
			verify := p.Caps.Verify
			if w.Verify != "" {
				verify = w.Verify
			}
			defRef := p.Routing.Definition
			if w.Definition != "" {
				defRef = w.Definition
			}
			if err := appendWorker(c, task, route, swarmtemplate.Routing{Role: w.Role, Agent: w.Agent, Model: w.Model, Effort: w.Effort, Account: w.Account}, verify, defRef, lv, mode, lerr, pc); err != nil {
				return compiled, err
			}
			result.Workers[len(result.Workers)-1].Leader = w.Leader
		}
	} else {
		selected := []registry.ProjectConfig{}
		if len(p.Targets.Projects) > 0 {
			for _, name := range p.Targets.Projects {
				c, err := exact(name)
				if err != nil {
					return compiled, err
				}
				selected = append(selected, c)
			}
		} else if p.Targets.Tag != "" || p.Targets.Group != "" {
			members, err := workspace.MemberNamesReadOnly()
			if err != nil {
				return compiled, fmt.Errorf("template preview workspace scope: %w", err)
			}
			// Group definitions are one typed snapshot. Smart filters require
			// facts/health and are deliberately unavailable in this preview.
			// Do not preflight FindGroup then let another reader select again.
			var groupMembers map[string]bool
			if p.Targets.Group != "" {
				groups, err := registry.LoadGroups()
				if err != nil {
					return compiled, fmt.Errorf("read template group registry: %w", err)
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
					return compiled, fmt.Errorf("template group %q must match exactly one registered group (matched %d)", p.Targets.Group, matched)
				}
				if group.Filter != "" {
					return compiled, fmt.Errorf("template preview smart group %q is unsupported: facts-based selection is unavailable", group.Name)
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
			return compiled, fmt.Errorf("template preview has no explicit targets")
		}
		if len(selected) == 0 {
			return compiled, fmt.Errorf("template preview selected no projects")
		}
		if len(selected) > swarm.MaxWorkers {
			return compiled, fmt.Errorf("template preview exceeds %d workers", swarm.MaxWorkers)
		}
		for _, c := range selected {
			task, err := p.TaskForReadOnly(c.Name, c.WorkingDir, recipe.Get)
			if err != nil {
				return compiled, err
			}
			route, lv, mode, lerr, pc, terr := swarmTemplateApplyRouting(loadouts, tiers, p.Routing, nil, len(result.Workers)+1)
			if terr != nil {
				return compiled, terr
			}
			if lv == nil && lerr != nil {
				return compiled, fmt.Errorf("template routing: %w", lerr)
			}
			if err := appendWorker(c, task, route, swarmtemplate.Routing{}, p.Caps.Verify, p.Routing.Definition, lv, mode, lerr, pc); err != nil {
				return compiled, err
			}
		}
	}
	if len(result.LoadoutBlockers) > 0 {
		result.ExecutionAvailable = false
		result.ExecutionBoundary = "a Loadout setting cannot be honored by unattended workers; execution is refused"
	}
	swarmTemplateFinishDefinitions(&result)
	return compiled, nil
}

// Preview is always non-dispatching. Explicit false remains a refused reserved
// execution request; only a typed true opens the authorized foreground branch.
func swarmTemplateRunFlags(cmd *cobra.Command, execute bool) error {
	if !execute {
		if cmd.Flags().Changed("execute") {
			return fmt.Errorf("swarm run execution requires true --execute; omit the flag for preview")
		}
		if cmd.Flags().Changed("detach") {
			return fmt.Errorf("swarm run detached execution is unavailable")
		}
		return swarmTemplateFlags(cmd, "version", "param")
	}
	accept := map[string]bool{"version": true, "param": true, "json": true, "execute": true, "yes": true}
	var invalid string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if !accept[f.Name] && invalid == "" {
			invalid = f.Name
		}
	})
	if invalid != "" {
		return fmt.Errorf("swarm template: --%s does not apply to foreground execution", invalid)
	}
	return nil
}

type swarmTemplateExecution struct {
	Source      swarm.TemplateRef          `json:"source"`
	SwarmID     string                     `json:"swarm_id,omitempty"`
	Caps        swarmtemplate.RenderedCaps `json:"caps"`
	BudgetScope string                     `json:"budget_scope"`
	Defaults    string                     `json:"defaults"`
	Results     []orchestrate.SubResult    `json:"results"`
}

func swarmTemplateExecute(cmd *cobra.Command, compiled swarmTemplateCompiled) int {
	p := compiled.preview
	// Non-negotiable: a resolved definition is never silently ignored at
	// execution. Refuse before policy pin, health checks, prompts, run records,
	// swarm records or worktrees exist.
	if swarmTemplateHasDefinition(p) {
		msg := "swarm run --execute refused: " + swarmTemplateDefinitionNotBuilt + " (preview shows what each definition would do)"
		if len(p.ExecutionBlockers) > 0 {
			msg += "; additionally " + fmt.Sprint(len(p.ExecutionBlockers)) + " safety-class field(s) cannot be honoured: " + strings.Join(p.ExecutionBlockers, "; ")
		}
		return swarmError(cmd, errors.New(msg))
	}
	if len(p.LoadoutBlockers) > 0 {
		return swarmError(cmd, fmt.Errorf("swarm run --execute refused: a Loadout setting cannot be honored by unattended workers: %s", strings.Join(p.LoadoutBlockers, "; ")))
	}
	// Pin authorization before the first worker. This does not freeze live
	// preferences/manifest defaults: the established shared core resolves those.
	policy.PinGlobal()
	defer policy.UnpinGlobal()
	caps := p.Caps
	if caps.MaxTurns == 0 {
		caps.MaxTurns = 25
	}
	if caps.Fanout == 0 {
		caps.Fanout = 3
	}
	if ceiling := maxFanoutCeiling(); caps.Fanout > ceiling {
		caps.Fanout = ceiling
	}
	for i, a := range compiled.assignments {
		if strings.EqualFold(strings.TrimSpace(a.route.agent), "claude") && strings.TrimSpace(a.route.effort) != "" && !roles.ValidEffort("claude", strings.TrimSpace(a.route.effort)) {
			return swarmError(cmd, fmt.Errorf("template worker %d has an unsupported declared Claude effort", i+1))
		}
		if err := checkHealthy(a.proj.Name, false); err != nil {
			return swarmError(cmd, err)
		}
		if err := preflightVerifyCommand(a.route.verify); err != nil {
			return swarmError(cmd, err)
		}
	}
	// Disclose every Loadout effect at spawn, even under --yes. A Loadout never
	// lifts the floor; the line says what it did change.
	for i, w := range p.Workers {
		if w.LoadoutApplied != nil {
			v := w.LoadoutApplied
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: worker %d (%s) Loadout %q: %s\n", i+1, w.Project, v.Name, v.ModeNote)
			if v.Skipped != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "commandem: worker %d (%s) Loadout %q skipped: %s\n", i+1, w.Project, v.Name, v.Skipped)
			}
			for _, n := range v.NotApplied {
				fmt.Fprintf(cmd.ErrOrStderr(), "commandem: worker %d (%s) Loadout %q not applied: %s\n", i+1, w.Project, v.Name, n)
			}
		}
	}
	// Disclose every tier choice at spawn, even under --yes: the agent, model
	// and account the pool picked, why, and everything it considered.
	for i, w := range p.Workers {
		if w.PoolChoice == nil {
			continue
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: worker %d (%s) %s\n", i+1, w.Project, w.PoolChoice.Reason)
		for _, line := range swarmTemplateConsideredLines(*w.PoolChoice) {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: worker %d (%s) considered %s\n", i+1, w.Project, line)
		}
	}
	var message strings.Builder
	fmt.Fprintf(&message, "execute template %s v%d (%s), turns=%d fanout=%d budget_usd=%g PER WORKER (zero is uncapped; no hard aggregate cap); omitted defaults resolve at dispatch", p.Source.Name, p.Source.Version, p.Source.Revision, caps.MaxTurns, caps.Fanout, caps.MaxBudgetUSD)
	for i, w := range p.Workers {
		fmt.Fprintf(&message, "\n%d. %s: %s [declared role=%s agent=%s account=%s model=%s effort=%s verify=%s]", i+1, w.Project, w.Task, w.Routing.Role, w.Routing.Agent, w.Routing.Account, w.Routing.Model, w.Routing.Effort, w.Verify)
	}
	if err := swarmControlConfirm(cmd, message.String()); err != nil {
		return swarmError(cmd, err)
	}
	ref := p.Source
	spec := newSwarmSpec(swarm.OriginTemplate, p.Source.Name, "", "template: "+p.Source.Name)
	spec.template = &ref
	spec.poolReasons = compiled.poolReasons
	spec.briefs = compiled.briefs
	for i, w := range p.Workers {
		if w.Leader {
			spec.leader = i + 1
		}
	}
	results, err := runAcrossProjects(cmd.Context(), compiled.assignments, acrossRunOpts{swarm: spec, fanout: caps.Fanout, maxTurns: caps.MaxTurns, maxBudget: caps.MaxBudgetUSD, budgetExplicit: caps.MaxBudgetUSD > 0, kind: "orchestrate", branchTag: "swarm-template", verifyGuard: true})
	if err != nil {
		return swarmError(cmd, err)
	}
	value := swarmTemplateExecution{Source: p.Source, SwarmID: spec.swarmIDOf(), Caps: caps, BudgetScope: "per_worker; zero_is_uncapped; not_a_hard_aggregate_cap", Defaults: "omitted defaults resolved by the current runtime at dispatch", Results: results}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		if code := swarmJSON(cmd, "swarm_execution", value); code != 0 {
			return code
		}
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Template %s v%d: swarm %s\n", ref.Name, ref.Version, value.SwarmID)
		for _, r := range results {
			fmt.Fprintf(cmd.OutOrStdout(), "%d. %s %s\n", r.ID, r.Project, orchestrateStatus(r))
		}
	}
	if len(results) == 0 {
		return 1
	}
	for _, r := range results {
		if r.Skipped || r.Err != "" || (r.Reason != "sentinel" && r.Reason != "verified") || r.Graded == "fail" {
			return 1
		}
	}
	return 0
}
