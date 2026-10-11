---
mission_id: m-0084a5c7
---

# Board messages and messaging-history Find

## Trigger, evidence and mechanism

The owner authorized Mission 742's eight pane-specific Cmd+F units. The
Board tab is a project message thread with a Messages/History switch; it
is separate from the Roadmap kanban. Source inspection at `95d4ebae`
finds no Board accepting Find endpoint or local query. Its message and
history documents already retain bounded display projections, so searching
raw records would expose text that the user cannot see, including hidden
history bodies or folded message suffixes.

The proposed mechanism is one generic, exact window/pane/tab endpoint on
the existing Board root. Its in-memory query selects already-loaded
message blocks or admitted history rows using their displayed text,
before the existing document count/layout budget. Query state is absent
from every CLI task identity and never changes the source report.

## Criteria written before implementation

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| B1 | Real mounted Board Find focuses a local filter in the exact pane; repeat preserves query and refocuses; Escape closes and clears it. | Original mounted host passes through or has no filter. |
| B2 | Messages match case-insensitive displayed sender/recipient/non-note kind/short timestamp/folded body, with owner shown as `you`. Empty/no-match are opposites and original order/read styling remain. | Raw hidden kind, ID, timestamp or folded suffix becomes a hit, or ordinary visible fields cannot match. |
| B3 | Filtering precedes the newest-anchored document budget; an earlier matching loaded message remains reachable, and omitted counts describe matching messages. | Filtering the already capped document loses an earlier hit; nonmatching rows consume its budget/count. |
| B4 | History matches only displayed metadata and bodies allowed by the existing Excerpts choice, standard effective privacy and admitted wire report. Row links retain exact original IDs; reply links still consult the original report. | A hidden body, strict/incognito/unknown-mode body or folded suffix matches, or filtered indices retarget links/source selection. |
| B5 | History's original coverage/evidence qualifiers remain unchanged; local no-match is distinct from no records/source unavailable; matching omissions remain explicit. | Local filtering upgrades delivery/ACK evidence, hides coverage gaps, or looks like source success/absence. |
| B6 | Find does not send, change composer draft/recipient/kind, refetch, or mark additional reads. The real pinned synthetic CLI journal retains exactly the initial read and existing initial mark-read. | Query/repeat/Escape produces any extra read, mark-read or mutation; a populated composer changes. |
| B7 | Interface-only default-query/init seams preserve the old algorithms for compiled RED controls, followed by restored treatment/affected tests and the parent's complete normal Swift hook and land. | Compile/setup failure counted as RED, duplicate native gate, or an unverified packet called shipped. |

## Affordance and privacy ledger

Keep one attributed document per scrolled thread/history region, its
chronological/read styling, existing body folds and display budget. Keep
the message composer, recipient/kind picks, Send, Refresh, Messages/History
switch and history source/outcome/lane/excerpt controls. History record
links and source details keep original entries, IDs and allowlisted stores;
a query does not alter Go's evidence stage or admission. The visible query
is memory-only; no shared Find pasteboard, preferences, telemetry or
provider call receives it.

The new filter searches loaded display projections rather than a complete
archive or hidden bodies. DisplaySlice's existing character-count limits
are retained, not relabeled as a new byte/memory guarantee. This source
preparation runs no compiler/native/provider/install/restart/push action.
Parent owns host key wiring, shared design/roadmap and serial acceptance.

## Control and treatment packet

Prepared baseline production copies add only ignored default `query`
parameters and a default `findPaneKey` initializer seam. Their original
algorithms and endpoint absence remain. New tests are shared between that
baseline and treatment. Actual verdicts, receipts and final accepted SHA
must be appended only after the parent's serial execution.

## Separate native document-identity phase — criteria first

The accepted Activity investigation found a reusable selectable SwiftUI Text
whose native accessibility label retained its prior document. That is evidence
to test Board, not proof that either Board document has this defect. The Board
fixture must first wait for UI publication after its exact synthetic transport
operations; transport journal completion alone does not prove UI publication.

| ID | Required behavior | Rejecting control |
| --- | --- | --- |
| B8 | Optional native-document probes wait at most three seconds for initial Alpha+Beta, filtered Alpha without Beta, and cleared Alpha+Beta. Only the deadline assertion fails; polling itself emits no failure. | A journal-only race or failing assertion inside a polling loop is incorrectly graded as a product RED. |
| B9 | Messages and History native projections independently reflect their local query and restore without changing source/coverage/privacy or draft. | On the initial filtering treatment, an actual native document still contains Beta after the Alpha filter while the query and initial publication witnesses succeeded. Activity's result alone is not a Board RED. |
| B10 | Only after a qualified Board native RED, refresh that selectable Text's identity on exact UTF-16 displayed content plus attributed link/style identity. Keep scroll containers, query/transport identity, original selected entries and owner/privacy policies outside the key. | Removing only the relevant identity refresh reproduces its native opposite-event failure on the final fixture; restoring it passes. Plain text identity alone aliases canonical-equivalent text or ignores link/style changes. |

