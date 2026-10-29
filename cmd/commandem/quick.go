package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/polarisignore"
	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/suggest"
)

// cmdQuick is the composer's QUICK ACTIONS data source (owner request
// 2026-10-29: "the actions menu seems like a dud so far ... frequent and
// useful messages, user scripts, stuff like that ... down here in the chat
// input area"). Route, never rebuild: every section below is a thin read
// over an existing subsystem -- see internal/quick's package doc for the
// full list. The default (no --render/--run/--save) mode lists all four
// sections as one `{"quick": {...}}` JSON object (or a terse human list).
func cmdQuick(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	renderName, _ := cmd.Flags().GetString("render")
	input, _ := cmd.Flags().GetString("input")
	runID, _ := cmd.Flags().GetString("run")
	saveName, _ := cmd.Flags().GetString("save")
	yes, _ := cmd.Flags().GetBool("yes")
	timeout, _ := cmd.Flags().GetDuration("timeout")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem quick <project>` needs a project.")
		return 2
	}
	pattern := args[0]

	actions := 0
	for _, a := range []string{renderName, runID, saveName} {
		if a != "" {
			actions++
		}
	}
	if actions > 1 {
		fmt.Fprintln(os.Stderr, "commandem: use only one of --render, --run, or --save at a time.")
		return 2
	}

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

	switch {
	case saveName != "":
		return quickSave(cfg, saveName, jsonOut)
	case renderName != "":
		return quickRender(cfg, renderName, input, jsonOut)
	case runID != "":
		return quickRun(cfg, runID, yes, timeout, jsonOut)
	default:
		return quickList(cfg, jsonOut)
	}
}

// quickFrequentLimit/quickSavedLimit/quickContextPreviewBytes bound each
// section so the menu stays a MENU (a handful of items), not a dump.
const (
	quickFrequentLimit     = 6
	quickSavedLimit        = 10
	quickSavedBuiltinCap   = 4
	quickContextPreviewCap = 4096
)

// quickList assembles the full four-section payload.
func quickList(cfg *registry.ProjectConfig, jsonOut bool) int {
	q := quick.Quick{
		Project:  cfg.Name,
		Frequent: quickBuildFrequent(cfg, quickFrequentLimit),
		Saved:    quickBuildSaved(),
		Scripts:  quickBuildScripts(cfg, listPlugins()),
		Context:  quickBuildContext(cfg),
	}
	if jsonOut {
		return emitJSON(map[string]any{"quick": q})
	}
	printQuickHuman(q)
	return 0
}

func printQuickHuman(q quick.Quick) {
	fmt.Printf("%s - quick actions:\n", q.Project)
	printQuickSection("Frequent", q.Frequent.Status, q.Frequent.Reason, len(q.Frequent.Items), func() {
		for _, it := range q.Frequent.Items {
			fmt.Printf("    - %s\n", it.Text)
		}
	})
	printQuickSection("Saved", q.Saved.Status, q.Saved.Reason, len(q.Saved.Items), func() {
		for _, it := range q.Saved.Items {
			fmt.Printf("    - %s\n", it.Name)
		}
	})
	printQuickSection("Scripts", q.Scripts.Status, q.Scripts.Reason, len(q.Scripts.Items), func() {
		for _, it := range q.Scripts.Items {
			fmt.Printf("    - %s (%s)\n", it.ID, it.Kind)
		}
	})
	printQuickSection("Context", q.Context.Status, q.Context.Reason, len(q.Context.Items), func() {
		for _, it := range q.Context.Items {
			fmt.Printf("    - %s\n", it.Label)
		}
	})
}

func printQuickSection(label string, status quick.Status, reason string, n int, printItems func()) {
	switch status {
	case quick.StatusOK:
		fmt.Printf("  %s (%d):\n", label, n)
		printItems()
	case quick.StatusEmpty:
		fmt.Printf("  %s: empty (%s)\n", label, reason)
	default:
		fmt.Printf("  %s: unavailable (%s)\n", label, reason)
	}
}

// quickBuildFrequent surfaces the top N of the user's own frequent/relevant
// past messages for this project -- internal/suggest's retrieval ranking
// over harvested prior prompts. Free: no --generate, no model call, no
// embedding (so the composer's lazy-load has no network/subprocess cost).
func quickBuildFrequent(cfg *registry.ProjectConfig, limit int) quick.FrequentSection {
	ignorePatterns, err := polarisignore.Load(cfg.WorkingDir)
	if err != nil {
		return quick.FrequentSection{Section: quick.Unavailable(err.Error()), Items: []quick.FrequentItem{}}
	}
	inventory := gatherConversationInventory(cfg.WorkingDir, 40, 200)
	if len(inventory) == 0 {
		return quick.FrequentSection{Section: quick.Empty("no tracked chat sessions yet"), Items: []quick.FrequentItem{}}
	}
	prompts := suggest.HarvestPrompts(inventory, ignorePatterns)
	if len(prompts) == 0 {
		return quick.FrequentSection{Section: quick.Empty("no reusable prior prompts yet"), Items: []quick.FrequentItem{}}
	}
	sugs := suggest.Retrieve(prompts, "", limit, nil, loadAcceptFeedback())
	if len(sugs) == 0 {
		return quick.FrequentSection{Section: quick.Empty("no reusable prior prompts yet"), Items: []quick.FrequentItem{}}
	}
	items := make([]quick.FrequentItem, 0, len(sugs))
	for _, s := range sugs {
		items = append(items, quick.FrequentItem{Text: s.Text, Reason: s.Reason, Score: s.Score})
	}
	return quick.FrequentSection{Section: quick.OK(), Items: items}
}

// quickBuildSaved lists saved prompt templates: user recipes first (every
// recipe you've authored or installed), then a few builtins. Starter
// blueprints (site-/app-/research-/workspace-, recipe.CategoryStarter) are
// excluded -- those scaffold a NEW project, not a chat message for an
// existing one.
func quickBuildSaved() quick.SavedSection {
	recipes, err := recipe.Load()
	if err != nil {
		return quick.SavedSection{Section: quick.Unavailable(err.Error()), Items: []quick.SavedItem{}}
	}
	var user, builtin []recipe.Recipe
	for _, r := range recipes {
		if r.Category != recipe.CategoryAnalysis {
			continue
		}
		if r.Builtin {
			builtin = append(builtin, r)
		} else {
			user = append(user, r)
		}
	}
	var items []quick.SavedItem
	for _, r := range user {
		if len(items) >= quickSavedLimit {
			break
		}
		items = append(items, quickSavedItem(r))
	}
	bcount := 0
	for _, r := range builtin {
		if len(items) >= quickSavedLimit || bcount >= quickSavedBuiltinCap {
			break
		}
		items = append(items, quickSavedItem(r))
		bcount++
	}
	if len(items) == 0 {
		return quick.SavedSection{Section: quick.Empty("no saved quick messages yet (see `commandem quick <project> --save <name>`)"), Items: []quick.SavedItem{}}
	}
	return quick.SavedSection{Section: quick.OK(), Items: items}
}

func quickSavedItem(r recipe.Recipe) quick.SavedItem {
	return quick.SavedItem{
		Name: r.Name, Title: r.Title, Description: r.Description,
		Builtin: r.Builtin, NeedsInput: quick.NeedsInput(r.Template),
	}
}

// quickBuildScripts lists runnable scripts from three sources: the
// project's own manifest commands (check/run/deploy), installed plugins
// (each re-invoked as `commandem <name>`, so it keeps every plugin
// install-time rail), and the project's own additive `[[script]]` manifest
// table. Scripts is read FRESH from the in-repo manifest when one exists,
// so an edited [[script]] table shows up without re-running `commandem add`
// -- the registry's own command fields (check/run/deploy) are used as
// given, since those are the ones `commandem add` already keeps synced.
func quickBuildScripts(cfg *registry.ProjectConfig, pluginNames []string) quick.ScriptsSection {
	var items []quick.ScriptItem
	seen := map[string]bool{}
	add := func(it quick.ScriptItem) {
		if it.ID == "" || seen[it.ID] {
			return
		}
		seen[it.ID] = true
		items = append(items, it)
	}

	if cmd := strings.TrimSpace(cfg.CheckCommand); cmd != "" {
		add(quick.ScriptItem{ID: "check", Name: "check", Kind: quick.ScriptKindManifest,
			Command: cmd, Description: "Run this project's check_command."})
	}
	if cmd := strings.TrimSpace(cfg.RunCommand); cmd != "" {
		add(quick.ScriptItem{ID: "run", Name: "run", Kind: quick.ScriptKindManifest,
			Command: cmd, Description: "Start this project's run_command."})
	}
	if cmd := strings.TrimSpace(cfg.DeployCommand); cmd != "" {
		add(quick.ScriptItem{ID: "deploy", Name: "deploy", Kind: quick.ScriptKindManifest,
			Command: cmd, Description: "Run this project's deploy_command (outward-facing; needs --yes).", Outward: true})
	}

	declared := cfg.Scripts
	if fresh, ferr := registry.LoadManifest(cfg.WorkingDir); ferr == nil {
		declared = fresh.Scripts
	}
	for _, s := range declared {
		name := strings.TrimSpace(s.Name)
		command := strings.TrimSpace(s.Command)
		if name == "" || command == "" {
			continue
		}
		add(quick.ScriptItem{ID: "script:" + name, Name: name, Kind: quick.ScriptKindDeclared,
			Command: command, Description: s.Description})
	}

	for _, name := range pluginNames {
		add(quick.ScriptItem{ID: "plugin:" + name, Name: name, Kind: quick.ScriptKindPlugin,
			Command:     fmt.Sprintf("%s %s", shellQuote(selfPath()), name),
			Description: "Run the installed commandem-" + name + " plugin."})
	}

	if len(items) == 0 {
		return quick.ScriptsSection{Section: quick.Empty("no check/run/deploy commands, [[script]] entries, or plugins declared"), Items: []quick.ScriptItem{}}
	}
	return quick.ScriptsSection{Section: quick.OK(), Items: items}
}

// shellQuote wraps a path for safe inclusion in a `sh -c` command -- a
// single-quoted literal, with any embedded single quote escaped. Used only
// for the plugin script's displayed/executed command (selfPath(), a path on
// disk -- never caller-chosen text).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// quickBuildContext lists insertable context snippets: the uncommitted
// diff, `git status`, and the project's last known failing checks (read
// from the existing check-state store, never re-run live -- the composer
// must never pay a check_command's cost just to open a menu). Reuses
// internal/recipe's own {{diff}}/{{status}} placeholder rendering (never a
// second renderer) and redacts everything before it leaves this process.
func quickBuildContext(cfg *registry.ProjectConfig) quick.ContextSection {
	if fi, serr := os.Stat(cfg.WorkingDir); serr != nil || !fi.IsDir() {
		return quick.ContextSection{Section: quick.Unavailable("project working_dir not found"), Items: []quick.ContextItem{}}
	}

	var items []quick.ContextItem
	addSnippet := func(key, label, raw string) {
		if strings.TrimSpace(raw) == "" {
			return
		}
		preview, origBytes, truncated := quick.RedactedPreview(raw, quickContextPreviewCap)
		items = append(items, quick.ContextItem{Key: key, Label: label, Preview: preview, Bytes: origBytes, Truncated: truncated})
	}

	addSnippet("diff", "Uncommitted diff", recipe.Render("{{diff}}", recipe.Vars{CWD: cfg.WorkingDir, GitFilter: quickGitFilter}))
	addSnippet("status", "git status", recipe.Render("{{status}}", recipe.Vars{CWD: cfg.WorkingDir, GitFilter: quickGitFilter}))

	if store, serr := checks.LoadStore(); serr == nil {
		if report := store.Get(cfg.Name); report != nil {
			var failing []string
			for _, r := range report.Results {
				if r.OK {
					continue
				}
				line := r.Name
				if r.Msg != "" {
					line += ": " + r.Msg
				}
				failing = append(failing, line)
			}
			addSnippet("failing_checks", "Failing checks", strings.Join(failing, "\n"))
		}
	}

	if len(items) == 0 {
		return quick.ContextSection{Section: quick.Empty("no uncommitted changes, git status, or failing checks right now"), Items: []quick.ContextItem{}}
	}
	return quick.ContextSection{Section: quick.OK(), Items: items}
}

// quickGitFilter redacts likely secrets out of a git-derived recipe
// variable before it reaches a context snippet. Unlike the MCP surface's
// mcpPromptGitFilter, this is a human-facing composer draft, not untrusted
// data handed to an external agent, so no envelope framing is needed --
// just the redaction.
func quickGitFilter(_, val string) string {
	if val == "" {
		return ""
	}
	return secrets.Apply(val)
}

// quickInputSentinel is a render-time marker substituted for {{input}} so
// quickRender can locate exactly where the placeholder landed in the
// rendered output (to report input_range for the composer's cursor
// placement) without writing a second template parser -- it still goes
// through internal/recipe.Render exactly once. Chosen to be vanishingly
// unlikely to appear in real template text.
const quickInputSentinel = "⟦QUICK_INPUT_PLACEHOLDER⟧"

// quickRender renders a saved template with project context (and, when
// given, the caller's --input text), reporting the exact byte range the
// {{input}} placeholder occupies in the rendered output so the composer can
// seed its cursor/selection there instead of just appending blindly.
func quickRender(cfg *registry.ProjectConfig, name, input string, jsonOut bool) int {
	r, err := recipe.Get(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	raw := recipe.Render(r.Template, recipe.Vars{
		Project: cfg.Name, CWD: cfg.WorkingDir, Input: quickInputSentinel, GitFilter: quickGitFilter,
	})
	final := raw
	needsInput := false
	var start, end int
	if idx := strings.Index(raw, quickInputSentinel); idx >= 0 {
		needsInput = true
		final = raw[:idx] + input + raw[idx+len(quickInputSentinel):]
		start, end = idx, idx+len(input)
	}

	if jsonOut {
		payload := map[string]any{
			"project": cfg.Name, "name": name, "rendered": final, "needs_input": needsInput,
		}
		if needsInput {
			payload["input_range"] = map[string]int{"start": start, "end": end}
		}
		return emitJSON(payload)
	}
	fmt.Print(final)
	if !strings.HasSuffix(final, "\n") {
		fmt.Println()
	}
	return 0
}

// quickRun executes exactly one DECLARED script (resolved by id against the
// SAME scripts list `quick --json` reports) -- never a free-form command.
// The unattended-agent-run / plugin-invocation refusal is enforced at
// dispatch time (agentSelfGate/pluginFleetGate in plugin.go), the same gate
// `exec` uses; this function only enforces the outward-facing (deploy)
// confirmation and the bounded timeout.
func quickRun(cfg *registry.ProjectConfig, id string, yes bool, timeout time.Duration, jsonOut bool) int {
	sec := quickBuildScripts(cfg, listPlugins())
	var target *quick.ScriptItem
	for i := range sec.Items {
		if sec.Items[i].ID == id {
			target = &sec.Items[i]
			break
		}
	}
	if target == nil {
		fmt.Fprintf(os.Stderr, "commandem: no declared script %q for %s (see `commandem quick %s --json` for valid ids).\n", id, cfg.Name, cfg.Name)
		return 1
	}
	if target.Outward && !yes {
		fmt.Fprintf(os.Stderr, "commandem: %q is outward-facing (deploy_command); pass --yes to run it.\n", id)
		return 1
	}
	if timeout <= 0 {
		timeout = quick.DefaultScriptTimeout
	}
	if timeout > 10*time.Minute {
		timeout = 10 * time.Minute
	}

	res := quick.RunScript(context.Background(), cfg.WorkingDir, target.Command, timeout)
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "id": id, "result": res})
	}
	if res.Output != "" {
		fmt.Print(res.Output)
		if !strings.HasSuffix(res.Output, "\n") {
			fmt.Println()
		}
	}
	if res.Error != "" {
		fmt.Fprintf(os.Stderr, "commandem: %s\n", res.Error)
		return 1
	}
	return res.ExitCode
}

// quickSave records stdin as a new saved quick message, through the same
// user-recipe-dir path `recipe add` uses (recipe.Save), so a saved quick
// message and a `recipe add`-authored one are the same underlying object
// and show up in both `recipe ls` and the saved section above.
func quickSave(cfg *registry.ProjectConfig, name string, jsonOut bool) int {
	b, err := io.ReadAll(io.LimitReader(os.Stdin, 64*1024))
	if err != nil || strings.TrimSpace(string(b)) == "" {
		fmt.Fprintln(os.Stderr, "commandem: `--save <name>` reads the template from stdin; pipe one in.")
		return 2
	}
	if err := recipe.Save(name, "", string(b)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "saved": name})
	}
	fmt.Printf("commandem: saved quick message %q. `commandem quick %s --render %s` to use it.\n", name, cfg.Name, name)
	return 0
}
