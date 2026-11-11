# Named notes for open tabs whose chat has not started

Status: private implementation and focused verification; no full qualification or installed recovery claim. Owner approval: 2026-11-10, relayed by the coordinator. Trigger: after relaunch, named notes remained stored while the intended Codex tabs were open but had no proxy process. The original `NamedAnnounceWatch.selectCurrent` selected only `runningChats`; `canAcceptNamedAnnounce` requires a connected, ready child and stdin. The persisted process ledger therefore cannot establish an open idle tab. Preparation notes below retain the earlier failed and incomplete stages; the latest verified boundaries are recorded at the end.

## Boundaries

- Open means an exact durable preference namespace mounted by a current window/pane, including its open sibling chat tabs. A saved preference, a name binding, a retained registry object or an old process row alone is insufficient. File tabs and closed/moved-away identities do not qualify.
- Publish a separate content-free open-tab presence projection from mount lifecycle. Preserve the exact namespace of a moved tab and pin each publisher to its App process birth and mount lease. Publish no messages, credentials or synthetic child process IDs. CLI status adds an explicit open-tab section rather than pretending the owner App is a running chat child. Unresolved or stale ownership is unknown, never verified open.
- Reuse the existing name allocator/registration introduced by `7e4ebdf38`; do not create another naming authority. Integration adopts its batch-5 successor on released main.
- Only never-started idle controllers qualify for automatic start. Explicitly stopped or previously started controllers do not silently restart. Recheck global kill, close/move, exact provider/account/mode/session configuration and captured generation before start and again before delivery. Reject incognito and strict/ephemeral retention, pending approval/plan/quota, and incompatible automatic execution policy. Never start a closed tab or change its chosen provider to route a note.
- Reuse the existing checked-session restoration and ordinary start policy; do not reconstruct a resume ID independently or erase `checkScopeID`. This overlaps ongoing history work only at a reviewed shared configuration helper, not at transcript or grouping logic.

## At-most-once attempt

A launch is itself an effect. Do not start first and leave a replayable stored record on disk. After all eligibility checks, durably claim the exact note with the exact controller address before requesting a single start. An explicit `needsStart` recipient type keeps this distinct from a ready running lane. No disk lock spans launch, readiness, transport or provider confirmation. The existing uncertain outcome remains terminal for an interrupted/failed claimed attempt; it is not silently rolled back to stored. Do not claim another note for the same starting controller until ready. A closed, replaced, failed or unknown start must never trigger another automatic startup for the same claim.

After readiness, use the existing named-note send and provider-confirmed receipt path. Neither successful process spawn nor local pipe write alone is delivery. Revalidate mount lease/controller generation after every await. Existing quota-resume records retain their exact episode binding and must not gain the generic cold-start permission.

## Status truth

`announce --lanes` shows the mounted idle tab's name and “open, chat not started”, with its observational ownership/provenance separate from live chat rows. `announce --history` explains a stored note is waiting for that tab to start; it must distinguish closed, private/refused, unknown ownership, starting/claimed-uncertain and actual delivered states. Reading status does not start a tab or stage a note.

## Red-first controls to prepare

1. CLI: open idle with name is shown without a fabricated child PID; actual live row takes precedence; closed, stale-owner and malformed presence are opposed controls; history remains read-only and says waiting.
2. Native: exact open never-started tab gets one startup and one note after readiness; duplicate ticks/records, cancellation/relaunch uncertainty, and failed readiness cannot replay the attempt.
3. Native refusals: closed/file/moved-away, Stop/kill, incognito/strict, account/provider drift, pending approval/quota and quota-resume mismatch cause no start or body send. Ordinary live delivery remains healthy.
4. Use injected finite local children and private preferences/support. No live provider turns are authorized for development of this unit. Compile turns remain coordinated with the main lane.

The new presence wire format and the exact ordinary-start configuration seam still require concrete source preparation. No test result, completed implementation, release qualification or installed recovery is claimed by this document.

## Initial status fixture wire (unrun)

