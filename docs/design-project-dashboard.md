# Project dashboard: one place to understand and steer work

Status: owner-approved design; implementation authorized 2026-11-02. Phase 1
is in progress and has not shipped. The original source inventory is pinned
to `4c0c8e57b057808544e9498efb1e95bffbd1fce7`.
Line references below describe that revision, not a promise about later heads.

## Trigger and evidence

Owner request, verbatim:

> i want news to have a badge instead of just a number like that. i think what we're missing is a more interactive and dynamic roadmap view that shows what agents are doing, maybe like an agent tracker with # of slots and their current and last task... it's like we have project news but we just separated it from having a centralized view. i'm thinking like we have the command center for all projects but i want some kinda centralized power view for each project basically like a dashboard when it comes to info and usefulness. right now, i'm not seeing that from the current roadmap view

The current Roadmap separates Missions, Campaigns and News. News is literally
rendered as picker text such as `News 3`; its count is not a badge. Work and
outcomes already exist in other sources, but a project reader must visit
several surfaces to join them. This inventory confirms that fragmentation; it
does not measure how often owners miss work or establish a performance win.

## Recommendation

Evolve the existing per-project Roadmap surface into a **Project dashboard**
with **Overview** as its new landing view and Missions, Campaigns and News as
its existing detailed destinations. Keep one project selection, one set of
navigation preferences and one data controller. Do not create a second,
independent dashboard window or move the roadmap editor out of reach.

Overview answers, in order: **What needs me? Who is doing what? What is next?
What changed? Is this project healthy?** The Command Center remains the fleet
view; this is its project-scoped counterpart. Existing explicit per-project
tab choices remain respected during migration. Only projects with no saved
choice adopt Overview as the proposed default; the owner must approve that
navigation policy before implementation.

A fixed header identifies the selected project and shows observation age and
Git summary. Below it, one document-backed scrolled region contains:

| Region | Contents and useful actions |
| --- | --- |
| Needs you | Up to three canonical Inbox items in Go urgency order, with reason and existing Review/Open/Approve routes; View all preserves project scope. |
| Agent tracker | Agent/provider, observed model, named account when bound, stable lane handle when available, state, current task, last completed task and receipt, plus capacity with its actual scope. Open lane, Steer, Stop, View run and View receipt use existing exact-target routes and authority checks. |
| Now / Next | Current Missions and a short ordered next-work list; show blocked dependencies and link to Missions/Campaigns. A planned task is not presented as an executing agent task. |
| Project news | Five recent default-eligible updates, unread badge, displayed/available freshness, and Open News. Inline news shares the same reader and seen state as the News destination. |
| Health | Saved health failures, monitor state and Git/workbench summary, with as-of/source state and existing details routes. An unknown or stale source cannot produce an all-clear. |

The tracker is the main working region, not a decorative count. Each row keeps
current and last work separate: `working on X`, `last completed Y — receipt`,
or `task not reported`. A recorded task title is not inferred from transcript
text, window titles, recent commits or the lane preview. A finished run without
a matching live lane stays a run row; a live lane without a bound run stays a
lane row. Join only on an explicit compatible identity, never provider/project
alone. Activity belongs in the timeline, not an invented current-task field. Agent,
model and account are separate fields: use explicit observed run/runtime
metadata, otherwise **Unknown**. Never infer a model or account from the lane
name, task title or provider default.

Capacity is equally explicit. For example, `Managed runs: 2 / configured 4`
and `Interactive chats: 3` are different facts. A fleet-wide ceiling must not
be labeled a per-account allowance; unlimited configuration is not proof that
a provider has infinite slots. Until the account scheduler supplies an
account-bound configured limit, show **Account slots unknown** with a short
reason. Reported account quota/reset information is shared account information,
not a project budget or a remaining-session count. Keep reported, observed,
estimated, unavailable and not-applicable usage evidence distinct.

