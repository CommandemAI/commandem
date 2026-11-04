# Notification center redesign + the `directive_sync` preference

## Trigger (2026-10-13, owner, verbatim)

> "like that should be a notification. most of the current notifications
> aren't useful. like look i have 1270 of them... is this an event/activity
> monitor or a notification center???"

Mid-task follow-up, after `commandem queue --json` showed only 40 killed runs
in the live queue:

> "there are like 500 notifications for something being killed or whatever. i
> don't care about that? what am i supposed to do with that notification? how
> is that useful to me???"

Separately, the same session:

> "create a preference to sync directive updates with user confirmation"

(after `commandem brief --apply` synced updated standing directives into
~50 repos, and `commandem brief` kept reporting Commandem's own 3 managed
files as changed again immediately afterward).

This document is Phase 2 of that investigation: it separates NOTIFICATIONS
from ACTIVITY, defines the closed set of notification kinds with their
default on/off state, episode keys for dedup, auto-resolve rules, and what
happens to the owner's existing backlog. It also designs the
`directive_sync` preference. Phase 3 (Go) is built against this design;
Phase 4 (Swift) is scoped here and left for a follow-up session.

## Phase 1: measurement (what the 1,270 actually were)

Everything below is read from the real, running installation
(`~/Library/Application Support/commandem/`), not inferred.

### Every source that creates an in-app notification or a macOS/web push

Swift (`menubar/Sources/CommandemMenuBar/`):

- **`NotificationManager.swift`** -- the one real OS-notification sender
  (`NotificationManager.shared.post`), UNUserNotificationCenter with an
  osascript fallback. Every notification, from every source below, ends up
  here.
- **`NotificationCenterView.swift` / `NotificationCenterStore`** -- the
  in-app pane (roadmap Mission 138). It already does a real merge +
  per-kind delivery preference + a "seen" dedup set + native-announce
  baseline-on-launch logic. This is NOT a naive list; the redesign tunes
  its INPUTS (what counts as a notification and its default), not its
  mechanics.
- **`NotificationPreferences.swift`** -- the existing per-kind delivery
  tier (critical/alert/silent/off), already shipped. The redesign's gap is
  that two kinds defaulted to `.critical` despite being structurally
  non-actionable: `killed` and `system`.
- Independent native-post call sites, each bypassing the in-app store's
  dedup and posting directly: `ProgressWatch.swift` ("Agent run finished"
  for ANY run leaving in-flight, success/fail/kill undistinguished in the
  title), `CloudDispatch.swift`, `CommandemStream.swift` (attention-enter,
  approvals -- these two are fine, already tightly scoped), `CommandemWindow.swift`
  (cloud-dispatch echo), `RenderWatch.swift` (storm/hang diagnostics,
  `.system` kind, `.critical` by default).
- `commandem notify` (Go, `cmd/commandem/notify.go`) -- a standalone,
  `--install`able attention watcher, independent of the app. Already tight
  (fires only on a NEW attention entry, with focus suppression).

Go side the app reads AS notifications (via `commandem inbox --json`,
`model.pendingApprovals`, `model.fleetAttention`, `commandem board
--unread`, `commandem policy audit`), per `NotificationCenterView`'s own
doc comment: approvals, agent plans awaiting approve, killed/failed/
worktree-done runs, PRs awaiting review, remote fleet runs, board
messages, recently-blocked policy denials, an available app update.

### Where the 1,270 live

There is **no dedicated notification-history store file**. The in-app
pane computes its list FRESH on every poll from live sources (inbox,
approvals, attention, fleet, board, denials, update) and renders
`items.count` **uncapped** in its toolbar (only the small red badge icon
caps display at "99+" -- the toolbar `Text("\(items.count)")` does not).
So "1,270" is not a persisted count; it is what that live merge totalled
at the moment the owner looked at it. Reconstructing it from the real
state files on the investigated machine, same day:

