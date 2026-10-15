package operation

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// These ceilings apply only to the new frozen gate fields, not to the whole
// operation record. Never shorten an authored contract to meet a size bound:
// doing so would change the definition that its revision commits to.
const (
	MaxGatePayloadBytes = 1 << 20
	MaxGateFieldsBytes  = 16 << 20
)

// CheckExecutable validates a freshly loaded operation before any provider,
// gate command or integration side effect. Current source/readiness checks
// remain the caller's responsibility; this helper performs no I/O.
func CheckExecutable(op *Operation) error {
	if op == nil {
		return fmt.Errorf("operation: missing record")
	}
	return op.Validate()
}

// GateWarnings derives source findings rather than persisting another mutable
// warnings cache. A project health command does not establish Mission outcome
// discrimination, even if it happens to fail on a particular baseline.
func GateWarnings(op *Operation) []PlanWarning {
	if op == nil {
		return nil
	}
	var warnings []PlanWarning
	for _, stage := range op.Stages {
		for _, lane := range stage.Lanes {
			if lane.GateContract == nil && strings.TrimSpace(lane.Verify) == "" {
				warnings = append(warnings, PlanWarning{
					MissionRef: lane.MissionRef, Kind: "vacuous_gate",
					Detail: "No Mission gate is bound. Project check_command is repo-health evidence only; Mission completion discrimination is unestablished and requires review.",
				})
			}
		}
	}
	return warnings
}

func validateLaneGate(lane Lane) error {
	contract := lane.GateContract
	if contract == nil {
		return nil // explicit Verify remains a supported legacy path
	}
	ref, ok := roadmap.ParseRef(lane.MissionRef)
	if !ok || ref.ID == "" || ref.Project != lane.Project || ref.String() != lane.MissionRef {
		return fmt.Errorf("lane %s gate_contract requires its exact durable project MissionRef; replan the operation", lane.ID)
	}
	if contract.Project != lane.Project {
		return fmt.Errorf("lane %s gate_contract project does not match its lane; replan the operation", lane.ID)
	}
	if contract.MissionRef != "" {
		if contract.MissionRef != lane.MissionRef {
			return fmt.Errorf("lane %s gate_contract MissionRef does not match its lane; replan the operation", lane.ID)
		}
	} else if contract.ID != ref.ID {
		return fmt.Errorf("lane %s gate_contract without MissionRef must use the durable Mission ID; replan the operation", lane.ID)
	}
	if contract.SchemaVersion != gatecontract.SchemaVersion {
		return fmt.Errorf("lane %s gate_contract schema_version %d is unsupported (want %d); replan the operation", lane.ID, contract.SchemaVersion, gatecontract.SchemaVersion)
	}
	if issues := gatecontract.ValidateContract(*contract); len(issues) > 0 {
		return fmt.Errorf("lane %s gate_contract is invalid: %w; replan the operation", lane.ID, issues)
	}
	if contract.Revision == "" {
		return fmt.Errorf("lane %s gate_contract has no frozen revision; replan the operation", lane.ID)
	}
	revision, err := contract.ComputeRevision()
	if err != nil || contract.Revision != revision {
		return fmt.Errorf("lane %s gate_contract revision does not match its authored definition; replan the operation", lane.ID)
	}
	return nil
}

