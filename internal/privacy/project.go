package privacy

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// Mode is the user-selected privacy posture for one operation. Retention and
// provider posture are separate concerns: Incognito changes local persistence,
// while Strict strengthens the provider data-use requirement.
type Mode string

const (
	ModeStandard  Mode = "standard"
	ModeIncognito Mode = "incognito"
	ModeStrict    Mode = "strict"
)

// ParseMode keeps the empty-value compatibility contract explicit: callers
// that have no saved preference use Standard. Unknown values fail closed
// rather than silently degrading to Standard.
func ParseMode(raw string) (Mode, error) {
	switch mode := Mode(strings.ToLower(strings.TrimSpace(raw))); mode {
	case "", ModeStandard:
		return ModeStandard, nil
	case ModeIncognito, ModeStrict:
		return mode, nil
	default:
		return "", fmt.Errorf("invalid privacy mode %q", raw)
	}
}

// Classification is the sensitivity of project context before any content is
// inspected. It is deliberately small so launch decisions remain auditable.
type Classification string

const (
	ClassificationPublic       Classification = "public"
	ClassificationInternal     Classification = "internal"
	ClassificationConfidential Classification = "confidential"
	ClassificationRestricted   Classification = "restricted"
)

// ProjectPolicy is the committed, non-secret privacy contract in a project's
// [privacy] manifest table. SensitivePatterns are regular expressions, but
// neither the expressions nor their matched values appear in scan findings.
type ProjectPolicy struct {
	Classification    Classification `toml:"classification" json:"classification"`
	MinimumPosture    Status         `toml:"minimum_posture" json:"minimum_posture,omitempty"`
	RestrictedPaths   []string       `toml:"restricted_paths" json:"restricted_paths,omitempty"`
	Categories        []string       `toml:"categories" json:"categories,omitempty"`
	SensitivePatterns []string       `toml:"sensitive_patterns" json:"sensitive_patterns,omitempty"`
}

func (p ProjectPolicy) EffectiveClassification() Classification {
	if p.Classification == "" {
		return ClassificationInternal
	}
	return p.Classification
}

func (p ProjectPolicy) EffectiveMinimumPosture() Status {
	if p.MinimumPosture != "" {
		return p.MinimumPosture
	}
	switch p.EffectiveClassification() {
	case ClassificationConfidential:
		return StatusAttestedNoTraining
	case ClassificationRestricted:
		return StatusVerifiedNoTraining
	default:
		return StatusUnknown
	}
}

func (p ProjectPolicy) Validate() error {
	switch p.EffectiveClassification() {
	case ClassificationPublic, ClassificationInternal, ClassificationConfidential, ClassificationRestricted:
	default:
		return fmt.Errorf("privacy.classification must be public, internal, confidential, or restricted (got %q)", p.Classification)
	}
	switch p.EffectiveMinimumPosture() {
	case StatusUnknown, StatusAttestedNoTraining, StatusVerifiedNoTraining, StatusLocal:
	default:
		return fmt.Errorf("privacy.minimum_posture must be unknown, attested_no_training, verified_no_training, or local (got %q)", p.MinimumPosture)
	}
	for _, raw := range p.RestrictedPaths {
		path := filepath.ToSlash(strings.TrimSpace(raw))
		if path == "" || filepath.IsAbs(path) || path == ".." || strings.HasPrefix(path, "../") {
			return fmt.Errorf("privacy.restricted_paths entry %q must be project-relative", raw)
		}
	}
	for i, pattern := range p.SensitivePatterns {
		if strings.TrimSpace(pattern) == "" {
			return fmt.Errorf("privacy.sensitive_patterns[%d] is empty", i)
		}
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("privacy.sensitive_patterns[%d] is invalid: %w", i, err)
		}
	}
	return nil
}

type DecisionName string

const (
	DecisionAllow      DecisionName = "allow"
	DecisionRequireAck DecisionName = "require_ack"
	DecisionBlock      DecisionName = "block"
)

type Decision struct {
	Decision          DecisionName      `json:"decision"`
	Classification    Classification    `json:"classification"`
	ObservedPosture   Status            `json:"observed_posture"`
	RequiredPosture   Status            `json:"required_posture"`
	Reason            string            `json:"reason"`
	FindingCount      int               `json:"finding_count"`
	RestrictedContext bool              `json:"restricted_context"`
	Cause             DecisionCause     `json:"cause"`
	RequirementSource RequirementSource `json:"requirement_source"`
	// Additive owner-message fields (omitted when empty). Labelled means the
	// decision is allow because an owner-written message carried only personal
	// data that was labelled instead of blocked. The category list lives on
	// privacygate.Result so Decision stays comparable.
	Labelled        bool   `json:"labelled,omitempty"`
	Authorship      string `json:"authorship,omitempty"`
	RuleID          string `json:"rule_id,omitempty"`
	RuleSource      string `json:"rule_source,omitempty"`
	InsertedContent bool   `json:"inserted_content,omitempty"`
}

