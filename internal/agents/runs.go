package agents

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// ErrTerminalRun is returned by PutRun when it refuses to overwrite a run
// that is already in a terminal phase (done/failed/killed) with a
// different phase. Callers can errors.Is this to tell "the run finished /
// was killed under me" apart from a real persistence failure (the late
// write lost a race, which is usually fine to ignore).
var ErrTerminalRun = errors.New("run is in a terminal phase")

// ReconcileStaleRuns marks any run stuck in an in-flight phase
// (planning/executing) whose worker pid is gone as failed. Called at
// the start of enqueue/queue/approve/runner so a crashed or killed
// worker can never leave a run wedged in-flight forever. Persists
// each transition. Best-effort: a save error stops the sweep and is
// returned, but a partially-reconciled store is still consistent.
func ReconcileStaleRuns(s *Store) error {
	return reconcileStale(s, pidAlive, ProcLstart, time.Now().UTC())
}

// RunWorkerGone reports whether an in-flight (planning/executing/waiting)
// run's worker is gone: pid dead, or alive but a different process (start
// time mismatch, or no recorded start for a legacy run). It is the one
// definition reconcileStale uses, exported so a read-only reader can show
// the same verdict without writing. A run with no pid is never "gone".
func RunWorkerGone(r AgentRun, alive func(int) bool, lstart func(int) string) bool {
	inFlight := r.Phase == Planning || r.Phase == Executing || r.Phase == WaitingQuota
	if !inFlight || r.PID <= 0 {
		return false
	}
	if !alive(r.PID) {
		return true
	}
	// pid alive: check start time to defend against reuse. Empty
	// ProcStarted (legacy run) is treated as stale so old runs self-heal,
	// matching the lock.go pattern.
	return r.ProcStarted == "" || lstart(r.PID) != r.ProcStarted
}

// PIDAlive is the platform liveness probe (signal 0 / OpenProcess), exported
// for read-only callers of RunWorkerGone.
func PIDAlive(pid int) bool { return pidAlive(pid) }

// reconcileStale is the pure-logic core (injectable liveness + clock
// + lstart) so the dead-pid sweep is unit-tested without spawning
// processes. The lstart func defends against pid reuse: a pid can be
// alive but belong to an unrelated process that recycled the number.
//
// The whole sweep runs inside ONE mutate so staleness is decided against
// FRESH state: mutate reloads the store from disk under the cross-process
// flock before fn runs, and we mutate the reloaded runs in place. The old
// shape decided staleness from a pre-mutate ListRuns() snapshot and then
// PutRun'd each transition -- between snapshot and write, another
// process's worker could finish a run (write Done, exit), and PutRun's
// reload-then-overwrite clobbered that Done back to Failed ("abandoned").
// Re-checking phase inside fn closes the window: a run someone else
// already moved out of an in-flight phase is simply skipped. (fn must NOT
// call PutRun -- that nests mutate -> nested flock -> self-deadlock; it
// mutates s.runs directly, which mutate then saves.)
func reconcileStale(s *Store, alive func(int) bool, lstart func(int) string, now time.Time) error {
	return s.mutate(func() error {
		for _, r := range s.runs {
			inFlight := r.Phase == Planning || r.Phase == Executing || r.Phase == WaitingQuota
			if !inFlight || r.PID <= 0 {
				continue
			}
			if !RunWorkerGone(*r, alive, lstart) {
				continue
			}
			if r.Phase == WaitingQuota {
				// A run parked for a KNOWN provider reset whose worker died
				// (app relaunch of a non-detached run, reboot, kill) was
				// marked Failed and needed a hand `retry` (owner 2026-09-27,
				// "does the continuation system survive relaunches?"). The
				// record already holds everything a retry stages -- task,
				// dispatch settings, the reset time -- so re-queue it in
				// place: the runner picks it up (not before WaitingUntil,
				// see oldestQueued) and withQuotaWait parks it again if the
				// limit still holds. The in-flight session context is what
				// dies with the worker; the task itself does not.
				r.Requeued = fmt.Sprintf("worker pid %d died while parked until %s; requeued %s",
					r.PID, r.WaitingUntil, now.UTC().Format(time.RFC3339))
				r.Phase = Queued
				r.PID, r.ProcStarted = 0, ""
				r.Err = ""
				continue
			}
			r.Phase = Failed
			r.Err = fmt.Sprintf("abandoned: worker pid %d gone (crash/kill/reuse)", r.PID)
			r.EndedAt = now
		}
		return nil
	})
}

