---
mission_id: m-2fc6d03d
---

# Managed WebDAV Comment lifecycle through the real CLI

## Trigger, evidence and scope

The accepted managed WebDAV adapter supports portable Reply, Edit, React,
Resolve and Delete. Its adapter-level
`TestWebDAVManagedFilesPortableOperationsAndTombstone` exercises those operations,
but the committed real-binary HTTPS workflow exercises Create and completed
replay/retry followed by a current-file Pull. That leaves a bounded acceptance
gap between the portable lifecycle and the actual CLI's reviewed plans, durable
outbox, fresh child processes and saved-binding observation.

This unit adds repeatable real-binary acceptance for that existing workflow. It
does not introduce an adapter, claim first-ever lifecycle proof, change the CLI
or adapter, or certify Nextcloud. The source partition is only a new e2e file,
this design, and the coordinator-owned selected Mission 610 task `t-f5341d6f`.
The existing HTTPS fixture and real-binary helpers remain byte-for-byte intact.

## Criteria written before implementation or execution

1. **Independent observation and differing controls.** A test-owned decoder
   reads the actual remote managed Markdown framing and typed JSON metadata,
   without calling the production codec. The same observer used by the real
   lifecycle must accept a healthy synthetic Comment and scrubbed tombstone,
   and reject independently changed body bytes, parent identity, reactions,
   resolution, source revision and retained tombstone content. Each negative
   control must demonstrably deliver its changed field before grading it.
   A separate small identity-set observer, used on the actual saved inbox, must
   accept exactly one parent and one child RemoteID and reject duplicate-parent,
   duplicate-child and foreign identities. Fixed count/hash witnesses establish
   the identities delivered to each control independently of its verdict.
   Calibration must precede any larger acceptance gate. A disconnected observer
   or a control with unchanged bytes is INVALID.
2. **Lifecycle-specific refusal before transport.** Reply without its required
   parent must refuse at actual-binary preview with empty stdout, no source or
   credential echo, unchanged temporary HOME bytes/modes/mtimes, and zero actual
   HTTP requests and mutations. The same HTTPS fixture must subsequently receive
   healthy lifecycle writes, proving that zero is a connected observation.
