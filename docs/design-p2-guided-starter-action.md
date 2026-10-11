# Private guided creation context and held action instrument

## Trigger, evidence, and scope

The Presentation 2 guided-creation sample could find the Documents starter but
could not select it. The isolated build 3505 sample advertised `AXUnknown` and
only `AXScrollToVisible`. One direct AXPress returned code 0, while both typed
Next readbacks remained disabled. The separate Cancel AXPress actually
dismissed the sheet. These are different outcomes; API acceptance is not a
selection receipt.

This partition owns only `GuidedNewDialog.swift`, the new
`GuidedPrivateCreationTests.swift`, and this design record. No installed app,
permission, provider, recorder, startup policy or layout changes belong to it.
Private completion copy describes only its restricted capabilities. The existing
native failure receipts remain valid historical negatives.

## Proposed mechanism

The starter Button is collapsed with `accessibilityElement(children: .ignore)`.
Apple documents that this creates a new accessibility element with no initial
properties. The current source restores descriptive properties but does not
restore a button trait or a default selection action. That is a source-backed
candidate mechanism, not proof that the installed sample consumed its request.

The original proposed repair was to keep the collapsed presentation and expose the legitimate selection
action on that element: a stable starter identifier, the button trait, and a
default accessibility action calling the same selection function as ordinary
Button activation. Do not remove the modifier, add mouse coordinates, or change
the test harness to accept a successful AX API return as selection. The hosted
instrument did not qualify, so that action/trait repair is held and unimplemented.

Official contracts:

- [Child behavior: ignore](https://developer.apple.com/documentation/swiftui/accessibilitychildbehavior/ignore).
- [Default accessibility action](https://developer.apple.com/documentation/swiftui/view/accessibilityaction(_:_:)).

## Criteria written before implementation or execution

| Criterion | Required observation | Broken-design result |
| --- | --- | --- |
| Production view is exercised | Mount real `GuidedNewView` with only fixture blueprints and an initially empty selection. | A copied control, preselected starter, or direct state assignment cannot qualify the test. |
| Instrument has a known failure | Before adding the explicit action, press the exact hosted Documents element and measure Next plus selection afterward. | If baseline already changes state, do not claim the absent action caused the saved native failure; stop and reassess. |
| Action is delivered | Invoke the exact production element's public in-process accessibility press and record its return separately. | A closure called directly by the test or matching label alone is not delivery. |
| State changes | Next changes from disabled to enabled; Documents reads `Selected`; the alternate starter reads `Not selected`. | An action return without those state observations fails. |
| Semantic contract is exposed | Documents has a stable identifier, button role, and advertised press action after the repair. | Unadvertised or role-less action is an incomplete accessibility repair. |
| Wrong target refuses | A wrong exact identifier matches zero elements, performs zero presses, and leaves Next disabled. | Substring matching, a fallback to the first card, or any state change fails. |
| Selection can change | Press an alternate exact card; its selected value changes and Documents becomes unselected, with Next still enabled. | A hard-coded Documents result or two selected cards fails. |
| Cleanup and scope | Close the test-owned offscreen window and discard fixture output; zero standalone client launches, provider calls, creations, or captures of desktop pixels. | A visible/focused owner window or live-app interaction invalidates this unit. |

The hosted test uses the existing project pattern: an `NSHostingView` in a
non-key, non-main window whose frame is constrained offscreen, with accessibility
enabled in the SwiftUI environment. It queries only objects reachable from that
host and uses public AppKit accessibility calls. It neither uses System Events
nor requires Accessibility or Screen Recording grants. Any optional image is
rendered from this host's own view hierarchy, never from a screen rectangle.

The shipping fixture's automatic first selection remains unchanged for existing
snapshots. The held diagnostic packet added an explicit no-auto-selection
option; that option is not needed by the shipping context tests and has been
removed from shipping source. The real gallery remains unselected as before.

## Gates and claims

The root-owned supported private entry additionally needs a creation-only
context. The exact API is `privateDemoParentDirectory: String? = nil` on the
existing initializer. Private mode uses plain State, never opens the normal
defaults reference or subscribes to it, never offers a directory picker, and
does not abbreviate paths through the home directory. It requires an existing,
absolute, canonical, physical parent and allows only workspace starters. The
caller still owns admission that this parent is its exact private root; this
view alone does not certify the rest of the app. Private completion offers
Done only; navigation methods independently refuse this context. Its completion
and flash state creation/registration with nothing started, and direct the
presenter back to Command Center to queue a plan. They must not promise the
Files or Chat actions that private mode deliberately does not offer.
The private gallery introduction names only its available workspace starters;
ordinary mode retains the original website/app starter wording.

Normal mode reads the original defaults key once, observes normal defaults
changes, and writes the same key after the normal directory picker returns.
Existing normal starter, parent fallback, completion, and snapshot defaults
remain unchanged. No normal preference is written by these tests.

The private client's status is a flat projects/runs payload. The ordinary
`refreshProjectsFromStatus` parser expects `sources.polaris`; using it after
private creation would misreport the immediate refresh. Private creation skips
that ordinary parser and relies on the caller's private-store readback when
Done dismisses the dialog. No native creation is claimed by this source guard.

The initial held diagnostic predates root's in-memory preference-store packet
and used a disposable unique test-only defaults suite, removed on exit. It was
not the runtime private creation context. After integration, shipping footer
tests use root's actual protocol-backed `PrivateDemoMemoryPreferences` and
disable ordinary manifest preference mirroring in the model. They do not create
a preferences suite or duplicate root's implementation. The private view itself
has no defaults reference or subscription.

Additional pre-execution criteria: a valid physical private parent admits all
three workspace starters and rejects coding/unknown/missing starters; missing,
file, relative, noncanonical and symlink parents refuse; invalid private
describe remains disabled without Change; private completion exposes no
Files, Chat, Command Center or Refresh action. Production validation consumes
this same context, not a test-only duplicate. No creation is attempted in the
hosted test.

The bounded action baseline did not qualify; its test source is held separately
from the shipping normal suite. Shipping tests exercise three private-context
controls and three actual exposed footer controls: a missing parent disables
Next, an existing owned physical parent enables Next through the same getter
with the same workspace/name fixture, and private completion offers enabled
Done as its only footer button. A constant-false Next instrument would fail
the positive parent control; neither result is a starter press/action claim.
No assertion interprets the missing scroll subtree as absence of its contents.
Own-host bitmap QA checks the private completion and missing-parent render.
The integrated private-entry packet then requires its focused checks and the
unchanged normal Swift commit gate, with automatic installation disabled. The
normal suite includes its supported offscreen snapshot child; no standalone
interactive client is authorized by this unit.

A private-context/footer pass establishes those bounded production behaviors
only. It does not certify starter selection, the installed build, native AX
sheet actions, real guided creation, or new main-app footage. Those need the
separate private startup contract and a bounded isolated sample.

## Actual verdict

The initial owned compile attempts exposed two test/unit mistakes before any
case ran: the extracted wizard needed `@ViewBuilder`, and a dynamic value getter
was ambiguous under this SDK. Both are corrected. These compile failures are
not evidence for the proposed starter-action mechanism.

The first compiled hosted batch ran five cases and exited 1 with 14 failures
(two unexpected); missing-parent and wrong-exact-token controls passed, but the
Documents element was never found and zero card presses were delivered. The
first field diagnostic also exited 1 with two missing-target assertions. Its
protocol-only getter dump incorrectly printed nil for SwiftUI nodes that
publish public Objective-C getters without protocol conformance.

The capped corrected diagnostic queried those public getters individually and
rendered the production host before exact lookup. It still exited 1: one case,
two missing-target assertions, zero exact Documents matches and zero presses.
The real header values and Cancel/Next labels are readable. The entire scroll
content remains absent from the bounded in-process children/contents/navigation
and native-subview traversal, while the own-view bitmap renders the type-step
text and two card shapes. This is an **instrument-inconclusive** result, not a
failed action receipt. Cache rendering did not cure the exposure limit.

| Criterion | Actual bounded verdict |
| --- | --- |
| Production view mounted | PASS: production header/footer and own-view bitmap. |
| Exact starter received press | NOT DELIVERED: zero matches and zero presses. |
| Baseline can discriminate action failure | INCONCLUSIVE: scroll content not exposed to this hosted traversal. |
| Proposed action mechanism | UNKNOWN: card action, traits and modifier remain unchanged. |
| Wrong exact token | PASS in first batch: zero matches/presses, Next remained disabled. This alone cannot qualify the missing positive target. |
| Own scope and closure | PASS: owned offscreen windows closed; all owned test sessions terminal; no named Swift process at closure. |

Private completion's own-view bitmap visibly contains the limited creation
copy. Its initial accessible-text assertion was affected by the same getter
mapping; a rerun remains necessary before claiming that hosted criterion.
No standalone client, live-app AX, project creation, provider call or recording
has run. The runtime private boundary and native starter state transition remain
unqualified. No trait/action repair is justified by this hosted instrument yet.

Private local evidence is retained at
`/private/tmp/p2-guided-action-ymzchsno`: `public-getter-preflight.json` pins the
unit bytes, `baseline-public-getter.log` contains the actual fields and terminal,
and `public-getter-terminal.json` grades the criteria and image hashes. The
scoped Commandem board received the same graded terminal and pending limits.
The exact paired source/diagnostic/design packet is **HELD** at
`/private/tmp/p2-guided-action-ymzchsno/held-action-instrument/PACKET.json`.
Its diagnostic test SHA-256 is
`145ff0d23ace70b22715aae55f0329bf19b57deccd512192a7877b0f6bfa0206`;
its paired production source SHA-256 is
`3ee16ab0cf690a3d4f29e06955421acc778cd48a01489d63cd253c64034cc510`.
It is not silently skipped, loosened, or committed as a qualified regression
test. The narrowed shipping context/footer controls still await their actual
integrated acceptance run. Starter action remains a separate OPEN task.
