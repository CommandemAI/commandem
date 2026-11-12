# Exact recovery of previously live chats

Private development; no installation or owner App relaunch is claimed. Mission:
`m-c0a05c8b`. The owner reports that relaunch leaves previously running tabs
unstarted unless guarded auto was armed. The former launch pass enumerated
armed project preferences and could resume latest, rather than the exact
conversation that was live.

The pure selector first failed nine expected assertions across three methods;
both refusal methods passed. The actual runtime control then reproduced three
missing-start assertions after its real private CLI/history decoder calibration
passed. Its first attempt was compile-invalid (fixture actor annotation and
environment-map inference); that build remains separate. The unchanged runtime
control passed after treatment: one exact live tab started once, idle and closed
tabs stayed unstarted, and restart mode Off sent no turn. Isolated call-return
time was 0.0014 ms untreated and 0.084 ms treated, not a device launch benchmark.

## Mechanism and boundaries

- Actual controller-owned `Process.isRunning`, requested provider/account,
  observed session ID, busy state, approval/plan/review state and quota gates
  feed a bounded private snapshot alongside existing ledger lifecycle updates.
  Passive presence files and armed preferences are never startup authority.
  Privacy strengthening removes retention. Explicit Stop removes the record.
- Quit freezes live membership before registry teardown. A natural result while
  draining updates mid-turn state; the quit teardown preserves that final fact,
  while an explicit Stop still removes it. Snapshot persistence has a finite
  two-second quit acknowledgment; failure or kernel-stalled I/O is unconfirmed,
  not successful durability. One snapshot worker retains its slot and coalesces
  one pending frame; continuation claims use at most two additional workers,
  bounded by the startup slots. No OS filesystem deadline is promised.
- The private 0700 directory and 0600 regular file use rooted no-follow opens,
  bounded reads, exclusive temporaries, atomic replacement and fsync. Loading
  retains pending records until explicit disposition rather than consuming the
  whole frame before startup. Missing/unsafe/invalid state
  cannot provide a session. Records older than seven days and snapshots beyond
  128 tabs or 256 KiB are refused. These are local saved-state observations,
  not independent proof of remote account authentication or present liveness.
- Startup is asynchronous after the projects snapshot. It awaits the bounded
  existing startup-history pass, including its background-page budget. A visible
  eligible history target must also pass its production saved-history scope,
  provider/account/session and executable binding; task completion alone is
  insufficient. Fresh/private/checked passive-history exclusions are preserved.
- Revalidate current topology, exact namespace/provider/account, settings,
  generation, privacy, Stop/kill and quota state before each start and after
  readiness awaits. Current manually started processes are preserved. Never
  resolve a missing session to latest; show the existing interrupted card.
- The shared `ChatTabStartupConfiguration` owns requested settings and the same
  central guarded start used by cold named delivery. Relaunch supplies its
  observed exact session and suppresses the old generic restart continuation.
  At most two starts wait for readiness, each bounded to thirty seconds. A
  failed exact hello cannot retry or fall back to a fresh conversation.
- A recorded interrupted turn may send the existing continuation only for an
  explicitly armed project after exact readiness. Off is the default and
  reattaches only; Current limits sending to visible armed chats; All allows
  eligible armed background chats. The picker says "Send a message after
  restart". Pending approval, plan, review, quota, held work, Stop and privacy
  prevent that send. An exclusive private marker is fsynced before sending,
  scoped by provider, account and exact session, independent of tab/project
  aliases. A failed or uncertain claim refuses sending. This deliberately
  permits at most one automatic restart continuation per scoped conversation,
  even across fresh recovery objects and crashes during continuation. It is
  not reset by subsequent human turns; manual sending remains available. The
  generation guard still fences in-process replays. Existing explicit
  guarded-auto behavior after new turns remains separate.
- One content-free `chat_events` recovery reason is scheduled per resumed tab;
  a continuation attempt is not reported as provider-confirmed delivery.

