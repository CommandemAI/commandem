package main

// `commandem inbox` is the unified review inbox: ONE ranked, fleet-wide
// list of everything that needs YOU, aggregated from the review surfaces
// that were previously separate verbs --
//
//   - pending tool approvals        (`approvals`  / urgency 100)
//   - agent plans awaiting approve  (`queue`      / urgency 70)
//   - blocked runs                  (`queue`      / urgency 68)
//   - PRs awaiting your review      (`reviews`    / urgency 60)
//   - roadmap<->GitHub sync conflicts (`roadmap`  / urgency 55)
//   - failed runs                   (`queue`      / urgency 50)
//   - worktree runs finished OK     (`queue`      / urgency 45; a branch to merge)
//   - killed runs to review         (`queue`      / urgency 40; collapsed to
//     one row per project -- see urgencyKilled's doc comment below for why
//     this one tier deliberately diverges from rules.Urgency's reason chain)
//
// The tiers otherwise mirror rules.Urgency's reason chain, so the inbox is
// sorted most-urgent-first exactly like the attention view. Each item
// carries a normalized Kind + Ref + Action so a single keyboard-driven
// surface (the menubar's unified inbox) can render and dispatch them
// uniformly -- the "cross-view completed" the positioning thesis is built
// on: across N repos and every agent, here are the things that need you,
// in order.
//
// It reuses the existing gather paths (approvals.List, the agents run
// store, reviews' fetchReviewPRs fan-out) -- no new data source, just the
// aggregation the individual verbs never had.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/notifications"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmapsyncstate"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// Urgency tiers, mirroring the rules.Urgency reason chain. Kept as local
// consts (rules.Urgency scores a project; the inbox scores a normalized
// item) but deliberately identical so the two surfaces agree on order --
// WITH ONE NAMED EXCEPTION: urgencyKilled (below). rules.Urgency scores a
// PROJECT (one row regardless of how many runs on it were killed);
// gatherInbox used to score a RUN, so a project the owner killed 20 times
// produced 20 identical-shaped rows at urgency 65 -- a real session had 40
// of 43 inbox items be kills, drowning everything else that needed review.
// collapseKilledItems (below) folds those into ONE summary row per
// project, and having collapsed the noise, the row no longer needs to
// compete with a live approval/plan/review -- it is a log of the owner's
// OWN action (every Killed transition is a deliberate `commandem kill`,
// never a crash; see notifications.ClassifyKilledRun), not a new thing
// requiring a decision.
const (
	urgencyApproval = 100
	urgencyPlan     = 70
	urgencyBlocked  = 68
	urgencyReview   = 60
	// urgencyReminder: a DUE project-agent-owned reminder (D6,
	// internal/agentreminders) is something the OWNER explicitly asked to be
	// told about at a specific, now-passed time. It sits below a live
	// blocking approval/plan and the agent's own self-reported blocker
	// (those are turns actively waiting on you right now), but above a PR
	// review and the lower, agent-work-about tiers (a reminder is time-bound
	// and self-authored, not something that can simply wait like a review
	// can). See inboxOwnedReminders below.
	urgencyReminder = 65
	// urgencyConflict: a roadmap<->GitHub sync true conflict needs a decision
	// (below a live PR review, above a failed run) -- it is persistent data
	// divergence, not a blocking live turn. ONE batched card regardless of how
	// many conflicts are pending.
	urgencyConflict = 55
	urgencyFailed   = 50
	urgencyFinished = 45
	// urgencyKilled sits below every other tier (including urgencyFinished):
	// once collapsed to one row per project, it is the lowest-priority item
	// in the inbox by design -- an FYI the owner already knows about, not a
	// pending decision. DELIBERATELY DIVERGES from rules.Urgency's killed=65
	// (internal/rules/rules.go), which still scores a PROJECT for
	// `commandem status`'s attention bucket and has no repeated-row problem
	// to solve.
	urgencyKilled = 40
)

// inboxItem is an alias onto internal/contract.InboxItem, the canonical Go
// type the API contract's generated schema (contract/schema/inbox.v1.json)
// is reflected from -- see docs/design-api-contract.md. Field meanings
// (Risk/RiskWhy ordering within an urgency tier, Node for a remote Outpost
// origin, Notify/Episode for the notification-center classification, etc.)
// are documented on the canonical type; aliased here so every existing
// reference in this file keeps compiling unchanged.
type inboxItem = contract.InboxItem

// kindReminder is the Kind value for a due owned reminder (D6). Declared as
// a real const rather than a bare literal because inboxOwnedReminders and
// AllInboxKinds below both need to agree on the exact wire string.
const kindReminder = "reminder"

// AllInboxKinds is the closed set of InboxItem.Kind values, pinned against
// contract/vocab.json's inbox_kinds by TestInboxKindsMatchContract -- the
// same lockstep pattern every other wire vocabulary in this repo uses (see
// cmd/commandem/contract_test.go). inboxKinds (the filter/validation map
// below) is derived from it so the two can never drift from each other.
func AllInboxKinds() []string {
	return []string{"approval", "plan", "blocked", kindReminder, "killed", "review", "run", "conflict", kindOwnerStep}
}

var inboxKinds = func() map[string]bool {
	m := make(map[string]bool, len(AllInboxKinds()))
	for _, k := range AllInboxKinds() {
		m[k] = true
	}
	return m
}()

