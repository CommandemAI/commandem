package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func admiralLiveAlerts(now time.Time) []admiral.LiveAlert {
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
	return projectAdmiralAlerts(now, readFleetUsageNoProbe(now).Rows, regressions, policyUnavailable, policySince, wakeFrequency)
}

func projectAdmiralAlerts(now time.Time, usage []usagefleet.Row, gates []rules.AdmGateRegression, policyUnavailable bool, policySince time.Time, wakeFrequency *admiral.AlertObservation) []admiral.LiveAlert {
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
	return admiral.ProjectAlerts(active)
}
