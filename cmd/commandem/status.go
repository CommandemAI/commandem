package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/lastaction"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/smartgroup"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/stream"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/watch"
)

// attentionSet returns the names of projects currently in the attention
// bucket, applying ack/snooze suppression. Used by stream's delta logic.
func attentionSet(projects []project.Project, state *State, now time.Time) map[string]struct{} {
	set := make(map[string]struct{}, len(projects))
	for _, p := range projects {
		if muted, _ := isMuted(p, state, now); muted {
			continue
		}
		p = applyCheckAcks(p, state, now)
		if rules.Bucket(p) == rules.BucketAttention {
			set[p.Name] = struct{}{}
		}
	}
	return set
}

// annotateCheckAcks returns a copy of projects with applyCheckAcks run on
// each one, so a caller that serializes the project list directly (rather
// than going through bucketWithDecay/attentionSet/marshalProjectsWithBucket,
// which already do this internally) still emits acknowledged_checks/
// acknowledged_count on the wire. Idempotent with those internal calls.
func annotateCheckAcks(projects []project.Project, state *State, now time.Time) []project.Project {
	if state == nil || len(state.CheckAcked) == 0 {
		return projects
	}
	out := make([]project.Project, len(projects))
	for i, p := range projects {
		out[i] = applyCheckAcks(p, state, now)
	}
	return out
}

// ----- status -------------------------------------------------------

// warnInvalidConfigs prints a footer listing registry .toml files that
// failed to decode/validate. Without it a broken project silently vanishes
// from status (it only surfaced under `commandem doctor`); now it's visible
// wherever the user actually looks. Best-effort: any error loading the
// registry dir is swallowed (status already rendered what it could).
func warnInvalidConfigs() {
	_, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil || len(invalid) == 0 {
		return
	}
	fmt.Println()
	fmt.Printf("Invalid (%d hidden -- fix the commandem.toml, then `commandem doctor`):\n", len(invalid))
	for _, iv := range invalid {
		fmt.Printf("  %s\n     %s\n", iv.Path, iv.Err)
	}
}

// statusChange is one entry in the "what changed" feed.
type statusChange struct {
	TS      time.Time `json:"ts"`
	Project string    `json:"project"`
	Kind    string    `json:"kind"` // "check" | "run"
	Summary string    `json:"summary"`
}

// statusSummaryJSON is the small, Go-owned status contract used by shells that
// need counts without copying rules.Bucket, acknowledgement, snooze, or decay
// logic. Names are attention projects only and already urgency-sorted.
//
// Attention and ReviewTotal are deliberately DIFFERENT counts, not two
// names for the same thing: Attention is the number of PROJECTS with a
// failing check / monitor-down / error / stalled session etc. (rules.
// Bucket); ReviewTotal is reviewQueueTotal's canonical "actionable review
// queue" size (approvals/plans/kills/reviews/runs/conflicts -- the same
// definition `commandem inbox --json`'s "total" reports). A project can be
// in attention with nothing in the review queue (a stale repo nobody is
// touching) and vice versa (a plan awaiting approval on an otherwise-quiet
// project). See reviewQueueTotal's doc comment for the full picture,
// including why this is still narrower than the menubar notification
// bell's count.
type statusSummaryJSON struct {
	Attention         int      `json:"attention"`
	Active            int      `json:"active"`
	Quiet             int      `json:"quiet"`
	AttentionProjects []string `json:"attention_projects"`
	MutedAcked        int      `json:"muted_acked"`
	MutedSnoozed      int      `json:"muted_snoozed"`
	StateAvailable    bool     `json:"state_available"`
	ReviewTotal       int      `json:"review_total"`
}

func buildStatusSummaryJSON(projects []project.Project, state *State, now time.Time,
	decayHours int, stateAvailable bool, reviewTotal int,
) statusSummaryJSON {
	attention, active, quiet, mutedAcked, mutedSnoozed := bucketWithDecay(
		projects, state, now, decayHours)
	names := make([]string, 0, len(attention))
	for _, p := range attention {
		names = append(names, p.Name)
	}
	return statusSummaryJSON{
		Attention: len(attention), Active: len(active), Quiet: len(quiet),
		AttentionProjects: names, MutedAcked: mutedAcked,
		MutedSnoozed: mutedSnoozed, StateAvailable: stateAvailable,
		ReviewTotal: reviewTotal,
	}
}

// statusSince renders what MOVED in the lookback window -- check transitions
// (history.jsonl) and finished agent runs (receipts.jsonl) -- as a chronological
// feed (newest first). It's the cheap, free "what changed since I last looked"
// view: no AI, no snapshot fetch, just the durable logs.
func statusSince(dur time.Duration, jsonOut, includeWorkbenches bool) int {
	// History and receipts bypass the snapshot's workbench filter.
	var hidden map[string]bool
	if !includeWorkbenches {
		configs, err := registry.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
			return 1
		}
		hidden = laneConfigNames(configs)
	}
	cutoff := time.Now().Add(-dur)
	var changes []statusChange

	if h, err := checks.OpenHistory(); err == nil {
		if entries, err := h.Tail(5000); err == nil {
			for _, e := range entries {
				if hidden[e.Project] || e.TS.Before(cutoff) {
					continue
				}
				changes = append(changes, statusChange{e.TS, e.Project, "check", humanHistoryEvent(e.Event)})
			}
		}
	}
	if receipts, err := agents.RecentReceipts(500); err == nil {
		for _, r := range receipts {
			if hidden[r.Project] || r.FinishedAt.Before(cutoff) {
				continue
			}
			changes = append(changes, statusChange{r.FinishedAt, r.Project, "run", humanReceipt(r)})
		}
	}
	// Newest first -- "what changed" reads best most-recent-at-top.
	sort.Slice(changes, func(i, j int) bool { return changes[i].TS.After(changes[j].TS) })

	if jsonOut {
		if changes == nil {
			changes = []statusChange{}
		}
		return emitJSON(map[string]any{"since": dur.String(), "changes": changes})
	}
	if len(changes) == 0 {
		fmt.Printf("No changes in the last %s.\n", dur)
		return 0
	}
	fmt.Printf("Changes in the last %s (newest first):\n", dur)
	for _, c := range changes {
		fmt.Printf("  %s  %-22s %s\n", c.TS.Local().Format("Mon 15:04"), c.Project, c.Summary)
	}
	return 0
}

func humanHistoryEvent(event string) string {
	switch event {
	case "check_failed":
		return "checks started failing"
	case "check_recovered":
		return "checks recovered"
	case "completed":
		return "long-run finished"
	case "started":
		return "long-run started"
	case "stopped":
		return "long-run stopped"
	case "error":
		return "hit an error"
	default:
		return event
	}
}

func humanReceipt(r agents.Receipt) string {
	s := fmt.Sprintf("%s run finished (%s", r.Kind, r.Reason)
	if r.Account != "" {
		s += ", account " + r.Account
	}
	if r.Turns > 0 {
		s += fmt.Sprintf(", %d turns", r.Turns)
	}
	if r.CostUSD > 0 {
		s += fmt.Sprintf(", $%.2f", r.CostUSD)
	}
	if r.Branch != "" {
		s += ", branch " + r.Branch
	}
	return s + ")"
}

func scopeStatusProjects(projects []project.Project, pattern string) ([]project.Project, bool) {
	if strings.TrimSpace(pattern) == "" {
		return projects, true
	}
	matched := matchProject(pattern, projects)
	if matched == nil {
		return nil, false
	}
	return []project.Project{*matched}, true
}

