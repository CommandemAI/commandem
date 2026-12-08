package agentpolicy

import "github.com/CommandemAI/commandem/internal/policy"

// YOLO decision (Mission m-9f0d252a, plan YO-4). Pure and deterministic: the
// caller passes the facts it already computed for the call, and the grant's
// liveness is decided by the caller from its in-memory state (never a file).

// Verdicts.
const (
	YOLOAllow  = "allow"
	YOLOCard   = "card"
	YOLORefuse = "refuse"
)

// Causes. Equal to the journal causes in internal/agents (pinned by a test
// there; this package cannot import that one).
const (
	YOLOCauseYOLO       = "yolo"
	YOLOCausePublishing = "publishing"
	YOLOCauseYOLOPub    = "yolo_publishing"
	YOLOCauseApproval   = "approval_list"
	YOLOCauseFloorLift  = "floor_lift"
	YOLOCauseDeny       = "deny"
)

// YOLOInput is one call's facts under a live YOLO grant.
type YOLOInput struct {
	OwnerDenied     bool              // an owner or repository Deny matched
	OwnerAsk        bool              // an owner or repository Ask matched
	Hits            []Hit             // ClassifyProtected output
	Publishing      []PublishHit      // PublishingMatch output
	PublishingOptIn bool              // the publishing opt-in is live
	Lifted          func(string) bool // exact named-entry lift (Effective.NamedLifted)
}

// YOLOResult is the decision, the journal cause, the deciding rule, and every
// rule YOLO allowed past (for the audit row's causes).
type YOLOResult struct {
	Verdict string
	Cause   string
	Rule    string
	Past    []string
}

// YOLODecision applies the owner's YOLO rules in order: Deny refuses; an
// unlifted approval-list entry cards (a lifted one allows with floor_lift);
// publishing refuses unless the opt-in is live; everything else allows and
// is logged, naming what would otherwise have stopped it.
func YOLODecision(in YOLOInput) YOLOResult {
	if in.OwnerDenied {
		return YOLOResult{Verdict: YOLORefuse, Cause: YOLOCauseDeny}
	}
	lifted := func(e string) bool { return in.Lifted != nil && in.Lifted(e) }
	liftedApproval := ""
	for _, h := range in.Hits {
		if h.Tier != policy.TierApproval {
			continue
		}
		if !lifted(h.Entry) {
			return YOLOResult{Verdict: YOLOCard, Cause: YOLOCauseApproval, Rule: h.Entry}
		}
		liftedApproval = h.Entry
	}
	if len(in.Publishing) > 0 {
		if !in.PublishingOptIn {
			return YOLOResult{Verdict: YOLORefuse, Cause: YOLOCausePublishing, Rule: in.Publishing[0].Name}
		}
		return YOLOResult{Verdict: YOLOAllow, Cause: YOLOCauseYOLOPub, Rule: in.Publishing[0].Name}
	}
	if liftedApproval != "" {
		return YOLOResult{Verdict: YOLOAllow, Cause: YOLOCauseFloorLift, Rule: liftedApproval}
	}
	r := YOLOResult{Verdict: YOLOAllow, Cause: YOLOCauseYOLO}
	for _, h := range in.Hits {
		r.Past = append(r.Past, h.Entry)
	}
	if in.OwnerAsk {
		r.Past = append(r.Past, "ask_rule")
	}
	if len(r.Past) > 0 {
		r.Rule = r.Past[0]
	}
	return r
}
