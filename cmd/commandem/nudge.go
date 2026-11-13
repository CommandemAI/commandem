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
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	codexsource "github.com/CommandemAI/commandem/internal/sources/codex"
	geminisource "github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/support"
)

// defaultNudge keeps a stalled session moving WITHOUT fabricating a decision on
// your behalf: it asks the agent to continue, and to surface a blocker rather
// than guessing. A substantive answer to an agent's question is deliberately
// NOT auto-generated -- pass an explicit message (or use `commandem suggest
// --reply` to pick one) when you want to actually answer.
const defaultNudge = "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing."

// lastChatSessionForAgent is the session id commandem's chat proxy (claude's
// persistent stream-json process, or a non-claude resume-per-turn proxy) last
// ran for a project on the given agent/account, recorded only when a real
// user turn was sent, or "" if none. Keyed via agents.ChatSessionStoreKey,
// whose claude branch is byte-identical to the bare project-name key nudge
// always used, so existing persisted state keeps resolving unchanged.
func lastChatSessionForAgent(projectName, agent, account string) string {
	as, err := agents.LoadStore()
	if err != nil || as == nil {
		return ""
	}
	if st := as.Get(agents.ChatSessionStoreKey(projectName, agent, account)); st != nil {
		return st.LastChatSession
	}
	return ""
}

