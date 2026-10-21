package privacy

// DecisionCause is the primary evaluator branch, not an authorization. Other
// constraints can be masked by that branch; AssessOverride checks them too.
type DecisionCause string

const (
	CauseSatisfied             DecisionCause = "satisfied"
	CauseCredential            DecisionCause = "credential"
	CauseMinimumPosture        DecisionCause = "minimum_posture"
	CauseClassificationPosture DecisionCause = "classification_posture"
	CauseRestrictedContext     DecisionCause = "restricted_context"
	CauseProviderPosture       DecisionCause = "provider_posture"
	CauseSensitiveCategories   DecisionCause = "sensitive_categories"
	CauseSensitiveFindings     DecisionCause = "sensitive_findings"
	CauseStrictMode            DecisionCause = "strict_mode"
)

// RequirementSource distinguishes a project declaration from its equal-valued
// classification default. Decision remains comparable; neither enum holds text
// scanned from a project or a provider response.
type RequirementSource string

const (
	RequirementNone           RequirementSource = "none"
	RequirementExplicit       RequirementSource = "explicit_minimum"
	RequirementClassification RequirementSource = "classification"
	RequirementRestricted     RequirementSource = "restricted_context"
	RequirementStrict         RequirementSource = "strict"
)

// RestrictedSources is additive evidence provenance. Old cache entries with a
// true RestrictedContext and no source are unknown, never class-only. These
// flags do not change scan findings, policy or the legacy decision.
type RestrictedSources uint8

const (
	RestrictedObservedPath RestrictedSources = 1 << iota
	RestrictedOpaquePath
	RestrictedOpaqueClassification
	RestrictedUnknown
)

const knownRestrictedSources = RestrictedObservedPath | RestrictedOpaquePath | RestrictedOpaqueClassification | RestrictedUnknown

func (s ScanResult) NormalizedRestrictedSources() RestrictedSources {
	sources := s.RestrictedSources
	if sources&^knownRestrictedSources != 0 || (!s.RestrictedContext && sources != 0) || (s.RestrictedContext && sources == 0) {
		sources |= RestrictedUnknown
	}
	return sources
}

// AddRestrictedSource preserves existing unknown provenance before adding new
// evidence. In particular adding class metadata must not launder a cached bool.
func (s *ScanResult) AddRestrictedSource(source RestrictedSources) {
	s.RestrictedSources = s.NormalizedRestrictedSources() | source
	s.RestrictedContext = true
}
