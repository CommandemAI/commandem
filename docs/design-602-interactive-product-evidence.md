---
mission_id: m-c9a15695
---
# Mission 602: Make interactive reliability and product value measurable

Status: implementation underway. This document is the editable design body for the Mission.

## Trigger

The Matrix routing plan exposed one narrow measurement gap: suggestion surfaces
have no complete eligible-to-sent funnel. A wider audit found the same pattern in
several interactive subsystems. Commandem records unattended execution, receipts,
policy, context manifests, automations, auto-continue outcomes, and experiments
well, while many user-facing paths are represented only by transient view state,
free-form diagnostic logs, or the final result.

This matters for release decisions. A pairing attempt that ends in “pairing
failed,” an approval that disappears, or a chat that eventually recovers can look
successful in final state even when the interaction was slow or confusing. We
need enough local evidence to reproduce those failures and measure whether fixes
help, without collecting prompt content or inventing a remote analytics service.

## Evidence audit

| Surface | Evidence today | Missing decision evidence | Priority |
| --- | --- | --- | --- |
| Unattended runs and receipts | Run state, receipt, policy, context, cost, gate, and Replay records | No new generic store needed | Covered |
| Automations | Revisioned evaluation/effect history with outcome and error | Later: evaluator latency and duplicate/missed firing checks, only if field evidence asks for them | Covered |
| Auto-continue | Bounded `autocontinue_outcomes.jsonl` with source, decision, result, tool use, and duration | No duplicate instrumentation | Covered |
| Matrix transitions and suggestions | Mission 600 defines stage timings, transition manifests, and a suggestion funnel | Implement Mission 600 contract; do not redefine it here | In progress |
| Interactive chat turns | Free-form `chat_events.log`, optional switch timing, provider transcripts | Stable turn identity; queued/sent/ready/first-output/final timing; held/retried/dropped outcome; provider/account/model attribution; reconnect and history-reconciliation outcome | P0 |
| Approvals | Pending registry stores request metadata; resolved cards are removed; policy logs cover some automatic decisions | Request-to-decision latency, decision source, allow/deny/timeout, selected duration/scope, grant reuse, repeated-prompt rate | P0 |
| Mobile | Server endpoints and on-device OSLog; manual physical-device test notes | Pair attempt outcome/reason, reachability/reconnect, refresh latency, message send/result, approval visible-to-decision timing, client-perceived timeout | P0 |
| Notifications and board attention | Shared current-state store and read/dismiss mutations | Delivered/opened/actioned/dismissed/expired funnel, time to action, stale/duplicate notification rate, originating evidence identity | P1 |
| Voice | OSLog for authorization/start/transcript/error | Start-to-final latency, no-speech/error/fallback, wake phrase match, preview-to-confirm/cancel, execution outcome, TTS completion/cancel | P1 |
| App responsiveness | Strong incident diagnostics (`render_storms.log`, pane breadcrumbs, switch timing) | Release/build attribution, launch-to-usable, pane-load latency, sustained CPU/memory pressure, termination/crash/recovery outcome | P1 |
| Plan, Week, and roadmap | Durable mutations, run links, and rollback behavior | Commitment carryover, planned-to-started-to-done transitions, estimate/elapsed calibration, block duration, reprioritization churn | P2, validate first |

The audit is based on repository contracts and source inspection, not production
population statistics. It proves that fields are absent or non-durable; it does
not estimate how often users encounter each problem.

## Boundary: extend Replay, do not build another analytics product

Mission 527 already defines an additive causal projection over source records.
This Mission adds the missing interactive source records and a small inspection
surface; Replay remains the normalized read model. Existing stores stay
canonical for run receipts, policy, automations, quota, context, and Matrix.

Use a versioned `InteractionEvent` envelope for the uncovered paths:

- stable event ID and schema version;
- event family, stage, outcome, failure class, and observed time;
- stable project, session, turn, transition, approval, device, notification, or
  Mission references when known;
- stable run identity when the interaction belongs to an unattended or queued
  run; interactive chat normally joins through its provider session identity;
- provider, account-profile ID, model, effort, surface, and source when relevant;
- wall-clock time for joins and monotonic elapsed milliseconds for latency;
- parent event ID and attempt number for exact lifecycle reconstruction;
- content-free sizes or coarse buckets where magnitude matters; and
- producer, privacy mode, redaction state, and capture error.

