package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/identity"
	"github.com/CommandemAI/commandem/internal/privatedemo"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/stream"
)

// tryPrivateDemo is the actual first boundary in main and execute, before
// any ordinary cleanup/collector. An absent opt-in is unhandled; any present
// opt-in, including malformed values, is handled without normal fallback.
func tryPrivateDemo(args []string, env privatedemo.Lookup, out, stderr io.Writer) (bool, int) {
	if !privatedemo.Requested(env) {
		return false, 0
	}
	return true, runPrivateDemo(args, env, out, stderr)
}

func runPrivateDemo(args []string, env privatedemo.Lookup, out, stderr io.Writer) int {
	cfg, err := privatedemo.Admit(env)
	if err != nil {
		fmt.Fprintln(stderr, "commandem:", err)
		return 2
	}
	root := newPrivateDemoRoot(cfg, out)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		// Cobra may echo supplied private text in errors. Return a fixed reason.
		reason := "private_demo_command_refused"
		if strings.HasPrefix(err.Error(), "private_demo_") && !strings.ContainsAny(err.Error(), " \n\t") {
			reason = err.Error()
		}
		fmt.Fprintln(stderr, "commandem:", reason)
		return 2
	}
	return 0
}

type privateDemoData struct {
	Configs  []registry.ProjectConfig
	Groups   []registry.Group
	Projects []privateDemoProject
	Runs     []*agents.AgentRun
	Store    *agents.Store
}

type privateDemoProject struct {
	project.Project
	Bucket string `json:"bucket"`
}

func privateDemoLoad(c privatedemo.Config) (*privateDemoData, error) {
	if err := c.CheckTree(); err != nil {
		return nil, err
	}
	if err := c.CheckBrake(); err != nil {
		return nil, err
	}
	configs, invalid, err := registry.LoadFromCollect(filepath.Join(c.Home, "projects"))
	if err != nil || len(invalid) != 0 {
		return nil, errors.New("private_demo_invalid_registry")
	}
	names := map[string]bool{}
	for _, cfg := range configs {
		if cfg.Name == "" || names[cfg.Name] {
			return nil, errors.New("private_demo_invalid_registry")
		}
		if _, err := c.WorkspacePath(cfg.WorkingDir, true); err != nil {
			return nil, err
		}
		// Even local active inspection/check definitions are outside this mode.
		if cfg.ProcessPattern != "" || cfg.CheckCommand != "" || cfg.LogGlob != "" || cfg.RunCommand != "" || cfg.DeployCommand != "" || cfg.HealthURL != "" || len(cfg.Checks) != 0 || cfg.LinksCheckCommand != "" || cfg.BudgetTokensWeek != 0 {
			return nil, errors.New("private_demo_active_registry")
		}
		names[cfg.Name] = true
	}
	groups, err := registry.LoadGroupsFrom(filepath.Join(c.Home, "groups"))
	if err != nil {
		return nil, errors.New("private_demo_invalid_groups")
	}
	groupByProject := map[string]string{}
	groupNames := map[string]bool{}
	for _, group := range groups {
		if groupNames[group.Name] || group.Filter != "" || group.RoadmapSource != "" {
			return nil, errors.New("private_demo_invalid_groups")
		}
		groupNames[group.Name] = true
		for _, name := range group.Members {
			if !names[name] || groupByProject[name] != "" {
				return nil, errors.New("private_demo_invalid_groups")
			}
			groupByProject[name] = group.Name
		}
	}
	path := filepath.Join(c.Home, "agents.json")
	if fi, err := os.Lstat(path); err == nil && fi.Size() > 4*1024*1024 {
		return nil, errors.New("private_demo_invalid_queue")
	}
	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) > 4*1024*1024 {
			return nil, errors.New("private_demo_invalid_queue")
		}
		var wire struct {
			Schema int                        `json:"schema_version"`
			Agents map[string]json.RawMessage `json:"agents"`
			Runs   []*agents.AgentRun         `json:"runs"`
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&wire); err != nil || wire.Schema != 2 || len(wire.Agents) != 0 {
			return nil, errors.New("private_demo_invalid_queue")
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			return nil, errors.New("private_demo_invalid_queue")
		}
		ids := map[string]bool{}
		for _, run := range wire.Runs {
			if run == nil || !names[run.Project] || ids[run.RunID] || run.RunID == "" || run.Task == "" || run.EnqueuedAt.IsZero() {
				return nil, errors.New("private_demo_unsafe_queue")
			}
			allowed := agents.AgentRun{RunID: run.RunID, Project: run.Project, Task: run.Task,
				Mode: "plan", Phase: agents.Queued, Unattended: true, EnqueuedAt: run.EnqueuedAt}
			// Link metadata (base project, binary stamp, ...) is stamped centrally on
			// every stored run and carries no task content: ignore it in the comparison.
			cp := *run
			cp.RunLinks = agents.RunLinks{}
			if !reflect.DeepEqual(cp, allowed) {
				return nil, errors.New("private_demo_unsafe_queue")
			}
			ids[run.RunID] = true
		}
	} else if !os.IsNotExist(err) {
		return nil, errors.New("private_demo_invalid_queue")
	}
	store, err := agents.LoadStoreAt(path)
	if err != nil {
		return nil, errors.New("private_demo_invalid_queue")
	}
	runs := store.ListRuns()
	if runs == nil {
		runs = []*agents.AgentRun{}
	}
	ps := registry.ToProjects(configs)
	projects := make([]privateDemoProject, 0, len(ps))
	for _, p := range ps {
		p.Group = groupByProject[p.Name]
		p.IconColor, p.Monogram = identity.Color(p.Name), identity.Monogram(p.Name)
		for _, cfg := range configs {
			if cfg.Name == p.Name {
				p.IconEmoji = cfg.IconEmoji
			}
		}
		for _, run := range runs {
			if run.Project == p.Name && (p.Agent == nil || run.EnqueuedAt.After(p.Agent.UpdatedAt)) {
				p.Agent = &project.AgentStatus{Task: run.Task, Phase: string(run.Phase), RunID: run.RunID, UpdatedAt: run.EnqueuedAt}
			}
		}
		projects = append(projects, privateDemoProject{Project: p, Bucket: rules.Bucket(p)})
	}
	return &privateDemoData{Configs: configs, Groups: groups, Projects: projects, Runs: runs, Store: store}, nil
}