// receiptIsVacuous reports whether the receipt joined to runID recorded a
// vacuous verify pass (gate accepted a changeless branch). Best-effort: no
// receipt or no join key reads false.
// runRisk scores an agent run for REVIEW RISK from its own receipt, and names
// the reason. Deterministic and free -- these are facts the run already
// recorded, not an analysis. Ordering uses it only WITHIN an urgency tier.
//
// Weights reflect how badly the signal undermines trust in the result:
// a vacuous verify means "verified" is actively misleading (the gate passed on
// no changes), which is worse than a merely eliciting goal, which is worse than
// a run that just had to retry.
// sortInboxItems orders the queue: most urgent tier first, then RISK within
// the tier, then newest, then project. Extracted so the "risk never crosses a
// tier" contract is unit-testable rather than only observable in output.
func sortInboxItems(items []inboxItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Urgency != items[j].Urgency {
			return items[i].Urgency > items[j].Urgency
		}
		// WITHIN a tier only: the tier chain mirrors rules.Urgency and stays
		// authoritative, so a risky finished run never outranks a blocking
		// approval -- it just leads the other runs.
		if items[i].Risk != items[j].Risk {
			return items[i].Risk > items[j].Risk
		}
		if !items[i].Created.Equal(items[j].Created) {
			return items[i].Created.After(items[j].Created)
		}
		return items[i].Project < items[j].Project
	})
}

// runBlocked reports whether a run ended through the abort channel, with the
// agent's stated reason. Mirrors runRisk's receipt lookup.
func runBlocked(runID string) (bool, string) {
	if runID == "" {
		return false, ""
	}
	rcs, err := agents.RecentReceipts(200)
	if err != nil {
		return false, ""
	}
	for _, rc := range rcs {
		if rc.RunID == runID {
			return rc.Reason == "blocked", rc.BlockedNote
		}
	}
	return false, ""
}

func runRisk(runID string) (int, string) {
	if runID == "" {
		return 0, ""
	}
	rcs, err := agents.RecentReceipts(200)
	if err != nil {
		return 0, ""
	}
	return runRiskFromReceipts(runID, rcs)
}
func runRiskFromReceipts(runID string, rcs []agents.Receipt) (int, string) {
	for _, rc := range rcs {
		if rc.RunID != runID {
			continue
		}
		score, why := 0, []string{}
		if rc.VacuousVerify {
			score += 20
			why = append(why, "vacuous verify (gate passed, no changes)")
		}
		switch rc.GoalRisk {
		case "permissive":
			score += 10
			why = append(why, "permissive goal")
		case "unbounded":
			score += 5
			why = append(why, "unbounded goal")
		}
		if rc.VerifyFails > 0 {
			score += 3
			why = append(why, fmt.Sprintf("%d verify retr%s", rc.VerifyFails,
				map[bool]string{true: "y", false: "ies"}[rc.VerifyFails == 1]))
		}
		return score, strings.Join(why, "; ")
	}
	return 0, ""
}

func cmdInbox(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	noPRs, _ := cmd.Flags().GetBool("no-prs")
	kind, _ := cmd.Flags().GetString("kind")
	sinceStr, _ := cmd.Flags().GetString("since")

	swarmID, err := resolveSwarmFacet(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" && !inboxKinds[kind] {
		fmt.Fprintln(os.Stderr,
			"commandem: --kind must be one of: approval, plan, blocked, reminder, killed, review, run, conflict")
		return 2
	}

	next, _ := cmd.Flags().GetBool("next")
	after, _ := cmd.Flags().GetString("after")
	if after != "" && !next {
		fmt.Fprintln(os.Stderr, "commandem: --after only applies with --next")
		return 2
	}
	if next {
		if kind != "" || swarmID != "" {
			fmt.Fprintln(os.Stderr, "commandem: --next walks everything waiting on you; it cannot be combined with --kind or --swarm")
			return 2
		}
		return cmdInboxNext(asJSON, noPRs, after, sinceStr)
	}

	cutoff := time.Now().Add(-48 * time.Hour)
	if sinceStr != "" {
		d, err := time.ParseDuration(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: --since: %v\n", err)
			return 2
		}
		cutoff = time.Now().Add(-d)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctx, hiddenN := withInboxHiddenCounter(ctx)
	items, readErrors := gatherInboxStatus(ctx, cutoff, kind, noPRs)
	sourceErrors := make(map[string]string, len(readErrors))
	sourceNames := make([]string, 0, len(readErrors))
	for source, err := range readErrors {
		sourceErrors[source] = secrets.Apply(err.Error())
		sourceNames = append(sourceNames, source)
	}
	sort.Strings(sourceNames)
	status := 0
	if len(sourceNames) > 0 {
		status = 1
		for _, source := range sourceNames {
			fmt.Fprintf(os.Stderr, "commandem: inbox %s unavailable: %s\n", source, sourceErrors[source])
		}
	}
	if items == nil {
		// Same "[] not null" normalization mcpToolInbox and handleInbox
		// apply -- see web_inbox.go's handleInbox for the schema-conformance
		// finding this traces back to.
		items = []inboxItem{}
	}
	if swarmID != "" {
		kept := make([]inboxItem, 0, len(items))
		for _, it := range items {
			if it.SwarmID == swarmID {
				kept = append(kept, it)
			}
		}
		items = kept
	}

	if asJSON {
		byKind := inboxByKind(items)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		payload := map[string]any{
			"items":         items,
			"total":         len(items),
			"by_kind":       byKind,
			"complete":      len(readErrors) == 0,
			"source_health": inboxSourceHealth(readErrors),
			// Additive: items hidden because they belong to projects outside the
			// active workspace (0 with no workspace active).
			"out_of_workspace": *hiddenN,
		}
		if len(sourceErrors) > 0 {
			payload["source_errors"] = sourceErrors
		}
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
			return 1
		}
		return status
	}

	if len(items) == 0 && status != 0 {
		fmt.Println("Review inbox unavailable -- local sources failed; no complete verdict is available.")
		return status
	}
	if len(items) == 0 {
		fmt.Println("Review inbox is clear -- nothing needs you right now." + inboxHiddenSuffix(*hiddenN))
		return 0
	}

	if status != 0 {
		fmt.Println("Review inbox incomplete -- showing readable sources only.")
	}
	fmt.Printf("Fleet review inbox -- %d item(s) need you:\n\n", len(items))
	for _, it := range items {
		proj := it.Project
		if it.Node != "" {
			proj = it.Node + ":" + proj
		}
		line := fmt.Sprintf("  %-8s %-16s %s", it.Kind, truncRune(proj, 16), clipLine(it.Title, 60))
		fmt.Println(line)
		if it.Detail != "" {
			fmt.Printf("           %s\n", clipLine(it.Detail, 72))
		}
		if it.Action != "" {
			fmt.Printf("           -> commandem %s\n", it.Action)
		}
	}
	fmt.Printf("\n%s\n", inboxSummary(inboxByKind(items)))
	return status
}

