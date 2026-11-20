package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
)

func opReceiptEvidence(id string, lane operation.Lane, verdict operation.LaneVerdict) agents.OperationReceiptVerdict {
	evidence := agents.OperationReceiptVerdict{
		OperationID: id, LaneID: lane.ID, WorkCommit: lane.Tip,
		BaseFailed: verdict.BaseFailed, BranchPassed: verdict.BranchPassed,
		Eligible: verdict.Eligible && lane.Tip != "",
	}
	if verdict.BranchGate != nil {
		evidence.GateID = verdict.BranchGate.ContractID
		evidence.GateRevision = verdict.BranchGate.ContractRevision
	}
	return evidence
}

func opBackfillReceipts(cmd *cobra.Command, op *operation.Operation) int {
	if op.SchemaVersion > operation.CurrentSchemaVersion {
		return opError(cmd, operation.ErrNewerSchema)
	}
	apply, _ := cmd.Flags().GetBool("apply")
	update, action := agents.PreviewOperationReceiptVerdict, "would attach"
	if apply {
		update, action = agents.AttachOperationReceiptVerdict, "attached"
	}

	type row struct {
		RunID  string `json:"run_id"`
		LaneID string `json:"lane_id"`
		Action string `json:"action"`
		Error  string `json:"error,omitempty"`
	}
	rows := []row{}
	exit := 0
	for _, stage := range op.Stages {
		if stage.Integration == nil {
			continue
		}
		for _, lane := range stage.Lanes {
			if lane.RunID == "" || lane.Tip == "" || lane.Branch == "" {
				continue
			}
			var verdict operation.LaneVerdict
			matches := 0
			for _, candidate := range stage.Integration.LaneVerdicts {
				if candidate.LaneID == lane.ID {
					verdict = candidate
					matches++
				}
			}
			if matches == 0 {
				continue
			}
			item := row{RunID: lane.RunID, LaneID: lane.ID, Action: action}
			switch {
			case matches != 1:
				item.Error = "multiple verdicts identify this lane"
			default:
				alreadyAttached, err := update(lane.RunID, lane.Project, lane.Branch, opReceiptEvidence(op.ID, lane, verdict))
				if err != nil {
					item.Error = err.Error()
				} else if alreadyAttached {
					item.Action = "already attached"
				}
			}
			if item.Error != "" {
				item.Action = "skipped"
				exit = 1
			}
			rows = append(rows, item)
		}
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		if code := opJSON(cmd, "receipt_backfill", rows); code != 0 {
			return code
		}
		return exit
	}
	for _, item := range rows {
		if item.Error != "" {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: receipt %s (%s): %s\n", item.RunID, item.LaneID, item.Error)
			continue
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s (%s)\n", item.Action, item.RunID, item.LaneID)
	}
	if len(rows) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No saved verdict identifies a pinned lane receipt.")
	}
	return exit
}