func validateGatePayloads(op *Operation) error {
	total := 0
	measure := func(label string, value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("operation: invalid %s payload: %w", label, err)
		}
		if len(data) > MaxGatePayloadBytes {
			return fmt.Errorf("operation: %s exceeds frozen gate payload bound (%d > %d bytes)", label, len(data), MaxGatePayloadBytes)
		}
		total += len(data)
		if total > MaxGateFieldsBytes {
			return fmt.Errorf("operation: frozen gate fields exceed aggregate bound (%d > %d bytes)", total, MaxGateFieldsBytes)
		}
		return nil
	}
	for _, stage := range op.Stages {
		for _, lane := range stage.Lanes {
			if lane.GateContract != nil {
				if err := measure("lane "+lane.ID+" gate_contract", lane.GateContract); err != nil {
					return err
				}
			}
		}
		if stage.Integration == nil {
			continue
		}
		for _, verdict := range stage.Integration.LaneVerdicts {
			for _, result := range []struct {
				name string
				gate *gatecontract.GateResult
			}{{"base_gate", verdict.BaseGate}, {"branch_gate", verdict.BranchGate}} {
				if result.gate != nil {
					// Store validates before Bound. Measure the same bounded copy
					// that Bound will persist without mutating this input record.
					if err := measure("lane "+verdict.LaneID+" "+result.name, boundedGateResult(result.gate)); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func cloneGateContract(in *gatecontract.GateContract) *gatecontract.GateContract {
	if in == nil {
		return nil
	}
	out := *in
	out.Claims = gateCloneSlice(in.Claims)
	for i := range out.Claims {
		out.Claims[i].Evidence = gateCloneSlice(in.Claims[i].Evidence)
		out.Claims[i].Checks = gateCloneSlice(in.Claims[i].Checks)
		for j := range out.Claims[i].Checks {
			check := &out.Claims[i].Checks[j]
			check.EvidenceIDs = gateCloneSlice(check.EvidenceIDs)
			check.Expected.ExitCode = gateClonePointer(check.Expected.ExitCode)
			check.NegativeControl = gateClonePointer(check.NegativeControl)
			check.PositiveControl = gateClonePointer(check.PositiveControl)
		}
	}
	out.ProtectedInputs = gateCloneSlice(in.ProtectedInputs)
	out.MutationPolicy.Add = gateCloneSlice(in.MutationPolicy.Add)
	out.MutationPolicy.Change = gateCloneSlice(in.MutationPolicy.Change)
	out.MutationPolicy.Rename = gateCloneSlice(in.MutationPolicy.Rename)
	out.MutationPolicy.Delete = gateCloneSlice(in.MutationPolicy.Delete)
	out.Limitations = gateCloneSlice(in.Limitations)
	out.Provenance.ReviewedAt = gateClonePointer(in.Provenance.ReviewedAt)
	out.Preflight = gateClonePointer(in.Preflight)
	if out.Preflight != nil {
		out.Preflight.Checks = gateCloneSlice(in.Preflight.Checks)
		for i := range out.Preflight.Checks {
			check := &out.Preflight.Checks[i]
			check.Negative = gateClonePointer(check.Negative)
			check.Positive = gateClonePointer(check.Positive)
			if check.Negative != nil {
				check.Negative.ExitCode = gateClonePointer(check.Negative.ExitCode)
			}
			if check.Positive != nil {
				check.Positive.ExitCode = gateClonePointer(check.Positive.ExitCode)
			}
		}
		out.Preflight.ProtectedInputs = gateCloneSlice(in.Preflight.ProtectedInputs)
		out.Preflight.Diagnostics = gateCloneSlice(in.Preflight.Diagnostics)
	}
	return &out
}

func boundedGateResult(in *gatecontract.GateResult) *gatecontract.GateResult {
	if in == nil {
		return nil
	}
	out := *in
	out.Preflight = gateClonePointer(in.Preflight)
	out.Legacy = gateClonePointer(in.Legacy)
	out.ProtectedInputs = gateCloneSlice(in.ProtectedInputs)
	out.Evidence = gateCloneSlice(in.Evidence)
	out.Limitations = gateCloneSlice(in.Limitations)
	out.Claims = gateCloneSlice(in.Claims)
	for i := range out.Claims {
		claim := &out.Claims[i]
		claim.Detail = truncate(claim.Detail, MaxSuiteOutputBytes)
		claim.Checks = gateCloneSlice(claim.Checks)
		for j := range claim.Checks {
			check := &claim.Checks[j]
			check.ExitCode = gateClonePointer(check.ExitCode)
			check.EvidenceIDs = gateCloneSlice(check.EvidenceIDs)
			check.Detail = truncate(check.Detail, MaxSuiteOutputBytes)
		}
	}
	return &out
}

func gateCloneSlice[T any](in []T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	copy(out, in)
	return out
}

func gateClonePointer[T any](in *T) *T {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
