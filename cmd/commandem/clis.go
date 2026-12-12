package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/support"
)

// A DAILY HEALTH CHECKUP FOR THE CLIs COMMANDEM DEPENDS ON.
//
// Commandem is the layer ABOVE the agents: it does not implement them, it drives
// them. That makes their CLIs load-bearing external contracts, and on 2026-09-06
// three separate drifts cost real debugging time in one session:
//
//   - claude 2.1.263 added a `tool_progress` stream event the proxy did not know,
//     so chat showed "unrecognized event ... some updates may be missing".
//   - codex was 18 minor versions behind (0.135.0 vs 0.153.4) and could no longer
//     DECODE the models response, leaving the account on a previous-generation
//     model without any visible error.
//   - the gemini AI Studio key was quota-exhausted and every call returned 429,
//     which a harness silently scored as a model refusal.
//
// Each was found by hand, late. `claude-check` already watched ONE of them; this
// generalizes it to the whole dependency set and installs as a daily job.
// Version checks and account observations here never request a model turn.
type cliReport struct {
	VersionRelation string `json:"version_relation,omitempty"`
	Name            string `json:"name"`
	Installed       string `json:"installed,omitempty"`
	Latest          string `json:"latest,omitempty"`
	Behind          bool   `json:"behind"`
	Status          string `json:"status"` // ok | behind | missing | degraded | unknown | not_applicable
	Binary          string `json:"binary,omitempty"`
	InstalledStatus string `json:"installed_status"`
	LatestStatus    string `json:"latest_status"`
	LatestSource    string `json:"latest_source,omitempty"`
	LatestChannel   string `json:"latest_channel,omitempty"`
	LatestReason    string `json:"latest_reason,omitempty"`
	AccountStatus   string `json:"account_status"`
	Note            string `json:"note,omitempty"`
	// Additive (2026-09-25): how the CLI was installed and the exact command
	// `clis --update` would run for it (empty when the method is unknown).
	InstallMethod string `json:"install_method,omitempty"`
	UpdateCommand string `json:"update_command,omitempty"`
	// Additive (2026-12-12, Mission m-da697044): a CLI version is supported
	// only when this Commandem build declares it (contract/cli-compat.json).
	// SupportState is supported | newer | unverified | known_broken for the
	// installed version; LatestSupport is "supported" or "waiting_for_update".
	SupportState  string `json:"support_state,omitempty"`
	SupportReason string `json:"support_reason,omitempty"`
	LatestSupport string `json:"latest_support,omitempty"`
}

// cliInstalledVersion uses the agent-specific bounded version contract. Unknown
// output is not a missing install or permission to run an interactive command.
func cliInstalledVersion(name string) string {
	target, ok := clitracking.Lookup(name)
	if !ok {
		return ""
	}
	bin := resolveCLITrackingBinary(target)
	if bin == "" {
		return ""
	}
	result := defaultCLITrackingDependencies().Version(context.Background(), target, bin)
	return result.Version
}

// cliCanary preserves existing profile-aware account evidence. It never sends
// model input. An empty note is not proof of paid-model access or entitlement.
func cliCanary(name string) string {
	switch name {
	case "claude":
		return recentClaudeAuthFailure(6 * time.Hour)
	case "codex":
		return codexAuthNote(context.Background())
	case "gemini":
		// Checked before quota exhaustion: this is a distinct, non-transient
		// account-tier rejection (consumer Google OAuth no longer eligible
		// for the CLI's free tier), not a rate limit -- retrying it does
		// nothing. See docs/known-limitations.md.
		if ineligible, at := agents.GeminiIneligibleObservation(); ineligible {
			return "observed IneligibleTierError at " + at.UTC().Format(time.RFC3339) + " (consumer Google OAuth rejected for this CLI's free tier; migrate to Antigravity, or set GEMINI_API_KEY, which Commandem now selects for its own turns without changing your Gemini settings)"
		}
		if exhausted, at := agents.GeminiQuotaObservation(); exhausted {
			return "observed 429 exhaustion at " + at.UTC().Format(time.RFC3339) + " (may be transient; retry to refresh)"
		}
		if note := geminiAuthNote(context.Background()); note != "" {
			return note
		}
		if os.Getenv("GEMINI_API_KEY") == "" &&
			os.Getenv("GOOGLE_AI_STUDIO_API_KEY") == "" &&
			os.Getenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY") == "" {
			return "no API key in env (headless calls will fail)"
		}

	}
	return ""
}

