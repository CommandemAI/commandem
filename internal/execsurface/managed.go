package execsurface

import (
	"context"
	"strconv"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/managedagents"
)

// MetadataRunIDKey is the session metadata key Commandem stamps at session
// creation (design-agent-builder.md section 5.2 step 3: "metadata.
// commandem_run_id"). It is the ONLY marker ManagedSurface uses to
// recognize a session as Commandem's own among whatever else lives in the
// organization's Managed Agents workspace -- see ListSessions' doc comment
// in internal/managedagents/sessions.go: the API documents no server-side
// metadata filter, so this package filters client-side.
//
// Exported (M3, cmd/commandem/{fleet,agentq,agentkill,runner}.go): the
// runner's dispatch seam stamps this same key at session-creation time, so
// both sides of the contract -- the writer (M3) and the reader (M2, below)
// -- share one literal instead of risking silent drift between two copies
// of the string (the project's "wire vocabulary has one source of truth"
// doctrine, CLAUDE.md). Originally unexported when M2 landed, since M3 had
// not landed yet to need it.
const MetadataRunIDKey = "commandem_run_id"

// Optional metadata keys M3 (cmd/commandem/{fleet,agentq,agentkill}.go,
// design section 8) stamps alongside MetadataRunIDKey so Receipts can
// populate Project/Task. Neither is required by this unit's own acceptance
// tests: an absent key simply leaves the corresponding Receipt field empty,
// never an error. Exported for the same reason as MetadataRunIDKey.
const (
	MetadataProjectKey = "commandem_project"
	MetadataTaskKey    = "commandem_task"
)

// managedReasonUnexpectedIdle / managedReasonTerminatedUnknown name the two
// defensive-default outcomes managedPhase can report when the API returns a
// shape this package's reading of the docs doesn't anticipate (an idle
// session with no stop_reason; a terminated session whose last stop_reason
// is absent or not one of the three documented types). Both report Failed
// rather than silently treating the run as still in flight or quietly
// successful -- a self-describing failure per CLAUDE.md's "Causal design"
// directive ("errors... should state their own cause") -- but are
// deliberately NOT the same as a genuine budget/API failure, so they carry
// their own distinguishing text.
const (
	managedReasonUnexpectedIdle    = "managed session idle with no stop_reason (unexpected)"
	managedReasonTerminatedUnknown = "terminated (outcome undetermined)"
)

// ManagedSurface is the ExecutionSurface for Anthropic's hosted Managed
// Agents API (design-agent-builder.md section 5.2), wrapping the M1 stdlib
// client (internal/managedagents). Runs/Receipts are derived fresh from the
// API on every call -- like NodeSurface, nothing is persisted locally; the
// Managed Agents service is itself the durable record.
//
// Scope: environment-resource management (which Managed "environment" a
// session runs in) is explicitly out of scope for this unit -- M1's commit
// named it a gap for M2/M3 to close, and Runs/Receipts need no
// environment_id to enumerate or describe existing sessions, so this type
// never resolves one.
type ManagedSurface struct {
	name   string
	client *managedagents.Client
}

// NewManagedSurface wraps a managedagents.Client as an execution surface
// named name (the fleet registration name -- design section 5.2's own
// convention is "fleet add anthropic --kind managed-agents", but a surface
// may be registered under any name the owner chooses; Name() echoes it back,
// the same way NodeSurface echoes its node's name). An empty name defaults
// to "anthropic". client may be nil, or have a nil Credential (registered
// but not yet given a key): see configured().
func NewManagedSurface(name string, client *managedagents.Client) ManagedSurface {
	if name == "" {
		name = "anthropic"
	}
	return ManagedSurface{name: name, client: client}
}

// Name is the surface's registered identity, the namespace prefix its runs
// carry (<name>:<session_id>).
func (s ManagedSurface) Name() string { return s.name }

// Kind classifies this as the Managed Agents surface.
func (ManagedSurface) Kind() string { return KindManaged }

