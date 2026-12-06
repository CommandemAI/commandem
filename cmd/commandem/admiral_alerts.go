package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func admiralLiveAlerts(now time.Time) []admiral.LiveAlert {
	return admiralAlertProjection(now).Visible
}

func admiralAlertProjection(now time.Time) admiral.AlertProjection {
	return applyAdmiralHolds(admiralAlertInputs(now), now)
}

func admiralAlertInputs(now time.Time) []admiral.AlertObservation {
	regressions, _ := admiralSources(false).GateRegressions()
	var policySince time.Time
	var policyUnavailable bool
	if policy.GlobalReadError() != nil {
		policyUnavailable = true
		if info, err := os.Stat(policy.GlobalPath()); err == nil {
			policySince = info.ModTime()
		}
	}
	state, _, err := admiral.LoadState(filepath.Join(support.Dir(), admiral.StateDirName), false)
	var wakeFrequency *admiral.AlertObservation
	if err == nil {
		wakeFrequency = admiral.WakeFrequencyObservation(state, now)
	} else if !errors.Is(err, os.ErrNotExist) {
		wakeFrequency = admiral.WakeStateUnreadableObservation(err)
	}
	return admiralAlertObservations(now, readFleetUsageNoProbe(now).Rows, regressions, policyUnavailable, policySince, wakeFrequency)
}

func projectAdmiralAlerts(now time.Time, usage []usagefleet.Row, gates []rules.AdmGateRegression, policyUnavailable bool, policySince time.Time, wakeFrequency *admiral.AlertObservation) []admiral.LiveAlert {
	return applyAdmiralHolds(admiralAlertObservations(now, usage, gates, policyUnavailable, policySince, wakeFrequency), now).Visible
}

func admiralAlertObservations(now time.Time, usage []usagefleet.Row, gates []rules.AdmGateRegression, policyUnavailable bool, policySince time.Time, wakeFrequency *admiral.AlertObservation) []admiral.AlertObservation {
	var active []admiral.AlertObservation
	if wakeFrequency != nil {
		active = append(active, *wakeFrequency)
	}
	for _, row := range usage {
		if !admiralAccountAtLimit(row, now) {
			continue
		}
		since, err := time.Parse(time.RFC3339, row.AsOf)
		if err != nil {
			// Only a dated observation can attest an ongoing limit.
			continue
		}
		active = append(active, admiral.AlertObservation{
			Kind: "account-limit", Subject: row.Provider + "/" + row.Account,
			Title: "Account at its limit", Detail: fmt.Sprintf("%s account %s", row.Provider, row.Account),
			Since: since, Actions: []admiral.AlertAction{{ID: "open-accounts", Label: "Open accounts"}},
		})
	}
	for _, gate := range gates {
		if gate.LastPassHead == "" || gate.FailedHead == "" || gate.FailedHead == gate.LastPassHead {
			continue
		}
		active = append(active, admiral.AlertObservation{
			Kind: "gate-blocked", Subject: gate.Squadron, Title: "Gate blocked",
			Detail: "The current gate failed after a passing result.", Project: gate.Project, Lane: gate.Member,
			Since: gate.At, Actions: []admiral.AlertAction{{ID: "open-checks", Label: "Open checks", Target: gate.Project}},
		})
	}
	if policyUnavailable {
		// Report one fleet-level issue for this shared file. Never expose raw
		// parser errors, which may contain file paths or owner policy content.
		active = append(active, admiral.AlertObservation{
			Kind: "policy-source", Subject: "global", Title: "Owner policy unavailable",
			Detail: "Check policy.toml before retrying the blocked action.", Since: policySince,
			Actions: []admiral.AlertAction{{ID: "open-policy", Label: "Open security settings"}},
		})
	}
	return active
}

// applyAdmiralHolds reads owner state and hides the episodes the owner
// dismissed or snoozed. A missing support directory, a newer schema, or a
// write failure shows the alerts instead of dropping them.
func applyAdmiralHolds(obs []admiral.AlertObservation, now time.Time) admiral.AlertProjection {
	root := support.Dir()
	if root == "" {
		return admiral.ObserveAlerts(&admiral.AlertHoldFile{}, obs, now)
	}
	view, err := admiral.UpdateAlertHolds(filepath.Join(root, admiral.StateDirName), obs, now, admiral.AlertChange{})
	if err != nil {
		if errors.Is(err, admiral.ErrNewerAlertHolds) {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		}
		return admiral.ObserveAlerts(&admiral.AlertHoldFile{}, obs, now)
	}
	return view
}

