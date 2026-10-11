---
mission_id: m-0084a5c7
---

# Generalize Cmd+F pane-local filtering beyond Chat and Roadmap

## Trigger, evidence and mechanism

Owner follow-up, 2026-10-10, after confirming Chat's and Roadmap's Cmd+F
both route correctly (c25758d5): "would also like this expanded to every
pane," while explicitly choosing to keep the filter (not highlight-and-find)
behavior Roadmap already has. This is a design-and-handoff unit: the owner
asked for this to be designed, not built, in this session (stated quota
reason).

The mechanism to extend already exists and should not be reinvented:

- `FindShortcutController` (menubar/Sources/CommandemMenuBar/FindShortcut.swift)
  is a local `keyDown`/`leftMouseDown` monitor that resolves Cmd+F to
  "the pane you last clicked" via invisible `PaneMarker` NSViews tagging
  each pane host with what it shows, then calls `Self.route(pane:tab:tabs:)`.
- `route` already reads the ACTUAL visible `ProjectDetailView.Tab` for the
  resolved pane (`registry.viewState(for:secondary:).tab`) before deciding
  what to do -- today only `.chat` and `.roadmap` are handled; every other
  tab falls through to `.passThrough`.
- Roadmap's own wiring (`findPaneKey` + `.onReceive(.commandemRoadmapFind)`)
  is the precedent: a plain `NotificationCenter` post keyed by pane storage
  key, not registry state, because a pane's view state may not exist yet
  when the notification fires and a SwiftUI body must never create registry
  state as a side effect of being asked about Cmd+F.

The generalization is almost entirely MECHANICAL: add a case to `Route`,
add a case to the `switch tab` in `route()`, add one more
`Notification.Name` (or reuse one generic name carrying both a target pane
key AND which tab it is for, so every pane subscribes to the SAME
notification instead of each inventing its own), and give each target pane
the same `showFind` / `findQuery` / "the matching text" pattern Roadmap's
`missionSearchField` and `showMissionSearch` already demonstrate.

## What "filter" means per pane

Not every pane holds the same kind of data, so "filter" is specified per
pane rather than assumed identical. Each row below is ONE bounded unit; do
not merge rows into one mega-commit (same per-unit-lands-separately
discipline every other Mission in this roadmap follows, e.g. 610/615's many
`codex-NNN-*` branches off one Mission).

The following table is the historical initial proposal. Its History, Board
and Links inventory assumptions are superseded by the verified inventory and
accepted pane results below; it is retained as design history.

| Pane | What already exists | What Cmd+F should do |
| --- | --- | --- |
| **Files** | `CommandemFiles.swift` already has an ALWAYS-VISIBLE `TextField("Filter files…", text: $searchText)`. No toggle, no Cmd+F binding. | Cmd+F focuses the existing field (no new UI; this is the cheapest row and a good first unit to prove the generalized routing end to end). |
| **Diff** | No filter. Diff lists changed files/hunks. | Filter the file list by path substring; hide hunks of files that don't match. Follow the render-perf doctrine already documented in this file for Diff specifically ("a scrolled region renders as a document") -- a filter must not reintroduce N-row-view composition. |
| **Log** | No filter. Tails a project's log file as text. | Filter VISIBLE lines by substring (client-side on the already-loaded tail, not a re-fetch with a different grep). Follow the same doc-rendering rule `logDocText` already uses. |
| **Activity** | No filter. A feed of commits/runs/checks/deploys. | Filter feed rows by substring over the row's rendered text (commit message, run task, check name). |
| **History** | No filter. Check-transition log. | Filter entries by substring. |
| **Board** | Renders the SAME `missions` array Roadmap's List view does, via `RoadmapLanes`, but has no `missionQuery` of its own and takes no filter today. Mission 741 fixes `missionMatches`'s coverage; Board does not yet call it at all. | Reuse `RoadmapView.missionMatches`/`searchFiltered` exactly (do not fork the matching logic) so Board and List search identically; Board's own existing "search forces List view" rule from c25758d5/9aa3bf3f's Cmd+F fix may need revisiting here, since the request now wants Board to filter natively instead of jumping away from it. Decide and document which, once this unit starts -- it's a real open question, not a given. |
| **Notes** | A free-text scratchpad. | This is closer to Chat's original "find in conversation" shape (search WITHIN one text blob) than a list filter. Reuse that pattern (match count, prev/next within the text) rather than the list-filter pattern the other rows use. |
| **Links** | A list of broken links. | Filter rows by URL/source substring. |

