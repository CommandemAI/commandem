package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

// cmdWorkbench manages durable per-agent git worktrees. See the package doc
// in internal/workbench for the causal chain; the short version is that two
// agents on one checkout collide on the per-project agent lock AND on
// pre-commit's stash, and a separate worktree fixes both by construction.
//
// `land` is the verb that keeps this trunk-based: it returns the agent branch
// to EQUAL trunk every time, so a workbench never accumulates into a
// long-lived divergent branch.
func cmdWorkbench(cmd *cobra.Command, args []string) int {
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")

	action, rest := "ls", []string(nil)
	if len(args) > 0 {
		action, rest = args[0], args[1:]
	}

	// Project scoping is a trailing POSITIONAL, never --project (the CLI
	// convention, enforced by TestFlagNamingConventions): `ls [<pattern>]`
	// and `<action> <agent> [<pattern>]`. Absent, it is the project whose
	// working_dir contains the cwd.
	want := 1
	if action == "ls" || action == "list" {
		want = 0
	}
	project := ""
	if len(rest) > want {
		project = rest[want]
		rest = rest[:want]
	}

	base, code := workbenchBase(project)
	if base == nil {
		return code
	}
	repo := base.WorkingDir

	switch action {
	case "ls", "list":
		return workbenchList(base.Name, repo, jsonOut)
	case "new", "add":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench new <agent> [<project>]")
			return 2
		}
		return workbenchNew(base, rest[0])
	case "land":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench land <agent> [<project>]")
			return 2
		}
		push, _ := cmd.Flags().GetBool("push")
		return workbenchLand(base, rest[0], push)
	case "rm", "remove":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench rm <agent> [<project>]")
			return 2
		}
		return workbenchRemove(base, rest[0], force)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown workbench action %q (ls|new|land|rm).\n", action)
		return 2
	}
}