func cmdStatus(cmd *cobra.Command, args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem status [pattern]")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	byGroup, _ := cmd.Flags().GetBool("by-group")
	since, _ := cmd.Flags().GetDuration("since")
	includeWB, _ := cmd.Flags().GetBool("include-workbenches")

	// --since switches from the current snapshot to a "what changed" feed.
	if since > 0 {
		return statusSince(since, jsonOut, includeWB)
	}

	ctx := context.Background()

	// A cold snapshot (cache miss / first run) fans out to git+gh+claude and
	// can take a couple of seconds; show a stderr spinner so the terminal
	// isn't silent. No-op when piped or when the cache is warm.
	sp := startSpinner("gathering status...")
	snap, err := snapshot.FetchWithOptions(ctx, snapshot.Options{IncludeWorkbenches: includeWB})
	sp.Stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if len(snap.Projects) == 0 {
		if jsonOut {
			summary := buildStatusSummaryJSON(
				nil, &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}},
				time.Now(), attentionDecayHours(), true, reviewQueueTotal(ctx))
			out, err := wrapStatusJSONWithAvailability(nil, nil, nil, nil, accountsNeedYouItems(), summary, snap.SourceAvailability)
			if err == nil {
				fmt.Println(string(out))
			}
			return 0
		}
		fmt.Println("No projects yet. Run `commandem scan` to discover repos in ~/Code,")
		fmt.Println("or `commandem import` if you've already used claude in your projects.")
		return 0
	}

	projects := filterByGroup(filterByTag(snap.Projects, tag), group)
	if len(args) == 1 {
		var ok bool
		projects, ok = scopeStatusProjects(projects, args[0])
		if !ok {
			return 1
		}
	}

	// Fold in fleet execution-surface runs that need you (Outpost nodes). A
	// no-op when no nodes are registered, so it costs nothing in the common
	// case; bounded + offline-tolerant otherwise (reuses the queue's pull).
	fleetAttn := fleetAttention()

	// Accounts needing a sign-in fix (Mission 777 G7): probe-free (reads
	// only the profile registry + receipts.jsonl), so it costs nothing
	// visible for a comfortable fleet and never spawns a native status
	// subprocess on this hot, frequently-polled path. See status_accounts.go.
	accountsNeedYou := accountsNeedYouItems()

	if jsonOut {
		state, stateErr := loadState()
		stateAvailable := stateErr == nil
		if stateErr != nil {
			// The project snapshot is still useful. State-dependent muting is
			// explicitly marked unavailable instead of making machine status fail.
			state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
		}
		// Stamp per-check acks BEFORE building the summary/wire so the
		// per-project objects under sources.polaris carry the same
		// acknowledged_checks/acknowledged_count the bucket counts reflect
		// (bucketWithDecay re-derives the same stamp internally; applyCheckAcks
		// is idempotent, so that's a no-op repeat, not a second decision).
		jsonNow := time.Now()
		jsonProjects := annotateCheckAcks(projects, state, jsonNow)
		summary := buildStatusSummaryJSON(
			jsonProjects, state, jsonNow, attentionDecayHours(), stateAvailable, reviewQueueTotal(ctx))
		out, err := wrapStatusJSONWithAvailability(jsonProjects, snap.GitData, snap.GHData, fleetAttn, accountsNeedYou, summary, snap.SourceAvailability)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	state, err := loadState()
	loadedOK := err == nil
	if err != nil {
		// Non-fatal: status still works without state, just no muting.
		// Quarantine the unreadable file (don't leave it to be silently
		// overwritten) and name where the evidence went.
		if q, qerr := store.QuarantineCorrupt(statePath()); qerr == nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: %v; quarantined to %s (acks/snoozes reset)\n", err, q)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: warning: %v\n", err)
		}
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	// Persist the attention decay through the guarded path -- but only
	// when state loaded cleanly, so a corrupt/fallback state is never
	// written over the real file.
	persistDecay := func() {
		if !loadedOK {
			return
		}
		if perr := persistAttentionDecay(projects, time.Now()); perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: persist attention state: %v\n", perr)
		}
	}

	if byGroup {
		code := printByGroup(projects, state)
		persistDecay()
		return code
	}

	attention, active, quiet, mutedAcked, mutedSnoozed := bucket(projects, state, time.Now())
	defer persistDecay()

	// Machine pressure: the attention view extended from repo state to compute.
	// One ps read; prints only when the machine is actually saturated, so a
	// comfortable machine costs nothing visible (phase 42). Interactive-only:
	// machine load is non-deterministic, so it must not pollute captured/piped
	// output (`status | grep`, the golden tests) -- only a human at a terminal
	// sees it. `--json` never includes it; `commandem pressure` is the scriptable
	// surface.
	if isTerminal(os.Stdout) {
		if banner := pressureBanner(); banner != "" {
			fmt.Println(paint(banner, ansiBold, ansiYellow))
			fmt.Println()
		}
		// Idle agent workbenches: a READ-ONLY cache lookup, never a
		// recompute -- status must never pay the cost of scanning every
		// registered project's workbenches on every call. The cache is
		// populated by `commandem doctor` (computeFleetWorkbenchUsage);
		// absent or stale (workbenchUsageCacheMaxAge), the banner simply
		// doesn't show, same as a comfortable machine shows no pressure
		// banner.
		if usage, ok := readWorkbenchUsageCache(); ok {
			if banner := workbenchIdleBannerLine(usage); banner != "" {
				fmt.Println(paint(banner, ansiBold, ansiYellow))
				fmt.Println()
			}
		}
		// Stale fleet nodes: a READ-ONLY health-record lookup (no network --
		// fleet.StaleNodes reads the persisted record every queue/status
		// pull already wrote via fleet.RecordReachability), so a node
		// unreachable on repeated pulls (the owner's own
		// "outpost-rehearsal", 2026-10-14) stays a visible hint even once
		// its per-call stderr note demotes to once per hour
		// (noteUnreachableNodes, cmd/commandem/fleet.go).
		if nodes, ferr := fleet.List(); ferr == nil && len(nodes) > 0 {
			if banner := fleetStaleBannerLine(fleet.StaleNodes(nodes)); banner != "" {
				fmt.Println(paint(banner, ansiBold, ansiYellow))
				fmt.Println()
			}
		}
		// Accounts needing a sign-in fix: a confirmed negative (a real
		// recorded auth failure), never an "unknown" probe result, so a
		// comfortable fleet with no dead sign-ins shows nothing here either.
		if banner := accountsNeedYouBannerLine(accountsNeedYou); banner != "" {
			fmt.Println(paint(banner, ansiBold, ansiYellow))
			fmt.Println()
		}
	}

	// --top N: the "just the N things that need me most" view. Attention is
	// already urgency-sorted, so this is a clean truncation.
	topN, _ := cmd.Flags().GetInt("top")
	shownAttention := attention
	hiddenAttention := 0
	if topN > 0 && len(attention) > topN {
		shownAttention = attention[:topN]
		hiddenAttention = len(attention) - topN
	}

	fmt.Println(paint(i18n.T("status.attention_header", len(attention)), ansiBold, ansiRed))
	if len(shownAttention) > 0 {
		for _, p := range shownAttention {
			// Pad-then-paint: %-28s must see the bare name, or the ANSI bytes
			// would count toward the width and break the column.
			fmt.Printf("  %s  %s%s%s\n",
				paint(fmt.Sprintf("%-28s", p.Name), ansiBold),
				colorizeStateSummary(projectStateSummary(p)), rules.Tags(p), groupTag(p))
			fmt.Printf("  %-28s  -> %s\n", "", paint(rules.Suggest(p), ansiYellow))
		}
		if hiddenAttention > 0 {
			fmt.Printf("  %s\n", paint(fmt.Sprintf("... and %d more (drop --top to see all)", hiddenAttention), ansiBold))
		}
	} else {
		fmt.Println("  (none)")
	}

	if msg := runCapsProblem(); msg != "" {
		fmt.Println()
		fmt.Println(paint("Run cost caps cannot be verified: "+msg+" Queued runs will not start. Fix: commandem queue --repair-caps", ansiBold, ansiRed))
	}

	// Fleet: remote execution-surface runs (Outpost nodes) that need you. Only
	// shown when there ARE any, so the section never clutters a nodeless setup.
	// This is the "one attention view" across surfaces -- a node's failed or
	// awaiting-approval run surfaces here, not only in `commandem queue`.
	if len(fleetAttn) > 0 {
		fmt.Println()
		fmt.Println(paint(fmt.Sprintf("Fleet needs attention (%d):", len(fleetAttn)), ansiBold, ansiRed))
		for _, f := range fleetAttn {
			label := f.Project
			if label == "" {
				label = f.Run
			}
			fmt.Printf("  %s  %s%s\n",
				paint(fmt.Sprintf("%-28s", label), ansiBold),
				paint(f.Reason, ansiYellow),
				fmt.Sprintf("  [%s]", f.Run))
			suggest := "review it with `commandem queue`"
			if f.Reason == "failed" {
				suggest = fmt.Sprintf("stop/inspect with `commandem kill --run %s` or `commandem queue`", f.Run)
			}
			if f.Task != "" {
				fmt.Printf("  %-28s  -> %s\n", "", clip(f.Task, 70))
			}
			fmt.Printf("  %-28s  -> %s\n", "", paint(suggest, ansiYellow))
		}
	}

	fmt.Println()
	fmt.Println(paint(i18n.T("status.active_header", len(active)), ansiBold, ansiCyan))
	if len(active) > 0 {
		for _, p := range active {
			fmt.Printf("  %-28s  %s%s%s\n",
				p.Name, colorizeStateSummary(projectStateSummary(p)), rules.Tags(p), groupTag(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	if len(quiet) > 0 {
		// Focused projects are now promoted to the active bucket
		// (rules.Bucket), so the quiet bucket is genuinely "nothing
		// going on" - a compact names line is right; per-row tags here
		// would be noise.
		names := make([]string, 0, len(quiet))
		for _, p := range quiet {
			names = append(names, p.Name)
		}
		fmt.Println()
		fmt.Println(i18n.T("status.idle_header", len(quiet), strings.Join(names, ", ")))
	}
	if mutedAcked > 0 || mutedSnoozed > 0 {
		var parts []string
		if mutedAcked > 0 {
			parts = append(parts, i18n.Plural(mutedAcked, "status.acked", mutedAcked))
		}
		if mutedSnoozed > 0 {
			parts = append(parts, i18n.Plural(mutedSnoozed, "status.snoozed", mutedSnoozed))
		}
		fmt.Println()
		fmt.Println(i18n.T("status.muted", strings.Join(parts, ", ")))
	}
	if noisy := noisyFooter(snap.Projects, 7*24*time.Hour, 6); noisy != "" {
		fmt.Println()
		fmt.Println(noisy)
	}
	if snap.Offline {
		fmt.Println()
		fmt.Println("(offline: gh data unavailable, showing cached data where possible)")
	}
	warnInvalidConfigs()
	return 0
}

// attentionFlaps counts alert-type transitions (check_failed / error) per project
// since `since`, from the check-transition history -- a proxy for how much a
// project churns the attention bucket. Reads the history once.
func attentionFlaps(since time.Time) map[string]int {
	history, err := checks.OpenHistory()
	if err != nil {
		return nil
	}
	entries, err := history.Tail(0)
	if err != nil {
		return nil
	}
	counts := map[string]int{}
	for _, e := range entries {
		if e.TS.Before(since) {
			continue
		}
		if e.Event == "check_failed" || e.Event == "error" {
			counts[e.Project]++
		}
	}
	return counts
}

// noisyFooter detects attention NOISE without muting any trigger: it names the
// projects that flapped into attention at least `threshold` times within
// `window` and suggests snoozing them. Only projects in the current snapshot are
// named; "" when nothing is noisy. This is a QoL surface -- see, then decide --
// not an auto-mute.
func noisyFooter(projects []project.Project, window time.Duration, threshold int) string {
	// Exclude FOCUSED projects (VS Code open / recent claude activity): churn on a
	// project you're working on RIGHT NOW is expected, not noise to snooze. Focus,
	// not the bucket -- an actively-developed project is often in "attention"
	// (a failing check, an agent plan) yet still focused, so the bucket would miss
	// it. Noise is a project that keeps flapping that you've moved off of.
	now := time.Now()
	var eligible []string
	for _, p := range projects {
		if !rules.Focus(p, now) {
			eligible = append(eligible, p.Name)
		}
	}
	return noisyLine(attentionFlaps(now.Add(-window)), eligible, threshold)
}

// noisyLine is the pure formatter behind noisyFooter: given per-project flap
// counts, the projects currently in the snapshot, and the threshold, it names the
// noisy ones (count >= threshold AND present) strongest-first with a snooze hint,
// or "" if none. Split out so the detection policy is unit-tested.
func noisyLine(flaps map[string]int, present []string, threshold int) string {
	if len(flaps) == 0 {
		return ""
	}
	inSnap := make(map[string]bool, len(present))
	for _, n := range present {
		inSnap[n] = true
	}
	type nc struct {
		name  string
		count int
	}
	var noisy []nc
	for name, c := range flaps {
		if c >= threshold && inSnap[name] {
			noisy = append(noisy, nc{name, c})
		}
	}
	if len(noisy) == 0 {
		return ""
	}
	sort.Slice(noisy, func(i, j int) bool {
		if noisy[i].count != noisy[j].count {
			return noisy[i].count > noisy[j].count
		}
		return noisy[i].name < noisy[j].name // stable tie-break
	})
	var parts []string
	for _, n := range noisy {
		parts = append(parts, fmt.Sprintf("%s (%d alerts/24h)", n.name, n.count))
	}
	return fmt.Sprintf("Noisy: %s -- flapping in/out of attention; `commandem snooze %s` to quiet.",
		strings.Join(parts, ", "), noisy[0].name)
}

// groupTag is the per-row group annotation in the default (bucketed)
// status view: " ·<group>" when the project belongs to a group, else
// "". Distinct prefix so it reads apart from rules.Tags' "[...]".
func groupTag(p project.Project) string {
	if p.Group == "" {
		return ""
	}
	return " ·" + p.Group
}

// printByGroup renders status sectioned by project group instead of by
// attention bucket (`commandem status --by-group`). Groups appear in
// registry order (sorted by name) with their emoji; ungrouped projects
// trail in an "Ungrouped" section. Attention rows still get their
// one-line suggestion so the grouped view stays actionable.
func printByGroup(projects []project.Project, state *State) int {
	now := time.Now()
	attention, _, _, mutedAcked, mutedSnoozed := bucket(projects, state, now)
	attn := make(map[string]bool, len(attention))
	for _, p := range attention {
		attn[p.Name] = true
	}

	groups, _ := registry.LoadGroups()
	emoji := make(map[string]string, len(groups))
	order := make([]string, 0, len(groups))
	for _, g := range groups {
		emoji[g.Name] = g.Emoji
		order = append(order, g.Name)
	}

	byGroup := make(map[string][]project.Project)
	for _, p := range projects {
		byGroup[p.Group] = append(byGroup[p.Group], p)
	}

	printSection := func(name string, ps []project.Project) {
		if len(ps) == 0 {
			return
		}
		head := name
		if e := emoji[name]; e != "" {
			head = e + " " + name
		}
		fmt.Printf("%s (%d):\n", head, len(ps))
		for _, p := range ps {
			fmt.Printf("  %-28s  %s%s\n", p.Name, projectStateSummary(p), rules.Tags(p))
			if attn[p.Name] {
				fmt.Printf("  %-28s  -> %s\n", "", rules.Suggest(p))
			}
		}
		fmt.Println()
	}

	for _, name := range order {
		printSection(name, byGroup[name])
	}
	printSection("Ungrouped", byGroup[""])

	if mutedAcked > 0 || mutedSnoozed > 0 {
		var parts []string
		if mutedAcked > 0 {
			parts = append(parts, i18n.Plural(mutedAcked, "status.acked", mutedAcked))
		}
		if mutedSnoozed > 0 {
			parts = append(parts, i18n.Plural(mutedSnoozed, "status.snoozed", mutedSnoozed))
		}
		fmt.Println(i18n.T("status.muted", strings.Join(parts, ", ")))
	}
	return 0
}

// wrapSourcesJSON produces the commandem status --json envelope.
//
// Schema change (beacon-source retirement): the project list now
// rides under `sources.commandem` as the MERGED project array (the
// system-of-record view, augmentations folded in), replacing the old
// raw `sources.beacon` passthrough - that was the *only* place the
// project list appeared in --json, so it had to be replaced, not
// just dropped. `git`/`gh` map keys are retained unchanged for any
// consumer reading them (they're also already merged into each
// project). A consumer that parsed `sources.beacon` must move to
// `sources.commandem`.
func wrapSourcesJSON(
	projects []project.Project,
	gitData map[string]project.GitStatus,
	ghData map[string]project.GHStatus,
) ([]byte, error) {
	return wrapSourcesJSONWithFleet(projects, gitData, ghData, nil)
}

// wrapSourcesJSONWithFleet adds the fleet-attention items under an additive
// top-level "fleet_attention" key (omitted when empty), so a consumer reading
// "sources" is unaffected -- the frozen --json shape stays intact.
func wrapSourcesJSONWithFleet(
	projects []project.Project,
	gitData map[string]project.GitStatus,
	ghData map[string]project.GHStatus,
	fleetAttn []fleetAttnItem,
) ([]byte, error) {
	return wrapSourcesJSONWithFleetAndSummary(projects, gitData, ghData, fleetAttn, nil, nil)
}

// wrapStatusJSON adds the Go-owned bucket summary, plus the accounts-need-you
// projection (Mission 777 G7), only to `status --json`. Other established
// consumers of wrapSourcesJSON retain their frozen shape (accountsNeedYou is
// nil there, so the additive key is simply omitted).
func wrapStatusJSON(
	projects []project.Project,
	gitData map[string]project.GitStatus,
	ghData map[string]project.GHStatus,
	fleetAttn []fleetAttnItem,
	accountsNeedYou []accountsNeedYouItem,
	summary statusSummaryJSON,
) ([]byte, error) {
	return wrapSourcesJSONWithFleetAndSummary(projects, gitData, ghData, fleetAttn, accountsNeedYou, &summary)
}

func wrapStatusJSONWithAvailability(
	projects []project.Project, gitData map[string]project.GitStatus, ghData map[string]project.GHStatus,
	fleetAttn []fleetAttnItem, accountsNeedYou []accountsNeedYouItem, summary statusSummaryJSON,
	availability *contract.SourceAvailability,
) ([]byte, error) {
	return wrapSourcesJSONWithAvailability(projects, gitData, ghData, fleetAttn, accountsNeedYou, &summary, availability)
}

func wrapSourcesJSONWithFleetAndSummary(
	projects []project.Project,
	gitData map[string]project.GitStatus,
	ghData map[string]project.GHStatus,
	fleetAttn []fleetAttnItem,
	accountsNeedYou []accountsNeedYouItem,
	summary *statusSummaryJSON,
) ([]byte, error) {
	return wrapSourcesJSONWithAvailability(projects, gitData, ghData, fleetAttn, accountsNeedYou, summary, nil)
}

func wrapSourcesJSONWithAvailability(
	projects []project.Project, gitData map[string]project.GitStatus, ghData map[string]project.GHStatus,
	fleetAttn []fleetAttnItem, accountsNeedYou []accountsNeedYouItem, summary *statusSummaryJSON,
	availability *contract.SourceAvailability,
) ([]byte, error) {
	sources := map[string]any{}
	if len(projects) > 0 {
		sources["polaris"] = projects
	}
	if len(gitData) > 0 {
		sources["git"] = gitData
	}
	if len(ghData) > 0 {
		sources["gh"] = ghData
	}
	top := map[string]any{"sources": sources}
	if availability != nil {
		top["source_availability"] = availability
	}
	if summary != nil {
		top["summary"] = *summary
	}
	if len(fleetAttn) > 0 {
		top["fleet_attention"] = fleetAttn
	}
	if msg := runCapsProblem(); msg != "" {
		top["run_caps_error"] = msg // additive, omitted when healthy
	}
	// Additive top-level key (Mission 777 G7), omitted when empty -- the
	// frozen "sources" shape and every older consumer are unaffected.
	if len(accountsNeedYou) > 0 {
		top["accounts_need_you"] = accountsNeedYou
	}
	// Smart-group memberships, computed Go-side so every shell renders the
	// same sidebar sections (roadmap phase 148). Additive top-level key,
	// omitted when no rules are defined -- the frozen "sources" shape and
	// older consumers are unaffected.
	if sg := smartGroupMemberships(projects); len(sg) > 0 {
		top["smart_groups"] = sg
	}
	return json.MarshalIndent(top, "", "  ")
}

// smartGroupMembership is an alias onto internal/contract.SmartGroupMembership
// -- one rule + the projects that match it right now, relocated so the
// `commandem stream` snapshot event's additive "smart_groups" array has a
// checked-in schema (contract/schema/stream_snapshot.v1.json). See
// docs/design-api-contract.md.
type smartGroupMembership = contract.SmartGroupMembership

// smartGroupMemberships evaluates every configured smart group against the
// merged projects, using the SAME rules.Bucket/AttentionReason facts the
// attention view uses (factsFor). Returns nil when no rules are configured
// (the common case) so the status wire is unchanged for anyone not using them.
func smartGroupMemberships(projects []project.Project) []smartGroupMembership {
	cfg, err := smartgroup.Load()
	if err != nil || len(cfg.Rules) == 0 {
		return nil
	}
	out := make([]smartGroupMembership, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		m := smartGroupMembership{Name: r.Name, Expr: r.Expr, Matches: []string{}}
		for i := range projects {
			p := projects[i]
			if ok, _ := smartgroup.Eval(r.Expr, &p, factsFor(p)); ok {
				m.Matches = append(m.Matches, p.Name)
			}
		}
		out = append(out, m)
	}
	return out
}

// gitTag returns a compact " [main +2 -1 dirty]" suffix if the
// project has noteworthy git state, otherwise an empty string.
// ghTag returns a compact " [PR: 1 mine, 2 review]" suffix when the
// project has noteworthy GitHub state, otherwise empty. ReviewRequested
// is highlighted first because it's the strongest "act now" signal.
// claudeTag returns a compact " {claude: 3 sessions, 5m ago}" suffix
// when the project has Claude session history, otherwise empty. The
// recency hint is the strongest signal ("did I leave a session
// mid-task here?"), so it leads.
// agentTag surfaces a phase-15b agent task. A "planned" task is the
// loud one - it's waiting on the user's `commandem approve` - so it
// leads; executed/failed are quieter post-states.
// compactSince renders a duration as a short human string: 45s, 12m,
// 3h, 2d. Coarse on purpose - status is a glance, not a stopwatch.
// attentionDecayHours returns the configured attention decay threshold
// in hours. Default is 24. A value of 0 means disabled.
func attentionDecayHours() int {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return 24
	}
	if prefs.AttentionDecayHours < 0 {
		return 0
	}
	if prefs.AttentionDecayHours == 0 {
		return 24 // default
	}
	return prefs.AttentionDecayHours
}

// applyAttentionDecay brings the persisted attention-tracking state
// current for the given projects: it records when a project enters the
// attention bucket, resets the timer when its state changes, and
// auto-snoozes a project that has sat in attention past the decay window.
// It MUTATES state and returns whether anything changed. Shared by the
// display path (bucket, so an auto-snooze applies before this tick's
// muting) and the locked persist path (persistAttentionDecay), so the two
// always agree on the decay rules.
func applyAttentionDecay(state *State, projects []project.Project, now time.Time, decayHours int) bool {
	// State loaded from disk normally owns all three maps. Keep this shared
	// display boundary safe for a deliberately empty fallback state too: a
	// read failure must degrade status output, never turn it into a nil-map
	// panic while recording the first attention timestamp.
	if state.Acked == nil {
		state.Acked = map[string]AckEntry{}
	}
	if state.Snoozed == nil {
		state.Snoozed = map[string]SnoozeEntry{}
	}
	if state.AttentionTimestamps == nil {
		state.AttentionTimestamps = map[string]AttentionEntry{}
	}
	changed := false
	for _, p := range projects {
		if muted, _ := isMuted(p, state, now); muted {
			if _, tracked := state.AttentionTimestamps[p.Name]; tracked {
				delete(state.AttentionTimestamps, p.Name)
				changed = true
			}
			continue
		}
		p = applyCheckAcks(p, state, now)
		if rules.Bucket(p) != rules.BucketAttention {
			// Left attention; clear its timestamp.
			if _, tracked := state.AttentionTimestamps[p.Name]; tracked {
				delete(state.AttentionTimestamps, p.Name)
				changed = true
			}
			continue
		}
		hash := rules.Hash(p)
		entry, tracked := state.AttentionTimestamps[p.Name]
		switch {
		case !tracked, entry.Hash != hash:
			// First entry, or state changed while in attention: (re)start the timer.
			state.AttentionTimestamps[p.Name] = AttentionEntry{EnteredAt: now, Hash: hash}
			changed = true
		case decayHours > 0 && now.Sub(entry.EnteredAt) > time.Duration(decayHours)*time.Hour:
			// Stale attention: auto-snooze for 24h.
			state.Snoozed[p.Name] = SnoozeEntry{
				Until:  now.Add(24 * time.Hour),
				Reason: "stale attention (auto-snoozed)",
			}
			delete(state.AttentionTimestamps, p.Name)
			changed = true
		}
	}
	return changed
}

// persistAttentionDecay applies the decay to the on-disk state through
// mutateState -- so the lock, schema-version ceiling, and
// corrupt-blocks-write protections all apply, and the re-load under the
// lock means a concurrent `commandem ack` is never clobbered. Callers MUST
// only invoke this when their state loaded cleanly; otherwise a corrupt
// or fallback-empty state would be written over the real file (the F1
// data-loss path that a direct saveState here used to cause).
func persistAttentionDecay(projects []project.Project, now time.Time) error {
	return mutateState(func(s *State) error {
		if !applyAttentionDecay(s, projects, now, attentionDecayHours()) {
			return errStateNoChange
		}
		return nil
	})
}

// bucket sorts projects into attention/active/idle for display. It
// applies the decay to its (display) copy of state so an auto-snooze
// shows as muted this tick, but it does NOT persist -- that is the
// caller's job via persistAttentionDecay, gated on a clean state load.
func bucket(projects []project.Project, state *State, now time.Time) (
	attention, active, quiet []project.Project, mutedAcked, mutedSnoozed int,
) {
	return bucketWithDecay(projects, state, now, attentionDecayHours())
}

func bucketWithDecay(projects []project.Project, state *State, now time.Time, decayHours int) (
	attention, active, quiet []project.Project, mutedAcked, mutedSnoozed int,
) {
	applyAttentionDecay(state, projects, now, decayHours)

	for _, p := range projects {
		if muted, reason := isMuted(p, state, now); muted {
			switch reason {
			case "acked":
				mutedAcked++
			case "snoozed":
				mutedSnoozed++
			}
			continue
		}
		p = applyCheckAcks(p, state, now)
		switch rules.Bucket(p) {
		case "attention":
			attention = append(attention, p)
		case "active":
			active = append(active, p)
		default:
			quiet = append(quiet, p)
		}
	}
	// Rank the attention bucket most-urgent-first, so "which of my N projects
	// needs me?" reads top-down instead of in registry order. Stable + by name
	// within a tier, so equal-urgency rows don't shuffle between ticks.
	sort.SliceStable(attention, func(i, j int) bool {
		ui, uj := rules.Urgency(attention[i]), rules.Urgency(attention[j])
		if ui != uj {
			return ui > uj
		}
		return attention[i].Name < attention[j].Name
	})
	return
}

func projectStateSummary(p project.Project) string {
	if p.IsPeriodic {
		if p.CheckOK == nil {
			return "(no check yet)"
		}
		if *p.CheckOK {
			return fmt.Sprintf("OK (%d checks)", len(p.CheckResults))
		}
		var failNames []string
		for _, c := range p.CheckResults {
			if !c.OK {
				failNames = append(failNames, c.Name)
			}
		}
		return fmt.Sprintf("FAILING %d/%d: %s",
			len(failNames), len(p.CheckResults), strings.Join(failNames, ", "))
	}
	if p.Error != "" {
		return fmt.Sprintf("ERROR: %s", p.Error)
	}
	if p.RunningPID != nil {
		tag := fmt.Sprintf("running pid=%d", *p.RunningPID)
		if p.ProgressTotal != nil && *p.ProgressTotal > 0 && p.ProgressDone != nil {
			tag += fmt.Sprintf("  %d/%d", *p.ProgressDone, *p.ProgressTotal)
		}
		if p.RunningElapsed != "" {
			tag += fmt.Sprintf("  elapsed=%s", p.RunningElapsed)
		}
		return tag
	}
	if p.LastCompletion != "" {
		return fmt.Sprintf("finished: %s", p.LastCompletion)
	}
	return "idle"
}

// ----- stream -------------------------------------------------------

// cmdStream emits a long-lived NDJSON stream over stdout, suitable for
// always-on consumers (menubar shells, watch loops, jq pipelines).
// The wire format (schema version, envelope, typed events) lives in
// internal/stream so a future per-source `change` delta or any other
// event lands in one place and a SchemaVersion bump is one-line.
//
// Polls snapshot.Fetch at --interval (default 3s) and diffs the attention
// set between ticks. SIGINT/SIGTERM exit cleanly with status 0.
func cmdStream(cmd *cobra.Command, _ []string) int {
	intervalStr, _ := cmd.Flags().GetString("interval")
	listen, _ := cmd.Flags().GetString("listen")
	includeMonitor, _ := cmd.Flags().GetBool("monitor")
	includeWorkbenches, _ := cmd.Flags().GetBool("include-workbenches")
	deployAlerts, _ := cmd.Flags().GetBool("deploy-alerts")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}
	if interval < 250*time.Millisecond {
		fmt.Fprintln(os.Stderr,
			"commandem: --interval below 250ms is too aggressive for the source fan-out; clamping to 250ms.")
		interval = 250 * time.Millisecond
	}

	// The stream is long-lived, so it (and only it) fills the on-device NL
	// summary cache for the sidebar's last-action line in the background. A
	// one-shot `status` never opts in -> it stays fast + spends no model call.
	lastaction.EnableBackground()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Parent-PID watchdog. The menubar / desktop window spawn this
	// subprocess and expect to terminate it on exit; in practice the
	// GUI gets killed abruptly (crash, kill -9, OS sleep) often
	// enough that orphan `commandem stream` instances accumulate. Poll
	// every 2 s for the original parent's exit (getppid() != ppid0
	// means we were reparented to launchd or init); when that
	// happens, cancel and exit. Cheap: one syscall per tick.
	ppid0 := os.Getppid()
	if ppid0 > 1 {
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if os.Getppid() != ppid0 {
						fmt.Fprintln(os.Stderr,
							"commandem: parent process exited; self-terminating.")
						cancel()
						return
					}
				}
			}
		}()
	}

	// Binary-swap watchdog (roadmap Mission m-95821360). The menubar/
	// desktop window keeps this subprocess alive across a `make
	// install-native` (or any `go install`/`go build -o`) that replaces
	// the installed binary at the SAME path while this process keeps
	// running. Without this, the OLD code keeps serving the stream --
	// including rewriting the shared snapshot cache -- so even a freshly
	// invoked `commandem status` (new binary, cache-first) renders stale
	// attention state until someone kills this process by hand (observed
	// 2026-10-20: a research-fixture project stayed in attention for
	// over an hour of wall time after the fix had already shipped and
	// reinstalled). Detect it and exit cleanly (status 0) so the
	// long-lived consumer's reconnect picks up the new binary.
	// COMMANDEM_STREAM_NO_BINARY_WATCH=1 (or the generic
	// COMMANDEM_NO_BINARY_WATCH=1 every long-lived verb now honors) opts
	// out entirely; COMMANDEM_STREAM_BINARY_WATCH_INTERVAL (or the generic
	// COMMANDEM_BINARY_WATCH_INTERVAL) overrides the re-stat cadence (Go
	// duration, e.g. "500ms") -- mainly for a hermetic e2e check that can't
	// wait out the real-world default; production has no reason to set it.
	// Shared with daemon/web/node/notify via binarywatch.go; stream has no
	// HTTP server to grant extra shutdown grace to, so it passes no
	// swapped flag.
	startBinaryWatch(ctx, cancel, "stream", "COMMANDEM_STREAM_NO_BINARY_WATCH", "COMMANDEM_STREAM_BINARY_WATCH_INTERVAL", nil)

	if listen == "" {
		_ = streamConnOptionsAlerts(ctx, os.Stdout, interval, includeMonitor, includeWorkbenches, deployAlerts)
		return 0
	}

	if !stream.IsLoopback(listen) {
		fmt.Fprintf(os.Stderr,
			"commandem: warning: --listen %s is not loopback - this exposes the "+
				"stream to the network. The intended model is a loopback bind + "+
				"your own SSH tunnel, not commandem listening publicly.\n", listen)
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot listen on %s: %v\n", listen, err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "commandem: streaming on %s (Ctrl-C to stop)\n", ln.Addr())
	go func() { <-ctx.Done(); _ = ln.Close() }()
	for {
		conn, aerr := ln.Accept()
		if aerr != nil {
			if ctx.Err() != nil {
				return 0
			}
			// A persistent Accept failure (fd exhaustion / EMFILE) would
			// otherwise spin this loop at 100% CPU. Back off briefly and
			// surface it instead of silently hot-looping.
			fmt.Fprintf(os.Stderr, "commandem: stream accept error: %v (retrying)\n", aerr)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			// Write through a deadline-setting wrapper: a peer that holds
			// the conn open but stops reading (e.g. the far end of an SSH
			// tunnel sleeps) would otherwise fill the kernel send buffer
			// and block the write forever -- pinning this goroutine, its
			// watcher, and the fd until restart. A write timeout instead
			// ends streamConn, firing the defers (c.Close + watcher.Close).
			_ = streamConnOptionsAlerts(ctx, &deadlineConnWriter{c: c, timeout: 30 * time.Second}, interval, includeMonitor, includeWorkbenches, deployAlerts)
		}(conn)
	}
}

