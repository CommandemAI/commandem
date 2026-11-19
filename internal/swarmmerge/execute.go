package swarmmerge

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// RepositoryBinding selects ONE exact local project/common directory. These
// declarations are re-observed, not trusted clean/current/authorization flags.
type RepositoryBinding struct{ Project, Primary, CommonDir, TrunkRef, TrunkOID string }
type SourceBinding struct{ WorkerID, Directory, Ref, OID string }
type RebaseIdentity struct{ Name, Email string }

// ExecuteRequest is a frozen planning snapshot. It is not a caller-authentication
// boundary. Execute never accepts a caller-supplied guard or gate-pass result.
// Callers must not concurrently mutate Go inputs or process environment.
type ExecuteRequest struct {
	Swarm         *swarm.Swarm
	Runs          []agents.AgentRun
	Receipts      []agents.Receipt
	Facts         []BranchFact
	Selected      []string
	Sources       []SourceBinding
	Repository    RepositoryBinding
	ScratchParent string
	Identity      RebaseIdentity
}

type GateObservation struct {
	CWD           string `json:"cwd,omitempty"`
	Head          string `json:"head,omitempty"`
	CommandDigest string `json:"command_digest,omitempty"`
	Started       bool   `json:"started"`
	Waited        bool   `json:"waited"`
	ExitKnown     bool   `json:"exit_known"`
	ExitCode      int    `json:"exit_code"`
	Outcome       string `json:"outcome"`
	Output        string `json:"output,omitempty"`
	Truncated     bool   `json:"truncated"`
}
type ExecuteOutcome struct {
	WorkerID string `json:"worker_id"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	// ReasonDetail names the evidence behind owned_group_not_absent (which
	// command, present vs unresolved, probes, elapsed, errno). Diagnostic only.
	ReasonDetail     string          `json:"reason_detail,omitempty"`
	BaseOID          string          `json:"base_oid,omitempty"`
	TestedOID        string          `json:"tested_oid,omitempty"`
	ObservedTrunkOID string          `json:"observed_trunk_oid,omitempty"`
	Guard            *GuardEvidence  `json:"guard,omitempty"`
	Gate             GateObservation `json:"gate"`
	MergeStarted     bool            `json:"merge_started"`
	MergeExitKnown   bool            `json:"merge_exit_known"`
	MergeExitCode    int             `json:"merge_exit_code"`
	HookOutcome      string          `json:"hook_outcome"`
	Output           string          `json:"output,omitempty"`
	OutputTruncated  bool            `json:"output_truncated"`
	ScratchRetained  string          `json:"scratch_retained,omitempty"`
	Cleanup          string          `json:"cleanup"`
}
type ExecuteResult struct {
	Outcomes []ExecuteOutcome `json:"outcomes"`
	Reason   string           `json:"reason"`
	// ReasonDetail is set whenever a command refused on its owned group, even if
	// the caller renamed the reason (e.g. trunk_ref_invalid): which
	// command, present vs unresolved, probes, elapsed, errno).
	ReasonDetail     string   `json:"reason_detail,omitempty"`
	Reservation      string   `json:"reservation"`
	ObservedTrunkOID string   `json:"observed_trunk_oid,omitempty"`
	Limitations      []string `json:"limitations"`
}

type executeLimits struct {
	command, gate, total, drain    time.Duration
	metadata, totalMetadata, human int64
}

var swarmExecuteLimits = executeLimits{30 * time.Second, 120 * time.Second, 15 * time.Minute, time.Second, 1 << 20, 16 << 20, 64 << 10}

// Execute rebases only owned detached scratch trees, guards exact committed
// source BEFORE a real gate, and ff-merges only its exact tested object. Normal
// primary hooks remain enabled. Gates/hooks are arbitrary code, NOT sandboxed.
// No CLI, provider, automatic merge trigger, push or rollback is implied.
func Execute(ctx context.Context, request ExecuteRequest) (ExecuteResult, error) {
	return executeUsing(ctx, request, nil)
}

func executeUsing(ctx context.Context, request ExecuteRequest, runner executeRunner) (result ExecuteResult, err error) {
	result = ExecuteResult{Outcomes: []ExecuteOutcome{}, Reason: "invalid", Reservation: "not_acquired", Limitations: []string{
		"same-engine reservation only; external Git and workbench land do not honor it; no atomic head/namespace CAS",
		"gate/hooks/helpers are not sandboxed; ignored, transient and external mutations are not ruled out",
		"normal hook outcome is unknown without an independent receipt, even when Git exits zero",
		"Start/AST/OS scheduling are not hard wall-clock bounds; escaped descendants are outside owned-group cleanup",
	}}
	var adapterRef *executeAdapter
	fail := func(reason string) (ExecuteResult, error) {
		result.Reason = reason
		if adapterRef != nil && adapterRef.groupRefusal != "" {
			result.ReasonDetail = adapterRef.groupRefusal
		}
		return result, errors.New("swarm merge: " + reason)
	}
	if !guardPlatformSupported() {
		return fail("unsupported_platform")
	}
	if ctx == nil {
		return fail("context_missing")
	}
	frozen, candidates, reason := freezeExecute(request)
	if reason != "" {
		return fail(reason)
	}
	if len(candidates) == 0 {
		result.Reason = "no_selected_candidates"
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, swarmExecuteLimits.total)
	defer cancel()
	adapter, reason := newExecuteAdapter(frozen, runner)
	adapterRef = adapter
	if reason != "" {
		return fail(reason)
	}
	trunk := strings.ToLower(frozen.Repository.TrunkOID)
	sources := map[string]SourceBinding{}
	for _, s := range frozen.Sources {
		sources[s.WorkerID] = s
	}
	// Every selected binding is observed before reservation or scratch creation.
	if reason = adapter.preflight(ctx, trunk, candidates, sources); reason != "" {
		return fail(reason)
	}
	if ctx.Err() != nil {
		return fail("execution_canceled")
	}
	reservation, reason := adapter.reserve()
	if reservation == nil {
		return fail(reason)
	}
	result.Reservation = "held_same_engine_only"
	defer func() {
		if why := reservation.release(); why != "" {
			result.Reservation = why
			result.Reason = "reservation_release_incomplete"
			if err == nil {
				err = errors.New("swarm merge: reservation_release_incomplete")
			}
		} else {
			result.Reservation = "released"
		}
	}()
	if reason != "" {
		result.Reservation = "created_but_failed"
		return fail(reason)
	}
	for i, candidate := range candidates {
		out := ExecuteOutcome{WorkerID: candidate.WorkerID, State: "invalid", BaseOID: trunk, HookOutcome: "unknown", Cleanup: "not_created", Gate: GateObservation{Outcome: "not_started"}}
		stop := false
		source := sources[candidate.WorkerID]
		if ctx.Err() != nil {
			out.Reason = "execution_canceled"
			stop = true
		} else if why := adapter.bindings(ctx, trunk, source); why != "" {
			out.Reason = why
			stop = true
		}
		var scratch *executeScratch
		if !stop {
			scratch, reason = adapter.scratch(ctx, source.OID)
			if reason != "" {
				out.Reason = reason
				stop = true
			}
		}
		if !stop {
			// Only a detached owned scratch is ever rebased.
			mergeBase, why := adapter.mergeBase(ctx, trunk, source.OID)
			if why != "" {
				out.Reason = why
				stop = true
			} else {
				rebaseDir := scratch.directory
				if why = adapter.rebase(ctx, rebaseDir, trunk, mergeBase); why != "" {
					out.Reason = why
					stop = true
					if why == "scratch_rebase_conflict_or_failure" {
						adapter.abortScratch(ctx, scratch)
					}
				}
			}
		}
		if !stop {
			tested, why := adapter.scratchHead(ctx, scratch)
			if why != "" {
				out.Reason = why
				stop = true
			} else {
				out.TestedOID = tested
				evidence := adapter.inspectGuard(ctx, scratch.directory, trunk, tested)
				out.Guard = &evidence
				if evidence.BaseOID != trunk || evidence.CandidateOID != tested || !evidence.Eligible() {
					out.State = "blocked"
					out.Reason = "committed_guard_refused"
					stop = true
				}
			}
		}
		if !stop {
			if why := adapter.verifyScratch(ctx, scratch, out.TestedOID); why != "" {
				out.Reason = why
				stop = true
			} else {
				digest := sha256.Sum256([]byte(candidate.Gate))
				out.Gate = GateObservation{CWD: scratch.directory, Head: out.TestedOID, CommandDigest: fmt.Sprintf("%x", digest), Outcome: "invalid"}
				observed := adapter.gate(ctx, scratch.directory, candidate.Gate)
				out.Gate.Started, out.Gate.Waited, out.Gate.ExitKnown, out.Gate.ExitCode = observed.started, observed.waited, observed.exitKnown, observed.exit
				out.Gate.Output, out.Gate.Truncated = string(observed.output), observed.truncated
				if observed.reason != "" || !observed.started || !observed.waited || !observed.exitKnown {
					out.Reason = "gate_invalid"
					stop = true
				} else if observed.exit != 0 {
					out.Gate.Outcome = "fail"
					out.State = "gate_failed"
					out.Reason = "gate_nonzero"
					stop = true
				} else {
					out.Gate.Outcome = "pass"
				}
			}
		}
		if !stop {
			if why := adapter.verifyScratch(ctx, scratch, out.TestedOID); why != "" {
				out.Reason = why
				stop = true
			} else if why = adapter.bindings(ctx, trunk, source); why != "" {
				out.Reason = why
				stop = true
			} else {
				ahead, behind, why := adapter.divergence(ctx, scratch.directory, trunk, out.TestedOID)
				if why != "" {
					out.Reason = why
					stop = true
				} else {
					state := workbench.State{Dir: scratch.directory, Branch: "detached@" + out.TestedOID, Trunk: frozen.Repository.TrunkRef, Dirty: false, Ahead: ahead, Behind: behind}
					// Dirty=false is set only after actual full-status clean observation above.
					action, decisionErr := workbench.DecideLand(state)
					if decisionErr != nil || action.Rebase {
						out.Reason = "land_decision_refused"
						stop = true
					} else if action.NoOp {
						out.State = "noop"
						out.Reason = "already_equal"
					} else if !action.FF {
						out.Reason = "land_decision_refused"
						stop = true
					} else if ctx.Err() != nil {
						out.Reason = "execution_canceled"
						stop = true
					} else if why = adapter.bindings(ctx, trunk, source); why != "" {
						out.Reason = why
						stop = true
					} else if why = reservation.check(); why != "" {
						out.Reason = why
						stop = true
					} else {
						merged := adapter.merge(ctx, out.TestedOID)
						out.MergeStarted, out.MergeExitKnown, out.MergeExitCode = merged.started, merged.exitKnown, merged.exit
						out.Output, out.OutputTruncated = string(merged.output), merged.truncated
						observed, observationReason := adapter.observedPrimary(ctx)
						out.ObservedTrunkOID = observed
						result.ObservedTrunkOID = observed
						if observed == out.TestedOID {
							out.State = "landed"
							trunk = observed
							if merged.reason != "" || !merged.exitKnown || merged.exit != 0 || observationReason != "" {
								out.State = "landed_with_error"
								out.Reason = "merge_or_postcheck_incomplete"
								stop = true
							}
						} else {
							out.State = "land_unknown"
							out.Reason = "post_merge_head_unbound"
							stop = true
						}
						if why = adapter.source(ctx, source); why != "" {
							out.Reason = "source_changed_after_merge"
							stop = true
							if out.State == "landed" {
								out.State = "landed_with_error"
							}
						}
					}
				}
			}
		}
		if scratch != nil {
			out.Cleanup = adapter.cleanup(ctx, scratch)
			if out.Cleanup != "removed" {
				out.ScratchRetained = scratch.directory
				if out.Reason == "" {
					out.Reason = "cleanup_incomplete"
				}
				stop = true
			}
		}
		if out.Reason == "owned_group_not_absent" {
			out.ReasonDetail = adapter.groupRefusal
		}
		result.Outcomes = append(result.Outcomes, out)
		if stop {
			for _, later := range candidates[i+1:] {
				result.Outcomes = append(result.Outcomes, ExecuteOutcome{WorkerID: later.WorkerID, State: "unattempted", Reason: "prior_candidate_stopped", HookOutcome: "unknown", Cleanup: "not_created", Gate: GateObservation{Outcome: "not_started"}})
			}
			return fail(out.Reason)
		}
	}
	result.Reason = "completed"
	return result, nil
}

func freezeExecute(r ExecuteRequest) (ExecuteRequest, []Candidate, string) {
	// Length admission happens BEFORE any copying or serialization of raw records.
	if r.Swarm == nil || len(r.Swarm.Workers) > 256 || len(r.Runs) > 4096 || len(r.Receipts) > 4096 || len(r.Facts) > 4096 || len(r.Sources) > 256 || len(r.Selected) > 256 {
		return r, nil, "request_count_limit"
	}
	used := 0
	size := func(values ...string) bool {
		for _, s := range values {
			if len(s) > (1<<20)-used {
				return false
			}
			used += len(s)
		}
		return true
	}
	if !size(r.Repository.Project, r.Repository.Primary, r.Repository.CommonDir, r.Repository.TrunkRef, r.Repository.TrunkOID, r.ScratchParent, r.Identity.Name, r.Identity.Email) {
		return r, nil, "request_size_limit"
	}
	if !executeIdentity(r.Identity) {
		return r, nil, "rebase_identity_invalid"
	}
	// Project only fields read by BuildPlan/BuildReport, not unbounded unused logs,
	// events, tasks, evaluation arrays or arbitrary provider payloads.
	s := &swarm.Swarm{SchemaVersion: r.Swarm.SchemaVersion, Verify: r.Swarm.Verify}
	if !size(s.Verify) {
		return r, nil, "request_size_limit"
	}
	for _, w := range r.Swarm.Workers {
		if !size(w.ID, w.Project, w.RunID, w.Branch, w.Verify, string(w.State)) {
			return r, nil, "request_size_limit"
		}
		x := swarm.Worker{ID: w.ID, Project: w.Project, RunID: w.RunID, Branch: w.Branch, Verify: w.Verify, State: w.State}
		if w.Outcome != nil {
			if !size(w.Outcome.Phase, w.Outcome.Reason, w.Outcome.Graded) {
				return r, nil, "request_size_limit"
			}
			x.Outcome = &swarm.Outcome{Phase: w.Outcome.Phase, Reason: w.Outcome.Reason, Graded: w.Outcome.Graded, VacuousVerify: w.Outcome.VacuousVerify, FinishedAt: w.Outcome.FinishedAt}
		}
		s.Workers = append(s.Workers, x)
	}
	frozen := ExecuteRequest{Swarm: s, Repository: r.Repository, ScratchParent: r.ScratchParent, Identity: r.Identity}
	for _, v := range r.Runs {
		if !size(v.RunID, string(v.Phase), v.Reason, v.WorktreeBranch, v.VerifyCmd) {
			return r, nil, "request_size_limit"
		}
		frozen.Runs = append(frozen.Runs, agents.AgentRun{RunID: v.RunID, Phase: v.Phase, Reason: v.Reason, WorktreeBranch: v.WorktreeBranch, VerifyCmd: v.VerifyCmd, StartedAt: v.StartedAt, EndedAt: v.EndedAt})
	}
	for _, v := range r.Receipts {
		if !size(v.RunID, v.Reason, v.Graded, v.Branch) {
			return r, nil, "request_size_limit"
		}
		frozen.Receipts = append(frozen.Receipts, agents.Receipt{RunID: v.RunID, Reason: v.Reason, Graded: v.Graded, Branch: v.Branch, VacuousVerify: v.VacuousVerify, FinishedAt: v.FinishedAt})
	}
	for _, v := range r.Facts {
		if !size(v.Project, v.WorkerID, v.Branch, v.Head, v.Gate, v.ProjectCheck) {
			return r, nil, "request_size_limit"
		}
		frozen.Facts = append(frozen.Facts, v)
	}
	sourceByID := map[string]SourceBinding{}
	sourceDirs := map[string]bool{}
	for _, v := range r.Sources {
		if !size(v.WorkerID, v.Directory, v.Ref, v.OID) {
			return r, nil, "request_size_limit"
		}
		if v.WorkerID == "" || sourceByID[v.WorkerID].WorkerID != "" || sourceDirs[v.Directory] {
			return r, nil, "duplicate_binding"
		}
		sourceByID[v.WorkerID] = v
		sourceDirs[v.Directory] = true
		frozen.Sources = append(frozen.Sources, v)
	}
	wanted := map[string]bool{}
	for _, v := range r.Selected {
		if !size(v) {
			return r, nil, "request_size_limit"
		}
		if v == "" || wanted[v] {
			return r, nil, "duplicate_selection"
		}
		wanted[v] = true
		frozen.Selected = append(frozen.Selected, v)
	}
	plan := BuildPlan(frozen.Swarm, frozen.Runs, frozen.Receipts, frozen.Facts)
	candidates := []Candidate{}
	for _, c := range plan.Eligible {
		if !wanted[c.WorkerID] {
			continue
		}
		binding, ok := sourceByID[c.WorkerID]
		if !ok || c.Project != r.Repository.Project || binding.Ref != "refs/heads/"+c.Branch || !objectID(binding.OID) || !strings.EqualFold(binding.OID, c.Head) || binding.Directory == r.Repository.Primary || len(c.Gate) > 32<<10 || strings.IndexByte(c.Gate, 0) >= 0 {
			return r, nil, "selection_binding_invalid"
		}
		c.Head = strings.ToLower(c.Head)
		candidates = append(candidates, c)
		delete(wanted, c.WorkerID)
	}
	if len(wanted) != 0 {
		return r, nil, "selection_not_eligible"
	}
	return frozen, candidates, ""
}
func executeIdentity(i RebaseIdentity) bool {
	word := func(s string) bool {
		if len(s) == 0 || len(s) > 64 {
			return false
		}
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				return false
			}
		}
		return true
	}
	if !word(i.Name) || !strings.HasSuffix(i.Email, "@users.noreply.github.com") {
		return false
	}
	user := strings.TrimSuffix(i.Email, "@users.noreply.github.com")
	if user == "" || len(user) > 128 {
		return false
	}
	for _, c := range user {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._+-", c)) {
			return false
		}
	}
	return true
}
