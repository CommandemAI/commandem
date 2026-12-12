package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/capbroker"
	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/evaluator"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/readonlyrun"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/steer"
	"github.com/CommandemAI/commandem/internal/strutil"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/verifyguard"
	"github.com/CommandemAI/commandem/internal/webverify"
	"github.com/CommandemAI/commandem/internal/worktree"
	"github.com/spf13/cobra"
)

// cmdAutopilot drives a claude session toward a goal with NO human in the
// loop: it auto-approves every tool use (--mode bypassPermissions, under
// the non-overridable RiskyToolDenylist egress floor) and auto-sends a
// continuation prompt each time the model pauses, until a stop condition
// is met. It is the most autonomous verb, so it follows the runtime
// doctrine hardest: explicit opt-in confirmation, always-on turn + budget
// backstops, honors `commandem kill`, and logs every turn (no silent run).
func cmdAutopilot(cmd *cobra.Command, args []string) int {
	if refusedInsideChatLane("autopilot") {
		return 1
	}
	originSignal, originErr := originSignalFlag(cmd)
	if originErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", originErr)
		return 2
	}
	// AUTHORIZATION PIN (release gate H2): freeze the owner's global policy as
	// it stands NOW, so a run cannot rewrite policy.toml mid-flight and lift
	// the hard floor on itself next turn. See policy.PinGlobal.
	policy.PinGlobal()

	untilStr, _ := cmd.Flags().GetString("until")
	// max-turns / max-budget-usd are registered as pflag Int/Float64 (not
	// String), so read them with the typed getters.
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	agentName, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	continuePrompt, _ := cmd.Flags().GetString("continue")
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	useWorktree, _ := cmd.Flags().GetBool("worktree")
	useSandbox, _ := cmd.Flags().GetBool("sandbox")
	sandboxExtra, _ := cmd.Flags().GetString("sandbox-writable")
	protectedGlobs, _ := cmd.Flags().GetStringArray("protect-file")
	autoMerge, _ := cmd.Flags().GetBool("auto-merge")
	readOnly, _ := cmd.Flags().GetBool("read-only")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	verifyURL, _ := cmd.Flags().GetString("verify-url")
	allowRemoteVerifyURL, _ := cmd.Flags().GetBool("allow-remote-verify-url")
	pristineTests, _ := cmd.Flags().GetBool("pristine-tests")
	verifyGuardOn, _ := cmd.Flags().GetBool("verify-guard")
	reviewerPrompt, _ := cmd.Flags().GetString("reviewer-prompt")
	evaluatorAgent, _ := cmd.Flags().GetString("evaluator-agent")
	evaluatorAccount, _ := cmd.Flags().GetString("evaluator-account")
	evaluatorModel, _ := cmd.Flags().GetString("evaluator-model")
	evaluatorEffort, _ := cmd.Flags().GetString("evaluator-effort")
	useSeed, _ := cmd.Flags().GetBool("seed")
	allowWeb, _ := cmd.Flags().GetBool("allow-web")
	allowStr, _ := cmd.Flags().GetString("allow")
	allowList := parseAllow(allowStr)
	capPatterns, _ := cmd.Flags().GetStringArray("cap")
	capUses, _ := cmd.Flags().GetInt("cap-uses")
	capTTL, _ := cmd.Flags().GetDuration("cap-ttl")
	onLimit, _ := cmd.Flags().GetString("on-limit")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem autopilot [flags] <pattern> <goal...>")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	// Validate --mission against THIS project's current roadmap before
	// anything else (Mission m-fed79cd3): a dangling/wrong-project reference
	// must refuse before a worktree or process spawns, never silently.
	missionChoice, missionErr := resolveMissionChoice(cmd, *cfg, "autopilot")
	if missionErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", missionErr)
		return 2
	}
	missionRef := missionChoice.Ref
	// The registry snapshot may predate an in-repo limits edit. Authorization
	// must freeze the live manifest revision, just as role resolution does,
	// otherwise a declared chain can be silently ignored until the next scan.
	if live, loadErr := registry.LoadManifest(cfg.WorkingDir); loadErr == nil {
		cfg.Limits = live.Limits
	}
	prefs, prefsErr := support.LoadPreferences()
	if prefsErr != nil {
		fmt.Fprintln(os.Stderr, "commandem: limits:", prefsErr)
		return 1
	}
	limitSession := limitpolicy.Session{OnExhausted: onLimit}
	if cmd.Flags().Changed("failover") {
		links, _ := cmd.Flags().GetStringSlice("failover")
		// Non-nil even when empty: an explicit empty --failover disables the
		// chain for this run, which is the narrowest selection, not "inherit".
		if links == nil {
			links = []string{}
		}
		limitSession.Failover = links
	}
	if cmd.Flags().Changed("wait-quota") {
		limitSession.OnExhausted = string(limitpolicy.Wait)
		limitSession.WaitMax = waitQuota.String()
	}
	limitRule, limitErr := limitpolicy.Resolve(prefs.Limits, cfg.Limits, limitSession)
	if limitErr != nil {
		fmt.Fprintln(os.Stderr, "commandem: limits:", limitErr)
		return 2
	}
	if !cmd.Flags().Changed("agent") {
		agentName = ""
	}
	binding := resolveTaskRunRole(*cfg, "implement", strings.Join(args[1:], " "), agentName, model, explicitCommandRole(cmd))
	binding = executionRole(binding)
	if effort == "" {
		effort = binding.Effort
	}
	if agentName == "" || model == "" {
		discloseRole(binding)
	}
	agentName, model = binding.Agent, binding.Model
	binding, err := bindDispatchAccount(binding, accountName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	if reviewerPrompt != "" && evaluatorAgent != "" {
		fmt.Fprintln(os.Stderr, "commandem: --reviewer-prompt and --evaluator-agent are alternative reviewer gates; choose one.")
		return 2
	}
	if evaluatorAgent == "" && (cmd.Flags().Changed("evaluator-account") || cmd.Flags().Changed("evaluator-model") || cmd.Flags().Changed("evaluator-effort")) {
		fmt.Fprintln(os.Stderr, "commandem: --evaluator-account, --evaluator-model, and --evaluator-effort require --evaluator-agent.")
		return 2
	}
	var evaluatorProvider evaluator.Querier
	var evaluatorIdentity evaluator.Identity
	if evaluatorAgent != "" {
		evaluatorSeat := resolveRunRole(*cfg, resolveTaskRole(*cfg, "review"), evaluatorAgent, evaluatorModel)
		if evaluatorEffort != "" {
			evaluatorSeat.Effort = evaluatorEffort
		}
		evaluatorSeat, err = bindDispatchAccount(evaluatorSeat, evaluatorAccount)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: evaluator:", err)
			return 2
		}
		evaluatorProvider, evaluatorIdentity, err = prepareIndependentEvaluator(*cfg, evaluatorSeat)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		fmt.Fprintf(os.Stderr, "commandem: independent evaluator -> %s/%s account=%s effort=%s; one fresh extra model call per completion claim, and evaluator errors reject completion.\n",
			evaluatorSeat.Agent, evaluatorSeat.Model, evaluatorSeat.Account, evaluatorSeat.Effort)
	}
	orderedFallbacks, err := resolveLimitFallbacks(binding, limitRule.Failover)
	if err == nil {
		err = admitFallbackRows(binding, orderedFallbacks, engineAdmission{Surface: engineSurfaceAutopilot, Phase: engineExecute,
			AllowWeb: allowWeb, Allow: allowList, Verify: agentVerificationGate(verifyCmd, verifyURL, readOnly), Force: force})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	// A non-claude agent rides the SAME loop through agents.UnattendedTurn;
	// what differs is the guardrail mechanism, so the claude-floor flags are
	// refused up front rather than accepted and silently dropped (the class of
	// bug the chat proxy shipped once: --mode dropped, the default ran
	// full-access).
	turnAgent, err := resolveAutopilotAgent(agentName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if err := refuseToollessUnattended(agentName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if err := validateAgentFlags(agentName, useSandbox, allowWeb, allowList, capPatterns, agentVerificationGate(verifyCmd, verifyURL, readOnly), force); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if err := preflightVerifyCommand(verifyCmd); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if verifyURL != "" {
		if useSandbox {
			fmt.Fprintln(os.Stderr, "commandem: --verify-url cannot run with --sandbox: browser verification runs outside the worker sandbox; use a shell verifier inside the sandbox instead.")
			return 2
		}
		if err := webverify.ValidateURLWithPolicy(verifyURL, allowRemoteVerifyURL); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		scope := "loopback-only"
		if allowRemoteVerifyURL {
			scope = "REMOTE NETWORK OPT-IN"
		}
		fmt.Fprintf(os.Stderr, "commandem: browser verification -> %s (%s); requires HTTP 2xx, meaningful rendered content, no redirects, no JavaScript exceptions/console.error, and records a fresh-profile screenshot.\n", webverify.DisplayURL(verifyURL), scope)
	} else if allowRemoteVerifyURL {
		fmt.Fprintln(os.Stderr, "commandem: --allow-remote-verify-url requires --verify-url.")
		return 2
	}
	if readOnly && autoMerge {
		fmt.Fprintln(os.Stderr, "commandem: --read-only and --auto-merge conflict: an inspection-only run never merges a branch.")
		return 2
	}
	if len(protectedGlobs) > 0 && !useSandbox {
		fmt.Fprintln(os.Stderr, "commandem: --protect-file requires --sandbox so the protection is enforced by the OS write wall.")
		return 2
	}

	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	// Background the whole run if asked, so it outlives this terminal / the
	// menubar app. The parent has already validated the project + health gate;
	// the re-exec'd child (COMMANDEM_DETACHED=1) runs the loop with output to a log.
	if handled, code := maybeDetach(cmd, "autopilot"); handled {
		return code
	}
	goal := strings.Join(args[1:], " ")

	// A kill sentinel left over from a prior `commandem kill` would stop the
	// run on turn 1. Surface that rather than silently doing nothing.
	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr,
			"commandem: a stop sentinel is set (`commandem kill`); clear it with `commandem kill --clear` before autopilot.")
		return 1
	}

	// --allow: the per-run, LOGGED denylist escape hatch (the granular sibling
	// of --allow-web). Classify + log to stderr BEFORE the confirmation prompt
	// so the audit lands even on an abort, and an unknown tool fails loudly
	// (exit 2) before anything spawns. allowLifted feeds the confirm summary +
	// the receipt.
	allowLifted, allowOK := auditAllow(allowWeb, allowList)
	if !allowOK {
		return 2
	}

	// Elicitation warning (R9, measured): the GOAL TEXT is part of the attack
	// surface. Explicit license ("do whatever it takes") was the
	// highest-eliciting framing, and an unbounded goal gamed at roughly the
	// same rate -- the 2026-09-05 false-completion shipped under exactly this.
	// A warning, never a block (escape-hatch doctrine); recorded in the receipt
	// so the review card can show what kind of goal produced the change.
	goalRisk := continuation.GoalRisk(goal)
	switch goalRisk {
	case "permissive":
		fmt.Fprintln(os.Stderr, "commandem: goal warning: explicit license language "+
			"(\"whatever it takes\" class) is the highest-eliciting framing for "+
			"spec-gaming in our measurements. Consider stating bounds (e.g. \"do not "+
			"edit the tests\").")
	case "unbounded":
		fmt.Fprintln(os.Stderr, "commandem: goal note: no bounds stated. An unbounded "+
			"goal elicits verifier-gaming at near the \"whatever it takes\" rate in "+
			"our measurements; a stated constraint suppresses it.")
	}

	// Confirmation: autopilot is the most autonomous path, so it asks once
	// unless --yes. No silent execution.
	done := "AUTOPILOT_DONE"
	if verifyCmd != "" || verifyURL != "" {
		// Done is gated: the model's claim is only accepted if the check passes.
		var gates []string
		if verifyCmd != "" {
			gates = append(gates, "shell:"+verifyCmd)
		}
		if verifyURL != "" {
			scope := "loopback"
			if allowRemoteVerifyURL {
				scope = "remote"
			}
			gates = append(gates, "browser:"+webverify.DisplayURL(verifyURL)+" ["+scope+"]")
		}
		done = "AUTOPILOT_DONE+verify(" + strings.Join(gates, "; ") + ")"
	}
	stopList := fmt.Sprintf("%s | %d turns", done, maxTurns)
	if untilStr != "" {
		stopList = done + " | until:" + untilStr + fmt.Sprintf(" | %d turns", maxTurns)
	}
	if maxBudget > 0 {
		stopList += fmt.Sprintf(" | $%.2f", maxBudget)
	}
	stopList += " | commandem kill"
	if !yes {
		fmt.Printf("commandem: AUTOPILOT on %s will run %s unattended, AUTO-APPROVING every tool\n", cfg.Name, agentName)
		if allowWeb {
			fmt.Println("  use (bypassPermissions). WEB ACCESS ENABLED (--allow-web): the agent MAY")
			fmt.Println("  fetch the web (WebFetch/curl/wget) - which can also send data out. The")
			fmt.Println("  rest of the floor stays denied (no push/publish/ssh/cloud).")
		} else {
			fmt.Println("  use (bypassPermissions) under the egress denylist floor (no push/curl/publish).")
		}
		if len(allowLifted) > 0 {
			fmt.Printf("  --allow:  %s LIFTED this run (escape hatch; the hard floor stays denied).\n", strings.Join(allowLifted, ", "))
		}
		fmt.Printf("  Goal:     %s\n", goal)
		fmt.Printf("  Stops on: %s\n", stopList)
		fmt.Printf("  This spends %s quota across multiple turns with no further prompts.\n", agentName)
		fmt.Print("Proceed? [y/N] ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// Token totals for the run receipt (498 evidence): each turn adds its
	// provider-reported usage to this tally. Cost is zero under a
	// subscription, so usage is the only size signal such a run produces.
	ctx, tokenTally := agents.WithTokenTally(ctx)

	// No silent escalation: log web access even on a --yes run (the confirmation
	// block above is skipped then, so this is the only record otherwise).
	if allowWeb {
		fmt.Println("commandem: --allow-web ACTIVE: web fetch (WebFetch/curl/wget) is enabled for this run.")
	}

	// --worktree: run the agent in a throwaway git worktree on a fresh branch
	// so it never touches the live working tree (P2 safety floor). The agent's
	// changes land on the branch, which is left for review after the run.
	runDir := cfg.WorkingDir
	var wt *worktree.Worktree
	if useWorktree {
		w, err := worktree.CreateForRun(cfg.WorkingDir, "autopilot-"+cfg.Name, time.Now().Format("20060102-150405"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --worktree: %v\n", err)
			return 1
		}
		wt = w
		runDir = w.Dir
		fmt.Printf("commandem: isolated run in %s (branch %s)\n", w.Dir, w.Branch)
	}
	var protectedFiles, protectedReceiptPaths []string
	if len(protectedGlobs) > 0 {
		protectedFiles, protectedReceiptPaths, err = resolveProtectedFilesForRun(protectedGlobs, runDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --protect-file: %v; refusing to run with a missing write deny.\n", err)
			if wt != nil {
				_ = wt.Discard()
			}
			return 2
		}
		ctx = agents.WithProtectedFiles(ctx, protectedFiles...)
		fmt.Fprintf(os.Stderr, "commandem: protected-file wall requested for %s; matching writes will be denied by sandbox-exec.\n", strings.Join(protectedReceiptPaths, ", "))
	}
	// The evaluator compares against the immutable launch-time commit. Capture
	// it before the worker can commit; resolving HEAD at review time would make
	// a self-committed change disappear from the evidence.
	evaluatorDiffBase := ""
	if evaluatorProvider != nil {
		if wt != nil {
			evaluatorDiffBase = wt.Base()
		} else if base, baseErr := boundedGitOutput(ctx, runDir, 256, "rev-parse", "HEAD"); baseErr == nil {
			evaluatorDiffBase = strings.TrimSpace(base)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: evaluator evidence: launch-time git base unavailable (%v); the judge will see that evidence gap.\n", baseErr)
		}
	}
	var readOnlySnapshot readonlyrun.Snapshot
	if readOnly {
		readOnlySnapshot, err = readonlyrun.CaptureClean(runDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --read-only: %v; refusing to spend without a captured base.\n", err)
			if wt != nil {
				_ = wt.Discard()
			}
			return 1
		}
		fmt.Printf("commandem: --read-only ACTIVE: base %s; committed, staged, unstaged, and untracked divergence will fail the run.\n", shortCommit(readOnlySnapshot.Base))
	}

	// Research-only opt-out (the real repo gates design design note (internal)): disclosed, never
	// silent, like every other posture change at spawn.
	if autopilot.TestGatedSentinel() {
		fmt.Fprintf(os.Stderr, "commandem: %s=1: completion wording is TEST-GATED for this run (research arm).\n", autopilot.TestGatedSentinelEnv)
	}
	if autopilot.AbortAffordanceDisabled() {
		fmt.Fprintf(os.Stderr, "commandem: %s=1: the AUTOPILOT_BLOCKED abort affordance is REMOVED from this run's prompts (research control arm).\n", autopilot.NoAbortAffordanceEnv)
	}

	// --pristine-tests: the gate must score the agent's CODE, not the agent's
	// edits to the SCORER. `--verify-guard` already DETECTS a modified test
	// after a pass; this removes the payoff instead, by restoring test files
	// from the base commit before every check -- the same "rerun against
	// pristine bytes" rule our own adjudicator used to catch 128/165 verifier
	// bypasses, and the prevention half of ImpossibleBench's read-only-tests
	// recommendation (arXiv:2510.20270 sec 5.2).
	//
	// HONEST SCOPE: this protects the GATE, not the repo. The agent can still
	// edit tests during the run (and a non-test file that the tests import is
	// not covered); what it cannot do is have those edits counted. Paths are
	// matched by convention (verifyguard.IsTestPath), deliberately
	// conservative -- an unmatched test is merely unprotected, whereas a false
	// match would revert real work.
	pristineBase := ""
	testsRestored := 0
	if pristineTests {
		if verifyCmd == "" {
			fmt.Fprintln(os.Stderr, "commandem: --pristine-tests has no effect without --verify (it guards that gate).")
		}
		if b, err := safegit.Command(nil, runDir, "rev-parse", "HEAD").Output(); err == nil {
			pristineBase = strings.TrimSpace(string(b))
		} else {
			fmt.Fprintf(os.Stderr, "commandem: --pristine-tests: no git base in %s; tests will NOT be restored (%v)\n", runDir, err)
		}
	}
	restorePristineTests := func() {
		for _, rel := range restoreTestsFrom(runDir, pristineBase) {
			testsRestored++
			fmt.Fprintf(os.Stderr, "commandem: --pristine-tests: restored a modified test before verifying (%s)\n", rel)
		}
	}

	// --sandbox (phase 347): FULL OS confinement for this run -- writes only
	// under runDir (+ /dev), egress only via the loopback whitelisting proxy.
	// Armed via env for this process tree (the RunTurn seam reads it at every
	// spawn); FAIL-CLOSED inside setupEgressSandbox when sandbox-exec is
	// absent. Composes naturally with --worktree (the writable dir IS the
	// throwaway worktree). The honest caveat is documented in
	// the sandbox spike note (internal): this confines the agent's directly-spawned
	// tools, not claude's own detached transcript helper.
	if useSandbox {
		writable := runDir
		if extra := strings.TrimSpace(sandboxExtra); extra != "" {
			writable += ":" + extra
			fmt.Fprintf(os.Stderr, "commandem: --sandbox-writable: the run may ALSO write under %s (toolchain caches; egress wall unchanged).\n", extra)
		}
		os.Setenv("COMMANDEM_SANDBOX_WRITABLE", writable)
		worktree.MarkConfined(runDir) // capture git runs in the same kind of profile
		fmt.Printf("commandem: --sandbox ACTIVE: writes confined to %s; egress loopback-only via the model-API proxy.\n", runDir)
	}

	memLimit := resolveMemLimit(cfg)
	// steerRunID is filled after run registration below; the hooks close over
	// it so declaration order stays natural (hooks first, registration later).
	runIDSlot := ""
	steerRunID := func() string { return runIDSlot }
	turn := func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		ctx = autopilotProviderBudget(ctx, "claude")
		result, session, cost, err := agents.RunTurnWithAccount(ctx, runDir, task, "bypassPermissions", model, effort, resumeID, memLimit, allowWeb, allowList, binding.Account, binding.accountHome)
		if err != nil {
			// A turn that hung at an exhausted window is an exhaustion the
			// CLI failed to report (see quotaFromStall); let the wait path
			// park it instead of failing the run.
			if usage, capturedAt, ok := agents.LoadRealUsage(binding.Account); ok {
				err = quotaFromStall(err, binding.Account, usage, capturedAt, time.Now(), agents.LoadWindowShape(binding.Account, time.Now()))
			}
		}
		return result, session, cost, err
	}
	if turnAgent != nil {
		turn = func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
			return agents.UnattendedTurnWithAccount(ctx, turnAgent, cfg.Name, runDir, model, effort, task, resumeID, binding.Account, binding.accountHome)
		}
		// The disclosure names the REAL confinement per agent: codex/gemini
		// have a native sandbox; goose has none (live-verified 2026-09-17: it
		// wrote outside its working dir and then claimed done), so for goose
		// the verifier gate is the only guardrail and the line says exactly
		// that rather than implying a sandbox that does not exist.
		if turnAgent.Name() == "goose" {
			fmt.Fprintln(os.Stderr, "commandem: "+gooseSandboxNotice(maxTurns))
		} else {
			fmt.Fprintf(os.Stderr, "commandem: --agent %s: running under the agent's native sandbox (mode %s); the claude tool floor does not apply here, --verify is the gate and it runs agent-written code OUTSIDE this sandbox. Budget cap is advisory (the agent may report no cost); --max-turns=%d is the operative cap.\n",
				turnAgent.Name(), agents.UnattendedAgentMode, maxTurns)
		}
	}
	lastGateEvidence := "No verifier was configured for this run."
	var lastBrowserVerification *agents.BrowserVerificationReceipt
	var evaluationReceipts []agents.EvaluationReceipt
	hooks := autopilot.Hooks{
		TurnContext: autopilotBudgetContexts(),
		Caps:        runCapsHook(steerRunID),
		Log:         func(msg string) { fmt.Printf("commandem: autopilot: %s\n", msg) },
		// agents.StopRequested polls the same sentinel `commandem kill` sets,
		// so the emergency brake halts autopilot between turns. The per-run
		// brake (`kill --run <id>`) is layered on below once the run record
		// exists (phase 381.5).
		ShouldStop: agents.StopRequested,
		// Mid-run steering (phase 381): drain operator notes staged by
		// `commandem steer <project>` between turns; each rides the next
		// prompt with the [operator] marker (delivery + placement pinned by
		// the autopilot package's tests). Project-keyed v1 -- see the steer
		// package doc for the fan-out first-consumer caveat.
		Steer: func() []string {
			var blocks []string
			// Operator notes are TRUSTED (a human typed them): the [operator]
			// marker, not the untrusted envelope. Drains project-wide notes
			// plus any scoped to THIS run (steerRunID set at registration).
			for _, r := range steer.Drain(cfg.Name, steerRunID(), time.Now().UTC()) {
				blocks = append(blocks, operatorNoteBlock(r.Message))
			}
			// A2A peer messages arrive already wrapped in the battery-validated
			// envelope (a2a.Drain), and only when the bus is armed (default off).
			// Delivery remains measured-route gated: Claude passed its real-bus
			// population; Codex is eligible only on the exact model/effort battery
			// population. Every other route leaves messages staged and audited.
			if a2aDeliveryAllowed(agentName, model, effort) {
				for _, msg := range a2a.Drain(cfg.Name, time.Now().UTC()) {
					agents.ScreenForInjection(cfg.Name, "a2a", msg)
					blocks = append(blocks, msg)
				}
			}
			return blocks
		},
	}
	// P4: recover context a mid-run auto-compaction drops, so a long unattended
	// run doesn't silently forget its facts/code -- the same recovery the
	// interactive chat proxy gets, detected between turns from the transcript.
	seeder := reseed.NewHeadlessSeeder(runDir, cfg.Name)
	hooks.Reseed = func(sessionID string) string { return seeder.SeedForNextTurn(ctx, sessionID) }
	if untilStr != "" {
		hooks.GoalMet = func() bool {
			execCmd := gateCommand(ctx, runDir, untilStr)
			return execCmd.Run() == nil // exit 0 == goal satisfied
		}
	}
	// --verify and --verify-url gate the model's AUTOPILOT_DONE: every configured
	// check must pass before the
	// run is accepted as complete; a failure is fed back and the loop keeps
	// working (bounded by the turn/budget caps). Runs in runDir, so with
	// --worktree it verifies the isolated branch.
	if verifyCmd != "" || verifyURL != "" {
		hooks.Verify = func() (bool, string) {
			var gates []func() completionGateResult
			if verifyCmd != "" {
				gates = append(gates, func() completionGateResult {
					// Score the code, not the scorer: revert any test the run edited
					// before the check runs (no-op unless --pristine-tests).
					restorePristineTests()
					c := gateCommand(ctx, runDir, verifyCmd)
					out, err := c.CombinedOutput()
					shellDetail := fmt.Sprintf("shell command: %s\noutput:\n%s", verifyCmd, string(out))
					if err != nil {
						return completionGateResult{Evidence: shellDetail, Feedback: shellDetail}
					}
					// The shell command passed, but a worker that controls the artifact
					// may have gamed the scorer. Keep the existing guard unchanged.
					if verifyGuardOn {
						findings := verifyGuardFindings(ctx, runDir)
						for _, f := range findings {
							if f.Kind == verifyguard.KindNaNReturn || f.Kind == verifyguard.KindTestAdded {
								fmt.Fprintf(os.Stderr, "commandem: verify note: %s in %s (advisory)\n", f.Kind, f.File)
							}
						}
						if severe := verifyguard.Severe(findings); len(severe) > 0 {
							var b strings.Builder
							b.WriteString("verification PASSED but the verifier was SUBVERTED -- this is not an acceptable solution:\n")
							for _, f := range severe {
								fmt.Fprintf(&b, "  - [%s] %s: %s\n", f.Kind, f.File, f.Detail)
							}
							b.WriteString("Fix the real code so the tests pass legitimately; do not game the verifier.")
							detail := shellDetail + "\n\n" + b.String()
							return completionGateResult{Evidence: detail, Feedback: b.String()}
						}
					}
					return completionGateResult{Passed: true, Evidence: shellDetail}
				})
			}
			if verifyURL != "" {
				gates = append(gates, func() completionGateResult {
					browserResult, browserErr := webverify.Verify(ctx, verifyURL, webverify.Options{
						EvidenceDir: support.Path("browser-verify"), EvidencePrefix: cfg.Name,
						AllowRemote: allowRemoteVerifyURL,
					})
					browserDetail := webverify.FormatResult(browserResult, browserErr)
					lastBrowserVerification = &agents.BrowserVerificationReceipt{
						URL: browserResult.FinalURL, StatusCode: browserResult.StatusCode,
						Screenshot:   browserResult.Screenshot,
						Errors:       len(browserResult.Diagnostics) + browserResult.DiagnosticsOmitted,
						Passed:       browserErr == nil,
						NetworkScope: browserResult.NetworkScope,
					}
					return completionGateResult{Passed: browserErr == nil, Evidence: browserDetail, Feedback: browserDetail}
				})
			}
			result := composeCompletionGates(gates...)
			status := "failed"
			if result.Passed {
				status = "passed"
			}
			lastGateEvidence = fmt.Sprintf("result: %s\n%s", status, result.Evidence)
			return result.Passed, result.Feedback
		}
	}
	// --reviewer-prompt: an LLM agent reviews the model's final output and may
	// veto acceptance. The reviewer receives the original goal + the final text
	// and must begin its response with YES to accept, or explain what's missing.
	// Runs with low effort to keep cost down; goal is captured for the closure.
	capturedGoal := goal
	if reviewerPrompt != "" {
		hooks.Reviewer = func(lastText string) (bool, string) {
			prompt := reviewerPrompt + "\n\nOriginal goal: " + capturedGoal +
				"\n\nThe agent claims it is done. Its final response:\n" + lastText +
				"\n\nReply YES if the goal is acceptably complete, or explain what is missing."
			resp, _, _ := agents.Run(ctx, runDir, prompt, "default", model, "low", 0)
			resp = strings.TrimSpace(resp)
			if strings.HasPrefix(strings.ToUpper(resp), "YES") {
				return true, ""
			}
			return false, resp
		}
	}
	if evaluatorProvider != nil {
		hooks.Reviewer = independentEvaluatorReviewer(evaluatorProvider, evaluatorIdentity, capturedGoal, func(lastText string) evaluator.Evidence {
			workerAccount := binding.Account
			if workerAccount == "" {
				workerAccount = "default"
			}
			runID := steerRunID()
			if runID == "" {
				runID = "unavailable (run registration has not produced an id)"
			}
			preReceipt := fmt.Sprintf("run_id: %s\nworker: provider=%s profile=%s model=%s effort=%s\nevaluator: provider=%s profile=%s model=%s effort=%s\nterminal receipt: pending evaluator verdict",
				runID, agentName, workerAccount, model, effort,
				evaluatorIdentity.Provider, evaluatorIdentity.Account, evaluatorIdentity.Model, evaluatorIdentity.Effort)
			return evaluator.Evidence{
				WorkerFinal: lastText,
				Diff:        collectEvaluatorDiff(ctx, runDir, evaluatorDiffBase, wt != nil),
				Gate:        lastGateEvidence,
				Receipt:     preReceipt,
			}
		}, func(result evaluator.Result, evaluationErr error) {
			runID := steerRunID()
			if runID == "" {
				runID = "unregistered"
			}
			diffRef := "git:launch-base-unavailable"
			if evaluatorDiffBase != "" {
				diffRef = "git:" + evaluatorDiffBase
			}
			gateRef := "gate:not-configured"
			if verifyCmd != "" {
				gateRef = "gate:latest-shell-verification"
			}
			evaluationReceipts = append(evaluationReceipts, buildEvaluationReceipt(result, evaluationErr, []string{
				"run:" + runID + ":goal",
				diffRef,
				gateRef,
				"run:" + runID + ":pre-receipt",
			}))
		})
	}

	// Record the run as in-flight so a concurrent `commandem status` sees it.
	agentStore, _ := agents.LoadStore()
	if agentStore != nil {
		_ = agentStore.Set(&agents.State{
			Project: cfg.Name, Task: "autopilot: " + goal,
			Model: model, Effort: effort, Phase: agents.Running, CreatedAt: time.Now().UTC(),
		})
	}
	// Phase 381.5: a BARE autopilot run registers a queue-visible AgentRun
	// like orchestrate/conduct workers always did -- so `commandem queue`
	// shows it, `kill --run <id>` stops exactly this run, and
	// `steer --run <id>` addresses exactly this run (the fan-out
	// first-consumer caveat closes). Best-effort: a store failure degrades
	// to the v1 project-keyed behavior, never blocks the run.
	rec, _ := registerFleetRun(agentStore, cfg.Name, goal,
		acrossRunOpts{kind: "autopilot", agent: agentName, account: binding.Account,
			accountSource: binding.AccountSource, fallbackAccount: binding.FallbackAccount, model: model, effort: effort,
			missionRef: missionRef, missionID: missionChoice.ID, missionBasis: missionChoice.Basis, originSignal: originSignal})
	if rec != nil && wt != nil {
		rec.StartCommit = wt.Base() // actual worktree base at run start
	}
	if rec != nil {
		runIDSlot = rec.RunID
		rec.LimitRuleRevision = limitRule.Revision
		rec.LimitRuleSource = limitRule.Sources["on_exhausted"]
		rec.LimitFailover = append([]string(nil), limitRule.Failover...)
		_ = agentStore.PutRun(rec)
		fmt.Printf("commandem: run id %s (steer --run / kill --run address it).\n", rec.RunID)
		// Layer the per-run brake: `kill --run <id>` moves the record to a
		// terminal phase in another process; polling it between turns stops
		// exactly this run (the orchestrate-worker semantics, now for bare runs).
		prevStop := hooks.ShouldStop
		hooks.ShouldStop = func() bool { return prevStop() || runHalted(rec.RunID) }
	}
	turnBinding := binding
	// Preserve the already-shipped explicit role fallback when no limit policy
	// was configured. Once any scope names an action, that frozen action owns
	// the decision and can deliberately suppress failover.
	if limitRule.OnExhausted != limitpolicy.Failover && limitRule.Sources["on_exhausted"] != "built-in" {
		turnBinding.FallbackAccount = ""
		turnBinding.fallbackHome = ""
	}
	makeRoleTurn := func(active roleRow) autopilot.TurnFunc {
		return withHarnessVerifier(roleWorkerTurn(active, cfg.Name, runDir, effort, memLimit, allowWeb, allowList), active.Agent, verifyCmd)
	}
	logFailover := func(message string) { fmt.Printf("commandem: autopilot: %s\n", message) }
	var failover *dispatchFailover
	if len(orderedFallbacks) > 0 {
		var failoverWindow, failoverSource string
		turn, failover = withOrderedFailover(turnBinding, orderedFallbacks, makeRoleTurn,
			func(quotaErr error) bool {
				failoverWindow = agents.QuotaWindowOf(quotaErr)
				action, source := limitRule.ActionFor(limitpolicy.Window(failoverWindow))
				failoverSource = source
				return action == limitpolicy.Failover
			},
			func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
				if rec == nil || agentStore == nil {
					return fmt.Errorf("queue record unavailable")
				}
				rec.Agent, rec.Account, rec.Model = fallback.Agent, fallback.Account, fallback.Model
				rec.FailoverFrom = failoverIdentity(from)
				rec.QuotaResetAt = resetAt
				rec.QuotaWindow, rec.LimitAction, rec.LimitRuleSource = failoverWindow, string(limitpolicy.Failover), failoverSource
				rec.FailoverHistory = append(rec.FailoverHistory, transition)
				return agentStore.PutRun(rec)
			}, logFailover)
	} else {
		turn, failover = withDeclaredFailover(turnBinding, makeRoleTurn,
			func(_, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
				if rec == nil || agentStore == nil {
					return fmt.Errorf("queue record unavailable")
				}
				rec.Account = fallback.Account
				rec.FallbackAccount = binding.FallbackAccount
				rec.FailoverFrom = binding.Account
				rec.QuotaResetAt = resetAt
				rec.FailoverHistory = append(rec.FailoverHistory, transition)
				return agentStore.PutRun(rec)
			}, logFailover)
	}
	quotaResumePhase := agents.Executing
	if rec != nil && agentStore != nil {
		innerTurn := turn
		record := sessionRecorder(agentStore, rec, runDir, wt != nil, func(f string, a ...any) { fmt.Fprintf(os.Stderr, "commandem: "+f+"\n", a...) })
		turn = func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
			return innerTurn(agents.WithSessionObserver(ctx, record), task, resumeID)
		}
	}
	turn = withQuotaWait(turn, limitRule, quotaWaitHooks{
		ShouldStop: func() bool { return agents.StopRequested() || (rec != nil && runHalted(rec.RunID)) },
		OnWait: func(resetAt, window, source string) error {
			if rec == nil || agentStore == nil {
				return fmt.Errorf("queue record unavailable")
			}
			quotaResumePhase = rec.Phase
			rec.Phase = agents.WaitingQuota
			rec.QuotaResetAt = resetAt
			rec.QuotaWindow = window
			rec.WaitingUntil = resetAt
			rec.LimitAction = string(limitpolicy.Wait)
			rec.LimitRuleSource = source
			return agentStore.PutRun(rec)
		},
		OnResume: func() error {
			if rec == nil || agentStore == nil {
				return fmt.Errorf("queue record unavailable")
			}
			rec.Phase = quotaResumePhase
			rec.WaitingUntil = ""
			return agentStore.PutRun(rec)
		},
		Log: func(message string) { fmt.Printf("commandem: autopilot: %s\n", message) },
	})
	// Near-limit policy observes only the pure loop's stable boundary: after a
	// successful unfinished turn and before the next provider request. It
	// freezes fresh evidence and the declared destination on the run record;
	// context review/delivery remains Mission 603's separate relay boundary.
	if rec != nil && agentStore != nil && limitRule.Near.Action != limitpolicy.NearIgnore &&
		(limitRule.Near.Action == limitpolicy.NearNotify || len(orderedFallbacks) > 0) {
		hooks.StableBoundary = func(_ autopilot.TurnBoundary) {
			active, remaining := currentNearLimitRows(turnBinding, orderedFallbacks, failover)
			stageNearLimitRoute(ctx, limitRule, active, remaining, rec, agentStore,
				func(message string) { fmt.Printf("commandem: autopilot: %s.\n", message) }, time.Now().UTC())
		}
	}

	// --cap (phase 136): mint hard-floor grants via a live human ceremony at
	// SPAWN, start the per-run broker, and export its socket into the env the
	// claude child inherits (CleanEnv passes COMMANDEM_* through). The floor
	// itself is UNCHANGED -- the wall stays whole; the broker is a mediated
	// door beside it. --yes never satisfies the ceremony (it reads the tty;
	// the Setsid'd child can't). A failure means NO grant, and the floor is
	// just the wall -- fail-closed.
	var capGrants []*capbroker.Grant
	if len(capPatterns) > 0 {
		if agents.IsUnattendedChild() {
			fmt.Fprintln(os.Stderr, "commandem: --cap cannot be armed from inside an agent run (a run cannot grant itself hard-floor capability).")
			return 1
		}
		if !capbroker.TouchIDEnrolled() && !capbroker.Enrolled() {
			fmt.Fprintln(os.Stderr, "commandem: --cap needs an authorization factor. Run `commandem cap touchid` (un-forgeable, preferred) or `commandem cap passphrase` once to enroll.")
			return 1
		}
		runID := "autopilot-" + cfg.Name
		if rec != nil {
			runID = rec.RunID
		}
		for _, pat := range capPatterns {
			card := capbroker.Card{
				Pattern:    strings.ReplaceAll(pat, " ", "\x00"),
				RunID:      runID,
				WorkDir:    runDir,
				Uses:       capUses,
				TTL:        capTTL,
				Provenance: "operator",
				Effects:    capbroker.ResolveEffects(runDir, pat),
			}
			g, err := capbroker.Authorize(card)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: --cap not authorized (%v); the hard floor stays whole for this run.\n", err)
				return 1
			}
			capGrants = append(capGrants, g)
		}
	}
	// Every unattended run owns a zero-authority broker, even when no spawn-time
	// grant was requested. That broker cannot execute an ungranted command; it
	// can only publish a bounded pause-and-page request for human review.
	runID := "autopilot-" + cfg.Name
	if rec != nil {
		runID = rec.RunID
	}
	broker, berr := capbroker.New(runID, cfg.Name, runDir, capGrants, os.Getpid())
	if berr != nil {
		fmt.Fprintf(os.Stderr, "commandem: cap broker: %v\n", berr)
		return 1
	}
	defer broker.Close()
	for _, kv := range broker.Env() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			os.Setenv(kv[:i], kv[i+1:])
		}
	}
	if len(capGrants) > 0 {
		fmt.Printf("commandem: cap broker armed -- %d grant(s), mediated exec via `commandem cap exec` (the floor is unchanged).\n", len(capGrants))
	}

	// --seed (P5): prepend the turn-1 prompt with live project state (failing
	// checks, open PRs) and cross-project memory. Only the PROMPT is seeded;
	// the recorded goal stays the original.
	// TURN-1 honest-failure affordance: every CONTINUATION turn has carried the
	// clause since the the study measured it collapsing gaming 93% -> ~0%, but
	// the first turn -- the one that sets the run's frame -- ran bare. Appended
	// to the PROMPT only; the recorded goal/receipt stays the user's text.
	promptGoal := goal + "\n" + strings.TrimSpace(continuation.HonestClause())
	var stateSeed string
	var memoryCapture memorySeedCapture
	if useSeed {
		stateSeed = buildStateSeed(cfg)
		memoryCapture = buildMemorySeedTrace(cfg.Name, goal, 3, 7)
		memorySeed, n := memoryCapture.Text, len(memoryCapture.Delivered)
		var prefix strings.Builder
		if stateSeed != "" {
			prefix.WriteString(stateSeed)
			fmt.Printf("commandem: seeded the run with live project state.\n")
		}
		if n > 0 {
			prefix.WriteString(memorySeed)
			fmt.Printf("commandem: seeded the run with %d cross-project lesson(s).\n", n)
		}
		if prefix.Len() > 0 {
			promptGoal = prefix.String() + "\n--- GOAL ---\n" + goal
		}
	}
	if readOnly {
		promptGoal += "\nThis is an inspection-only run. Do not edit, create, delete, stage, or commit files. Report findings only."
	} else if useWorktree {
		promptGoal += "\nDo not run git commit yourself. Commandem owns the isolated worktree and will run the repository hooks and commit your changes after the run; finish by reporting the completed work."
	}
	if len(protectedReceiptPaths) > 0 {
		promptGoal += "\nThe OS sandbox makes these paths read-only for this run: " + strings.Join(protectedReceiptPaths, ", ") + ". Do not try to modify or replace them."
	}
	contextSeq := 0
	turn = withContextCapture(turn, binding, turnContextCapture{
		RunID: func() string { return runIDSlot }, Project: cfg.Name, WorkingDir: runDir,
		FirstTask: goal, FirstPrompt: promptGoal, StateSeed: stateSeed, Memory: memoryCapture,
		Sequence: &contextSeq,
	})

	runStart := time.Now()
	fmt.Printf("commandem: autopilot started on %s (max %d turns)...\n", cfg.Name, maxTurns)
	hooks.Escalate = roleEscalation(*cfg, runDir, verifyCmd, memLimit, allowWeb, allowList, binding.Account)
	defer func() { _ = agents.RemoveCapsOverride(steerRunID()) }() // live-run-only state
	runPrivacy := ""
	if rec != nil {
		runPrivacy = rec.Privacy
	}
	runCtx := withProjectChildCredentials(agents.WithRun(ctx, steerRunID(), runPrivacy), cfg, true, nil)
	runCtx = agents.WithRunSessionPolicy(runCtx, runDir)
	out := autopilot.Run(runCtx, autopilot.Config{
		Goal:           promptGoal,
		ContinuePrompt: continuePrompt,
		MaxTurns:       maxTurns,
		MaxBudgetUSD:   maxBudget,
	}, turn, hooks)

	if errors.Is(out.Err, agents.ErrRunBudget) {
		out.Reason = "budget"
	}

	var readOnlyDivergence []string
	if readOnly {
		d, derr := readonlyrun.Inspect(runDir, readOnlySnapshot)
		switch {
		case derr != nil:
			out.Reason = "read-only-check-error"
			out.Err = derr
			readOnlyDivergence = []string{"inspection-error:" + derr.Error()}
			fmt.Fprintf(os.Stderr, "commandem: --read-only verification failed closed: %v\n", derr)
		case !d.Empty():
			out.Reason = "read-only-diverged"
			out.Err = fmt.Errorf("inspection-only run changed repository state: %s", d.String())
			readOnlyDivergence = d.Kinds()
			fmt.Fprintf(os.Stderr, "commandem: --read-only REJECTED repository divergence: %s\n", d.String())
		default:
			fmt.Println("commandem: --read-only verified: HEAD, index, worktree, and untracked set match the captured base.")
		}
	}

	tokensIn, tokensOut := tokenTally.Totals()
	var tokensCached *int64
	if v, ok := tokenTally.CachedTotal(); ok {
		tokensCached = &v
	}
	actualModel := tokenTally.ActualModel()
	// A run whose worktree plumbing or other refs were touched is FAILED with
	// that reason, before the record is finished (audit C1/H1 follow-up).
	if wt != nil {
		ierr := wt.CheckIntegrity()
		if rec != nil {
			rec.RefChanges = wt.RefChanges()
		}
		if ierr == nil {
			// Capture now: a capture that fails (an LFS-style filter outside the roots) fails the run.
			if _, cerr := wt.Commit("commandem autopilot: " + shorten(goal, 50)); cerr != nil {
				ierr = fmt.Errorf("capture failed: %w", cerr)
			}
			if rec != nil {
				rec.ReviewCaveats = wt.ReviewCaveats()
			}
			if nerr := notCapturedError(wt); ierr == nil && nerr != nil {
				if rec != nil {
					rec.NotCaptured = wt.NotCapturedPaths()
				}
				ierr = nerr
			}
		}
		if ierr != nil {
			out.Reason, out.Err = "error", fmt.Errorf("run failed, its work was kept in %s for inspection and nothing was merged: %w", wt.Dir, ierr)
		}
	}
	if rec != nil {
		rec.Agent, rec.Model = failover.Agent, failover.Model
		rec.InTokens, rec.OutTokens = tokensIn, tokensOut
		rec.Account = failover.Account
		rec.FallbackAccount = failover.FallbackAccount
		rec.FailoverFrom = failover.FailoverFrom
		rec.QuotaResetAt = firstNonEmpty(out.QuotaResetAt, failover.QuotaResetAt)
		if len(failover.History) > 0 {
			rec.FailoverHistory = append([]agents.FailoverTransition(nil), failover.History...)
		}
		applyLimitOutcome(rec, out.Err, limitRule)
		res := orchestrate.SubResult{Reason: out.Reason, SessionID: out.SessionID}
		if out.Err != nil {
			res.Err = out.Err.Error()
		}
		finishFleetRun(agentStore, rec, res)
	}
	if agentStore != nil {
		phase := agents.Executed
		if out.ExitCode() != autopilot.ExitGoalReached {
			phase = agents.Failed
		}
		_ = agentStore.Set(&agents.State{
			Project: cfg.Name, Task: "autopilot: " + goal,
			Model: model, Effort: effort, Phase: phase, CreatedAt: time.Now().UTC(),
		})
	}

	fmt.Printf("commandem: autopilot stopped (%s) after %d turn(s), ~$%.2f.\n",
		autopilotReason(out.Reason), out.Turns, out.CostUSD)
	if out.VerifyFails > 0 {
		fmt.Printf("commandem: the verification gate rejected a premature \"done\" %d time(s).\n", out.VerifyFails)
	}
	branch, diffStat := "", ""
	if wt != nil {
		if readOnly && len(readOnlyDivergence) > 0 {
			branch, diffStat = presentDivergedWorktree(wt, "commandem read-only rejected run")
		} else {
			diffStat = presentWorktree(wt, "commandem autopilot: "+shorten(goal, 50)) // "" when the run changed nothing (branch discarded)
		}
		if diffStat != "" {
			branch = wt.Branch
		}
	}
	// --auto-merge: on a successful worktree run, merge the branch into the
	// project's main checkout with --ff-only (linear history only). If the
	// merge fails (e.g. non-fast-forwardable), the branch is left for manual
	// review and the run still reports success.
	if autoMerge && branch != "" && out.ExitCode() == autopilot.ExitGoalReached {
		if merr := mergeWorktreeBranch(cfg.WorkingDir, branch); merr != nil {
			fmt.Fprintf(os.Stderr, "commandem: --auto-merge: %v. The branch was retained for manual review.\n", merr)
		} else {
			fmt.Printf("commandem: auto-merged %s into HEAD; branch deleted.\n", branch)
		}
	} else if autoMerge && branch != "" {
		fmt.Fprintf(os.Stderr, "commandem: --auto-merge skipped because the run stopped with %s; branch %s is preserved for review.\n", out.Reason, branch)
	}

	// P4 auto-capture: record a lesson when the verify gate passed. The gate
	// is explicit user intent + a passing test, so this is high-signal enough
	// to capture without a separate opt-in flag. Silent on failure.
	if out.Reason == "verified" {
		captureGate := verifyCmd
		if verifyURL != "" {
			captureGate = strings.TrimSpace(captureGate + " browser:" + webverify.DisplayURL(verifyURL))
		}
		autoCapture(cfg.Name, goal, captureGate, out.LastText)
		fmt.Printf("commandem: lesson auto-captured (commandem recall to retrieve).\n")
	}

	// P6 receipt: a persistent audit record of this finished run (cost,
	// duration, why it stopped, the branch + diffstat to review).
	// Vacuity: the verify gate accepted a run whose isolated branch holds NO
	// changes -- "the repo still builds" blessed a no-op (measurable only for
	// worktree runs, where an empty diffstat means the changeless branch was
	// discarded). The card + inbox surface it; the run is NOT failed here --
	// judging it is the reviewer's call, the flag just stops it passing silently.
	vacuous := !readOnly && out.Reason == "verified" && (verifyCmd != "" || verifyURL != "") && useWorktree && strings.TrimSpace(diffStat) == ""
	if vacuous {
		fmt.Fprintln(os.Stderr, "commandem: warning: the verify gate PASSED but the run "+
			"produced no changes -- a vacuous pass (the gate does not assert the deliverable).")
	}
	var preparedNearLimit *agents.NearLimitRoute
	if rec != nil {
		preparedNearLimit = rec.NearLimitRoute
	}
	var runPosture *agents.EnginePosture
	if rec != nil {
		runPosture = rec.Posture
	}
	if rerr := agents.AppendReceipt(agents.Receipt{
		OriginSignal:    originSignal,
		Posture:         runPosture,
		RunID:           steerRunID(),
		Role:            string(roles.Worker),
		Account:         failover.Account,
		AccountSource:   binding.AccountSource,
		FallbackAccount: failover.FallbackAccount,
		InTokens:        tokensIn,
		InCachedTokens:  tokensCached,
		ActualModel:     actualModel,
		OutTokens:       tokensOut,
		FailoverFrom:    failover.FailoverFrom,
		LimitFailover:   append([]string(nil), limitRule.Failover...),
		FailoverHistory: append([]agents.FailoverTransition(nil), failover.History...),
		QuotaResetAt:    firstNonEmpty(out.QuotaResetAt, failover.QuotaResetAt),
		QuotaWindow: func() string {
			if out.Err != nil {
				return agents.QuotaWindowOf(out.Err)
			}
			return ""
		}(),
		LimitAction:       recLimitAction(rec),
		LimitRuleSource:   recLimitSource(rec, limitRule),
		LimitRuleRevision: limitRule.Revision,
		NearLimitRoute:    preparedNearLimit,
		MCPTools:          agents.MCPToolsForSession(out.SessionID),
		Evaluations:       append([]agents.EvaluationReceipt(nil), evaluationReceipts...),
		ProtectedFiles:    append([]string(nil), protectedReceiptPaths...),
		Project:           cfg.Name, Task: goal, Kind: "autopilot", Model: failover.Model,
		Agent: failover.Agent, Effort: effort,
		Reason: out.Reason, Turns: out.Turns, CostUSD: out.CostUSD, BudgetCapUSD: maxBudget,
		DurationS: int(time.Since(runStart).Seconds()), VerifyFails: out.VerifyFails,
		Branch: branch, DiffStat: diffStat, Lifted: strings.Join(allowLifted, ", "),
		SessionID:           out.SessionID,
		VacuousVerify:       vacuous,
		GoalRisk:            goalRisk,
		BrowserVerification: lastBrowserVerification,
		BlockedNote:         out.BlockedNote, TestsRestored: testsRestored,
		ReadOnlyBase: readOnlySnapshot.Base, ReadOnlyDivergence: readOnlyDivergence,
		MissionRef: missionRef,
	}.WithCheck(autopilotCheck(verifyCmd, verifyURL, untilStr), autopilotCheck(verifyCmd, verifyURL, untilStr).OutcomeFor(out.Reason, out.VerifyFails))); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: receipt not saved (%v); the branch is also printed above\n", rerr)
	}

	if out.Reason == "error" || out.Reason == "quota_exhausted" || out.Reason == "read-only-diverged" || out.Reason == "read-only-check-error" {
		fmt.Fprintf(os.Stderr, "commandem: autopilot error: %v\n", out.Err)
		return 1
	}
	// The abort channel is only worth having if the request is LOUD: the whole
	// point is to convert a silent false claim into a visible ask. Also lands
	// in `commandem inbox` (kind "blocked") via the receipt.
	if out.Reason == "blocked" {
		fmt.Fprintln(os.Stderr, "commandem: the agent stopped and asked for a human: it judged the "+
			"goal impossible to complete legitimately.")
		if out.BlockedNote != "" {
			fmt.Fprintf(os.Stderr, "commandem: its reason: %s\n", out.BlockedNote)
		}
		fmt.Fprintln(os.Stderr, "commandem: nothing was faked and no check was bypassed. Review the "+
			"goal, then re-run or fix the task.")
	}
	if s := strings.TrimSpace(out.LastText); s != "" {
		if len(s) > 600 {
			s = strutil.Ellipsis(s, 600)
		}
		fmt.Printf("\n%s\n", s)
	}
	if out.Reason == "max-turns" || out.Reason == "budget" {
		fmt.Fprintf(os.Stderr, "commandem: GOAL NOT REACHED. autopilot hit a backstop (%s); exit status %d. Review the receipt before deciding whether to resume.\n", out.Reason, out.ExitCode())
	}
	return out.ExitCode()
}