Ten dedicated runtime methods pass without skips, including actual quit and
Stop persistence, natural completion during drain, approval wait, two-start
readiness, exact continuation once, global Stop during pending snapshot read,
privacy/account/quota/kill refusals and interrupted-card failures. All six private
light/dark Settings captures were produced and inspected. Final isolated dispatch
was 0.187 ms; the controlled main-actor pulse was 0.079 ms. The failed mixed
37-method run remains failed: history monitor prerequisites were absent and
shared registry state violated the runtime fixture admission. Its twelve named
delivery methods, six pure selection methods, two persistence methods and two
root-launch controls passed. A separate runtime run retained two assertions
caused by changing the fake executable after history captured its identity; the
fixture now retires that old attempt and binds the final image. Visibility is
computed independently of passive history provider eligibility, so Current mode
does not omit a selected Gemini chat. Normal hooks and the separate history
regressions are recorded in the final evidence. Real interrupted-turn recovery, transport-host/device proof,
full release qualification and installed behavior remain unverified. No land,
push, install, owner App action or paid turn is part of this source unit.

## Released resume/history base adoption

Released main `a77252a0f` contains the Claude big-resume and picked-history
changes (`3fc574a9e`, `7115615c2`). The relaunch unit was rebased over it as
`d6cae786b`; only roadmap ordering conflicted. No Go resolver, redirect map or
released history-scope logic was altered by this adoption.

Three serial focused processes passed without failures or skips: 18 relaunch,
selection and persistence methods; six startup-history methods; thirteen named
delivery methods. The added actual-pipe Claude control carries valid project,
account and picked-history metadata: an empty resumed ID/fresh fallback stays
uncertain without sending or retrying; the exact-resume healthy opposite
delivers once. This preserves display history as display evidence rather than
authority to deliver to another live conversation. The six Settings images
regenerated on this base are byte-identical to their inspected predecessors.

These are focused fake-provider checks and a private source checkpoint.
Full qualification, real provider/device recovery and installation remain open.


## Review corrections: consent, durable continuation and Claude readiness

Independent review reproduced the default-on consent error, the fresh-launch
continuation replay and the false Claude readiness refusal. The first red
process ran two runtime methods with three expected assertion failures; the
Claude named-delivery red method had two expected failures. A further red
persistence control showed that including a tab/project in the marker identity
would still permit replay through a different tab. That identity now contains
only provider, account and exact session.

The matching runtime cohort passed all twelve methods. Its strengthened
fresh-launch test freezes the actual first continuation while busy, drains its
journal, then creates fresh recovery and journal objects over the same directory:
both launches reattach, and the actual receiver sees exactly one continuation.
The matching delivery cohort passed fourteen methods, including the updated
restart-default check. After the marker scope correction, five persistence and
critical runtime methods passed together. The final Settings capture method
passed and all six final light/dark images were inspected; the selected labels
and explanatory text fit. These are separate pinned runs, not a claim that all
methods ran together on one final tree.

Claude may confirm an exact resumed session in hello and become ready before
emitting init/session, which happens after input. The controller now remembers
that exact, provider-matched, non-private hello for the current generation.
Claude readiness can use it without inventing a session event; other providers
still require the observed session, and any observed mismatch refuses. The same
check protects cold named delivery. Picked-history metadata alone remains
insufficient: the actual-pipe fresh-fallback opposite sends nothing.

The coordinator-authorized real check used an inactive throwaway drag-test
session, backed up first and protected against writes, in an isolated registry.
It reached exact hello/ready with zero session events and confirmed readiness,
then stopped only its own CLI. No turn was sent, no live user message appeared,
and the original session hash was unchanged. This verifies real pre-input
handshake ordering, not provider completion, billing, installed recovery or
owner-window behavior. Full hello fields and process closure are retained only
in private evidence, not in this document.

Integration remains blocked on review item 4: the hermetic runtime cohort still
requires an environment opt-in and must become a real merge-batch gate. The
fresh-object two-launch portion is now covered, but image byte counts alone are
not visual assertions. Review item 5 is also open: consume-before-start can lose
unstarted records on another launch, last-window-close teardown and silent
mismatch/read-failure paths need explicit disposition, and unchanged snapshots
are still written. None is waived by the first-three-findings checkpoint.
No land, push, installation, full suite or owner App action is claimed.


## Merge-gate and session-identity follow-up

