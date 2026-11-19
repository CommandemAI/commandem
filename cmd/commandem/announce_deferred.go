package main

// Deferred announce release: the Go side of `--when <agent>-available`
// (Mission m-62902978, "start when the allowance frees up"). The gate
// decision and the deferred store both live in internal/announce (fully
// unit-tested with fake readers there); this file owns only the two things
// that must live in cmd -- the REAL usage reader (wired to the SAME readers
// `commandem usage` already trusts, never a forked probe) and the CLI/
// launchd surface.
import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/launchd"
)

// announceWhenAvailablePattern matches `--when <agent>-available`, built
// from announce.GateAgents (the one closed list) so the flag's accepted
// values can never drift from what EvaluateGate actually understands.
var announceWhenAvailablePattern = regexp.MustCompile(`^(` + strings.Join(announce.GateAgents, "|") + `)-available$`)

func announceWhenAvailableChoices() []string {
	choices := make([]string, len(announce.GateAgents))
	for i, a := range announce.GateAgents {
		choices[i] = a + "-available"
	}
	return choices
}

// cmdAnnounceNamedDeferred is the `--when <agent>-available` branch of
// `commandem announce --to @name ...`: it NEVER touches the live named
// mailbox (StageDeferred writes to its own announce_deferred/ directory),
// so this is strictly additive -- a plain `--to @name` without --when
// reaches cmdAnnounceNamed's unchanged ordinary path above this call.
func cmdAnnounceNamedDeferred(cmd *cobra.Command, binding announce.NameBinding, record announce.Record, agent string, threshold float64, now time.Time, dryRun, jsonOut bool) int {
	if dryRun {
		if jsonOut {
			return emitJSON(map[string]any{"dry_run": true, "name": binding.Name, "project": binding.Project, "preference_key": binding.PreferenceKey, "when": agent + "-available", "threshold": threshold})
		}
		fmt.Printf("Would defer one note for @%s in project %q until %s usage frees below %.0f%% on every window; no note was stored.\n", binding.Name, binding.Project, agent, threshold)
		return 0
	}
	yes, _ := cmd.Flags().GetBool("yes")
	if !yes && !jsonOut {
		fmt.Printf("Hold one local note for @%s until %s usage frees below %.0f%% on every reported window? It is never delivered until then, and expires after 14 days if it never does.\n  %q\n[y/N] ", binding.Name, agent, threshold, record.Message)
		if !confirmYes() {
			fmt.Println("commandem: aborted; no note was stored.")
			return 1
		}
	}
	stored, err := announce.StageDeferred(binding.Name, record, agent, "", threshold, now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stage deferred note: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"deferred": true, "id": stored.ID, "name": stored.Name, "project": stored.Project, "when": stored.Agent + "-available", "threshold": stored.Threshold, "expires_at": stored.ExpiresAt, "outcome": stored.Outcome})
	}
	fmt.Printf("Deferred note %s for @%s, project %q, until %s usage frees up (threshold %.0f%%).\n", stored.ID, stored.Name, stored.Project, stored.Agent, stored.Threshold)
	fmt.Printf("It is held locally (never delivered) until that usage check passes, and expires at %s if it never does.\n", stored.ExpiresAt.Format(time.RFC3339))
	fmt.Println("`commandem announce release-deferred` checks + releases ready notes into the named mailbox; inspect with `commandem announce --history`.")
	return 0
}

// withAnnounceDeferred adds the release-deferred registry-adjacent action
// alongside `announce name ...` without touching legacy parsing: like
// `name`, it is a subcommand (not a mode flag) because it is its own
// action, not a display mode of the parent verb.
func withAnnounceDeferred(parent *cobra.Command) *cobra.Command {
	withAnnounceAutoResume(parent)
	parent.AddCommand(withLong(leafCobra("release-deferred",
		"Check every held `--when` note's gate and release the ready ones into the named mailbox.",
		func(fs *pflag.FlagSet) {
			fs.Bool("json", false, "Emit the release report as JSON.")
			fs.Bool("install", false, "Install a launchd/systemd agent that runs this check on a schedule.")
			fs.Bool("uninstall", false, "Remove the deferred-release launchd/systemd agent.")
			fs.Duration("interval", 5*time.Minute, "Schedule cadence for --install (default 5m).")
		}, cmdAnnounceReleaseDeferred),
		"Evaluates every note staged with `--when <agent>-available` against a "+
			"FRESH read of that agent's own usage (the same readers `commandem "+
			"usage` trusts) and moves each one whose usage now sits below its "+
			"threshold on every reported window into the live named mailbox --\n\n"+
			"from there it is an ORDINARY stored note: the app's existing "+
			"NamedAnnounceWatch drain delivers it next time that tab is live, "+
			"exactly as if `announce --to @name` (no --when) had staged it just "+
			"now. A note whose 14-day hold window has elapsed expires instead, "+
			"without ever being delivered.\n\n"+
			"Never releases on unknown or stale usage (an unreachable account, a "+
			"reading older than 30 minutes, or a provider that reports no "+
			"windows) -- those stay held and the reason is disclosed, the same "+
			"as a window still over threshold. Idempotent: safe to run again "+
			"after a crash or on a schedule; it never duplicates a release.\n\n"+
			"`--install` runs this check every --interval (default 5m) via "+
			"launchd/systemd without the app running; the app's drain still "+
			"does the actual delivery once a note reaches the named mailbox, so "+
			"no Swift change is involved. `--uninstall` removes it."))
	return parent
}

