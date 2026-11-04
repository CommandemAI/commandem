package main

// `commandem launch` is the front door for starting Mission work: a
// preview-by-default card (internal/launch) and, with --execute plus the
// preview's --revision, a delegation to the EXISTING enqueue or autopilot
// verb through the same cobra tree. It adds no runtime and no authority: the
// delegate's own guardrails (health gate, deny list, caps, gate freezing,
// kill switch) apply unchanged, and `--mission` is always carried.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/launch"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// launchDispatch runs one delegated verb (argv[0] is "commandem") through the
// same root command tree a typed `commandem <verb>` uses, so it reaches
// cmdEnqueue / cmdAutopilot and nothing else. A variable so tests can observe
// the delegation.
var launchDispatch func(argv []string) int

func init() { launchDispatch = launchDispatchRoot }

func launchDispatchRoot(argv []string) int {
	root := newRootCmd()
	root.SetArgs(argv[1:])
	err := root.Execute()
	if err == nil {
		return 0
	}
	var ee *exitErr
	if errors.As(err, &ee) {
		return ee.code
	}
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	return 2
}

// launchRefused reports whether this process is an unattended agent run or a
// plugin. The top-level gates (agentSelfGate / pluginFleetGate) refuse
// `launch --execute` first; this is the same check inside the verb so a path
// that skips the top level (a test driver, a library caller) cannot start
// work either.
func launchRefused() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1"
}

func cmdLaunch(cmd *cobra.Command, args []string) int {
	fl := cmd.Flags()
	missionRaw, _ := fl.GetString("mission")
	via, _ := fl.GetString("via")
	jsonOut, _ := fl.GetBool("json")
	execute, _ := fl.GetBool("execute")
	revision, _ := fl.GetString("revision")

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem launch <pattern> --mission <id> [--via enqueue|autopilot] [--execute --revision <rev>]")
		return 2
	}
	if execute && launchRefused() {
		fmt.Fprintln(os.Stderr, "commandem: `launch --execute` is refused inside an unattended agent run or a plugin: starting work is a human act. Run it yourself.")
		return 1
	}
	if strings.TrimSpace(missionRaw) == "" {
		fmt.Fprintln(os.Stderr, "commandem: launch needs --mission <id>: a launch is always tied to one Mission.")
		return 2
	}
	if revision != "" && !execute {
		fmt.Fprintln(os.Stderr, "commandem: --revision only applies with --execute.")
		return 2
	}

	l, code := buildLaunch(cmd, args[0], missionRaw, via)
	if code != 0 {
		return code
	}

	if !execute {
		if jsonOut {
			b, err := json.MarshalIndent(map[string]any{"launch": l}, "", "  ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
			fmt.Println(string(b))
			return 0
		}
		printLaunch(l)
		return 0
	}

	if strings.TrimSpace(revision) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --execute needs --revision from a preview: run `commandem launch` without --execute, read it, then pass the revision it prints. Nothing was started.")
		return 2
	}
	if err := launch.CheckRevision(revision, l); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v. Nothing was started.\n", err)
		return 2
	}
	// A matching revision proves this exact preview was produced, so the
	// delegate's own confirmation prompt (autopilot) is satisfied with --yes
	// already present in l.Argv. enqueue never prompts.
	return launchDispatch(l.Argv)
}