// configured reports whether this surface has enough to make a real API
// call. A registered-but-not-yet-credentialed surface (`fleet add` ran
// before a credential_ref was set) must cost nothing and touch no network:
// "no credential configured = cheap no-op, no HTTP call" (M2 acceptance).
func (s ManagedSurface) configured() bool {
	return s.client != nil && s.client.Credential != nil
}

// managedPhase maps one Managed Agents session's status/stop_reason onto
// Commandem's agents.Phase, and the table this unit's acceptance test
// covers (design-agent-builder.md section 5.2's table, re-verified against
// session-operations.md and events-and-streaming.md 2026-10-13 while
// building this -- the design doc's status/stop_reason VALUES already
// matched the docs exactly, so no correction was needed there; see below
// for the one genuine correction this unit makes).
//
//	status          stop_reason       -> Phase              reason
//	running         (n/a)             -> Executing
//	rescheduling    (n/a)             -> Executing
//	idle            end_turn          -> Done
//	idle            requires_action   -> AwaitingApproval    (enters attention: this
//	                                                          is the exact Phase value
//	                                                          cmd/commandem/fleet.go's
//	                                                          filterFleetAttention
//	                                                          already treats as
//	                                                          "awaiting approval" for
//	                                                          ANY surface's namespaced
//	                                                          run; wiring ManagedSurface
//	                                                          into that fold-in is M3's
//	                                                          job, section 8)
//	idle            budget_reached    -> Failed              "budget"
//	idle            (absent)          -> Failed              managedReasonUnexpectedIdle
//	terminated      end_turn          -> Done
//	terminated      budget_reached    -> Failed              "budget"
//	terminated      requires_action   -> Failed              "terminated while requires_action"
//	terminated      (absent/other)    -> Failed              managedReasonTerminatedUnknown
//	(other status)  --                -> Failed              "unrecognized managed session status <status>"
//
// CORRECTION to design-agent-builder.md section 5.2: the design doc's first
// draft wrote "terminated | done or failed, per a session GET" without
// saying how to tell which. Re-reading session-operations.md and
// events-and-streaming.md for this unit found no field on the Session
// resource that states WHY a session terminated (no error code, no
// "archived by" marker) -- "Session has ended, either because of an
// unrecoverable error or because it was archived" is the full extent of
// what's documented. The best available signal is whatever StopReason the
// session last reported before termination (unverified against a live
// terminated session -- see this unit's report); absent that, this package
// reports the outcome as explicitly undetermined rather than guessing Done.
func managedPhase(sess managedagents.Session) (agents.Phase, string) {
	switch sess.Status {
	case managedagents.SessionStatusRunning, managedagents.SessionStatusRescheduling:
		return agents.Executing, ""
	case managedagents.SessionStatusIdle:
		if sess.StopReason == nil {
			return agents.Failed, managedReasonUnexpectedIdle
		}
		return idleStopReasonPhase(sess.StopReason.Type)
	case managedagents.SessionStatusTerminated:
		if sess.StopReason == nil {
			return agents.Failed, managedReasonTerminatedUnknown
		}
		switch sess.StopReason.Type {
		case managedagents.StopReasonEndTurn:
			return agents.Done, ""
		case managedagents.StopReasonBudgetReached:
			return agents.Failed, "budget"
		default:
			return agents.Failed, "terminated while " + sess.StopReason.Type
		}
	default:
		return agents.Failed, "unrecognized managed session status " + sess.Status
	}
}

// idleStopReasonPhase maps an idle session's stop_reason.type to a Phase.
// Factored out of managedPhase so the table above has one obvious place to
// read the idle branch (the terminated branch intentionally repeats the
// end_turn/budget_reached cases rather than calling this, since terminated's
// requires_action handling differs from idle's).
func idleStopReasonPhase(stopReason string) (agents.Phase, string) {
	switch stopReason {
	case managedagents.StopReasonEndTurn:
		return agents.Done, ""
	case managedagents.StopReasonRequiresAction:
		return agents.AwaitingApproval, ""
	case managedagents.StopReasonBudgetReached:
		return agents.Failed, "budget"
	default:
		return agents.Failed, "managed session idle with unrecognized stop_reason " + stopReason
	}
}