// queuedReady reports whether a Queued run may be claimed now: a run that
// reconcileStale re-queued while parked keeps its WaitingUntil, and the
// runner must not start it into a window known to be exhausted. An empty
// or unparseable WaitingUntil never blocks (it is only ever set by the
// wait path itself).
func queuedReady(run *AgentRun, now time.Time) bool {
	if run.WaitingUntil == "" {
		return true
	}
	until, err := time.Parse(time.RFC3339, run.WaitingUntil)
	if err != nil {
		return true
	}
	return !until.After(now)
}

// AgentRun is the durable per-task record for the phase-15b agent
// runtime. Distinct from State: State is the single per-project
// "current task" pointer the status/stream/menubar surface reads;
// AgentRun is the full, multiplicity-carrying history of every
// enqueued task across all projects. The two are linked by RunID.
// (Named AgentRun, not Run, because agents.Run is the existing
// headless-execution function.)
//
// Lifecycle (Phase): queued -> planning -> awaiting-approval ->
// executing -> done, with failed/killed as terminal off-ramps. Mode
// is the claude --mode the run was enqueued with (default "plan" =
// dry-run-first). Unattended records provenance: true when a runner
// dequeued it, false for a human `commandem ask`. PID is the commandem
// worker process executing it (the kill switch / crash reconciler
// target); 0 while queued.
// NearLimitRoute is a content-free preparation record written only between
// provider turns. It freezes the rule and exact source/destination signals;
// it does not claim a provider switch or context delivery occurred.
type NearLimitRoute struct {
	Action                    string                   `json:"action"`
	State                     string                   `json:"state"`
	Reason                    string                   `json:"reason"`
	Window                    string                   `json:"window,omitempty"`
	UsedPct                   float64                  `json:"used_pct,omitempty"`
	SourceIdentity            string                   `json:"source_identity,omitempty"`
	SourceSignalRevision      string                   `json:"source_signal_revision,omitempty"`
	DestinationIdentity       string                   `json:"destination_identity,omitempty"`
	DestinationSignalRevision string                   `json:"destination_signal_revision,omitempty"`
	RuleRevision              string                   `json:"rule_revision"`
	PreparedAt                time.Time                `json:"prepared_at"`
	SourceSignal              NearLimitSignalSnapshot  `json:"source_signal"`
	DestinationSignal         *NearLimitSignalSnapshot `json:"destination_signal,omitempty"`
}

// NearLimitSignalSnapshot freezes the bounded, content-free provider evidence
// that justified a preparation decision. It is intentionally independent of
// provider payloads so receipts remain portable and auditable.
type NearLimitSignalSnapshot struct {
	Identity   string                             `json:"identity"`
	Revision   string                             `json:"revision"`
	Provenance string                             `json:"provenance"`
	Bound      bool                               `json:"bound"`
	ObservedAt time.Time                          `json:"observed_at"`
	Windows    map[string]NearLimitWindowSnapshot `json:"windows"`
}

type NearLimitWindowSnapshot struct {
	UsedPct float64   `json:"used_pct"`
	ResetAt time.Time `json:"reset_at"`
}

