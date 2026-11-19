package extract

import (
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func extractW2(result *Result, evidence TransitionEvidence, inventory []core.Session) {
	drop := func(reason string) { result.drop(evidence.ID, "W2", reason) }
	if evidence.ID == "" {
		drop("missing_evidence_id")
		return
	}
	p, m := evidence.Plan, evidence.Manifest
	if p == nil {
		drop("unknown_missing_retained_plan")
		return
	}
	_, revision, err := contextmanifest.RequireDeliveredBridge(m, "")
	if err != nil {
		drop("unsealed_or_canceled_bridge")
		return
	}
	if p.SchemaVersion != transitionplan.SchemaVersion || p.TransitionID != m.Transition.TransitionID || p.PlanRevision != m.Transition.PlanRevision {
		drop("retained_plan_identity_or_revision_mismatch")
		return
	}
	if revision, err := retainedPlanRevision(*p); err != nil || revision != p.PlanRevision {
		drop("retained_plan_content_revision_mismatch")
		return
	}
	if (p.Status != "ready" && p.Status != "needs_review") || len(p.Errors) != 0 {
		drop("retained_plan_blocked_or_invalid")
		return
	}
	if (p.Policy != transitionplan.PolicyMatrixBridge && p.Policy != transitionplan.PolicyEditableHandoff) ||
		p.Intent != transitionplan.IntentContinue || p.Decision.Basis != "user_explicit" || p.Privacy.Mode != "standard" {
		drop("not_explicit_cross_owner_continuation")
		return
	}
	if p.Source == nil || m.SessionID == "" {
		drop("unknown_explicit_prior_target")
		return
	}
	if p.Destination.Provider != m.Agent || p.Destination.Account != m.Account || p.Destination.ProjectID != m.Project || !matchesProject(targetRef(m), m.Project, inventory) {
		drop("sealed_destination_identity_mismatch")
		return
	}
	crossProject, crossOwner := false, false
	for _, reason := range p.Decision.ReasonCodes {
		switch reason {
		case "cross_project_continue":
			crossProject = p.Source.ProjectID != p.Destination.ProjectID
		case "owner_change_continue":
			crossOwner = p.Source.Provider != p.Destination.Provider || p.Source.Account != p.Destination.Account || p.Source.Workspace != p.Destination.Workspace
		case "saved_matrix_bridge":
			drop("saved_preference_is_not_pair_judgment")
			return
		}
	}
	if !crossProject && !crossOwner {
		drop("no_explicit_cross_project_or_owner_reason")
		return
	}
	prior := ref(p.Source.Provider, p.Source.Account, p.Source.Session.NativeSessionID, p.Source.Session.MatrixNodeID)
	if !matchesProject(prior, p.Source.ProjectID, inventory) {
		drop("unknown_explicit_prior_target")
		return
	}
	// resolveMatrixBridge/resolveHandoff bind retained Source.Session to the
	// exact prior source. Never infer that target from any arbitrary accepted
	// candidate or manufacture a policy from Manifest.TransitionRef.
	if p.NativeResume.TargetNativeSessionID != "" || p.NativeResume.TargetMatrixNodeID != "" {
		nativeTarget := ref(p.Source.Provider, p.Source.Account, p.NativeResume.TargetNativeSessionID, p.NativeResume.TargetMatrixNodeID)
		if !sameReference(prior, nativeTarget, inventory) {
			drop("contradictory_explicit_prior_target")
			return
		}
	}
	matches := 0
	for _, entry := range m.Entries {
		if entry.State == "delivered" && entry.Precedence == "matrix" && entry.Permission == "allowed" && entry.Exclusion == "" && sameReference(prior, entryRef(entry), inventory) && entry.Project == p.Source.ProjectID {
			if _, _, err := contextmanifest.RequireDeliveredBridge(m, entry.Identity); err == nil {
				matches++
			}
		}
	}
	if matches != 1 {
		drop("explicit_target_not_uniquely_delivered")
		return
	}
	reads := manifestReads()
	reads = append(reads, fields("transitionplan.Plan", "schema_version", "transition_id", "plan_revision", "status", "errors", "policy", "intent", "decision.basis", "decision.reason_codes",
		"source.project_id", "source.provider", "source.account", "source.workspace", "source.session.matrix_node_id", "source.session.native_session_id",
		"destination.project_id", "destination.provider", "destination.account", "destination.workspace", "privacy.mode", "native_resume.target_native_session_id", "native_resume.target_matrix_node_id")...)
	row := core.WeakRow{ID: evidence.ID, JudgmentEventID: sealedJudgmentEventID(revision), Signal: "W2", Left: targetRef(m), Right: prior, Related: true, Confidence: 0.85, JudgmentAt: m.CapturedAt, Reads: reads}
	row, reason := attachSnapshot(row, evidence.Snapshot, inventory)
	if reason != "" {
		drop(reason)
		return
	}
	result.Weak = append(result.Weak, row)
}

// Schema 1's exact transitionplan.finish representation is an integrity check,
// not a label predicate. Keep this pinned against actual Resolve output in the
// tests: nil collection normalization and blanking PlanRevision are essential.
// A schema revision must be reviewed rather than silently adopting a new hash.
func retainedPlanRevision(plan transitionplan.Plan) (string, error) {
	plan.PlanRevision = ""
	if plan.Decision.ReasonCodes == nil {
		plan.Decision.ReasonCodes = []string{}
	}
	if plan.Validation.SourceRevisions == nil {
		plan.Validation.SourceRevisions = []string{}
	}
	if plan.Bridge.Candidates == nil {
		plan.Bridge.Candidates = []transitionplan.Candidate{}
	}
	return core.Digest(plan)
}