The first CLI regression fixture proposes `chat_open_tabs/<owner-and-lease>.json`: schema version 1, owner PID/birth, RFC3339 observation time and tabs containing exact project/preference key, provider and `chat_started`. It expects separate JSON `open_tabs`, state `open-chat-not-started`, registry-projected names and no synthetic proxy PID. This is explicitly reported presence, with provenance and freshness limits; it is never startup authority. A name-only opposite must remain absent. The actual parser and writer are not yet implemented, and the fixture has not been compiled or run while the main lane holds the compiler. Expiry, owner uncertainty, file safety and live-row precedence need opposed controls before adoption.

## Reader preparation after the expected CLI failure

The first CLI runtime on base `1613f41b9` closed with exactly the omitted-open-tab failure and a passing name-only opposite; its read-only canaries passed. The source-only reader now proposes a bounded per-publisher directory: private owner-owned directory/files, no-follow nonblocking opens on Darwin/Linux, 16 publisher entries, 128 KiB per file, 128 tabs per publisher, 45-second report age, refusal of future timestamps and ambiguous duplicate namespaces. Other platforms refuse an existing auxiliary presence source explicitly. Limits are observational: publisher process liveness is not verified, and these files never authorize startup. Directory/path races and kernel-stalled filesystem operations are not claimed eliminated by this metadata reader. The publisher is not implemented; its heartbeat, retirement and capacity behavior must be reviewed before integration, so these preparation limits do not yet promise persistent status after arbitrary relaunches.

Prepared controls cover the exact idle row without child PID/address/session, started/stale/future exclusions, unsafe/symlinked files and duplicate namespace ambiguity. Both reader and CLI projection remain uncompiled after source preparation; no matching result exists yet.

The first matching turn ran 28 methods: 27 passed, including all 16 CLI controls, but the reader healthy publisher was rejected before its row was reached. Its negative reader subcases are not credited: the same outer refusal could explain their empty results. Local Go `testing.makeTempDir` creates the numbered directory with 0777 masked by umask; this caller's explicit 022 yields 0755. A fixture-only correction now creates a separate 0700 publisher directory and requires boundary-specific warning witnesses in every opposing case. Product validation remains unchanged. The proposed five-method follow-up is unrun and waits for the main lane's history compiler closure.

## History explanation fixtures (unrun)

Two source-prepared CLI regressions now require an additive content-free `waiting_tabs` projection. A stored note matching a recent open/unstarted observation gets `waiting-for-tab-start`; the stored receipt itself keeps its actual outcome/reason and message/options remain absent. A name without mounted-tab evidence cannot be described as open. The original private receipt/mailbox tree is checked unchanged even if an assertion fails. The history handler is not treated yet, and these tests remain unrun during the main lane's commit-hook compiler hold.

## History explanation treatment prepared (unrun)

The two history controls ran once and produced exactly the missing-waiting-explanation failure plus the healthy name-only opposite. Actual stored receipts, payload omission and read-only canaries passed. An additive `waiting_tabs` explanation is now source-prepared: it matches only an exact trusted name/project/namespace and a valid auxiliary presence source, keeps stored/uncertain/delivered outcomes untouched, and describes missing identity or missing current presence as unknown instead of inventing an open tab. Retained aliases continue to name the same durable target. Three pure projection opposites and the existing history privacy controls accompany the original regression; their matching turn remains unrun during the main lane's history compiler sequence. The status projection does not start a tab.

## Verified Go-only inspection checkpoint

The corrected reader fixture and all five targeted methods/seven subcases passed with exact source and natural process closure. The history explanation then passed seven focused methods, including the original regression, the name-only opposite, existing receipt/payload privacy, retained aliases, wrong namespace, unavailable source and terminal outcomes. These are inspection proofs over owned fixtures, not evidence of native publication or delivery. Earlier expected failures and the first invalid reader prerequisite remain in the evidence directory.

This checkpoint intentionally contains only the passive Go reader, lane projection and history explanation plus their controls. Native mounted-tab publication, lifecycle cleanup/heartbeat/capacity, claim-before-single-start and provider-confirmed delivery remain unimplemented. Relaunch recovery stays queued after this feature and must use the exact history scope admission described above. Full qualification and installed behavior are not claimed.

