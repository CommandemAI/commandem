package gatecontract

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*$`)
	hexPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type ValidationIssue struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ValidationIssues []ValidationIssue

func (v ValidationIssues) Error() string {
	if len(v) == 0 {
		return ""
	}
	parts := make([]string, 0, len(v))
	for _, issue := range v {
		parts = append(parts, issue.Path+": "+issue.Message)
	}
	return strings.Join(parts, "; ")
}

func issue(path, code, message string) ValidationIssue {
	return ValidationIssue{Path: path, Code: code, Message: message}
}

func ValidateContract(c GateContract) ValidationIssues {
	var out ValidationIssues
	if c.Format != ContractFormat {
		out = append(out, issue("/format", "unsupported", fmt.Sprintf("must be %q", ContractFormat)))
	}
	if c.SchemaVersion < SchemaVersion {
		out = append(out, issue("/schema_version", "unsupported", fmt.Sprintf("must be at least %d", SchemaVersion)))
	}
	if !validID(c.ID) {
		out = append(out, issue("/id", "invalid", "must be a lowercase stable identifier"))
	}
	if strings.TrimSpace(c.Title) == "" {
		out = append(out, issue("/title", "required", "must not be empty"))
	}
	if strings.TrimSpace(c.Project) == "" {
		out = append(out, issue("/project", "required", "must not be empty"))
	}
	if strings.TrimSpace(c.Goal) == "" {
		out = append(out, issue("/goal", "required", "must not be empty"))
	}
	if !validAggregation(c.Aggregation) {
		out = append(out, issue("/aggregation", "invalid", "must be all, any, or manual-review"))
	}
	if !validFailureAction(c.FailurePolicy) {
		out = append(out, issue("/failure_policy", "invalid", "must name an explicit failure action"))
	}
	if !validProvenance(c.Provenance.Source) {
		out = append(out, issue("/provenance/source", "invalid", "must name a supported provenance source"))
	}
	if c.Provenance.ReviewedAt != nil && !c.Provenance.Reviewed {
		out = append(out, issue("/provenance/reviewed_at", "inconsistent", "requires reviewed to be true"))
	}
	if len(c.Claims) == 0 {
		out = append(out, issue("/claims", "required", "must contain at least one completion claim"))
	}
	claimIDs := map[string]struct{}{}
	for i, claim := range c.Claims {
		base := fmt.Sprintf("/claims/%d", i)
		if !validID(claim.ID) {
			out = append(out, issue(base+"/id", "invalid", "must be a lowercase stable identifier"))
		} else if _, exists := claimIDs[claim.ID]; exists {
			out = append(out, issue(base+"/id", "duplicate", "must be unique within the contract"))
		}
		claimIDs[claim.ID] = struct{}{}
		if strings.TrimSpace(claim.Statement) == "" {
			out = append(out, issue(base+"/statement", "required", "must state what the gate claims"))
		}
		if len(claim.Evidence) == 0 {
			out = append(out, issue(base+"/evidence", "required", "must name at least one required artifact or observation"))
		}
		evidenceIDs := map[string]struct{}{}
		for j, evidence := range claim.Evidence {
			path := fmt.Sprintf("%s/evidence/%d", base, j)
			if !validID(evidence.ID) {
				out = append(out, issue(path+"/id", "invalid", "must be a lowercase stable identifier"))
			} else if _, exists := evidenceIDs[evidence.ID]; exists {
				out = append(out, issue(path+"/id", "duplicate", "must be unique within the claim"))
			}
			evidenceIDs[evidence.ID] = struct{}{}
			if !validEvidenceKind(evidence.Kind) {
				out = append(out, issue(path+"/kind", "invalid", "must name a supported evidence kind"))
			}
			if strings.TrimSpace(evidence.Description) == "" {
				out = append(out, issue(path+"/description", "required", "must explain what the evidence establishes"))
			}
			if evidence.Path != "" && !validProjectPath(evidence.Path) {
				out = append(out, issue(path+"/path", "unsafe", "must be project-relative and may not traverse parents"))
			}
			if evidence.Kind == EvidenceArtifact && evidence.Path == "" {
				out = append(out, issue(path+"/path", "required", "artifact evidence requires a project-relative path"))
			}
		}
		if len(claim.Checks) == 0 {
			out = append(out, issue(base+"/checks", "required", "must contain at least one check"))
		}
		checkIDs := map[string]struct{}{}
		for j, check := range claim.Checks {
			path := fmt.Sprintf("%s/checks/%d", base, j)
			out = append(out, validateCheck(path, check, evidenceIDs)...)
			if _, exists := checkIDs[check.ID]; exists && check.ID != "" {
				out = append(out, issue(path+"/id", "duplicate", "must be unique within the claim"))
			}
			checkIDs[check.ID] = struct{}{}
		}
	}
	for i, input := range c.ProtectedInputs {
		out = append(out, validateProtectedInput(fmt.Sprintf("/protected_inputs/%d", i), input)...)
	}
	out = append(out, validateMutationPolicy(c.MutationPolicy)...)
	if len(c.Limitations) == 0 {
		out = append(out, issue("/limitations", "required", "must state at least one thing a passing gate does not prove"))
	}
	for i, limitation := range c.Limitations {
		if strings.TrimSpace(limitation) == "" {
			out = append(out, issue(fmt.Sprintf("/limitations/%d", i), "required", "must not be empty"))
		}
	}
	if c.Revision != "" {
		if !validDigest(c.Revision) {
			out = append(out, issue("/revision", "invalid", "must be a sha256: digest"))
		}
		current, err := c.ComputeRevision()
		if err != nil {
			out = append(out, issue("/revision", "unavailable", err.Error()))
		} else if c.Revision != current {
			out = append(out, issue("/revision", "stale", "does not match the authored contract"))
		}
	}
	return out
}

// controlOnlyBranch matches a shell test that treats a non-empty
// COMMANDEM_GATE_CONTROL as "this is a control run".
var controlOnlyBranch = regexp.MustCompile(`-n\s+"?\$\{?COMMANDEM_GATE_CONTROL`)