3. **Reviewed lifecycle delivery.** Create is setup for one parent Comment, then
   Reply creates one distinct child. Edit, React, Resolve and Delete operate on
   that same child's durable remote identity with distinct local revisions,
   reviewed plan digests and outbox identities. Every preview is no-I/O and
   preserves state. Actual private-CA HTTPS delivery must perform exactly one
   conditional PUT per approved operation, with exactly two actual requests
   (the adapter's GET followed by PUT): `If-None-Match: *` for creation and
   the immediately preceding strong ETag in `If-Match` for each update. The
   server's independent current bytes must show exact mixed-ending Unicode
   Markdown, parent, portable mention/attachment references, reaction and
   resolution transitions. The parent remains byte-for-byte and ETag unchanged.
4. **Exact completed replay.** Reapplying each exact completed lifecycle plan
   with an unusable credential must return its original operation, review,
   remote identity and remote revision, report `created: false`, preserve the
   complete temporary HOME tree, and perform no additional HTTP request or PUT.
   The durable outbox must contain exactly the six successful logical operations
   (parent setup plus five child operations), each done once with its exact
   preview and outer approval digest and one successful content-free receipt.
5. **Scrubbed current tombstone and saved observation.** Delete preserves the
   child identity, target identity and visibility while clearing current body,
   target display path, parent, mentions, attachments, reactions and resolved
   state. Its title remains empty: Comment projection refuses nonempty Note
   titles, so this runtime fixture proves no removal of a prior nonempty title.
   The synthetic `tombstone_title` control proves observer discrimination only.
   Independent remote bytes must contain none of those source
   canaries. Saved Pull returns exactly the two current files, then zero new
   events. The retained current inbox must contain exactly one event for the
   distinct parent RemoteID and exactly one for the child RemoteID, with no
   duplicate, missing or foreign current identity. The child event is pending
   deletion evidence with the exact remote
   revision and the same scrubbed current source. The parent event retains its
   reviewed current content. Current-file Pull does not expose intermediate
   revisions or erase earlier inbox observations; this test first Pulls only
   after Delete. Authorized retained reviews/outbox intentionally retain their
   original portable payloads. Those historical payloads are not promised to
   be scrubbed by Delete.
6. **Refusal to react to the current tombstone.** A new reviewed React after
   Delete reaches the same child's remote tombstone and refuses without a PUT,
   changed remote bytes, ETag or delivery completion. Its exact attempted
   operation remains failed in the outbox with the named missing-remote failure,
   no successful result, and no successful receipt. The HTTP request counter
   must increase by exactly one GET, proving this differs from the pre-transport
   Reply refusal without hiding additional attempted writes.
7. **Privacy, isolation and honest integration.** Normal result/receipt output
   contains no source body/reference or resolved credential canary. Saved
   configuration and transport revision evidence retain no resolved credentials;
   private review/outbox/inbox content remains within the existing purpose-bound
   contract. Only the existing loopback HTTPS fixture and its own private CA in
   the child environment are permitted. No global trust change, insecure TLS
   hook, provider call, owner-data scan, native work, installation or publication
   is involved. Source-ready review is not runtime acceptance. Any compile,
   fixture, TLS, delivery or unexpected assertion failure is retained and stops
   progression until its actual cause is established.

## Qualification plan and proof limits

The initial source-only packet registers two focused top-level tests:
`TestLocalWebDAVCommentCLIObserverOpposites` and
`TestLocalWebDAVCommentCLILifecycle`. The coordinator releases each execution
after checking the current resource holders and permitted ordering. The pure
observer calibration precedes the single real-binary lifecycle test through
the existing isolated pinned-Go runner. The initial source authoring started
no test or HTTPS server.

An observer omission control will temporarily remove only the new observer's
body comparison, require only the `body_only` and `tombstone_body` negative
assertions to fail, and restore the exact new test bytes before restored
calibration. This diagnoses whether
the added observation can discriminate a body-only error; it is not evidence of
a production regression. Any production omission or correction requires a
separate exact source-scope decision by the coordinator. Full CLI/e2e, appropriate
affected race coverage, vet/build and normal mandatory commit/land gates remain
pending and serially coordinated; no broader suite is called green by a focused
control.

The original Mission 610 WebDAV/Nextcloud and cross-writer certification tasks
remain open. This unit proves neither live services, collection discovery,
arbitrary stale-plan ETag binding, multiwriter convergence, account isolation,
native comment integration, native Note import/ancestry, attachment copying,
watchers, retention/ACL guarantees nor recovery after interruption.

## Per-criterion ledger

The criteria were authored before the new e2e source and before any compiler,
test, server launch or integration action. The selected roadmap task remains
pending; the coordinator owns its canonical completion and union.

Three coordinator-released observer runs completed on 2026-10-13 against the
whole accepted main revision `4ba5b478`. Each used the pinned Go 1.27.2 runner,
two jobs, nice 15, a fresh private native HOME, child umask 022 and offline
module resolution. Each completed naturally with empty stderr, zero skipped
nodes and an empty owned process group after reaping. Owned source and all 12
protected fixture, helper, production and guide hashes matched their guards.
No HTTPS lifecycle server ran in these observer phases.

| Observer phase | Actual verdict | Discrimination evidence |
| --- | --- | --- |
| Calibration | PASS: 20 test nodes, one package, exit 0 | All 13 changed-wire controls delivered unequal healthy/changed hashes. All four identity controls delivered their exact count vectors and distinct identity-list hashes. |
| New observer body-comparison omission | Qualified RED: exactly `body_only` and `tombstone_body` failed; the other 17 leaves passed; parent and package failed, exit 1 | Both failing leaves logged their independently changed wire bytes before the named negative-control refusal assertion failed. All identity controls and other wire controls passed. |
| Byte-exact restoration | PASS: 20 test nodes, one package, exit 0 | The original new test bytes were restored in `finally`, then the same 13 wire and four identity witnesses passed again. |

The omission changed only the new test observer's body comparison. These
results qualify that observer's ability to discriminate a body-only error;
they do not reproduce or claim a production regression. Private receipts,
verdicts and the per-criterion ledger retain the actual positive and negative
outputs. The test remains byte-for-byte identical to the reviewed source.

| Criterion | Current verdict | Evidence or work still required |
| --- | --- | --- |
| 1. Independent observation and differing controls | PASS, bounded acceptance | Observer calibration was 20 PASS, body omission gave exactly two named RED leaves with 17 other PASS leaves, and exact restoration returned 20 PASS. Six private-state control nodes and corrected actual remote/inbox guard use passed. |
| 2. Refusal before transport | PASS, bounded acceptance | Corrected lifecycle logs show exit 1, zero HTTP/PUT and unchanged HOME, followed by all six connected healthy writes. |
| 3. Reviewed lifecycle delivery | PASS, bounded acceptance | Corrected lifecycle passed all six leaves with exit 0, two requests and one PUT apiece, exact current-wire, stable identity, conditional ETag and distinct revision assertions. |
| 4. Exact completed replay | PASS, bounded acceptance | All six corrected replays returned exact completed results with exit 0, zero HTTP/PUT and unchanged HOME. Durable reviewed outbox and receipt assertions passed. |
| 5. Current tombstone and saved observation | PASS, bounded acceptance | Corrected parent PASS includes Pull 2 then 0, exactly one parent and child, scrubbed pending deletion source and retained approved historical payloads. Runtime title starts and stays empty. |
| 6. React refusal after Delete | PASS, bounded acceptance | Corrected refusal leaf passed with exit 1, one GET, zero PUT, unchanged remote bytes/ETag and the exact failed outbox/receipt evidence. |
| 7. Privacy, isolation and integration | PARTIAL PASS; integration pending | Corrected mode guard, content-free output, credential absence and private content state passed. Complete CLI/e2e, affected race, vet/build, normal hooks and land remain required. |

### Failed lifecycle run and permission diagnostic criteria

The first coordinator-released actual lifecycle run ended on 2026-10-13 with
exit 1: eight leaves passed, the parent and package failed, and no node skipped.
Its only failure was the new test's final assertion that every regular support
file must be mode 0600. All recorded transport vectors matched their required
values, but those eight leaf results do not qualify the failed parent or package.
The process was reaped naturally, its owned group was empty, and all source
guards remained exact. Original failed source bytes, logs and receipts are
preserved privately. No automatic retry or production change followed.

Source inspection establishes that `store.Lock` creates and retains an empty
`path + ".lck"` advisory lock with mode 0644 under the registered child umask
022. Operations state and WebDAV revision state both use that writer. Their
existing preflights expressly distinguish these lock markers from private
content files. The expected paths are `collaboration-operations.json.lck` and
`webdav-delivery/<64-hex-scope>/webdav-revisions.json.lck`; operations JSON,
scope JSON and revision JSON writers use mode 0600. The original generic fatal
recorded neither the failing relative path nor its mode, and `t.TempDir`
cleanup removed the snapshot. Neither source-predicted lock is claimed as the
observed first failing entry.

Before diagnostic source instrumentation or execution, the diagnostic replay's
criteria are:

1. Capture the final support tree once. Before the unchanged credential scan
   and blanket 0600 assertions over that same snapshot, log sorted regular-file
   synthetic relative paths, four-digit octal modes and content byte counts.
   Log no contents, absolute paths or resolved credentials. All existing
   lifecycle assertions remain intact.
2. Actual output must establish both exact expected lock metadata paths as
   regular, empty mode-0644 files, and the operations, scope and revision JSON
   files as mode 0600. A different or additional offending file, missing witness,
   nonempty lock, or privacy-canary output invalidates this predicted diagnosis.
3. The unchanged blanket assertion is expected to remain RED: exactly eight
   leaves pass, the parent and package fail at the original permission
   assertion, exit is 1, and no node skips. Six apply and six replay vectors,
   missing-parent no-transport refusal, post-delete GET-only refusal, source
   guards and natural owned process/server closure must still match. Compile,
   fixture, TLS or other assertion failures are INVALID rather than this RED.
4. This instrument names a failed test assumption; it does not qualify the
   lifecycle, establish a product privacy defect, permit a lock-file wildcard
   exemption or release any full gate. Only one separately coordinator-released
   diagnostic replay is planned, after the active bounded Git phase closes.
   Any later correction requires the observed file contract and a separate
   source-scope decision. Runtime title and historical-outbox limits remain.

### Observed lock contract and correction criteria

The separately released diagnostic completed naturally with the expected RED:
eight leaves passed, only the parent and package failed at the unchanged
blanket-mode assertion, exit was 1 and no node skipped. Its sorted actual
witnesses named exactly five regular files: operations JSON was mode 0600
(63,773 bytes), its `.lck` was mode 0644 (zero bytes), the scoped marker JSON was
mode 0600 (103 bytes), revision JSON was mode 0600 (2,637 bytes), and its exact
`.lck` was mode 0644 (zero bytes). All three scoped paths shared one 64-digit
lowercase hex directory beneath `webdav-delivery`. All lifecycle transport
vectors remained exact and source guards held. The run coexisted with a
coordinator-admitted Go actor; no machine-wide quiet, foreign completion or
performance-cause claim follows. The observed empty lock metadata explains the
new test's blanket assertion failure, not a product privacy defect.

Before correcting the new test, the correction's pass/fail criteria are:

1. The same test-owned guard must validate synthetic controls and the actual
   captured final support snapshot. It may allow a mode-0644 regular file only
   for `collaboration-operations.json.lck` or
   `webdav-delivery/<64-lowercase-hex>/webdav-revisions.json.lck`, when empty and
   paired with its corresponding present regular mode-0600 content-state file.
   Named locks may be mode 0600 or 0644; no other mode is accepted. Every other
   regular file remains mode 0600. The whole-tree resolved-credential scan and
   actual sorted path/mode/byte-count witnesses remain intact. No wildcard
   `.lck` exemption or production/helper change is permitted.
2. `TestLocalWebDAVCommentCLIStateModesOpposites` must accept one healthy
   private-content/empty-named-lock snapshot and reject four changed snapshots:
   an unknown mode-0644 revision-lock path outside the valid scoped namespace
   despite its private pair, a nonempty operations lock, a nonempty valid scoped
   revision lock, and a missing content-file pair. Each changed snapshot must
   log its independently differing hash before grading. These five leaves plus
   their parent are six PASS nodes. A swallowed exception or unchanged negative
   snapshot is INVALID. Body controls are not duplicated or repeated here.
3. After those controls qualify, a separately released corrected actual
   lifecycle must produce its original nine PASS nodes, one PASS package,
   exit 0 and no skip. All six writes/replays, refusals, independent wire and
   ETag checks, retained outbox/receipt/Pull assertions, five regular-file
   witnesses and natural owned process/server closure remain required.
   The only changed final acceptance rule is the exact observed distinction
   between empty advisory locks and content-bearing private state.
4. Original failed lifecycle and diagnostic source bytes, logs and receipts
   remain preserved. The new control phase and corrected lifecycle are HELD
   until source-ready review and separate coordinator resource release; a
   full CLI/e2e, affected race, vet/build, normal-hook or land gate is not
   authorized by source preparation. The combined two-test node count would
   be 15, but calibration must qualify before actual lifecycle execution.
   No whole-Mission, live-service or production-regression claim is made.
   Comment title still starts and stays empty, and approved historical outbox
   content remains intentionally retained.

### Corrected bounded acceptance result

The exact shared-state guard's five leaves and parent passed on 2026-10-13:
six PASS nodes, one PASS package, exit 0 and no failures or skips. The healthy
snapshot delivered its unchanged hash and was accepted. Four distinct changed
hashes were delivered for the unknown public scoped-lock path, both nonempty
named locks and the missing private pair; the same guard used by the lifecycle
rejected each. No lifecycle fixture ran in that calibration phase.

After separate coordinator release, the corrected actual lifecycle completed
with nine PASS nodes, one PASS package, exit 0, no failures or skips and empty
stderr. Each of six applies logged `(exit, requests, PUTs) = (0, 2, 1)`. Each
exact replay logged `(0, 0, 0)` with unchanged HOME. The missing-parent preview
logged `(1, 0, 0)` with unchanged HOME, while post-delete React logged `(1, 1, 0)`.
The parent PASS includes independent current-wire observation, exact conditional
headers, retained delivery/receipt/history checks, current Pull 2 then 0, the
one-parent/one-child inbox and detailed pending deletion source assertions.

The unchanged sorted file witnesses contained exactly three nonempty mode-0600
JSON files and two empty mode-0644 advisory locks. The shared exact-class guard
passed on that actual snapshot, and the whole-tree credential scan remained
unchanged. Normal result/receipt output contained no source or resolved
credential canary. Process/server cleanup was natural and the owned process
group was empty after reaping; owned/protected source guards and the empty index
held. The pinned runner used two jobs, nice 15, offline resolution, child umask
022 and a fresh short private native HOME. Original failed lifecycle/diagnostic
source and outputs remain preserved; the correction qualifies the new test
contract, not a production privacy fix.

This is bounded CLI acceptance on accepted main `4ba5b478`, not complete
integration or the whole Mission. The selected roadmap task stays pending until
coordinated current-main adoption, complete CLI/e2e, affected race, vet/build,
normal hooks and land qualify. Full-gate environment preparation uses a short
physical `/private/var/tmp` root with no underscore/dot directory segments and
no global support override. The source-audited known socket templates fit the
pinned Darwin 103-byte Unix-socket path bound; full-suite behavior is still
pending. No test exclusion, unrelated source repair, installation, restart or
publication followed the bounded results.

### Source-only identity-set correction before execution

The initial source packet's final inbox assertion required two events and
validated each as a parent or child, but did not count one of each identity. A
hypothetical pair of child tombstone events with distinct event IDs could evade
that test-owned loop if the store admitted it. The current WebDAV producer uses
deterministic event IDs; no product failure or runtime result was observed.
Before any execution, criteria 1 and 5 therefore require an independent exact
identity-set observer, its healthy/duplicate-parent/duplicate-child/foreign
controls, and its use on the actual saved inbox. All existing count and detailed
per-event assertions remain. Initial packet hashes and body-omission candidate
are retained privately as source history; this correction adds no production,
fixture, helper or runtime change.


### Final current-main verification after restart

The application restart did not interrupt the saved pre-restart CLI/e2e,
affected race, vet or build processes: their actual receipts ended naturally
with exit 0 before the restart. The build ended at 2026-10-13T18:14:53.735606Z.
After adopting whole accepted main `747acf40215acb8c1c867e48877ef3032c444993`, whose incoming
delta contained only roadmap and two design documents, the qualified new test
remained byte-exact. One fresh full unfiltered `cmd/commandem` plus `test/e2e`
run completed naturally with 4,923 PASS nodes, six unchanged optional browser/
route skips, zero failures and two PASS packages. All 35 new WebDAV nodes and
all wire, identity, state-mode, apply/replay, refusal and privacy witnesses
qualified again. The private runner used the pinned Go 1.27.2, two jobs, nice
15, a short discovery-visible `/private/var/tmp` root, native private HOME,
child umask 022 and offline modules. Its owned group was empty after reaping.

The previous affected race result (35 PASS), vet and build receipts remain
valid evidence for the unchanged test/runtime bytes; race covered the test-
owned fixture and observers, while TestMain built the real CLI without race
instrumentation. The initial blanket-state-mode failure and exact diagnostic
RED remain retained; no production privacy fix or historical-content erasure
is claimed. Criteria 1 through 6 and the privacy/isolation/full pre-commit
verification portion of criterion 7 are PASS within these bounded fixture
limits. This 747-base run qualified the bounded real-CLI verification, but the
resource guard stopped before the canonical selected-task mutation, normal
commit hooks or land. The selected task remained pending at that checkpoint.
The incoming runtime-changing unit requires a separately reviewed final-base
verification before canonical completion and normal integration.
The original adapter/live-service/concurrent-writer objectives remain open.
No provider, owner-data, native app, install, restart or publication action is
part of this unit.


### Final verification on accepted Full-autonomy main

The saved 747-base run completed at 2026-10-13T19:07:03.323035Z with
4,923 PASS nodes, six inherited optional skips, zero failures and all 33
grading checks true. Its next resource guard stopped before any canonical
task completion, commit hooks or land. Those receipts and the original
failed observer/lock diagnostics remain retained as historical evidence.

After the coordinator's accepted Full-only source and record commits, this
unit adopted whole `878496b96fa9c77be1c553c97707e39693179478`. The incoming runtime changes
were limited to Codex approval/guarded execution, its named tests and their
roadmap record; all 12 protected WebDAV/fixture/guide bytes and the qualified
new test remained unchanged. The previous affected race result (35 PASS),
vet and build receipts remain historical evidence for those bytes, while
normal mandatory hooks verify the actual final checkout independently.

One fresh unfiltered `cmd/commandem` plus `test/e2e` run on the accepted
Full base completed naturally with 4,923 PASS nodes, the same six optional
browser/route skips, zero failures and two PASS packages. All 35 new WebDAV
nodes and independent wire, identity, state-mode, apply/replay, refusal and
privacy witnesses passed. The unchanged pinned Go 1.27.2 runner used two
jobs, nice 15, offline modules, child umask 022, a short discovery-visible
`/private/var/tmp` root and a native private HOME without support overrides.
Its owned process group was empty after reaping.

Criteria 1 through 6 and criterion 7's privacy/isolation/current-base
verification are PASS within the fixture limits. Canonical completion is
only for selected task `t-f5341d6f`; normal mandatory commit hooks and
immediate DRYRUN workbench landing determine integration, with actual
outcomes retained separately. Broad adapter/Nextcloud/live/concurrent-writer
objectives remain open. The current tombstone is scrubbed, Comment title
starts and stays empty, and authorized historical outbox payloads remain
retained. No production privacy fix, live provider, owner-data scan, native
app action, installation, restart or publication is claimed.
