package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/autopilot"
	"github.com/example-org/private-repo/internal/orchestrate"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/worktree"
)

// maxFanout is the hard ceiling on concurrent sub-agents -- the line between a
// deliberate, bounded fan-out and an always-on swarm (which polaris does not
// do). Even with --fanout above this, the orchestrator caps here.
const maxFanout = 6

// cmdOrchestrate is polaris's DELIBERATE, BOUNDED parallel fan-out: when a goal
// genuinely splits into independent sub-tasks, run them concurrently instead of
// serially. Each sub-task is an ordinary autopilot run in its OWN throwaway git
// worktree, so parallel agents never touch each other's files or your live tree,
// and every autopilot guardrail holds (RiskyToolDenylist floor, per-run
// turn/budget caps, `polaris kill`, receipts). It is one-shot and user-invoked
// -- NOT a daemon, NOT a persistent swarm. Dry-run by default; --execute runs it
// after a single confirmation.
func cmdOrchestrate(cmd *cobra.Command, args []string) int {
	taskList, _ := cmd.Flags().GetStringArray("task")
	fanout, _ := cmd.Flags().GetInt("fanout")
	execute, _ := cmd.Flags().GetBool("execute")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	allowWeb, _ := cmd.Flags().GetBool("allow-web")
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")

	// Cross-project mode: broadcast ONE --goal to a selected set of projects
	// (--all/--group/--tag), each an isolated autopilot run in its own worktree.
	// The competitive "agents across projects" capability with every guardrail
	// kept (bounded fan-out, confirm-once, kill-switch, review-the-branches).
	goal, _ := cmd.Flags().GetString("goal")
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	if all || group != "" || tag != "" || goal != "" {
		return orchestrateAcross(orchestrateAcrossOpts{
			all: all, group: group, tag: tag, goal: goal,
			fanout: fanout, execute: execute, maxTurns: maxTurns, maxBudget: maxBudget,
			model: model, effort: effort, verifyCmd: verifyCmd, allowWeb: allowWeb,
			yes: yes, force: force, jsonOut: jsonOut,
		})
	}

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris orchestrate [flags] <pattern> --task \"...\" --task \"...\"  (or `--goal \"...\" --all/--group/--tag` to broadcast across projects)")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}

	// Collect sub-tasks: --task entries plus any trailing positional goal split
	// would be ambiguous, so sub-tasks come ONLY from --task (explicit + clear).
	var subtasks []orchestrate.SubTask
	for i, t := range taskList {
		if s := strings.TrimSpace(t); s != "" {
			subtasks = append(subtasks, orchestrate.SubTask{ID: i + 1, Task: s})
		}
	}
	if len(subtasks) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: orchestrate needs at least 2 `--task` entries (for one task, use `polaris autopilot`).")
		return 2
	}
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanout {
		fmt.Printf("polaris: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanout)
		fanout = maxFanout
	}

	// Plan view (always shown; this IS the dry-run output).
	fmt.Printf("polaris: orchestrate on %s -- %d sub-tasks, up to %d concurrent, each isolated in its own worktree:\n",
		cfg.Name, len(subtasks), fanout)
	for _, st := range subtasks {
		fmt.Printf("  %d. %s\n", st.ID, st.Task)
	}
	caps := fmt.Sprintf("each sub-task: max %d turns", maxTurns)
	if maxBudget > 0 {
		caps += fmt.Sprintf(", $%.2f", maxBudget)
	}
	if verifyCmd != "" {
		caps += fmt.Sprintf(", verify(%s)", verifyCmd)
	}
	fmt.Printf("  caps: %s; stops on AUTOPILOT_DONE or `polaris kill`.\n", caps)

	if !execute {
		fmt.Println("\npolaris: dry run. Re-run with --execute to fan out (worktree-isolated, denylist floor).")
		return 0
	}

	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr,
			"polaris: a stop sentinel is set (`polaris kill`); clear it with `polaris kill --clear` first.")
		return 1
	}

	if !yes {
		fmt.Printf("\npolaris: this runs %d UNATTENDED claude agents (up to %d at once), auto-approving every\n", len(subtasks), fanout)
		fmt.Println("  tool (bypassPermissions) under the egress denylist floor. Each runs in an isolated")
		fmt.Println("  worktree branch you review afterward. It spends Claude quota across many turns.")
		if allowWeb {
			fmt.Println("  WEB ACCESS ENABLED (--allow-web): agents MAY fetch the web (can also send data out).")
		}
		fmt.Print("Proceed? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("polaris: aborted.")
			return 0
		}
	}
	if allowWeb {
		fmt.Println("polaris: --allow-web ACTIVE: web fetch is enabled for every sub-task this run.")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	memLimit := resolveMemLimit(cfg)
	var wtMu sync.Mutex // serialize git worktree creation (avoid index.lock races)
	uniq := time.Now().Format("20060102-150405")

	runOne := func(ctx context.Context, st orchestrate.SubTask) orchestrate.SubResult {
		wtMu.Lock()
		w, err := worktree.Create(cfg.WorkingDir, fmt.Sprintf("orch-%s-%d", cfg.Name, st.ID), uniq+"-"+strconv.Itoa(st.ID))
		wtMu.Unlock()
		if err != nil {
			return orchestrate.SubResult{Reason: "error", Err: err.Error()}
		}

		turn := func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
			return agents.RunTurn(ctx, w.Dir, task, "bypassPermissions", model, effort, resumeID, memLimit, allowWeb)
		}
		hooks := autopilot.Hooks{ShouldStop: agents.StopRequested}
		if verifyCmd != "" {
			hooks.Verify = func() (bool, string) {
				c := exec.CommandContext(ctx, "sh", "-c", verifyCmd)
				c.Dir = w.Dir
				out, verr := c.CombinedOutput()
				return verr == nil, string(out)
			}
		}
		out := autopilot.Run(ctx, autopilot.Config{
			Goal: st.Task, MaxTurns: maxTurns, MaxBudgetUSD: maxBudget,
		}, turn, hooks)

		branch, stat, note := commitWorktreeQuiet(w)
		res := orchestrate.SubResult{
			Reason: out.Reason, Turns: out.Turns, CostUSD: out.CostUSD,
			Branch: branch, DiffStat: stat, Note: note,
		}
		if out.Reason == "error" && out.Err != nil {
			res.Err = out.Err.Error()
		}
		return res
	}

	fmt.Printf("\npolaris: orchestrating %d sub-tasks (fan-out %d)...\n", len(subtasks), fanout)
	var logMu sync.Mutex // serialize concurrent progress lines from the workers
	results := orchestrate.Run(ctx, orchestrate.Config{Fanout: fanout}, subtasks, runOne, orchestrate.Hooks{
		Log: func(msg string) {
			logMu.Lock()
			defer logMu.Unlock()
			fmt.Printf("polaris: orchestrate: %s\n", msg)
		},
		ShouldStop: agents.StopRequested,
	})

	// Summary + per-sub-task receipts (written serially here, not from the
	// worker goroutines, so the receipt log can't interleave).
	var totalCost float64
	for _, r := range results {
		totalCost += r.CostUSD
		if rerr := agents.AppendReceipt(agents.Receipt{
			Project: cfg.Name, Task: r.Task, Kind: "orchestrate", Model: model,
			Reason: r.Reason, Turns: r.Turns, CostUSD: r.CostUSD, Branch: r.Branch, DiffStat: r.DiffStat,
		}); rerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: warning: receipt not saved for %s (%v)\n", r.Task, rerr)
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name, "fanout": fanout, "total_cost_usd": totalCost, "results": results,
		})
	}

	fmt.Printf("\npolaris: orchestration complete -- %d sub-tasks, ~$%.2f total.\n", len(results), totalCost)
	for _, r := range results {
		status := orchestrateStatus(r)
		fmt.Printf("  %d. %-50s %s\n", r.ID, truncTask(r.Task, 50), status)
		if r.Branch != "" {
			fmt.Printf("       branch %s (%s)\n", r.Branch, r.DiffStat)
		}
		if r.Note != "" {
			fmt.Printf("       note: %s\n", r.Note)
		}
	}
	fmt.Printf("\npolaris: review the branches, then merge the ones you want (git -C %s merge <branch>).\n", cfg.WorkingDir)
	return 0
}

