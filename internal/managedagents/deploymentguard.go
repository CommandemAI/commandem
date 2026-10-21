package managedagents

// Deployment DAILY-CAP enforcement (D5, design-agent-builder.md section 5.2,
// task t-cfd386c6). The real Managed Agents API has no daily/aggregate
// budget concept at all -- see deployments.go's package doc comment for the
// full capability-gap disclosure. This file is commandem's own tracking +
// enforcement of the DAILY half of D5's "both a per-run AND a daily budget
// cap are required" guardrail, built entirely from documented, read-only
// Deployments/Deployment-Runs/Sessions endpoints:
//
//  1. The daily cap itself lives in the deployment's own `metadata` field
//     under MetadataDailyBudgetCentsKey (deployments.go), so it survives a
//     process restart and is visible to anyone who GETs the deployment --
//     it is not commandem-local hidden state.
//  2. "How much has this deployment actually spent today" is computed by
//     listing its deployment_run records (ListDeploymentRuns, the
//     AUTHORITATIVE link from a deployment to the sessions it fired --
//     scheduled-deployments.md "Deployment runs"), keeping the ones whose
//     CreatedAt falls in today's window, and summing each referenced
//     session's own `usage.list_cost` (the same authoritative,
//     platform-computed figure execsurface.ManagedSurface.Receipts already
//     reads for ordinary sessions, per SessionUsage's doc comment -- this
//     package does not re-derive cost from token counts).
//  3. EnforceDailyCap calls PauseDeployment when the tracked spend meets or
//     exceeds the cap. It is a POLLED, REACTIVE enforcement -- there is no
//     way to make it preventive without a server-side primitive Anthropic
//     does not expose for this resource. The same honest limitation is
//     already on record for per-session budgets (t-32a36c94: "Managed
//     Agents budget enforcement is reactive... not preventive"); a burst of
//     concurrent/overlapping fires between two calls to EnforceDailyCap can
//     overshoot the cap before this package ever observes it. Something
//     (today: an explicit CLI invocation; a future `commandem runner`/
//     `daemon` tick is the natural home, deliberately NOT wired here) must
//     call EnforceDailyCap periodically for the guardrail to have any
//     effect at all -- this package provides the primitive, not a standing
//     background loop.
//  4. EnforceDailyCap NEVER calls UnpauseDeployment, under any
//     circumstance (read its body below -- there is no call site). D5's
//     "stays paused until the owner explicitly resumes it" guardrail is
//     therefore a property of this file's own source, not of any check
//     this package performs against WHY a deployment is currently paused --
//     the real API's PausedReason can't distinguish "commandem paused this for
//     a cap trip" from "the owner manually paused it" anyway (both are
//     type: "manual" from the API's point of view, since PauseDeployment is
//     the one endpoint both paths call).

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// DailyBudgetCentsOf reads the daily cap commandem recorded on a deployment
// at create/update time (deployments.go's MetadataDailyBudgetCentsKey).
// ok is false when the key is absent or unparseable -- e.g. a deployment
// created directly against the raw API, bypassing commandem's guarded
// CreateDeployment entirely. commandem cannot enforce a cap it was never
// told about; callers must treat !ok as "unknown", never as "no cap
// needed".
func DailyBudgetCentsOf(d Deployment) (cents int64, ok bool) {
	raw, present := d.Metadata[MetadataDailyBudgetCentsKey]
	if !present {
		return 0, false
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// dayWindow returns the [start, end) UTC-normalized window for the
// calendar day containing now, in loc. loc nil defaults to UTC. A deployment
// is scoped to one IANA timezone (its own Schedule.Timezone); using that
// zone's wall-clock day -- rather than a fixed UTC day -- matches what an
// owner reading "daily cap" actually means for a schedule they set in their
// own timezone.
func dayWindow(now time.Time, loc *time.Location) (start, end time.Time) {
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	start = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	end = start.Add(24 * time.Hour)
	return start, end
}

// scheduleLocation resolves a deployment's own schedule timezone, falling
// back to UTC when the deployment has no schedule or an unparseable
// timezone -- never an error, since this is only used to pick which
// wall-clock day "today" means, not to validate the schedule itself
// (CreateDeployment already validated it at creation time).
func scheduleLocation(d Deployment) *time.Location {
	if d.Schedule == nil || d.Schedule.Timezone == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(d.Schedule.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// DailySpentCents sums the list-price cost (whole cents) of every session a
// deployment fired within [start, end), by walking its deployment_run
// records and reading each referenced session's own usage.list_cost. A run
// with no session_id (a failed/rate-limited trigger) contributes nothing,
// matching DeploymentRun's own documented shape. Returns an error only on a
// real API failure -- never silently drops a session it failed to read.
func (c *Client) DailySpentCents(ctx context.Context, deploymentID string, start, end time.Time) (int64, error) {
	runs, err := c.ListDeploymentRuns(ctx, ListDeploymentRunsOptions{DeploymentID: deploymentID})
	if err != nil {
		return 0, fmt.Errorf("managedagents: list deployment runs: %w", err)
	}
	var total int64
	for _, run := range runs {
		if run.SessionID == "" {
			continue
		}
		if run.CreatedAt.Before(start) || !run.CreatedAt.Before(end) {
			continue
		}
		sess, err := c.GetSession(ctx, run.SessionID)
		if err != nil {
			return 0, fmt.Errorf("managedagents: read session %s for deployment run %s: %w", run.SessionID, run.ID, err)
		}
		if sess.Usage == nil {
			continue // not yet idle; nothing spent to read yet
		}
		cents, err := strconv.ParseInt(sess.Usage.ListCost.Amount, 10, 64)
		if err != nil {
			continue // unparseable cost reads as 0, never an error -- matches sessionCostUSD's existing precedent in execsurface
		}
		total += cents
	}
	return total, nil
}

// DailyCapStatus reports today's tracked spend against the deployment's
// recorded daily cap (in the deployment's own schedule timezone, or UTC
// with no schedule). tripped is true when spentCents >= capCents.
// ErrDeploymentDailyBudgetRequired is returned when the deployment carries
// no daily cap at all (DailyBudgetCentsOf returned !ok) -- there is nothing
// to check it against, and this package refuses to silently treat an
// unknown cap as "never tripped".
func (c *Client) DailyCapStatus(ctx context.Context, d Deployment, now time.Time) (spentCents, capCents int64, tripped bool, err error) {
	capCents, ok := DailyBudgetCentsOf(d)
	if !ok {
		return 0, 0, false, ErrDeploymentDailyBudgetRequired
	}
	start, end := dayWindow(now, scheduleLocation(d))
	spentCents, err = c.DailySpentCents(ctx, d.ID, start, end)
	if err != nil {
		return 0, capCents, false, err
	}
	return spentCents, capCents, spentCents >= capCents, nil
}

// EnforceDailyCap is the one write this file performs: when today's tracked
// spend has met or exceeded the deployment's daily cap, it calls
// PauseDeployment and reports paused=true. It is a no-op (paused=false, no
// network write) when the deployment is already paused or archived, or when
// the cap has not yet been reached. It NEVER calls UnpauseDeployment -- see
// the package doc comment's point 4; that is the whole mechanism behind
// D5's "stays paused until the owner explicitly resumes it".
//
// Callers own the polling cadence; this function performs exactly one
// DailyCapStatus check (and, on a trip, one PauseDeployment call) per
// invocation -- it does not loop or sleep.
func (c *Client) EnforceDailyCap(ctx context.Context, d Deployment, now time.Time) (paused bool, spentCents, capCents int64, err error) {
	if d.IsArchived() || d.IsPaused() {
		return false, 0, 0, nil
	}
	spentCents, capCents, tripped, err := c.DailyCapStatus(ctx, d, now)
	if err != nil {
		return false, spentCents, capCents, err
	}
	if !tripped {
		return false, spentCents, capCents, nil
	}
	if _, err := c.PauseDeployment(ctx, d.ID); err != nil {
		return false, spentCents, capCents, fmt.Errorf("managedagents: pause deployment %s after daily cap trip: %w", d.ID, err)
	}
	return true, spentCents, capCents, nil
}