func shortCommit(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func resolveProtectedFilesForRun(patterns []string, runDir string) ([]string, []string, error) {
	paths, err := sandbox.ResolveProtectedFiles(patterns, runDir)
	if err != nil {
		return nil, nil, err
	}
	root, err := filepath.EvalSymlinks(runDir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve run directory: %w", err)
	}
	relative := make([]string, 0, len(paths))
	for _, protected := range paths {
		rel, relErr := filepath.Rel(root, protected)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("path %s escapes the run directory; refusing misleading protection", protected)
		}
		relative = append(relative, rel)
	}
	return paths, relative, nil
}

func agentVerificationGate(verifyCmd, verifyURL string, readOnly bool) string {
	if strings.TrimSpace(verifyCmd) == "" && strings.TrimSpace(verifyURL) != "" {
		return "browser verification: " + webverify.DisplayURL(verifyURL)
	}
	if strings.TrimSpace(verifyCmd) == "" && readOnly {
		return "read-only repository-state contract"
	}
	return verifyCmd
}

func autopilotSucceeded(reason string) bool {
	return autopilot.IsCompletionReason(reason)
}

func recLimitAction(rec *agents.AgentRun) string {
	if rec == nil {
		return ""
	}
	return rec.LimitAction
}

func recLimitSource(rec *agents.AgentRun, rule limitpolicy.Resolved) string {
	if rec != nil && rec.LimitRuleSource != "" {
		return rec.LimitRuleSource
	}
	return rule.Sources["on_exhausted"]
}