The dedicated `make menubar-relaunch-test` target is called by
`make swift-test-full` after the ordinary native suite. Its helper sets both
hermetic fixture flags and requires every runtime method discovered in the
source to have a passed XCTest result: zero selected, skipped, missing methods
and nonzero exits all refuse. The original twelve runtime methods plus the new
Claude safety control passed through that actual Makefile target (thirteen,
zero failures/skips). Five cheap opposed log-verdict controls passed. The first
caller had an argument-construction error, and a subsequent regex selected zero
tests despite native exit zero; both remain invalid, not successful gates.
The account-using zero-turn probe remains outside this hermetic gate. This
resolves the runtime merge-gating portion of review item 4. The earlier fresh
recovery/journal two-launch test and manually inspected Settings captures remain
separate evidence; byte-count assertions alone are not visual acceptance.

Content-free retrospective checks correlated existing app
`KEPT-ACROSS-RESTART resume=<id>` events with transcript records. Seven Claude
and eight Codex witnesses have user/assistant records before and after resume
in the same JSONL, whose recorded session identity matches the requested ID.
Only timestamps, identities and counts were retained, never message content.
This supports ordinary resume identity continuity; it is not a universal vendor
guarantee. A native session event differing from the requested identity still
fails the current exact-session check, so it cannot silently acquire a new
marker and send under that recovery attempt.

The older pane-ready auto-continuation cannot arm on a recovered start:
`LiveChatRelaunchRecovery.run` calls `ChatTabStartupConfiguration.start`, which
passes `allowResumeContinuation: false`; the assignment to
`resumeContinuationPending` conjuncts that flag. The ready handler snapshots
and clears that false pending value before deciding to arm the older path.
The dedicated recovery sender owns the durable claim instead. These are the
current-generation paths, not a claim about subsequent manual pane starts.

The real zero-turn probe demonstrated exact hello/ready before Claude init,
but the Go proxy constructs that hello after a three-second refusal peek.
Silence in that window does not prove the native resume succeeded: previously
recovery could send before a slower refusal. The new runtime control reproduced
that automatic send with a real owned fake process. Its first fixture failed
history representation admission and is retained as invalid; the corrected
untreated fixture produced the two expected failures. Recovery now reattaches
but refuses automatic continuation until Claude also supplies its exact native
session event. The final send boundary independently checks that event. With no
pre-input init, even a healthy Claude resume therefore shows an interruption
explanation and sends no automatic turn. This conservative behavior sacrifices
Claude automatic continuation rather than claiming the timeout confirms a
conversation; explicit owner-driven input remains separate. No new provider
turn was used to test this change.

Continuation marker files are intentionally not pruned automatically. The
contract is at most one automatic restart continuation per provider/account/
conversation, without an expiry; deleting an old tombstone would re-enable
sending into that still-resumable conversation. Markers contain zero payload
bytes and only a hashed identity in their private filename, but directory and
filesystem metadata grow with historical session count: storage is not bounded.
A bounded lifetime or a user-approved retention reset needs an explicit new
contract; neither age nor current tab closure is evidence that a session can
never be resumed. This is a retained limitation, not a claimed pruning pass.
Review item 5, full qualification, independent re-review and installation remain
open. No land, push, owner App action or real turn occurred in this follow-up.


## Finding 5: retention, teardown and refusal explanations

The coordinator released the preceding unit on main `2d92e1d56`. This follow-up
is based on that released tree and remains a private source checkpoint.
Two red controls reproduced the original mechanisms: reading startup metadata
emptied the durable frame before any starts, and submitting an unchanged settled
snapshot caused another write. The earlier whole-frame consumption policy is
superseded by explicit per-tab disposition.

Secure reads now leave the frame intact. The journal overlays retained pending
records over incomplete or unrelated live observations. A completed attempt
retires its pending record and publishes the actual live state. Closed tabs,
changed selections/privacy/settings and explicit Stop also retire their records.
Policy/history refusals have a single-launch allowance: explain and retire the
record. Cancellation before a start retains pending metadata with a reason. The existing exact-session, privacy, account, Stop and quota gates
still run on the next launch; retained metadata is not a bypass or a claim of
present liveness. Once-only continuation markers remain independent of frame
retention and unchanged by this unit.