**Open lane** opens the exact existing lane; **Steer** opens its existing
steering/composer or run-review route, with the intended lane/run shown before
sending; **Stop** uses the existing exact chat/run stop action and its review
requirements. These are requested dashboard affordances, not new dispatch
authority. Show them unavailable/disabled with a reason if target identity,
provider capability, authority or an existing safe route is absent. Never
fall back to another lane, a project-wide kill, or a provider-wide send. Existing
seams include `CommandemChat.swift:105` (Codex steering control),
`ChatActions.swift:351` (stop generating), and `MonitorActions.swift:96`
(exact run kill action). View run and View receipt remain read-only routes.
Preserve existing dry-run/confirmation and target checks; the dashboard adds
no automatic dispatch, tier routing, account reassignment or sign-in. A staged
announce must not be labeled pipe-acknowledged delivery.

## Existing source map and gaps

Paths and line numbers are an implementation starting point, not a claim that
all of these records already share one API or one observation timestamp.

| Surface / fact | Existing source at the inventory revision | Reuse or gap |
| --- | --- | --- |
| Roadmap navigation and count | `menubar/Sources/CommandemMenuBar/RoadmapTabs.swift:11`; `RoadmapView.swift:1949` and `:1964` | Three existing tabs; bare News count in Picker text. Preserve saved choices. |
| News fetch and badge refresh | `RoadmapView.swift:4230`, `:5271`; `ProjectNewsTransport.swift:96` | Exact-project `activity PROJECT --news-json --limit N`; existing manifest-watch tick, not a new badge timer. |
| News read ownership | `ProjectNewsReader.swift:28`; `ProjectNewsSessions.swift:61` and `:77` | Frozen displayed/staged snapshots and bounded shared visible subscriptions. Acquire/release rather than create a reader per region. |
| News document and visibility | `ProjectNewsRegion.swift:145`, `:180` and `:280`; `ProjectNewsVisibilityProbe.swift:29` | Existing native document and mounted visibility seams. Inline and detailed news must share publication rules. |
| Current unread policy | `ProjectNewsReadMarker.swift:36` and `:70`; `RoadmapView.swift:4401` and `:4417` | Per-project timestamp; non-maintenance rows newer than marker. Initial/explicit News selection currently marks viewed before publication. Proposed seen semantics below require a separate change. |
| News contract | `internal/contract/project_news.go:11` and `:57`; `cmd/commandem/activity_news.go:12`; `internal/activity/project_scope.go:26` | Retained snapshot, explicit coverage/older/limits. Event IDs can repeat; snapshot ID is an equality token, not a checkpoint. Exact-project failure is not a successful empty feed. |
| Shared project snapshot | `internal/snapshot/snapshot.go:140`, `:158`, `:468`, `:621`, `:790`; `internal/project/project.go:129`, `:159`, `:162` | Reuse Go merge/cache, Git, last action, approvals and saved monitor state. Session-write recency is not evidence of a currently running task. |
| Existing stream | `menubar/Sources/CommandemMenuBar/CommandemStream.swift:50` and `:78`; `internal/stream/stream.go:59`, `:144` and `:177` | Long-lived 3-second stream and coalesced monitor deltas. It does not already carry full per-project lane/account/task/news detail. |
| Live-lane ledger | `internal/chatlanes/chatlanes.go:37`, `:47` and `:74`; `cmd/commandem/announce_lanes.go:158` | `announce --lanes --json` exposes source state, project, agent, address, state and names. Ledger snapshot does not verify process liveness or delivery; no account binding exists in this revision. |
| Runs and tasks | `internal/agents/runs.go:161`; `cmd/commandem/agentq.go:751` and `:789`; `cmd/commandem/queuetimeline.go:67` | Durable run/project/task/account/source/phase. Local `queue --run ID --json` avoids fleet fanout; generic queue listing is not a cheap per-project polling API. |
| Receipts / last outcome | `cmd/commandem/agentq.go:1245`; `menubar/Sources/CommandemMenuBar/ReceiptsView.swift:140` | `queue --receipts --json`; link receipt by its real run identity and project, not temporal proximity. Missing metering is unknown, not zero. |
| Enforced managed capacity | `internal/agents/lock.go:27`, `:95`, `:108` and `:235` | Global live-holder capacity and separate interactive policy. Not an account-specific provider slot census. |
| Account usage | `cmd/commandem/usagefleet.go:25`, `:166` and `:383`; `cmd/commandem/usage.go:491` | `usage --fleet --json` has evidence, freshness, reset and account fields. Reuse local/cached evidence; never manufacture absent quota. |
| Inbox / needs you | `cmd/commandem/inbox.go:3`, `:146` and `:384`; `menubar/Sources/CommandemMenuBar/InboxView.swift:83` | Reuse canonical kinds/order/actions. Background `--no-prs` avoids the documented expensive fleet PR fanout; a user can explicitly open fuller review. |
| Activity | `cmd/commandem/activity.go:27` and `:104`; `cmd/commandem/activity_news.go:12` | General activity and typed exact-project News have different contracts. Do not change their existing JSON shapes to suit the dashboard. |
| Health and monitor | `CommandemHealth.swift:42` and `:55`; `CommandemMonitor.swift:3`; `internal/snapshot/snapshot.go:790` | Nonzero health can mean a valid failing report. Show saved monitor evidence from the stream; opening the dashboard must not launch new HTTP checks or fixes. |
| Git / workbenches | `internal/sources/git/git.go:25`; `internal/project/project.go:162`; `internal/snapshot/snapshot.go:1077` | Read existing Git projection and workbench counts. A workbench is not an occupied agent slot. |