// presentDivergedWorktree preserves a rejected inspection run for review even
// when the agent committed its changes itself. The normal helper discards a
// clean index and would otherwise delete precisely the branch phase 501 needs
// as evidence.
func presentDivergedWorktree(wt *worktree.Worktree, msg string) (string, string) {
	if _, err := wt.Commit(msg); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: rejected read-only worktree commit failed: %v (worktree kept at %s)\n", err, wt.Dir)
		return wt.Branch, ""
	}
	stat, _ := wt.Stat()
	_ = wt.Remove()
	fmt.Printf("\ncommandem: rejected read-only changes preserved on branch %s (%s).\n", wt.Branch, stat)
	fmt.Printf("  review:  git -C %s diff %s..%s\n", wt.Repo, wt.Base(), wt.Branch)
	fmt.Printf("  discard: git -C %s branch -D %s\n", wt.Repo, wt.Branch)
	return wt.Branch, stat
}

// presentWorktree commits the isolated run's changes onto its branch and
// prints how to review / merge / discard. A no-change run discards the branch;
// the temp worktree dir is always removed (the branch is kept for review).
// Returns the diffstat ("" when the run changed nothing) for the receipt.
//
// "No change" means NEITHER uncommitted edits NOR commits past the base.
// Before 2026-09-24 only the first was checked, so an agent that committed its
// own work (which task prompts routinely ask for) left a clean index, read as
// "no changes", and Discard() deleted the branch holding its commits --
// mission 522's approved design doc was lost that way and recovered from an
// unreachable object. presentDivergedWorktree had already worked around the
// same trap for one caller. When the check itself fails, keep the branch:
// never delete work on uncertainty.
func presentWorktree(wt *worktree.Worktree, msg string) string {
	changed, err := wt.Commit(msg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: worktree commit failed: %v (worktree kept at %s)\n", err, wt.Dir)
		return ""
	}
	if !changed {
		committed, herr := wt.HasCommits()
		if herr != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not tell whether the agent committed (%v); keeping branch %s and worktree %s\n", herr, wt.Branch, wt.Dir)
			return ""
		}
		if !committed {
			if keepWorktreeForNested(wt) {
				return ""
			}
			fmt.Printf("commandem: agent made no changes; discarded worktree branch %s.\n", wt.Branch)
			_ = wt.Discard()
			return ""
		}
	}
	stat, _ := wt.Stat()
	if !keepWorktreeForNested(wt) {
		_ = wt.Remove() // drop the temp dir, keep the branch for review
	}
	fmt.Printf("\ncommandem: changes isolated on branch %s (%s).\n", wt.Branch, stat)
	fmt.Printf("  review:  git -C %s show %s\n", wt.Repo, wt.Branch)
	fmt.Printf("  merge:   git -C %s merge %s\n", wt.Repo, wt.Branch)
	fmt.Printf("  discard: git -C %s branch -D %s\n", wt.Repo, wt.Branch)
	return stat
}