// defaultDeferredGateReader observes current usage for a deferred note's
// target agent, reusing the SAME readers `commandem usage` already trusts:
// agents.LoadRealUsage for claude (the claude_usage.json cache `commandem
// statusline`/the chat proxy keep fresh), agents.ReadCodexQuotaAt for codex
// (the read-only account RPC `commandem usage --agent codex` calls). Neither
// spends a model turn or writes anything; both are read-only observations.
func defaultDeferredGateReader(ctx context.Context, agent, account string) (announce.GateObservation, error) {
	switch agent {
	case "claude":
		windows, capturedAt, ok := agents.LoadRealUsage(account)
		if !ok {
			return announce.GateObservation{Agent: agent, Account: account},
				fmt.Errorf("no cached usage observation for the %s claude account (run `commandem usage --refresh` or open a chat)", displayDeferredAccount(account))
		}
		out := announce.GateObservation{Agent: agent, Account: account, ObservedAt: capturedAt}
		for name, w := range windows {
			var reset time.Time
			if w.ResetsAt > 0 {
				reset = time.Unix(w.ResetsAt, 0)
			}
			out.Windows = append(out.Windows, announce.GateWindow{Name: name, UsedPercent: float64(w.UsedPercentage), ResetsAt: reset})
		}
		return out, nil
	case "codex":
		profile, err := agentaccount.Resolve("codex", account)
		if err != nil {
			return announce.GateObservation{Agent: agent, Account: account}, err
		}
		report, err := agents.ReadCodexQuotaAt(ctx, profile.RuntimeHome("codex"))
		if err != nil {
			return announce.GateObservation{Agent: agent, Account: profile.Name}, err
		}
		var snapshot *agents.CodexQuotaSnapshot
		if codex, ok := report.RateLimitsByLimitID["codex"]; ok {
			snapshot = &codex
		} else if report.RateLimits != nil && (report.RateLimits.LimitID == "" || report.RateLimits.LimitID == "codex") {
			snapshot = report.RateLimits
		}
		if snapshot == nil {
			return announce.GateObservation{Agent: agent, Account: profile.Name}, errors.New("codex returned no subscription quota bucket")
		}
		out := announce.GateObservation{Agent: agent, Account: profile.Name, ObservedAt: report.CheckedAt}
		for _, window := range []*agents.CodexQuotaWindow{snapshot.Primary, snapshot.Secondary} {
			if window == nil {
				continue
			}
			var reset time.Time
			if window.ResetsAt != nil {
				reset = time.Unix(*window.ResetsAt, 0)
			}
			out.Windows = append(out.Windows, announce.GateWindow{Name: codexWindowLabel(window), UsedPercent: window.UsedPercent, ResetsAt: reset})
		}
		return out, nil
	default:
		return announce.GateObservation{Agent: agent}, fmt.Errorf("unknown gate agent %q", agent)
	}
}

func displayDeferredAccount(account string) string {
	if strings.TrimSpace(account) == "" {
		return agentaccount.DefaultName
	}
	return account
}

func cmdAnnounceReleaseDeferred(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: announce release-deferred takes no project or message.")
		return 2
	}
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	interval, _ := cmd.Flags().GetDuration("interval")
	jsonOut, _ := cmd.Flags().GetBool("json")

	if install && uninstall {
		fmt.Fprintln(os.Stderr, "commandem: --install and --uninstall are mutually exclusive.")
		return 2
	}
	if uninstall {
		if err := launchd.AnnounceReleaseDeferredUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: announce release-deferred launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: deferred-release launchd agent removed.")
		return 0
	}
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: resolve binary: %v\n", err)
			return 1
		}
		if err := launchd.AnnounceReleaseDeferredInstall(bin, int(interval.Seconds())); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: announce release-deferred launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.AnnounceReleaseDeferredPlistPath()
		fmt.Printf("commandem: deferred-release routine installed (%s), every %s.\n", plist, interval)
		fmt.Println("commandem: it checks + releases ready `--when` notes into the named mailbox; the app's existing drain still does the delivery, so nothing on the Swift side changes.")
		fmt.Println("commandem: undo with `commandem announce release-deferred --uninstall`.")
		return 0
	}

	report, err := announce.ReleaseDeferred(cmd.Context(), defaultDeferredGateReader, time.Now())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: release deferred notes: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(report)
	}
	if report.Checked == 0 {
		fmt.Println("No pending deferred notes.")
		return 0
	}
	fmt.Printf("Checked %d pending deferred note(s): %d released, %d expired, %d still held", report.Checked, report.Released, report.Expired, report.StillPending)
	if report.Failed > 0 {
		fmt.Printf(", %d failed", report.Failed)
	}
	fmt.Println(".")
	for _, r := range report.Results {
		outcome := "held"
		if r.Outcome != "" {
			outcome = string(r.Outcome)
		}
		fmt.Printf("  %-9s  %s  @%s  %s\n", outcome, r.Project, r.Name, r.Reason)
	}
	return 0
}