// deadlineConnWriter sets a write deadline before each write to the
// underlying conn (see the --listen accept loop for why).
type deadlineConnWriter struct {
	c       net.Conn
	timeout time.Duration
}

func (d *deadlineConnWriter) Write(p []byte) (int, error) {
	_ = d.c.SetWriteDeadline(time.Now().Add(d.timeout))
	return d.c.Write(p)
}

// streamConn writes the NDJSON protocol (hello, snapshot, then a
// snapshot + attention deltas every interval) to w until ctx is done
// or a write fails. A dropped client ends that connection's loop
// instead of spinning. Shared by the stdout and --listen paths. The
// protocol/encoder lives in internal/stream; this function owns only
// the commandem-internal polling glue (snapshot.Fetch, ack/snooze state,
// attention diffing).
//
// Filesystem watching: after the initial snapshot, a watcher monitors
// .git/index mtimes for all project working dirs. When a git change
// is detected, the cache is invalidated and an immediate fetch is
// triggered (bypassing the poll interval). This means git commits,
// checkouts, and index updates surface within ~1s instead of waiting
// for the next poll tick.
func streamConn(ctx context.Context, w io.Writer, interval time.Duration) error {
	return streamConnOptions(ctx, w, interval, false)
}

func streamConnOptions(ctx context.Context, w io.Writer, interval time.Duration, includeMonitor bool) error {
	return streamConnOptionsFull(ctx, w, interval, includeMonitor, false)
}