Account-aware scheduling is a dependency, not a shipped dashboard capability.
The separate proposed `docs/design-account-aware-scheduling.md` is currently on
`agent/claude-acctsched-design` at `df6fac15944669f98a3123f788b09aaeeea2953f`,
Mission `m-4418f005`. Its Phase 1 (line 636; lane binding at line 326) proposes
account-bound lanes, stable owner-set handles and honest capacity disclosure.
Phase 2 (line 716) covers account-aware queue admission. Reuse those identities
when delivered; this design neither copies that Mission nor implements its
scheduler. Before that dependency, the dashboard can truthfully show unknown
account/slot fields. Account labels are non-secret profile names, never auth
paths or credential contents.

## News badge and seen contract

Render a real compact badge beside **News** and the inline heading: filled
capsule, tabular digits, accessible label such as `3 unread project updates`,
no badge for a known zero. Ground the style in the existing
`NotificationBadgeIcon` at `menubar/Sources/CommandemMenuBar/NotificationCenterView.swift:524`
(`99+` at line 529, filled capsule at line 541), rather than inventing another
count convention. Do not rely on color alone. A failed read retains
its last known count with stale/unavailable explanation; it does not become
zero. A bounded retained count is labeled `N+` when coverage cannot establish
a total. Grouped rows are counted as update groups, not individual commits;
explain that in the accessible description when grouping applies.

Unread eligibility remains non-maintenance project news using the canonical
Go classification, including unknown-classification rows. The inline list
must expose the same default scope; optional filters must not silently mark
hidden rows seen. No global or unrelated-project unread state changes.

**Seen means published and exposed, not requested.** Selecting News, restoring
a saved tab, background badge refresh, staging a new snapshot or failing a
fetch must not clear unread state. Only exposed rows from a successfully
published snapshot, or an explicit **Mark displayed updates seen** action,
advance the seen record. Arrival while reading remains unread until exposed;
viewing the top five never marks undisplayed retained rows seen. Updates that
arrive out of timestamp order or share an ID must not vanish from the badge.

The present timestamp marker cannot prove that stronger contract. In
particular, do not reinterpret `snapshot_id` as a cursor or assume `event.id`
is unique. Before implementing seen semantics, design and test a bounded,
versioned Go-issued observation/seen token that distinguishes ordered duplicate
occurrences and exposes retained-coverage limits. Keep existing activity JSON
unchanged; any News contract extension must be additive with legacy-default
controls. A token may acknowledge only observations it names, not authorize
routing or arbitrary writes. Loss of retained coverage remains explicitly
unknown; do not claim a lifetime unread total.

Persist seen state per exact project only on explicit exposure/action
transitions, coalesced as today; no per-row `@AppStorage` or render writes.
Migrate the legacy timestamp as a legacy seen floor, not fabricated occurrence
proof. Define tie, late-arrival, grouping-change and retention behavior in the
contract sample before choosing storage. Badge styling can be a separately
approved small unit retaining the current timestamp behavior; it must not be
advertised as delivering these stronger seen semantics.

