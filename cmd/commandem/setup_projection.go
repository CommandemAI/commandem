package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/setupstate"
	"github.com/CommandemAI/commandem/internal/support"
)

// setupInventoryError retains setup's existing CLI refusal-vs-read-failure
// codes while letting health readers disclose a fixed, content-free unknown.
type setupInventoryError struct {
	code    int
	message string
}

func (e *setupInventoryError) Error() string { return e.message }

// collectSetupAgentInventory is the single read-only collection path. Callers
// with multiple projections reuse its returned report, not another probe.
func collectSetupAgentInventory(ctx context.Context, only string) (setupstate.InventoryReport, error) {
	var report setupstate.InventoryReport
	if _, err := setupstate.AgentSelector(only); err != nil {
		return report, &setupInventoryError{2, err.Error()}
	}
	var profiles []setupstate.AgentProfile
	for _, agent := range []string{"claude", "codex", "gemini"} {
		if !setupIncludesVendor(only, agent) {
			continue
		}
		found, err := agentaccount.List(agent)
		if err != nil {
			return report, &setupInventoryError{1, fmt.Sprintf("setup could not read the %s profile registry", agent)}
		}
		for _, profile := range found {
			profiles = append(profiles, setupstate.AgentProfile{Agent: agent, Profile: profile, InheritedDefault: profile.Name == agentaccount.DefaultName && profile.RuntimeHome(agent) != ""})
		}
	}
	if len(profiles) > 128 {
		return report, &setupInventoryError{1, "setup profile inventory exceeds the bounded 128-profile limit"}
	}
	runner := setupstate.ProbeRunner{}
	report, err := setupstate.Inventory(ctx, setupstate.InventoryRequest{Only: only, Now: time.Now().UTC()}, setupstate.InventoryDependencies{
		Profiles: profiles, Probe: runner.Probe, Receipts: setupstate.ReadReceiptEvidence(support.Path("receipts.jsonl")),
	})
	if err != nil {
		return report, &setupInventoryError{2, err.Error()}
	}
	return report, nil
}

func setupAgentAccountsDependency(report setupstate.InventoryReport, err error) depCheck {
	if err != nil || !setupAgentReportCurrent(report) {
		return dep("agent-accounts", depWarn, false, "agent profile readiness unconfirmed", "run commandem setup --json --only agents")
	}
	known, attention := 0, 0
	for _, item := range report.Items {
		if item.Kind != "agent" {
			continue
		}
		if item.State == "ok" || item.State == "not_used" {
			known++
		} else {
			attention++
		}
	}
	if known+attention == 0 {
		return dep("agent-accounts", depSkip, false, "no agent profile observations", "")
	}
	if attention > 0 {
		return dep("agent-accounts", depWarn, false, fmt.Sprintf("%d profile(s) need attention or are unconfirmed; %d confirmed or not used", attention, known), "run commandem setup --json --only agents")
	}
	return dep("agent-accounts", depOK, false, fmt.Sprintf("%d agent profile(s) confirmed or not used", known), "")
}

func setupDefaultCodex(report setupstate.InventoryReport, err error) (setupstate.AgentItem, bool) {
	if err == nil && setupAgentReportCurrent(report) {
		for _, item := range report.Items {
			if item.Kind == "agent" && item.Vendor == "codex" && item.Profile == agentaccount.DefaultName {
				return item, true
			}
		}
	}
	return setupstate.AgentItem{}, false
}
func setupDefaultCodexReady(report setupstate.InventoryReport, err error) bool {
	item, ok := setupDefaultCodex(report, err)
	return ok && item.State == "ok"
}

// These reason strings are authored codes. Neither native output nor a receipt
// failure message is ever concatenated into a health note.
func setupHealthReason(reason string) string {
	switch reason {
	case "probe_timeout", "probe_cancelled", "probe_failed", "probe_unavailable", "probe_output_invalid", "probe_unknown", "last_real_use_auth_failed", "last_real_use_ambiguous", "native_status_signed_out":
		return reason
	}
	return "probe_unknown"
}

func setupCodexAuthNote(report setupstate.InventoryReport, err error) string {
	if err != nil || !setupAgentReportCurrent(report) {
		return "status unconfirmed (Codex profile registry unavailable; run commandem setup --json --only codex)"
	}
	var notes []string
	seen := 0
	for _, item := range report.Items {
		if item.Kind != "agent" || item.Vendor != "codex" {
			continue
		}
		seen++
		if item.State == "ok" || item.State == "not_used" {
			continue
		}
		if item.State == "needs_attention" && item.Reason == "last_real_use_auth_failed" {
			notes = append(notes, item.Profile+": last real use failed authentication")
		} else {
			notes = append(notes, item.Profile+": status unconfirmed ("+setupHealthReason(item.Reason)+")")
		}
	}
	if seen == 0 {
		return "status unconfirmed (no Codex profile observations; run commandem setup --json --only codex)"
	}
	if len(notes) == 0 {
		return ""
	}
	return strings.Join(notes, "; ") + "; inspect commandem setup --json --only codex"
}

// setupGeminiAuthNote is the gemini analog of setupCodexAuthNote, deliberately
// narrower. Gemini's native probe (setupstate.ProbeRunner.Probe's gemini
// branch, label "selected profile settings") reads a local settings file --
// it never spawns a sign-in status command and never sets ProbeResult.LoggedIn,
// so a gemini AgentItem sits at a permanent "unknown" that is not a confirmed
// problem. Surfacing every unconfirmed/unknown state the way codex's note
// does would make clis nag on every single invocation regardless of whether
// gemini is actually fine. The one evidence class setupstate treats as an
// unambiguous negative for ANY vendor -- a same-profile real-run auth
// failure, sourced from receipts.jsonl -- is reported here unconditionally.
func setupGeminiAuthNote(report setupstate.InventoryReport, err error) string {
	if err != nil || !setupAgentReportCurrent(report) {
		return ""
	}
	var notes []string
	for _, item := range report.Items {
		if item.Kind != "agent" || item.Vendor != "gemini" {
			continue
		}
		if item.State == "needs_attention" && item.Reason == "last_real_use_auth_failed" {
			notes = append(notes, item.Profile+": last real use failed authentication")
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return strings.Join(notes, "; ") + "; inspect commandem setup --json --only gemini"
}

func openaiDepCheckWithSetup(report setupstate.InventoryReport, err error) depCheck {
	hasKey := os.Getenv("OPENAI_API_KEY") != ""
	cli := codexbin.Path() != ""
	if hasKey || !cli {
		return openaiDepDecision(hasKey, cli, false)
	}
	item, observed := setupDefaultCodex(report, err)
	if observed && item.State == "ok" {
		return openaiDepDecision(false, true, true)
	}
	if observed && item.State == "needs_attention" && item.Reason == "last_real_use_auth_failed" {
		return dep("openai", depWarn, false, "codex default-profile last real use failed authentication; no OPENAI_API_KEY for the HTTP provider", "run commandem setup --json --only codex")
	}
	reason := "probe_unknown"
	if observed {
		reason = setupHealthReason(item.Reason)
	}
	return dep("openai", depWarn, false, "codex default-profile status unconfirmed ("+reason+"); no OPENAI_API_KEY for the HTTP provider", "run commandem setup --json --only codex")
}

func setupAgentReportCurrent(report setupstate.InventoryReport) bool {
	return report.SchemaVersion == setupstate.InventorySchemaVersion && report.InventoryScope == "agents"
}