// streamConnOptionsFull is streamConnOptions plus includeWorkbenches (agent-
// workbench lanes excluded by default, like every other default listing --
// Mission 800, 2026-10-14). Split out rather than adding a parameter to
// streamConnOptions so the pre-existing stale-first-paint tests
// (stream_stale_test.go) keep compiling against the signature they pin.
func streamConnOptionsFull(ctx context.Context, w io.Writer, interval time.Duration, includeMonitor, includeWorkbenches bool) error {
	return streamConnOptionsAlerts(ctx, w, interval, includeMonitor, includeWorkbenches, false)
}

// streamConnOptionsAlerts is streamConnOptionsFull plus deployAlerts: only the
// app's connection (`--deploy-alerts`) takes the persisted desktop claim on
// failed-deploy receipts. A plain stream (`stream | jq`) must not, or it would
// steal the alert the app is there to show.
func streamConnOptionsAlerts(ctx context.Context, w io.Writer, interval time.Duration, includeMonitor, includeWorkbenches, deployAlerts bool) error {
	opts := snapshot.Options{IncludeWorkbenches: includeWorkbenches}
	enc := stream.NewEncoder(w)
	enc.Hello()

	state, serr := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	// Stale-first-paint (2026-10-13 cold-start fix; see CLAUDE.md's "How
	// commandem status works" and the matching roadmap Mission): a cold
	// connect's real fetch below can take 15-30+s on a large registry
	// (measured: 334 projects, gh + git fan-out plus a per-workbench git
	// pass). Without this, a long-lived consumer (the menubar sidebar)
	// sits blank the whole time. If a snapshot was persisted by a prior
	// fetch (any age -- cache.ReadLast has no TTL floor), emit it FIRST,
	// honestly marked stale via the additive stale/as_of fields, so the
	// consumer has something to render within milliseconds.
	//
	// This emission is NEVER the attention-diff baseline. st.attention
	// below is seeded from the first FRESH snapshot exactly as before this
	// change existed (the pre-existing contract: the very first snapshot
	// of a connection sets the baseline silently, firing no enter/leave) --
	// so a project whose attention bucket only differs because the
	// persisted data is old can never fire a spurious attention_enter or
	// attention_leave. The mute check below reads ack/snooze state at the
	// REAL current time (not the stale snapshot's as_of): that state is
	// live, only the project data is old.
	if staleProjects, asOf, ok := snapshot.LastPersistedWithOptions(opts); ok {
		staleBytes := marshalProjectsWithBucket(staleProjects, state, time.Now())
		enc.SnapshotStale(json.RawMessage(staleBytes), asOf)
		if err := enc.Err(); err != nil {
			return err
		}
	}

	// Initial (fresh) snapshot: cache-first is fine here (fast first byte
	// on connect when the 5s cache happens to be warm); subsequent ticks
	// fetch fresh via streamTick.
	snap, err := snapshot.FetchWithOptions(ctx, opts)
	if err != nil {
		enc.Error(err.Error())
		return enc.Err()
	}
	now := time.Now()
	var st streamState
	initBytes := marshalProjectsWithBucket(snap.Projects, state, now)
	st.snapSig = snapshotSourceSig(initBytes, snap.Offline, snap.SourceAvailability)
	enc.SnapshotWithAvailability(json.RawMessage(initBytes), snap.Offline, nil, nil, snap.SourceAvailability)
	st.snapAt = now
	if err := enc.Err(); err != nil {
		return err
	}
	if serr != nil {
		// Preserve the hello -> snapshot protocol order, then explain that a
		// broken state file disabled acknowledgement/snooze filtering.
		enc.Error(fmt.Sprintf("state load failed; acks/snoozes disabled until fixed: %v", serr))
	}
	if snap.SourceAvailability == nil {
		st.attention = attentionSet(snap.Projects, state, now)
	} else {
		st.awaitingProjectBaseline = true
	}
	st.apprSig = emitApprovals(enc, "") // initial inbox snapshot
	if deployAlerts {
		st.deploys = &deployalert.Poller{Channel: deployalert.ChannelDesktop}
		emitDeployFailures(enc, st.deploys) // creates the cursor, or catches up a failure from while we were down
	}
	if includeMonitor {
		monitorSnapshot := gatherObserve(ctx, time.Now(), defaultObserveCollectors(50))
		enc.MonitorSnapshot(monitorSnapshot.Generation, monitorSnapshot)
		st.monitorSnapshot = &monitorSnapshot
		st.monitorAt = time.Now()
	}

	// Start filesystem watcher on all project .git/index files. When
	// any mtime changes, invalidate the cache and signal watchCh so
	// the select loop does an immediate fetch instead of waiting for
	// the next ticker.
	workingDirs := make([]string, 0, len(snap.Projects))
	for _, p := range snap.Projects {
		workingDirs = append(workingDirs, p.WorkingDir)
	}
	watchCh := make(chan struct{}, 1) // buffered: at most one pending signal
	watcher := watch.StartWatcher(ctx, workingDirs, time.Second, func() {
		cache.Invalidate()
		log.Debugf("watch: git change detected, cache invalidated")
		// Non-blocking send: if a signal is already pending, skip.
		select {
		case watchCh <- struct{}{}:
		default:
		}
	})
	defer watcher.Close()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-watchCh:
			// Filesystem change detected -- fetch immediately.
			st, err = streamTickOptionsFull(ctx, enc, st, includeMonitor, includeWorkbenches)
			if err != nil {
				return err
			}
			// Reset the ticker so the next poll is a full interval from
			// now (avoids a redundant fetch if the ticker fires soon
			// after the watch-triggered one).
			ticker.Reset(interval)
		case <-ticker.C:
			st, err = streamTickOptionsFull(ctx, enc, st, includeMonitor, includeWorkbenches)
			if err != nil {
				return err
			}
		}
	}
}

