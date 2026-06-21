package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/autopilot"
)

// cmdAutopilot drives a claude session toward a goal with NO human in the
// loop: it auto-approves every tool use (--mode bypassPermissions, under
// the non-overridable RiskyToolDenylist egress floor) and auto-sends a
// continuation prompt each time the model pauses, until a stop condition
// is met. It is the most autonomous verb, so it follows the runtime
// doctrine hardest: explicit opt-in confirmation, always-on turn + budget
// backstops, honors `polaris kill`, and logs every turn (no silent run).
func cmdAutopilot(args []string) int {
	flagSet := flag.NewFlagSet("autopilot", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris autopilot [flags] <pattern> <goal...>")
		fmt.Fprintln(flagSet.Output(),
			"  Run claude toward a goal unattended: auto-approve tools + auto-continue")
		fmt.Fprintln(flagSet.Output(),
			"  until done. Stops on AUTOPILOT_DONE, --until, --max-turns, --max-budget-usd,")
		fmt.Fprintln(flagSet.Output(),
			"  or `polaris kill`. Auto-approve stays under the egress denylist (no push/curl).")
		flagSet.PrintDefaults()
	}
	until := flagSet.String("until", "",
		"shell command treated as the goal-check; exit 0 ends the run (e.g. \"go test ./...\").")
	maxTurns := flagSet.Int("max-turns", 25, "hard cap on continuation turns.")
	maxBudget := flagSet.Float64("max-budget-usd", 10.0, "cumulative cost cap across turns (0 = no cap).")
	model := flagSet.String("model", "", "claude model (sonnet|opus|haiku or a full id; empty = default).")
	effort := flagSet.String("effort", "", "claude effort (low|medium|high; empty = default).")
	continuePrompt := flagSet.String("continue", "", "custom continuation prompt (default nudges toward the goal).")
	yes := flagSet.Bool("yes", false, "skip the confirmation prompt (it is autonomous + auto-approving).")
	force := flagSet.Bool("force", false, "run even if the project's checks are failing.")
	if err := flagSet.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	rest := flagSet.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris autopilot [flags] <pattern> <goal...>")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, *force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	goal := strings.Join(rest[1:], " ")

	// A kill sentinel left over from a prior `polaris kill` would stop the
	// run on turn 1. Surface that rather than silently doing nothing.
	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr,
			"polaris: a stop sentinel is set (`polaris kill`); clear it with `polaris kill --clear` before autopilot.")
		return 1
	}

	// Confirmation: autopilot is the most autonomous path, so it asks once
	// unless --yes. No silent execution.
	stopList := fmt.Sprintf("AUTOPILOT_DONE | %d turns", *maxTurns)
	if *until != "" {
		stopList = "AUTOPILOT_DONE | until:" + *until + fmt.Sprintf(" | %d turns", *maxTurns)
	}
	if *maxBudget > 0 {
		stopList += fmt.Sprintf(" | $%.2f", *maxBudget)
	}
	stopList += " | polaris kill"
	if !*yes {
		fmt.Printf("polaris: AUTOPILOT on %s will run claude unattended, AUTO-APPROVING every tool\n", cfg.Name)
		fmt.Println("  use (bypassPermissions) under the egress denylist floor (no push/curl/publish).")
		fmt.Printf("  Goal:     %s\n", goal)
		fmt.Printf("  Stops on: %s\n", stopList)
		fmt.Println("  This spends Claude quota across multiple turns with no further prompts.")
		fmt.Print("Proceed? [y/N] ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("polaris: aborted.")
			return 0
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	memLimit := resolveMemLimit(cfg)
	turn := func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		return agents.RunTurn(ctx, cfg.WorkingDir, task, "bypassPermissions", *model, *effort, resumeID, memLimit)
	}
	hooks := autopilot.Hooks{
		Log: func(msg string) { fmt.Printf("polaris: autopilot: %s\n", msg) },
		// agents.StopRequested polls the same sentinel `polaris kill` sets,
		// so the emergency brake halts autopilot between turns.
		ShouldStop: agents.StopRequested,
	}
	if *until != "" {
		hooks.GoalMet = func() bool {
			c := exec.CommandContext(ctx, "sh", "-c", *until)
			c.Dir = cfg.WorkingDir
			return c.Run() == nil // exit 0 == goal satisfied
		}
	}

	// Record the run as in-flight so a concurrent `polaris status` sees it.
	agentStore, _ := agents.LoadStore()
	if agentStore != nil {
		_ = agentStore.Set(&agents.State{
			Project: cfg.Name, Task: "autopilot: " + goal,
			Model: *model, Effort: *effort, Phase: agents.Running, CreatedAt: time.Now().UTC(),
		})
	}

	fmt.Printf("polaris: autopilot started on %s (max %d turns)...\n", cfg.Name, *maxTurns)
	out := autopilot.Run(ctx, autopilot.Config{
		Goal:           goal,
		ContinuePrompt: *continuePrompt,
		MaxTurns:       *maxTurns,
		MaxBudgetUSD:   *maxBudget,
	}, turn, hooks)

	if agentStore != nil {
		phase := agents.Executed
		if out.Reason == "error" {
			phase = agents.Failed
		}
		_ = agentStore.Set(&agents.State{
			Project: cfg.Name, Task: "autopilot: " + goal,
			Model: *model, Effort: *effort, Phase: phase, CreatedAt: time.Now().UTC(),
		})
	}

	fmt.Printf("polaris: autopilot stopped (%s) after %d turn(s), ~$%.2f.\n",
		autopilotReason(out.Reason), out.Turns, out.CostUSD)
	if out.Reason == "error" {
		fmt.Fprintf(os.Stderr, "polaris: autopilot error: %v\n", out.Err)
		return 1
	}
	if s := strings.TrimSpace(out.LastText); s != "" {
		if len(s) > 600 {
			s = s[:600] + "..."
		}
		fmt.Printf("\n%s\n", s)
	}
	if out.Reason == "max-turns" || out.Reason == "budget" {
		// Did not reach the goal: a non-zero-ish signal so a script can tell.
		fmt.Fprintf(os.Stderr, "polaris: autopilot hit a backstop (%s) before the goal; resume with a higher cap if needed.\n", out.Reason)
	}
	return 0
}

// autopilotReason maps the loop's terse stop reason to a human phrase.
func autopilotReason(r string) string {
	switch r {
	case "sentinel":
		return "goal complete (AUTOPILOT_DONE)"
	case "until":
		return "goal-check passed (--until)"
	case "max-turns":
		return "turn cap reached"
	case "budget":
		return "budget cap reached"
	case "stopped":
		return "stopped (kill switch / interrupt)"
	case "error":
		return "error"
	default:
		return r
	}
}