type AgentRun struct {
	// OriginSignal identifies the health signal this work was staged to fix.
	OriginSignal string `json:"origin_signal,omitempty"`
	Agent        string `json:"agent,omitempty"`
	// Account is the non-secret named provider Profile selected for this run.
	// It is resolved and validated before a provider process starts so queue,
	// privacy, and usage surfaces never have to infer an identity afterward.
	Account string `json:"account,omitempty"`
	// AccountSource records HOW that Profile was selected --
	// flag|role|stored|env|default -- so attribution never has to guess
	// whether "default" meant the provider default or a Profile the parent
	// environment had already bound. Additive/omitempty.
	AccountSource string `json:"account_source,omitempty"`
	// FallbackAccount is the only alternate identity this run is authorized to
	// use. FailoverFrom is set before that alternate process starts, making an
	// identity switch visible even if the process crashes mid-turn.
	FallbackAccount   string               `json:"fallback_account,omitempty"`
	FailoverFrom      string               `json:"failover_from,omitempty"`
	LimitFailover     []string             `json:"limit_failover,omitempty"`
	FailoverHistory   []FailoverTransition `json:"failover_history,omitempty"`
	QuotaResetAt      string               `json:"quota_reset_at,omitempty"`
	QuotaWindow       string               `json:"quota_window,omitempty"`
	LimitAction       string               `json:"limit_action,omitempty"`
	LimitRuleSource   string               `json:"limit_rule_source,omitempty"`
	LimitRuleRevision string               `json:"limit_rule_revision,omitempty"`
	NearLimitRoute    *NearLimitRoute      `json:"near_limit_route,omitempty"`
	ContextReview     *ContextReview       `json:"context_review,omitempty"`
	WaitingUntil      string               `json:"waiting_until,omitempty"`
	// Requeued records why a run went BACK to Queued after its worker died
	// while parked for a provider reset (reconcileStale). Additive.
	Requeued             string                     `json:"requeued,omitempty"`
	GateContractID       string                     `json:"gate_contract_id,omitempty"`
	GateContractRevision string                     `json:"gate_contract_revision,omitempty"`
	GateContract         *gatecontract.GateContract `json:"gate_contract,omitempty"`
	Role                 string                     `json:"role,omitempty"`
	RunID                string                     `json:"run_id"`
	SessionID            string                     `json:"session_id,omitempty"`
	// SessionRecovery records the causal decision applied to a queued native
	// session before execution: resume_in_place, restart_missing_archive, or
	// adopt_only_unverified_archive. It is content-free and durable so queue
	// JSON can explain a relaunch recovery after the transient runner log ends.
	SessionRecovery string `json:"session_recovery,omitempty"`
	Project         string `json:"project"`
	Task            string `json:"task"`
	Mode            string `json:"mode,omitempty"`
	Model           string `json:"model,omitempty"`
	Effort          string `json:"effort,omitempty"`
	Phase           Phase  `json:"phase"`
	Plan            string `json:"plan,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Err             string `json:"err,omitempty"`
	Unattended      bool   `json:"unattended,omitempty"`
	// Posture records how the engine was actually run (mode used, what
	// enforces its limits). Additive/omitempty: absent on older runs.
	Posture *EnginePosture `json:"posture,omitempty"`
	// Kind tags where the run came from: "conduct" | "orchestrate" for a
	// cross-project fleet worker (registered by runAcrossProjects so the
	// dispatch is queue-visible); empty for enqueue/ask-originated runs.
	// Additive optional field per the state-file evolution doctrine (no
	// schema bump; old binaries ignore it).
	Kind string `json:"kind,omitempty"`
	PID  int    `json:"pid,omitempty"`
	// ProcStarted is `ps -p PID -o lstart=` at the time PID was set,
	// defending against pid reuse across crashes/reboots. Matches the
	// holder.ProcStarted pattern in lock.go. Empty for legacy runs
	// (omitempty); reconcileStale treats empty as stale so old runs
	// self-heal on first read.
	ProcStarted string `json:"proc_started,omitempty"`
	// InTokens / OutTokens are the run's token totals summed across turns
	// from each provider's result event (claude stream-json usage; the
	// codex/gemini result events). Additive/omitempty: a provider that
	// reports no usage leaves them zero.
	InTokens       int64     `json:"in_tokens,omitempty"`
	OutTokens      int64     `json:"out_tokens,omitempty"`
	EnqueuedAt     time.Time `json:"enqueued_at"`
	StartedAt      time.Time `json:"started_at,omitempty"`
	EndedAt        time.Time `json:"ended_at,omitempty"`
	WorktreeBranch string    `json:"worktree_branch,omitempty"`
	// LiveSessionID is the session id observed at the stream's init event
	// while the run is in flight. It exists ONLY to key the queue's live line:
	// it is deliberately NOT SessionID, which resume, retry, nudge and the
	// crash reconciler read, and no such path reads this field.
	LiveSessionID string `json:"live_session_id,omitempty"`
	// WorktreePath is the (symlink-resolved) isolated directory a worktree run
	// executes in; Claude keys transcripts by the resolved cwd. It is not
	// cleared at finalisation: the live line only reads it while the run is
	// in flight (phase gate in runLiveLine), after which it is inert history.
	// Additive/omitempty; visible in `queue --json` via the embedded AgentRun.
	WorktreePath string `json:"worktree_path,omitempty"`
	// VerifyCmd is an optional shell command gating completion (same
	// semantics as autopilot --verify). Set at enqueue time; the runner
	// runs it after auto-execute and marks the run Failed if it exits
	// non-zero, so a broken task can't silently reach Done.
	VerifyCmd string `json:"verify_cmd,omitempty"`
	// VerifyFailed records that THIS run's Failed phase was specifically
	// caused by its --verify gate (VerifyCmd exiting non-zero) -- distinct
	// from the agent's own turn erroring, a gate-contract evidence
	// failure, or a quota exhaustion. Set by executeRun/
	// runnerExecuteClaimedWithTurns at the same point they mark the run
	// Failed; read by internal/triggers' "verify_failed" lifecycle event
	// (Mission 847 follow-up) so a rule can react to a verify-gate miss
	// specifically rather than any run_failed. Additive/omitempty per the
	// state-file evolution doctrine: an older binary that never sets this
	// field simply never satisfies the new event.
	VerifyFailed bool `json:"verify_failed,omitempty"`
	// Node names the fleet surface a run belongs to (Outpost phase 3 fleet
	// aggregation; Managed Agents, M3). For an OUTPOST node it is set only
	// in-memory for runs folded in from `commandem fleet` nodes -- never
	// persisted to agents.json (remote runs aren't PutRun'd), because an
	// Outpost node owns its own queue and commandem only mirrors it.
	//
	// CORRECTION (M3, design-agent-builder.md section 5.2): a Managed
	// Agents surface has no queue of its own (session creation starts the
	// agent immediately, so staging a task ahead of dispatch has to live
	// somewhere), so `enqueue <managed-surface>:<project> ...`
	// (cmd/commandem's enqueueManaged) DOES persist Node here -- commandem's
	// own local queue is the only queue such a run ever has before
	// `commandem runner` dispatches it (runnerExecuteManaged). Empty for an
	// ordinary local run. Additive/optional per the state-file evolution
	// doctrine.
	Node string `json:"node,omitempty"`
	// SwarmID / SwarmWorker link a run to the swarm launch that created it
	// (internal/swarm, the Swarms workspace) and to its roster entry ("w3").
	// Stamped at every fan-out launch seam; empty for single runs and for
	// history from before swarms existed. Additive/omitempty per the
	// state-file evolution doctrine (no schema bump).
	SwarmID     string `json:"swarm_id,omitempty"`
	SwarmWorker string `json:"swarm_worker,omitempty"`
	// MissionRef is the durable roadmap Mission this run belongs to
	// (roadmap.MissionRef.String() form, "<project>@m-xxxxxxxx" or the
	// legacy "<project>#<n>" alias) -- Mission m-fed79cd3's fix for "no run
	// or receipt carries a Mission link". Set at dispatch time (`enqueue
	// --mission`, `autopilot --mission`, or an op lane's own
	// Lane.MissionRef carried through runAcrossProjects); empty for a run
	// dispatched without one. Additive/omitempty per the state-file
	// evolution doctrine (no schema bump; an older binary simply never
	// writes or reads this field).
	MissionRef string `json:"mission_ref,omitempty"`
	// MaxBudgetUSD is an optional per-RUN cost cap (enqueue --max-budget-usd).
	// Absent (0) means today's behaviour: the per-invocation backstop only.
	// SpentUSD is the cost the provider reported across every turn of the run
	// so far (plan, execute, ESCALATE, resumes), persisted so a resumed run
	// keeps counting. Both additive/omitempty.
	MaxBudgetUSD float64 `json:"max_budget_usd,omitempty"`
	SpentUSD     float64 `json:"spent_usd,omitempty"`
	// UnreportedTurns counts turns that reported no cost (or died before their
	// result). Any is fatal to a capped run's next turn: the ledger fails closed.
	UnreportedTurns int `json:"unreported_turns,omitempty"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits EnqueuedAt/
// StartedAt/EndedAt when zero, unlike several siblings in this sweep.
// AgentRun is anonymously embedded by VALUE (execsurface.Run,
// cmd/commandem/private_demo.go) and by POINTER (cmd/commandem/agentq.go's
// local `runJSON`) to add routing fields (Live, Node, ...) -- giving
// AgentRun its own MarshalJSON gets PROMOTED to every such wrapper too,
// which would silently drop the wrapper's OWN fields from the JSON (the
// exact failure mode confirmed on swarm.ReportWorker -- see
// internal/swarm/swarm.go's matching note -- and on project.Project before
// that was caught). The actual "queue/agent runs started_at" wire fix for
// Mission 800 task 1 lives at the output seam instead: agentq.go's
// `runJSON` (the type `commandem queue --json` -- and the menubar's Agents
// window, which shells exactly that command -- actually serializes) has
// its own non-embedded shadow MarshalJSON for these three fields.

// ContextReview is the content-free durable pause between a quota refusal and
// a destination request. The reviewed payload remains in continuationrelay's
// private store; AgentRun records only the exact identities/revisions needed
// to render and atomically resolve the owner's three choices.
type ContextReview struct {
	State                  string    `json:"state"`
	Reason                 string    `json:"reason"`
	ReviewRevision         string    `json:"review_revision,omitempty"`
	Decision               string    `json:"decision,omitempty"`
	DecisionReviewRevision string    `json:"decision_review_revision,omitempty"`
	SourceIdentity         string    `json:"source_identity"`
	DestinationIdentity    string    `json:"destination_identity"`
	SourceSessionID        string    `json:"source_session_id"`
	RequestedAt            time.Time `json:"requested_at"`
	ResolvedAt             time.Time `json:"resolved_at,omitempty"`
}

// MarshalJSON omits RequestedAt/ResolvedAt when zero (an unresolved review
// has no ResolvedAt).
func (c ContextReview) MarshalJSON() ([]byte, error) {
	type wire ContextReview
	return json.Marshal(struct {
		wire
		RequestedAt *time.Time `json:"requested_at,omitempty"`
		ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	}{
		wire:        wire(c),
		RequestedAt: wiretime.Ptr(c.RequestedAt),
		ResolvedAt:  wiretime.Ptr(c.ResolvedAt),
	})
}

// FailoverTransition is the non-secret identity change authorized at a turn
// boundary. It covers account, model, and provider links without collapsing
// them into the legacy account-only FailoverFrom field.
type FailoverTransition struct {
	FromAgent            string `json:"from_agent,omitempty"`
	FromAccount          string `json:"from_account,omitempty"`
	FromModel            string `json:"from_model,omitempty"`
	ToAgent              string `json:"to_agent,omitempty"`
	ToAccount            string `json:"to_account,omitempty"`
	ToModel              string `json:"to_model,omitempty"`
	Reason               string `json:"reason"`
	RelayID              string `json:"relay_id,omitempty"`
	SourceSessionID      string `json:"source_session_id,omitempty"`
	DestinationSessionID string `json:"destination_session_id,omitempty"`
	ContextPolicy        string `json:"context_policy,omitempty"`
	ContextState         string `json:"context_state,omitempty"`
	ContextReason        string `json:"context_reason,omitempty"`
	TransitionID         string `json:"transition_id,omitempty"`
	PlanRevision         string `json:"plan_revision,omitempty"`
	PreviewRevision      string `json:"preview_revision,omitempty"`
	PayloadRevision      string `json:"payload_revision,omitempty"`
	ReviewRevision       string `json:"review_revision,omitempty"`
	RequestWrittenAt     string `json:"request_written_at,omitempty"`
	ManifestID           string `json:"manifest_id,omitempty"`
	HandbackAfter        string `json:"handback_after,omitempty"`
	HandbackState        string `json:"handback_state,omitempty"`
}

// NewRunID is a sortable, collision-resistant id: unix seconds (so a
// lexical sort is roughly chronological and the id is debuggable) plus
// 6 random bytes. Stdlib only; no uuid dependency.
func NewRunID() string {
	var b [6]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never errors on supported platforms
	return fmt.Sprintf("%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// PutRun upserts r by RunID and persists. Takes ownership of r (the
// store may hand the same pointer back via GetRun/ListRuns - same
// read-only-alias caveat as State's Get/All; mutate only via PutRun).
//
// The write is REFUSED (ErrTerminalRun) if the freshly-reloaded on-disk
// run is already in a terminal phase (done/failed/killed) and r would move
// it elsewhere. That is the kill/runner race: `commandem kill` marks a run
// Killed while its worker is mid-flight, then the worker's late
// Executing->Done PutRun would otherwise resurrect it. Because mutate
// reloads under the file flock before fn runs, the guard sees kill's write
// and rejects the stale one. An idempotent same-phase rewrite is allowed.
func (s *Store) PutRun(r *AgentRun) error {
	return s.mutate(func() error {
		if s.runs == nil {
			s.runs = map[string]*AgentRun{}
		}
		// A live run's cap cannot be recorded while the sidecar is unusable;
		// accepting it would queue a run whose cap nothing can verify. Terminal
		// writes (kill, finish) are never blocked.
		if r.MaxBudgetUSD > 0 && !isTerminalPhase(r.Phase) && s.capsErr != nil {
			return fmt.Errorf("run cost caps cannot be recorded (%v); run `commandem queue --repair-caps`", s.capsErr)
		}
		if cur := s.runs[r.RunID]; cur != nil && isTerminalPhase(cur.Phase) && cur.Phase != r.Phase {
			return fmt.Errorf("%w: run %s is %s; refusing to overwrite with %s",
				ErrTerminalRun, r.RunID, cur.Phase, r.Phase)
		}
		s.runs[r.RunID] = r
		return nil
	})
}

// SetRunLiveSession is the narrow write for the live line: on freshly loaded
// state it sets ONLY LiveSessionID (and WorktreePath when non-empty) of a
// non-terminal run, so it can never clobber a concurrent whole-record write's
// other fields. A terminal or unknown run is refused/ignored.
func (s *Store) SetRunLiveSession(runID, sessionID, worktreePath string) error {
	return s.mutate(func() error {
		cur := s.runs[runID]
		if cur == nil {
			return nil
		}
		if isTerminalPhase(cur.Phase) {
			return fmt.Errorf("%w: run %s is %s; not recording a live session", ErrTerminalRun, runID, cur.Phase)
		}
		cur.LiveSessionID = sessionID
		if worktreePath != "" {
			cur.WorktreePath = worktreePath
		}
		return nil
	})
}

// ErrNotAwaitingApproval is returned by ClaimForApproval when a run is no
// longer AwaitingApproval -- either a concurrent approve already claimed it,
// or its state moved some other way. Same race as ClaimQueued's
// ErrAlreadyClaimed, one phase later: two `commandem approve` invocations
// (e.g. the same project open in two panes, each independently offering
// "Approve & Execute" for the same underlying run) reading the same stale
// AwaitingApproval snapshot would otherwise both pass a non-atomic
// check-then-PutRun and each spawn their OWN isolated worktree + claude turn
// on the same run -- isolation gives each its own directory, so the
// per-project agent lock does not catch this the way it catches an in-place
// collision. Found by inspection 2026-09-25 while explaining the app's
// duplicate-approval-banner rendering; not reproduced, only proven absent
// of a guard before this fix.
var ErrNotAwaitingApproval = errors.New("run is not awaiting approval")

var ErrNotAwaitingContextReview = errors.New("run is not awaiting context review")

const (
	ContextDecisionTaskOnly       = "task_only"
	ContextDecisionReviewedMatrix = "reviewed_matrix"
	ContextDecisionCancel         = "cancel"
)

// ResolveContextReview atomically records one explicit owner decision. A
// continuation becomes AwaitingApproval so the existing claim/spawn seam owns
// execution; cancel is terminal. The caller must validate a reviewed artifact
// before supplying its exact revision, and the execution boundary revalidates
// it again to close the check/write race.
func (s *Store) ResolveContextReview(runID, decision, reviewRevision string, now time.Time) (*AgentRun, error) {
	var resolved *AgentRun
	err := s.mutate(func() error {
		cur := s.runs[runID]
		if cur == nil {
			return fmt.Errorf("%w: run %s is gone", ErrNotAwaitingContextReview, runID)
		}
		if cur.Phase != AwaitingContextReview || cur.ContextReview == nil || cur.ContextReview.State != "awaiting" {
			return fmt.Errorf("%w: run %s is %s", ErrNotAwaitingContextReview, runID, cur.Phase)
		}
		switch decision {
		case ContextDecisionTaskOnly:
			reviewRevision = ""
			cur.Phase = AwaitingApproval
		case ContextDecisionReviewedMatrix:
			if reviewRevision == "" {
				return errors.New("reviewed Matrix decision requires an exact review revision")
			}
			cur.Phase = AwaitingApproval
		case ContextDecisionCancel:
			reviewRevision = ""
			cur.Phase = Killed
			cur.Reason = "context_review_cancelled"
			cur.EndedAt = now.UTC()
		default:
			return fmt.Errorf("unsupported context review decision %q", decision)
		}
		cur.ContextReview.State = "resolved"
		cur.ContextReview.Decision = decision
		cur.ContextReview.DecisionReviewRevision = reviewRevision
		cur.ContextReview.ResolvedAt = now.UTC()
		cur.Err = ""
		cur.PID, cur.ProcStarted = 0, ""
		resolved = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	return resolved, nil
}

// ClaimForApproval atomically transitions a run AwaitingApproval -> Executing
// under the file flock, refusing (ErrNotAwaitingApproval) if the freshly-
// reloaded on-disk run is no longer AwaitingApproval. Callers (approve) MUST
// call this before starting any worktree/turn work and only proceed on
// success; the returned run is the claimer's own copy to mutate further
// (Role, Model, Agent, Account, ...) via PutRun as before -- that later
// PutRun is race-free once claimed, since RunID now belongs exclusively to
// this caller.
func (s *Store) ClaimForApproval(runID string, pid int, procStarted string) (*AgentRun, error) {
	var claimed *AgentRun
	err := s.mutate(func() error {
		if s.capsErr != nil {
			return fmt.Errorf("run cost caps cannot be verified at claim: %w", s.capsErr)
		}
		cur := s.runs[runID]
		if cur == nil {
			return fmt.Errorf("%w: run %s is gone", ErrNotAwaitingApproval, runID)
		}
		if cur.Phase != AwaitingApproval {
			return fmt.Errorf("%w: run %s is %s", ErrNotAwaitingApproval, runID, cur.Phase)
		}
		cur.Phase = Executing
		cur.PID = pid
		cur.ProcStarted = procStarted
		cur.StartedAt = time.Now().UTC()
		claimed = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// ErrAlreadyClaimed is returned by ClaimQueued when a run is no longer Queued
// -- another runner process claimed it first.
var ErrAlreadyClaimed = errors.New("run already claimed by another runner")

var errNoQueuedRuns = errors.New("no queued runs")

// ClaimQueued atomically transitions a run Queued -> Planning (stamping the
// claimer's pid / proc-start / started-at) under the file flock. Two runner
// processes reading the same stale snapshot would otherwise BOTH pass the
// non-atomic check-then-PutRun (Planning is not terminal, so PutRun accepts
// it), double-running the task. ClaimQueued re-reads under the lock and
// refuses (ErrAlreadyClaimed) if the run is no longer Queued, so the loser
// skips it. (Audit M2.)
func (s *Store) ClaimQueued(runID string, pid int, procStarted string) (*AgentRun, error) {
	var claimed *AgentRun
	err := s.mutate(func() error {
		cur := s.runs[runID]
		if cur == nil {
			return fmt.Errorf("%w: run %s is gone", ErrAlreadyClaimed, runID)
		}
		if cur.Phase != Queued {
			return fmt.Errorf("%w: run %s is %s", ErrAlreadyClaimed, runID, cur.Phase)
		}
		cur.Phase = Planning
		cur.PID = pid
		cur.ProcStarted = procStarted
		cur.StartedAt = time.Now().UTC()
		claimed = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// ClaimQueuedBatch atomically claims up to limit queued runs in FIFO order,
// choosing at most one run per project. The distinct-project rule preserves
// the runtime's default single-writer contract while allowing the global queue
// to make progress across independent repositories. Selection and every
// Queued -> Planning transition happen in one mutate call, so concurrent
// runner processes can never receive the same run.
func (s *Store) ClaimQueuedBatch(limit, pid int, procStarted string) ([]*AgentRun, error) {
	if limit <= 0 {
		return nil, nil
	}
	var claimed []*AgentRun
	err := s.mutate(func() error {
		if s.capsErr != nil {
			return fmt.Errorf("run cost caps cannot be verified at claim: %w", s.capsErr)
		}
		queued := make([]*AgentRun, 0, len(s.runs))
		blockedProjects := make(map[string]struct{})
		for _, run := range s.runs {
			if run.Phase == Queued {
				queued = append(queued, run)
			}
			if run.Phase == Planning || run.Phase == Executing || run.Phase == WaitingQuota || run.Phase == AwaitingContextReview {
				blockedProjects[run.Project] = struct{}{}
			}
		}
		sort.Slice(queued, func(i, j int) bool {
			if queued[i].EnqueuedAt.Equal(queued[j].EnqueuedAt) {
				return queued[i].RunID < queued[j].RunID
			}
			return queued[i].EnqueuedAt.Before(queued[j].EnqueuedAt)
		})

		seenProjects := blockedProjects
		startedAt := time.Now().UTC()
		for _, run := range queued {
			if _, seen := seenProjects[run.Project]; seen {
				continue
			}
			if !queuedReady(run, startedAt) {
				continue // parked for a known reset (reconcileStale requeue)
			}
			run.Phase = Planning
			run.PID = pid
			run.ProcStarted = procStarted
			run.StartedAt = startedAt
			claimed = append(claimed, run)
			seenProjects[run.Project] = struct{}{}
			if len(claimed) == limit {
				break
			}
		}
		if len(claimed) == 0 {
			return errNoQueuedRuns // refuse the write; an idle tick is read-only
		}
		return nil
	})
	if errors.Is(err, errNoQueuedRuns) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// GetRun returns the live *AgentRun for id (nil if absent). Read-only
// alias - mutate only through PutRun (see save's deep copy).
func (s *Store) GetRun(id string) *AgentRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runs[id]
}

// ListRuns returns a fresh slice (safe to reorder) of the live
// *AgentRun values - read-only, same caveat as GetRun.
func (s *Store) ListRuns() []*AgentRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*AgentRun, 0, len(s.runs))
	for _, r := range s.runs {
		out = append(out, r)
	}
	return out
}

// isTerminalPhase is the set `queue --prune` drops: finished work
// kept only as history. In-flight / actionable phases (queued,
// planning, awaiting-approval, executing) are never pruned.
func isTerminalPhase(p Phase) bool {
	return p == Done || p == Failed || p == Killed
}

// maxTerminalRuns caps how many eligible successful/reviewed terminal runs
// agents.json retains. Before this cap, only the runner's age-based
// housekeeping (PruneTerminalRunsOlderThan) and a manual `queue --prune`
// ever dropped terminal runs -- a user who dispatches fleets via
// conduct/orchestrate/enqueue but never starts the runner grew the runs
// array (and every mutate's reload+save cost) without bound. Enforced on
// every successful mutate (capTerminalRunsLocked): the oldest terminal
// eligible runs beyond the cap are archived; pending failures, stops and active runs are NEVER
// dropped. The store version ceiling prevents older writers from pruning them.
const maxTerminalRuns = 200

// terminalStamp orders terminal runs for the cap: EndedAt when stamped,
// else EnqueuedAt (legacy runs that finished without an end stamp).
func terminalStamp(r *AgentRun) time.Time {
	if !r.EndedAt.IsZero() {
		return r.EndedAt
	}
	return r.EnqueuedAt
}

// capTerminalRunsLocked archives the oldest eligible terminal runs beyond
// maxTerminalRuns. Caller must hold s.mu (mutate calls it inside the
// same critical section as fn, so the trim is persisted by the same
// save and serialized by the same cross-process flock).
func (s *Store) capTerminalRunsLocked() {
	reviews, reviewErr := runreview.Read()
	var term []*AgentRun
	for _, r := range s.runs {
		if isTerminalPhase(r.Phase) && !pendingRunReview(r, reviews, reviewErr) {
			term = append(term, r)
		}
	}
	if len(term) <= maxTerminalRuns {
		return
	}
	sort.Slice(term, func(i, j int) bool {
		return terminalStamp(term[i]).Before(terminalStamp(term[j]))
	})
	dropped := term[:len(term)-maxTerminalRuns]
	// Archive BEFORE deleting: see archive.go for why a receipt alone is
	// not enough (a killed run never gets one) and why this is the
	// no-information-loss guarantee, not an optional nicety.
	if err := archiveRunsLocked(dropped); err != nil {
		log.Warnf("archive unavailable; terminal records retained in the live store: %v", err)
		return
	}
	for _, r := range dropped {
		delete(s.runs, r.RunID)
	}
}

// PruneTerminalRuns deletes reviewed/successful terminal history only.
// Pending failed/stopped records remain until the owner acknowledges them.
// Previously it deleted every run in a terminal phase
// (done/failed/killed) and persists. Returns how many were removed.
// A no-op (0 removed) does not rewrite the store.
func (s *Store) PruneTerminalRuns() (int, error) {
	removed := 0
	err := s.mutate(func() error {
		reviews, reviewErr := runreview.Read()
		removed = 0 // recount against the freshly-reloaded set
		var dropped []*AgentRun
		for _, r := range s.runs {
			if isTerminalPhase(r.Phase) && !pendingRunReview(r, reviews, reviewErr) {
				dropped = append(dropped, r)
				removed++
			}
		}
		if err := archiveRunsLocked(dropped); err != nil {
			return err
		}
		for _, r := range dropped {
			delete(s.runs, r.RunID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}

// PruneTerminalRunsOlderThan deletes terminal runs (done/failed/killed)
// whose EndedAt is before cutoff, and persists. Unlike PruneTerminalRuns
// (which `queue --prune` uses to clear ALL terminal runs on demand), this
// keeps recent terminal runs visible in `queue` -- it exists for the
// always-on runner to call as housekeeping so the runs array can't grow
// without bound over months of uptime. Returns how many were removed; a
// no-op does not rewrite the store.
func (s *Store) PruneTerminalRunsOlderThan(cutoff time.Time) (int, error) {
	removed := 0
	err := s.mutate(func() error {
		reviews, reviewErr := runreview.Read()
		removed = 0
		var dropped []*AgentRun
		for _, r := range s.runs {
			if !isTerminalPhase(r.Phase) || pendingRunReview(r, reviews, reviewErr) {
				continue
			}
			ended := r.EndedAt
			if ended.IsZero() {
				ended = r.EnqueuedAt // fall back to oldest known stamp
			}
			if ended.Before(cutoff) {
				dropped = append(dropped, r)
				removed++
			}
		}
		if err := archiveRunsLocked(dropped); err != nil {
			return err
		}
		for _, r := range dropped {
			delete(s.runs, r.RunID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}

// RunsByPhase returns the live *AgentRun values currently in phase p
// (fresh slice; read-only values).
func (s *Store) RunsByPhase(p Phase) []*AgentRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*AgentRun
	for _, r := range s.runs {
		if r.Phase == p {
			out = append(out, r)
		}
	}
	return out
}

// Review state errors preserve terminal data instead of silently losing a
// backlog. This read is lock-free; owner updates take only the separate review
// lock, so agent-store -> review-lock inversion is impossible.
func pendingRunReview(r *AgentRun, reviews runreview.Snapshot, err error) bool {
	return r != nil && (r.Phase == Failed || r.Phase == Killed) && (err != nil || !reviews.Reviewed(r.RunID))
}
