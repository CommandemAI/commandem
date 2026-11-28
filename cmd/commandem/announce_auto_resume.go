package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This app-facing action never starts a chat session or sends a turn. The owned
// chat checks the same intent again before restart, release and mailbox claim.
// Manual --when notes retain their existing independent lifecycle.
type autoResumeRequest struct {
	Lookup        *announce.AutoResumeLookup `json:"lookup,omitempty"`
	CancelSource  string                     `json:"cancel_source,omitempty"`
	Action        string                     `json:"action"`
	ID            string                     `json:"id,omitempty"`
	Spec          announce.AutoResumeSpec    `json:"spec"`
	LastAssistant string                     `json:"last_assistant,omitempty"`
}

type autoResumeResponse struct {
	SchemaVersion int              `json:"schema_version"`
	Result        autoResumeResult `json:"result"`
}

type autoResumeResult struct {
	Intent    *announce.AutoResumeIntent `json:"intent,omitempty"`
	ID        string                     `json:"id,omitempty"`
	Name      string                     `json:"name,omitempty"`
	Ready     bool                       `json:"ready"`
	Reason    string                     `json:"reason"`
	Outcome   string                     `json:"outcome,omitempty"`
	ExpiresAt time.Time                  `json:"expires_at,omitempty"`
	// ObservedAt is when the usage reading behind a check was taken.
	ObservedAt time.Time `json:"observed_at,omitempty"`
}

func withAnnounceAutoResume(parent *cobra.Command) *cobra.Command {
	parent.AddCommand(withLong(leafCobra("auto-resume",
		"Manage one owned tab's usage-gated continuation using a bounded JSON request on stdin.",
		func(fs *pflag.FlagSet) { fs.Bool("json", false, "Emit the versioned operation result as JSON.") },
		cmdAnnounceAutoResume),
		"App-facing local stage/check/release/cancel protocol. Reads one JSON object from stdin, "+
			"never starts a chat session or sends a turn. Automatic continuation requires an "+
			"exact owned tab/session/account binding and fresh usage observed after the reported "+
			"reset, below 95 percent on every window. Unknown usage stays held. Manual deferred "+
			"notes are unaffected. Terminal records clear the continuation body; inspect local "+
			"outcomes with announce --history. Refused in unattended and plugin contexts."))
	return parent
}

func cmdAnnounceAutoResume(cmd *cobra.Command, args []string) int {
	if len(args) != 0 || os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: auto-resume requires an attended app request without operands.")
		return 2
	}
	const maximumRequest = 16 * 1024
	raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maximumRequest+1))
	if err != nil || len(raw) > maximumRequest {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: auto-resume request unavailable or too large.")
		return 2
	}
	var request autoResumeRequest
	if err := decodeAutoResumeRequest(raw, &request); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: invalid auto-resume request.")
		return 2
	}
	reader := announce.GateReader(autoResumeGateReader)
	if request.Action == "check" || request.Action == "release" {
		reader = autoResumeProbingReader(autoResumeGateReader, request.Spec.Binding, spawnUsageRefresh, time.Now)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 8*time.Second)
	defer cancel()
	result, err := executeAutoResumeRequest(ctx, request, reader, time.Now())
	if err != nil {
		// Store errors are categorical; never echo stdin or provider output.
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: auto-resume operation refused; no continuation was sent.")
		return 1
	}
	if err := json.NewEncoder(cmd.OutOrStdout()).Encode(autoResumeResponse{1, result}); err != nil {
		return 1
	}
	return 0
}

func decodeAutoResumeRequest(raw []byte, request *autoResumeRequest) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("exactly one JSON object required")
	}
	return nil
}