Producer-local journals may use separate files when multiple processes would
otherwise append unsafely. Replay normalizes them by schema and identity. Do not
force Swift, Go, and iOS into an unsafe multi-writer file merely to claim there is
one store.

Replay joins an interaction row only when its exact `run_id` matches the replayed
run or its exact `session_id` matches that run's provider session. Project,
provider, and Profile are additional conflict filters. Project plus wall-clock
time is never a join key: temporal proximity cannot prove that an interaction
belongs to a run. Invalid and duplicate journal rows are excluded and exposed as
explicit Replay limits rather than disappearing or breaking the projection.

## Event families

### Chat turn lifecycle

Record `eligible`, `queued`, `submitted`, `provider_ready`, `first_output`,
`completed`, `held`, `retried`, `cancelled`, and `failed` with one stable turn ID.
Capture queue wait, first-output latency, total duration, retry count, and the
reason for a hold or failure. Attribute provider/account/model/effort from the
actual route, not the picker label. A history reconciliation event records counts
and outcome only; it never copies transcript text.

Chat lifecycle hooks overlap the lane owned by Mission 571. Design and reader
work may proceed independently, but writers in `CommandemChat.swift` or restart,
transcript, session inventory, and pending-send code require an ownership
announcement and review before implementation.

### Agreed macOS chat hook map (Mission 571 owner, 2026-09-27)

Claude owns the `CommandemChat.swift` emit calls; Mission 602 owns the envelope,
Swift journal, Go reader, and Replay projection. These are read-only observation
points and must not introduce a restart path or change pending resend, readiness,
or transcript behavior.

- `eligible`: `send()` entry for a non-auto, non-mention turn. `turn_id` is the
  user `ChatMessage.id`, attempt 1; source is `composer`, `auto_continue`,
  `restored`, or `announce`.
- `queued`: `send()` while busy (`busy`), RESPAWN-ON-SEND (`respawn`), or the
  `routeTierTurn` restart (`tier_route`, with generation as `transition_id`).
- `held`: every queued bubble moved by `enterQuotaHold` or
  `freezeQueuedIntoHold`, plus `send()` under quota hold. Reason is the hold
  kind; `resets_at` is the known reset.
- `submitted`: the stdin write after every guard. Capture requested model,
  requested effort, and account from `lastStartArgs`.
- `provider_ready`: `case ready`; a turn drained by `pendingResend`/`ready`
  uses that readiness event.
- `first_output`: the first delta, thinking, or tool event while busy for the
  active turn. `elapsed_ms` uses uptime since submitted.
- `completed`: `case result`, with duration, turn count, output-token bucket,
  and categorical reason.
- `retried`: `dispatchHeldSends`, `applyRestoredUnsentIfAny`, or quota resume;
  increment attempt and point `parent_event_id` to the held/failed event.
- `cancelled`: `stop()` while busy; reason is `user_stop`, `quit`, or `restart`.
- `failed`: `case error`; class is only `capacity`, `transport_eof`, `stall`,
  `auth`, or `other`, never error text.
- `history_reconciled`: KEPT, MERGED, REPLACED, or EMPTY-REPLAY branches with
  preload, replay, and kept counts only.

Attribution uses the actual observable route: provider from `capabilityProvider`
after hello, resolved model from `sessionModel`, account from `lastStartArgs`,
and requested effort in `requested_effort` because no resolved-effort signal
reaches the app. `observed_at` is wall time; `elapsed_ms` is a
`ProcessInfo.systemUptime` delta. `incognitoActive` emits nothing. The macOS app
is the only chat-family producer and writes
`<support>/interaction_events.jsonl`, mode 0600, bounded and idempotent by
`(event_id, stage, attempt)`.

### Approval lifecycle

Record request, presentation, resolution, expiry, and grant reuse under the same
confirmation ID. Resolution includes allow/deny/timeout, authenticated decision
source (desktop chat, notification, mobile, policy, or provider), selected scope,
and elapsed time. It does not persist tool arguments, diffs, reasons, or policy
patterns; those remain in their existing protected sources. A registry removal
must not erase the lifecycle measurement.

Useful release metrics are median/p95 decision latency, timeout rate, repeated
requests for the same content-free action class, and reuse rate by scope. They do
not determine whether a user’s security choice was “correct.”