func privateDemoEnvelope() map[string]any {
	return map[string]any{"schema_version": 1, "private_demo": true, "scope": privatedemo.Scope, "runner_stopped": true}
}

func newPrivateDemoRoot(c privatedemo.Config, out io.Writer) *cobra.Command {
	root := &cobra.Command{Use: "commandem", SilenceUsage: true, SilenceErrors: true, RunE: func(*cobra.Command, []string) error { return errors.New("private_demo_command_refused") }}
	root.SetOut(out)
	root.SetErr(io.Discard)
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetHelpCommand(&cobra.Command{Use: "help", RunE: func(*cobra.Command, []string) error { return errors.New("private_demo_command_refused") }})
	jsonWrite := func(v any) error { return json.NewEncoder(out).Encode(v) }
	read := func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			return errors.New("private_demo_command_refused")
		}
		d, err := privateDemoLoad(c)
		if err != nil {
			return err
		}
		m := privateDemoEnvelope()
		if cmd.Name() == "queue" {
			m["runs"] = d.Runs
		} else {
			m["projects"], m["runs"] = d.Projects, d.Runs
		}
		return jsonWrite(m)
	}
	for _, name := range []string{"projects", "status", "queue"} {
		cmd := &cobra.Command{Use: name, RunE: read}
		cmd.Flags().Bool("json", false, "Machine-readable private state.")
		root.AddCommand(cmd)
	}
	streamCmd := &cobra.Command{Use: "stream", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		interval, _ := cmd.Flags().GetDuration("interval")
		if interval < 250*time.Millisecond || interval > time.Minute {
			return errors.New("private_demo_invalid_interval")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return privateDemoStream(ctx, c, out, interval)
	}}
	streamCmd.Flags().Duration("interval", 3*time.Second, "Private registry polling interval.")
	streamCmd.Flags().Bool("monitor", false, "Accepted transport flag; private scope excludes augmentation/monitor collectors.")
	root.AddCommand(streamCmd)
	enqueue := &cobra.Command{Use: "enqueue", RunE: func(cmd *cobra.Command, args []string) error {
		mode, _ := cmd.Flags().GetString("mode")
		if mode != "plan" {
			return errors.New("private_demo_plan_only")
		}
		group, _ := cmd.Flags().GetString("group")
		tag, _ := cmd.Flags().GetString("tag")
		all, _ := cmd.Flags().GetBool("all")
		if cmd.Flags().Changed("all") && !all {
			return errors.New("private_demo_all_required")
		}
		if group != "" && tag != "" || all && (cmd.Flags().Changed("group") || cmd.Flags().Changed("tag") || len(args) != 1) {
			return errors.New("private_demo_ambiguous_scope")
		}
		d, err := privateDemoLoad(c)
		if err != nil {
			return err
		}
		taskArgs := args
		var selected []string
		if all {
			for _, cfg := range d.Configs {
				selected = append(selected, cfg.Name)
			}
		} else if group != "" {
			for _, g := range d.Groups {
				if g.Name == group {
					selected = append(selected, g.Members...)
				}
			}
		} else if tag != "" {
			for _, cfg := range d.Configs {
				for _, t := range cfg.Tags {
					if t == tag {
						selected = append(selected, cfg.Name)
						break
					}
				}
			}
		} else {
			if len(args) < 2 {
				return errors.New("private_demo_missing_task")
			}
			for _, cfg := range d.Configs {
				if cfg.Name == args[0] {
					selected = append(selected, cfg.Name)
				}
			}
			taskArgs = args[1:]
		}
		task := strings.TrimSpace(strings.Join(taskArgs, " "))
		if len(selected) == 0 || task == "" || len(task) > 65536 {
			return errors.New("private_demo_empty_scope_or_task")
		}
		sort.Strings(selected)
		for _, name := range selected {
			if err := c.CheckBrake(); err != nil {
				return err
			}
			r := &agents.AgentRun{RunID: agents.NewRunID(), Project: name, Task: task, Mode: "plan", Phase: agents.Queued, Unattended: true, EnqueuedAt: time.Now().UTC()}
			if err := d.Store.PutRun(r); err != nil {
				return errors.New("private_demo_enqueue_failed")
			}
			fmt.Fprintf(out, "Queued plan-only task for %s (run %s).\n", name, r.RunID)
		}
		fmt.Fprintln(out, "Private demo: runner stopped. Nothing has started.")
		return nil
	}}
	enqueue.Flags().String("mode", "plan", "Only plan is admitted.")
	enqueue.Flags().String("group", "", "Exact private static group.")
	enqueue.Flags().String("tag", "", "Exact private registry tag.")
	enqueue.Flags().Bool("all", false, "All admitted private projects; one quoted task, no other selector.")
	root.AddCommand(enqueue)
	newCmd := &cobra.Command{Use: "new", RunE: func(cmd *cobra.Command, args []string) error {
		list, _ := cmd.Flags().GetBool("list")
		template, _ := cmd.Flags().GetString("template")
		name, _ := cmd.Flags().GetString("name")
		directory, _ := cmd.Flags().GetString("dir")
		if list {
			if len(args) != 0 {
				return errors.New("private_demo_command_refused")
			}
			fmt.Fprintln(out, "Built-in templates (private creation-only workspaces):")
			for _, name := range []string{"documents", "simple", "blank"} {
				fmt.Fprintf(out, "  %-16s %s\n", name, templateDesc(name))
			}
			return nil
		}
		if directory != "" || name != "" {
			if len(args) != 0 || name == "" || directory == "" || filepath.Base(directory) != name {
				return errors.New("private_demo_unsafe_workspace")
			}
			return privateDemoNew(c, directory, template, out)
		}
		if len(args) != 1 {
			return errors.New("private_demo_missing_workspace")
		}
		return privateDemoNew(c, args[0], template, out)
	}}
	newCmd.Flags().Bool("list", false, "Show admitted local workspace templates.")
	newCmd.Flags().String("template", "blank", "documents, simple or blank.")
	newCmd.Flags().String("name", "", "Exact workspace name with --dir.")
	newCmd.Flags().String("dir", "", "Exact owned private workspace path with --name.")
	root.AddCommand(newCmd)
	recipeCmd := &cobra.Command{Use: "recipe", RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) != 1 || args[0] != "ls" {
			return errors.New("private_demo_command_refused")
		}
		all, err := recipe.LoadBuiltin()
		if err != nil {
			return errors.New("private_demo_recipe_failed")
		}
		var selected []recipe.Recipe
		for _, r := range all {
			if r.Name == "workspace-documents" || r.Name == "workspace-simple" || r.Name == "workspace-blank" {
				selected = append(selected, r)
			}
		}
		return jsonWrite(map[string]any{"recipes": selected, "private_demo": true})
	}}
	recipeCmd.Flags().Bool("json", false, "Machine-readable built-in workspace starters.")
	root.AddCommand(recipeCmd)
	return root
}

