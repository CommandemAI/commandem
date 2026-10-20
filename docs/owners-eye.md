# Owner's-eye checks

Mission 801: "Owner's-eye checks: automatic presentation audits so the
owner is not the QA department." This is the Go side -- a read-only audit
over REAL local state (never writes, never spends) that catches the class
of bug a solo owner would otherwise have to notice by hand: a notification
flood nobody will ever read, a dashboard that paints an ordinary command
exit the same alarming red as a real denial, and a leaked Go zero-time or
mismatched count on the wire.

It follows the project's "check what the owner SEES, not just mechanics"
directive (`feedback_check_what_owner_sees` memory, the 2026-10-13 audit
cadence): inspect rendered labels/counts/colors, not just that a command
exited 0.

## Architecture

Same split as `internal/health` / `internal/snapshot`: the scoring logic is
PURE and lives in `internal/ownereye` (no I/O, fixture-tested); the
gathering is the only impure layer and lives in `cmd/commandem`
(`doctor_ownereye.go`, `health_ownereye.go`). A check never reads a file or
spawns a process itself -- it is handed plain data the cmd layer already
gathered from real local state.

```
internal/ownereye/
  ownereye.go          Status/Finding/Check/Report + the rollUp rule
  budget.go             check 1: notification budget
  truthfulstatus.go      check 2: truthful status
  sentinel.go            check 3: render sentinels + count consistency
  *_test.go               fixture tests, red-before/green-after per check

cmd/commandem/
  doctor_ownereye.go     `doctor --owner-eye`: the full audit (self-execs
                          status/inbox/queue/activity/roadmap --json
                          concurrently, scans a bounded sample of real
                          session transcripts, reads board in-process)
  health_ownereye.go      `health`'s cheap owner_eye signal (board + inbox
                          only, in-process, no subprocess fan-out)
```

## The three checks (original 2026-10-14 audit)

The observations and initial implementation descriptions in this section are
historical. The accepted-capability addendum below reconciles them with the
current source; original counts and negative observations are retained.

## Original check descriptions

### 1. Notification budget (`notification_budget`)

Per-kind notification volume over the last 24h and 7d, from three real
sources:

- **board** (`internal/board`, `board.jsonl`): every message, kind
  `note`/`status`/`handoff`.
- **inbox** (`commandem inbox --no-prs --json`): every item needing
  review, kind `approval`/`plan`/`blocked`/`killed`/`review`/`run`/
  `conflict`.
- **activity** (`commandem activity --json`): only the FAILING events
  (`ok: false`) -- a successful commit is not a notification, a failing
  check/run/deploy is.

Each kind is scored against a budget (`ownereye.DefaultPolicies()`, a
closed vocabulary) with its own concrete action. **A kind with no mapped
action is a hard failure regardless of volume** -- "every notification
kind maps to a concrete action" is enforced structurally: an event whose
`source:kind` key is absent from the policy table fails immediately, not
just when it floods.

Volume is computed two ways, both reported as evidence:

- **raw**: every event in the window.
- **collapsed**: repeats collapsed via a dedup key
  (`source|kind|project|title-prefix`) -- a literal duplicate (the same
  killed run surfaced three times) collapses to one. This is deliberately
  conservative: it rescues a duplicate FIRE of the same alert, not a kind
  that is simply high-volume (40 genuinely distinct killed runs stay 40
  after collapsing).

The budget check uses the **collapsed** count against the budget.