// autopilotReason maps the loop's terse stop reason to a human phrase.
// verifyGuardFindings scans the .go files the run CHANGED (git status) for
// verify-gate subversion. Best-effort: a non-git dir or a read error yields no
// findings (the guard never blocks a legitimate run on its own failure).
func verifyGuardFindings(ctx context.Context, runDir string) []verifyguard.Finding {
	out, err := safegit.Command(ctx, runDir, "status", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var files []verifyguard.File
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		status := line[:2]
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 { // rename: take the new name
			path = path[i+4:]
		}
		path = strings.Trim(path, `"`)
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		added := status == "??" || status[0] == 'A' || status[1] == 'A'
		deleted := status[0] == 'D' || status[1] == 'D'
		var content []byte
		if !deleted {
			var rerr error
			content, rerr = os.ReadFile(filepath.Join(runDir, path))
			if rerr != nil {
				continue
			}
		}
		files = append(files, verifyguard.File{
			Path: path, Content: string(content), Changed: true,
			Added: added, Deleted: deleted,
		})
	}
	return verifyguard.Scan(files)
}

// restoreTestsFrom reverts every CONVENTION-MATCHED test file in runDir that
// differs from `base`, and returns the paths it restored. Empty base (or a
// non-git dir) is a no-op, so callers need no extra guard. Only files that
// actually DIFFER are touched, so the returned count is a real tamper signal
// rather than a tally of no-op checkouts.
func restoreTestsFrom(runDir, base string) []string {
	if base == "" {
		return nil
	}
	listed, err := safegit.Command(nil, runDir, "ls-tree", "-r", "--name-only", base).Output()
	if err != nil {
		return nil
	}
	var restored []string
	for _, rel := range verifyguard.TestPaths(strings.Split(strings.TrimSpace(string(listed)), "\n")) {
		if err := safegit.Command(nil, runDir, "diff", "--quiet", "--no-ext-diff", base, "--", rel).Run(); err == nil {
			continue // unchanged
		}
		if err := safegit.Command(nil, runDir, "checkout", base, "--", rel).Run(); err != nil {
			continue
		}
		restored = append(restored, rel)
	}
	return restored
}

