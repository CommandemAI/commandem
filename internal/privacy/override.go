package privacy

import "errors"

// OverrideRoute describes what owner selection could be relevant to this
// decision. It never permits sending, acknowledges a refusal, or writes state.
type OverrideRoute string

const (
	OverrideNotNeeded  OverrideRoute = "not_needed"
	OverrideSensitive  OverrideRoute = "ordinary_sensitive_review"
	OverrideClassified OverrideRoute = "classified_posture"
	OverrideIneligible OverrideRoute = "ineligible"
)

// OverrideDeny is independent of the primary legacy decision: e.g. credentials
// may mask an unsatisfied Strict requirement. Both must survive assessment.
type OverrideDeny uint8

const (
	DenyCredentials OverrideDeny = 1 << iota
	DenyStrict
	DenyExplicitMinimum
	DenyRestrictedContext
	DenyUnknownCause
)

type OverrideAssessment struct {
	Decision Decision
	Route    OverrideRoute
	DeniedBy OverrideDeny
}

// AssessOverride is a pure classification over validated original inputs. It
// computes the unchanged decision instead of trusting a caller's Reason or a
// generic Refusal. A selected preference still requires future interactive
// authorization, exact binding, audit-before-send and per-use disclosures.
func AssessOverride(policy ProjectPolicy, posture Status, scan ScanResult, mode Mode) (OverrideAssessment, error) {
	if err := policy.Validate(); err != nil {
		return OverrideAssessment{}, errors.New("privacy override: invalid project policy; check commandem.toml [privacy]")
	}
	switch posture {
	case StatusUnknown, StatusTrainingEligible, StatusAttestedNoTraining, StatusVerifiedNoTraining, StatusLocal:
	default:
		return OverrideAssessment{}, errors.New("privacy override: invalid provider posture; check the selected Profile's data-use evidence")
	}
	decision, err := ApplyMode(EvaluateProject(policy, posture, scan), mode)
	if err != nil {
		return OverrideAssessment{}, errors.New("privacy override: invalid mode; select Standard, Incognito or Strict Privacy")
	}
	assessment := OverrideAssessment{Decision: decision, Route: OverrideIneligible}
	for _, finding := range scan.Findings {
		if finding.Category == "credential" {
			assessment.DeniedBy |= DenyCredentials
		}
	}
	if mode == ModeStrict && !postureSatisfies(posture, StatusAttestedNoTraining) {
		assessment.DeniedBy |= DenyStrict
	}
	if policy.MinimumPosture != "" && !postureSatisfies(posture, policy.MinimumPosture) {
		assessment.DeniedBy |= DenyExplicitMinimum
	}
	// Class-only provenance can support the separately selected classified
	// route. Explicit paths or unknown legacy provenance cannot be lifted.
	if decision.Decision == DecisionBlock && scan.NormalizedRestrictedSources()&^RestrictedOpaqueClassification != 0 {
		assessment.DeniedBy |= DenyRestrictedContext
	}
	if assessment.DeniedBy != 0 {
		return assessment, nil
	}
	switch decision.Decision {
	case DecisionAllow:
		assessment.Route = OverrideNotNeeded
	case DecisionRequireAck:
		if decision.Cause == CauseSensitiveFindings || decision.Cause == CauseSensitiveCategories {
			assessment.Route = OverrideSensitive
		}
	case DecisionBlock:
		if decision.Cause == CauseClassificationPosture && decision.RequirementSource == RequirementClassification {
			assessment.Route = OverrideClassified
		}
	}
	if assessment.Route == OverrideIneligible {
		assessment.DeniedBy |= DenyUnknownCause
	}
	return assessment, nil
}

// Selected reports a matching configured selection, NOT launch permission.
// It deliberately has no acknowledgement, audit or provider-send side effect.
func (a OverrideAssessment) Selected(selection OverrideSelection) bool {
	if a.DeniedBy != 0 {
		return false
	}
	switch a.Route {
	case OverrideSensitive:
		return selection.SensitiveReview
	case OverrideClassified:
		return selection.ClassifiedPosture
	default:
		return false
	}
}

// RefusalGuidance provides fixed categories and actual change locations, never
// findings, project paths, raw policy errors or Profile names. No new setting
// key is invented before the owner-settings implementation has been designed.
func (a OverrideAssessment) RefusalGuidance() string {
	var guidance string
	for _, rule := range []struct {
		bit  OverrideDeny
		text string
	}{
		{DenyCredentials, "Credentials: remove credential material from the outgoing message or project files. Neither project override can lift credential findings."},
		{DenyStrict, "Strict Privacy: select a local or no-training Profile, or change Privacy mode in the chat's Privacy menu. Neither project override lifts Strict requirements."},
		{DenyExplicitMinimum, "Explicit minimum posture: select a qualifying Profile or edit commandem.toml [privacy].minimum_posture. Preferences cannot lift this project declaration."},
		{DenyRestrictedContext, "Restricted context: remove the restricted material from this request, or review commandem.toml [privacy].restricted_paths and classification. Preferences cannot lift explicit restricted paths or context with unknown origin."},
		{DenyUnknownCause, "Unrecognized privacy cause: review commandem.toml [privacy] and the selected Profile's data-use evidence. No override is eligible until the cause is known."},
	} {
		if a.DeniedBy&rule.bit != 0 {
			if guidance != "" {
				guidance += "\n"
			}
			guidance += rule.text
		}
	}
	return guidance
}
