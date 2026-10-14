package ownereye

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// NotificationEvent is one thing that showed up as a notification-shaped
// signal the owner would see: a board post, an inbox item needing review,
// or a failing activity event. Built by the caller from real local state
// (board.Store.List, the inbox gather path, activity.Gather) -- this
// package only scores events it is handed, it never reads a file itself.
type NotificationEvent struct {
	// Source is the data origin: "board", "inbox", or "activity".
	Source string
	// Kind is the source's own kind vocabulary (board: note/status/handoff;
	// inbox: approval/plan/blocked/killed/review/run/conflict; activity:
	// e.g. check_fail/run_fail/deploy_fail -- only the FAILING/actionable
	// activity events are notification-shaped; a successful commit is not).
	Kind    string
	Project string
	Title   string
	At      time.Time
}

// kindKey is the policy table key: "<source>:<kind>".
func (e NotificationEvent) kindKey() string { return e.Source + ":" + e.Kind }

// dedupKey collapses REPEATS of the same notification: identical
// source+kind+project, and a title prefix long enough to catch a literal
// duplicate (the same killed run surfaced twice) without collapsing two
// genuinely different events that happen to share a kind. Collapsing is
// deliberately conservative: it rescues a duplicate-fired alert, not a kind
// that is simply high-volume (40 distinct killed runs stay 40 after this).
func dedupKey(e NotificationEvent) string {
	title := e.Title
	if r := []rune(title); len(r) > 40 {
		title = string(r[:40])
	}
	return e.Source + "|" + e.Kind + "|" + e.Project + "|" + title
}

// KindPolicy is one notification kind's budget and the concrete action
// that resolves it. Max24h/Max7d <= 0 means "no budget enforced for this
// window" (not used by DefaultPolicies, but available to a caller that
// wants to silence one window).
type KindPolicy struct {
	Action string
	Max24h int
	Max7d  int
}

// DefaultPolicies is commandem's own opinionated budget: a closed
// vocabulary of every notification kind board/inbox/activity can produce,
// each with a concrete action and a volume ceiling. A kind that shows up in
// real data but is NOT in this table is itself a hard failure (see
// ScoreNotificationBudget) -- "every notification kind maps to a concrete
// action" is enforced structurally, not by convention.
func DefaultPolicies() map[string]KindPolicy {
	return map[string]KindPolicy{
		"board:note":    {Action: "commandem board <project>; reply or let it age out of the thread", Max24h: 20, Max7d: 80},
		"board:status":  {Action: "commandem board <project> --mark-read; move routine status chatter off the board (CLAUDE.md already scopes `tell` to the project it's about -- apply the same discipline to status posts)", Max24h: 10, Max7d: 40},
		"board:handoff": {Action: "commandem board <project>; accept or decline the handoff", Max24h: 10, Max7d: 40},

		"inbox:approval": {Action: "commandem approve --all | approve-tool", Max24h: 10, Max7d: 30},
		"inbox:plan":     {Action: "commandem approve <pattern>", Max24h: 10, Max7d: 30},
		"inbox:blocked":  {Action: "commandem queue; review the blocked run", Max24h: 5, Max7d: 15},
		"inbox:killed":   {Action: "commandem queue --receipts; land or `workbench rm` the worktree", Max24h: 5, Max7d: 15},
		"inbox:review":   {Action: "commandem pr --view", Max24h: 10, Max7d: 30},
		"inbox:run":      {Action: "commandem queue --receipts", Max24h: 15, Max7d: 50},
		"inbox:conflict": {Action: "commandem roadmap --sync", Max24h: 5, Max7d: 15},

		"activity:check_fail":  {Action: "commandem health; fix the failing check", Max24h: 5, Max7d: 15},
		"activity:run_fail":    {Action: "commandem queue --receipts; inspect the failed run's receipt", Max24h: 5, Max7d: 15},
		"activity:deploy_fail": {Action: "commandem deploy --history; investigate the failed deploy", Max24h: 3, Max7d: 10},
	}
}

// ScoreNotificationBudget computes, per notification kind, the raw and
// repeat-collapsed volume over the last 24h and 7d (relative to now), and
// compares the collapsed volume against policies' budget. A kind absent
// from policies is a hard failure regardless of volume (no action = no
// resolution path for the owner); nil policies defaults to
// DefaultPolicies().
func ScoreNotificationBudget(events []NotificationEvent, now time.Time, policies map[string]KindPolicy) Check {
	if policies == nil {
		policies = DefaultPolicies()
	}

	type agg struct {
		raw24, raw7             int
		collapsed24, collapsed7 map[string]bool
	}
	byKind := map[string]*agg{}
	for _, e := range events {
		key := e.kindKey()
		a := byKind[key]
		if a == nil {
			a = &agg{collapsed24: map[string]bool{}, collapsed7: map[string]bool{}}
			byKind[key] = a
		}
		age := now.Sub(e.At)
		if age < 0 {
			age = 0 // a future timestamp is a clock-skew sentinel, not this check's job (see RenderSentinels)
		}
		dk := dedupKey(e)
		if age <= 24*time.Hour {
			a.raw24++
			a.collapsed24[dk] = true
		}
		if age <= 7*24*time.Hour {
			a.raw7++
			a.collapsed7[dk] = true
		}
	}

	kinds := make([]string, 0, len(byKind))
	for k := range byKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)

	var findings []Finding
	for _, k := range kinds {
		a := byKind[k]
		c24, c7 := len(a.collapsed24), len(a.collapsed7)
		evidence := map[string]any{
			"raw_24h": a.raw24, "collapsed_24h": c24,
			"raw_7d": a.raw7, "collapsed_7d": c7,
		}
		pol, ok := policies[k]
		if !ok {
			findings = append(findings, Finding{
				Name:     k,
				Status:   StatusFail,
				Message:  fmt.Sprintf("notification kind %q has no mapped action (%d in the last 24h, %d in the last 7d)", k, a.raw24, a.raw7),
				Fix:      fmt.Sprintf("add a ownereye.KindPolicy (action + budget) for %q to DefaultPolicies", k),
				Evidence: evidence,
			})
			continue
		}
		evidence["budget_24h"] = pol.Max24h
		evidence["budget_7d"] = pol.Max7d
		evidence["action"] = pol.Action

		var reasons []string
		if pol.Max24h > 0 && c24 > pol.Max24h {
			reasons = append(reasons, fmt.Sprintf("%d collapsed in 24h > budget %d", c24, pol.Max24h))
		}
		if pol.Max7d > 0 && c7 > pol.Max7d {
			reasons = append(reasons, fmt.Sprintf("%d collapsed in 7d > budget %d", c7, pol.Max7d))
		}
		if len(reasons) == 0 {
			findings = append(findings, Finding{
				Name:     k,
				Status:   StatusPass,
				Message:  fmt.Sprintf("%s: %d/24h (raw %d), %d/7d (raw %d), within budget -- action: %s", k, c24, a.raw24, c7, a.raw7, pol.Action),
				Evidence: evidence,
			})
			continue
		}
		findings = append(findings, Finding{
			Name:     k,
			Status:   StatusFail,
			Message:  fmt.Sprintf("%s is over budget (%s); raw volume %d/24h, %d/7d -- action: %s", k, strings.Join(reasons, "; "), a.raw24, a.raw7, pol.Action),
			Fix:      pol.Action,
			Evidence: evidence,
		})
	}
	return rollUp("notification_budget", "notification volume is within budget for every kind seen", findings)
}