#### Implemented approval contract (2026-09-27)

The Go proxy is the lifecycle producer for Claude, Codex, Gemini, local models,
and custom API profiles. Each provider adapter records the final decision only
after its own decision seam accepts it; the shared registry bridge publishes
cards but does not guess outcomes. Automatic policy denies/allows and reused
grants use the same lifecycle as human decisions. macOS decision surfaces pass
fixed categories (`notification`, `home`, `inbox`, `approval_inbox`,
`command_palette`, `app_menu`, or `macos_app`); paired iOS requests pass
`mobile`; generic authenticated HTTP clients remain `web_api`.

Account Profile identifiers are HMAC-pseudonymized with a per-install 0600 salt
before persistence, and custom API provider labels collapse to the `api` family.
Swift and Go share the same `interaction_event_salt`, algorithm, and identity
version. Its first creation is cross-process create-once (`O_EXCL`); losing
producers reread the winner so a fresh-install race cannot fork join identities.
The asynchronous Go writer has a bounded queue; saturation produces a later
content-free `capture_error/queue_full` row with the exact dropped count rather
than blocking a decision. The report exposes request/presentation/decision
counts, p50/p95 latency, timeout rate, decision source, grant reuse by scope,
same-action-class recurrence, and dropped capture rows. “Same action class” is
deliberately named as a coarse recurrence signal; it is not evidence that two
commands or file changes were identical.

Deterministic coverage now proves manual and automatic outcomes for all five
provider families, source propagation from macOS and iOS transports, incognito
zero-write behavior, pseudonymization, queue-loss projection, and content-free
schema validation. The mobile half of this delivery slice remains open until an
on-device journal and a physical iPhone join prove the phone-observed timing and
server receipt agree.

### Mobile reliability

Measure two perspectives because the server cannot infer the phone’s perceived
outcome from a successful HTTP write:

- Mac/server: pair preflight, pair exchange, authentication, endpoint duration,
  response class, stream close, and approval delivery; and
- iOS: scan/manual entry, pair result, reachability transition, refresh/send
  result, response latency, approval presentation, tap, and confirmed receipt.

The iOS journal stays on the device. A diagnostic export or paired-device sync of
content-free rows is explicit and visible; failures before pairing must remain
inspectable without a Mac connection. Device identity is a random local install
ID, never an Apple ID, device name, network address, or hardware serial.

### Notifications and voice

Notifications record lifecycle and action, joined to the originating stable
evidence ID. Clearing a row is an outcome distinct from opening or acting. Voice
records authorization state, recognition timing/result class, wake-phrase match,
preview decision, command execution result, and playback result. Never record raw
audio, transcript text, spoken command text, or notification body.

#### Notification lifecycle foundation

The macOS producer now hashes the stable notification/observation identity before
writing and records only a fixed kind, surface, stage, action class, outcome, and
failure class. Native delivery records `submitted` only after UserNotifications
accepts the request; the osascript fallback records an attempted submission. A
one-shot check 400 milliseconds after native acceptance records `presented` only
when UserNotifications returns the exact request in its delivered Notification
Center set. This proves Notification Center availability, not background-banner
visibility. Foreground delegate presentation and an in-app row that remains
rendered for 400 milliseconds are the other observed presentation seams. Native
activation records `opened`; a registered custom-dismiss category records a
user clearing the native notification as `acted/dismiss`; in-app buttons record
one of a bounded set of actions. Clear All and board mark-read record `cleared`,
with a separate acknowledgement failure if the durable source rejects the
mutation.

Every native post invocation also records a numbered `requested` attempt in an
app-lifetime, 2,048-identity bounded counter. Repeating the same hashed identity
produces attempt 2+, so duplicate-request rate measures product requests rather
than guessing that macOS displayed two banners. Private-retention requests never
enter the counter and therefore cannot affect a later Standard-mode ordinal.

`commandem metrics --family notification` reports submissions, observed
presentations, opens, actions, clears, suppressions, failures, and action/source
groups. It now also reports duplicate request attempts, exact identity+attempt
submission-to-open and presentation-to-action p50/p95 latency, and accepted
native submissions still lacking an observed open/action/clear after 24 hours.
That last field is named stale/unresolved: absence of a response cannot prove OS
expiration or distinguish every system/user removal route. osascript attempts
are excluded from this native-staleness denominator. The denominator is scoped
to `(notification_id, attempt)`: a later duplicate request cannot replace an
older accepted attempt or use its own resolution to hide that older unresolved
attempt. Notification title, body,
project, reference, URL, and policy pattern are excluded. Project privacy mode is
resolved before append, and Strict or Incognito writes no row. Background-banner
visibility and OS expiration remain unclaimed because no callback proves them.