Last-window teardown preserves an exact reattachment record but clears its
mid-turn flag, including pending records and an unresolved read. Deliberately
closing the window never authorizes a later automatic message. Normal app quit
keeps its distinct interrupted-turn policy; once frozen, its intent survives
later AppKit window cleanup and the termination safety net. The production
per-tab Stop action discards that tab's record. The internal registry-wide
teardown can also clear pending state, but it has no production Stop All UI
caller: the earlier report's global-Stop language described an internal test,
not an owner-facing action. After window
or quit cancellation, teardown owns disposition: a late recovery completion
cannot discard a record the teardown preserved. A header-only reattachment alone does not clear pending quit intent, while a
deliberate window close explicitly clears continuation eligibility. An unknown
new session cannot replace an exact pending identity.

Successful identical snapshots skip writes. An unresolved writer still retains
one slot and coalesces pending updates; unknown read/write results remain
unconfirmed rather than being overwritten or reported durable. Read failures,
selection mismatches, closed/settings exclusions, policy refusals and start/
readiness cancellations or failures have content-free trace reasons. A selected
session mismatch also uses the existing interrupted card. Read failure preserves unknown state: malformed, unsupported, unsafe and
unreadable files are not reset. A supported, valid private frame older than seven
days is normal expiry and loads as empty, so fresh observations can overwrite it.
It is not a permanent refusal. Earlier erased records are not reconstructed.

Retaining an old record must not renew its authority through unrelated activity.
The frame keeps its oldest pending timestamp until retained records retire;
only current live records then receive a fresh frame timestamp. The seven-day
limit therefore remains conservative for a mixed frame: even a newer live row
can expire with its older pending frame. Duplicate conflicting observations
remain ambiguous across writes and later launches, rather than being collapsed
into unique startup authority. Extra retain admissions are refused with a reason
instead of poisoning the already-admitted batch. Persisted frames remain capped
at 128 records and 256 KiB; an over-capacity merged frame is refused without
replacing the old disk state. No kernel filesystem deadline is claimed.

The final private tree passed the actual Makefile relaunch gate with sixteen
runtime methods and no skips, and a separate eight-method persistence
cohort. These cover the original twelve runtime controls, late window close,
explicit Stop before controllers exist, quit preservation, mismatch explanation,
read refusal, coalescing, unchanged writes, retained age, ambiguity and capacity.
The retained negatives include the original two failures and private draft
regressions caught by stronger controls: empty-registry Stop, timestamp renewal,
late teardown acknowledgment, ambiguity collapse, interruption-flag clearing and
capacity poisoning. They are not labelled pre-existing failures or passed runs.
Final results are separate pinned processes, not a new full-native qualification.

Independent re-review, full qualification and installed behavior remain open.
No land, push, installation, owner App action or real provider turn occurred.


## Review fixes after the finding 5 checkpoint

Review of `becdb8806` found three blocking behaviors. Four opposed controls
reproduced seven assertions: an eight-day valid frame wedged future writes, a
missing-session card repeated on another launch, and an armed launch sent after
deliberate window closure. The unsafe-file opposite passed. After correction,
all four passed. The first matching attempt and its diagnostic are retained as
failed: the fixture reused startup-history state between simulated launches;
resetting the existing test seam restored the actual fresh-process prerequisite
without weakening any assertion. The second launch now really reattaches and
sends no input after a deliberate close. App-quit recovery remains a separate
healthy opposite, including AppKit window cleanup after quit freezes intent.

Two further controls reproduced four assertions across policy/quota/duplicate/
history refusal retention and the premature unsafe-read count. Refused records
now receive one launch of allowance and are retired after the trace/card. A
known failed read rejects fresh submissions as terminal refusal, with no queued
writer; the test waits for idle before asserting zero writes. Both controls
then passed. Cancellation before selection/start is still preserved, subject to
the existing age limit; a refusal does not pin the frame indefinitely.

The actual per-tab Stop control in `ChatComposerClusters.swift` calls
`chat.stop()`, which calls recovery's non-preserving `stopped` branch and
`journal.discard(project:namespace:)`. `discardAll()` has no owner-facing
production entry point; it remains an internal registry-teardown helper.
The historical test is not evidence that a Stop All UI feature exists.

The final Makefile runtime gate passed all eighteen methods without skips, and
the separate persistence cohort passed all nine methods. The earlier failed
results remain failed and pinned. This is a private review-fix checkpoint:
independent re-review, merge-batch qualification and installed behavior remain
open. No owner App action, paid/provider turn, land, push or install occurred.