// snapshotKeepalive is the longest the stream goes without emitting a
// `snapshot` across unchanged (idle) ticks. Well under the menubar
// watchdog's 20s silence threshold (PolarisStream.staleThreshold), so
// dedup'd idle ticks never trip a spurious reconnect.
const snapshotKeepalive = 15 * time.Second

// streamState is the per-connection state threaded between ticks: the
// last attention set and the approvals/snapshot dedup signatures plus
// the time of the last snapshot emit (for the keepalive floor).
type streamState struct {
	awaitingProjectBaseline bool // an interrupted initial fetch cannot seed attention
	attention               map[string]struct{}
	apprSig                 string
	snapSig                 string
	snapAt                  time.Time
	fleetItems              []fleetAttnItem // cached fleet/surface attention (throttled pull)
	fleetSig                string
	fleetAt                 time.Time
	reviewTotal             int // cached reviewQueueTotal (throttled pull, see reviewPullInterval)
	reviewAt                time.Time
	monitorSnapshot         *observeSnapshot
	monitorAt               time.Time
	deploys                 *deployalert.Poller // new failed deploy receipts (desktop channel, persisted claims)
}

// reviewPullInterval throttles the stream's review-queue recomputation the
// same way fleetPullInterval throttles the fleet-node pull: reviewQueueTotal
// walks the local agent-run store (and, through gatherInbox's
// inboxRemoteRuns, the same bounded fleet pull fleetAttention already
// makes), so re-deriving it every tick at a sub-second --interval would be
// wasted, duplicate work. A decoupled constant (not a reuse of
// fleetPullInterval) on purpose: the two pulls cost different things and
// have no reason to share a cadence beyond happening to need the same
// "don't do this every tick" discipline today.
const reviewPullInterval = 20 * time.Second