#### Voice lifecycle foundation

The macOS voice path now emits one content-free lifecycle across microphone and
speech authorization, on-device capture, recognition, wake-phrase matching,
deterministic or local-Apple mapping, visible command preview, explicit manual
or spoken confirmation, command result, and system speech playback. Capture and
command stages retain one random local evidence ID; each playback is bound to
the exact `AVSpeechUtterance` instance so a late cancellation callback cannot
complete or cancel a newer utterance. Funnel rates join those identities rather
than divide unrelated aggregate counts.

The allowlist contains only fixed surfaces, sources, outcomes, failure classes,
and command kinds. Raw audio, transcript or command text, project and microphone
names, speech voice identifiers, and provider content are excluded. Project
privacy mode is resolved before append, and Strict or Incognito writes no row.
This slice does not claim acoustic quality, word accuracy, or user intent; the
observable result classes measure product reliability without retaining the
material that was spoken.

#### Suggestion rating completion

After a suggestion-backed human send, the composer offers one compact rating
prompt with the schema's fixed `useful`, `distracting`, and `stale` outcomes.
The prompt retains only the suggestion lifecycle identities needed to join the
rating to its impression and send. The suggestion text is cleared before that
state becomes observable, and neither the sent text nor the suggestion text is
written to the interaction journal.

Rating, dismissing, selecting another suggestion, or sending a later manual
message consumes the prompt. Dismissal deliberately emits no rating, so absence
remains distinct from a negative response and one send cannot produce duplicate
ratings. These rows measure the user's explicit categorical assessment of the
suggestion; they do not prove task success or model quality.

### App responsiveness

Keep the existing freeze instruments as the detailed incident source. Add a small
release-attributed lifecycle for launch, first usable project, pane load/switch,
resource-pressure episode, graceful termination, and recovery after abnormal
termination. This lets us distinguish “eventually rendered” from a slow or
crashing path and compare a fix across builds. Prefer MetricKit/signposts and
existing bounded logs where they provide the field; do not poll CPU or memory on
every frame.

#### Implemented responsiveness lifecycle foundation (2026-09-29)

The primary macOS app now records one content-free `app` lifecycle attributed to
the bundle's stamped semantic version, build ordinal, and Git revision. Startup
records process launch, AppKit launch completion, and the first project pane
whose render transaction commits. The existing project-selection and
`ProjectViewState` tab seams start switch/load attempts; the existing detail-root
render seam completes them on the next main-queue turn, so latency includes the
layout transaction. Project names, paths, window identity, pane content, and
freeze details never enter these rows. Started and ready counts remain separate,
and latency includes only exact-ID joined pairs, so a missing completion cannot
improve the cohort.

Resource evidence is event-driven: Dispatch memory-pressure notifications and
ProcessInfo thermal-state changes open and recover bounded episodes. There is no
per-frame CPU or memory polling. `RenderWatch`, `SwitchProbe`,
`render_storms.log`, and hang samples remain the detailed incident sources and
are neither copied nor re-emitted.

A mode-0600 launch marker is written only in Standard privacy mode. AppKit's
termination callbacks mark a graceful exit and synchronously drain only the
final queued lifecycle row. A later singleton owner that finds an unclosed prior
marker records `recovered/abnormal_previous`, attributed to the affected prior
build; the marker contains only random launch identity, release identity,
timestamp, and the clean-exit bit. Global Strict and Incognito modes persist
neither the marker nor app-family events; project/pane private modes suppress
and discard their correlated pane evidence. Test/snapshot/soak processes are
excluded.

`commandem metrics --family app` groups release cohorts and reports started vs
ready launches, project switches, pane loads, pressure episodes/recoveries,
graceful terminations, abnormal recoveries, and p50/p95 joined latency. This
foundation proves schema, privacy, exact joins, and compiled lifecycle wiring.

