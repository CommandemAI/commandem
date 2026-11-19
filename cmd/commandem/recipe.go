package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// cmdRecipe is commandem's reusable prompt library (a registry-noun verb, so it
// uses positional subcommands like `tag`/`group`):
//
//	recipe ls                      list recipes (builtin + yours)
//	recipe show <name> [version]   print the raw template (a specific immutable
//	                               version snapshot when <version> is given)
//	recipe versions <name>         list a recipe's recorded immutable versions
//	recipe run <name> <project>    render it with project context -> stdout
//	recipe add <name> [--text|--file|-]   save a recipe of your own
//	recipe rm <name>               remove one of yours
//	recipe export --json           dump the shipped library as a versioned
//	                               PRF bundle (gallery index / share file)
//	recipe import <file>           install a PRF bundle (.json) or a single
//	                               recipe (.md); --force to overwrite
//
// `run` output is plain text by design: pipe it into the agent
// (`commandem ask <p> "$(commandem recipe run review-diff <p>)"`), into chat, or
// the clipboard. Templates use {{project}} {{cwd}} {{input}} and the
// lazily-computed git vars {{diff}} {{staged}} {{status}} {{files}}, plus any
// `--var key=value`.
func cmdRecipe(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		args = []string{"ls"}
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls", "list":
		return recipeList(jsonOut)
	case "show":
		return recipeShow(rest, jsonOut)
	case "versions":
		return recipeVersions(rest, jsonOut)
	case "run":
		return recipeRun(cmd, rest)
	case "add", "new":
		return recipeAdd(cmd, rest)
	case "rm", "remove", "delete":
		return recipeRemove(rest)
	case "export":
		return recipeExport()
	case "import":
		return recipeImport(cmd, rest)
	case "publish":
		return recipePublish(cmd, rest)
	case "search":
		return recipeSearch(cmd, rest)
	case "install":
		return recipeInstall(cmd, rest)
	case "link":
		return cmdInstallLink(cmd, "recipe", rest)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown recipe subcommand %q (ls|show|versions|run|add|rm|export|import|search|install|link|publish).\n", sub)
		return 2
	}
}

// recipeExport emits the shipped (builtin) recipe library as a Commandem Recipe
// Format bundle (the versioned, self-identifying interchange format -- see
// docs/recipe-format.md). It is the data contract the public searchable gallery
// consumes AND the export half of the export/import round-trip. Builtin only on
// purpose: it publishes the canonical corpus, never a user's private local
// recipes. Regenerate the gallery index with `make recipes-index`.
func recipeExport() int {
	recipes, err := recipe.LoadBuiltin()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return emitJSON(recipe.NewBundle(recipes))
}

// recipeImport reads a PRF bundle (.json) or a single recipe file (.md) and
// installs each into your user recipe dir, so recipes shared as a file
// round-trip back losslessly. Existing recipes are skipped unless --force.
func recipeImport(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe import <file.json|file.md>` needs a bundle or a recipe file.")
		return 2
	}
	path := args[0]
	force, _ := cmd.Flags().GetBool("force")
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: reading %s: %v\n", path, err)
		return 1
	}

	var incoming []recipe.Recipe
	if strings.HasSuffix(strings.ToLower(path), ".md") {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		incoming = []recipe.Recipe{recipe.ParseFile(name, string(data))}
	} else {
		bundle, berr := recipe.ParseBundle(data)
		if berr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", berr)
			return 1
		}
		for _, rec := range bundle.Recipes {
			incoming = append(incoming, rec.ToRecipe())
		}
	}

	var wrote, skipped int
	for _, r := range incoming {
		ok, err := recipe.Install(r, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", r.Name, err)
			continue
		}
		if ok {
			wrote++
		} else {
			skipped++
		}
	}
	note := ""
	if skipped > 0 {
		note = fmt.Sprintf(" (%d already present; --force to overwrite)", skipped)
	}
	fmt.Printf("commandem: imported %d recipe(s)%s.\n", wrote, note)
	return 0
}

func recipeList(jsonOut bool) int {
	recipes, err := recipe.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"recipes": recipes})
	}
	if len(recipes) == 0 {
		fmt.Println("No recipes. (This shouldn't happen -- builtins are bundled.)")
		return 0
	}
	// Grouped: analysis recipes first (the everyday set), starters second.
	// Load() already sorts by name, so each group stays alphabetical.
	var analysis, starters []recipe.Recipe
	for _, r := range recipes {
		if r.Category == recipe.CategoryStarter {
			starters = append(starters, r)
		} else {
			analysis = append(analysis, r)
		}
	}
	printGroup := func(header string, group []recipe.Recipe) {
		if len(group) == 0 {
			return
		}
		fmt.Println(header)
		for _, r := range group {
			origin := "builtin"
			if !r.Builtin {
				origin = "yours  "
			}
			fmt.Printf("  %-16s  %s  %s\n", r.Name, origin, r.Description)
		}
	}
	printGroup("Analysis (run against an existing project)", analysis)
	if len(analysis) > 0 && len(starters) > 0 {
		fmt.Println()
	}
	printGroup("Starters (build a new project type)", starters)
	return 0
}

// recipeShow prints a recipe's template. `recipe show <name>` shows the current
// version; `recipe show <name> <version>` retrieves a specific IMMUTABLE version
// snapshot (verified against its recorded hash).
func recipeShow(args []string, jsonOut bool) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe show <name> [version]` needs a recipe name (and an optional version).")
		return 2
	}
	var r recipe.Recipe
	var err error
	if len(args) == 2 {
		r, err = recipe.GetVersion(args[0], args[1])
	} else {
		r, err = recipe.Get(args[0])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"recipe": r})
	}
	fmt.Print(r.Template)
	return 0
}