// collapseKilledItems folds every "killed" item for the SAME project (same
// fleet origin -- local vs a named node -- and same swarm scope, so a
// batched swarm-worker kill never merges with an unrelated ad hoc kill
// that happens to share an empty Project in a test fixture, or a real
// swarm report that wants its own worker's kill visible) into ONE summary
// row: a count plus the newest run's own Title/Detail/Ref/Action, rather
// than one row per kill. Every killed item is owner-initiated by
// construction (inboxRuns/inboxRemoteRuns stamp Notify via notifications.
// ClassifyKilledRun, which always reports false -- see its doc comment),
// so a project the owner stopped 20 times produced 20 identical-shaped
// rows that drowned everything else needing review (a real session had 40
// of 43 inbox items be kills). A project with exactly one kill is left as
// its ordinary single item -- nothing to collapse, and its own
// Ref/Action keep pointing at that one run.
//
// Non-killed items pass through untouched, in their original relative
// order, so this is safe to call before the kind filter / sort.
func collapseKilledItems(items []inboxItem) []inboxItem {
	type killAgg struct {
		count  int
		newest inboxItem
	}
	key := func(it inboxItem) string {
		return it.Node + "\x00" + it.Project + "\x00" + it.SwarmID
	}
	aggs := map[string]*killAgg{}
	for _, it := range items {
		if it.Kind != "killed" {
			continue
		}
		k := key(it)
		a := aggs[k]
		if a == nil {
			aggs[k] = &killAgg{count: 1, newest: it}
			continue
		}
		a.count++
		if it.Created.After(a.newest.Created) {
			a.newest = it
		}
	}

	emitted := map[string]bool{}
	out := make([]inboxItem, 0, len(items))
	for _, it := range items {
		if it.Kind != "killed" {
			out = append(out, it)
			continue
		}
		k := key(it)
		if emitted[k] {
			continue // a later item for this project already folded in above
		}
		emitted[k] = true
		a := aggs[k]
		summary := a.newest
		if a.count > 1 {
			summary.Count = a.count
			for _, member := range items {
				if member.Kind == "killed" && key(member) == k && member.Ref != "" {
					summary.RunIDs = append(summary.RunIDs, member.Ref)
				}
			}
			sort.Strings(summary.RunIDs)
			summary.Title = fmt.Sprintf("%d killed runs (newest: %s)", a.count, clipLine(summary.Title, 48))
			summary.Detail = fmt.Sprintf("%d owner-initiated kills for %s; newest: %s",
				a.count, summary.Project, clipLine(summary.Detail, 72))
		}
		out = append(out, summary)
	}
	return out
}

// inboxTimingKey is a request-local diagnostic sink, installed only by Plan.
// Other inbox callers collect exactly the same data without emitting timings.
type inboxTimingKey struct{}

// inboxPartialKey optionally carries a func(string): inboxReviews tells it
// when some project's PR lookup failed or was cut off, so the caller can say
// the review list is incomplete instead of presenting a failed read as "no
// PRs".
type inboxPartialKey struct{}

// inboxHiddenKey carries a counter the workspace scoping adds to, so a caller
// that wants to DISCLOSE what the active workspace hid (inbox --next, inbox)
// can read it without changing gatherInboxStatus's signature.
type inboxHiddenKey struct{}
type inboxWorkspaceErrorKey struct{}

func withInboxHiddenCounter(ctx context.Context) (context.Context, *int) {
	n := new(int)
	return context.WithValue(ctx, inboxHiddenKey{}, n), n
}

func recordInboxElapsed(ctx context.Context, name string, started time.Time) {
	if observe, ok := ctx.Value(inboxTimingKey{}).(func(string, time.Duration)); ok {
		observe(name, time.Since(started))
	}
}