`commandem metrics --verify-installed [--json]` is the read-only field gate for
the installed release. It reads only the outer release fields from
`/Applications/Commandem.app/Contents/Info.plist`, exact-matches semantic
version, build ordinal, and Git revision against the local app cohorts, and
requires observed `launched`, `launch_ready`, and `first_usable` stages. It
exits nonzero with fixed `unavailable`, `pending_normal_launch`, or `incomplete`
states and names the missing stages; it never opens or restarts the app. The
2026-09-29 baseline found installed `1.1.0` build `2834` at revision
`aaf23f10`, with app coverage `no_data` and all three required stages missing.
That is a pending verification result, not a reliability claim; the same one
tap gate can close it after the owner's next ordinary launch.

The lifecycle still does not claim CPU utilization, MetricKit diagnostics,
crash-stack attribution, background notification banners/expiry, or causal
linkage from a pressure episode to a freeze; those require live post-release
evidence or an additional convicted seam.

### Planning outcomes

Do not instrument every edit. Start with a small opt-in research projection from
already-durable roadmap transitions: committed, started, blocked, carried over,
and done. Measure system usefulness at aggregate level, not individual worker
productivity. Add mutation events only after a named product decision cannot be
answered from the durable roadmap history.

#### Implemented read-only projection (2026-09-27)

`commandem metrics --planning <project> [--week YYYY-Www] [--json]` reads two
existing local sources and writes nothing:

- committed `commandem.toml` versions provide stable Mission-id transitions
  into `now` and `done`, plus priority-field changes; and
- the mode-0600 `weeks/<ISO-week>.json` snapshot provides current commitments
  and explicit `rolled_from` carryover.

The projector includes the last pre-week roadmap snapshot as a baseline, ignores
uncommitted working-tree bytes, excludes historical Missions without durable
ids, and emits only Mission ids—not titles, Notes, comments, task text, commit
messages, authors, paths, or diffs. It does not upload content or rank workers,
agents, providers, or projects.

Availability is part of the result rather than a footnote. Started, done, and
reprioritization are available only when both a baseline and in-window committed
snapshot exist; id-less historical rows make them partial. Commitment is partial
because an uncommit overwrites the Week snapshot, so only current durable
commitments—not every commitment action—are reconstructable. Carryover is
available from explicit `rolled_from`. Blocked and elapsed are unavailable:
dependencies and ask states do not prove a blocked interval, and roadmap history
contains no work-start/work-stop clock. No new mutation journal is justified by
this slice.

## Privacy and integrity contract

- Local only by default. No vendor telemetry endpoint and no silent upload.
- Incognito persists no interaction events. The UI and CLI disclose that gap.
- Never store prompt, response, transcript, tool arguments, diff, file path,
  notification body, audio, contact/account address, device name, or IP address.
- Store stable random IDs or keyed digests where joins are necessary. Avoid a
  digest of low-entropy sensitive text that can be guessed offline.
- Files are mode 0600, corruption-tolerant, capped by lines and age, and expose
  dropped/corrupt counts. Default proposal: 30 days and 20,000 rows per producer;
  validate volume before freezing it.
- Every event append is best-effort and must never block chat, approval, pairing,
  notification, or voice behavior.
- Lifecycle stages are idempotent by `(event_id, stage, attempt)` so retries do
  not inflate denominators.
- Eligibility and presentation denominators are required. Click-only metrics are
  not evidence of adoption or value.

## Metrics and claims

The first local report should answer operational questions, not rank people or
models:

- Which interactive paths fail or time out, by release and failure class?
- Where does latency accumulate: queue, provider readiness, first output,
  decision, refresh, or reconnect?
- Are approvals repeatedly asked after a broader grant should have applied?
- Do mobile clients observe the same outcome the Mac recorded?
- Are notifications opened, acted on, cleared, or merely left stale?
- Do voice previews reach confirmed execution, and where do they fall out?
- Which builds regress launch, pane readiness, resource pressure, or abnormal termination?
- For Mission 600, are suggestions actually presented, inserted, edited, sent,
  and rated, with cost and latency attached?

Allowed claims describe observed transitions and latency. “A model is better,”
“a suggestion caused task success,” or “a user is productive” requires a frozen
experiment with a task outcome and control; these events alone cannot support it.

## Delivery slices

1. **Contract and inspector.** Define the envelope, privacy allowlist, retention,
   idempotent writer fixtures, and a read-only `commandem metrics --json` report
   that exposes coverage and missing producers. Project it into Replay by stable
   identity. Do not instrument a surface yet.