// EvaluateProject is the no-egress preview used by the CLI and composer. It
// does not launch a provider; the mandatory launch seam consumes this same
// decision in the following Mission slice.
func EvaluateProject(policy ProjectPolicy, posture Status, scan ScanResult) Decision {
	classification := policy.EffectiveClassification()
	required := policy.EffectiveMinimumPosture()
	source := RequirementNone
	if policy.MinimumPosture != "" {
		source = RequirementExplicit
	} else if classification == ClassificationConfidential || classification == ClassificationRestricted {
		source = RequirementClassification
	}
	decision := Decision{
		Decision:          DecisionAllow,
		Classification:    classification,
		ObservedPosture:   posture,
		RequiredPosture:   required,
		FindingCount:      len(scan.Findings),
		RestrictedContext: scan.RestrictedContext,
		Reason:            "project posture requirement satisfied",
		Cause:             CauseSatisfied,
		RequirementSource: source,
	}
	for _, finding := range scan.Findings {
		if finding.Category == "credential" {
			decision.Decision = DecisionBlock
			decision.Cause = CauseCredential
			decision.Reason = "credential-like material must not leave the workspace"
			return decision
		}
	}
	if scan.RestrictedContext && required == StatusUnknown {
		required = StatusVerifiedNoTraining
		decision.RequiredPosture = required
		decision.RequirementSource = RequirementRestricted
	}
	if !postureSatisfies(posture, required) {
		decision.Decision = DecisionBlock
		switch decision.RequirementSource {
		case RequirementExplicit:
			decision.Cause = CauseMinimumPosture
		case RequirementClassification:
			decision.Cause = CauseClassificationPosture
		case RequirementRestricted:
			decision.Cause = CauseRestrictedContext
		default:
			decision.Cause = CauseProviderPosture
		}
		decision.Reason = fmt.Sprintf("provider posture %s does not satisfy %s", posture, required)
		return decision
	}
	if len(policy.Categories) > 0 && (classification == ClassificationPublic || classification == ClassificationInternal) {
		decision.Decision = DecisionRequireAck
		decision.Cause = CauseSensitiveCategories
		decision.Reason = "project declares sensitive data categories; confirm classification before launch"
		return decision
	}
	if len(scan.Findings) > 0 && (classification == ClassificationPublic || classification == ClassificationInternal) {
		decision.Decision = DecisionRequireAck
		decision.Cause = CauseSensitiveFindings
		decision.Reason = "local scan found sensitive context; review findings before launch"
	}
	return decision
}

// ApplyMode strengthens an already-computed project decision without changing
// its evidence. Incognito affects retention rather than provider data use, so
// it leaves the decision unchanged; durable sync callers must separately
// refuse Incognito because synchronization itself is persistence.
func ApplyMode(decision Decision, mode Mode) (Decision, error) {
	switch mode {
	case ModeStandard, ModeIncognito:
		return decision, nil
	case ModeStrict:
		if decision.Decision != DecisionBlock &&
			decision.ObservedPosture != StatusLocal &&
			decision.ObservedPosture != StatusVerifiedNoTraining &&
			decision.ObservedPosture != StatusAttestedNoTraining {
			decision.Decision = DecisionBlock
			decision.Cause = CauseStrictMode
			decision.RequirementSource = RequirementStrict
			decision.RequiredPosture = StatusAttestedNoTraining
			decision.Reason = "Strict Privacy requires a local or no-training Profile"
		}
		return decision, nil
	default:
		return decision, fmt.Errorf("invalid privacy mode %q", mode)
	}
}

func postureSatisfies(observed, required Status) bool {
	if required == StatusUnknown {
		return observed != ""
	}
	switch required {
	case StatusAttestedNoTraining:
		return observed == StatusAttestedNoTraining || observed == StatusVerifiedNoTraining || observed == StatusLocal
	case StatusVerifiedNoTraining:
		return observed == StatusVerifiedNoTraining || observed == StatusLocal
	case StatusLocal:
		return observed == StatusLocal
	default:
		return false
	}
}

func ValidateProjectPolicy(p ProjectPolicy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.MinimumPosture == StatusTrainingEligible {
		return errors.New("training_eligible is an observed posture, not a safe minimum")
	}
	return nil
}