| source | count | actionable? | notes |
|---|---:|---|---|
| `commandem inbox` `kind=killed` | 40 | **no** | 100% `Err=="killed via commandem kill"`, `Unattended=true`. `agents.json`'s killed runs are pruned after 7 days (`runner.go`'s `runnerRunRetention`), so 40 is only the last week; the historical total (each of which fired ONE real OS notification the first time it was observed, per-process baseline notwithstanding) is far larger over this project's ~9 months of heavy `orchestrate`/`conduct`/research-harness use. |
| `commandem inbox` `kind=blocked` | 3 | yes | fine as-is |
| `commandem board --unread --json` | **1,200** | mostly **no** | see below |
| approvals | 0 | yes (when present) | fine as-is |
| fleet attention | 0 | yes (when present) | fine as-is |

`43 + 1,200 = 1,243` -- within the same order of magnitude as "1270" from a
single machine snapshot; the owner's number was almost certainly taken at a
moment with a few more live approvals/attention/plan rows. **The board
backlog is the dominant term, by roughly 28x.**

### Duplicates/repeats of the same episode

The in-app store already dedupes correctly WITHIN one continuously-running
app process (`seenObservationKeys`, `nativeKnownObservationKeys`, a
stable `observationKey` hash of kind+id+project+ref+revision). The
"~500 killed" the owner separately reported is **not a within-session
re-notify bug** -- tracing every code path that sets `AgentRun.Phase =
Killed` (`cmd/commandem/agentkill.go`, `swarmlaunch.go`,
`swarm_control.go`, `internal/agents/runs.go`'s context-review
cancellation) shows **all four are deliberate, owner-initiated stops**.
There is no code path where a crash produces `Phase==Killed` -- the crash
reconciler marks a dead-pid run `Failed`, never `Killed`. So the volume is
real notifications, each fired once, accumulated in macOS's own system
Notification Center (which this app does not control the retention of)
across the whole history of killed runs this heavy automated-fan-out
workflow has produced -- not a bug in the dedup, a bug in the
CLASSIFICATION (treating an always-deliberate event as `.critical`
surprise-worthy).

### Resolved-but-still-listed

`commandem inbox`'s `Killed` case had **no age cutoff** -- unlike the
`Failed` case four lines below it in the same function, which drops
anything older than `--since` (default 48h). This asymmetry is now fixed
(Phase 3): a killed run ages out of the inbox/notification surface the
same way a failed one already did. (It remains visible via `commandem
queue --receipts` and the activity feed regardless -- this only bounds the
notification-surface window, never deletes history.)

### Board backlog root cause

`board.jsonl` on the investigated machine: 2,240 total posts, 1,200 still
globally unread. Breakdown by `kind`: **status 1,433**, note 773, handoff
34. By target: **1,962 of 2,240 are `to: Commandem`** -- i.e. almost every
post is a project's own concurrent workbench lanes narrating progress to
THAT SAME project's thread, not a cross-project broadcast (`to: all` is
only 42 posts). Top senders are codex/claude workbench lane names
(`Commandem-codex-637-local-starters`: 286, `Commandem-codex-615-saved-delivery`:
261, `Commandem-codex-thinking-clock`: 128, ...). This is agent-to-agent
coordination chatter (`kind: status`) about one project's own build/install
state -- useful as HISTORY, never as something the owner needs to act on.
`note`/`handoff` ARE addressed to someone and stay notification-worthy.

## Phase 2: design

### The core split

**NOTIFICATIONS**: actionable, or explicitly subscribed, deduped per
episode, auto-resolved when the condition clears, a SMALL number. Answers
"what do I do now?" with an action button.

