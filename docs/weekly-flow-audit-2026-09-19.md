# Weekly flow audit

**Phase:** 505, power-worker planning and portable graph workflows  
**Date:** 2026-09-19

## Finding

Commandem does not currently ship one weekly planner. It ships useful pieces
of a weekly loop in different places:

| Question | Existing source | Current surface | Gap |
|---|---|---|---|
| What happened? | `digest --period 7d` | CLI; mentioned in Guide | No app review surface or links back to evidence |
| What needs judgment? | attention + `inbox --json` | Home and notifications | Live queue, not grouped into a weekly review |
| What should move next? | roadmap Now/Next + Next action | Home and roadmap | No week selection, commitment, or rollover |
| What can agents do? | roadmap queue, conductor, saturate | Home/roadmap | Capacity staging is separate from the plan |
| What capacity remains? | provider usage + `usage --fleet` | composer, Usage, Spend | Not joined to the work proposed for the week |
| What is time-bound? | focus, snoozes, reminders | Home widget | Reminders cannot point to phases/chats/runs |
| Which operating posture applies? | Missions + role bindings | Settings/composer | Mission is not attached to planned work |

The phrase “weekly planner” would therefore overstate the shipped product. The
retrospective is `digest`; the prospective pieces are roadmap phases and
quota-aware staging; the intervention queue is Home/Notifications. A user must
mentally join them.

## Live evidence

A read-only fixture against the current fleet returned 49 projects, 16 active
projects, 951 commits, 1,768 roadmap phases, 10 inbox items, zero current
reminders, six provider-usage rows, and one observed role-cost row. The sources
are populated enough to build a real flow without inventing sample data.

Latency also constrains the design. On this machine, the 7-day digest took
about 3.8 seconds, inbox about 5.9 seconds, and fleet usage about 1.0 second.
A view that shells them sequentially would take roughly 11 seconds and feel
broken. The backend must gather them concurrently and return one snapshot (or
the app must show cached sections independently) rather than putting subprocess
waterfalls in SwiftUI.

## Product decision

Call the surface **Week**. Its review action is **Weekly Review**. “Week” is
short enough for navigation and covers planning plus retrospective evidence.

The primary view is priority-shaped, not a seven-column calendar:

1. **Needs you** — approvals, failed verification, review branches, and other
   judgment calls.
2. **Committed** — selected roadmap phases for this week, grouped by milestone
   and project.
3. **Agent-ready** — committed items safe to stage or dispatch, with the
   resolved mission/role/provider and available quota shown before launch.
4. **Finished** — receipt-backed completions and linked commits from the week.
5. **Rollover** — unfinished commitments that can move to the next week with a
   reason, never silently disappear.

Calendar placement can be added for items with a real due date or reminder. It
is not the primary model because most coding work has priority and dependency,
not an honest hour-by-hour schedule.

## Storage boundary

Week is an index over Commandem objects, not a second task database. A committed
item stores a stable reference to a roadmap phase and may accumulate links to a
chat graph node, run, receipt, or branch. Free-text capture must first become a
roadmap phase (the existing quick-add path). This keeps completion evidence and
project ownership reconstructable and avoids becoming a generic task manager.

Local week state belongs under Commandem's private support directory, keyed by
ISO week. The project-owned roadmap remains the source of the task text and
status. Moving an item between weeks changes only the local index; completing
work changes the roadmap through its existing command.

## First implementation slice

1. Add one deterministic `commandem week --json` snapshot that concurrently
   joins digest, inbox/attention, roadmap candidates, reminders, provider
   capacity, role routing, and receipt evidence.
2. Add a Week super-pane reachable from Home and the command palette. Do not add
   another permanent header icon.
3. Let the user commit/uncommit an existing phase for the current ISO week and
   open the source phase. Dispatch remains an explicit second action.
4. Show Finished only from a successful receipt or explicit manual completion;
   label everything else unverified.

Graph/run/receipt links and rollover follow in the next slice. The provider
handoff portion of phase 505 is already shipped independently.