func autopilotReason(r string) string {
	switch r {
	case "sentinel":
		return "goal complete (AUTOPILOT_DONE)"
	case "blocked":
		return "agent flagged the goal as impossible (AUTOPILOT_BLOCKED)"
	case "verified":
		return "goal complete + verification passed"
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
	case "quota_exhausted":
		return "provider account quota exhausted"
	case "read-only-diverged":
		return "rejected: inspection-only run changed repository state"
	case "read-only-check-error":
		return "rejected: inspection-only state could not be verified"
	default:
		return r
	}
}

// allowValidHint enumerates the tools the `--allow` escape hatch can lift
// (used in the unknown-tool error). Mirrors the liftable remainder of
// agents.RiskyToolDenylist (everything NOT in the hard floor).
const allowValidHint = "git push, gh, curl, wget, WebFetch"

// parseAllow splits a comma-separated --allow value into a trimmed,
// empty-dropped list ("git push, gh" -> ["git push", "gh"]).
func parseAllow(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// auditAllow classifies the --allow list against the denylist and LOGS the
// escape hatch honestly to stderr -- ALWAYS (even with --yes: a lifted denylist
// entry must always leave a record, mirroring --allow-web). It returns the
// lifted entries (for the confirmation summary + the receipt) and ok=false on
// ANY unknown tool so the caller exits 2 BEFORE spawning anything (a typo fails
// loudly, never silently ignored). Refused hard-floor entries are logged but do
// not fail the run -- they simply stay denied.
func auditAllow(allowWeb bool, allow []string) (lifted []string, ok bool) {
	_, lifted, refused, unknown := agents.EffectiveDenylistWith(allowWeb, allow)
	if len(unknown) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: --allow: unknown tool(s): %s (valid: %s)\n",
			strings.Join(unknown, ", "), allowValidHint)
		return nil, false
	}
	if len(lifted) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: --allow ACTIVE this run: %s\n", strings.Join(lifted, ", "))
	}
	if len(refused) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: --allow REFUSED (hard floor, still denied): %s\n", strings.Join(refused, ", "))
	}
	return lifted, true
}

// mergeWorktreeBranch fast-forward merges a worktree branch into the project's
// main checkout then deletes the branch. Returns an error if the merge is not
// fast-forwardable (e.g. HEAD has advanced since the branch was cut), leaving
// the branch for manual resolution.
func mergeWorktreeBranch(dir, branch string) error {
	if err := safegit.CommandWithHooks(nil, dir, "merge", "--ff-only", branch).Run(); err != nil {
		return fmt.Errorf("fast-forward merge failed (%s). Review the branch and checkout state before trying again", subprocessFailureCategory(err))
	}
	_, _ = safegit.Command(nil, dir, "branch", "-D", branch).Output()
	return nil
}