// buildLaunch gathers facts read-only and assembles the stamped Launch. The
// int is a process exit code, non-zero when the request itself is refused.
func buildLaunch(cmd *cobra.Command, pattern, missionRaw, via string) (launch.Launch, int) {
	var zero launch.Launch
	fl := cmd.Flags()
	agentFlag, _ := fl.GetString("agent")
	modelFlag, _ := fl.GetString("model")
	effortFlag, _ := fl.GetString("effort")
	accountFlag, _ := fl.GetString("account")
	maxTurns, _ := fl.GetInt("max-turns")
	maxBudget, _ := fl.GetFloat64("max-budget-usd")
	worktree, _ := fl.GetBool("worktree")
	useSandbox, _ := fl.GetBool("sandbox")

	via = strings.ToLower(strings.TrimSpace(via))
	if via != launch.ViaEnqueue && via != launch.ViaAutopilot {
		fmt.Fprintf(os.Stderr, "commandem: --via %q: use enqueue or autopilot.\n", via)
		return zero, 2
	}
	if via == launch.ViaEnqueue {
		for _, name := range []string{"max-turns", "max-budget-usd", "worktree", "sandbox"} {
			if fl.Changed(name) {
				fmt.Fprintf(os.Stderr, "commandem: --%s applies only with --via autopilot; enqueue cannot carry it, so it is refused rather than dropped.\n", name)
				return zero, 2
			}
		}
	}

	cfg, code := resolveConfig(pattern)
	if cfg == nil {
		return zero, code
	}
	if strings.HasPrefix(missionRaw, "m-") && !strings.Contains(missionRaw, "@") {
		missionRaw = cfg.Name + "@" + missionRaw
	}
	missionRef, err := resolveMissionRefFlag(missionRaw, cfg.Name, cfg.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return zero, 2
	}
	manifest, err := registry.LoadManifest(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load %s's roadmap: %v\n", cfg.Name, err)
		return zero, 2
	}
	ref, _ := roadmap.ParseRef(missionRef)
	idx, ok := ref.Resolve(manifest.Missions)
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: --mission %q does not resolve to a current Mission in %s.\n", missionRaw, cfg.Name)
		return zero, 2
	}
	goal := launch.MissionGoal(manifest.Missions[idx])
	if goal.Title == "" {
		fmt.Fprintln(os.Stderr, "commandem: the Mission has no title to hand over.")
		return zero, 2
	}
	taskText := launch.TaskText(goal)

	// Who: the role binding the delegate would resolve, read without the
	// complexity demotion's audit write. An explicit flag wins and says so.
	role := resolveTaskRole(*cfg, "implement")
	row := executionRole(resolveRunRole(*cfg, role, agentFlag, modelFlag))
	if effortFlag != "" {
		row.Effort = effortFlag
	}
	row, err = bindDispatchAccount(row, accountFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return zero, 2
	}
	who := launch.Who{Agent: row.Agent, Model: row.Model, Effort: row.Effort, Account: row.Account,
		Source: "role " + string(row.Role) + " (" + row.Source + ")"}
	if row.AccountSource != "" {
		who.Source += "; account " + row.AccountSource
	}
	var notes []string
	if via == launch.ViaEnqueue && agentFlag == "" {
		notes = append(notes, "enqueue stores no agent unless --agent is given: the runner re-resolves the role binding when it dispatches, so who may differ if roles change before then")
	}
	if role == "super" && agentFlag == "" && modelFlag == "" {
		notes = append(notes, "role super can be demoted by task complexity at dispatch; the binding shown is the undemoted one")
	}

	if via == launch.ViaAutopilot {
		if _, aerr := resolveAutopilotAgent(row.Agent); aerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", aerr)
			return zero, 2
		}
		// launch carries no verifier, so autopilot's own rule for a non-claude
		// agent (a verifier is required) refuses here with its own message.
		if verr := validateAgentFlags(row.Agent, useSandbox, false, nil, nil, "", false); verr != nil {
			fmt.Fprintf(os.Stderr, "commandem: launch --via autopilot: %v (launch carries no --verify; use --via enqueue)\n", verr)
			return zero, 2
		}
		if useSandbox && !sandbox.Available() {
			fmt.Fprintln(os.Stderr, "commandem: --sandbox needs macOS sandbox-exec, which is unavailable here; autopilot would refuse to run unconfined.")
			return zero, 2
		}
	}
	if herr := checkHealthy(cfg.Name, false); herr != nil {
		notes = append(notes, "the project's checks are failing, so --execute will be refused by the delegate: "+strings.SplitN(herr.Error(), "\n", 2)[0])
	}

	// Done means: inspect the Mission gate without running any control.
	facts := launch.GateFacts{Via: via}
	var bound *gatecontract.GateContract
	contracts, cerr := opLoadGateCatalog(*cfg)
	if cerr != nil {
		facts.LoadError = cerr.Error()
	} else if g, serr := opMissionGateSelect(contracts, cfg.Name, missionRef); serr != nil {
		facts.LoadError = serr.Error()
	} else if g != nil {
		facts.Found, facts.ID, facts.Title = true, g.ID, g.Title
		facts.Reviewed = g.Provenance.Reviewed
		facts.Readiness = string(g.Readiness(time.Now(), opGateMaxAge))
		if via == launch.ViaEnqueue && facts.Readiness == string(gatecontract.ReadinessPreflighted) {
			// enqueue --gate loads <id>.json from the gates directory; a
			// catalog file named otherwise is selectable here but would be
			// refused there, so say so instead of promising a binding.
			if _, perr := gatecontract.ContractPath(cfg.WorkingDir, g.ID, ""); perr != nil {
				facts.BindBlocked = perr.Error()
			} else if p, _ := gatecontract.ContractPath(cfg.WorkingDir, g.ID, ""); !fileExists(p) {
				facts.BindBlocked = "enqueue --gate expects the file to be named " + g.ID + ".json"
			} else {
				facts.Bound = true
				bound = g
			}
		}
	}

	var recs []launch.ReceiptFact
	if rs, rerr := agents.RecentReceipts(0); rerr == nil {
		for _, r := range rs {
			f := launch.ReceiptFact{Project: r.Project, MissionRef: r.MissionRef, Reason: r.Reason, CostUSD: r.CostUSD}
			if r.Gate != nil {
				f.GateStatus = string(r.Gate.Status)
			}
			recs = append(recs, f)
		}
	}

	l := launch.Launch{
		SchemaVersion: launch.SchemaVersion,
		Project:       cfg.Name,
		MissionRef:    missionRef,
		Via:           via,
		Goal:          goal,
		DoneMeans:     launch.Done(facts),
		Limits: launch.Limits(launch.LimitInput{Via: via, Agent: row.Agent,
			Sandbox: via == launch.ViaAutopilot && useSandbox, Worktree: worktree,
			MaxTurns: maxTurns, MaxBudgetUSD: maxBudget}),
		Who:     who,
		History: launch.BuildHistory(cfg.Name, missionRef, recs),
		Notes:   append([]string{}, notes...),
	}

	argv := []string{"commandem", via, "--mission", missionRef}
	if agentFlag != "" {
		argv = append(argv, "--agent", agentFlag)
	}
	if modelFlag != "" {
		argv = append(argv, "--model", modelFlag)
	}
	if effortFlag != "" {
		argv = append(argv, "--effort", effortFlag)
	}
	if accountFlag != "" {
		argv = append(argv, "--account", accountFlag)
	}
	if via == launch.ViaEnqueue && bound != nil {
		argv = append(argv, "--gate", bound.ID, "--gate-revision", bound.Revision)
	}
	if via == launch.ViaAutopilot {
		argv = append(argv, "--max-turns", fmt.Sprint(maxTurns), "--max-budget-usd", fmt.Sprint(maxBudget), "--yes")
		if worktree {
			argv = append(argv, "--worktree")
		}
		if useSandbox {
			argv = append(argv, "--sandbox")
		}
	}
	l.Argv = append(argv, "--", cfg.Name, taskText)
	l.Stamp()
	return l, 0
}