2. **Release reliability.** Add approval and mobile lifecycles first, because
   their current final states erase timing and source ambiguity. Verify with a
   physical iPhone as well as deterministic fixtures.
3. **Interactive turns.** Add provider-neutral chat lifecycle writers after the
   Mission 571 owner reviews the hook points. Validate send-to-first-output,
   held/retry, reconnect, and model/account attribution across Claude and Codex.
4. **Product interaction.** Reuse Mission 600’s suggestion funnel, then add
   notification, voice, and release-attributed responsiveness summaries. Do not
   duplicate its event definitions or the existing freeze breadcrumb logs.
5. **Planning study.** Derive the minimal Plan/Week report from roadmap history;
   add new writes only for an unanswered decision.
6. **Workspace integration.** Let Replay and Experiments filter these events,
   compare release cohorts locally, and export a redacted diagnostic bundle.

### Implemented Replay and diagnostic projection (2026-09-27)

Replay and `commandem metrics --export <path>` now consume the existing Go and
macOS producer journals through one bounded reader. Replay keeps the existing
exact `run_id`/`session_id` join and identity-conflict checks; it does not infer
a join from project or time. Duplicate keys are suppressed across producer
files, while corrupt rows, duplicates, expired rows, byte truncation, and row
truncation remain visible as limits instead of becoming silent absence.

The diagnostic bundle contains only validated `InteractionEvent` fields. It
drops unknown JSON fields, applies a fresh per-export HMAC identity namespace to
every join identifier, redacts known secret token shapes from categorical
fields, and never emits the HMAC key. A recipient can reconstruct joins inside
one bundle but cannot correlate identities between exports or recover the local
project, session, Profile, notification, device, approval, or Mission identity.
The CLI refuses stdout so the atomic destination can be enforced as mode 0600.

The frozen local bounds are 30 days, the newest 20,000 validated events and
8 MiB read per producer, and the newest 5,000 matching events per export by
default (explicitly configurable from 1 through 20,000). Go and macOS producers
prune decodable rows older than 30 days on their next append while preserving
corrupt rows until the volume cap can report them. The existing macOS 1 MiB
physical journal cap and the Go 20,000-row physical cap remain in force; no new
event store or speculative write was added.

Deterministic gates cover a content canary embedded in an unknown field, a
secret-shaped category, per-export pseudonyms, cross-producer duplicates,
corruption, expiry, a 21,000-row volume soak, private file mode, and Replay's
exact identity join. These prove bounded/redacted local projection behavior;
they do not prove release-cohort comparisons, Experiments filtering, or every
producer family, which remain later Mission work rather than claims of this
slice.

## Acceptance evidence

- A deterministic fixture reconstructs each measured lifecycle from eligibility
  or request through terminal outcome with no timestamp-only joins.
- Incognito produces zero persistent rows; content canaries never appear in any
  journal, report, Replay projection, or diagnostic export.
- Duplicate callbacks and retries do not inflate attempts or completions.
- Corrupt/truncated rows degrade to explicit missing-evidence counts and never
  break the interaction being measured.
- Approval evidence distinguishes a physical mobile tap, desktop decision,
  policy decision, and timeout, and preserves request-to-decision latency after
  the pending card is removed.
- A physical iPhone check joins phone-observed send/approval outcomes to the Mac
  server outcome and visibly reports disagreement.
- Claude and Codex turns report the actual provider/account/model/effort and
  send-to-first-output latency without reading transcript content.
- Suggestion reporting includes eligible, presented, inserted, edited bucket,
  sent, dismissed/abandoned, and rated denominators as defined by Mission 600.
- Retention and file-mode tests pass; a volume soak demonstrates bounded disk and
  negligible interaction latency overhead.

## Explicit non-goals

- Remote product analytics, advertising attribution, or employee surveillance.
- A second general event store for runs already covered by Replay and receipts.
- Raw interaction content or inferred sentiment.
- Model/provider leaderboards without controlled task outcomes.
- Instrumentation changes inside Claude’s active chat lifecycle lane without
  coordination.

## Queued reporting slice, 2026-10-04 (item 2 of 4)

