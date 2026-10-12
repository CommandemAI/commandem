package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
)

// missionPollHealthObservationResult is ONE binding's outcome from a single
// --observe-mission-poll-health invocation. Reporting a disclosed Skipped
// reason (rather than silently omitting the binding) matches
// previewSavedMissionPoll's own discipline of naming exactly why a target
// was not advanced.
type missionPollHealthObservationResult struct {
	BindingID string `json:"binding_id"`
	Result    string `json:"result,omitempty"` // "ok" or a classified failure code; empty when skipped
	Recorded  bool   `json:"recorded"`
	Skipped   string `json:"skipped,omitempty"` // disclosed reason when Recorded is false
}

type missionPollHealthResponse struct {
	SchemaVersion int                                  `json:"schema_version"`
	Action        string                               `json:"action"`
	Observations  []missionPollHealthObservationResult `json:"observations"`
}

// observeMissionPollHealth runs the SAME bounded, read-only Mission polling
// pass previewSavedMissionPoll already performs -- reusing it completely
// unchanged, one binding at a time -- and records each binding's classified
// outcome into the separate Mission poll health ledger
// (planningsync.RecordMissionPollObservation). This is the ONE path that
// ledger is written from: `sync planning --preview-mission-poll` itself is
// not touched by this file and continues to write nothing (see
// TestPreviewMissionPollNeverWritesMissionPollHealthLedger).
//
// Only the four disclosed, request-bound Mission polling reasons
// (githubadapter.MissionPollFailureCode) advance to a recorded failure. A
// validation refusal that never reached GitHub (bad request, unknown or
// ambiguous binding, schema drift) or any other opaque error records
// nothing, so the ledger can never gain an unclassified entry or a caller
// configuration mistake.
//
// Polling per binding ONE AT A TIME (limit=1 each), rather than passing the
// whole batch to previewSavedMissionPoll in one call, is deliberate:
// PreviewMissionPoll's batch loop returns a FULLY ZEROED preview on the
// first target that errors (reconciliation.go), which would make it
// impossible to attribute a classified failure to the exact binding that
// produced it, or to keep observing the remaining bindings in the batch.
//
// executor is injected so this core loop is unit-testable against a fake
// transport, exactly like previewSavedMissionPoll itself; only the CLI
// wrapper below binds the real gh-shelling executor.
func observeMissionPollHealth(ctx context.Context, store *collabsync.OperationsStore, request missionPollRequest, executor githubadapter.CLICommandExecutor) ([]missionPollHealthObservationResult, error) {
	limit := request.Limit
	if limit == 0 {
		limit = githubadapter.MissionPollDefaultLimit
	}
	if request.SchemaVersion != 1 || limit < 1 || limit > githubadapter.MissionPollMaxLimit ||
		len(request.BindingIDs) == 0 || len(request.BindingIDs) > 1000 || store == nil {
		return nil, errors.New("invalid bounded Mission poll health observation request")
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || state.SchemaVersion != collabsync.OperationsStoreSchemaVersion {
		return nil, errors.New("Mission poll health observation state is unreadable")
	}
	selected := request.BindingIDs[:min(limit, len(request.BindingIDs))]
	results := make([]missionPollHealthObservationResult, 0, len(selected))
	for _, id := range selected {
		result := missionPollHealthObservationResult{BindingID: id}
		provider, account, profile, ok := missionPollBindingIdentity(state, id)
		if !ok {
			result.Skipped = "binding is absent or ambiguous; nothing recorded"
			results = append(results, result)
			continue
		}
		single := request
		single.BindingIDs, single.Limit = []string{id}, 1
		preview, pollErr := previewSavedMissionPoll(ctx, store, single, executor)
		switch {
		case pollErr == nil && preview.Polled == 1:
			if err := planningsync.RecordMissionPollObservation(provider, account, profile, id, "ok"); err != nil {
				result.Skipped = "recording the observation failed"
				break
			}
			result.Result, result.Recorded = "ok", true
		case pollErr == nil:
			// BaselineNeeded: no accepted field stamp yet, so no read was
			// attempted and there is no provider/account evidence to record.
			result.Skipped = "no accepted baseline yet; nothing observed"
		default:
			code, classified := githubadapter.MissionPollFailureCode(pollErr)
			if !classified {
				result.Skipped = "unclassified refusal; nothing recorded"
				break
			}
			if err := planningsync.RecordMissionPollObservation(provider, account, profile, id, code); err != nil {
				result.Skipped = "recording the observation failed"
				break
			}
			result.Result, result.Recorded = code, true
		}
		results = append(results, result)
	}
	return results, nil
}

// missionPollBindingIdentity looks up the exact, unambiguous saved identity
// (provider/account/Profile) for one Mission-capability binding ID. It
// deliberately re-derives nothing previewSavedMissionPoll already proved --
// the lookup exists only because RecordMissionPollObservation needs the
// identity string values previewSavedMissionPoll does not return.
func missionPollBindingIdentity(state collabsync.OperationsState, id string) (provider, account, profile string, ok bool) {
	var found collabsync.CapabilityBinding
	count := 0
	for _, binding := range state.CapabilityBindings {
		if binding.Capability == planningsync.RuntimeCapability && binding.ID == id {
			found, count = binding, count+1
		}
	}
	if count != 1 {
		return "", "", "", false
	}
	return found.Provider, found.Account, found.Profile, true
}

// cmdObserveMissionPollHealth is the thin CLI wrapper: decode the request,
// open the real durable store, run observeMissionPollHealth with the real
// gh-shelling executor, and print/encode the result.
func cmdObserveMissionPollHealth(path string, jsonOutput bool) int {
	var request missionPollRequest
	if err := decodePlanningSyncInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: Mission poll health observation:", err)
		return 1
	}
	store := collabsync.DefaultOperationsStore()
	results, err := observeMissionPollHealth(context.Background(), store, request, githubadapter.ExecCLIReadCommandExecutor{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: Mission poll health observation:", err)
		return 1
	}
	response := missionPollHealthResponse{SchemaVersion: 1, Action: "observe_mission_poll_health", Observations: results}
	if jsonOutput {
		if json.NewEncoder(os.Stdout).Encode(response) != nil {
			fmt.Fprintln(os.Stderr, "commandem: Mission poll health observation response could not be encoded")
			return 1
		}
		return 0
	}
	for _, result := range results {
		if result.Recorded {
			fmt.Printf("Mission poll health: %s -> %s\n", result.BindingID, result.Result)
		} else {
			fmt.Printf("Mission poll health: %s skipped (%s)\n", result.BindingID, result.Skipped)
		}
	}
	return 0
}
