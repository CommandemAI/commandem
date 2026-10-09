# Mission 667 matching mirrored composer preflight

Trigger: the accepted count-only safety gate refuses every transfer with two
mounted editors. Production inspection shows each composer owns a native text
buffer, a separate SwiftUI draft binding, and two debounce layers. A matching
native buffer is a useful case that needs no choice of a winning draft.

This bounded change permits mirrored transfer only for ordinary retained drafts
whose mounted native buffers match byte-for-byte. Divergent mirrored buffers,
unavailable snapshots, marked text, and ephemeral mirrored drafts remain explicit
refusals. The existing sole-editor path is preserved. Ephemeral coordination
requires a separate memory handoff; this change cannot claim that delivery.

Criteria written before implementation or native execution:

1. Two production ComposerField instances mounted in separate windows register
   actual native snapshots. Fresh matching edits before the 450 ms debounce
   must synchronously update both bindings and call both persistence hooks.
   After each native debounce interval, neither old callback may replace the
   retained matching draft. A count-only guard must fail this positive control.
2. Two mounted native buffers with different bytes must refuse with zero flush
   callbacks and leave both buffers, bindings, and tab placement unchanged.
   Swift canonically equivalent strings with different UTF-8 bytes must refuse
   too. Allowing every mirrored flush must fail these negative controls.
3. Unavailable mirrored snapshots (including legacy registrations, marked native text,
   missing persistence hooks, and ephemeral composer policy) must refuse without callbacks. A matching
   buffer elsewhere must not qualify an unreadable participant.
4. Every matching participant must flush; flushing only one must fail. During
   coordinated flush, any registration replacement/teardown or native-buffer
   mutation must prevent acceptance before topology can be written. Recursive
   preflight must refuse. Flush order must never choose a divergent winner.
5. A matching mounted-editor preflight followed by the actual tab store move
   must preserve the original namespace and retained draft. A divergent root
   preflight must leave root placement/backfill unchanged. The original sole
   editor, unmounted namespace, stale token, independent namespace, and
   conservative legacy-registration assertions remain intact.
6. Production pull and push routes must both keep preflight before move/moveRoot
   and keep project, pending confirmation, and dirty file guards. Refusal text
   must describe differing or unavailable drafts and preserve their content.
7. For the LEGAL transfer lifecycle, matching native editors first preflight
   and retain their draft, then a reused production editor must flush to its
   CURRENT namespace and CURRENT binding. Old-host teardown after that
   qualified preflight must not resurrect a pending native debounce. A
   namespace rekey WITHOUT that safe boundary remains ineligible for mirrored
   transfer: require no pending native callback AND native bytes equal to
   lastPushed before refreshing a new-scope binding. A type/undo sequence with
   equal text but a queued callback must also refuse. Do not reset an unsaved
   native buffer, invent a winner, or change generic dismantle/close policy.
   Same-namespace re-renders must preserve active native typing.

No-write scope: unreadable/divergent PRE-flush snapshots cause zero flush or
persist calls. If a callback changes text or registrations DURING an otherwise
matching flush, the earlier matching draft may already have been flushed;
that post-flush conflict must refuse tab placement, not claim a rollback.

Continuation baseline note: the existing count-only baseline guard remains in
the registry. The earlier compile-only log is NOT a baseline verdict. The new
lifecycle controls below are written before their baseline run or correction.

## Actual baseline and boundary refinement, before correction

The authored 16-case count-only baseline completed with natural exit 1:
7 cases passed, 9 failed, 45 assertion failures, zero unexpected exceptions.
Actual matching two-window buffers reached the native editor but were refused;
different/Unicode/unavailable/marked/missing-retention/ephemeral controls passed.
The real reused Coordinator wrote to its old binding, and the retained old
Coordinator's queued callback overwrote a replacement draft after dismantle.
Raw log: `/private/tmp/commandem-m667-mirrors-baseline-2.log`; exact original
16-case test source: `/private/tmp/commandem-m667-mirrors-baseline-2-tests.swift`
(SHA256 `cac568dc22559b02dafc6691778a0f06b290a2f624de762a23db02af84ebf92f`).

The standalone unflushed-rekey/dismantle assertions attempted a broader policy
than this transfer unit can safely promise: cancelling on every close or
resetting a prior unsaved buffer could discard typing. They are preserved as
real OUTSIDE-TRANSFER negatives, not hidden or relabeled as fixed. Root and
independent reviewer narrowed criterion 7 BEFORE production correction or
new runs: qualify the actual preflush-before-transfer/reuse/teardown boundary,
and refuse unsupported unflushed rekeys (including undo-to-base with queued
work) without adding a generic close or migration policy. Current binding
refresh applies only to coherent scopes; an unsafe rekey stays ineligible
until a new host mounts. No old native buffer is cleared by the new code.

An unsafe rekey must refuse its SOLE-editor flush as well as mirrored flushes:
otherwise its old binding plus new persistence hook would remain an unsafe
handoff. A registration-level canFlush predicate defaults true for existing
callers and ordinary coherent sole editors; the native incoherent-scope latch
is the new exceptional refusal. Clearing a finished native debounce item is
only lifecycle bookkeeping, not a timing/debounce-policy change.