// commandemSessions lists every session carrying MetadataRunIDKey -- the
// ListSessions call both Runs and Receipts share, since both need the same
// "which sessions are ours" filter over the same org-wide listing.
func (s ManagedSurface) commandemSessions(ctx context.Context) ([]managedagents.Session, error) {
	all, err := s.client.ListSessions(ctx, managedagents.ListSessionsOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]managedagents.Session, 0, len(all))
	for _, sess := range all {
		if sess.Metadata[MetadataRunIDKey] == "" {
			continue // not a Commandem-created session
		}
		out = append(out, sess)
	}
	return out, nil
}

// Runs lists every Commandem-created session and maps each to a namespaced,
// ephemeral agents.AgentRun (anthropic:<session_id> -- never persisted,
// exactly like NodeSurface's remote runs: the Managed Agents API is itself
// the durable record, this surface only mirrors it into the unified queue/
// attention view on each poll).
//
// Project/Task are populated from the optional commandem_project/
// commandem_task metadata keys when M3 sets them; today they read empty,
// an honest gap this report discloses rather than fabricating values.
func (s ManagedSurface) Runs(ctx context.Context) ([]Run, error) {
	if !s.configured() {
		return nil, nil
	}
	sessions, err := s.commandemSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(sessions))
	for _, sess := range sessions {
		phase, failErr := managedPhase(sess)
		ar := &agents.AgentRun{
			RunID:      fleet.NamespaceRunID(s.name, sess.ID),
			Node:       s.name,
			SessionID:  sess.ID,
			Project:    stripControl(sess.Metadata[MetadataProjectKey]),
			Task:       stripControl(sess.Metadata[MetadataTaskKey]),
			Phase:      phase,
			Err:        failErr,
			EnqueuedAt: sess.CreatedAt,
			StartedAt:  sess.CreatedAt,
		}
		out = append(out, Run{AgentRun: ar})
	}
	return out, nil
}

// Receipts derives a FINISHED-run receipt (Done or Failed) for every
// Commandem-created session that has reached one of those phases. CostUSD
// reads the session's own usage.list_cost (internal/managedagents.
// SessionUsage, an M2 addition to the M1 client -- see that type's doc
// comment for why Commandem reads Anthropic's own computed figure rather
// than re-deriving cost from token counts and a local pricing table, which
// design-agent-builder.md section 5.2's first draft assumed was necessary).
// A session with no Usage yet (e.g. one that never went idle) reports 0,
// labelled an estimate exactly like `tokens`/`cost` elsewhere in Commandem.
func (s ManagedSurface) Receipts(ctx context.Context) ([]Receipt, error) {
	if !s.configured() {
		return nil, nil
	}
	sessions, err := s.commandemSessions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(sessions))
	for _, sess := range sessions {
		phase, failErr := managedPhase(sess)
		if phase != agents.Done && phase != agents.Failed {
			continue // still in flight or awaiting approval: not a receipt yet
		}
		reason := failErr
		if reason == "" {
			reason = string(phase)
		}
		out = append(out, Receipt{
			Node:       s.name,
			Project:    stripControl(sess.Metadata[MetadataProjectKey]),
			Task:       stripControl(sess.Metadata[MetadataTaskKey]),
			Kind:       "managed",
			Reason:     reason,
			CostUSD:    sessionCostUSD(sess),
			FinishedAt: sess.UpdatedAt,
		})
	}
	return out, nil
}

// sessionCostUSD converts a session's usage.list_cost (whole cents, decimal
// string) to dollars. 0 when Usage is absent or unparseable -- never an
// error: a receipt with an unknown cost is still a real receipt.
func sessionCostUSD(sess managedagents.Session) float64 {
	if sess.Usage == nil {
		return 0
	}
	cents, err := strconv.ParseFloat(sess.Usage.ListCost.Amount, 64)
	if err != nil {
		return 0
	}
	return cents / 100
}