## Explicit non-goals (named so they are not silently assumed in scope)

- **Chat, Roadmap**: already shipped (ad70b75a, c25758d5, 9aa3bf3f). This
  Mission does not touch their logic except where Board's reuse of
  `missionMatches` requires it.
- **Search tab**: it already IS a search surface (git grep across the
  project); Cmd+F there should do nothing new, or at most focus its
  existing query field -- confirm current behavior before changing
  anything.
- **Shell tab**: a real terminal (SwiftTerm-backed). Terminal find
  (matching iTerm/Terminal.app's own Cmd+F-in-a-terminal convention) is a
  materially different, larger primitive (scrollback search, not a SwiftUI
  list filter) and is deliberately deferred to its own future Mission, not
  folded in here.
- **Graph (Matrix), Stats, Config, Actions**: lower expected value (Graph
  is a visual node layout, not a list; Stats is numeric; Config/Actions are
  short, static-ish lists where the "short and shallow, don't convert"
  exception likely applies). Not in scope for this Mission; revisit only if
  a later owner report asks for one specifically.

## Shared plumbing to land FIRST, before any per-pane row

| ID | Required behavior | Failure that rejects the change |
| --- | --- | --- |
| C1 | One generic `Notification.Name` (replacing or sitting alongside `.commandemRoadmapFind`) carries the target pane storage key; `FindShortcutController.route` gains one `Route` case per newly-supported tab, each posting that notification rather than hand-rolling a new per-tab mechanism. | A bespoke monitor, menu item, or `.keyboardShortcut` per pane (reintroducing the exact bug class ad70b75a fixed: a hidden-button binding that silently never fires). |
| C2 | Each newly-wired pane follows Roadmap's `findPaneKey` precedent: a plain value identifying which pane key it answers for, compared against the notification's payload, never a registry-state lookup inside the pane's own body. | Reading/creating `ChatRegistry`/view-state inside a body as a side effect of deciding whether to react to Cmd+F. |
| C3 | `FindShortcutTests`-style pure routing tests cover every newly-supported tab case, matching the existing test's shape (`F.route(pane:tab:tabs:)` -> expected `Route`), seen RED against the unmodified `route()` before the fix. | Only testing the new pane's own filter logic without also pinning the routing decision that reaches it. |

## Per-pane rows

Land each pane row as its own commit/unit once the shared plumbing above is
in. Each row gets its own criteria table written at the time that row
starts (this document intentionally does not pre-specify per-pane test
assertions it cannot yet see the real code for -- write those against the
actual pane file, the way 741's criteria were written against the actual
`RoadmapView.swift`, not assumed in advance).

## Results

### Shared delivery criteria, written before implementation

The owner authorized development after the plan handoff. This session
implements the shared foundation, then one specified pane per accepted unit.
Each unit uses this durable workbench and lands separately with normal
hooks. No provider calls, app restart or push.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| S1 | Every specified tab has an exact primary/secondary routing case; selected Chat file tabs and excluded tabs retain pass-through. | Existing eight new-tab decisions remain pass-through, or a wrong pane key is selected. |
| S2 | One generic notification reaches a mounted native target for the exact window, pane key and tab. Its callback is refreshed by updateNSView. | Another window with the same project/pane key, a sibling pane or wrong tab receives the action. |
| S3 | Only one matching mounted endpoint may consume the request; absent, detached or duplicate endpoints preserve native Cmd+F. | Plumbing swallows a key for a pane not yet integrated, or chooses an arbitrary duplicate. |
| S4 | A request performs its action exactly once; plain value targeting introduces no registry lookups in pane bodies. | Re-delivery performs twice, or focusing creates chat state. |
| S5 | Compiled old routing controls are RED before treatment; actual native endpoint and wrong-window omission controls discriminate. Normal full Swift hooks pass before land. | A compile failure or synthetic success is counted as a qualified control. |

Source inspection also corrects the planned pane descriptions: History is
saved provider-session history and already has a filter; Board is the
project message thread (distinct from the Roadmap kanban); Notes is one
document of private note entries; Links is pinned URLs. Their later criteria
will follow those actual surfaces. Roadmap's existing kanban-to-List search
policy remains intact in this Mission.

### Shared foundation verdict

Trigger: Cmd+F had no pane-owned route for eight specified tabs. The fresh
unchanged routing test ran RED with sixteen intended assertions (eight tabs
in each pane), zero unexpected failures. Two earlier attempts failed before
tests because a copied compiler module cache retained another workbench path;
those are setup failures, not qualifying controls. A normal package clean
and fresh build produced the retained baseline.

Mechanism: routing ended in pass-through, and a key-only notification could
not prove an exact same-project window recipient. The new typed synchronous
request requires exact native window, pane key and tab. It consumes only one
mounted, visible endpoint; absent/ambiguous endpoints retain native fallback.
The endpoint refreshes its callback in updateNSView, without registry access
inside pane bodies.

Treatment: the 33-test affected run passed routing, Close Tab, existing
Roadmap search and four native endpoint controls. The additional mounted
SwiftUI callback fixture passed (five endpoint tests total). Removing only
the native window identity guard made the explicit foreign-first request
control RED; final source restored byte-for-byte. These tests qualify local
delivery and isolation, not physical keyboard interaction in the installed
app. Queries and user documents are not logged or persisted by this helper.
The full normal Swift commit gate and actual land receipt follow separately.

The first mandatory full hook was interrupted by this lane after a slow
native suite. Its initial sample was in an existing Close Tab sheet, but
its final retained log showed progress through Snapshot and Split tests;
there is no reproduced alert hang or product failure from that observation.
The partial run does not qualify acceptance. No fixture/source change was
made from the unconvicted hypothesis; the unchanged full gate is retried.

The unchanged retry completed 2843 tests with 31 skipped and one failure:
StalledFetchTimeoutTests measured 1228.45 seconds against its five-second
wall-clock limit. Local power logs show repeated idle/maintenance sleep
cycles over that run, including the timeout interval. The next unchanged
normal hook uses a temporary caffeinate idle-sleep assertion bound to its
process. This changes execution conditions, not the timeout assertion or
product bytes; no installed app or persistent power setting is changed.

Shared foundation final acceptance: unchanged awake normal full Swift
hook PASS, secret/roadmap/workbench hooks PASS; commit and immediate normal
DRYRUN land accepted 80e89295. No installation/restart/push.

### Files criteria, written before wiring

Trigger: the existing Files filter is reachable by mouse but Cmd+F has no
mounted endpoint. No extra search field or filter algorithm is needed.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| F1 | Mounted ProjectDetailView routes Cmd+F to its existing Files filter in primary and secondary panes. | On accepted shared plumbing without Files wiring, the event remains unconsumed and the field has no editor. |
| F2 | Repeated find focuses without clearing the current query; existing clear action and file operations remain intact. | Entered query is changed by repeat Cmd+F. |
| F3 | Wrong pane key/window cannot focus the Files field. Plain findPaneKey is supplied by the host. | Foreign request focuses or source body reads registry state. |
| F4 | Native controls use off-screen owned windows, temporary filesystem roots and pinned non-provider CLI. Full normal hooks and land qualify the unit. | Provider access, user folder mutation or an incomplete gate is reported as acceptance. |

Affordance ledger: the always-visible Filter files field, clear button,
file sort, refresh, preview and editing paths remain. Cmd+F changes only
focus. Escape clears the filter and leaves the field. No data reload,
provider selection, draft or file write is caused by Find.

Files verdict F1-F4: compiled old mounted host ran RED (two tests, eight
intended failures, zero unexpected); the field existed but no Files target
accepted Find. Treatment affected fourteen tests GREEN: actual host in both
pane positions, native editor query preservation, Escape clear/blur, wrong
key refusal and generic endpoint/routing controls. Test CLI is pinned to
/usr/bin/false; file tree reads only the owned temporary fixture directory.
Files filtering, preview and editing algorithms are unchanged. The normal
full Swift hook and immediate land qualify final acceptance separately.

Files final acceptance: full normal Swift/secret/roadmap/workbench hooks
PASS, DRYRUN; immediate normal land accepted dda3b72b.

### History criteria, written before wiring

Source inspection: History is saved provider sessions, already filtered by
CommandemSessions.filterHistory and its always-visible Search sessions field.
This unit adds focus delivery only; it does not reread providers or change
saved-session admission, account/provider filtering, resume or export.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| H1 | Mounted primary and secondary History receive Cmd+F in the existing field. | Accepted generic plumbing without History endpoint leaves the event unconsumed and no field editor. |
| H2 | Repeated Find preserves the in-memory query; Escape clears and blurs it. | Focus resets the query, or Escape leaves filtering active. |
| H3 | Wrong pane/window cannot take focus; host supplies a plain findPaneKey. Existing saved-session filter tests remain GREEN. | Targeting or provider/account state changes during Find. |
| H4 | Native fixture uses temporary project roots and pinned false CLI, no provider calls; normal complete Swift hook and immediate land qualify acceptance. | Focus-only helper success is substituted for mounted host or full-gate evidence. |

Affordance ledger: provider picker, session list/detail, refresh, resume,
copy and export retain their existing paths. Only keyboard focus and
Escape-to-clear are added to the current query field.

History verdict H1-H4: compiled old mounted host RED8 (two tests, zero
unexpected failures). Treatment 39 affected tests PASS, including actual
primary/secondary field focus, repeated query preservation, Escape clear/
blur, foreign-key refusal, existing session inventory/provider/profile
filters and history document caps. Production matching, saved-session
selection/resume and CLI read/cache paths are unchanged. Full normal hook
and immediate land supply final acceptance; no installed-app claim.

History final acceptance: full normal Swift/secret/roadmap/workbench hooks
PASS, DRYRUN; immediate normal land accepted 296f2912.

### Log criteria, written before wiring

Trigger: Log has no find field; its already-loaded tail is rendered as one
bounded document. Query delivery must not restart the log process.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| L1 | Cmd+F opens/focuses one local filter; repeat preserves query; Escape closes and clears it. | Mounted current Log has no accepting endpoint or field. |
| L2 | Case-insensitive substring filtering covers the already-loaded tail before the existing render cap; no-match is empty and clear restores original order. | An interface-only query parameter with unchanged old projection returns all lines; earlier matching line is lost behind the unfiltered display cap. |
| L3 | Display omission counts only matching lines. Copy still copies the whole loaded tail; Follow/source selection and error handling stay intact. | Nonmatching lines are mislabeled as display omissions, or query alters source data/Copy. |
| L4 | Actual pinned fixture CLI is invoked once for initial Log read; focus/query/repeat/Escape perform no refetch/provider/write. | The fixture journal gains another Log command or query becomes CLI input. |
| L5 | Wrong targets retain generic refusal; affected tests and normal full Swift hook pass, immediate normal land follows. | A focused synthetic-only result replaces native/complete acceptance. |

The before projection test adds only a default-empty query argument to the
existing logDocText signature; its old unfiltered algorithm is unchanged
until the RED is observed. This is a compatibility seam, not an unmodified
interface claim. Affordances: one document, existing line count/Follow/
Refresh/Copy remain. Active query suppresses automatic scroll-to-bottom;
new lines still arrive and are filtered locally. Missing log stays distinct
from a nonempty loaded tail with no matching lines. Copy remains whole-tail.

Log verdict L1-L5: compatibility-seam baseline compiled RED6 across three
tests, zero unexpected failures: old projection kept nonmatches and lost an
earlier rare match behind the unfiltered cap; native host had no field.
Treatment 26 affected tests PASS, including existing Log document limits.
The actual fixture CLI journal contained exactly one Log read after Find,
typing, repeat and Escape. The first native run took 913.882 seconds across
observed maintenance sleep, so it supplies behavior evidence, not a latency
claim. Strengthening repeat to move focus away first passed on final bytes
(one native test, 0.834 seconds) under an AC system-sleep assertion.
Queries stay in memory; source task identity and whole-tail Copy method are
unchanged. Matching precedes the existing display cap; omission counts use
matching lines and no-match has a distinct label. Full normal hook and land
supply final acceptance separately.

The first complete Log hook ran 2850 tests, 32 skipped, one failure in the
unchanged StalledFetchTimeoutTests wall-clock assertion (514.6 vs 5 seconds).
Both idle/system assertions were active, but the native process waited in
an async XCTest step; a temporary display-awake assertion preceded its
terminal result. This does not prove a product or pane defect. The unchanged
source/assertions are retried with display awake from launch; that full
result, rather than the partial or timing-failed run, must qualify landing.

### Notes criteria, written before wiring

Source inspection: private Notes is one chronological document of validated
note entries plus a separate draft composer. Find must search within loaded
text, not filter away entries or mutate the scratchpad.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| N1 | Actual mounted Notes host opens/focuses a local Find field and Escape closes it. | Old host has no accepting endpoint or field. |
| N2 | Case-insensitive count and Previous/Next navigate occurrences in all loaded note text; UTF-16 ranges remain correct after emoji. No match/empty query cannot fabricate a hit. | Pure known-opposite ranges or actual selected document occurrence is wrong. |
| N3 | Rendering uses one read-only TextKit document, with a bounded Unicode-safe window around the current match; earlier/deep matches remain reachable. | Removing the window budget is GREEN, or a surrogate pair is cut. |
| N4 | Timestamp/body order, selection/copy and the draft/add/clear/refresh/error paths remain. A full-copy action preserves loaded-text access across display excerpts. | Find sends a note, clears data, refreshes or overwrites draft. |
| N5 | Real pinned fixture CLI performs only one initial validated read across native Find/navigation/Escape. No shared Find pasteboard, persistence or telemetry receives query text. Normal complete Swift hooks and land qualify the unit. | Native fixture journal records mutation/refetch, or tests alone are called installed-app acceptance. |

Affordance ledger: the existing document becomes read-only TextKit to permit
occurrence selection and scroll. The composer and failure/retry controls
keep their current bindings/actions. All loaded notes remain searchable;
only the rendered window is capped (UTF-16 bound implies a worst-case UTF-8
bound). Copy all loaded notes remains available explicitly when excerpted.
No full retained archive or physical keyboard/installed-app claim is made.

N2 supplemental rejection criterion (review before final gate): Swift String
canonical equality cannot key a UTF-16 range cache. Composed-to-decomposed
and reverse changes must invalidate stored offsets even when Strings compare
equal; before-fix offset controls must fail. Accessibility actions in the
synthetic mounted fixture require SwiftUI accessibilityEnabled=true, as in
the existing native gesture fixture; this changes test exposure only.

Notes pre-hook verdicts: N1 PASS: unchanged old mounted host, 1 test /
2 intended failures / 0 unexpected (`notes-before-final.log`); treatment
opens/focuses and Escape closes. N2 PASS: native next/wrap selections,
case/emoji/opposites and canonical-offset control (`notes-memo-before.log`: 2
intended RED) restored by exact UTF-16 cache keys. N3 PASS: deep/early and
surrogate-safe windows; budget omission 2 tests / 15 intended failures
(`notes-budget-omission.log`), exact final helper restored. N4 bounded PASS:
existing draft/model/add/clear/retry bindings unchanged; all existing notes
model tests included; explicit full-copy action exists. N5 PASS for exercised
path: actual pinned read journal is exactly one read, no mutation/refetch
through query/next/wrap/Escape. Final restored affected suite: 32 tests, zero
failures. Native bitmap inspected; off-screen native chrome is incomplete
in that bitmap, so scripted controls/selection qualify, not physical pixels.
Full hook and land still pending at this source freeze.

Retained invalid attempts: old Swiftly toolchain stopped in SDK/module
compilation; one wrong-cwd restoration attempt did not execute edits; the
subsequent compile found wrong host names and an onSubmit signature, corrected
before the qualifying old-source control. NSButton-only/AX traversal without
SwiftUI accessibility exposure could not locate Next; this was an instrument
failure, corrected using the existing gesture fixture's accessibility-enabled
test environment and unique actual action IDs. None qualifies as product RED.
Limits: scalar-safe windows can split combining graphemes; queries longer than
the window are partially selected. The render cap does not bound full loaded
document construction or match-array memory. No installed or physical claim.

### Activity criteria, written before treatment

A1: the mounted Activity host must consume scoped Cmd+F, focus a local filter,
retain it on repeat, and clear/close on Escape. The old endpoint must be RED.
A2: filter the visible projection of loaded events (day label, short time,
formatted event, project only in All projects), case-insensitively. Hidden
exit codes/raw underscore fields must not fabricate a visible match; empty
query restores original order and no match has an explicit state.
A3: one attributed document preserves day groups, status tone, event/time and
optional project identity. No per-entry actions exist. Apply the display budget
after filtering and disclose omitted matching events. Keep All projects,
Refresh/Retry and source limit 200 unchanged; no whole-archive claim.
A4: an actual pinned fake-history CLI journal must show one initial read across
Find/query/repeat/Escape. Query is absent from the task/request identity.
Complete normal Swift hooks and immediate normal land qualify this unit.

Affordance change: the feed's SF status icons become colored document glyphs,
with the same good/bad/neutral classification; day/event/time/project content
remains selectable in one document. This is structural rendering evidence,
not a measured performance improvement or installed-app acceptance.

Prior Notes final receipt: complete normal Swift hook PASS, commit/normal land
7cf5acd1. First normal land refused an old zero-byte primary index.lock;
26-minute age, no open holder and no Git process verified, artifact privately
preserved before normal successful land. No index/source record imported.
Activity scripted treatment will also inspect the actual displayed document
rather than only a focused query field; query filtering must remove the known
opposite event and restore it on Escape.

Activity fixture review: the pinned fake CLI now admits only the exact four
arguments `history --json --limit 200` before journaling success. Unexpected
arguments fail; this distinguishes unchanged source admission from merely
calling a command named history. A document-budget boundary control includes
the day heading, so a heading outside the budget must be rejected too.
Both controls are prepared; no compiled verdict is inferred.

Activity native-render control: the initial proposed selectable Text visibly
filtered the known opposite event (private off-screen bitmap inspected), but
its reusable AppKitTextInteractionView accessibility label retained the
previous unfiltered document. The final same-projection native control failed
once at the opposite event after query; prior identifier lookup failures were
fixture failures, not qualifying product failures. Before identity treatment,
require the actual native static-text label to match the visible projection
after query and restore. Refresh only this document's identity on exact UTF16
displayed-text change; retain the ScrollView, query, source and read identity.
This establishes synthetic native consistency, not physical VoiceOver or
performance certification.

Activity verdicts before mandatory normal commit gate:
A1 PASS: qualifying old-interface/old-host control compiled, two tests failed
in five intended assertions; final scoped focus/query/refocus/Escape passes.
A2 PASS: opposite visible/hidden field controls pass; exact four-argument fake
transport admits one read, and actual native filtered/restored document agrees.
A3 PASS: heading-outside-budget control RED2 was corrected; bold project and
primary event runs remain, with only status glyphs colored. Selection may reset
when displayed content changes. Shared character cap is not a UTF8/memory bound.
A4 PASS within fixture: final affected33 tests GREEN, exact one history read
and no additional/mutation request. Original fixture compilation and identifier
lookup failures retained as INVALID, not product evidence. The corrected
optional publication wait removes setup races. Actual identity omission still
RED1 after bounded projection wait; exact final source restored, all33 GREEN.
Private bitmap inspected: visible filtered event matches, native system chrome
is partially blank under off-screen rendering; no physical/installed claim.
Source frozen for mandatory full normal Swift hook, then immediate normal
DRYRUN land. Broad Mission742 remains open for Board/Links/Diff and handbook.


## Activity accepted terminal and Board next unit

Activity's final six-path unit landed normally as
`145ce2300409aa1abed92f430b93924feab1255d`. Its restored affected
33 tests passed, followed by the complete normal unfiltered Swift hook,
DRYRUN post-commit receipt (Go 0 / Swift 1), and immediate normal land
exit 0. Primary and owned workbench were clean and equal. The earlier
qualified baseline, heading-budget and native identity omission negatives
remain in their private receipts; no repeated control is required.

Board is the next separate unit. Its criteria and privacy/affordance ledger
are in `docs/design-742-board-find.md`, copied before any production
treatment. The first phase adds only ignored query/default initializer
seams for compiling the unchanged-algorithm rejection controls. The mounted
Messages transport and metadata-only History sample require actual initial
UI publication before a Find or projection refusal can qualify as RED.
Messages and History document identity are separately tested and adopted
only after each one's own reproduced failure. Current preparation is
source-only while the distinct mobile recovery owner holds the serialized
compiler/native gate; no Board acceptance is inferred yet.

### Board bounded acceptance packet

Board means the project Messages/History thread. The final default-query/API
baseline completed eight tests with 30 intended failures; two prior AX fixture
setup failures are excluded. Initial display-only filtering passed six pure
controls but each native selectable document retained the excluded Beta record.
Independent Messages and History identity omissions then reproduced one intended
native failure each. Exact restored source passes all 40 affected controls.
The local query searches loaded, displayed projections before existing budgets;
hidden history bodies and folded suffixes remain excluded, original evidence/
record links and Messages composer/read/mark-read paths stay intact. The normal
full Swift hook and immediate DRYRUN land govern this coherent unit. Links, Diff
and final handbook rebinding remain open.

Board's complete normal Swift hook and immediate DRYRUN land passed at accepted
`d36770315b2218b0de985ebaf08251167624499a`; all seven frozen owned paths remained
exact and the bench/main were clean. Broad742 remained open.

### Links bounded acceptance packet

Original mounted endpoint controls completed five tests with ten intended failures;
original canonical-equality removal seam RED2 with its ordinary-removal control
GREEN. Five mounted treatment controls now exercise focus/refocus/Escape, actual
TextKit Remove/native Enter write payload and all displayed pages. A shared AX
navigation-order bridge trap is retained as fixture-invalid and corrected only
in the owned test helper. Label-fold and page-bound omissions are independently
RED10 and RED11; exact helper restored and affected33 tests PASS, including the
existing Notes control. Full URLs match before bounded 32-item pages, and action
identity uses exact original loaded URL bytes. No browser/provider or real manifest
storage certification. Normal full Swift hook/immediate DRYRUN land govern this
unit; Diff and final handbook rebind remain open.

Links final acceptance: complete normal unfiltered Swift hook and applicable
secret/roadmap/workbench hooks PASS; no-Go hooks skipped truthfully. Post-commit
DRYRUN reports Go 0 / Swift 1, immediate normal land exit 0 accepted
`8875ef1d3df3284bcd460956099cb6a8eba11597`. Ten frozen owned paths and clean equal
bench/main were verified. Native fake reload returns the initial fixture JSON;
this certifies requested exact argv/payload, not real manifest persistence.

Diff is the final runtime pane. Its original-model/API baseline completed
22 tests with 107 assertion failures and zero unexpected failures; two
NFC-only fixture assumptions were later classified invalid. The saved log
terminal is retained, while its recovered outer status is unavailable. New
criteria-first candidate controls cover exact v2 submodule flag positions and
unfiltered unknown-path document preservation. Their candidate results are
not inferred from this baseline. Root's next heavy phase is explicitly held
for the separate744 whole-unit acceptance. Final handbook rebinding waits for
all eight runtime panes; broad742 remains open.

Diff bounded packet: corrected restored24 and all67 affected controls PASS.
Original typed-field/unknown-content candidates separately RED; fixture-only
NFC assumptions and incidental throw are excluded from product evidence.
Six independent omissions RED5/2/11/5/11/4, exact final sources restored and
all ten Git execution-method bytes unchanged. The one document retains unknown
redacted content without hunk actions and admits captured-mode original patches
only. Whole744 accepted source remains; only the Diff host key and stale Files
shortcut comment are added. Mandatory normal full Swift/land govern acceptance.
Final shared handbook rebinding remains the only remaining742 work after this
unit is accepted; no physical UI/write/freshness/row-ID certification follows.


Actual first complete normal hook: exit1, 2926 tests/32 skips/two
assertion failures, zero unexpected. Both failures are the existing smart-reply
stale-result test reporting nil terminal fields after a fixed300ms sleep.
Diff controls pass in this complete run. Preserve the failed gate; it is not
full acceptance. Source-level capture/sequence review exposes a fixture
synchronization hypothesis, not a convicted production defect. Separate
Mission600 exact-delivery/barrier controls must resolve it before this unit
retries its normal full hook. Task t-da587774 is pending; runtime/test bytes
remain exact to the preceding frozen packet. No control or gate replay is
claimed from this read-only diagnosis.


Whole accepted Mission600 dependency e3941af52c10e5a40ef429ed27622dec6dc9cf2a
now replaces the unsafe300ms fixture assumption, after a genuine delayed-before
RED2, restored producer9PASS and complete normal unfiltered Swift acceptance.
The first failed Diff full hook remains retained; it is not reclassified as a
pass. Normal whole-dependency adoption preserved the owned742 raw record and
all accepted outside-mission semantics. Diff model/helper/lens/test and Find
routing bytes remain exact; Window additionally preserves the accepted pin
indicator/help change alongside the minimal Diff findPaneKey seam. Combined
Window delta needs its own exact-hash review and final full normal acceptance.
No already completed focused or omission control is replayed from adoption.


Final Diff acceptance: source `860fa79042a86ac70670b504485e0c43f17d518c` completed the actual second normal
unfiltered Swift commit hook with outer exit0 and applicable secret, roadmap
and workbench gates PASS. Successful hook output suppresses the suite summary,
so the exact full-run test count is NOT_EMITTED; the earlier failed complete
run remains retained. Go and package-pin hooks skipped because this unit has
no matching changed files. Combined Window08a77 is independently byte-reviewed
against accepted e394: only the Diff key is added, while pin indicator/help
and all other host behavior remain. All nine frozen source/test/doc/roadmap
pins matched before closeout; all six runtime/test pins stay byte-exact.
Task t-da587774 is done; broad742 remains now for the final shared handbook.
The owned source backup is retained. This documentation-only closeout uses
normal hooks with appropriate no-source skips, then immediate normal DRYRUN
land. No focused controls, providers, installation, restart or push were run.