// gatherInbox aggregates the review surfaces (approvals + agent runs + PRs),
// optionally filters to one kind, and sorts most-urgent-first (within a tier,
// newest then project). Read-only; shared by the verb and the MCP tool. Pass a
// non-nil ctx (the PR fan-out honors it); noPRs skips the gh fan-out.
func gatherInbox(ctx context.Context, cutoff time.Time, kind string, noPRs bool) []inboxItem {
	items, _ := gatherInboxStatus(ctx, cutoff, kind, noPRs)
	return items
}

// gatherInboxStatus is gatherInbox plus the read errors of the two local
// stores that used to fail silently (approvals, runs), keyed by source name.
// The ranking is identical; only the error is no longer swallowed.
func gatherInboxStatus(ctx context.Context, cutoff time.Time, kind string, noPRs bool) ([]inboxItem, map[string]error) {
	errs := map[string]error{}
	var workspaceErr error
	ctx = context.WithValue(ctx, inboxWorkspaceErrorKey{}, &workspaceErr)
	var items []inboxItem
	started := time.Now()
	ap, err := inboxApprovalsErr()
	if err != nil {
		errs["approvals"] = err
	}
	items = append(items, ap...)
	recordInboxElapsed(ctx, "approvals", started)
	started = time.Now()
	runs, err := inboxRunsErr(cutoff)
	if err != nil {
		errs["runs"] = err
	}
	items = append(items, runs...)
	recordInboxElapsed(ctx, "runs", started)
	started = time.Now()
	recovery, err := inboxPrivacyRecoveryErr(ctx)
	if err != nil {
		errs["privacy_recovery"] = err
	}
	items = append(items, recovery...)
	recordInboxElapsed(ctx, "privacy_recovery", started)
	started = time.Now()
	items = append(items, inboxRemoteRuns(ctx, cutoff)...)
	recordInboxElapsed(ctx, "remote_runs", started)
	items = append(items, inboxRunCapsItems()...)
	started = time.Now()
	items = append(items, inboxRoadmapConflicts()...)
	recordInboxElapsed(ctx, "roadmap_conflicts", started)
	started = time.Now()
	items = append(items, inboxOwnedReminders(time.Now())...)
	recordInboxElapsed(ctx, "owned_reminders", started)
	started = time.Now()
	items = append(items, inboxOwnerSteps(time.Now())...)
	recordInboxElapsed(ctx, "owner_steps", started)
	if !noPRs {
		started = time.Now()
		items = append(items, inboxReviews(ctx)...)
		recordInboxElapsed(ctx, "prs", started)
	}

	started = time.Now()
	items = collapseKilledItems(items)

	if kind != "" {
		filtered := items[:0:0]
		for _, it := range items {
			if it.Kind == kind {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}

	items = scopeInboxToWorkspace(ctx, items)
	if workspaceErr != nil {
		errs["workspace"] = workspaceErr
	}
	sortInboxItems(items)
	recordInboxElapsed(ctx, "finish", started)
	return items, errs
}

// scopeInboxToWorkspace keeps only the items for projects visible under the
// ACTIVE workspace, like snapshot.Fetch does for the view surface (CLAUDE.md:
// no surface may leak an out-of-workspace project). This is the one seam every
// inbox consumer shares (inbox, inbox --next, the web and MCP inboxes). With no
// active workspace it is a no-op. A workspace with a smartgroup expression
// resolves membership from the scoped snapshot; if that cannot be read, only
// explicit and theater members stay (fail closed, never leak). Items with no
// project are not project-scoped and stay.
// inboxSnapshotFetch is a seam for the smartgroup membership read.
var inboxSnapshotFetch = snapshot.Fetch

func scopeInboxToWorkspace(ctx context.Context, items []inboxItem) []inboxItem {
	w := workspace.Active()
	if w == nil {
		return items
	}
	visible := workspace.MemberNames()
	if visible == nil {
		visible = map[string]bool{}
	}
	membershipKnown := true
	if w.Smartgroup != "" {
		snap, err := inboxSnapshotFetch(ctx)
		if err == nil && snap != nil {
			for _, p := range snap.Projects {
				visible[p.Name] = true
			}
		} else {
			membershipKnown = false
			if err == nil {
				err = fmt.Errorf("snapshot unavailable")
			}
			if target, ok := ctx.Value(inboxWorkspaceErrorKey{}).(*error); ok {
				*target = fmt.Errorf("workspace membership unavailable: %w", err)
			}
		}
	}
	kept := filterInboxByNames(items, visible)
	if n, ok := ctx.Value(inboxHiddenKey{}).(*int); ok && membershipKnown {
		*n += len(items) - len(kept)
	}
	return kept
}

func filterInboxByNames(items []inboxItem, visible map[string]bool) []inboxItem {
	kept := make([]inboxItem, 0, len(items))
	for _, it := range items {
		if it.Project == "" || visible[it.Project] {
			kept = append(kept, it)
		}
	}
	return kept
}

// inboxByKind counts items per kind (the JSON `by_kind` map + the text footer).
func inboxByKind(items []inboxItem) map[string]int {
	byKind := map[string]int{}
	for _, it := range items {
		byKind[it.Kind]++
	}
	return byKind
}

// reviewQueueDefaultCutoff is the lookback window reviewQueueTotal shares
// with cmdInbox's own default (--since unset). Reuses rules.
// KilledAttentionMaxAge rather than re-declaring its own 48h literal: that
// const's own doc comment is the record of why the two must never drift
// again (a demo-readiness audit found status/the sidebar/Home never aged a
// killed run out at all, while this cutoff already did for inbox).
const reviewQueueDefaultCutoff = rules.KilledAttentionMaxAge

// reviewQueueTotal is the ONE canonical Go-computed "review queue" count:
// exactly what `commandem inbox --no-prs --json`'s top-level "total" would
// report (same gatherInbox cutoff/kind/noPRs), callable in-process so a
// surface that already pays for a snapshot/stream tick doesn't need a
// second subprocess to agree with `commandem inbox`.
//
// noPRs is always true here, matching the existing cost tradeoff the
// Swift background poll and doctor --owner-eye's self-exec both already
// make (NotificationCenterStore.backgroundIncludesPRs, the "inbox"
// ownerEyeSurface spec): a live-polled surface (status --json, the
// `stream` snapshot event, /api/status) must stay cheap -- gh's PR
// fan-out measured 7.5s on a 40-repo registry vs 0.04s without it (see
// CommandemInbox.arguments's doc comment). `commandem inbox --json` (no
// --no-prs) and /api/inbox stay the PR-inclusive, authoritative total for
// when a client actually opens the review queue.
//
// This is deliberately narrower than the menubar notification bell's
// count: the bell additionally folds in non-review project attention,
// fleet runs, and update/denial sources, then filters by locally
// dismissed/seen state and per-category preferences no Go process can see
// (see NotificationCenterView.swift's doc comment and
// NotificationCenterStore.count). review_total gives every Go-fed
// surface (CLI status summary, the stream snapshot, /api/status) ONE
// shared definition of "the actionable review queue size" so they can't
// silently drift from `commandem inbox` by re-deriving the merge
// differently -- see doctor_ownereye.go's review_total_vs_inbox_total
// CountClaim, which asserts the two independently-computed numbers agree.
func reviewQueueTotal(ctx context.Context) int {
	return len(gatherInbox(ctx, time.Now().Add(-reviewQueueDefaultCutoff), "", true))
}

func inboxApprovals() []inboxItem {
	items, _ := inboxApprovalsErr()
	return items
}

// inboxApprovalsErr is inboxApprovals that reports WHY it is empty: a failed
// read must not look like "no approvals" to a caller that can tell the user.
func inboxApprovalsErr() ([]inboxItem, error) {
	entries, err := approvals.List()
	if err != nil {
		return nil, err
	}
	var items []inboxItem
	for _, e := range entries {
		title := e.Tool
		if strings.TrimSpace(e.Preview) != "" {
			title = e.Tool + ": " + secrets.Apply(e.Preview)
		}
		items = append(items, inboxItem{
			Kind: "approval", Urgency: urgencyApproval, Project: e.Project,
			Title:   title,
			Ref:     e.ID,
			Action:  "approve-tool " + e.ID,
			Created: e.CreatedAt,
			Notify:  notifications.DefaultOn(notifications.KindApproval),
			Episode: notifications.EpisodeKey(notifications.KindApproval, e.Project, e.ID),
		})
	}
	return items, nil
}

func inboxRuns(cutoff time.Time) []inboxItem {
	items, _ := inboxRunsErr(cutoff)
	return items
}

// inboxRunsErr is inboxRuns that reports a failed store load.
func inboxRunsErr(cutoff time.Time) ([]inboxItem, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return nil, err
	}
	reviews, reviewErr := reviewState()
	// Poll only the bounded live store until JN5 supplies the journal cut-over
	// and archive projection. Explicit archive diagnostics remain separate;
	// an ordinary Inbox refresh must not open or scan runs_archive.jsonl.
	rows := store.ListRuns()
	receipts, _ := agents.RecentReceipts(200)
	var items []inboxItem
	for _, r := range rows {
		if r == nil {
			continue
		}
		if (r.Phase == agents.Failed || r.Phase == agents.Killed) && reviewErr == nil {
			if reviews.Reviewed(r.RunID) {
				continue
			}
			// Existing live backlog keeps its legacy window until a journal
			// birth is supplied. A review read error keeps rows and
			// reports the incomplete source rather than guessing a cut-over.
			if !reviews.AfterBirth(r.EndedAt) && !r.EndedAt.IsZero() && r.EndedAt.Before(cutoff) {
				continue
			}
		}
		switch r.Phase {
		case agents.AwaitingApproval:
			items = append(items, inboxItem{
				Kind: "plan", Urgency: urgencyPlan, Project: r.Project,
				Title:   clipLine(r.Task, 80),
				Detail:  clipLine(secrets.Apply(r.Plan), 200),
				Ref:     r.RunID,
				Action:  "approve --run " + r.RunID,
				Created: r.EnqueuedAt,
				Node:    r.Node,
				SwarmID: r.SwarmID,
				Notify:  notifications.DefaultOn(notifications.KindPlan),
				Episode: notifications.EpisodeKey(notifications.KindPlan, r.Project, r.RunID),
			})
		case agents.Killed:
			// Stops remain quiet and collapse by project/origin/squadron.
			// The pre-journal age window was applied above; only known
			// post-birth records become sticky until admitted acknowledgment.

			krisk, kwhy := runRiskFromReceipts(r.RunID, receipts)
			items = append(items, inboxItem{
				Kind: "killed", Urgency: urgencyKilled, Project: r.Project,
				Risk: krisk, RiskWhy: kwhy,
				Title:   clipLine(r.Task, 80),
				Detail:  clipLine(r.Err, 120),
				Ref:     r.RunID,
				Action:  "queue --receipts",
				Created: r.EndedAt,
				Node:    r.Node,
				SwarmID: r.SwarmID,
				// ALWAYS false: every Phase==Killed transition is a
				// deliberate owner stop (commandem kill / --swarm / swarm
				// kill / a cancelled context review), never a crash -- see
				// notifications.ClassifyKilledRun.
				Notify:  notifications.ClassifyKilledRun(),
				Episode: notifications.EpisodeKey(notifications.KindKilled, r.Project, r.RunID),
			})
		case agents.Failed:
			failure, signature := reportedRunFailure(r)

			frisk, fwhy := runRiskFromReceipts(r.RunID, receipts)
			items = append(items, inboxItem{
				Failure: failure, FailureSignature: signature, Kind: "run", Urgency: urgencyFailed, Project: r.Project,
				Risk: frisk, RiskWhy: fwhy,
				Title:   clipLine(r.Task, 80),
				Detail:  "failed: " + clipLine(r.Err, 110),
				Ref:     r.RunID,
				Action:  "queue --receipts",
				Notify:  !r.EndedAt.IsZero() && !r.EndedAt.Before(cutoff) && notifications.ClassifyFailedRun(r.Kind),
				Episode: notifications.EpisodeKey(notifications.KindRun, r.Project, r.RunID),
				Created: r.EndedAt,
				Node:    r.Node,
				SwarmID: r.SwarmID,
			})
		case agents.Done:
			// The agent used the ABORT channel: it judged the goal impossible
			// rather than false-claiming or subverting the check. That is an
			// explicit request for a human and outranks an ordinary finished
			// run -- and it must surface even with no branch to merge, which
			// is the common case (a blocked run often changed nothing).
			if blocked, note := runBlocked(r.RunID); blocked {
				if !r.EndedAt.IsZero() && r.EndedAt.Before(cutoff) {
					continue
				}
				detail := "agent judged the goal impossible"
				if note != "" {
					detail += ": " + clipLine(note, 110)
				}
				items = append(items, inboxItem{
					Kind: "blocked", Urgency: urgencyBlocked, Project: r.Project,
					Title:   clipLine(r.Task, 80),
					Detail:  detail,
					Ref:     r.RunID,
					Action:  "queue --receipts",
					Created: r.EndedAt,
					Node:    r.Node,
					SwarmID: r.SwarmID,
					Notify:  notifications.DefaultOn(notifications.KindBlocked),
					Episode: notifications.EpisodeKey(notifications.KindBlocked, r.Project, r.RunID),
				})
				continue
			}
			// A finished run only "needs review" when it produced an
			// isolated branch to merge; a non-worktree run already
			// touched your tree, so there's nothing separate to review.
			if r.WorktreeBranch == "" {
				continue
			}
			if !r.EndedAt.IsZero() && r.EndedAt.Before(cutoff) {
				continue
			}
			// A finished run's inbox line carries the vacuity flag when its
			// receipt recorded one: the reviewer should know BEFORE opening it
			// that "verified" blessed a changeless branch.
			detail := "merge branch " + r.WorktreeBranch
			risk, why := runRiskFromReceipts(r.RunID, receipts)
			if why != "" {
				detail = "\u26a0 " + why + " -- " + detail
			}
			items = append(items, inboxItem{
				Kind: "run", Urgency: urgencyFinished, Project: r.Project,
				Risk: risk, RiskWhy: why,
				Title:   clipLine(r.Task, 80),
				Detail:  detail,
				Ref:     r.RunID,
				Action:  "queue --receipts",
				Created: r.EndedAt,
				Node:    r.Node,
				SwarmID: r.SwarmID,
				// A worktree-done run IS the "worktree done" case the
				// redesign keeps as a notification by name -- an isolated
				// branch is waiting on a merge decision only the owner can
				// make.
				Notify:  notifications.DefaultOn(notifications.KindRun),
				Episode: notifications.EpisodeKey(notifications.KindRun, r.Project, r.RunID),
			})
		}
	}
	return collapseRunFailures(items), reviewErr
}

// inboxRemoteRuns folds every registered fleet surface's runs -- an Outpost
// node and, since M3, a Managed Agents session -- into the inbox, through
// the SAME execsurface merge point `commandem queue`/`status` already use
// (remoteRunsForQueue): a Managed session parked at requires_action (mapped
// to agents.AwaitingApproval by execsurface.ManagedSurface) now needs YOU
// exactly like a local awaiting-approval run, so it belongs here too, not
// only in `queue`. Bounded + offline-tolerant like every other fleet pull
// (an unreachable surface is simply absent this tick, never a hard error);
// a no-op when no fleet surfaces are registered.
//
// Mirrors inboxRuns' local Phase switch for the phases that mean "needs
// you" (AwaitingApproval/Planned -> approve, Failed -> review, Killed ->
// review); Done is deliberately NOT mapped here -- inboxRuns' worktree-
// branch "ready to merge" signal is a LOCAL concept (WorktreeBranch), and a
// dispatched-then-live-elsewhere Managed record's local copy already reads
// Done with no branch, which inboxRuns itself already skips for the same
// reason.
func inboxRemoteRuns(ctx context.Context, cutoff time.Time) []inboxItem {
	fctx, cancel := context.WithTimeout(ctx, fleetQueueTimeout)
	defer cancel()
	runs, _, _ := remoteRunsForQueue(fctx)
	var items []inboxItem
	for _, r := range runs {
		if r == nil {
			continue
		}
		if (r.Phase == agents.Failed || r.Phase == agents.Killed) && !r.EndedAt.IsZero() && r.EndedAt.Before(cutoff) {
			continue // Remote Outpost runs keep their existing recency rule.
		}
		switch r.Phase {
		case agents.AwaitingApproval, agents.Planned:
			items = append(items, inboxItem{
				Kind: "plan", Urgency: urgencyPlan, Project: r.Project,
				Title:   clipLine(r.Task, 80),
				Ref:     r.RunID,
				Action:  "approve --run " + r.RunID,
				Created: r.EnqueuedAt,
				Node:    r.Node,
				Notify:  notifications.DefaultOn(notifications.KindPlan),
				Episode: notifications.EpisodeKey(notifications.KindPlan, r.Project, r.RunID),
			})
		case agents.Failed:
			failure, signature := reportedRunFailure(r)

			items = append(items, inboxItem{
				Failure: failure, FailureSignature: signature, Kind: "run", Urgency: urgencyFailed, Project: r.Project,
				Title:   clipLine(r.Task, 80),
				Detail:  "failed: " + clipLine(r.Err, 110),
				Ref:     r.RunID,
				Action:  "queue --receipts",
				Created: r.EndedAt,
				Node:    r.Node,
				Notify:  notifications.ClassifyFailedRun(r.Kind), // stale rows were skipped above; a remote run may report no end time
				Episode: notifications.EpisodeKey(notifications.KindRun, r.Project, r.RunID),
			})
		case agents.Killed:
			items = append(items, inboxItem{
				Kind: "killed", Urgency: urgencyKilled, Project: r.Project,
				Title:   clipLine(r.Task, 80),
				Detail:  clipLine(r.Err, 120),
				Ref:     r.RunID,
				Action:  "queue --receipts",
				Created: r.EndedAt,
				Node:    r.Node,
				Notify:  notifications.ClassifyKilledRun(),
				Episode: notifications.EpisodeKey(notifications.KindKilled, r.Project, r.RunID),
			})
		}
	}
	return collapseRunFailures(items)
}

// inboxRoadmapConflicts folds EVERY pending roadmap-sync true conflict into
// EXACTLY ONE batched inbox card (never one card per conflict), per the owner
// decision "auto-merge with rules + one batched card for true conflicts". Reads
// the durable ledger a prior sync pass wrote (`--sync` is one-shot + can't
// block on stdin, so detection and review are separate invocations).
func inboxRoadmapConflicts() []inboxItem {
	conflicts := roadmapsyncstate.ListConflicts()
	if len(conflicts) == 0 {
		return nil
	}
	projects := map[string]bool{}
	var newest time.Time
	var details []string
	for _, c := range conflicts {
		projects[c.Project] = true
		if c.DetectedAt.After(newest) {
			newest = c.DetectedAt
		}
		if len(details) < 3 {
			details = append(details, fmt.Sprintf("%s %q: local=%s vs github=%s", c.Project, c.TaskTitle, c.Local, c.GitHub))
		}
	}
	proj := ""
	if len(projects) == 1 {
		for p := range projects {
			proj = p
		}
	}
	detail := strings.Join(details, "; ")
	if len(conflicts) > len(details) {
		detail += fmt.Sprintf("; +%d more", len(conflicts)-len(details))
	}
	action := "roadmap --conflicts"
	if proj != "" {
		action = "roadmap " + proj + " --conflicts"
	}
	return []inboxItem{{
		Kind: "conflict", Urgency: urgencyConflict, Project: proj,
		Title:   fmt.Sprintf("%d roadmap sync conflict(s) across %d project(s)", len(conflicts), len(projects)),
		Detail:  clipLine(detail, 200),
		Ref:     "roadmap-conflicts",
		Action:  action,
		Created: newest,
		Notify:  notifications.DefaultOn(notifications.KindBlocked),
		Episode: notifications.EpisodeKey("conflict", proj, newest.UTC().Format(time.RFC3339Nano)),
	}}
}

// inboxOwnedReminders surfaces every DUE (or overdue), still-active
// project-agent-owned reminder (D6, internal/agentreminders) as a "needs
// you" item -- the Inbox integration
// the 778 owned reminders design note (internal) left open on purpose ("This unit
// implements the existing notify channel only. Inbox integration ... [is]
// outside this unit."). Without this, a reminder past its due time is
// invisible unless something already started `commandem notify` or
// `daemon --notify` (delivery is opt-in by design); this closes that gap
// for the common case where neither watcher is running.
//
// "Due" mirrors agentreminders.Store.Claim's own admission test exactly
// (State==Pending && !DueAt.After(now)): a future-dated reminder never
// appears, matching the goal's "not-yet-due reminders do not appear."
// Once notify/daemon claims it (state moves to delivery_unknown/
// delivered/failed), the OS notification already told the owner, so it
// drops out of the inbox on its own without any extra bookkeeping here.
// The one way to dismiss a still-pending one before that happens is the
// existing cancel path, exposed below as Action -- the exact command named
// in the task goal, not a new "ack" verb.
func inboxOwnedReminders(now time.Time) []inboxItem {
	rows, err := agentreminders.Default().List()
	if err != nil {
		return nil
	}
	var items []inboxItem
	for _, r := range rows {
		if r.State != agentreminders.Pending || r.DueAt.After(now) {
			continue
		}
		detail := "reminder from " + r.Owner
		if r.Mission != "" {
			detail += " (" + r.Mission + ")"
		}
		items = append(items, inboxItem{
			Kind: kindReminder, Urgency: urgencyReminder, Project: r.Project,
			Title:   clipLine(r.Text, 80),
			Detail:  clipLine(detail, 120),
			Ref:     r.ID,
			Action:  "reminders --disable " + r.ID,
			Created: r.DueAt,
			// Always true: a reminder exists only because the owner (or an
			// agent acting for them) explicitly asked to be told about it.
			// internal/notifications' Kind set mirrors the macOS app's
			// NotifKind enum 1:1 (Swift-side work, out of scope for this
			// Go-only pass -- see the 778 owned reminders design note (internal)), so
			// there is no existing Kind to borrow DefaultOn from here; it is
			// set directly instead of silently defaulting to false via an
			// unrecognized-kind lookup.
			Notify:  true,
			Episode: notifications.EpisodeKey(kindReminder, r.Project, r.ID),
		})
	}
	return items
}

// reviewInboxItems turns fetched PRs into inbox rows. Created carries the PR's
// own creation time so a cached row's age can be recomputed at read time.
func reviewInboxItems(prs []reviewPR) []inboxItem {
	local := make([]inboxItem, 0, len(prs))
	for _, pr := range prs {
		item := inboxItem{
			Kind: "review", Urgency: urgencyReview, Project: pr.Project,
			Title:   fmt.Sprintf("#%d %s", pr.Number, clipLine(pr.Title, 70)),
			Detail:  pr.HeadRefName,
			Ref:     strconv.Itoa(pr.Number),
			Action:  fmt.Sprintf("pr %s --number %d --view", pr.Project, pr.Number),
			URL:     pr.URL,
			Age:     pr.Age,
			Notify:  notifications.DefaultOn(notifications.KindReview),
			Episode: notifications.EpisodeKey(notifications.KindReview, pr.Project, strconv.Itoa(pr.Number)),
		}
		if t, err := time.Parse(time.RFC3339, pr.CreatedAt); err == nil {
			item.Created = t
		}
		local = append(local, item)
	}
	return local
}

func inboxReviews(ctx context.Context) []inboxItem {
	projects, err := registry.Load()
	if err != nil || len(projects) == 0 {
		return nil
	}
	var (
		mu       sync.Mutex
		items    []inboxItem
		failed   []string
		canceled int
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range projects {
		pc := pc
		g.Go(func() error {
			if !isGitRepo(pc.WorkingDir) {
				return nil
			}
			prs, state := fetchReviewPRsChecked(gctx, pc.Name, pc.WorkingDir)
			switch state {
			case prFetchFailed:
				mu.Lock()
				failed = append(failed, pc.Name)
				mu.Unlock()
			case prFetchCanceled:
				mu.Lock()
				canceled++
				mu.Unlock()
			}
			if len(prs) == 0 {
				return nil
			}
			local := reviewInboxItems(prs)
			mu.Lock()
			items = append(items, local...)
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	if note, ok := ctx.Value(inboxPartialKey{}).(func(string)); ok && (len(failed) > 0 || canceled > 0) {
		sort.Strings(failed)
		var parts []string
		if len(failed) > 0 {
			parts = append(parts, fmt.Sprintf("gh failed for %d project(s): %s", len(failed), strings.Join(failed, ", ")))
		}
		if canceled > 0 {
			parts = append(parts, fmt.Sprintf("%d project(s) not asked before the deadline", canceled))
		}
		note("PR review items incomplete: " + strings.Join(parts, "; "))
	}
	return items
}

// oneLine collapses whitespace and bounds a string to n runes (rune-safe),
// so a multi-line task or a giant plan preview stays on one tidy row.
func clipLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "..."
}

func inboxSummary(byKind map[string]int) string {
	// Stable order for the footer, matching the urgency tier chain (killed
	// moved to last: see urgencyKilled's doc comment).
	order := []string{"approval", "plan", "blocked", "reminder", "owner_step", "review", "conflict", "run", "killed"}
	var parts []string
	for _, k := range order {
		if c := byKind[k]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, k))
		}
	}
	return "by kind: " + strings.Join(parts, ", ")
}

// runCapsProblem is the plain reason queued runs cannot start because run cost
// caps cannot be verified (see internal/agents/runcaps.go), "" when healthy.
func runCapsProblem() string {
	st, err := agents.LoadStoreReadOnly()
	if err != nil || st == nil || st.CapsError() == nil {
		return ""
	}
	return clipLine(st.CapsError().Error(), 160)
}

// inboxRunCapsItems surfaces that problem where the owner looks: execution is
// refused fleet-wide while it stands, and nothing else would say so.
func inboxRunCapsItems() []inboxItem {
	msg := runCapsProblem()
	if msg == "" {
		return nil
	}
	return []inboxItem{{
		Kind: "blocked", Urgency: urgencyBlocked, Title: "Run cost caps cannot be verified",
		Detail: msg + ". Queued runs will not start until this is repaired.",
		Ref:    "run-caps", Action: "queue --repair-caps", Created: time.Now(),
	}}
}

// inboxHiddenSuffix discloses items the active workspace hid, so a scoped
// "nothing needs you" is never mistaken for "nothing needs you anywhere".
func inboxHiddenSuffix(hidden int) string {
	if hidden <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%d more in other workspaces; --all-workspaces shows them)", hidden)
}