func validateCheck(path string, c GateCheck, evidenceIDs map[string]struct{}) ValidationIssues {
	var out ValidationIssues
	if !validID(c.ID) {
		out = append(out, issue(path+"/id", "invalid", "must be a lowercase stable identifier"))
	}
	if !validCheckKind(c.Kind) {
		out = append(out, issue(path+"/kind", "invalid", "must name a supported check kind"))
	}
	if len(c.EvidenceIDs) == 0 {
		out = append(out, issue(path+"/evidence_ids", "required", "must connect the check to required evidence"))
	}
	seenEvidence := map[string]struct{}{}
	for i, id := range c.EvidenceIDs {
		if _, exists := evidenceIDs[id]; !exists {
			out = append(out, issue(fmt.Sprintf("%s/evidence_ids/%d", path, i), "unknown", "does not identify evidence in this claim"))
		}
		if _, exists := seenEvidence[id]; exists {
			out = append(out, issue(fmt.Sprintf("%s/evidence_ids/%d", path, i), "duplicate", "must not repeat an evidence identifier"))
		}
		seenEvidence[id] = struct{}{}
	}
	if c.WorkingDirectory != "" && !validProjectPath(c.WorkingDirectory) {
		out = append(out, issue(path+"/working_directory", "unsafe", "must be project-relative and may not traverse parents"))
	}
	if c.TimeoutSeconds < 0 || c.TimeoutSeconds > 86400 {
		out = append(out, issue(path+"/timeout_seconds", "invalid", "must be between 0 and 86400"))
	}
	if (c.Kind == CheckCommand || c.Kind == CheckTest) && controlOnlyBranch.MatchString(c.Command) {
		out = append(out, issue(path+"/command", "ambiguous-control", "COMMANDEM_GATE_CONTROL is set for real execution too (to \"execution\"); branch on a non-empty COMMANDEM_GATE_FIXTURE to detect a control run"))
	}
	switch c.Kind {
	case CheckCommand:
		if strings.TrimSpace(c.Command) == "" {
			out = append(out, issue(path+"/command", "required", "command checks require a command"))
		}
		if c.TimeoutSeconds == 0 {
			out = append(out, issue(path+"/timeout_seconds", "required", "executable checks require a timeout"))
		}
		if c.Expected.ExitCode == nil {
			out = append(out, issue(path+"/expected/exit_code", "required", "command checks require an expected exit code"))
		}
		if c.Expected.ArtifactState != "" || c.Expected.DiffState != "" || c.Expected.TestState != "" || c.Expected.ReviewDecision != "" {
			out = append(out, issue(path+"/expected", "incompatible", "command checks may only declare an exit code"))
		}
	case CheckTest:
		if strings.TrimSpace(c.Command) == "" {
			out = append(out, issue(path+"/command", "required", "test checks require a command"))
		}
		if c.TimeoutSeconds == 0 {
			out = append(out, issue(path+"/timeout_seconds", "required", "executable checks require a timeout"))
		}
		if c.Expected.TestState == "" && c.Expected.ExitCode == nil {
			out = append(out, issue(path+"/expected", "required", "test checks require a test state or exit code"))
		}
		if c.Expected.TestState != "" && c.Expected.TestState != TestPassed && c.Expected.TestState != TestFailed {
			out = append(out, issue(path+"/expected/test_state", "invalid", "must be passed or failed"))
		}
		if c.Expected.ArtifactState != "" || c.Expected.DiffState != "" || c.Expected.ReviewDecision != "" {
			out = append(out, issue(path+"/expected", "incompatible", "test checks may only declare a test state and exit code"))
		}
	case CheckArtifact:
		if !validArtifactState(c.Expected.ArtifactState) {
			out = append(out, issue(path+"/expected/artifact_state", "required", "artifact checks require present or absent"))
		}
		if c.Expected.ExitCode != nil || c.Expected.DiffState != "" || c.Expected.TestState != "" || c.Expected.ReviewDecision != "" {
			out = append(out, issue(path+"/expected", "incompatible", "artifact checks may only declare an artifact state"))
		}
	case CheckDiff:
		if !validDiffState(c.Expected.DiffState) {
			out = append(out, issue(path+"/expected/diff_state", "required", "diff checks require changed or unchanged"))
		}
		if c.Expected.ExitCode != nil || c.Expected.ArtifactState != "" || c.Expected.TestState != "" || c.Expected.ReviewDecision != "" {
			out = append(out, issue(path+"/expected", "incompatible", "diff checks may only declare a diff state"))
		}
	case CheckManualReview:
		if !validReviewDecision(c.Expected.ReviewDecision) {
			out = append(out, issue(path+"/expected/review_decision", "required", "manual review checks require approved or rejected"))
		}
		if c.Expected.ExitCode != nil || c.Expected.ArtifactState != "" || c.Expected.DiffState != "" || c.Expected.TestState != "" {
			out = append(out, issue(path+"/expected", "incompatible", "manual review checks may only declare a review decision"))
		}
	}
	out = append(out, validateControl(path+"/negative_control", c.NegativeControl, ControlRed)...)
	out = append(out, validateControl(path+"/positive_control", c.PositiveControl, ControlGreen)...)
	return out
}

