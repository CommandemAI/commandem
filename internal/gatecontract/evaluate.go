package gatecontract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Evaluate runs the frozen contract against the completed worktree. It uses the
// same bounded runner as preflight and returns claim-level evidence for the
// receipt; it never rewrites the authored contract.
func Evaluate(ctx context.Context, contract GateContract, projectRoot, runID string, changed bool, runner CommandRunner) GateResult {
	if runner == nil {
		runner = RunControl
	}
	now := time.Now().UTC()
	result := GateResult{Format: ResultFormat, SchemaVersion: SchemaVersion, ContractID: contract.ID,
		ContractRevision: contract.Revision, RunID: runID, Status: ResultPassed, Aggregation: contract.Aggregation,
		Claims: []ClaimResult{}, ProtectedInputs: []ProtectedInputFinding{}, Evidence: []EvidenceReference{},
		Limitations: append([]string(nil), contract.Limitations...), StartedAt: now}
	if contract.Preflight != nil {
		result.Preflight = &PreflightReference{ContractRevision: contract.Preflight.ContractRevision, CheckSetHash: contract.Preflight.CheckSetHash, Status: contract.Preflight.Status, FinishedAt: contract.Preflight.FinishedAt}
	}
	for _, input := range contract.ProtectedInputs {
		snapshot, _, _ := inspectProtectedInput(projectRoot, input)
		finding := ProtectedInputFinding{Kind: input.Kind, Path: input.Path, ExpectedSHA256: input.SHA256, ActualSHA256: snapshot.SHA256, Status: snapshot.Status}
		result.ProtectedInputs = append(result.ProtectedInputs, finding)
		if snapshot.Status == InputChanged || snapshot.Status == InputMissing {
			result.Status = ResultTampered
		}
	}
	passedClaims := 0
	for _, claim := range contract.Claims {
		cr := ClaimResult{ClaimID: claim.ID, Statement: claim.Statement, Status: ResultPassed, Checks: []CheckResult{}}
		for _, check := range claim.Checks {
			hash, _ := check.Hash()
			checked := CheckResult{CheckID: check.ID, CheckHash: hash, Status: ResultPassed, EvidenceIDs: append([]string(nil), check.EvidenceIDs...)}
			switch check.Kind {
			case CheckCommand, CheckTest:
				execResult := runner(ctx, projectRoot, check, "", "execution")
				checked.DurationMS = execResult.Duration.Milliseconds()
				checked.ExitCode = &execResult.ExitCode
				if execResult.TimedOut || execResult.StartError != nil {
					checked.Status = ResultInfrastructureError
					checked.Detail = "check could not run"
				} else {
					want := 0
					if check.Expected.ExitCode != nil {
						want = *check.Expected.ExitCode
					}
					matches := execResult.ExitCode == want
					if check.Kind == CheckTest && check.Expected.TestState != "" {
						stateMatches := (check.Expected.TestState == TestPassed && execResult.ExitCode == 0) || (check.Expected.TestState == TestFailed && execResult.ExitCode != 0)
						if check.Expected.ExitCode == nil {
							matches = stateMatches
						} else {
							matches = matches && stateMatches
						}
					}
					if !matches {
						checked.Status = ResultRejected
						checked.Detail = boundedOutput(execResult.Output)
						if check.Kind == CheckTest && check.Expected.TestState != "" {
							checked.Detail = boundedOutput([]byte(fmt.Sprintf("expected test state %s; command exited %d: %s", check.Expected.TestState, execResult.ExitCode, execResult.Output)))
						}
					}
				}
			case CheckArtifact:
				path, err := projectPath(projectRoot, firstEvidencePath(claim, check))
				_, statErr := os.Stat(path)
				present := statErr == nil
				wantPresent := check.Expected.ArtifactState != ArtifactAbsent
				if err != nil || (statErr != nil && !os.IsNotExist(statErr)) {
					checked.Status = ResultInfrastructureError
					checked.Detail = "artifact could not be inspected"
				} else if present != wantPresent {
					checked.Status = ResultRejected
					checked.Detail = fmt.Sprintf("artifact present=%t, expected=%t", present, wantPresent)
				}
				if present {
					if data, readErr := os.ReadFile(path); readErr == nil {
						sum := sha256.Sum256(data)
						result.Evidence = append(result.Evidence, EvidenceReference{ID: firstEvidenceID(check), Kind: EvidenceArtifact, Path: filepath.ToSlash(firstEvidencePath(claim, check)), SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(data))})
					}
				}
			case CheckDiff:
				wantChanged := check.Expected.DiffState != DiffUnchanged
				if changed != wantChanged {
					checked.Status = ResultRejected
					checked.Detail = fmt.Sprintf("worktree changed=%t, expected=%t", changed, wantChanged)
				}
			case CheckManualReview:
				checked.Status = ResultInconclusive
				checked.Detail = "manual review required"
			default:
				checked.Status = ResultInfrastructureError
				checked.Detail = "unsupported check kind"
			}
			if checked.Status != ResultPassed && cr.Status == ResultPassed {
				cr.Status = checked.Status
			}
			cr.Checks = append(cr.Checks, checked)
		}
		if cr.Status == ResultPassed {
			passedClaims++
		}
		result.Claims = append(result.Claims, cr)
	}
	if result.Status != ResultTampered {
		switch contract.Aggregation {
		case AggregateAny:
			if passedClaims == 0 {
				result.Status = aggregateFailure(result.Claims)
			}
		case AggregateManualReview:
			result.Status = ResultInconclusive
		default:
			if passedClaims != len(result.Claims) {
				result.Status = aggregateFailure(result.Claims)
			}
		}
	}
	if result.Status == ResultPassed && !changed {
		result.Status = ResultVacuous
	}
	result.FinishedAt = time.Now().UTC()
	return result
}

func aggregateFailure(claims []ClaimResult) ResultStatus {
	status := ResultRejected
	for _, claim := range claims {
		if claim.Status == ResultInfrastructureError {
			return ResultInfrastructureError
		}
		if claim.Status == ResultInconclusive {
			status = ResultInconclusive
		}
	}
	return status
}
func firstEvidenceID(check GateCheck) string {
	if len(check.EvidenceIDs) > 0 {
		return check.EvidenceIDs[0]
	}
	return check.ID
}
func firstEvidencePath(claim CompletionClaim, check GateCheck) string {
	for _, id := range check.EvidenceIDs {
		for _, ev := range claim.Evidence {
			if ev.ID == id {
				return ev.Path
			}
		}
	}
	return ""
}