## Data flow and rendering budget

Go remains the authority for project identity, state joins, urgency,
classification and capacity. Start with its existing snapshot/stream and
bounded source collectors. A proposed additive `commandem project-dashboard
PROJECT --json` object may be worthwhile if it prevents multiple client joins;
it is a proposal, not an existing verb. Give each section source status,
as-of/coverage, limits and its own unavailable reason. Resolve exactly one
project; never return unrelated fallback rows on a scope failure. Existing
`queue`, `activity`, `usage` and stream JSON shapes stay frozen.

One project controller owns subscriptions and generation fences. Reuse the
existing stream to invalidate relevant cached sections, coalesce concurrent
requests and keep at most one in-flight refresh with one pending intent.
A project change retires the old generation before publication. Foreground
visibility owns News acquisition; hidden/closed consumers release it. Reuse
saved account usage and monitor evidence rather than refresh provider sessions
or run checks on every stream tick. No per-agent, per-card or per-row polling
loops, no fleet queue/PR fanout every three seconds, and no automatic provider
or paid calls. Manual Refresh follows the same bounded pipeline.

The implementation sample must count actual subprocesses, cache hits,
publication frequency and work while hidden. Only after that sample may the
implementation choose a slower shared refresh interval for source facts that
have no invalidation signal. Do not claim a latency or CPU win from this
source-only design.

Follow `CLAUDE.md:2541`: the scrolled region renders as a **document**, not
composed SwiftUI rows in nested ScrollView/LazyVStack containers. Reuse the
Roadmap/News native document adapters and stable block/link identities. Keep
selection, find pins and reading anchor stable across coalesced updates;
new activity must not force the reader to the top. Bound summary material
(initial proposal: 8 tracker rows, 3 needs-you, 5 news, 3 next items), disclose
more results and navigate to the full documents. These are rendering budgets,
not permission to silently drop records or report truncated totals as exact.
Fixed navigation controls may remain SwiftUI outside the scrolled document.

## Delivery phases and RED-first acceptance

1. **Truthful project model.** Add a bounded read-only projection and fixtures;
   use unknown for unbound account/task/slot facts. Show RED for wrong-project
   joining, two same-provider accounts merged, stale lane treated as live,
   receipt attached to the wrong run and unavailable source treated as empty.
   GREEN must retain source state, explicit joins and legacy JSON bytes. Prove
   account Phase 1 integration separately when its source is delivered.
2. **One mounted Overview document.** Wire existing routes and bounded
   sections. RED-first mounted controls for project-switch late completion,
   unread/staged arrival, long-document scrolling and selection/anchor
   retention. Use test-owned offscreen windows and synthetic data; capture
   narrow and wide layouts. Verify keyboard/AX access and existing action
   authorization. Include observed-model/Unknown and disabled Steer/Stop
   controls for unbound or unauthorized identities; prove Stop never selects
   a project-wide target. Measure refresh work visible versus hidden before scaling.
3. **Badge and seen semantics.** A style-only badge may be reviewed separately.
   For the stronger contract, validate a small opposed token/retention sample
   first: duplicate IDs, equal/late timestamps, grouped rows, omitted older
   rows, background refresh, failed publication and project isolation. Mounted
   exposure must be the production callback. Then qualify with normal project
   gates and one independent review per gate; no focused-as-full claim.

All phases require owner approval of this design before product edits. No
new scheduling authority or account reassignment is part of these phases.

## Open decisions and limits

- Approve the proposed Overview-first policy only for projects without a saved
  choice, or retain the existing global default until explicitly changed?
- Is an owner-requested style-only News badge worth delivering before the
  versioned seen contract? It would retain the documented legacy timestamp
  behavior, not solve read acknowledgements.
- Approve a versioned News observation token after the small contract sample;
  its occurrence/group/retention rules are unresolved, not proven by this doc.
- Account slot truth waits on `m-4418f005` Phase 1 and configured/enforced
  account limits; absence of that work must remain visible as unknown.