// recipeVersions lists a recipe's recorded immutable versions (newest first).
func recipeVersions(args []string, jsonOut bool) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe versions <name>` needs a recipe name.")
		return 2
	}
	name := args[0]
	vs, err := recipe.Versions(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"name": name, "versions": vs})
	}
	if len(vs) == 0 {
		fmt.Printf("commandem: no recorded versions for recipe %q. (Versions are recorded when a recipe carrying a `version` frontmatter field is imported/installed.)\n", name)
		return 0
	}
	fmt.Printf("Immutable versions of %q (newest first):\n", name)
	for _, v := range vs {
		fmt.Printf("  %-12s  %s\n", v.Version, v.Hash[:12])
	}
	return 0
}

func recipeRun(cmd *cobra.Command, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe run <name> <project> [input...]` needs a recipe and a project.")
		return 2
	}
	name := args[0]

	r, err := recipe.Get(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	custom := map[string]string{}
	pairs, _ := cmd.Flags().GetStringArray("var")
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: --var %q must be key=value.\n", p)
			return 2
		}
		custom[strings.TrimSpace(k)] = v
	}

	// FLEET-BROADCAST mode: `recipe run <name> --all|--group|--tag [input...]`
	// renders the recipe with EACH project's own context and dispatches it as
	// an isolated autopilot run across the set, through the same guarded fan-out
	// as `orchestrate --all` (worktree isolation, denylist floor, kill,
	// receipts, dry-run-by-default). No `<project>` positional in this mode --
	// everything after the name is the {{input}}.
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	theater, _ := cmd.Flags().GetString("theater")
	projectsCSV, _ := cmd.Flags().GetString("projects")
	explicitProjects := splitProjectsList(projectsCSV)
	if all || group != "" || tag != "" || theater != "" || len(explicitProjects) > 0 {
		input := strings.TrimSpace(strings.Join(args[1:], " "))
		return recipeBroadcast(cmd, r, all, group, tag, theater, explicitProjects, input, custom)
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe run <name> <project> [input...]` needs a project (or --all/--group/--tag/--theater to broadcast).")
		return 2
	}
	pattern := args[1]
	input := strings.TrimSpace(strings.Join(args[2:], " "))

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	out := recipe.Render(r.Template, recipe.Vars{
		Project: cfg.Name, CWD: cfg.WorkingDir, Input: input, Custom: custom,
	})
	fmt.Print(out)
	if !strings.HasSuffix(out, "\n") {
		fmt.Println()
	}
	return 0
}

// recipeBroadcast renders a recipe per project and dispatches it across the
// selected set through the shared guarded fan-out. It is the recipe library
// meeting the fleet: the SAME `orchestrateAcross` machinery `orchestrate --all`
// uses, so every guardrail is inherited unchanged (dry-run by default,
// confirm-once, worktree isolation, the RiskyToolDenylist floor, `commandem
// kill`, per-run turn/budget caps, a receipt per project). The only difference
// from a verbatim broadcast is `taskFor`, which renders each project's task
// with its OWN {{project}}/{{cwd}} context.
func recipeBroadcast(cmd *cobra.Command, r recipe.Recipe, all bool, group, tag, theater string, explicitProjects []string, input string, custom map[string]string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	fanout, _ := cmd.Flags().GetInt("fanout")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	model, _ := cmd.Flags().GetString("model")
	agentName, _ := cmd.Flags().GetString("agent")
	effort, _ := cmd.Flags().GetString("effort")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	allowWeb, _ := cmd.Flags().GetBool("allow-web")
	allow, _ := cmd.Flags().GetStringArray("allow")
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")
	swarmName, _ := cmd.Flags().GetString("name")
	swarmIDFlag, _ := cmd.Flags().GetString("swarm-id")

	taskFor := func(p registry.ProjectConfig) string {
		return recipe.Render(r.Template, recipe.Vars{
			Project: p.Name, CWD: p.WorkingDir, Input: input, Custom: custom,
		})
	}

	return orchestrateAcross(orchestrateAcrossOpts{
		all: all, group: group, tag: tag, theater: theater, projects: explicitProjects,
		fanout: fanout, execute: execute,
		maxTurns: maxTurns, maxBudget: maxBudget, budgetExplicit: cmd.Flags().Changed("max-budget-usd"),
		agent: agentName, model: model, effort: effort, verifyCmd: verifyCmd,
		allowWeb: allowWeb, allow: allow,
		yes: yes, force: force, jsonOut: jsonOut,
		taskFor: taskFor, label: "recipe: " + r.Name,
		kind: "recipe", branchTag: "rcp",
		swarm: newSwarmSpec(swarm.OriginRecipe, swarmName, swarmIDFlag, "recipe: "+r.Name),
	})
}

func recipeAdd(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe add <name>` needs a name (template from --text, --file, or stdin).")
		return 2
	}
	name := args[0]
	desc, _ := cmd.Flags().GetString("desc")
	text, _ := cmd.Flags().GetString("text")
	file, _ := cmd.Flags().GetString("file")

	var body string
	switch {
	case text != "":
		body = text
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading %s: %v\n", file, err)
			return 1
		}
		body = string(b)
	default:
		b, err := io.ReadAll(os.Stdin)
		if err != nil || len(strings.TrimSpace(string(b))) == 0 {
			fmt.Fprintln(os.Stderr, "commandem: provide the template via --text, --file, or stdin.")
			return 2
		}
		body = string(b)
	}

	if err := recipe.Save(name, desc, body); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: saved recipe %q. `commandem recipe run %s <project>` to use it.\n", name, name)
	return 0
}

func recipeRemove(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `recipe rm <name>` needs a name.")
		return 2
	}
	if err := recipe.Remove(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: removed recipe %q.\n", args[0])
	return 0
}