func printLaunch(l launch.Launch) {
	fmt.Printf("Launch preview: %s, Mission %s (via %s). Nothing has been started.\n\n", l.Project, l.MissionRef, l.Via)
	fmt.Printf("Goal:       %s\n", l.Goal.Title)
	if l.Goal.Note != "" {
		fmt.Printf("            %s\n", strings.ReplaceAll(l.Goal.Note, "\n", "\n            "))
	}
	for _, t := range l.Goal.Tasks {
		fmt.Printf("  [%s] %s\n", t.Status, t.Title)
	}
	if l.Goal.TasksOmitted > 0 {
		fmt.Printf("  (%d more tasks not shown)\n", l.Goal.TasksOmitted)
	}
	fmt.Printf("\nDone means: %s\n", l.DoneMeans.Plain)
	fmt.Println("\nLimits (what enforces each):")
	for _, x := range l.Limits {
		fmt.Printf("  %-9s %s  [%s]\n            %s\n", x.Name, x.Value, x.EnforcedBy, x.Note)
	}
	fmt.Printf("\nWho:        %s / %s / %s  account=%s  (%s)\n", l.Who.Agent, l.Who.Model, l.Who.Effort, l.Who.Account, l.Who.Source)
	h := l.History
	if h.State == launch.HistoryNone {
		fmt.Printf("History:    no earlier runs recorded (%s)\n", h.Label)
	} else {
		cost := "cost not reported"
		if h.CostRangeUSD != nil {
			cost = fmt.Sprintf("cost $%.2f to $%.2f over %d run(s) that reported it", h.CostRangeUSD[0], h.CostRangeUSD[1], h.CostReportedRuns)
		}
		fmt.Printf("History:    %d run(s) for this %s: %d passed, %d failed, %d unchecked; %s (%s)\n",
			h.Runs, h.Scope, h.Passed, h.Failed, h.Unchecked, cost, h.Label)
	}
	for _, n := range l.Notes {
		fmt.Printf("Note:       %s\n", n)
	}
	fmt.Printf("\nTo start it: commandem launch %s --mission %s --via %s [same flags] --execute --revision %s\n", l.Project, l.MissionRef, l.Via, l.Revision)
}