Owner request: queue reliability reports after unified messaging history.
Inventory existing producer/reader coverage first, then expose a compact read-only
report over the canonical journals: approval decision delays and sources, mobile
pair/reachability/send failures, voice capture/command/playback outcomes, and
release-attributed responsiveness. Separate absent producers, invalid rows,
missing endpoints and unknown timings from measured zero. Publish denominators,
observation windows and sample counts; never estimate success rates from only
completed events. Do not claim acoustic accuracy or physical-device reliability
from synthetic fixtures. Existing notification/chat lifecycle and active
experiment owners must be consulted before new producer edits.

Acceptance: deterministic report fixtures with incomplete lifecycles, duplicate
rows, invalid rows, clock anomalies, unknown builds and Strict/Incognito controls;
verify privacy, latency summaries and CLI/native agreement where both expose the
same evidence. Required local tests and any changed native screenshots must pass.
Physical-device findings remain explicitly pending when no device evidence exists.

### Reliability report criteria frozen before fixtures, 2026-10-04

Expose `metrics --reliability` as an additive read-only aggregate. Reuse the
existing bounded, deduplicated 30-day journals; do not create another telemetry
store. Every metric names its start/terminal stages and counts starts, exact
joined completions, incomplete lifecycles, orphan terminals, ambiguous joins,
clock anomalies, outcome classes and latency samples. Missing timing is null,
not zero. Rates use all observed starts, including incomplete lifecycles.
Report source missing/read-failed status and retention/corruption/volume limits.

Discriminating criteria: two starts with one success give 1/2, not 100%; a
terminal without its exact start gives no rate/sample; differing routes or
multiple terminal stages cannot be joined; inverted/future clocks do not
produce a latency or successful completion; missing elapsed timing is unknown.
Known monotonic elapsed values yield the expected p50/p95. Duplicates and invalid
rows are reported by the existing loader. App timing remains grouped by exact
version/build/revision with unknown attribution stated. Strict returns aggregates
without IDs/bodies; Incognito returns a suppressed report without reading files.
Synthetic mobile records verify reporting only, never real-device reliability.

### Reporting implementation and causal evidence

`metrics --reliability [--family approval|mobile|voice|app] [--json]` reads the
canonical bounded journals and emits aggregate counts only. Use `--report-privacy
strict` for the same identifier-free aggregate, or `incognito` to suppress reads.
It refuses export/planning/installed-verification combinations rather than
silently changing semantics. Requested/finished pairing, reachability and mobile
stream endpoints are matched by exact lifecycle/attempt; app readiness is grouped
by exact release. Contradictory known route metadata, multiple endpoints, future
observations and reversed wall/elapsed clocks cannot become valid completions.
Latency uses producer elapsed differences and publishes sample/unknown counts;
unknown builds never contribute timing. Rates include incomplete starts.
Approval source labels remain labels; an expired default-Allow is a timeout,
not a physical tap or successful human decision. Pair-payload rejection has no
acceptance endpoint, so unrejected payloads remain incomplete.

The loader previously returned empty statistics for every read error. Additive
`missing`/`unavailable` statistics now preserve that causal distinction without
changing writers or retained rows. Reliability additionally refuses nonregular
sources. This is source availability, not proof that every producer emitted
every event; missing mobile uploads, retention and invalid/omitted rows remain
visible limitations. No audio, transcript, command, credential, project/account/
device/session/lifecycle identifier or message body enters this report.

Discriminating fixtures passed: incomplete/orphan/route-conflicting/ambiguous/
clock-invalid endpoints; real measured latency vs unknown timing; release known
vs unknown; expired-Allow vs physical-source label; Strict/Incognito suppression;
invalid/duplicate rows and unreadable/missing sources. A real compiled-CLI test
shows 1/2 pairing completions and 50%, validates private aggregate JSON and text,
rejects conflicting options, and proves source bytes unchanged. Full Go/e2e,
interaction-event race checks, vet and native/Linux CLI builds passed. Initial
fixture failures (an off-by-one fixture index and an overbroad string assertion)
were corrected; they were test setup errors, not evidence of production regressions.

This advances reporting, not field reliability. Tasks 2 and 4 still require the
remaining physical-device and instrumentation/effect evidence. Native journal
producers and the existing native metrics decoder are unchanged; this additive
CLI report is derived from their existing wire contract. No native UI, installed
artifact, experiment worker, scorer or model request was changed.