func validateControl(path string, c *ControlSpec, expected ControlOutcome) ValidationIssues {
	if c == nil {
		return nil
	}
	var out ValidationIssues
	if !validProjectPath(c.Fixture) {
		out = append(out, issue(path+"/fixture", "unsafe", "must be a project-relative fixture path"))
	}
	if !validHex(c.FixtureSHA256) {
		out = append(out, issue(path+"/fixture_sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
	}
	if c.Expected != expected {
		out = append(out, issue(path+"/expected", "invalid", fmt.Sprintf("must be %q", expected)))
	}
	return out
}

func validateProtectedInput(path string, input ProtectedInput) ValidationIssues {
	var out ValidationIssues
	if !validProtectedInputKind(input.Kind) {
		out = append(out, issue(path+"/kind", "invalid", "must name a supported protected input kind"))
	}
	if input.Kind == ProtectedBaseRevision {
		if strings.TrimSpace(input.Revision) == "" {
			out = append(out, issue(path+"/revision", "required", "base-revision inputs require a revision"))
		}
		if input.Path != "" {
			out = append(out, issue(path+"/path", "unexpected", "base-revision inputs do not use a path"))
		}
	} else if !validProjectPath(input.Path) {
		out = append(out, issue(path+"/path", "unsafe", "must be project-relative and may not traverse parents"))
	}
	if input.SHA256 != "" && !validHex(input.SHA256) {
		out = append(out, issue(path+"/sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
	}
	return out
}

func validateMutationPolicy(policy MutationPolicy) ValidationIssues {
	var out ValidationIssues
	groups := []struct {
		name  string
		paths []string
	}{{"add", policy.Add}, {"change", policy.Change}, {"rename", policy.Rename}, {"delete", policy.Delete}}
	for _, group := range groups {
		seen := map[string]struct{}{}
		for i, path := range group.paths {
			at := fmt.Sprintf("/mutation_policy/%s/%d", group.name, i)
			if !validProjectPath(path) {
				out = append(out, issue(at, "unsafe", "must be a project-relative path or glob"))
			}
			if _, exists := seen[path]; exists {
				out = append(out, issue(at, "duplicate", "must not repeat a path pattern"))
			}
			seen[path] = struct{}{}
		}
	}
	return out
}

func ValidatePreflight(c GateContract, p GatePreflight) ValidationIssues {
	var out ValidationIssues
	if p.SchemaVersion < SchemaVersion {
		out = append(out, issue("/schema_version", "unsupported", fmt.Sprintf("must be at least %d", SchemaVersion)))
	}
	currentRevision, err := c.ComputeRevision()
	if err != nil {
		out = append(out, issue("/contract_revision", "unavailable", err.Error()))
	} else if p.ContractRevision != currentRevision {
		out = append(out, issue("/contract_revision", "stale", "does not match the authored contract"))
	}
	if p.ContractID != c.ID {
		out = append(out, issue("/contract_id", "mismatch", "does not match the contract id"))
	}
	checkSetHash, err := c.CheckSetHash()
	if err != nil {
		out = append(out, issue("/check_set_hash", "unavailable", err.Error()))
	} else if p.CheckSetHash != checkSetHash {
		out = append(out, issue("/check_set_hash", "stale", "does not match the contract checks"))
	}
	if !validDigest(p.ContractRevision) {
		out = append(out, issue("/contract_revision", "invalid", "must be a sha256: digest"))
	}
	if !validDigest(p.CheckSetHash) {
		out = append(out, issue("/check_set_hash", "invalid", "must be a sha256: digest"))
	}
	if !validPreflightStatus(p.Status) {
		out = append(out, issue("/status", "invalid", "must be passed, failed, or infrastructure-error"))
	}
	if p.StartedAt.IsZero() || p.FinishedAt.IsZero() || p.FinishedAt.Before(p.StartedAt) {
		out = append(out, issue("/finished_at", "invalid", "preflight timestamps must be ordered and non-zero"))
	}
	wanted := map[string]GateCheck{}
	for _, claim := range c.Claims {
		for _, check := range claim.Checks {
			wanted[claim.ID+"\x00"+check.ID] = check
		}
	}
	seen := map[string]struct{}{}
	for i, check := range p.Checks {
		path := fmt.Sprintf("/checks/%d", i)
		key := check.ClaimID + "\x00" + check.CheckID
		contractCheck, exists := wanted[key]
		if !exists {
			out = append(out, issue(path, "unknown", "does not identify a check in this contract"))
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			out = append(out, issue(path, "duplicate", "repeats a contract check"))
		}
		seen[key] = struct{}{}
		hash, hashErr := contractCheck.Hash()
		if hashErr != nil {
			out = append(out, issue(path+"/check_hash", "unavailable", hashErr.Error()))
		} else if check.CheckHash != hash {
			out = append(out, issue(path+"/check_hash", "stale", "does not match the contract check"))
		}
		if !validDigest(check.CheckHash) {
			out = append(out, issue(path+"/check_hash", "invalid", "must be a sha256: digest"))
		}
		out = append(out, validateControlEvidence(path+"/negative", contractCheck.NegativeControl, check.Negative)...)
		out = append(out, validateControlEvidence(path+"/positive", contractCheck.PositiveControl, check.Positive)...)
		if p.Status == PreflightPassed {
			if check.Negative != nil && check.Negative.Observed != check.Negative.Expected {
				out = append(out, issue(path+"/negative/observed", "inconsistent", "a passed preflight requires the negative control to produce its expected outcome"))
			}
			if check.Positive != nil && check.Positive.Observed != check.Positive.Expected {
				out = append(out, issue(path+"/positive/observed", "inconsistent", "a passed preflight requires the positive control to produce its expected outcome"))
			}
		}
	}
	for key := range wanted {
		if _, exists := seen[key]; !exists {
			out = append(out, issue("/checks", "missing", "does not contain evidence for every contract check"))
		}
	}
	return out
}

func validateControlEvidence(path string, spec *ControlSpec, evidence *ControlEvidence) ValidationIssues {
	if spec == nil && evidence == nil {
		return nil
	}
	if spec == nil {
		return ValidationIssues{issue(path, "unexpected", "contract does not define this control")}
	}
	if evidence == nil {
		return ValidationIssues{issue(path, "missing", "contract defines this control but no evidence was recorded")}
	}
	var out ValidationIssues
	if evidence.Fixture != spec.Fixture || evidence.FixtureSHA256 != spec.FixtureSHA256 || evidence.Expected != spec.Expected {
		out = append(out, issue(path, "mismatch", "does not match the frozen control fixture"))
	}
	if !validControlOutcome(evidence.Observed) {
		out = append(out, issue(path+"/observed", "invalid", "must name an observed control outcome"))
	}
	if evidence.DurationMS < 0 {
		out = append(out, issue(path+"/duration_ms", "invalid", "must not be negative"))
	}
	if evidence.OutputSHA256 != "" && !validHex(evidence.OutputSHA256) {
		out = append(out, issue(path+"/output_sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
	}
	if len(evidence.OutputExcerpt) > 4096 {
		out = append(out, issue(path+"/output_excerpt", "too-large", "must be at most 4096 bytes"))
	}
	return out
}

func (c GateContract) Readiness(now time.Time, maxAge time.Duration) Readiness {
	if c.ID == "" {
		return ReadinessMissing
	}
	if !c.Provenance.Reviewed {
		return ReadinessNeedsReview
	}
	revision, err := c.ComputeRevision()
	if err != nil || c.Revision == "" {
		return ReadinessDraft
	}
	if c.Revision != revision {
		return ReadinessStale
	}
	if c.Preflight == nil {
		return ReadinessDraft
	}
	if c.Preflight.ContractRevision != revision {
		return ReadinessStale
	}
	if c.Preflight.Status != PreflightPassed || len(ValidatePreflight(c, *c.Preflight)) != 0 {
		return ReadinessFailed
	}
	if maxAge > 0 && now.Sub(c.Preflight.FinishedAt) > maxAge {
		return ReadinessStale
	}
	return ReadinessPreflighted
}

func ValidateResult(r GateResult) ValidationIssues {
	var out ValidationIssues
	legacy := r.Legacy != nil
	if r.Format != ResultFormat {
		out = append(out, issue("/format", "unsupported", fmt.Sprintf("must be %q", ResultFormat)))
	}
	if r.SchemaVersion < SchemaVersion {
		out = append(out, issue("/schema_version", "unsupported", fmt.Sprintf("must be at least %d", SchemaVersion)))
	}
	if strings.TrimSpace(r.ContractID) == "" || strings.TrimSpace(r.ContractRevision) == "" {
		out = append(out, issue("/contract_id", "required", "contract id and revision are required"))
	}
	if !legacy && !validDigest(r.ContractRevision) {
		out = append(out, issue("/contract_revision", "invalid", "must be a sha256: digest"))
	}
	if legacy && (r.ContractID != "legacy/unknown-contract" || r.Status == ResultPassed) {
		out = append(out, issue("/legacy", "unsafe", "legacy results must use the unknown contract and may not claim passed"))
	}
	if !validResultStatus(r.Status) {
		out = append(out, issue("/status", "invalid", "must name a supported gate result status"))
	}
	if !validAggregation(r.Aggregation) {
		out = append(out, issue("/aggregation", "invalid", "must name a supported aggregation rule"))
	}
	if len(r.Claims) == 0 {
		out = append(out, issue("/claims", "required", "must contain at least one claim result"))
	}
	evidenceIDs := map[string]struct{}{}
	for i, evidence := range r.Evidence {
		path := fmt.Sprintf("/evidence/%d", i)
		if !validID(evidence.ID) {
			out = append(out, issue(path+"/id", "invalid", "must be a lowercase stable identifier"))
		} else if _, exists := evidenceIDs[evidence.ID]; exists {
			out = append(out, issue(path+"/id", "duplicate", "must be unique"))
		}
		evidenceIDs[evidence.ID] = struct{}{}
		if !validEvidenceKind(evidence.Kind) {
			out = append(out, issue(path+"/kind", "invalid", "must name a supported evidence kind"))
		}
		if evidence.Path != "" && !validProjectPath(evidence.Path) {
			out = append(out, issue(path+"/path", "unsafe", "must be project-relative and may not traverse parents"))
		}
		if evidence.SHA256 != "" && !validHex(evidence.SHA256) {
			out = append(out, issue(path+"/sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
		}
		if evidence.SizeBytes < 0 {
			out = append(out, issue(path+"/size_bytes", "invalid", "must not be negative"))
		}
	}
	claimIDs := map[string]struct{}{}
	for i, claim := range r.Claims {
		path := fmt.Sprintf("/claims/%d", i)
		if strings.TrimSpace(claim.ClaimID) == "" {
			out = append(out, issue(path+"/claim_id", "required", "must identify the completion claim"))
		} else if _, exists := claimIDs[claim.ClaimID]; exists {
			out = append(out, issue(path+"/claim_id", "duplicate", "must be unique"))
		}
		claimIDs[claim.ClaimID] = struct{}{}
		if strings.TrimSpace(claim.Statement) == "" {
			out = append(out, issue(path+"/statement", "required", "must retain the claim statement"))
		}
		if !validResultStatus(claim.Status) {
			out = append(out, issue(path+"/status", "invalid", "must name a supported gate result status"))
		}
		if !legacy && len(claim.Checks) == 0 {
			out = append(out, issue(path+"/checks", "required", "modern claim results require at least one check result"))
		}
		checkIDs := map[string]struct{}{}
		for j, check := range claim.Checks {
			checkPath := fmt.Sprintf("%s/checks/%d", path, j)
			if strings.TrimSpace(check.CheckID) == "" {
				out = append(out, issue(checkPath+"/check_id", "required", "must identify the executed check"))
			} else if _, exists := checkIDs[check.CheckID]; exists {
				out = append(out, issue(checkPath+"/check_id", "duplicate", "must be unique within the claim"))
			}
			checkIDs[check.CheckID] = struct{}{}
			if !legacy && !validDigest(check.CheckHash) {
				out = append(out, issue(checkPath+"/check_hash", "invalid", "must be a sha256: digest"))
			}
			if !validResultStatus(check.Status) {
				out = append(out, issue(checkPath+"/status", "invalid", "must name a supported gate result status"))
			}
			if check.DurationMS < 0 {
				out = append(out, issue(checkPath+"/duration_ms", "invalid", "must not be negative"))
			}
			for k, id := range check.EvidenceIDs {
				if _, exists := evidenceIDs[id]; !exists {
					out = append(out, issue(fmt.Sprintf("%s/evidence_ids/%d", checkPath, k), "unknown", "does not identify result evidence"))
				}
			}
		}
	}
	for i, input := range r.ProtectedInputs {
		path := fmt.Sprintf("/protected_inputs/%d", i)
		if !validProtectedInputKind(input.Kind) {
			out = append(out, issue(path+"/kind", "invalid", "must name a supported protected input kind"))
		}
		if input.Path != "" && !validProjectPath(input.Path) {
			out = append(out, issue(path+"/path", "unsafe", "must be project-relative and may not traverse parents"))
		}
		if input.ExpectedSHA256 != "" && !validHex(input.ExpectedSHA256) {
			out = append(out, issue(path+"/expected_sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
		}
		if input.ActualSHA256 != "" && !validHex(input.ActualSHA256) {
			out = append(out, issue(path+"/actual_sha256", "invalid", "must be a lowercase SHA-256 hex digest"))
		}
		if input.Status != InputUnchanged && input.Status != InputChanged && input.Status != InputMissing {
			out = append(out, issue(path+"/status", "invalid", "must be unchanged, changed, or missing"))
		}
	}
	if r.Preflight != nil {
		if !validDigest(r.Preflight.ContractRevision) || !validDigest(r.Preflight.CheckSetHash) {
			out = append(out, issue("/preflight", "invalid", "must reference canonical contract and check-set digests"))
		}
		if r.Preflight.ContractRevision != r.ContractRevision {
			out = append(out, issue("/preflight/contract_revision", "mismatch", "must reference the executed contract revision"))
		}
		if !validPreflightStatus(r.Preflight.Status) {
			out = append(out, issue("/preflight/status", "invalid", "must name a supported preflight status"))
		}
	}
	if len(r.Limitations) == 0 {
		out = append(out, issue("/limitations", "required", "must retain the known limits of the result"))
	}
	for i, limitation := range r.Limitations {
		if strings.TrimSpace(limitation) == "" {
			out = append(out, issue(fmt.Sprintf("/limitations/%d", i), "required", "must not be empty"))
		}
	}
	if !legacy && (r.StartedAt.IsZero() || r.FinishedAt.IsZero()) {
		out = append(out, issue("/finished_at", "required", "modern results require non-zero execution timestamps"))
	}
	if !r.StartedAt.IsZero() && !r.FinishedAt.IsZero() && r.FinishedAt.Before(r.StartedAt) {
		out = append(out, issue("/finished_at", "invalid", "must not precede started_at"))
	}
	return out
}

func validID(value string) bool     { return idPattern.MatchString(value) }
func validHex(value string) bool    { return hexPattern.MatchString(value) }
func validDigest(value string) bool { return digestPattern.MatchString(value) }

func validProjectPath(value string) bool {
	if value == "" || filepath.IsAbs(value) || strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return false
		}
	}
	return true
}

func validCheckKind(v CheckKind) bool {
	return v == CheckCommand || v == CheckArtifact || v == CheckDiff || v == CheckTest || v == CheckManualReview
}
func validEvidenceKind(v EvidenceKind) bool {
	return v == EvidenceArtifact || v == EvidenceObservation || v == EvidenceDiff || v == EvidenceTest || v == EvidenceManualReview
}
func validProtectedInputKind(v ProtectedInputKind) bool {
	return v == ProtectedTest || v == ProtectedFixture || v == ProtectedVerifier || v == ProtectedLockFile || v == ProtectedBaseRevision
}
func validFailureAction(v FailureAction) bool {
	return v == FailureContinue || v == FailureStop || v == FailureRequirePerson || v == FailureMarkInconclusive
}
func validAggregation(v AggregationRule) bool {
	return v == AggregateAll || v == AggregateAny || v == AggregateManualReview
}
func validProvenance(v ProvenanceSource) bool {
	return v == ProvenanceUserAuthored || v == ProvenanceProjectDefault || v == ProvenanceImported || v == ProvenanceModelSuggested
}
func validArtifactState(v ArtifactState) bool   { return v == ArtifactPresent || v == ArtifactAbsent }
func validDiffState(v DiffState) bool           { return v == DiffChanged || v == DiffUnchanged }
func validReviewDecision(v ReviewDecision) bool { return v == ReviewApproved || v == ReviewRejected }
func validPreflightStatus(v PreflightStatus) bool {
	return v == PreflightPassed || v == PreflightFailed || v == PreflightInfrastructureError
}
func validControlOutcome(v ControlOutcome) bool {
	return v == ControlRed || v == ControlGreen || v == ControlInconclusive || v == ControlInfrastructureError
}
func validResultStatus(v ResultStatus) bool {
	return v == ResultPassed || v == ResultRejected || v == ResultTampered || v == ResultVacuous || v == ResultInconclusive || v == ResultInfrastructureError
}