// fleetPullInterval throttles the stream's fleet-node network pull: the tick
// already blocks on snapshot.FetchFresh, so refreshing fleet attention at most
// this often keeps a fast stream cadence from hammering registered nodes. A
// no-op when no fleet nodes are registered (the common case costs nothing).
const fleetPullInterval = 20 * time.Second

// fetchedAtRE matches the per-fetch `fetched_at` timestamp the git/gh
// sources stamp on every fetch. It's fetch metadata, not project state,
// and (since the stream now fetches fresh per tick) it changes every
// tick -- including it in the dedup signature would defeat the dedup.
var fetchedAtRE = regexp.MustCompile(`"fetched_at":"[^"]*"`)

// snapshotSig is the dedup signature for a snapshot: the marshaled
// projects with the volatile fetched_at timestamps normalized out, plus
// the offline flag. The wire still carries the real fetched_at; only the
// signature ignores it so an unchanged project doesn't churn the stream.
// projectWithBucket is an alias onto internal/contract.StreamProject, the
// canonical Go type the `commandem stream` `snapshot` event's per-project
// schema (contract/schema/stream_snapshot.v1.json) is reflected from -- see
// docs/design-api-contract.md. Aliased (not redefined) so every existing
// reference compiles unchanged and the stream's JSON output is
// byte-identical; see contract.StreamProject's doc comment for field
// meanings (the merged project fields plus the attention `bucket`
// (rules.Bucket) computed Go-side, Suggest/SuggestionText/Action, Urgency,
// SmartGroups, Stalled).
type projectWithBucket = contract.StreamProject