func privateDemoStream(ctx context.Context, c privatedemo.Config, out io.Writer, interval time.Duration) error {
	enc := stream.NewEncoder(out)
	// Admit the real data before output; malformed stores do not look like a
	// healthy empty snapshot or get quarantined by normal store recovery.
	data, err := privateDemoLoad(c)
	if err != nil {
		return err
	}
	enc.Hello()
	enc.Emit("private_demo_scope", map[string]any{"scope": privatedemo.Scope, "runner_stopped": true, "augmentation_enabled": false, "monitor_collectors_enabled": false})
	for {
		enc.Emit(stream.EventSnapshot, map[string]any{"projects": data.Projects, "private_demo": true, "scope": privatedemo.Scope, "runner_stopped": true})
		enc.Approvals([]any{})
		if err := enc.Err(); err != nil {
			return err
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		data, err = privateDemoLoad(c)
		if err != nil {
			return err
		}
	}
}

func privateDemoNew(c privatedemo.Config, target, template string, out io.Writer) error {
	if template != "documents" && template != "simple" && template != "blank" {
		return errors.New("private_demo_template_refused")
	}
	data, err := privateDemoLoad(c)
	if err != nil {
		return err
	}
	dir, err := c.WorkspacePath(target, false)
	if err != nil {
		return err
	}
	name := filepath.Base(dir)
	if name == "" || strings.HasPrefix(name, ".") {
		return errors.New("private_demo_workspace_name_refused")
	}
	for _, cfg := range data.Configs {
		if cfg.Name == name || slugFromName(cfg.Name) == slugFromName(name) {
			return errors.New("private_demo_workspace_already_registered")
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return errors.New("private_demo_create_failed")
	}
	// Use the existing local product scaffold, not a fixture model.
	if err := templates[template](dir, name); err != nil {
		return errors.New("private_demo_scaffold_failed")
	}
	git := exec.Command("/usr/bin/git", "-c", "init.defaultBranch=main", "init", "--quiet", dir)
	git.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TEMPLATE_DIR=" + filepath.Join(c.Root, "empty-git-template")}
	// An absent explicitly owned template directory is safe; git warns rather
	// than reading the user's/system default templates. Create the empty dir.
	templateDir := filepath.Join(c.Root, "empty-git-template")
	if err := os.MkdirAll(templateDir, 0o700); err != nil {
		return errors.New("private_demo_git_failed")
	}
	if entries, err := os.ReadDir(templateDir); err != nil || len(entries) != 0 {
		return errors.New("private_demo_git_template_not_empty")
	}
	git.Stdout, git.Stderr = io.Discard, io.Discard
	if err := git.Run(); err != nil {
		return errors.New("private_demo_git_failed")
	}
	if err := privateDemoRegisterWorkspace(c, name, dir); err != nil {
		return errors.New("private_demo_registration_failed")
	}
	fmt.Fprintf(out, "Created %s (template: %s). Local workspace registered; nothing has started.\n", name, template)
	return nil
}

// Encode the same real central registry format as registerWorkspace, but
// bind the destination to admitted Config rather than resolving global env.
func privateDemoRegisterWorkspace(c privatedemo.Config, name, dir string) error {
	var content bytes.Buffer
	if err := toml.NewEncoder(&content).Encode(struct {
		Name       string `toml:"name"`
		WorkingDir string `toml:"working_dir"`
	}{Name: name, WorkingDir: dir}); err != nil {
		return err
	}
	registryDir := filepath.Join(c.Home, "projects")
	if err := os.MkdirAll(registryDir, 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(registryDir, slugFromName(name)+".toml"), content.Bytes(), 0o600)
}
