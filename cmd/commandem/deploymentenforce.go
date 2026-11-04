package main

// Daily-cap enforcement loop for `commandem deployment` (D5,
// design-agent-builder.md section 5.2, task t-cfd386c6).
//
// TRIGGER (coordinator review, 2026-10-21): EnforceDailyCap
// (internal/managedagents/deploymentguard.go) shipped in the prior commit
// with no production caller at all -- a grep of non-test Go showed only
// its own definition and doc comment. As written, `deployment create
// --execute` would happily record a daily cap that nothing ever checked,
// so the owner would believe a cap protected them when it did not. That
// breaks D5's "both caps required" guardrail in substance, not just in
// wording: a cap nothing enforces is not a cap.
//
// FIX: this file is the production caller, wired into `commandem daemon`
// as an ALWAYS-ON subsystem (never gated behind a flag, the same way the
// check scheduler itself is unconditional) -- because `deployment create
// --execute`/`resume` (deployment.go) now REFUSE unless the daemon is
// installed and running, "the daemon is running" must actually imply
// "enforcement is live." Gating this behind an opt-in flag would make
// that implication false.
//
// CADENCE, justified: Anthropic's cron schedules support minute-level
// granularity (scheduled-deployments.md: "Maximum granularity supported
// is at the minute level"), so a deployment can fire AT MOST once per
// minute. EnforceDailyCap is reactive/polled, not preventive, by the real
// API's own limits (deploymentguard.go's package doc comment) -- the
// worst-case overshoot before a trip is caught is bounded by
// (poll interval in minutes) x (per-run cap), since that many fires can
// land between two consecutive checks. defaultDeploymentEnforceInterval
// (3 minutes) sits in the middle of the coordinator-named 2-5 minute
// range: frequent enough that the worst case stays a small, disclosed
// multiple of one run's own cap (deployment.go's create confirmation
// text computes and prints the exact number) rather than, say, an hour's
// unawared spend at a 1-minute cron; cheap enough that even several
// registered surfaces cost a negligible fraction of the Managed Agents
// API's own 600 RPM "all other operations" budget (session-operations.md
// rate-limit table) -- one ListDeployments call per surface per tick,
// plus one ListDeploymentRuns + one GetSession per fired session of a
// deployment that actually carries a recorded daily cap.
//
// OFFLINE-TOLERANT: an unreachable surface is logged and skipped; it
// never blocks another surface's enforcement or any other daemon
// subsystem. NEVER UNPAUSES: this file calls EnforceDailyCap only, which
// itself never calls UnpauseDeployment under any circumstance (see that
// function's own doc comment) -- the entire mechanism behind D5's "stays
// paused until the owner explicitly resumes it."

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/outbox"
	"time"

	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/managedagents"
)

// defaultDeploymentEnforceInterval is the default poll cadence; see the
// package doc comment above for the justification. Shared with
// deployment.go so the create-confirmation disclosure and the daemon's
// actual default can never silently drift apart.
const defaultDeploymentEnforceInterval = 3 * time.Minute

// deploymentEnforceNetworkTimeout bounds each ListDeployments/
// EnforceDailyCap round trip, matching the other Managed Agents call
// sites in this package (deployment.go uses the same 20s).
const deploymentEnforceNetworkTimeout = 20 * time.Second

// deploymentNotifySender is a seam over sendNotification (the real OS
// notification -- osascript on darwin), reusing notify.go's own
// notifySender type. Defaults to the real sender in production; a test
// reassigns it to a fake so a trip never actually pops a real desktop
// notification or shells osascript during `go test` (the same reason
// runNotifyWatcher takes `send notifySender` as a parameter rather than
// calling sendNotification directly).
var deploymentNotifySender notifySender = outboxSender(outbox.KindDeploymentCap, "notifications")

// runDeploymentDailyCapEnforcement runs until ctx is cancelled, checking
// every registered Managed Agents surface's deployments once immediately
// (so a daemon restart doesn't wait a full interval to catch an
// already-overshot cap) and then every interval thereafter. now is
// injected so tests can drive it with a fake clock instead of wall-clock
// time; production passes time.Now.
func runDeploymentDailyCapEnforcement(ctx context.Context, interval time.Duration, now func() time.Time) error {
	if interval <= 0 {
		interval = defaultDeploymentEnforceInterval
	}
	enforceDeploymentDailyCapsOnce(ctx, now())
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			enforceDeploymentDailyCapsOnce(ctx, now())
		}
	}
}

// enforceDeploymentDailyCapsOnce walks every registered Managed Agents
// fleet surface exactly once. A surface with no credential configured
// yet (registered but not credentialed) is a cheap no-op, matching
// execsurface.ManagedSurface.configured()'s own contract. No registered
// surface at all -- the common case on most installs -- costs one
// fleet.List() read and nothing else.
func enforceDeploymentDailyCapsOnce(ctx context.Context, now time.Time) {
	nodes, err := fleet.List()
	if err != nil {
		log.Warnf("daemon: deployment daily-cap enforcement: list fleet surfaces: %v", err)
		return
	}
	_, managed := splitManagedNodes(nodes)
	for _, n := range managed {
		enforceDeploymentDailyCapsForSurface(ctx, n, now)
	}
}

func enforceDeploymentDailyCapsForSurface(ctx context.Context, n fleet.Node, now time.Time) {
	client := managedClientFor(n)
	if client.Credential == nil {
		return // registered but not yet credentialed; never touch the network
	}
	listCtx, cancel := context.WithTimeout(ctx, deploymentEnforceNetworkTimeout)
	defer cancel()
	deployments, err := client.ListDeployments(listCtx, managedagents.ListDeploymentsOptions{})
	if err != nil {
		// Offline-tolerant: one unreachable surface never blocks another
		// surface, or any other daemon subsystem.
		log.Warnf("daemon: deployment daily-cap enforcement: surface %q unreachable: %v", n.Name, err)
		return
	}
	for _, d := range deployments {
		if _, ok := managedagents.DailyBudgetCentsOf(d); !ok {
			continue // no daily cap recorded; nothing this package was ever told to enforce
		}
		enforceCtx, cancel := context.WithTimeout(ctx, deploymentEnforceNetworkTimeout)
		paused, spentCents, capCents, err := client.EnforceDailyCap(enforceCtx, d, now)
		cancel()
		if err != nil {
			log.Warnf("daemon: deployment daily-cap enforcement: surface %q deployment %s (%s): %v", n.Name, d.ID, d.Name, err)
			continue
		}
		if !paused {
			continue
		}
		log.Warnf("daemon: deployment %s (%q, surface %q) PAUSED: daily cap reached ($%.2f spent of $%.2f).",
			d.ID, d.Name, n.Name, float64(spentCents)/100, float64(capCents)/100)
		if nerr := deploymentNotifySender(
			fmt.Sprintf("deployment:%s", d.Name),
			fmt.Sprintf("daily cap reached ($%.2f of $%.2f) -- paused until you run `commandem deployment resume %s`", float64(spentCents)/100, float64(capCents)/100, d.ID),
		); nerr != nil {
			log.Warnf("daemon: deployment daily-cap enforcement: notify failed: %v", nerr)
		}
	}
}