Confidence: the source locations and current gaps above are verified by
read-only inspection. The layout, budgets, default and token contract are
proposals. No production, unread badge, scheduler, transport, owner settings
or live UI was changed; no build, native gate, benchmark or live capture ran
for this design checkpoint.

## Owner-approved implementation, 2026-11-02

The owner approved this design and the new-project Overview default through the coordinator. Explicit saved project choices remain respected. The style-only News badge has shipped separately; stronger seen semantics above remain a later contract unit. Dashboard and planning are the top priority for the Thursday 2026-11-05 demo.

Phase 1 now builds the bounded read-only Go projection. Account slots remain Unknown until account scheduling Phase 1 supplies real bindings and limits; that work does not block the dashboard. Source unavailable, observed ledger state and verified runtime state remain distinct. Phase 2 will mount the Overview as one native document using the same model. Neither a source checkpoint nor fixture evidence is a demo-readiness claim.

## Task display preview implementation addendum, 2026-11-02

A real read of the first qualified Go candidate returned valid JSON but made the entire Agent tracker unavailable at its 64 KiB section guard. The input sources were available. A later content-free reconstruction of the selected stored rows measured 82,847 encoded bytes, of which copied task text contributed 78,225 bytes (94.4%): recorded tasks and repeated completed-task descriptions carried full multi-kilobyte prompts. The agent ledger and run store changed between the two observations, so that reconstruction is not the original response's exact pre-guard wire size. No task text or lane identities are needed to explain the mechanism.

Bound only the descriptive `current_task`, `recorded_task` and last completed task to the first 256 UTF-8 bytes at a valid rune boundary. When shortened, append ` … [preview; N UTF-8 bytes total]` using the original stored text's byte count. Preserve short strings, nullability, exact identities, join rules, recorded-versus-current task meaning, stored source bytes and receipt reason. Do not infer a shorter title or raise the section/response budgets. The native presenter must keep the per-field preview notice visible rather than hide it behind its own line limit.

This keeps task display useful while retaining the existing fallback for oversized identity or other source fields. The task contribution remains bounded even when JSON escapes control characters; a UTF-8 byte cap is not mistaken for a JSON wire-byte cap. RED-first acceptance uses synthetic task-shaped data at the observed scale, with healthy, Unicode/control-character and oversized-identity opposites. Original qualification and read evidence remain retained; the new source requires fresh qualification. This addendum is not a shipped UI or owner-runtime acceptance claim.

## Visual Overview rebuild, 2026-11-05 (owner approved)

Trigger: the owner called the document-based Overview "nearly all white text with barely any useful info", with "no widgets or graphics or visualizations". A prototype was approved with six fixes and then built as the live tab. The scrolled region is now composed cards (vitals, rows, meters, two charts) rather than one text document. That reverses the document rule for this pane on purpose; the probe that compares the two is `ProjectOverviewProbeTests`, and its numbers are in the commit that landed it.

Note on order: the affordance ledger below was requested before code. Code was written first and the ledger was reconstructed from the removed `ProjectDashboardRegion` and `ProjectDashboardPresentation` source, so treat it as a checked inventory, not a design that preceded the work.

### Affordance ledger: what the document page offered and where each thing went