The first corrected run delivered 19 actual cases: 18 passed, one assertion
failed. The qualified reuse fixture now had a second old-namespace mirror,
but retained the former single-host assertion that the old namespace must
have NO registration. Actual token-scoped behavior correctly retained the
other host. The assertion is corrected to REQUIRE that surviving registration;
no product code changed for this instrument correction. The original log
`/private/tmp/commandem-m667-mirrors-corrected-2.log` and its failed assertion
remain retained. This is not a claim that the failed run was all green.

## Negative safety treatment, written before its run

After the corrected 19-case GREEN, temporarily omit ONLY the native snapshot
UTF-8 equality predicate in editorsMatch. Keep token, readability, scope,
retention, callback, and production-native controls unchanged. Run exactly
testDifferentMountedDraftsRefuseBeforeAnyFlushOrRootPlacement and
testCanonicallyEquivalentButDifferentUTF8DraftsRefuse. BOTH must fail their
zero-write/refusal assertions; the difference must reach actual mounted
NSTextView snapshots and real flush/store paths, not a fake return value.
Any compilation/tool/refusal before those treatments is INVALID, not the
required negative. Restore the exact original registry SHA256
`2aa173aa4b0da34a014f0823f45fdfdcbcd35c7b308f81b75f3ec7d8e244a93b`
before a new combined focused run. No omitted safety predicate may land.

Verification scope: focused XCTest controls may mount production native editors
and production chat composers with provider starts suppressed. They do not prove
physical drag delivery, installed runtime behavior, live provider continuity,
or a complete conflict-resolution policy. Mission 667 and physical-drag Task 3
remain open. Native execution is serialized by the root; normal full Swift
commit gates remain required before source acceptance.

## Actual focused verdicts

| Criterion | Grade | Delivered evidence |
| --- | --- | --- |
| 1 matching and both debounces | PASS | Two real windows/native fields; both fresh bindings and hooks flush once before either old callback, and remain stable after 650 ms. Actual production ordinary ChatTabHost pair persists the matching fresh draft. |
| 2 distinct bytes refuse | PASS | Distinct and canonically equivalent/different-UTF8 native drafts cause zero callbacks and no placement. The exact omitted-equality treatment causes BOTH controls to fail, 12 assertions, actual unsafe writes/root move. |
| 3 unavailable policy refuses | PASS | Legacy/nil snapshots, native marked text, actual missing persistence hook, and production ephemeral pair refuse without forced persistence. |
| 4 every participant/tokens | PASS | Both real fields flush; actual registry callback changes and token replacements prevent topology, recursive coordination refuses. Post-callback refusal is not a rollback. |
| 5 identity/regressions | PASS | Native preflight then real store transfer retains namespace and draft; existing transfer/root/history/submission cases pass in the restored combined 85. |
| 6 caller safety | STATIC CLEAR | Both actual cross-pane source routes still preflight before move/moveRoot; project, dirty-file, confirmation, drop and accessibility policies unchanged. No physical drop/action execution claim. |
| 7 coherent lifecycle | PASS, bounded | Qualified preflush then real root move/reuse/teardown retains old draft and updates only the current binding. Unflushed and undo-to-base queued rekeys refuse sole/mirrored flushes; old native bytes and original probe remain intact. Delivered idle work clears pending state; same-scope render preserves active typing. |

Actual outer terminals, no inferred successful wrappers:

- Count-only baseline: session 15556 exit 1, 16 unique cases, 7 PASS/9 FAIL,
  45 assertion failures, zero unexpected exceptions; raw SHA256
  `89c29f200b9e11eea2fcdd46ee721d4482e3726bd010e5d004e21707575dab15`.
- First corrected instrument: session 4761 exit 1, 19 unique cases,
  18 PASS/1 FAIL (the surviving-token fixture assertion described above).
- Corrected controls: session 32497 exit 0, 19 unique PASS/0 FAIL/0 SKIP;
  `/private/tmp/commandem-m667-mirrors-corrected-3.log`, SHA256
  `a250250726b315855714fab8ff236de3bc30142cce6aed480f4319de990c0a51`.
- Omitted-equality: session 15779 exit 1, 2 unique FAIL/12 assertions;
  `/private/tmp/commandem-m667-mirrors-omitted-equality-1.log`, SHA256
  `965cfc566a807c7cc2e92635f39a483b601d2632026dfbdca2a0f189ff3864cf`.
- Exact restored combined: session 19450 exit 0, 85 unique PASS/0 FAIL/0 SKIP;
  `/private/tmp/commandem-m667-mirrors-restored-combined-1.log`, SHA256
  `615e4b0dcd0de7837d7196ff4be4d2ecac48c71da61d7d132b03feda4ea75687`.

Saved-log starts/terminals/unique-name counts match 16/19/19/2/85 respectively.
The inventory read removed ONLY the known SwiftPM native-build deprecation
warning that split a case-name line, not failures or arbitrary log content.
Production fixture starts were suppressed by COMMANDEM_SOAK; its deliberately
empty `/usr/bin/true` metadata stub reports JSON decode warnings, not usable
backend/account/privacy certification. No provider process or installed-app
interaction was part of these tests.

Unsupported reused-host sending and general namespace migration/close retention
are NOT certified: the conservative scope latch requires a fresh host for
transfers, and existing onSend behavior is not redesigned. Ephemeral mirrored
handoff, divergent-draft merge policy, physical/TCC drag and live-provider
continuity remain open. Original Mission 667 Tasks 3/5 are not closed by this
matching ordinary-draft acceptance; no temporary omitted guard remains.
