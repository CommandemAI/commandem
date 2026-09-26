package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	continuationpkg "github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

// defaultNudge keeps a stalled session moving WITHOUT fabricating a decision on
// your behalf: it asks the agent to continue, and to surface a blocker rather
// than guessing. A substantive answer to an agent's question is deliberately
// NOT auto-generated -- pass an explicit message (or use `commandem suggest
// --reply` to pick one) when you want to actually answer.
const defaultNudge = "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing."

// lastChatSession is the claude session id commandem's chat proxy last ran for a
// project (recorded only when a real user turn was sent), or "" if none.
func lastChatSession(projectName string) string {
	as, err := agents.LoadStore()
	if err != nil || as == nil {
		return ""
	}
	if st := as.Get(projectName); st != nil {
		return st.LastChatSession
	}
	return ""
}

// cmdNudge auto-continues a STALLED session that commandem OWNS: it resumes the
// session id and sends a bounded continuation, reusing the autopilot
// guardrails (the RiskyToolDenylist floor + per-turn quota flock via RunTurn,
// the `commandem kill` stop sentinel, turn/budget caps). It REFUSES an external
// session -- commandem holds no stdin handle across the OS boundary and claude
// won't --resume a live-held session, so external sessions are adopt-only
// (`commandem chat`). This is the one new autonomy: OFF by default (nothing nudges
// unless you run it), confirm-once unless --yes, one-shot unless --watch.
func cmdNudge(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem nudge <pattern> [\"message\"]")
		return 2
	}
	yes, _ := cmd.Flags().GetBool("yes")
	useLLM, _ := cmd.Flags().GetBool("llm")
	watch, _ := cmd.Flags().GetBool("watch")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	accountName, _ := cmd.Flags().GetString("account")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")

	cfg, code := resolveConfig(args[0])
	if code != 0 {
		return code
	}
	selected, err := resolveDispatchAccount("claude", accountName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}

	// Ownership gate: commandem can nudge only a session it can resume by id (its
	// last chat here IS the newest transcript). External / absent -> adopt-only.
	owned := claude.OwnedSessionIDAt(selected.Home, cfg.WorkingDir, lastChatSession(cfg.Name))
	if owned == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: no polaris-owned session to nudge in %s -- it's external (raw claude / an IDE) or absent.\n"+
				"Adopt or interact with it via `commandem chat %s`.\n", cfg.Name, cfg.Name)
		return 1
	}

	// An explicit message overrides the composed continuation.
	continuation := strings.TrimSpace(strings.Join(args[1:], " "))
	kindLabel := ""
	// Outcome-instrument inputs, derived from the SAME tail the composer reads
	// (never a second transcript pass). Defaults are the honest ones for an
	// explicit message: the words are the user's, nothing was classified.
	composer, kindName, state := "custom", "custom", "unknown"
	turnDidWorkBefore := false
	if continuation == "" {
		composer = "composed"
		// STATE-AWARE continuation (parity with the app's auto-continue): read
		// the session's tail (seek-read, sessions run 100MB+), carry the
		// standing goal, classify the agent's last reply. Falls back to the
		// legacy generic line if the transcript is unreadable.
		continuation = defaultNudge
		if p, ok := claude.SessionPathAt(selected.Home, cfg.WorkingDir, owned); ok {
			turns := claude.TailTurns(p, 40)
			goal, lastAssistant := "", ""
			for i := len(turns) - 1; i >= 0; i-- {
				tn := turns[i]
				// The goal is the last REAL human message. Transcripts carry
				// tool results as user-role turns rendered as "[tool_result]"
				// placeholders (the live preview surfaced exactly that as the
				// "standing request"), and auto-continue markers start "⟳" --
				// skip both.
				if goal == "" && tn.Role == "user" && !strings.HasPrefix(tn.Text, "⟳") &&
					!(strings.HasPrefix(tn.Text, "[") && strings.HasSuffix(strings.TrimSpace(tn.Text), "]")) {
					goal = tn.Text
				}
				if lastAssistant == "" && tn.Role == "assistant" {
					lastAssistant = tn.Text
				}
			}
			if goal != "" || lastAssistant != "" {
				kind, composed := continuationpkg.Compose(goal, lastAssistant)
				if useLLM {
					// Opt-in FREE-ONLY generation (the suggest --reply
					// doctrine: a per-invocation nicety must never silently
					// spend cloud quota). The deterministic composition is
					// both the prompt scaffold and the fallback.
					if gen := llmContinuation(goal, lastAssistant); gen != "" {
						composed = gen
						kind = continuationpkg.Kind("llm")
					}
				}
				continuation = composed
				kindLabel = " [" + kind.Label() + "]"
				kindName = string(kind)
			}
			state = nudgeSessionState(turns, goal, continuationpkg.Tail(lastAssistant), owned, time.Now())
			turnDidWorkBefore = tailDidWork(turns)
		}
	}

	if maxTurns < 1 {
		maxTurns = 1
	}
	turns := 1
	if watch {
		turns = maxTurns
	}

	if !yes {
		fmt.Printf("Nudge %s (resume session %s)?%s\n  message: %s\n",
			cfg.Name, shortID(owned), kindLabel, truncate(continuation, 100))
		if watch {
			fmt.Printf("  mode: --watch, up to %d turns, budget $%.0f (`commandem kill` stops it)\n",
				turns, maxBudget)
		}
		fmt.Print("Continue? [y/N] ")
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 0
		}
	}

	ctx := context.Background()
	memLimit := resolveMemLimit(cfg)
	resumeID := owned
	task := continuation
	var totalCost float64
	sent := 0
	runFailed := false
	var runStore *agents.Store
	var runRecord *agents.AgentRun
	limitRule := limitpolicy.Resolved{}
	if watch {
		prefs, err := support.LoadPreferences()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: load limit settings: %v\n", err)
			return 1
		}
		projectLimits := cfg.Limits
		if live, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
			projectLimits = live.Limits
		}
		// --watch is itself an instruction to keep this bounded loop alive.
		// Its documented --wait-quota default therefore applies even when the
		// user did not repeat the flag; the old Changed-only branch displayed a
		// 6h default while silently resolving the normal stop policy instead.
		session := limitpolicy.Session{
			OnExhausted: string(limitpolicy.Wait),
			WaitMax:     waitQuota.String(),
		}
		limitRule, err = limitpolicy.Resolve(prefs.Limits, projectLimits, session)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve limit policy: %v\n", err)
			return 2
		}
		runStore, err = agents.LoadStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: agent store unavailable; refusing an invisible --watch run: %v\n", err)
			return 1
		}
		now := time.Now().UTC()
		runRecord = &agents.AgentRun{
			Agent: "claude", Account: selected.Name, RunID: agents.NewRunID(), Project: cfg.Name,
			Task: continuation, Kind: "nudge", Mode: "bypassPermissions", Model: model, Effort: effort,
			Phase: agents.Executing, Unattended: true, PID: os.Getpid(), ProcStarted: agents.ProcLstart(os.Getpid()),
			EnqueuedAt: now, StartedAt: now, LimitRuleRevision: limitRule.Revision,
			LimitRuleSource: limitRule.Sources["on_exhausted"], LimitFailover: append([]string(nil), limitRule.Failover...),
		}
		if err := runStore.PutRun(runRecord); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: persist nudge run: %v\n", err)
			return 1
		}
	}
	for i := 0; i < turns; i++ {
		remaining := turns - i - 1
		outcome := AutoContinueOutcome{
			Project:           cfg.Name,
			SessionID:         resumeID,
			Source:            "cli",
			Composer:          composer,
			Kind:              kindName,
			State:             state,
			TurnDidWorkBefore: turnDidWorkBefore,
			Remaining:         remaining,
			DecisionSource:    "rule",
		}
		if agents.StopRequested() || (runRecord != nil && runHalted(runRecord.RunID)) {
			fmt.Println("commandem: stopped (`commandem kill`).")
			outcome.Decision, outcome.HaltReason = "halt_waiting", "kill"
			appendAutoContinueOutcome(outcome)
			break
		}
		if maxBudget > 0 && totalCost >= maxBudget {
			fmt.Printf("commandem: budget cap $%.2f reached after %d turn(s).\n", maxBudget, sent)
			outcome.Decision, outcome.HaltReason = "halt_done", "cap"
			appendAutoContinueOutcome(outcome)
			break
		}
		outcome.Decision = "continue"
		waitedForQuota := false
		turnStart := time.Now()
		// RunTurn applies the RiskyToolDenylist floor + the per-turn single-flight
		// quota flock; allowWeb=false and a nil allowlist keep the full floor.
		turn := autopilot.TurnFunc(func(ctx context.Context, task, resume string) (string, string, float64, error) {
			return agents.RunTurnWithAccount(
				ctx, cfg.WorkingDir, task, "bypassPermissions", model, effort, resume, memLimit, false, nil, selected.Name, selected.Home)
		})
		if runRecord != nil {
			turn = withQuotaWait(turn, limitRule, quotaWaitHooks{
				ShouldStop: func() bool { return agents.StopRequested() || runHalted(runRecord.RunID) },
				OnWait: func(resetAt, window, source string) error {
					waitedForQuota = true
					runRecord.Phase = agents.WaitingQuota
					runRecord.QuotaResetAt, runRecord.QuotaWindow, runRecord.WaitingUntil = resetAt, window, resetAt
					runRecord.LimitAction, runRecord.LimitRuleSource = string(limitpolicy.Wait), source
					if err := runStore.PutRun(runRecord); err != nil {
						return err
					}
					pause := outcome
					pause.Decision, pause.HaltReason = "halt_waiting", "quota"
					appendAutoContinueOutcome(pause)
					return nil
				},
				OnResume: func() error {
					runRecord.Phase, runRecord.WaitingUntil = agents.Executing, ""
					if err := runStore.PutRun(runRecord); err != nil {
						return err
					}
					wake := outcome
					wake.Decision, wake.ResumedAfter = "resume", "quota"
					appendAutoContinueOutcome(wake)
					return nil
				},
				Log: func(message string) { fmt.Fprintf(os.Stderr, "commandem: nudge: %s\n", message) },
			})
		}
		result, session, cost, err := turn(ctx, task, resumeID)
		totalCost += cost
		outcome.ConsultCostUSD = 0
		if err != nil {
			if runRecord != nil {
				applyLimitOutcome(runRecord, err, limitRule)
			}
			outcome.Decision, outcome.HaltReason = "fallback", "error"
			if waitedForQuota {
				if _, _, _, exhausted := agents.QuotaDetails(err); exhausted {
					outcome.Decision, outcome.HaltReason = "halt_waiting", "quota"
				}
			}
			appendAutoContinueOutcome(outcome)
			if strings.Contains(err.Error(), "No conversation found") {
				fmt.Fprintf(os.Stderr,
					"commandem: session %s is live-held (an active chat?), so it can't be resumed to nudge.\n"+
						"Interact with it directly via `commandem chat %s`.\n", shortID(owned), cfg.Name)
				if sent == 0 {
					runFailed = true
					if runRecord != nil {
						runRecord.Phase, runRecord.Err, runRecord.Reason, runRecord.EndedAt = agents.Failed, err.Error(), "session_unavailable", time.Now().UTC()
						_ = runStore.PutRun(runRecord)
					}
					return 1
				}
				break
			}
			fmt.Fprintf(os.Stderr, "commandem: nudge turn failed: %v\n", err)
			runFailed = true
			if sent == 0 {
				if runRecord != nil {
					reason := "error"
					if _, _, _, exhausted := agents.QuotaDetails(err); exhausted {
						reason = "quota_exhausted"
					}
					runRecord.Phase, runRecord.Err, runRecord.Reason, runRecord.EndedAt = agents.Failed, err.Error(), reason, time.Now().UTC()
					_ = runStore.PutRun(runRecord)
				}
				return 1
			}
			break
		}
		sent++
		fmt.Printf("commandem: nudged %s (turn %d) -- %s\n", cfg.Name, sent, oneLine(truncate(result, 200)))
		// next_turn is the half that makes the log EVIDENCE rather than a
		// record of intent: it is filled from the turn this continuation
		// produced, and left null when the transcript could not be read (an
		// absent measurement, never a fabricated zero).
		if n, ok := countToolUsesAfter(selected.Home, cfg.WorkingDir, session, turnStart); ok {
			outcome.NextTurn = &AutoContinueNextTurn{
				ToolUses:  n,
				DurationS: time.Since(turnStart).Seconds(),
			}
		}
		if autopilot.ContainsSentinel(result) {
			outcome.HaltReason = "done_phrase"
		}
		appendAutoContinueOutcome(outcome)
		resumeID = session
		if autopilot.ContainsSentinel(result) {
			fmt.Println("commandem: agent signaled done.")
			break
		}
		task = "Please continue." // keep subsequent --watch turns moving
	}
	if runRecord != nil && !runHalted(runRecord.RunID) && !runFailed {
		runRecord.Phase, runRecord.Reason, runRecord.EndedAt = agents.Done, "done", time.Now().UTC()
		_ = runStore.PutRun(runRecord)
	}
	fmt.Printf("commandem: nudged %s %d turn(s), cost ~$%.4f.\n", cfg.Name, sent, totalCost)
	return 0
}

// llmContinuation asks a FREE provider (on-device apple / local server) for a
// 1-2 sentence targeted continuation. "" on any failure or when only paid
// providers are available -- the deterministic composition then stands.
func llmContinuation(goal, lastAssistant string) string {
	prov, ok := freeProvider()
	if !ok {
		fmt.Fprintln(os.Stderr, "commandem: --llm: no free provider (apple/local) available; using the composed prompt")
		return ""
	}
	tail := continuationpkg.Tail(lastAssistant)
	prompt := "You write the next instruction for a coding agent mid-task. " +
		"The user's standing request: " + goal + "\n" +
		"The agent's last reply (tail): " + tail + "\n" +
		"Write ONE short instruction (1-2 sentences) telling the agent the most useful next action. " +
		"Never invent decisions the user must make; if the agent is blocked on the user, tell it to state concisely what it needs. " +
		"Reply with just the instruction."
	out, err := prov.Query(prompt, 300) // short instruction; small output cap
	out = strings.TrimSpace(out)
	if err != nil || out == "" || len(out) > 600 {
		return ""
	}
	return out
}