// commitWorktreeQuiet lands a sub-task's changes on its branch WITHOUT printing
// (the parallel summary is rendered serially afterward). Returns
// (branch, diffstat, note): a no-change run discards the branch and returns
// ("","",""); a COMMIT FAILURE keeps the populated worktree on disk and returns
// a note pointing at it, so the agent's work is never silently stranded (the
// autopilot sibling presentWorktree does the same).
func commitWorktreeQuiet(w *worktree.Worktree) (string, string, string) {
	changed, err := w.Commit("polaris orchestrate sub-task")
	if err != nil {
		return "", "", fmt.Sprintf("commit failed, changes kept in worktree %s: %v", w.Dir, err)
	}
	if !changed {
		_ = w.Discard()
		return "", "", ""
	}
	stat, _ := w.Stat()
	_ = w.Remove()
	return w.Branch, stat, ""
}

func orchestrateStatus(r orchestrate.SubResult) string {
	switch {
	case r.Skipped:
		return "skipped (stopped)"
	case r.Reason == "error":
		return "error: " + r.Err
	case r.Branch == "":
		return autopilotReason(r.Reason) + ", no changes"
	default:
		return autopilotReason(r.Reason)
	}
}

func truncTask(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// orchestrateAcrossOpts carries the cross-project orchestrate flags.
type orchestrateAcrossOpts struct {
	all              bool
	group, tag, goal string
	fanout           int
	execute          bool
	maxTurns         int
	maxBudget        float64
	model, effort    string
	verifyCmd        string
	allowWeb         bool
	yes, force       bool
	jsonOut          bool
}

// orchestrateAcross broadcasts ONE goal to a selected set of projects
// (--all/--group/--tag), each an isolated autopilot run in its OWN git worktree
// in its OWN repo. This is the "agents across projects" capability WITH every
// guardrail kept: bounded fan-out (maxFanout ceiling), dry-run by default,
// confirm-once, the RiskyToolDenylist floor, `polaris kill`, per-run turn/budget
// caps, receipts, and changes that land on branches you review before merge. It
// is user-invoked and one-shot -- deliberately NOT an always-on swarm.
func orchestrateAcross(o orchestrateAcrossOpts) int {
	goal := strings.TrimSpace(o.goal)
	if goal == "" {
		fmt.Fprintln(os.Stderr, "polaris: cross-project orchestrate needs --goal \"<goal>\".")
		return 2
	}
	if !o.all && o.group == "" && o.tag == "" {
		fmt.Fprintln(os.Stderr, "polaris: --goal needs a target: --all, --group <g>, or --tag <t>.")
		return 2
	}
	projects, err := selectExecProjects(o.all, o.tag, o.group, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Per-project health gate: drop unhealthy ones with a note (unless --force),
	// so one failing project doesn't block the whole broadcast.
	var targets []registry.ProjectConfig
	for _, p := range projects {
		if herr := checkHealthy(p.Name, o.force); herr != nil {
			fmt.Printf("polaris: skipping %s (%v)\n", p.Name, herr)
			continue
		}
		targets = append(targets, p)
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no eligible projects (all filtered by health; --force to include).")
		return 1
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })

	fanout := o.fanout
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanout {
		fmt.Printf("polaris: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanout)
		fanout = maxFanout
	}

	// Plan view (this IS the dry-run output).
	// Plan view (human dry-run output). Suppressed in --json mode so stdout
	// carries only the JSON payload (the menubar parses it).
	if !o.jsonOut {
		fmt.Printf("polaris: orchestrate --goal across %d project(s), up to %d concurrent, each isolated in its own worktree:\n", len(targets), fanout)
		fmt.Printf("  goal: %s\n", goal)
		for _, p := range targets {
			fmt.Printf("  - %s (%s)\n", p.Name, p.WorkingDir)
		}
		caps := fmt.Sprintf("each: max %d turns", o.maxTurns)
		if o.maxBudget > 0 {
			caps += fmt.Sprintf(", $%.2f", o.maxBudget)
		}
		if o.verifyCmd != "" {
			caps += fmt.Sprintf(", verify(%s)", o.verifyCmd)
		}
		fmt.Printf("  caps: %s; stops on AUTOPILOT_DONE or `polaris kill`.\n", caps)
	}

	if !o.execute {
		if o.jsonOut {
			names := make([]string, len(targets))
			for i, p := range targets {
				names[i] = p.Name
			}
			return emitJSON(map[string]any{
				"goal": goal, "projects": names, "fanout": fanout, "dry_run": true,
			})
		}
		fmt.Println("\npolaris: dry run. Re-run with --execute to fan out (worktree-isolated, denylist floor).")
		return 0
	}
	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr, "polaris: a stop sentinel is set (`polaris kill`); clear it with `polaris kill --clear` first.")
		return 1
	}
	if !o.yes {
		fmt.Printf("\npolaris: this runs %d UNATTENDED claude agents (up to %d at once), one per project, auto-approving\n", len(targets), fanout)
		fmt.Println("  every tool (bypassPermissions) under the egress denylist floor. Each runs in an isolated")
		fmt.Println("  worktree branch in its own repo, which you review afterward. It spends Claude quota.")
		if o.allowWeb {
			fmt.Println("  WEB ACCESS ENABLED (--allow-web): agents MAY fetch the web (can also send data out).")
		}
		fmt.Print("Proceed? [y/N] ")
		if !confirmYes() {
			fmt.Println("polaris: aborted.")
			return 0
		}
	}
	if o.allowWeb {
		fmt.Println("polaris: --allow-web ACTIVE: web fetch is enabled for every project this run.")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// One SubTask per project; map ID -> project so runOne isolates in the
	// right repo and the receipt/summary name the right project.
	var subtasks []orchestrate.SubTask
	projByID := map[int]registry.ProjectConfig{}
	for i, p := range targets {
		id := i + 1
		subtasks = append(subtasks, orchestrate.SubTask{ID: id, Task: goal})
		projByID[id] = p
	}

	var wtMu sync.Mutex
	uniq := time.Now().Format("20060102-150405")

	runOne := func(ctx context.Context, st orchestrate.SubTask) orchestrate.SubResult {
		p := projByID[st.ID]
		wtMu.Lock()
		w, werr := worktree.Create(p.WorkingDir, fmt.Sprintf("orch-%s", p.Name), uniq+"-"+strconv.Itoa(st.ID))
		wtMu.Unlock()
		if werr != nil {
			return orchestrate.SubResult{Reason: "error", Err: werr.Error()}
		}
		memLimit := resolveMemLimit(&p)
		turn := func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
			return agents.RunTurn(ctx, w.Dir, task, "bypassPermissions", o.model, o.effort, resumeID, memLimit, o.allowWeb)
		}
		hooks := autopilot.Hooks{ShouldStop: agents.StopRequested}
		if o.verifyCmd != "" {
			hooks.Verify = func() (bool, string) {
				c := exec.CommandContext(ctx, "sh", "-c", o.verifyCmd)
				c.Dir = w.Dir
				out, verr := c.CombinedOutput()
				return verr == nil, string(out)
			}
		}
		out := autopilot.Run(ctx, autopilot.Config{
			Goal: goal, MaxTurns: o.maxTurns, MaxBudgetUSD: o.maxBudget,
		}, turn, hooks)

		branch, stat, note := commitWorktreeQuiet(w)
		res := orchestrate.SubResult{
			Reason: out.Reason, Turns: out.Turns, CostUSD: out.CostUSD,
			Branch: branch, DiffStat: stat, Note: note,
		}
		if out.Reason == "error" && out.Err != nil {
			res.Err = out.Err.Error()
		}
		return res
	}

	if !o.jsonOut {
		fmt.Printf("\npolaris: orchestrating %d project(s) (fan-out %d)...\n", len(targets), fanout)
	}
	var logMu sync.Mutex
	results := orchestrate.Run(ctx, orchestrate.Config{Fanout: fanout}, subtasks, runOne, orchestrate.Hooks{
		Log: func(msg string) {
			logMu.Lock()
			defer logMu.Unlock()
			// Progress is diagnostic -> stderr, so --json stdout stays clean.
			fmt.Fprintf(os.Stderr, "polaris: orchestrate: %s\n", msg)
		},
		ShouldStop: agents.StopRequested,
	})

	var totalCost float64
	for _, r := range results {
		totalCost += r.CostUSD
		p := projByID[r.ID]
		if rerr := agents.AppendReceipt(agents.Receipt{
			Project: p.Name, Task: goal, Kind: "orchestrate", Model: o.model,
			Reason: r.Reason, Turns: r.Turns, CostUSD: r.CostUSD, Branch: r.Branch, DiffStat: r.DiffStat,
		}); rerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: warning: receipt not saved for %s (%v)\n", p.Name, rerr)
		}
	}

	if o.jsonOut {
		type acrossResult struct {
			orchestrate.SubResult
			Project string `json:"project"`
		}
		out := make([]acrossResult, 0, len(results))
		for _, r := range results {
			out = append(out, acrossResult{SubResult: r, Project: projByID[r.ID].Name})
		}
		return emitJSON(map[string]any{
			"goal": goal, "fanout": fanout, "total_cost_usd": totalCost, "results": out,
		})
	}

	fmt.Printf("\npolaris: cross-project orchestration complete -- %d project(s), ~$%.2f total.\n", len(results), totalCost)
	for _, r := range results {
		p := projByID[r.ID]
		fmt.Printf("  %-24s %s\n", p.Name, orchestrateStatus(r))
		if r.Branch != "" {
			fmt.Printf("       branch %s (%s) in %s\n", r.Branch, r.DiffStat, p.WorkingDir)
		}
		if r.Note != "" {
			fmt.Printf("       note: %s\n", r.Note)
		}
	}
	fmt.Println("\npolaris: review each project's branch, then merge the ones you want (git -C <dir> merge <branch>).")
	return 0
}
