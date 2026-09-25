---
mission_id: m-e996cd95
status: draft
---
# Home widgets, wave 2

Phase 496. Architect: fable (design only). Builder: codex via the product
chain. Audit: fable after each landing. Depends on phase 490 (registry +
layout) and follows the phase-489 usage widget as the template
(`menubar/Sources/CommandemMenuBar/UsageWidget.swift`).

## Trigger

Owner, 2026-09-18, after 490 shipped: "suggest more home widgets".

## Evidence

- Registry today (`HomeWidget.swift`, `HomeWidgetRegistry.all`): fleet,
  committee, approvals, chats, messages, memory, flow, branches, usage.
  Sections mount from `layout.mounted()` in `HomeCommandCenter.swift:811`.
- Every source below already emits `--json` (shapes captured 2026-09-18):
  - `inbox --json --no-prs`: `{by_kind, items:[{kind, urgency, project,
    title, detail, ref, action, created}], total}`
  - `stalled --json`: `{count, stalled:[{project, owned, role, model,
    idle_seconds, idle, session_id, suggestion}]}`
  - `reminders --json`: `{count, reminders:[...]}`
  - `repos --json`: `{repos:[{project, working_dir, is_git, branch, dirty,
    ahead, behind, branches}], summary:{total, git, dirty, ahead, behind,
    extra_branches}}`
  - `pressure --json`: `{pressure:{load_1, cores, load_per_core,
    mem_used_pct, saturated, top:[{pid, cpu_pct, rss_mb, command, ours}]}}`
  - `clis --json`: `{clis:[{name, installed, latest, behind, status}]}`
  - `monitor --json`: `{results:[{project, url, status, status_code,
    latency_ms, checked_at}]}`
  - `roadmap --json` (rollup): `{active, phases_done, phases_total,
    projects:[{project, now, phases_done, phases_total}]}`
  - `tokens --by-model --json --period 7d`: `by_model:[{model, turns,
    usage, est_cost_usd}]` (plus `by_role` from phase 497 once landed).
- The Home refresh loop (`HomeCommandCenter.swift` ~905-935): fast tick 5 s
  while live else 20 s; slow work on `tick % 4`. `refreshUsage()` at
  `:1317` is the template: guard on `layout.mounted()`, `fetch(...)`,
  assign on change.

## Mechanism

Home shows fleet/chats/approvals but not the fleet-wide inbox, the next
action, or the machine; those are the proactive surfaces the thesis is
built on and each is one verb away.

## Change

Eight widgets, each: an `Equatable` row model decoded from the verb's
JSON, ONE `AttributedString` document (`<Name>WidgetDocument.render`),
a `<Name>Widget` view (title button + `Text(document)`), a
`HomeFleetFixture` field, a `Snapshot.swift` case, a registry entry, a
`refresh<Name>()` on the right tick, and `HomeWidgetLayoutTests` +
`<Name>WidgetTests` (document text contains the fixture's key strings).
Hidden = not mounted = no fetch (guard on `layout.mounted()`).

Actions inside a document are LINK RUNS (the `DiffDoc` Stage/Discard
precedent, `TranscriptDoc.linkURL`), never per-row views.

| id | source | tick | document rows | link runs |
|---|---|---|---|---|
| inbox | `inbox --json --no-prs` | fast | urgency badge, project, title, detail; sorted as delivered (already urgency-ranked) | `action` per item (approve/deny/open/review), dispatched via the existing `run([...])` |
| nextaction | `roadmap --json` rollup | slow | project, its `now` phase, done/total | "work on it" -> `chat.pendingDraft` for that project (memory: reference_chat_pending_draft) |
| stalled | `stalled --json` | slow, 10 s timeout | project, idle, model, suggestion; owned vs external | Nudge (owned) -> `nudge <project> --yes`; Adopt (external) -> open chat |
| repos | `repos --json` | slow | one line per repo with dirty/ahead/behind counts, only repos with any non-zero count, cap 20, summary line first | open project |
| reminders | `reminders --json` | slow | soonest first | cancel -> `reminders --disable <id>` |
| machine | `pressure --json` + `clis --json` | slow | one saturation line (load/core, mem, saturated flag) + top 3 processes marked ours; one line per CLI with drift/auth status | none |
| spend | `tokens --by-model --json --period 7d` (+ `by_role` when present) | slow, and only every 4th slow tick (tokens.Build is the 5 s call: reuse the phase-489 cache via `usage --fleet` if cheaper) | model, turns, est cost; role rows when present | open Usage dialog |
| monitors | `monitor --json` + `deploy <p> --history --json` per project with a deploy command (cap 5) | slow | check status + latency; last deploy per project | open project |

Default layout: inbox and nextaction visible + regular; the rest hidden by
default (a new widget must never make Home slower for a user who did not
ask for it). Migration: `HomeLayout.normalized` already appends unknown
registry ids visible; add a `defaultVisible` flag on `HomeWidget` so the
append honors it (test: a legacy layout gains the new ids with the
declared visibility).

Split for the chain (each a separate codex run):
- 496a: registry flag + inbox + nextaction + stalled.
- 496b: repos + reminders + machine + monitors + spend.

## Verify gate

- 496a: `HomeWidgetRegistry.all` contains inbox/nextaction/stalled;
  `InboxWidgetTests`, `NextActionWidgetTests`, `StalledWidgetTests` render
  fixture rows; `HomeWidgetLayoutTests` pins defaultVisible migration; the
  three Snapshot cases exist (`home-inbox`, `home-nextaction`,
  `home-stalled`); `./swiftpm.sh test --skip-update --filter
  "HomeWidget|InboxWidget|NextActionWidget|StalledWidget"` green.
- 496b: the same for repos/reminders/machine/monitors/spend.
- Both: RenderWatch quiet over `make soak` with all widgets visible
  (fable runs the soak at audit; codex does not).

## Confidence

High on data (shapes captured from the live CLI); the only open question
is the spend widget's cost, resolved by caching (phase 489 precedent).


## 496a audit repair (2026-09-18)

The owner measured 68–71 seconds for stalled across 48 projects. The
collector invoked corpus readers per project. It now builds one cwd index
per agent, skips files older than the classifier's 24-hour maximum age,
and reads bounded 64 KiB metadata/tail regions. Modification time includes
tool activity; a newer tail timestamp extends that activity time. The
existing COMMANDEM_STALL_WINDOW controls minimum idle, not retention;
using that minimum as the age cutoff would hide valid stalled sessions.
JSON includes additive scan_ms covering snapshot and session collection.

Stalled polling moves to the slow tick and has a 10-second capture deadline.
Inbox actions use human labels while retaining their argv. Only legacy
layout migration promotes Inbox and Next action to the front; saved widget
layouts retain their order and append new widgets.

The initial local regression used a 768 MB sparse corpus and checked one
walk per agent independent of project count, with active and expired
sessions excluded. Its first scan took 98 ms and the next 3 ms. The external
verifier passed behavior checks but rejected that added test as a protected
path modification, so the run-created test was removed without relocation.
Those timings remain historical evidence, not a retained regression gate. This proves bounded fixture
behavior, not sub-second performance on the owner's corpus; the external
audit should measure scan_ms on that machine.