The proposed inline value key includes exact displayed UTF-16, the complete
AttributedString value and exact UTF-16 link absolute strings per attributed
run. AttributedString conforms to Hashable through AttributedStringProtocol
in the local SDK; the exact text component avoids canonical-equivalent String
aliasing, while the attributed value retains run boundaries/fonts/colors/links.
The additional exact link component does not treat a URL's semantic equality
as proof of identical link code units. The key stays local to each Text and is
not a new shared runtime renderer, source identity or privacy admission rule.

Prepared phases remain separate: original/default-query baseline; initial
local-filter treatment without any document identity refresh; final identity
candidate; and independent Messages-only/History-only identity omission
controls. Root must run the unchanged fixture on initial treatment, retain
actual native RED or no-defect verdict, then adopt only a convicted refresh.
Messages use the actual ProjectDetailView and pinned fake CLI with its exact
initial read/mark-read journal. The additional History native sample uses the
actual BoardPaneView/MessagingHistoryPane and a metadata-only preview; it
exercises public pane Find/query/clear, not physical source/excerpt pickers,
live CLI History admission or private data. Existing pure privacy/record-link
controls remain unchanged. Selection can reset only when the displayed
document identity changes; physical VoiceOver/link activation, style pixels
and performance remain unverified. No prepared phase is accepted here.

## Actual baseline setup receipt

The first serial baseline run stopped before tests with an ambiguous dynamic
`accessibilityValue()` overload in the new native fixture. It is INVALID as a
product control. Only the fallback probe changed to the existing AppKit value
attribute; production algorithms remain the ignored-query baseline. The original
compiler receipt is retained privately as `board-before.log`. The corrected
fixture is used unchanged for subsequent baseline and treatment discrimination.

The corrected compile ran all six pure controls, producing their intended
query/admission/budget failures, then the mounted fixture trapped while bridging
`accessibilityChildrenInNavigationOrder` (the local crash frame identifies the
probe line). This native outcome is INVALID, not endpoint evidence. The fixture
now traverses normal AX children/contents, legacy children and native subviews
without that unsupported navigation-order bridge. Publication and opposite-text
predicates are unchanged; no production bytes changed. Both failed setup receipts
remain separate from the subsequent completed control run.

The final baseline fixture completed all eight tests: 30 intended assertions
failed, zero unexpected. Both mounted samples first published Alpha+Beta; the
Messages sample also verified exactly one initial read and mark-read and retained
its populated draft, then each rejected the missing Cmd+F endpoint/filter. Pure
controls rejected ignored queries, hidden-body selection, pre-filter caps and
unfiltered order/evidence expectations. The initial local-filter treatment is next,
with no document identity refresh; B9 is still independently unknown for each
native document.

## Native identity conviction

Initial local-filter treatment completed eight tests: all six pure controls PASS,
and exactly two intended native filtered-projection assertions RED (zero
unexpected). Messages and History each first published Alpha+Beta, consumed
public Cmd+F and entered Alpha; their native document still retained Beta at the
three-second opposite-text deadline. Draft/refocus/Escape and initial read/mark-read
checks otherwise passed. This separately convicts each selectable Text reuse;
Activity evidence was not substituted. Adopt both local identity candidates and
run independent one-document omissions against the unchanged final fixture.

## Final bounded verdicts

Both identity treatment documents pass the eight-test fixture. Independent
Messages-only omission and History-only omission each completed one test with
one intended filtered-native-projection failure, zero unexpected; each restoration
used the exact approved source bytes. Final affected Board/document/history/
routing/endpoint suites pass 40 tests, zero failures. Private receipts retain all
baseline/setup, initial-treatment, omission and restored runs.

| Criterion | Verdict | Evidence / limit |
| --- | --- | --- |
| B1 | PASS | Both mounted public Cmd+F controls, repeat refocus/query retention and Escape restoration. |
| B2 | PASS | Displayed owner/recipient/kind/stamp/fold tests; hidden identity/raw time/suffix and no-match opposites. |
| B3 | PASS | Earlier loaded hit survives filtering before layout budget; matching-only omission count/read styling. |
| B4 | PASS | Pure standard/strict/incognito/unknown and Excerpts/wire posture controls; exact original record/reply links. Native History sample is metadata preview only. |
| B5 | PASS | Original coverage gaps/report unchanged; local no-match is distinct from source absence. |
| B6 | PASS within sample | Messages exact initial fake-CLI read+mark-read remains unchanged across query/repeat/Escape and draft retained. Recipient/kind paths are unchanged by source review; physical pickers are not exercised. |
| B7 | PASS focused; full gate required | Completed old fixture RED30 and final affected GREEN40; normal complete Swift commit hook and immediate DRYRUN land bind final acceptance. |
| B8 | PASS | Optional three-second native predicates; compiler and navigation-order probe failures are retained as INVALID. |
| B9 | PASS after correction | Two independently witnessed initial-treatment native opposites, restored native projections and clear. |
| B10 | PASS within sample | Independent omission RED1 each; exact text/attribute/link child-only identity restored. No style-pixel, link-activation, VoiceOver or performance claim. |

No provider, private URL/body, installed-app or physical owner interaction was
used. Character/display bounds retain the pre-existing DisplaySlice limits,
not a new memory/UTF-8 guarantee. Broad Mission742 remains open for Links, Diff
and the final source-bound handbook refresh. Actual normal-hook/commit/land
receipts are posted to the scoped project board without amending merely to copy
those receipts back into this source ledger.