| Old page offered | Now |
| --- | --- |
| Header "Overview" with a one-line status ("Saved records, not live status", refreshing, previous observation) | One header line: "Saved data, read Nm ago" (the collection time). A first-load spinner only. A failed refresh keeps the page and shows a red retry line. |
| Refresh button (`project.dashboard.refresh`) | Kept, same identifier, same controller path. Also reloads the extra sources. |
| Git summary line (branch, saved tree, changes, ahead, behind) | Uncommitted tile (opens Diff), Ahead/behind tile (no existing route, so none), branch beside the title. |
| Health source line | Folded into the single "Saved data" line; Health card keeps only monitor and workbenches. |
| Find in Overview with previous/next and Cmd-F (`commandemRoadmapFind`) | Kept as a filter: the field keeps matching rows and hides the rest. Previous/next were match navigation inside one text document and have no meaning for a filtered list, so they are gone. Cmd-F still focuses the field. Vitals and charts are not searched. |
| Needs you: up to three items, reason, "Open Inbox" (always disabled) | Rows in the core's real shape (kind, title, detail, ref). One action per row: approval opens Inbox approvals, plan opens Agent runs, run/blocked/killed opens Run Reports for that run. An unknown kind gets no action. Empty is one quiet line. |
| Agent tracker rows, "Open existing lane" (always disabled), Steer and Stop (unavailable) | Agents card. Lane rows offer "Open chat" (the project's chat tab; the exact lane is not bound). Finished rows with a receipt offer "View report". Steer and Stop stay unavailable: the core still reports no verified target or authority, and this page adds none. |
| Now / Next with "Open Missions" | Missions card: now and next with real task meters, an "Open Missions" link, and every row opens the Missions tab. Opening one specific Mission has no existing route, so rows open the tab. |
| Project news with "Open News" and "Showing N of M+" | "What changed" card with finished runs first, then news; maintenance commits collapse to one line; "Open News" kept; the News tab's unread count is shown (read state is still set only by the News tab). |
| Health with "Open Health" (always disabled) | Health card: monitor (opens Monitor) and workbenches. Checks and Git are tiles. |
| Per-section source notes (stale, missing, invalid, unavailable) | A source that is not available collapses to one line with its reason; a stale section says so. Unknown is never drawn as zero. |
| Text selection and scroll anchoring across updates | Not kept: composed views do not select across rows, and a refresh rebuilds only when the data changed. Row text is still copyable per row. |
| Accessibility identifiers `project.dashboard.region/refresh/find` | Kept. |

### Agents and live state (fix 1)

A run is Running only when the core verified its worker's PID and recorded birth time. Chat lanes now have a separate additive `app_owned_state` observation: the owner and proxy are both alive with their recorded birth times, and the OS parent relationship still matches. Only then do the app's turn-boundary `busy`/`idle` observations render as Working/Idle (or Waiting on you for a pending approval). `last_turn_end` is optional and rendered as an age when available; a task is shown only from an actual reported current or recorded task. This is a point-in-time observation, not tool progress or delivery authority. Missing, recycled or mismatched identities remain Unknown, explained once in the card header rather than repeated ledger jargon in every row. A different viewing app does not rebind another live app's lanes. No hot chat text is subscribed to or read by a card body.

Finished runs older than 24 hours, or with no finish time, collapse to one line and are not counted as agents. Existing clients ignore the new optional fields; run worker `live_verified` keeps its existing meaning. No slot capacity or account limit is inferred from these states.

### Verified (fix 2)

"Verified" is a passed outcome gate and nothing else. The Go core classifies each receipt (`debrief.ReceiptVerdict`, built on the same gate reading Debrief uses) and `queue --receipts --json` adds a derived `verdict` per receipt. The tiles, chart and badges all read it. A passing plain verify command or `--until` command reads Unverified with the note "Verify command passed (not an outcome gate)"; a vacuous gate reads Unverified with "Vacuous gate (no real change)". Debrief itself is unchanged: its gate state is "passed" for a verify command too, with its source named; the stricter rule is expressed by requiring source `outcome_gate`.

### Receipt titles (fix 4)

New receipts carry an optional `title`: the bound Mission's title, else the first non-empty line of the goal, redacted and bounded to 120 runes, with no model call. A receipt written before this has none and keeps the earlier wording. The goal's first line is often an environment preamble; the Mission title is preferred for that reason and is only available when the run was bound to a Mission.

### Run outcomes chart (fix 5)

The chart is drawn only when runs span at least 3 different days. In the saved receipts, 1 of 42 projects meets that; the next busiest has 3 runs on 2 days. Below it the card is one line with the counts.

### Tiles and links

The Tokens tile is a slot that reads Unknown until the all-agents total exists; `tokens` `total.usage` is Claude main sessions only and is never shown as the project's tokens. Existing routes only: Tokens opens the Usage pane (it opens on the selected project's own provider; it cannot be scoped or scrolled to the project), Uncommitted opens the Diff tab, Missions done opens the Missions tab, Runs opens Run Reports with this project in the filter (a one-shot `pendingReceiptsFilter` was added beside `pendingReceiptsRunID`), Checks opens Monitor on its Projects scope (not scoped to one project). Ahead/behind has no obvious existing route and has none.