## Native mounted-status checkpoint

The coordinator requested a normal merge of naming repair `7e4ebdf38` before
the native wiring; merge `7ae244dc0` preserves that allocator and both Missions.
The mount model first ran three methods: two failed with the six expected
missing-behavior assertions and the unmounted opposite passed. Its treatment
then passed six methods, including exact Unicode bytes, multi-host agreement,
retirement and private/started/file exclusions. These are memory observations,
not permission to launch a process.

The publisher then reproduced the missing file with two assertions in its
healthy writer method; both refusal methods passed. Sixteen matching methods
now pass across the model, real private filesystem writer, naming and an owned
offscreen SwiftUI host. The host proves registration observes the mount before
asynchronous naming and retires it on disappearance. Its fixtures inject the
mount store and descriptor; they never invoke the production publisher or a
provider. Existing naming method bodies remain intact.

Production registration refreshes the current mounted frame every ten seconds.
Only standard never-started non-file descriptors reach a content-free report.
One background writer holds its slot until its operation returns and keeps
only the newest pending frame. Its opposed stalled-worker control confirms
intermediate frames do not create more workers. Writes use an owner-private
directory, exclusive private temporary files, rooted no-follow descriptor
operations and atomic replacement. Empty frames retire only this process's
randomly named publisher file. Unsafe directory/file modes, symlinks, invalid
tokens and ineligible descriptors refuse without changing the fixture canary.

Limits remain explicit: this status source does not verify publisher liveness,
authorize routing or promise a filesystem deadline. A crash may leave a report
until the reader's forty-five-second freshness bound expires. The reader's
sixteen-entry directory limit can eventually refuse after unretired crashes;
there is no foreign-publisher deletion or unlimited-relaunch guarantee. The
writer refuses more than 128 rows or 128 KiB. Main-thread mount observation is
independent of writer completion. Claim-before-start, exact configuration
admission, readiness and provider-confirmed delivery remain a separate open
unit; no installed behavior or full qualification is claimed here.

## Guarded cold delivery

The actual named tick regression reproduced missing startup and missing
delivery, while closed/private/file/stopped/kill opposites stayed stored with
no fake child. The treatment captures an in-memory mounted-target witness and
the requested provider, account, model, effort, mode, workbench, privacy,
session selection and reload identity. The disk presence reader is never an
input to startup. Controller preparation does not evict another chat; current
mounts retain their controllers so eviction cannot erase an in-process Stop.

The existing durable claim precedes actual process execution. Dispatch then
starts through the ordinary chat-start path once, including its checked-scope
restoration and proxy policy. Visible and background starts share the full
pane control-key formatter, preventing a selection from restarting the same
conversation. Startup suppresses a competing restart continuation. An exact
requested session that is not confirmed cannot fall back to a fresh thread or
trigger the ordinary resume retry. Quota-episode records keep their existing
owner-bound path and cannot acquire this generic startup permission.

Readiness waits run in at most two owned tasks, with a 150-by-200-millisecond
poll cap, rather than inside the shared notification tick. Saturation refuses
selection before the third note is claimed. Every await rechecks controller,
generation, mount lifetime and current settings. Stop, kill, close/replacement,
private mode and configuration drift refuse; failed or interrupted claims stay
uncertain and cannot replay. Delivery uses the existing named send and receipt
semantics. A delivered receipt is not a claim that the requested work succeeded.

Additional controls convicted three preparation defects and are retained:
whole-pane revisions incorrectly invalidated a target when an unrelated tab
changed; Swift dictionary Unicode aliases could redirect an otherwise
byte-exact mount; and awaiting readiness held the shared notification tick.
Per-target lifetime tokens and explicit view-state/controller byte checks now
refuse aliases without rejecting the exact key. The controlled unready tick
fell from 2.107 seconds to 0.0133 seconds; the corresponding healthy empty tick
took 0.000312 seconds. These are single fake-readiness controls, not a real App
launch benchmark. A missing actor annotation caused one compile-invalid build;
a strict UTF-8 display-telemetry decode caused one preflight refusal. Both are
retained separately from behavioral results; the caller now preserves raw
telemetry bytes.