// goalAndLastAssistantFrom extracts the standing goal (the last REAL human
// message) and the agent's last reply from a provider's own turn/message
// type, via a caller-supplied (Role, Text) accessor -- claude.Turn,
// codexsource.HistoryMessage, geminisource.HistoryMessage, and
// localchat.Msg are four distinct structs from four packages this one
// doesn't own, so a generic accessor beats duplicating this loop four times.
// Transcripts render a tool result as a bracketed "[tool_result]"
// placeholder and an auto-continue marker starts "⟳" -- both are skipped
// when hunting the standing goal, the same skip the composer and
// snapshot.tailInputs already apply.
func goalAndLastAssistantFrom[T any](turns []T, roleText func(T) (string, string)) (goal, lastAssistant string) {
	for i := len(turns) - 1; i >= 0; i-- {
		role, text := roleText(turns[i])
		if goal == "" && role == "user" && !strings.HasPrefix(text, "⟳") &&
			!(strings.HasPrefix(text, "[") && strings.HasSuffix(strings.TrimSpace(text), "]")) {
			goal = text
		}
		if lastAssistant == "" && role == "assistant" {
			lastAssistant = text
		}
	}
	return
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
	agentName, _ := cmd.Flags().GetString("agent")
	agentName = strings.ToLower(strings.TrimSpace(agentName))
	if agentName == "" {
		agentName = "claude"
	}

	cfg, code := resolveConfig(args[0])
	if code != 0 {
		return code
	}
	selected, err := resolveDispatchAccount(agentName, accountName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}

	// Ownership gate: commandem can nudge only a session it can verify as its
	// own. Claude keeps its ORIGINAL, stricter test: its last-known chat
	// session must be the project's CURRENT newest transcript on disk -- the
	// guard against resuming a stale conversation while claude, uniquely,
	// might be holding a NEWER one live (claude refuses to --resume a session
	// another process holds open). A non-claude agent has no such live-held
	// concurrency risk (chat.go's resume-per-turn model: every turn is a
	// fresh, short-lived invocation, never a held process), so the same bar
	// the runner's queued-recovery path already applies is enough here too:
	// the exact session id must be readable from THIS Profile/working dir.
	var owned string
	if agentName == "claude" {
		owned = claude.OwnedSessionIDAt(selected.Home, cfg.WorkingDir, lastChatSessionForAgent(cfg.Name, agentName, selected.Name))
	} else {
		lastChat := lastChatSessionForAgent(cfg.Name, agentName, selected.Name)
		if queuedProviderSessionAvailability(agentName, selected.Home, cfg.WorkingDir, lastChat) == queuedSessionAvailable {
			owned = lastChat
		}
	}
	if owned == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: no commandem-owned %s session to nudge in %s -- it's external, unverifiable, or absent.\n"+
				"Adopt or interact with it via `commandem chat %s --agent %s`.\n", agentName, cfg.Name, cfg.Name, agentName)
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
		goal, lastAssistant := "", ""
		var claudeTurns []claude.Turn
		switch agentName {
		case "claude":
			if p, ok := claude.SessionPathAt(selected.Home, cfg.WorkingDir, owned); ok {
				claudeTurns = claude.TailTurns(p, 40)
				goal, lastAssistant = goalAndLastAssistantFrom(claudeTurns,
					func(t claude.Turn) (string, string) { return t.Role, t.Text })
			}
		case "codex":
			if history, herr := codexsource.ReadHistoryAt(selected.Home, cfg.WorkingDir, owned); herr == nil {
				goal, lastAssistant = goalAndLastAssistantFrom(history.Messages,
					func(m codexsource.HistoryMessage) (string, string) { return m.Role, m.Text })
			}
		case "gemini":
			if history, herr := geminisource.ReadHistoryAt(selected.Home, cfg.WorkingDir, owned); herr == nil {
				goal, lastAssistant = goalAndLastAssistantFrom(history.Messages,
					func(m geminisource.HistoryMessage) (string, string) { return m.Role, m.Text })
			}
		case "local":
			if history, herr := localchat.ReadHistory(cfg.WorkingDir, owned); herr == nil {
				goal, lastAssistant = goalAndLastAssistantFrom(history.Messages,
					func(m localchat.Msg) (string, string) { return m.Role, m.Text })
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
		// Session-state classification (rules.SessionState) and the
		// preceding-turn-did-work signal both need claude.Turn's per-turn
		// timestamp and model id, which codex/gemini/local's simpler
		// Role/Text history types don't carry. Left "unknown"/false for a
		// non-claude agent -- an honest absence, never a fabricated
		// claude-shaped classification (the outcome log's own doctrine:
		// "an absent measurement, never a fabricated zero").
		if agentName == "claude" {
			state = nudgeSessionState(claudeTurns, goal, continuationpkg.Tail(lastAssistant), owned, time.Now())
			turnDidWorkBefore = tailDidWork(claudeTurns)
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
	// nil for claude, which keeps its persistent stream-json RunTurn path;
	// an adapter for every other agent, resolved once (it is pure) and
	// reused every turn the same way runner.go's executeFor does.
	adapter, aerr := resolveAutopilotAgent(agentName)
	if aerr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", aerr)
		return 2
	}
	resumeID := owned
	task := continuation
	var totalCost float64
	sent := 0
	runFailed := false
	runReason := "done"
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
			Agent: agentName, Account: selected.Name, RunID: agents.NewRunID(), Project: cfg.Name,
			Task: continuation, Kind: "nudge", Mode: "bypassPermissions", Model: model, Effort: effort,
			Phase: agents.Executing, Unattended: true, PID: os.Getpid(), ProcStarted: agents.ProcLstart(os.Getpid()),
			EnqueuedAt: now, StartedAt: now, LimitRuleRevision: limitRule.Revision,
			LimitRuleSource: limitRule.Sources["on_exhausted"], LimitFailover: append([]string(nil), limitRule.Failover...),
			RunLinks: agents.RunLinks{Privacy: agents.StricterPrivacy(agents.LaunchPrivacy(), runStore.SessionPrivacy(cfg.Name))},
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
			Agent:             agentName,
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
			if adapter == nil {
				return agents.RunTurnWithAccount(
					ctx, cfg.WorkingDir, task, "bypassPermissions", model, effort, resume, memLimit, false, nil, selected.Name, selected.Home)
			}
			// A non-claude agent has no --disallowedTools floor; it runs
			// under its own NATIVE sandbox instead (UnattendedTurnWithAccount
			// caps ChatOpts.Unattended the same way autopilot/runner do), and
			// the RiskyToolDenylist floor never applied to it in the first
			// place -- this is the same guardrail mechanism nudge's claude
			// path already relies on, applied through the agent-generic seam.
			return agents.UnattendedTurnWithAccount(
				ctx, adapter, cfg.Name, cfg.WorkingDir, model, effort, task, resume, selected.Name, selected.Home)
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
		// absent measurement, never a fabricated zero). Claude-only for now:
		// it re-reads the claude transcript specifically; a non-claude
		// equivalent needs its own per-provider tool-placeholder convention,
		// which is genuinely unverified today, so it stays null rather than
		// guessing at one.
		if agentName == "claude" {
			if n, ok := countToolUsesAfter(selected.Home, cfg.WorkingDir, session, turnStart); ok {
				outcome.NextTurn = &AutoContinueNextTurn{
					ToolUses:  n,
					DurationS: time.Since(turnStart).Seconds(),
				}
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
		if watch {
			// Only the result just returned may authorize another generated
			// watch turn; the first requested invocation remains explicit.
			if reason := continuationpkg.HaltReason(continuationpkg.Tail(result)); reason != "" {
				halt := outcome
				halt.SessionID = session
				halt.HaltReason = reason
				halt.Decision = "halt_waiting"
				if reason == continuationpkg.HaltDonePhrase {
					halt.Decision = "halt_done"
				}
				halt.NextTurn = nil // no further provider turn was dispatched
				appendAutoContinueOutcome(halt)
				runReason = reason
				fmt.Printf("commandem: watch stopped (%s); no further automatic turn.\n", reason)
				break
			}
		}
		task = continuationpkg.AutomaticEnvelope(continuationpkg.AutomaticIdleContinue, "Please continue.") // keep subsequent --watch turns moving
	}
	if runRecord != nil && !runHalted(runRecord.RunID) && !runFailed {
		runRecord.Phase, runRecord.Reason, runRecord.EndedAt = agents.Done, runReason, time.Now().UTC()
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