func executeAutoResumeRequest(ctx context.Context, request autoResumeRequest, reader announce.GateReader, now time.Time) (autoResumeResult, error) {
	// Recheck authoritative settings on every admission, not only when the UI
	// stages the episode. Cancel remains available if settings become unreadable.
	if request.Action != "cancel" {
		if agents.StopRequested() {
			return autoResumeResult{}, errors.New("automatic resume stopped by emergency brake")
		}
		preferences, err := support.LoadPreferences()
		if err != nil {
			return autoResumeResult{}, errors.New("automatic resume preferences unavailable")
		}
		if !preferences.AutoResumeAfterLimitEnabled() {
			return autoResumeResult{}, errors.New("automatic resume disabled")
		}
	}
	if request.Action != "stage" && request.LastAssistant != "" {
		return autoResumeResult{}, errors.New("assistant tail is only accepted during staging")
	}
	if request.Action != "cancel" && request.CancelSource != "" {
		return autoResumeResult{}, errors.New("cancellation source is only accepted during cancellation")
	}
	if request.Action != "lookup" && request.Lookup != nil {
		return autoResumeResult{}, errors.New("lookup binding is only accepted during lookup")
	}
	switch request.Action {
	case "lookup":
		if request.Lookup == nil || request.ID != "" || request.Spec != (announce.AutoResumeSpec{}) {
			return autoResumeResult{}, errors.New("invalid automatic resume lookup envelope")
		}
		intent, err := announce.LookupAutoResume(*request.Lookup, now)
		return autoResumeResult{Intent: intent}, err
	case "stage":
		if (request.ID != "" && request.ID != announce.AutoResumeID(request.Spec)) || len(request.LastAssistant) > 2400 {
			return autoResumeResult{}, errors.New("invalid staging envelope")
		}
		record, err := announce.StageAutoResume(request.Spec, request.LastAssistant, now)
		reason := "Waiting for fresh post-reset usage."
		if record.Outcome != announce.DeferredPending {
			reason = "This automatic continuation is already resolved."
		}
		return autoResumeResult{ID: record.ID, Name: record.Name, Reason: reason, Outcome: string(record.Outcome), ExpiresAt: record.ExpiresAt}, err
	case "check", "release":
		var check announce.AutoResumeCheck
		var err error
		if request.Action == "check" {
			check, err = announce.CheckAutoResume(ctx, request.ID, request.Spec, reader, now)
		} else {
			check, err = announce.ReleaseAutoResume(ctx, request.ID, request.Spec, reader, now)
		}
		return autoResumeResult{ID: check.ID, Ready: check.Ready, Reason: check.Reason, Outcome: check.Outcome, ObservedAt: check.ObservedAt}, err
	case "cancel":
		if err := announce.CancelAutoResumeWithSource(request.ID, request.Spec, now, request.CancelSource); err != nil {
			// A native claim may have won the cancellation race. Reconcile
			// only an exact validated terminal result, without a usage probe
			// or a write, so the app can close its pending card truthfully.
			check, checkErr := announce.CheckAutoResume(ctx, request.ID, request.Spec, nil, now)
			if checkErr == nil {
				switch check.Outcome {
				case string(announce.OutcomeUncertain), string(announce.OutcomeDelivered), string(announce.OutcomeExpired):
					return autoResumeResult{ID: check.ID, Ready: false, Outcome: check.Outcome, Reason: check.Reason}, nil
				}
			}
			return autoResumeResult{}, err
		}
		return autoResumeResult{ID: request.ID, Outcome: "cancelled", Reason: "Automatic continuation cancelled."}, nil
	default:
		return autoResumeResult{}, errors.New("unknown auto-resume action")
	}
}

func autoResumeGateReader(ctx context.Context, agent, account string) (announce.GateObservation, error) {
	if agent != "claude" {
		return defaultDeferredGateReader(ctx, agent, account)
	}
	windows, capturedAt, ok := agents.LoadBoundRealUsage(account)
	if !ok {
		return announce.GateObservation{Agent: agent, Account: account}, errors.New("no account-bound Claude usage observation")
	}
	observation := announce.GateObservation{Agent: agent, Account: account, ObservedAt: capturedAt}
	for name, window := range windows {
		var reset time.Time
		if window.ResetsAt > 0 {
			reset = time.Unix(window.ResetsAt, 0)
		}
		observation.Windows = append(observation.Windows, announce.GateWindow{Name: name, UsedPercent: float64(window.UsedPercentage), ResetsAt: reset})
	}
	return observation, nil
}