// workbenchBase resolves the repo the workbenches belong to: an explicit
// trailing positional pattern, else the project whose working_dir contains
// the cwd.
func workbenchBase(pattern string) (*registry.ProjectConfig, int) {
	if pattern != "" {
		return resolveConfig(pattern)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	best := -1
	for i, c := range configs {
		if c.WorkingDir != "" && strings.HasPrefix(cwd+string(filepath.Separator), c.WorkingDir+string(filepath.Separator)) {
			if best < 0 || len(c.WorkingDir) > len(configs[best].WorkingDir) {
				best = i
			}
		}
	}
	if best < 0 {
		fmt.Fprintln(os.Stderr, "commandem: not inside a registered project; pass the project as an argument, e.g. `commandem workbench ls <project>`.")
		return nil, 2
	}
	return &configs[best], 0
}

type workbenchListItem struct {
	Agent   string `json:"agent"`
	Branch  string `json:"branch"`
	Dir     string `json:"dir"`
	Trunk   string `json:"trunk"`
	Dirty   bool   `json:"dirty"`
	Ahead   int    `json:"ahead"`
	Behind  int    `json:"behind"`
	Summary string `json:"summary"`
}

func workbenchList(project, repo string, jsonOut bool) int {
	benches, err := workbench.List(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		items := make([]workbenchListItem, 0, len(benches))
		for _, b := range benches {
			items = append(items, workbenchListItem{
				Agent: b.Agent, Branch: b.Branch, Dir: b.Dir, Trunk: b.Trunk,
				Dirty: b.Dirty, Ahead: b.Ahead, Behind: b.Behind, Summary: b.Summary(),
			})
		}
		return emitJSON(map[string]any{"project": project, "workbenches": items})
	}
	if len(benches) == 0 {
		fmt.Println("No agent workbenches. Create one with `commandem workbench new <agent>`.")
		return 0
	}
	for _, b := range benches {
		fmt.Printf("%-14s %-16s %s\n", b.Agent, b.Branch, b.Summary())
		fmt.Printf("%-14s %s\n", "", b.Dir)
	}
	return 0
}

// agentWorkbenchConfig resolves an agent's durable worktree while retaining
// the base project as the UI/session-preference identity. The returned config
// is deliberately ephemeral: the workbench is registered separately for fleet
// visibility, but chat and sessions need only its name and working directory.
func agentWorkbenchConfig(base registry.ProjectConfig, agent string) (*registry.ProjectConfig, error) {
	b, err := workbench.Lookup(base.WorkingDir, agent)
	if err != nil {
		return nil, err
	}
	if b != nil {
		cfg := base
		cfg.Name = workbench.ProjectFor(base.Name, agent)
		cfg.WorkingDir = b.Dir
		cfg.Agent = agent
		return &cfg, nil
	}
	return nil, fmt.Errorf("no workbench for %q; create it with `commandem workbench new %s %s`", agent, agent, base.Name)
}

func workbenchNew(base *registry.ProjectConfig, agent string) int {
	repo := base.WorkingDir
	dir := workbench.DirFor(repo, base.Name, agent)
	branch := workbench.BranchFor(agent)
	name := workbench.ProjectFor(base.Name, agent)

	if _, err := os.Stat(dir); err == nil {
		fmt.Fprintf(os.Stderr, "commandem: %s already exists; `commandem workbench ls` to inspect it.\n", dir)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := workbench.Create(repo, dir, branch); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Register the worktree as its OWN project. This is the point of the
	// exercise: the agent lock keys on working_dir, so a distinct entry is
	// what gives this agent a slot of its own. It is written directly rather
	// than via `commandem add`, which reads the in-repo manifest name and
	// would REPOINT the base project's entry at the worktree.
	//
	// Checks and commands are deliberately blank: the base project already
	// owns them, and duplicating them would double every check and alert.
	if _, err := registry.Register(registry.ProjectConfig{
		Name:       name,
		WorkingDir: dir,
		IconEmoji:  "🔧",
		Agent:      agent,
		Tags:       []string{workbench.Tag},
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: worktree created but registration failed: %v\n", err)
		return 1
	}
	cache.Invalidate()

	fmt.Printf("commandem: workbench %q ready.\n", name)
	fmt.Printf("  dir     %s\n", dir)
	fmt.Printf("  branch  %s\n", branch)
	fmt.Println("  Its own lock key, index and working files, so it cannot")
	fmt.Println("  contend with the main checkout or split a pre-commit stash.")
	fmt.Printf("  Land it often: commandem workbench land %s\n", agent)
	return 0
}

func workbenchLand(base *registry.ProjectConfig, agent string, push bool) int {
	repo := base.WorkingDir
	st, code := workbenchState(repo, agent)
	if st == nil {
		return code
	}
	primary, err := workbench.PrimaryDir(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	act, err := workbench.DecideLand(*st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if act.NoOp {
		fmt.Printf("commandem: %s is already in sync with %s; nothing to land.\n", st.Branch, st.Trunk)
		return 0
	}
	landed, mergeOutput, err := workbench.Land(*st, primary, act)
	if err != nil {
		if strings.TrimSpace(mergeOutput) != "" {
			fmt.Println(strings.TrimSpace(mergeOutput))
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if landed == 0 {
		fmt.Printf("commandem: %s caught up to %s (nothing of its own to land).\n", st.Branch, st.Trunk)
		return 0
	}
	fmt.Printf("commandem: landed %d commit(s) from %s onto %s; divergence is back to zero.\n",
		landed, st.Branch, st.Trunk)
	// Relay whatever the ff-merge (and, in the primary checkout, its
	// post-merge -> post-commit installer) printed to stdout. Previously
	// discarded entirely (internal/workbench/git.go), so "make install
	// FAILED" reached the user only via an osascript notification -- see
	// the Land doc comment.
	if trimmed := strings.TrimSpace(mergeOutput); trimmed != "" {
		fmt.Println(trimmed)
	}
	if push {
		if err := workbench.Push(primary, st.Trunk); err != nil {
			// The land SUCCEEDED; only publishing failed. Say so precisely so
			// nobody re-lands work that is already on local trunk.
			fmt.Fprintf(os.Stderr, "commandem: landed locally, but push failed: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: pushed %s.\n", st.Trunk)
	}
	return 0
}

func workbenchRemove(base *registry.ProjectConfig, agent string, force bool) int {
	repo := base.WorkingDir
	st, code := workbenchState(repo, agent)
	if st == nil {
		return code
	}
	if err := workbench.DecideRemove(*st, force); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := workbench.Remove(repo, st.Dir, st.Branch, force); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	name := workbench.ProjectFor(base.Name, agent)
	if _, err := registry.Remove(name); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: worktree removed but registry entry %q remains: %v\n", name, err)
		return 1
	}
	cache.Invalidate()
	fmt.Printf("commandem: removed workbench %q (%s).\n", name, st.Branch)
	return 0
}

// workbenchState finds one agent's workbench, or explains that it doesn't exist.
func workbenchState(repo, agent string) (*workbench.State, int) {
	b, err := workbench.Lookup(repo, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	if b != nil {
		return b, 0
	}
	fmt.Fprintf(os.Stderr, "commandem: no workbench for %q; create it with `commandem workbench new %s`.\n", agent, agent)
	return nil, 1
}