All 119 focused methods pass with no skips, including the original real-tick
regression, live named pipeline, core chat, checked-start policy, lifetime,
writer and naming controls. Twenty owned scenarios retain actual synthetic
receiver arguments, claim/receipt bytes and cleanup summaries; six finite fake
children ran. One payload was received once and stayed unchanged on repeated
ticks. A deliberately unready pair held the two slots while the third note
remained stored. Every recorded child and startup task closed before fixture
preferences were restored.

These proofs cover owned stdio fixtures and requested configuration, not real
provider credentials, transport-host mode, the owner's running App or arbitrary
Unicode argument transport. Existing policy remains with the ordinary proxy;
there is no new approval grant or implicit consent. Full qualification,
installation, device confirmation and the separately queued exact-session
relaunch recovery remain open. The passive publisher's crash/freshness/capacity
limits above remain unchanged.

## Deferred mount refresh and close-action follow-up

The first producer placed its heartbeat after awaited name allocation. An owned
host control kept allocation suspended: the initial mount and offscreen/nonkey
guards passed, but a changed process-state descriptor never refreshed. Naming
and heartbeat now run as independent, cancellation-scoped tasks over the same
target image. Production polls at ten seconds; the controlled fixture uses an
explicit fifty-millisecond interval and never invokes the real publisher or
name CLI. Cancelled tasks cannot recreate a retired mount before their first
refresh.

A second control reproduced selection of a retired tab while its old frame and
cached settings remained. Capture and every subsequent admission now also
check current tab topology, before claim and before startup/send. Persisted
topology remains insufficient on its own: the real mounted witness is still
required. Private fixture topology and its cache are restored before switching
preference suites back.

All 31 affected/adjacent methods pass without skips, including the original
closed-frame refusal, blocked-allocation heartbeat, post-claim close, exact
root/move identity and the existing cold-delivery controls. Twenty-two retained
synthetic scenarios include six finite fake children. Both original failures
remain recorded. The prior 119-method cold cohort is separate; it is not
relabeled a full-suite result on this successor tree. Full qualification and
installed behavior remain unverified. Private/file rows are withheld from the
passive report; an absent report alone cannot distinguish privacy, closure and
unknown publication state.

## Exact-session admission correction (review 2026-11-11)

Independent review found that a Claude Auto pick without a saved session
resolves to `@latest`. The prior requested-resume checks exempted that token,
so a cold named note could start whichever conversation was newest. The new
rejection controls reproduced all twelve missing, latest and malformed-session
admissions for Claude and Codex, while their exact-session healthy opposites
remained eligible. A separate post-claim drift control reproduced the missing
uncertainty explanation. The two methods exited one with 26 assertions; no
child ran. The original results are retained.

Cold capture now requires a nonempty exact saved session, before returning a
recipient to the durable claim. It refuses fresh/unresolved, `latest`,
`@latest`, whitespace/control-bearing and oversized IDs. The controller
explains that the note remains stored and asks for an existing conversation
through the session menu. Resolved session bytes are part of the pinned
configuration, and the ready child must report that exact ID; there is no
latest exemption. Manually starting a fresh chat remains an ordinary explicit
user action, separate from this automatic path.

The positive fake receivers now report the actual exact fixture session and
the real child argv must carry that exact `--resume`, without `@latest`.
Their actions, receipt checks, topology/privacy/Stop refusals and capacity
assertions are unchanged. Conditions that change after a claim are still an
uncertain terminal attempt, with a visible explanation that they will not be
retried. This correction does not turn a claim into a confirmed delivery.
The matching sample passed all twelve affected methods without skips, alongside
five pure relaunch-selection controls. The latter prove selection only. The
configuration described eighteen methods by mistake; the filter actually
selected seventeen, and that literal native count is retained. Full qualification
and installed behavior remain open.