// marshalProjectsWithBucket marshals the snapshot project list with each
// project's attention bucket attached. Used by both the initial stream
// snapshot and every change tick so the wire bytes (and the dedup
// signature derived from them) carry the bucket consistently.
func marshalProjectsWithBucket(projects []project.Project, state *State, now time.Time) []byte {
	// Smart-group filters load once per marshal (a small dir read); a
	// failure just means no smart sections this tick, never an error.
	filters := map[string]string{}
	if groups, err := registry.LoadGroups(); err == nil {
		for _, g := range groups {
			if strings.TrimSpace(g.Filter) != "" {
				filters[g.Name] = g.Filter
			}
		}
	}
	wrapped := make([]projectWithBucket, len(projects))
	for i, p := range projects {
		// Per-check acknowledge (commandem ack --check): stamp any
		// currently-failing check covered by a valid ack before computing
		// the bucket, so a known/triaged failure doesn't block attention
		// while a different failing check still would. Additive fields
		// (project.CheckResult.Acknowledged, p.AcknowledgedChecks/Count)
		// ride the wire via the embedded project.Project below.
		p = applyCheckAcks(p, state, now)
		b := rules.Bucket(p)
		// Acknowledgement and snooze state governs every attention surface,
		// including the snapshot field consumed by Home and the sidebar. The
		// delta stream already applied this state, but the raw bucket did not;
		// that split made Dismiss persist successfully while its card remained.
		// Only suppress attention: an active project stays active even while an
		// older attention episode is snoozed.
		if b == rules.BucketAttention {
			if muted, _ := isMuted(p, state, now); muted {
				b = rules.BucketQuiet
			}
		}
		wb := projectWithBucket{Project: p, Bucket: b, Stalled: rules.Stalled(p)}
		if len(filters) > 0 {
			sg := rules.SmartGroupsFor(p, filters)
			sort.Strings(sg)
			wb.SmartGroups = sg
		}
		if b == rules.BucketAttention {
			wb.Suggest = rules.Suggest(p)
			wb.SuggestionText = wb.Suggest
			if action := rules.SuggestAction(p); action.Kind != rules.SuggestActionNone {
				wb.Action = &action
			}
			wb.Urgency = rules.Urgency(p)
		}
		wrapped[i] = wb
	}
	b, _ := json.Marshal(wrapped)
	return b
}