**This fails on real data today** (2026-10-14 run against this
installation's own registry): `board:status` ~690/7d against a budget of
40, `board:note` ~740/7d against 80, `board:handoff` ~32/7d against 40,
`inbox:killed` ~30/7d against 15 -- the exact classes this Mission names
(the real counts drift session to session since other agent lanes keep
posting; see "Real-data run" below for one snapshot).

### 2. Truthful status (`truthful_status`)

Counts real failed `tool_result`s from session transcripts, classifies
each through the EXACT SAME closed vocabulary the live chat proxy uses
(`agents.ClassifyToolFailure`, `internal/agents/toolfailure.go`, the
neutral-exit fix `877f660b`): `exit`/`not_found` are ORDINARY (the command
ran and returned a code, or wasn't found); `blocked`/`denied`/`sandbox`/
`timeout`/`error` are real disruptions.

For each named surface (`ownereye.SurfaceDisclosure`), the check asks: did
this surface distinguish failure_kind, and did it matter (were there any
ordinary failures in the sample)? A surface that paints every failed
`tool_result` identically AND has ordinary failures in its real sample
fails, naming the real ordinary/alarming split as evidence.

At the original 2026-10-14 baseline, the only surface checked was
`trace / sessiontrace.Trace.Errors`
(`commandem trace`, `trace --stats`): `internal/sessiontrace.Event` carried
only a bare `IsError bool`, no `failure_kind` at all, so `trace`'s
`"(N errored)"` count and its `x` mark paint an ordinary `Exit code 1` the
same as a sandbox denial. This was a STATIC fact about the type (verified at that baseline by
reading `internal/sessiontrace/sessiontrace.go`), not something inferred
from data. The live chat transcript (`ChatEvent.FailureKind`) was not
re-checked there -- it was the surface `877f660b` had already fixed. The
accepted-capability addendum records the later trace/sessiontrace repair.

The transcript sample is bounded, not exhaustive (`gatherToolFailureSamples`
in `doctor_ownereye.go`): up to 15 of the most recently active registered
projects, up to 2 sessions each, up to 2000 classified samples total. A
string-contains prefilter (`"tool_result"` + `"is_error":true"`) skips the
JSON-unmarshal cost for the vast majority of transcript lines before paying
for it -- real session files run for hundreds of thousands of lines.

### 3. Render sentinels (`render_sentinels`)

Two sub-checks over the real `--json` wire output of `status`, `inbox`,
`queue`, `activity`, and `roadmap` -- exactly as the apps receive it
(self-exec'd from the real binary, never re-derived from Go structs, so
there is no risk of auditing a shape that drifted from what ships):

- **Sentinel scan** (`ScanSentinels`): a generic recursive walk flagging
  four classes of wire-level bug a renderer can't recover from:
  - a Go **zero time** (`"0001-01-01T00:00:00Z"`, `time.Time{}`
    serialized) -- either a legitimate "never happened" sentinel the
    consumer must `IsZero()`-guard, or, if unguarded, an age computed from
    the year 1 (a multi-millennium number on screen);
  - a literal **non-finite** string (`"NaN"`/`"Inf"`/`"-Inf"` --
    `encoding/json` refuses to emit a real NaN/Inf float, so this can only
    reach the wire as a string a caller built by hand);
  - a **negative age/duration** on a field whose name looks like one
    (`age`, `*_age`, `*_ago`, `*_ms`, `*_seconds`, `*elapsed`);
  - an **empty display name** on `name`/`project`/`title` -- a blank row
    the owner can't act on.
- **Count consistency** (`ScoreCountConsistency`): a surface's own
  self-reported count vs. the actual count in the same payload -- the
  "bell's actionable count vs inbox total vs sidebar attention count"
  class. Checked today: `status.summary.attention` vs
  `len(attention_projects)`; `inbox.total` vs `len(items)` and vs
  `sum(by_kind)`; `activity.count` vs `len(events)`; `roadmap.missions_done`/
  `missions_total`/`active` vs the sum/count derived from `roadmap.projects`.

**`stream`'s "snapshot" event is deliberately not separately self-exec'd.**
Per CLAUDE.md, `stream`'s fetch half was extracted into
`internal/snapshot.Fetch`, the SAME pipeline `status` calls -- so auditing
`status --json`'s wire output covers the shared data model. A future
`stream`-only field (not present in `status`'s wire shape) would need its
own surface added here; none exists today.

**`board` is read in-process, not self-exec'd for this check** -- it isn't
one of the six enumerated sentinel surfaces (status/stream/inbox/queue/
activity/roadmap), only a notification-budget source.

## The cross-lane RED/GREEN dependency

A parallel lane (`claude-g1-uxgob`) is fixing the ROOT CAUSE of the
zero-time leak in `status --json`'s `claude.waiting_since`/`last_turn_at`/
`last_action_time`/`git.last_commit_time` fields. This check's job is to
see that bug RED on current `main` and see it GREEN once that fix lands --
confirmed on real data (2026-10-14): `status` surfaced 63 zero-time hits
across `sources.polaris[*].claude.*` and `sources.git.*` paths in a single
run. `TestScanSentinels_ZeroTime` pins the mechanism directly (the exact
`claude.waiting_since`/`last_turn_at` shape seen on real `status --json`
output, red; the same shape with the fields omitted, green) so the check
itself needs no re-run against their fix to prove it discriminates --
running it against `status --json` again after their fix lands is the
integration proof.

**Honest scope note:** the SAME real run also found a zero-time leak in
`queue --json` (`runs[].started_at`/`ended_at`), which is a DIFFERENT bug
in a different surface, outside `claude-g1-uxgob`'s stated fix. The
sentinel check will go green on `status` once their fix lands and correctly
stay red on `queue` until that surface is fixed separately -- this is the
check doing its job, not a false positive.

## Running it

```bash
commandem doctor --owner-eye            # human-readable
commandem doctor --owner-eye --json     # machine-readable; exit 1 if any check failed
commandem health                        # includes a cheap owner_eye signal
                                         # (notification_budget only, board+inbox,
                                         # no subprocess fan-out); informational,
                                         # never gates health's own exit code,
                                         # same precedent as doctor's
                                         # idle_workbenches signal
```

`doctor --owner-eye` self-execs five `--json` verbs CONCURRENTLY (bounded
by `ownerEyeSelfExecTimeout`, 60s each -- measured against this
installation's real ~260-project registry under concurrent agent load,
where `status --json`/`roadmap --json` alone took 28-39s). A gather
failure (timeout, or the subprocess exiting non-zero) is recorded as a
WARNING finding under `render_sentinels`, never a crash -- a slow or
momentarily overloaded machine degrades to partial coverage with a
disclosed reason, exactly the "the reason is ALWAYS shown" doctrine
`doctor --deps` already holds.

## Real-data run (2026-10-14, read-only, no state changed)

Overall: **fail**. Summary (see the full JSON for every finding + fix):

- `notification_budget`: 4 failing (`board:handoff`, `board:note`,
  `board:status`, `inbox:killed`), 1 passing (`inbox:blocked`).
  `board:status` alone: 143 collapsed / 144 raw in 24h (budget 10), 689
  collapsed / 690 raw in 7d (budget 40).
- `truthful_status`: 1 failing. 464 real failed `tool_result`s sampled
  across registered projects' recent sessions; 172 (37%) were ordinary
  exits, 292 were real disruptions (160 exit, 12 not_found, 26 blocked, 35
  denied, 14 sandbox, 1 timeout, 216 error) -- `trace`/`sessiontrace`
  paints all 464 identically.
- `render_sentinels`: 2 failing (`status`: 63 zero-time hits; `queue`: 94
  zero-time hits), 4 passing (`inbox`, `activity`, and all 4 real count
  claims matched). `roadmap` timed out this run under concurrent load and
  recorded as a warning rather than aborting the audit.

## Fixture tests

Every scoring function has a fixture test pinning a seeded RED case against
the current (unfixed) code and a GREEN case once the condition is resolved
-- `internal/ownereye/budget_test.go`, `truthfulstatus_test.go`,
`sentinel_test.go`. `TestScanSentinels_ZeroTime` specifically models the
real `status --json` shape this Mission was triggered by.

## Owner's Eye persona (draft)

[`docs/owners-eye-persona.toml`](owners-eye-persona.toml) is a draft
`commandem.agent` definition (validated by `internal/agentdef.Decode`,
proven in `internal/ownereye/persona_test.go`) for an unattended auditor
that runs `commandem doctor --owner-eye --json` plus `make live-snapshots`
and files its findings as a JSON artifact under
`.commandem/gates/owners-eye-auditor.json`. It is read-only by design
(`permissions.mode = "plan"`, no edit/write tool) -- it observes and files
findings, it never fixes anything itself. That particular broad declaration remains a DRAFT: it is not wired
into the shipped `internal/agentdef/templates` embed (that directory's
template count is pinned by `TestTemplatesValidate`, part of a separate,
coordinator-scoped "flagship templates" slice -- adding to it here would
both break that pinned test and risk colliding with concurrent agent-def
work). Promoting it to a shipped template is a follow-up decision for
whoever owns that slice, not this Mission.

## 2026-10-18 policy amendment: notification eligibility

The original rubric and real-data observations above are retained as history.
They counted every board/inbox record. Current notification policy instead
classifies all board posts as activity-only, and the current inbox wire always
includes `notify`, whose explicit false also means activity-only. The amended
doctor and cheap health budget inputs honor that existing classification; they
do not reinterpret audit-trail volume as notification-eligible volume. Board
storage, visibility and unread state remain unchanged. Activity-failure handling,
per-kind budget values and repeat collapsing are unchanged.

For tolerated inbox JSON with missing, null or nonboolean `notify`, doctor conservatively retains
the row as a provisional budget input and adds a `legacy_inbox_eligibility`
warning: both eligibility and delivery are UNKNOWN. The check becomes WARN if
otherwise healthy; an existing over-budget or unmapped-kind FAIL stays FAIL.
The warning records only the number of unknown rows, not submitted content.
Current in-process health rows already have the authoritative typed flag.

These budgets measure classified input volume, never proof that an OS alert was
submitted, presented or acted on. Fixture-only causal evidence and the amended
criteria are recorded in
[`design-802-notification-budget-eligibility.md`](design-802-notification-budget-eligibility.md).


## 2026-10-20 accepted-capability reconciliation

This is an ancestry and source review at `cb7680756d6e8f64c6f8259a883efc43f147408f`,
not a new live-owner audit or a new test run. The original dated samples, failed
runs and broad draft above remain historical evidence. All six original tasks
under Mission `m-59b6972f` remain open and the parent remains `now`.

**Notification inputs.** The later eligibility amendment above supersedes the
original every-board-record budget description. `720b2846` is accepted ancestry:
classified activity-only board posts and explicit `notify:false` inbox items
are excluded. Missing, null or nonboolean inbox flags remain provisional and
produce a count-only warning. The existing per-kind 24h/7d budgets, title-prefix
repeat collapsing, mapped actions and unknown-kind failure remain. These are
input-volume checks; they do not certify OS submission, display, action or
that the current installation is under budget. The already-completed bounded
child `t-ce495408` remains distinct from broad task `t-37f3cd60`.

**Truthful trace status.** `648726fb` and `4e4791ae` are accepted ancestry.
`internal/sessiontrace.Event` now carries `FailureKind`, and trace text/summary
and JSON distinguish ordinary `exit`, `not_found` and `usage` from real
failures. `TestTraceDistinguishesOrdinaryExitsFromRealFailures` and the pure
scorer fixtures name the discriminator. The doctor's static capability list
currently contains only `trace / sessiontrace.Trace.Errors`, now marked as
supporting the distinction; the transcript sample remains bounded to 15
projects, two sessions each, and 2000 classified failures. This does not
re-audit every client label/color or prove that an arbitrary surface is truthful.

**Sentinel and count scope.** The self-executed wire inputs remain `status`,
`inbox --no-prs`, `queue`, `activity -n 500`, and `roadmap`; status covers the
shared snapshot data model also consumed by stream. This is a finite set,
not a claim that every JSON endpoint consumed by every app is covered.
`99faece0` adds `status.summary.review_total` versus `inbox.total` to the
within-payload claims described above. Those two values come from separate
subprocess snapshots with common no-PR aggregation semantics; this does not
certify a mounted bell/sidebar or an atomic cross-process snapshot. No new
mismatch or timing cause is asserted by this source review.

`7a5e4eb6` repairs the doctor's gather-warning roll-up: appended warning
findings now affect the check status and message without erasing prior
failures. The completed bounded child `t-7e029f20` and its retained negative
controls are not universal coverage certification.

**Reporting and persona.** The full doctor prints named findings and fixes,
and its JSON retains them. Health exposes an informational, in-process
notification-budget subset; human output shows its summary and the full
doctor command, while JSON carries the check findings. Health is not the full
transcript/sentinel audit and its added signal does not gate health's exit code.
The broad `docs/owners-eye-persona.toml` remains an unembedded draft. A distinct
narrow `owners-eye-doctor` template was accepted in `e6831881`; see
[its causal design and limitations](design-778-owners-eye-doctor.md). It declares
only doctor JSON reporting on stdout, not desktop snapshots, fixes, scheduling
or artifact persistence. Its fixture/CLI qualification does not mean an agent,
model, doctor or desktop workflow was actually invoked.

**Still open.** The six task scopes are not interchangeable with these bounded
capabilities: `t-37f3cd60` remains the broad notification-budget obligation;
`t-e38236aa` remains the broad truthful-status obligation; `t-37448c23` calls
for every app-consumed JSON surface and visible count consistency;
`t-374787bf` requires assembled-window capture/review/evidence automation;
`t-9f51b19c` requires a complete mapping from owner issues repeated three or
more times to class regression qualification; and `t-9dd74491` includes the
broader discoverable reporting/persona workflow. Individual session, roadmap
and second-pane tests are not a complete ledger-derived coverage proof. No
Swift, live-UI, OS-notification, model, installed-app or broad runtime claim
follows from this reconciliation.