**ACTIVITY**: the full event history. Browsable. Never badges, never a
banner, never counted toward a notification total. Already has a home
(`commandem activity`, the app's Activity feed / `ActivityFeed.swift`) for
commits/runs/checks/deploys; board stays separately browsable via
`commandem board` / `BoardPaneView` (not folded into the generic activity
feed -- it already has its own first-class surface, and duplicating it
would re-create exactly the counting problem this redesign removes).

The owner's own question -- "is this an event/activity monitor or a
notification center???" -- is the acceptance test: after this redesign,
the Notification surface answers ONLY "what needs you," and the Activity
surface answers "what happened."

### Closed kind set + default on/off (`internal/notifications`, Go)

| kind | default | why |
|---|---|---|
| `approval` | **ON** | a live tool call is blocked waiting on you |
| `plan` | **ON** | an unattended run's plan needs your approval |
| `review` | **ON** | a PR is ready for your review |
| `fleet` | **ON** | a remote Outpost run is awaiting approval or failed |
| `attention` | **ON** | a project entered attention for an urgent reason (failing checks, monitor down, stalled, error) |
| `blocked` | **ON** | the agent judged a goal impossible and is asking a human, or a command was denied and offers an Allow decision |
| `update` | **ON** | a newer Commandem build or TestFlight build needs a relaunch/update |
| `run` | **ON**, conditionally | see below -- NOT a flat "every run" |
| `directive_sync` | **ON** (new) | the directives source changed; `N` projects are out of date |
| `killed` | **OFF** | proven always a deliberate owner stop, never a surprise (see Phase 1) -- activity-only |
| `message` (board) | **ON** at the kind level, but **`status` sub-kind is OFF** | `note`/`handoff` are addressed to someone; `status` is agent-to-agent progress narration (see Phase 1) |
| `system` (render/hang diagnostics) | **OFF** | a developer signal, not an owner decision |

`run` is not one flat default: a **worktree-done** run (an isolated branch
is waiting on a merge decision) is always on -- that is the "worktree
done" case the owner explicitly wants kept. A **failed** run is on when
`AgentRun.Kind` is `""` (enqueue/ask-originated) or `"autopilot"` (a
direct `commandem autopilot <project> "<goal>"` invocation -- a single
command for ONE project); a failed `conduct`/`orchestrate` FAN-OUT
SUBTASK is off -- it is reviewed through its batch's own receipt
(`commandem queue --receipts`), not a per-subtask ping. This is the
`ClassifyFailedRun` rule. **Honest limit**: `AgentRun` has no "a human was
at the keyboard" field, only "which verb created this run" -- so a bare
`commandem autopilot` invoked repeatedly by an unattended research-
harness/experiment SCRIPT (never wrapped in `orchestrate`/`conduct`)
still carries `Kind=="autopilot"` and still notifies on failure today.
Closing that gap needs either a harness convention (a `--source=harness`
tag the research scripts in this repo's own workflow could adopt) or a
real "was this interactive" signal upstream of `AgentRun`; recorded here
rather than silently claimed solved.

This table, the episode-key function, and the per-item classification
(`ClassifyKilledRun`, `ClassifyFailedRun`, `ClassifyBoardMessage`) are
IMPLEMENTED in `internal/notifications` (Phase 3, shipped) and wired
additively onto `commandem inbox --json` (`notify` + `episode` fields on
every item, always present -- `notify` is never omitted even when false,
since false is meaningful data, not absence).

### Episode keys for dedup

`notifications.EpisodeKey(parts ...string) string` -- a deterministic,
NUL-framed sha256 over (kind, project, ref, ...kind-specific revision).
Two notifications that key the same ARE the same episode and must be shown
once, not once per poll -- this generalizes the in-app store's existing
`observationKey` hash (kept, not replaced) and gives the directive-sync
preference (which has no per-run id to key on) a parallel, equally
deterministic key: `brief.ContentHash(directives, modules)`.

### Auto-resolve

A notification clears itself when the underlying condition clears,
without the owner dismissing it: an approval answered, a plan approved or
the run gone, a PR merged/closed, attention left, a killed/failed run
pruned out of the window. The existing in-app store already does most of
this structurally (it recomputes live every poll and a resolved item
simply stops appearing in the raw merge); `reconcileActive` already
forgets a `seen` key once the underlying item is verifiably gone. Phase 4
(Swift) should audit this against the NEW classification (a `killed` item
should never have been eligible for native delivery in the first place,
not merely auto-resolved after).

### Per-kind preferences in settings.toml

**Partially built.** `directive_sync` (`ask`/`auto`/`off`, default `ask`)
is a real, shipped preference (Phase 3) because the task explicitly asked
for it. A general PER-KIND on/off preference surface (one settings.toml
key per `notifications.Kind`, mirroring `prefs forge`/`prefs
directive_sync`'s shape) is **designed but not built** -- `internal/
notifications.AllKinds()` already returns the closed, sorted kind list a
`prefs` entry would validate against, so the mechanical work (one
`knownPrefs` row per kind, three switch-case lines each, exactly the
pattern `directive_sync` follows in `cmd/commandem/prefs.go`) is a
short, well-scoped Phase 4(+) follow-up, not a redesign. Until then, the
DEFAULT table above is NOT owner-overridable per kind -- only the
Swift-side `NotificationPreferences` per-kind delivery TIER
(critical/alert/silent/off) is, which already exists and composes fine
with the new Go-side on/off default (Swift should read `DefaultOn` as the
seed for an unset preference instead of hand-rolling its own `defaultOn`
switch -- seeDeferred Swift work below).

### What happens to the existing backlog

**Never silently deleted.** On first run under the new classification:

- **Actionable, unresolved** items (approval/plan/review/fleet-awaiting/
  blocked/worktree-done-run/directive_sync) keep showing as notifications
  -- nothing in this redesign makes a real pending decision disappear.
- **Reclassified-to-activity** items (the 40 killed runs, the 1,200
  mostly-`status` board backlog, any `system` diagnostics) stop counting
  toward the notification badge/total immediately, but remain fully
  readable: killed runs via `commandem queue --receipts` / the activity
  feed (they already flow into `commandem activity` through
  `agents.RecentReceipts`), board messages via `commandem board` /
  `BoardPaneView` exactly as before (this redesign does not touch board
  read-state semantics, only whether an unread board row counts as a
  NOTIFICATION).
- The in-app store's existing `seenObservationKeys` (UserDefaults,
  capped at 500) is NOT the retention mechanism for any of this -- it is
  pure "has the owner already seen this episode" state and is unaffected.

No migration script is needed: because the classification is a pure
function of already-live data (not a stored notification log), the
backlog "resolves" the instant the new `DefaultOn`/`ClassifyKilledRun`/
`ClassifyBoardMessage` rules are live -- the next poll simply stops
counting those 1,200+43-ish rows as notifications. This is the same
reason no "1,270 persisted items" needed migrating: they were never
persisted as notifications, only computed as one.

### macOS banners / web push follow the same kinds

Unchanged as an architectural point, tightened as a consequence of the
default table: `NotificationManager.post` is the ONE real-OS-notification
chokepoint every source already funnels through (Phase 1 confirmed this),
and `commandem web`'s Web Push (`/api/push/*`) already keys off the same
attention/kind vocabulary the stream carries. Once `killed`/`system`
default off and `message:status` is excluded, both the macOS banner path
and the web-push path stop firing for them with ZERO additional wiring --
they already gate on `NotificationPreferences.includes`/`nativePresentation`,
which this redesign's Swift follow-up (Phase 4) re-points at
`notifications.DefaultOn` as the seed default instead of its current
hand-rolled switch.

## The `directive_sync` preference

`settings.toml`: `directive_sync = "ask" | "auto" | "off"` (default
`"ask"`; resolved via `support.DirectiveSyncOrDefault`). Set/read/clear via
`commandem prefs directive_sync [ask|auto|off]`, listed in `commandem
prefs` like every other preference.

- **`ask`** (default): when the directives source (support-dir
  `directives.md` + the brief modules config) changes, compute which
  registered projects' managed blocks are out of date
  (`brief.OutOfDateProjects`, reusing the EXACT `ComposeForProject` +
  `Merge` primitives `commandem brief` itself uses -- never a second diff
  algorithm) and raise ONE notification, episode-keyed by
  `brief.ContentHash(directives, modules)` so the SAME directive state
  never re-notifies. The notification names how many projects are out of
  date; the owner runs `commandem brief --apply` (today) to act on it --
  see "Deferred to Swift" for the one-tap action button.
- **`auto`**: applies immediately to every out-of-date, non-conflicted
  project (`brief.ApplyProject`, same skip-workbenches /
  skip-hand-edited-markers rules as `commandem brief --apply`) and records
  an INFORMATIONAL activity event (`directive_sync.jsonl`, folded into
  `commandem activity` as `kind: directive_sync`) -- never a notification.
- **`off`**: does nothing. Manual `commandem brief --apply` still works.

Implementation (`cmd/commandem/directivesync.go`, `internal/brief/sync.go`):
a small persisted state file (`directive_sync_state.json`, `{last_hash}`)
makes the whole check idempotent per directive-content-state -- a repeated
tick with nothing changed is a true no-op, not a re-notify. The check runs
on `commandem notify`'s already-installable watcher (its OWN goroutine/
ticker, deliberately NOT folded into `runNotifyWatcher`'s loop, so this
addition can never alter that function's existing tested attention-diff
behavior), on the same `--interval`.

Workbench lanes are skipped the same way `commandem brief`'s fleet sweep
already skips them (`brief.IsAgentWorkbenchConfig`, now the single source
of truth both `cmdBrief` and the directive-sync check call) -- a workbench
inherits CLAUDE.md/AGENTS.md/GEMINI.md from trunk and re-writing them would
dirty an isolated worktree. The PRIMARY checkout of a project that happens
to have a live workbench lane elsewhere is fine to sync: brief only ever
writes CLAUDE.md/AGENTS.md/GEMINI.md, never source, so there is nothing for
the workbench-isolation contract to protect there.

### The brief self-referential instability (root-caused + fixed)

Investigated per the task's explicit ask: "`commandem brief` keeps
reporting Commandem's 3 files as changed right after an apply."

**Mechanism**: `internal/brief/compose.go`'s `ProjectLessons` renders the
project's own TOP-3 newest `commandem` memory entries into the managed
block's "Lessons from your own history" section. The post-commit memory-
capture hook (`cmd/commandem/hooks.go`) already guarded against capturing
a brief-apply commit as a new lesson -- but ONLY via an exact subject
prefix, `"docs(brief): sync "`. This project's OWN Commit Conventions name
`claude` (not `brief`) as the scope for "CLAUDE.md, claude session
handling," so the REAL commits made after a `brief --apply` in this
repo's actual history read `"docs(claude): resync the managed directive
block..."` / `"docs(claude): sync directives: ..."` -- which never matched
`"docs(brief): sync "`. Each such commit got captured as a fresh memory
lesson, which the very next `ProjectLessons()` call picked up as the
newest entry, shifting the composed block -- so `brief` (dry-run) reported
CLAUDE.md/AGENTS.md/GEMINI.md changed again immediately after an apply,
forever, regardless of whether any actual directive changed.

**Fix** (`cmd/commandem/hooks.go`, red-first tested --
`TestCaptureCommitLessonSkipsBriefOnlyCommits`): a second, WORDING-
INDEPENDENT guard, `isBriefOnlyCommit`, checks the commit's changed-file
SET rather than its subject string -- a commit touching ONLY
`brief.Targets`' own files (CLAUDE.md/AGENTS.md/GEMINI.md) IS a directive
sync regardless of what it says, so it is never captured as a lesson. A
commit that touches CLAUDE.md alongside real source stays eligible for
capture (not a pure sync). The original subject-prefix check is kept
(cheap short-circuit before the file-set check needs a `git show`), not
replaced.

**Determinism, separately**: `brief.ContentHash` (the directive-sync
episode key) deliberately EXCLUDES per-project memory lessons from its
hash -- they are project-owned history that legitimately rotates on its
own cadence, not "the directives source" the preference is about. Folding
them in would make the directive-sync episode key itself churn on every
commit, recreating the same self-referential class one layer up. This is
pinned by `TestOutOfDateProjectsCleanAfterApply` (a repeat
`OutOfDateProjects` call against the SAME directives text, after
`ApplyProject`, must report clean).

## What shipped (Phase 3, Go) vs. what's deferred (Phase 4, Swift)

**Shipped, tested, `go build`/`go vet`/`gofmt` clean:**

- `internal/notifications` -- the closed kind set, `DefaultOn`,
  `EpisodeKey`, `ClassifyKilledRun`, `ClassifyFailedRun`,
  `ClassifyBoardMessage`.
- `commandem inbox --json` -- additive `notify`/`episode` fields on every
  item (approval/plan/killed/run/blocked/review/conflict), computed via
  the package above. The killed-run age-cutoff asymmetry is fixed.
- `internal/brief/sync.go` -- `OutOfDateProjects`, `ApplyProject`,
  `ContentHash`, `IsAgentWorkbenchConfig` (now the single source of truth,
  `cmdBrief` delegates to it).
- `cmd/commandem/hooks.go` -- the file-set-based self-referential-loop
  guard (`isBriefOnlyCommit`).
- `support.Preferences.DirectiveSync` + `commandem prefs directive_sync`
  (get/set/clear, validated, listed).
- `cmd/commandem/directivesync.go` -- the ask/auto/off check, wired into
  `commandem notify`'s watcher as an independent goroutine.
- `internal/activity`'s `KindDirectiveSync` + `directiveSyncEvents`,
  folded into `Gather()`.
- `internal/interactionevents`'s notification-source vocabulary gained
  `"directive_sync"` (additive).

**Deferred to a Swift follow-up session** (Phase 4; not attempted this
session per the task's explicit "only if time allows, otherwise write the
plan"):

1. **Re-point `NotificationPreferences.defaultDelivery`** so `killed` and
   `system` default to `.silent`/`.off` instead of `.critical` (currently
   the single highest-noise bug this whole investigation traced) --
   mechanically, read `notifications.DefaultOn`-equivalent logic Swift-side
   (there is no cross-compiled Go-in-Swift; this is a hand-kept-in-sync
   port of the SAME table, the same discipline `contract/vocab.json`
   already uses for the wire vocabulary -- add a
   `TestSwiftDefaultsMatchGoNotifications`-style fixture test asserting
   the two tables agree, the same pattern `internal/notifications`'
   package doc comment already calls out as the intended guard).
2. **Consume the new `notify`/`episode` fields** from `commandem inbox
   --json` instead of re-deriving Swift-side classification for
   killed/failed runs -- `CommandemInbox.Item` gains `notify: Bool` +
   `episode: String`, and `NotificationCenterView.merge` filters on
   `it.notify` (today it includes every inbox item regardless) while
   `NotifItem.revision` can switch from the ad-hoc field hash to the
   server-computed `episode` string directly.
3. **`message:status` exclusion**: `NotificationCenterStore`'s board fold
   should skip `kind == "status"` board rows from the notification merge
   (they remain visible via the Board pane / `BoardPaneView` unchanged) --
   a one-line filter mirroring `notifications.ClassifyBoardMessage`.
4. **`ProgressWatch.swift`**: "Agent run finished" currently fires for
   EVERY run leaving in-flight, success/fail/kill undistinguished in the
   title. It should gate the same way the Go classification does (skip
   when the run's `kind` is `conduct`/`orchestrate`, skip entirely when
   the run ended `killed`) -- today this is the one remaining native-post
   call site NOT reading the new Go classification, because `queue --json`
   does not yet carry the `notify`/`episode` fields `inbox --json` does;
   extending the SAME fields onto `queue --json`'s run rows is the
   smallest fix.
5. **A real "Sync directives" action button**: the `directive_sync`
   preference's "ask" mode currently sends an informational OS notification
   (osascript/UNUserNotificationCenter, no click-action payload) naming the
   count; the owner still runs `commandem brief --apply` by hand. A Swift
   action button ("Sync now") wired the same way `NotifItem.kind ==
   .update`'s "Relaunch" button already is would let a tap run `commandem
   brief --apply <project>...` for exactly the out-of-date set. This needs
   a NEW `NotifKind` case (`.directiveSync`, matching
   `notifications.KindDirectiveSync`) and a corresponding Go-side JSON
   surface (today's notification is fire-and-forget via `commandem
   notify`'s osascript call, not reachable via `commandem inbox --json`;
   exposing the current out-of-date set as its own small `commandem brief
   --status --json` read, or folding it into `inbox`, is the natural next
   step).
6. **Per-kind settings.toml preferences** for the full `notifications.
   Kind` set (see "Per-kind preferences" above) -- mechanical, following
   the `directive_sync` pattern exactly, once `AllKinds()` has an obvious
   consumer on the Swift side to justify it.
7. A `make soak` / `make live-snapshots` pass over the Notification Center
   pane once (1)-(3) land, per the render-performance doctrine -- none of
   this session's changes touch Swift, so none was required this session,
   but the NEXT Swift session must not skip it.

## Remote inbox integration acceptance

Trigger: the Agent Builder M3 fold-in and this classification unit introduced
new remote inbox items and new notification fields concurrently. The combined
real CLI admitted both requires-action and budget-failure fake Managed sessions,
but returned `notify: false` and empty episodes for both. Ordinary running and
finished sessions correctly stayed absent, and the two reads made no writes.

Mechanism: the new remote item constructors omitted the classification fields;
Go zero values silently suppressed actionable decisions. Remote plans, failures,
and deliberate stops now use the same classification functions and namespaced
run identity as the corresponding local items. The real CLI canary checks two
reads, distinct stable episodes, ordinary-session negatives, and no mutating API
calls. This is fixture evidence; it does not certify a live Managed workspace or
the deferred Swift notification-center adoption.


## Notification outbox (2026-11-04, Mission m-3e8cf49c)

Trigger: Go posted banners through osascript, so they were attributed to
Script Editor, a click opened a broken Script Editor document, and the
quiet-by-default `interrupts` policy was bypassed. Evidence: every
`sendNotification` call site in `cmd/commandem` (audit below).

Mechanism: `internal/outbox` is a durable, line-capped JSONL file
(`notification_outbox.jsonl`, schema field `v`, additive). Go appends a `note`
(id, time, kind, level, title, body, destination); the app's
`NotificationOutboxWatch` (polled from `AnnounceWatch`'s existing background
loop) posts it natively through `NotificationManager`. A note is delivered by
whoever appends the first `claim` line for its id under the file's flock, so
the app and Go's osascript fallback cannot both post it, and a relaunch cannot
repost it (claims are in the file). Claim-before-post is at-most-once, the
same trade `internal/deployalert` makes.

"App running" is a kernel flock the primary app holds on
`.app-running.lock` for its whole life (`AppPresence`). The OS drops it on
exit or crash, so a stale file cannot report a running app. Go probes it with a
non-blocking try and releases it at once.

| Path | App running | App closed |
|---|---|---|
| sign-in expired, deployment cap | outbox, banner | outbox, then osascript (claimed) |
| CLI health, Claude version, directives changed, new screenshot | outbox, quiet | waits for the app |
| attention (approvals, plans) | app posts; `notify` stays silent | osascript |
| failed deploy | app claims it via `stream --deploy-alerts`; `notify` does not | `notify` claims, osascript |
| owned reminders, `triggers` notify action | unchanged (osascript; reminders stay quiet unless `interrupts = all`) | unchanged |

Review fixes (2026-11-04, independent review of 2555d46d5):

- Plans awaiting approval interrupt again. Go's `SuggestAction` kind
  `approve` (already on the stream) means the reason chain reached a plan;
  the app maps it to the plan kind (inbox destination). Other attention
  entries stay quiet. Failed deploys still arrive on the `deploy_failed` event.
- Sign-in expired and deployment cap ignore an explicit Updates "Off"; quiet
  notes honour it. The banner master switch still downgrades them to quiet.
- An alert-level note keeps its alert level for 24 hours (a quiet note, 15
  minutes), covering an app that exited before it polled. Past that it is
  quiet; past 7 days it is dropped.
- A quiet note is claimed only when native notifications are authorized
  (otherwise it stays in the outbox). An alert is always claimed: the manager
  falls back to a system banner.
- `notify` remembers attention entries it left to the running app. If the app
  quits while the item is still pending it banners it once; an item resolved in
  the meantime is forgotten. If the app already showed it, this repeats a
  still-unanswered item once.
- Go's presence probe retries briefly, so another probe holding the lock is
  not mistaken for the app. The app sets `FD_CLOEXEC` on the lock explicitly;
  a test spawns a child and shows it does not keep the lock.
- Stale quiet notes collapse to one summary per kind ("12 older notes", the
  latest stays reachable); more than 5 fresh quiet notes of one kind collapse
  the overflow. Alerts stay individual.
- Test, snapshot, live-snapshot and soak processes never claim a note.
- Title is clipped to 120 and body to 500 characters in Go (200 and 1000 in
  the app); a line whose `v` is not 1 is skipped.

Bounds: a quiet note older than 15 minutes is posted quietly (collapsed per
kind); an alert-level note older than 24 hours likewise; older than 7 days is
claimed and dropped; a note trimmed by the 1000-line cap before the app ran is
lost. An explicit per-kind "Off" in Settings mutes a quiet note; with the
banner master switch off an alert is posted quietly. There is no `screenshot`
preference on this branch; `agent/claude-screenshots` adds
`screenshot_sources = off`, which stops detection before any note is written.