// codexAuthNote reuses the read-only setup collector for every exact Codex
// profile. Q4's inherited/named home routing remains unchanged; unknown status
// and timeouts are not invented sign-outs, and latest attributable auth failures
// remain visible. This seam never launches the separate Claude live canary.
func codexAuthNote(ctx context.Context) string {
	if codexbin.Path() == "" {
		return "" // not installed at all; cliInstalledVersion already marks Status "missing"
	}
	report, err := collectSetupAgentInventory(ctx, "codex")
	return setupCodexAuthNote(report, err)
}

// geminiAuthNote reuses the SAME read-only setup collector codex's note
// already shares (Mission 777 G5, reconciliation finding: clis was not
// routed through setupstate for gemini). Gemini has no native sign-in probe
// (no `login status` equivalent exists), so the collector's permanent
// "unknown" state is deliberately NOT surfaced here -- that would be pure
// noise, not a nudge with a fix, every single invocation. Only an
// attributable SAME-PROFILE real-run auth failure (sourced from
// receipts.jsonl via setupstate's vendor-agnostic last-use evidence) is
// reported -- the one signal `setup --json` and doctor's aggregate
// "agent-accounts" row already folded into attention while clis stayed
// silent, so the three surfaces disagreed on a gemini account that was
// actually failing real runs on auth.
func geminiAuthNote(ctx context.Context) string {
	report, err := collectSetupAgentInventory(ctx, "gemini")
	return setupGeminiAuthNote(report, err)
}

// classifyClaudeProbe is the pure half of claudeCanary. claude -p reports
// failures with is_error (and prose in result) even on subtype "success", so
// the exit code alone is not the verdict.
func classifyClaudeProbe(out []byte, runErr, ctxErr error) string {
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	parsed := json.Unmarshal(lastJSONLine(out), &res) == nil
	text := strings.TrimSpace(string(out))
	if parsed {
		text = res.Result
	}
	if agents.IsAuthFailure(string(out)) {
		return "sign-in expired: " + agents.SignInFix("claude")
	}
	if ctxErr != nil {
		return "live probe timed out (claude did not answer in 60s)"
	}
	if runErr != nil || !parsed || res.IsError {
		if len(text) > 160 {
			text = text[:160] + "..."
		}
		return "live probe failed: " + text
	}
	return ""
}

func lastJSONLine(out []byte) []byte {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "{") {
			return []byte(l)
		}
	}
	return nil
}

// recentClaudeAuthFailure reports a claude run that failed on sign-in within
// window, unless a later claude run succeeded (the sign-in was since fixed).
func recentClaudeAuthFailure(window time.Duration) string {
	store, err := agents.LoadStore()
	if err != nil {
		return ""
	}
	var lastFail, lastOK time.Time
	for _, r := range store.ListRuns() {
		if r.Agent != "" && r.Agent != "claude" {
			continue
		}
		switch {
		case r.Phase == agents.Failed && agents.IsAuthFailure(r.Err) && r.EndedAt.After(lastFail):
			lastFail = r.EndedAt
		case r.Phase == agents.Done && r.EndedAt.After(lastOK):
			lastOK = r.EndedAt
		}
	}
	if lastFail.IsZero() || time.Since(lastFail) > window || lastOK.After(lastFail) {
		return ""
	}
	return "runs failing on sign-in since " + lastFail.Local().Format("15:04") + ": " + agents.SignInFix("claude")
}

func cmdCLIs(cmd *cobra.Command, args []string) int {
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	intervalStr, _ := cmd.Flags().GetString("interval")

	if uninstall {
		if err := launchd.CLIsUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: CLI health checkup removed.")
		return 0
	}
	if install {
		d, err := time.ParseDuration(intervalStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: bad --interval %q: %v\n", intervalStr, err)
			return 2
		}
		if d < time.Hour {
			d = time.Hour // floor: CLIs ship at most a few times a day
		}
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if err := launchd.CLIsInstall(bin, int(d.Seconds())); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		p, _ := launchd.CLIsPlistPath()
		fmt.Printf("commandem: installed CLI health checkup (every %s, notifies on drift).\n  %s\n", d, p)
		return 0
	}

	tracking := defaultCLITrackingDependencies()
	tracking.RecordLag = recordCLIReleaseLag
	tracking.RecordInstalled = recordCLIInstalledVersions
	return runCLITrackingAndUpdates(cmd, args, tracking, defaultCLIUpdateDependencies,
		func() (cliupdate.AutoUpdatePolicy, error) {
			return cliupdate.ReadAutoUpdatePolicy(support.InspectionPath("settings.toml"))
		}, readCLILastUpdates, notifyCLIHealth)
}