func snapshotSig(projBytes []byte, offline bool) string {
	sig := string(fetchedAtRE.ReplaceAll(projBytes, []byte(`"fetched_at":""`)))
	if offline {
		return sig + "\x00offline"
	}
	return sig
}

// Include observed availability so recovery emits even with identical rows.
// nil preserves the legacy signature and means not reported.
func snapshotSourceSig(projBytes []byte, offline bool, availability *contract.SourceAvailability) string {
	sig := snapshotSig(projBytes, offline)
	if availability == nil {
		return sig
	}
	report, _ := json.Marshal(availability)
	return sig + "\x00source_availability:" + string(report)
}

// shouldEmitSnapshot is the per-tick dedup decision: emit when the
// snapshot changed, or when the keepalive floor has elapsed since the
// last emit (so an idle stream still sends a line inside the watchdog
// window). Pure for testability.
func shouldEmitSnapshot(sig string, st streamState, now time.Time) bool {
	return sig != st.snapSig || now.Sub(st.snapAt) >= snapshotKeepalive
}

// streamTick does one fetch-snapshot-and-emit cycle for streamConn. It
// fetches FRESH (no cache read) so the stream reflects real source state
// at its --interval, and emits a `snapshot` only when the projects
// changed or the keepalive floor elapsed -- an idle stream stops
// re-sending an identical snapshot the menubar would decode + re-render
// for nothing. Returns the updated state, or a non-nil error if the
// encoder's writer failed (dropped client).
func streamTick(ctx context.Context, enc *stream.Encoder, st streamState) (streamState, error) {
	return streamTickOptions(ctx, enc, st, false)
}

const monitorStreamInterval = 30 * time.Second

func streamTickOptions(ctx context.Context, enc *stream.Encoder, st streamState, includeMonitor bool) (streamState, error) {
	return streamTickOptionsFull(ctx, enc, st, includeMonitor, false)
}

// streamTickOptionsFull is streamTickOptions plus includeWorkbenches, split
// out for the same reason as streamConnOptionsFull (keep the pinned
// 4-arg signature compiling for existing callers/tests).
func streamTickOptionsFull(ctx context.Context, enc *stream.Encoder, st streamState, includeMonitor, includeWorkbenches bool) (streamState, error) {
	kickInstructionPoll()
	next, ferr := snapshot.FetchFreshWithOptions(ctx, snapshot.Options{IncludeWorkbenches: includeWorkbenches})
	if ferr != nil {
		if ctx.Err() != nil {
			return st, nil
		}
		enc.Error(ferr.Error())
		if err := enc.Err(); err != nil {
			return st, err
		}
		return st, nil
	}
	state, _ := loadState()
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	// Marshal projects once; reuse the bytes for the dedup signature AND
	// the wire (RawMessage) so a change tick doesn't double-marshal.
	// Throttled fleet/surface-attention pull, folded into the snapshot so live
	// consumers mirror `commandem status`'s cross-surface attention. Refreshed
	// at most every fleetPullInterval; its signature joins the snapshot dedup so
	// a fleet change re-emits, but an unchanged fleet stays silent.
	if st.fleetAt.IsZero() || time.Since(st.fleetAt) >= fleetPullInterval {
		st.fleetItems = fleetAttention()
		fb, _ := json.Marshal(st.fleetItems)
		st.fleetSig = string(fb)
		st.fleetAt = time.Now()
	}
	// Throttled review-queue total (see reviewQueueTotal/reviewPullInterval):
	// the SAME canonical "actionable review queue" count `commandem inbox
	// --json`'s total reports, so a live consumer (the menubar sidebar, a
	// future badge) can match `commandem inbox` without its own subprocess
	// call or re-derivation.
	if st.reviewAt.IsZero() || time.Since(st.reviewAt) >= reviewPullInterval {
		st.reviewTotal = reviewQueueTotal(ctx)
		st.reviewAt = time.Now()
	}
	now := time.Now()
	projBytes := marshalProjectsWithBucket(next.Projects, state, now)
	// Smart-group memberships ride the snapshot so the live menubar renders
	// the SAME sidebar sections as `commandem status --json`. Computed each
	// change tick from the projects already in hand; its bytes join the dedup
	// signature so a membership change re-emits but an unchanged set stays
	// silent. Recomputed inexpensively (config load + string eval); nil when
	// no rules are configured, so the wire is unchanged in the common case.
	sgItems := smartGroupMemberships(next.Projects)
	sgBytes, _ := json.Marshal(sgItems)
	sgSig := string(sgBytes)
	reviewSig := strconv.Itoa(st.reviewTotal)
	if sig := snapshotSourceSig(projBytes, next.Offline, next.SourceAvailability) + "|" + st.fleetSig + "|" + sgSig + "|" + reviewSig; shouldEmitSnapshot(sig, st, now) {
		var fleet any
		if len(st.fleetItems) > 0 {
			fleet = st.fleetItems
		}
		var groups any
		if len(sgItems) > 0 {
			groups = sgItems
		}
		enc.SnapshotWithReviewAndAvailability(json.RawMessage(projBytes), next.Offline, fleet, groups, st.reviewTotal, next.SourceAvailability)
		st.snapSig = sig
		st.snapAt = now
	}
	// Observed interruption is not a project attention transition. Preserve
	// the established baseline, or seed silently after an interrupted start.
	if next.SourceAvailability == nil {
		cur := attentionSet(next.Projects, state, now)
		if !st.awaitingProjectBaseline {
			enters, leaves := stream.Diff(st.attention, cur)
			for _, name := range enters {
				enc.AttentionEnter(name)
			}
			for _, name := range leaves {
				enc.AttentionLeave(name)
			}
		}
		st.attention = cur
		st.awaitingProjectBaseline = false
	}
	st.apprSig = emitApprovals(enc, st.apprSig)
	if st.deploys != nil {
		emitDeployFailures(enc, st.deploys)
	}
	if includeMonitor && (st.monitorSnapshot == nil || time.Since(st.monitorAt) >= monitorStreamInterval) {
		nextMonitor := gatherObserve(ctx, time.Now(), defaultObserveCollectors(50))
		if st.monitorSnapshot == nil {
			enc.MonitorSnapshot(nextMonitor.Generation, nextMonitor)
		} else {
			delta := diffObserve(*st.monitorSnapshot, nextMonitor)
			enc.MonitorDelta(delta)
		}
		st.monitorSnapshot = &nextMonitor
		st.monitorAt = time.Now()
	}
	if err := enc.Err(); err != nil {
		return st, err
	}
	return st, nil
}

// emitDeployFailures emits one `deploy_failed` event per failed receipt this
// channel has not announced. Claims are persisted (deploy_alerts.json) and
// shared with `notify`/`daemon --notify`, so the app and a notify daemon raise
// ONE desktop alert and a binary swap neither loses nor repeats one.
func emitDeployFailures(enc *stream.Encoder, tr *deployalert.Poller) {
	for _, r := range tr.Next(time.Now()) {
		enc.DeployFailed(r.Project, r.Version, r.Environment, r.Forced, r.TS)
	}
}

// emitApprovals emits the `approvals` event iff the pending set changed
// since lastSig (the JSON of the prior list), returning the new
// signature. Any add/remove/preview change re-emits; an unchanged set
// stays silent so the wire isn't chatty.
func emitApprovals(enc *stream.Encoder, lastSig string) string {
	items, err := approvals.List()
	if err != nil {
		return lastSig
	}
	b, _ := json.Marshal(items)
	sig := string(b)
	if sig == lastSig {
		return lastSig
	}
	if items == nil {
		items = []approvals.Entry{} // emit [] rather than null
	}
	enc.Approvals(items)
	return sig
}