func admiralAlertFlagMisuse(cmd *cobra.Command, action string) string {
	dismiss, _ := cmd.Flags().GetString("dismiss")
	snooze, _ := cmd.Flags().GetString("snooze")
	restore, _ := cmd.Flags().GetString("restore")
	hidden, _ := cmd.Flags().GetBool("hidden")
	if action != "alerts" && (dismiss != "" || snooze != "" || restore != "" || hidden) {
		return "--dismiss, --snooze, --restore, and --hidden belong to admiral alerts"
	}
	return ""
}

func admiralAlerts(cmd *cobra.Command, jsonOut bool) int {
	bad := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 2
	}
	dismiss, _ := cmd.Flags().GetString("dismiss")
	snooze, _ := cmd.Flags().GetString("snooze")
	restore, _ := cmd.Flags().GetString("restore")
	hidden, _ := cmd.Flags().GetBool("hidden")
	forStr, _ := cmd.Flags().GetString("for")
	chosen := 0
	if dismiss != "" {
		chosen++
	}
	if snooze != "" {
		chosen++
	}
	if restore != "" {
		chosen++
	}
	if hidden {
		chosen++
	}
	if chosen > 1 {
		return bad("admiral alerts takes only one of --dismiss, --snooze, --restore, or --hidden")
	}
	if forStr != "" && snooze == "" {
		return bad("admiral alerts --for is only used with --snooze")
	}
	if snooze != "" && forStr == "" {
		return bad("admiral alerts --snooze needs --for 15m, 1h, or tomorrow")
	}
	if dismiss != "" || snooze != "" || restore != "" {
		if ownerStepsUnattended() {
			flag := "--dismiss"
			if snooze != "" {
				flag = "--snooze"
			}
			if restore != "" {
				flag = "--restore"
			}
			fmt.Fprintf(os.Stderr, "commandem: admiral alerts %s is refused inside an unattended agent run or a plugin; it changes which alerts are shown and is the owner's call.\n", flag)
			return 1
		}
	}
	now := time.Now()
	var until time.Time
	if snooze != "" {
		parsed, err := admiral.ParseAlertSnooze(forStr, now)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		until = parsed
	}
	root := support.Dir()
	if root == "" {
		fmt.Fprintf(os.Stderr, "commandem: admiral alert holds need a support directory\n")
		return 1
	}
	change := admiral.AlertChange{}
	switch {
	case dismiss != "":
		change = admiral.AlertChange{Op: admiral.HoldDismissed, ID: dismiss}
	case snooze != "":
		change = admiral.AlertChange{Op: admiral.HoldSnoozed, ID: snooze, Until: until}
	case restore != "":
		change = admiral.AlertChange{Op: admiral.AlertRestore, ID: restore}
	}
	view, err := admiral.UpdateAlertHolds(filepath.Join(root, admiral.StateDirName), admiralAlertInputs(now), now, change)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if dismiss != "" || snooze != "" || restore != "" {
		id := dismiss
		if snooze != "" {
			id = snooze
		}
		if restore != "" {
			id = restore
		}
		item, ok := view.ByID(id)
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: no current admiral alert %q\n", id)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"admiral_alerts": map[string]string{
				"id": item.ID, "state": item.State, "until": item.Until,
			}})
		}
		switch item.State {
		case admiral.HoldDismissed:
			fmt.Printf("Dismissed %s for this episode.\n", item.ID)
		case admiral.HoldSnoozed:
			fmt.Printf("Snoozed %s until %s.\n", item.ID, item.Until)
		default:
			fmt.Printf("Restored %s.\n", item.ID)
		}
		fmt.Printf("%d hidden\n", view.HiddenCount())
		return 0
	}
	if jsonOut {
		return emitJSON(map[string]any{"admiral_alerts": admiralAlertsListJSON(view, hidden)})
	}
	printAdmiralAlerts(view, hidden)
	return 0
}

func admiralAlertsListJSON(view admiral.AlertProjection, hiddenOnly bool) map[string]any {
	alerts := view.Active
	if hiddenOnly {
		alerts = view.Hidden
	}
	if alerts == nil {
		alerts = []admiral.AlertItem{}
	}
	return map[string]any{"hidden_count": view.HiddenCount(), "alerts": alerts}
}

func printAdmiralAlerts(view admiral.AlertProjection, hiddenOnly bool) {
	rows := view.Active
	if hiddenOnly {
		rows = view.Hidden
	}
	if len(rows) == 0 {
		if hiddenOnly {
			fmt.Println("No hidden alerts.")
		} else {
			fmt.Println("No active alerts.")
		}
	}
	for _, row := range rows {
		line := row.ID + "  " + row.State
		if row.Title != "" {
			line += "  " + row.Title
		}
		if row.Until != "" {
			line += "  until " + row.Until
		}
		fmt.Println(line)
	}
	fmt.Printf("%d hidden\n", view.HiddenCount())
}
