# Design: gestures and custom taps

Mission 661 (`m-57de6f67`). Historical base design revised 2026-10-05.
Live opt-in desktop right-drag capture, native feedback, Input settings and
same-tab undo landed at `a49f0cf7` on 2026-10-10 after normal full gates.
[Owner-required completion](design-661-desktop-completion-requirements.md)
records the superseding desktop mappings, controls, failures and acceptance.
Mobile, extra-button/trackpad and physical calibration work remains open.

Commandem should offer optional gesture shortcuts on desktop and mobile.
The shared part is recognition and bindings; each app/platform keeps its own
input ownership, action identity and navigation. The owner's 2026-10-10 modular
request supersedes the original concepts-only boundary: the standalone
[GestureSupport package](../menubar/GestureSupport/README.md) now supplies a common
bounded engine, binding table and recording canvas. Commandem uses reject-on-
overflow; Pathem's pinned local copy retains first-four-prefix compatibility.
See [the causal migration record](design-661-shared-gestures.md) for source and
native controls, package pins and separately graded Pathem integration.
Historical Pathem audit findings below apply at the cited b9ef2e3e revision;
the new bounded tracker and shared recorder supersede those two old limitations.

## Trigger and evidence

The owner requested mouse gestures on desktop and mobile, with Pathem as
the reference. Claude's initial draft covered desktop strokes and extra
mouse buttons but omitted mobile behavior and overstated some Pathem
fallback and feedback guarantees. This revision retains the same Mission
and design path rather than create a competing feature.

Read-only audits used Commandem `75db399b` and Pathem `b9ef2e3e`.
Paths below are repo-relative at those revisions. They establish current
behavior, not runtime validation of the proposed feature.

### What Pathem actually does

Pathem captures right-button input in participating views. Empty-space
strokes navigate; item-started flicks act on files. Left-button drag stays
with native drag-and-drop. The useful separation is input collection,
UI-free recognition, command lookup, and non-interactive feedback.

- `Sources/PathemEngine/MouseGesture.swift:14`: dominant-axis recognition,
  an 18-point per-axis threshold, repeat collapse, and a four-direction
  prefix. This prefix limit does not bound collected points.
- `Sources/Pathem/MouseGestureTracker.swift:11`: window-coordinate point
  collection is unbounded until release. Commandem must bound storage and
  explicitly cancel interrupted captures.
- `Sources/Pathem/BrowserViewController+InputDispatch.swift:49,101`:
  navigation uses the existing command registry and loads `gestures.json`.
  Empty-space unbound or unavailable strokes reach the existing menu
  presenter when a menu is available.
- `Sources/Pathem/BrowserViewController.swift:159`: item flicks initialize
  the standard map without an override loader. The engine supports a map,
  but the app does not expose a complete editable path for this family.
- `Sources/Pathem/KeyTableView.swift:63` and
  `Sources/Pathem/IconCollectionController.swift:51`: a sufficiently long
  item flick returns after a void callback even if disabled or unbound.
  Native fallback is therefore not universal.
- `Sources/Pathem/DragTrailOverlay.swift:45`: feedback does not hit-test.
  `BrowserViewController+InputDispatch.swift:60,72` gates the trail with
  the item-flick preference and supplies action hints only for item flicks.
- `Sources/Pathem/SettingsWindowController.swift:1363`: recording can
  replace another binding automatically. Commandem will disclose a
  conflict before replacement, rather than silently evict the prior owner.

Pathem's six engine tests do not prove app-level override loading, native
fallback, or cancellation. Its middle-click setting is a folder-new-tab
toggle, not a general tap-binding system. No mobile implementation was
established by this audit.

### Commandem's available seams

The desktop [keyboard registry](../menubar/Sources/CommandemMenuBar/KeyBindings.swift)
has two existing identities: `KBAction` for selection/palette/notifications
and `KBCommandAction` for window commands and detail tabs. Both are in the
macOS executable, not a shared mobile command catalog. `KBCommandPrefs`
already distinguishes a missing override from an explicitly cleared binding;
the older required-default `KeyBindingsPrefs` does not. Preserve their
existing preference keys and semantics when adding gesture adapters.

[CommandemWindow.swift](../menubar/Sources/CommandemMenuBar/CommandemWindow.swift)
currently sends command strings through `pendingWindowCommand`. Its tab
cycling and `tab:` handling target the selected project's primary view
state, while secondary panes have separate state. Sending the same bare
string from a gesture in a secondary pane would not prove correct targeting.

The existing Keyboard settings destination and native transcript/editor/menu
views remain desktop integration points. The two transcript renderer paths
both need eligibility checks, not a wrapper around just one representable.
See `AppKitTranscript.swift:438`, `CommandemChatPane.swift:814`, and
`ChatTranscriptViews.swift:1562` in `menubar/Sources/CommandemMenuBar/`.

Mobile currently offers Status, Chat, Fleet, Roadmap, and Approvals root
destinations in [CommandemApp.swift](../ios/Sources/CommandemApp.swift),
not desktop detail tabs. [ChatView.swift](../ios/Sources/ChatView.swift)
owns a NavigationStack, selectable transcript, horizontal code scrolling,
and a multiline composer. Local settings live in
[StatusView.swift](../ios/Sources/StatusView.swift). Gestures must not create
a second dispatch or business-policy system.

## Original experience and defaults proposals

The desktop mappings below are historical proposals, superseded by the owner's
2026-10-10 requirements: left/right switch chat/file tabs, up/down switch
projects, down-right requests Close tab, and up-left invokes Undo close tab.
The current capture surface is the visible pane-chrome strip, with explicit
opt-in under Settings > Input > Mouse gestures. Mobile rows remain proposals.
See the completion record for the accepted runtime rather than applying the
original detail-tab/palette proposal as a current desktop preset.

All custom gesture families start off. Enabling a family offers the Standard
bindings below, a practice area, and per-binding editing. Ordinary scrolling,
selection, menus, zoom, and system gestures stay available without setup.
These mappings are proposals, not measured optimal defaults.

| Input | Desktop proposal after opt-in | Mobile proposal after opt-in |
| --- | --- | --- |
| Left / right stroke | Previous / next detail tab in the originating pane | Open Status / Chat root destination from the shortcut pad |
| Up / down stroke | Command palette / Notifications | Open Fleet / Roadmap root destination from the shortcut pad |
| Extra mouse button | Middle, back, and forward buttons can bind an eligible action | iPad pointer buttons only if the app receives and validates those events |
| Custom tap | Extra-button click; primary single/double-click behavior unchanged | Optional single, double, or long press inside an explicit shortcut pad |
| Trackpad / ordinary touch | Preserve native scroll, pinch, and system swipes | Preserve scrolling, selection, long-press menus, and system edge navigation |

Tab cycling means detail sections, not conversation history or browser-style
Back. Multiple chat tabs belong to their own Mission; gestures do not create
that feature implicitly. Unsupported mobile actions appear disabled with a
reason, never as a successful no-op or an automatic desktop remote action.
The mobile preset names its actual root destinations; it does not pretend
that desktop Notifications or project-section cycling exists on the phone.

On desktop, use right-button hold, draw, release in explicitly participating
pane chrome or verified empty transcript padding. Show the resolved action
before release. Do not attach an app-wide interceptor over every child view.

On mobile, an accessible **Shortcuts** button opens a small panel containing
ordinary action buttons and an optional draw area. Custom strokes and taps
belong to that area, not the scrolling transcript or screen edges. A visible
close control is always available. Do not reserve multifinger gestures that
assistive technology uses. iPad touch and pointer are separate capabilities.

## Shared contract and dispatch

Proposed `GestureContract` is a small Foundation-only Swift target, exported
to macOS and iOS using the existing shared-contract package pattern. It
contains value types and pure decisions, not platform views, model calls,
CLI spawning, business policy, or a second action implementation.

The contract contains:

- `GestureInput`: family, canonical directions or button/tap identity,
  platform, and eligible surface. Normalize platform coordinates to one
  y-up convention before recognition.
- `ActionRef`: existing action family plus stable existing ID. An explicit
  adapter resolves `KBAction` and `KBCommandAction`; do not invent parallel
  gesture-only names for their commands. Mobile advertises the subset it
  can perform through its existing UI, including its own root-destination
  identities. Cross-platform equivalents must be explicit mappings, never
  inferred from matching display titles.
- `GestureBinding`: input, action reference, supported scope, and explicit
  disabled state. An action may have several inputs; one input in the same
  effective scope cannot own two actions. Initial scopes are disjoint named
  surfaces, with no wildcard, project, or profile precedence. Expand a
  multisurface preset into per-surface keys before checking conflicts; edits
  and imports cannot leave two owners for the same family/input/surface key.
- `InvocationContext`: originating window/view instance, pane ID, stable
  project identity where required by the action, session identity where
  relevant, and local context and binding revisions. Project/session are
  optional for root/global actions. This is not a grant or proof of human
  authorization.
- `GestureOutcome`: performed, unbound, unavailable, rejected, cancelled,
  or native fallback, with a reason suitable for visible feedback.

The lifecycle is:

```text
Eligible origin + frozen context
  -> bounded capture -> preview binding -> release
  -> revalidate context, binding and action availability
  -> existing pane-aware action handler OR explicit fallback/cancellation
```

Native adapters decide eligibility before taking ownership. UI-only action
handlers may be refactored into a shared local invocation seam so keyboard,
palette, and gestures use the same implementation. The first implementation
must support the originating secondary pane, not forward gestures through
the primary-only string path. No chat restart or transcript content/protocol
changes are needed; participating native views may need capture adapters.

Release fails closed if the originating pane disappeared, its project or
session changed, the window deactivated, or bindings changed mid-capture.
Global presenters use the originating window. Project-scoped navigation with
no project reports unavailable rather than selecting a different project;
root/global navigation does not require a project. Mobile root shortcuts use
the same native destination-selection handler. Leaving `ChatSessionView`
currently invokes `stopStreaming(preservePartial: false)`
(`ios/Sources/ChatView.swift:366`); verify and document this existing
disappearance behavior rather than promise side-effect-free navigation or
invent a gesture-specific chat lifecycle.

The initial eligible set is navigation and presenters: detail-section
selection, pane/sidebar visibility, palette, Notifications, and existing
read-only workspaces. Use an explicit allowlist. A discovered palette entry,
plugin command, or imported arbitrary string does not automatically qualify.
Gestures cannot send prompts, start runs, approve tools, clear notifications,
delete items, switch accounts, or grant permissions. Future mutating bindings
require a separately reviewed extension and their normal confirmation path.

## Input ownership and cancellation

Text, links, attachments, controls, editors, terminals, web views, scrollbars,
split dividers, image zoom/pan, and Matrix canvas manipulation remain owned
by their current input handlers. A view without an explicit participating
adapter remains untouched. Primary clicks and left drag never enter the
desktop recognizer.

Apple documents that `NSGestureRecognizer` cannot hand event tracking to
non-recognizer mechanisms such as pop-up menus. Therefore, desktop capture
uses a view-owned secondary-button state machine with an explicit menu
presenter, rather than assume a late `super.rightMouseDown` or event replay
restores a native menu. See [AppKit's recognizer contract](https://developer.apple.com/documentation/appkit/nsgesturerecognizer).

An ineligible origin follows its native handler immediately. An eligible
origin must have a defined right-click/menu policy before taking ownership:
an ordinary click opens the same contextual menu once on release; an empty,
unbound, or unavailable stroke uses that fallback, or shows an unavailable
hint where the surface has no menu. The opt-in release timing is an explicit
usability trade-off to test. Never dispatch an action and also open a menu.
Cancellation on context loss clears feedback without opening a stale menu.
Malformed or overlong strokes report rejected and show a reason, without an
action or menu. All cancellations, including timeout and lost release,
suppress both actions and menus until the original sequence ends. They are
not reinterpreted as ordinary clicks when a late mouse-up arrives.

Trackpad support does not translate `scrollWheel` deltas into commands.
Optional discrete swipe support may follow only after native navigation and
device-delivery probes pass on its opt-in surface. Unsupported devices show
that state; they are not advertised as equivalent to a mouse.

Mobile recognizers reject touches outside the shortcut area before claiming
them. System edge navigation and native scrolling win arbitration. Single
and double/triple tap bindings cannot coexist on the same shortcut area if
that would delay an ordinary single tap. Triple tap and pressure gestures
are outside the first release. Long press outside the pad remains native.

Inside the pad, **Draw** and **Tap** are exclusive modes; Draw is the
default after opting in. Draw mode never dispatches a stationary tap. Tap
mode selects exactly one of single tap, double tap, or long press. Movement
beyond the tap slop cancels the tap/hold rather than converting it to a
stroke. A hold previews at its threshold and acts only on release. Double
tap waits for the second release; a lone first tap times out without an
action. Initial hypotheses are 10-point touch slop, a 0.35-second double-tap
interval and a 0.5-second hold threshold, adjustable in practice/settings
after device testing. A second concurrent touch, outside-pad release or
accessibility arbitration cancels capture. Each pointer/touch sequence can
produce at most one action, including when platform callbacks repeat.

Escape, window deactivation, app backgrounding, view removal, unexpected
button/touch cancellation, capture timeout, and context revision changes
all end capture without an action. The recorder uses the same recognition
contract but can never dispatch an action.

## Recognition, feedback, and performance

Use deterministic directional recognition, not an AI classifier or GNN.
Initial tunable hypotheses are an 18-point desktop segment threshold,
repeat collapse, at most four accepted direction segments after repeat
collapse (three transitions), a 256-point visual ring, and a ten-second
capture ceiling. A fifth accepted segment after repeat collapse rejects the
whole capture instead of treating its four-segment prefix as a different
valid command. Define
dead-zone/diagonal behavior and test it before selecting final thresholds.
Mobile thresholds need touch-device calibration; do not copy desktop values
without evidence. Compare points in logical units, not display pixels.

Limit native overlay redraws to at most once per display frame. Do not
publish every pointer sample through the SwiftUI transcript/window tree,
rebuild transcript documents, query a provider, or poll the CLI while
tracking. Recognition processes samples incrementally with a fixed-size
anchor/direction state; do not collect an unbounded path to reduce on release.
The visual ring evicts old samples independently of recognition, so high-rate
pointer input cannot turn buffer truncation into a different valid action.
After the duration or segment limit, retain a cancelled/rejected state until
release, not a partial binding. Test high-polling mice as well as coalesced
touch delivery, and distinguish visual eviction from semantic cancellation.

Feedback shows directions, resolved action title, scope, and the current
keyboard equivalent on desktop. Unknown or disabled actions say why they
will not run. Trail drawing never hit-tests and is independent of binding
enablement. Respect Reduce Motion with a static hint/no fading trail;
high-contrast appearance uses text and shapes rather than color alone.

Every gesture action also has a visible control or menu and an accessible
label. Test VoiceOver, keyboard access, Switch Control, and enlarged text;
provide 44-point mobile shortcut controls. Apple recommends simple gestures,
equivalent onscreen actions, and preserving familiar system interactions.
See [Apple accessibility guidance](https://developer.apple.com/design/human-interface-guidelines/accessibility).

## Settings and persistence

Keep the existing stable `keyboard` settings destination; broaden its display
title to **Input** and add Keyboard / Gestures sections and search aliases.
Old Keyboard deep links still work. Mobile exposes the same binding editor
under its local Input settings, not a desktop-only configuration page.

Provide independent family toggles, Standard / Custom / Disabled presets,
allowed surfaces, sensitivity, feedback, an input tester, draw-to-record,
and per-binding reset. Settings show each input's action and supported
platforms. Recording offers Save, Replace existing binding, or Cancel when
an input is occupied; importing reports the same conflict before activation.

Use one versioned defaults-plus-overrides contract for every family.
Missing means inherit; an explicit disabled marker suppresses a default.
Persist a complete validated snapshot atomically. Validate action references,
canonical strokes, budgets, duplicate ownership, scope, and platform support.
Known bindings unsupported on the current platform are retained but inactive
with a visible reason; they are not corruption and must not trigger a remote
fallback. Unknown future entries are also inert for round-trip compatibility.
Neither category can be activated by import. A corrupt
document is preserved for recovery and leaves custom capture disabled with
a visible diagnostic. It must not unexpectedly re-enable Standard bindings.

Initial preferences are local to the device/user, separate from agent account
credentials. Profiles/Loadouts may later reference a named input preset;
switching one must never silently enable capture or grant a new capability.
Project manifests, remote sync, imported documents, and Saved Views do not
activate gestures automatically. This is not a scheduled mode or security
profile feature.

Raw pointer paths, coordinates, text under the pointer, and project/session
names are never added to analytics or sent to a model. Optional local
diagnostics retain only bounded counts/outcome reasons. Practice state is
ephemeral. Invocation context is transient: window/pane instance IDs and
project/session identity are not persisted in bindings, exports or gesture
diagnostics. Diagnostics use fixed reason enums, not interpolated context
strings. Configuration export includes bindings/settings only.

### Bounded read-only binding document codec

The next Task 3 foundation slice reads and inspects an immutable document;
it does not install a configuration. The existing `GestureBinding` Codable
shape is not the persisted schema: synthesized struct decoding drops future
fields, and synthesized enum decoding refuses future cases. A reader that
keeps only the recognized prefix could lose a future guard or an inactive
override. Preserve the entire original document for exact re-export instead.

Version 1 has required `schema_version: 1`, `defaults`, and `overrides` fields.
Both layers are arrays. Each entry requires `input`, `action`, and Boolean
`disabled`; omission from overrides means inherit, while `disabled: true`
is an explicit suppression marker. Input requires `platform`, `surface`, and
`pattern`. Pattern requires `family` and `value`: `directionalStroke` uses an
array of canonical direction strings, `extraButton` a button string,
`customTap` a tap string, and `discreteSwipe` a direction string. Action
requires `family` and a nonempty stable `id`. Vocabulary comes from the
existing shared types; an ID remains unresolved metadata, not an allowlist
decision. Its defined fields contain no capture-enabled setting, invocation
context, coordinates, paths, or project/session identity. Opaque imported
bytes are retained as supplied; exact re-export is not content sanitization,
and the codec never adds transient context to them.

The codec returns inspection entries, never active binding arrays or a
resolver. An unfamiliar enum token within a known family's expected
scalar/array shape, or an unfamiliar field, makes that entry inert. An unknown
pattern family requires a present `value` but keeps its bounded JSON shape
opaque; this version cannot validate a future family's value vocabulary.
Recognizable input keys in
inert entries still reserve their layer's ownership; duplicate recognized
keys within either layer are refused, while one key across both layers is
allowed. No runtime projection is provided, so unknown overrides cannot be
silently filtered into a default-resurrecting resolver. Known cross-platform
bindings remain inspectable metadata without inferring local support.

Malformed known fields refuse the whole document even when an unknown
sibling field is present: missing fields, wrong types, invalid stroke bounds
or adjacent repeats, and invalid action IDs are not future compatibility.
An unknown root field makes the whole version-1 document inert and withholds
its entries, after validating its required known payload. A positive future
schema version is inspected only as a versioned inert document; version-1
payload requirements are not imposed. Neither result is downgraded or
rewritten. The decoder's ordinary JSON object-member semantics apply; this
slice does not add a lexical duplicate-member audit.

Explicit format budgets are at most 1 MiB of source bytes, 256 total entries
across both version-1 layers, 256 UTF-8 bytes per nonempty action ID (no control
characters or whitespace-only IDs), and 32 key/index path components in the
JSON structural preflight. These are conservative format hypotheses, not
ergonomic defaults or performance evidence. The preflight traverses unknown
values without converting scalar numbers; exact original bytes preserve
large numeric lexemes, whitespace, key order and Unicode escape spelling.
Errors use fixed enums without imported content. Decoder failure leaves the
caller-owned bytes available for recovery; this codec has no filesystem API.

Local Foundation witnesses confirmed both original decoding mechanisms:
an extra guard field disappears from the synthesized binding value, and a
future action-family token is refused. Prototype review also reproduced a
post-decode alias defect: changing an external `Data(bytesNoCopy:)` buffer
changed the supposedly immutable re-export. The actual codec regression
failed one snapshot assertion before the correction; the document now owns
a copied byte buffer, and all 70 standalone Foundation controls pass. This
does not promise safety for concurrent external-memory mutation during
parsing. Native package and normal commit gates still precede acceptance.

Acceptance requires all four families and both layers, disabled and inherited
metadata, same-layer known/inert conflicts, unknown fields and discriminators,
future schemas, malformed-known-plus-unknown controls, cross-platform exact
re-export, immutable input-data snapshots, and passing/failing byte, entry,
ID and nesting boundaries. Public mobile tests must consume the same module.
These controls prove inspection and byte fidelity only. Atomic persistence,
recovery UI, mutable editing/export, activation, capability checks, revision
allocation, native capture/dispatch and device input remain later slices;
original Task 3 remains open.

### Explicit local-file import inspection and reload

The accepted codec consumes memory bytes, so it does not prove real-file
inspection or reload. The next bounded foundation exposes a shared reader
for a caller-selected local import document. It reads afresh on every call
and returns `missing`, a codec document, or a fixed invalid-codec reason.
It never synthesizes defaults, stores activation, or caches the last value.
An earlier successful document keeps its owned bytes after later file edits.

Accept only local file URLs (empty or localhost host, without credentials or
a port), with no query, fragment or NUL path. Foundation may leave encoded
NULs as `%00` in its displayed path, so inspect the original encoded path;
the literal filename text `%00` encodes as `%2500` and remains valid.
Open nonblocking with close-on-exec and no-follow on the final path component,
then require a regular file on that same opened descriptor. This avoids a
separate attribute-check/open race and hanging on a FIFO. Ancestor symlinks
and filesystem authorization remain the caller's
responsibility; this is not a path sandbox. Read at most the codec's 1 MiB
budget plus one detection byte, including short reads; EOF at the boundary
is valid and the extra byte yields `documentTooLarge`. Fixed errors cover
invalid URL, nonregular input and I/O failure without embedding paths or
imported content. Missing input, invalid data and I/O failure stay distinct.

This reader owns no application state path. Corrupt caller-selected imports
remain in place for recovery, alongside their original bytes, permissions
and modification time. Future and unknown documents retain the codec's
inert metadata and exact re-export. Moving a foreign import into quarantine
would mutate the inspection source. The canonical owned-state quarantine
and self-healing policy applies when a later runtime store owns its state
file; that store must also preserve the gesture-specific disabled outcome.
This slice adds no directory creation, write, rename, empty-state fallback,
atomic save, automatic watch, or runtime configuration installation.

Acceptance uses real temporary files and directory canaries: all families,
explicit disable and inert metadata; reload after an external edit with the
prior snapshot unchanged; corrupt/future data and metadata preservation;
missing parents, URL and regular-file refusals; permission failure; exact
size boundaries; and nonblocking FIFO/final-symlink refusal. A copied unsafe
reader that conflates invalid data with missing must fail the corruption
control. Public mobile tests consume the same module. These controls prove
bounded file inspection only, not an atomic snapshot against concurrent
in-place writers, recovery UI, persistence writes, activation, eligibility,
revision ownership, native input or device support. Original Task 3 stays open.

### Known-schema authoring and explicit override edits

Inspection and real-file reload do not author a configuration. The existing
typed binding Codable representation differs from the flat version-1 schema,
and inspection entries do not expose opaque entry values for reconstruction.
Add a shared, pure `GestureConfigurationEditor` that creates a document from
caller-supplied typed defaults/overrides and returns new immutable documents
for explicit insert, replacement, disable and per-input reset operations.
This supplies format authoring, not a runtime configuration installation.

Insert requires the exact platform/surface/pattern key to be absent from both
layers. Replacement requires an occupied key and changes or appends only its
override; disabled bindings still occupy their key. Disable copies the winning
override/default action into an explicit disabled override and refuses an
unbound key rather than inventing an action. Reset removes only that exact
override, preserving defaults and unrelated entries. An absent override is a
byte-identical no-op after the same editability checks. Preserve layer order;
all success/failure paths leave the supplied document unchanged.

Editing requires the current schema, no unknown root fields and only binding
entries in both layers. Refuse all operations if any entry is inert, including
unrelated-key edits and absent-key resets. Filtering known entries would erase
future guards or remove an inert override that reserves an input. The codec's
ordinary duplicate-member semantics can also hide an earlier object/value.
Before editing, independently check the original JSON for unique decoded member
names in every object, including escaped aliases. A string-aware member scan
must ignore braces/colons in values and enforce the existing byte/depth budget;
it does not parse or normalize opaque numeric values. This stricter editing
preflight leaves the existing inspection codec and its exact re-export intact.

Encode the explicit flat version-1 schema, including both arrays and every
disabled marker. Preflight the combined entry count and action-ID byte budget,
then validate generated bytes through the unchanged codec. Same-layer duplicate
ownership refuses; a matching key across layers remains valid. Edited output
may normalize whitespace, key order and escape spelling. Original source bytes
remain available unchanged; arbitrary imported JSON is not rewritten losslessly.
Known cross-platform bindings and unresolved IDs remain metadata, with no
registry/platform eligibility inferred and no default or capture enablement.

Acceptance includes independent all-family wire-shape checks; insert/replace
occupancy; disable/default suppression and reset/caller eligibility; immutable
success/refusal snapshots; future/root/inert refusal; hidden duplicate-member
guards in both orders and escaped-key aliases; string-value positives; duplicate
ownership, combined 256/257 entries and UTF-8 ID boundaries. Public mobile tests
create/export/decode, author temporary fixture files explicitly, and reload them
through the existing reader. Those fixture writes are not a production writer.
Copied inert-dropping and disable-as-reset implementations must fail their
respective controls. Native/package gates still precede source acceptance.

This slice has no application state path, writes, owned-state quarantine,
atomic save/CAS, activation or revision allocation, runtime registry checks,
settings/capture/dispatch integration or device certification. Original Task 3
and the Mission remain open; owned-state persistence remains a later slice.

### Explicit owned-directory binding persistence

The codec, foreign-file reader and immutable editor do not save owned state.
Add a shared `GestureConfigurationStore` for an explicit existing directory
owned by the caller. It chooses no installed application path and has no
runtime consumer. Keep `bindings.json` in the existing flat version-1 format;
do not add a revision field that the codec would treat as an unknown root.
Reuse the editor's strict whole-original editability audit through a narrow
internal seam, rather than reconstructing opaque entries or copying its parser.

Load returns an immutable snapshot with an opaque expected revision and a
distinct `missing`, inspected `document`, or `recoveryRequired` state. Never
synthesize defaults or a capture-enabled result. The revision binds the caller
path and opened directory identity, exact current bytes, and recovery-directory
presence. It is a content expectation, not a monotonic binding revision or an
ABA detector. Missing-to-created, present-to-deleted and exact-byte changes must
refuse a stale save even when size and modification time are unchanged.

Retain a private `0600` sidecar lock; never unlink or replace it. A nonblocking
exclusive lock covers load, expected-state checks, quarantine and replacement.
Save validates both replacement and current documents before reconstruction or
commit. Future schemas, unknown root fields, inert entries and ambiguous raw
members remain inspectable and byte exact, but refuse writes and are never
classified as corruption. Write a uniquely created same-directory `0600`
temporary file, handle partial writes and interruption, sync it, re-read the
expectation immediately before rename, then sync the directory. Rename is the
commit point. A distinct post-commit durability error must not promise that old
bytes remain installed. Attempt temporary cleanup on pre-commit failure; revoked
directory authorization can also prevent cleanup and must not become success.

Actual codec-invalid owned state is quarantined before returning empty recovery
metadata. Preserve it in a uniquely reserved artifact inside the private
`bindings.json.corrupt` directory; never replace a prior recovery artifact.
That retained directory also supplies a durable recovery indication without a
new parsed marker format. Quarantine followed by ordinary missing on a fresh
load would lose the diagnostic and permit a later caller to restore Standard.
If the main file is absent and the recovery directory exists, every fresh load
returns `recoveryRequired`. An explicit successful save supplies a document
while retaining all artifacts. Deleting that document later reveals recovery
again. Quarantine failure throws without seeding replacement state; a failure
after its rename has a separate durability verdict. No recovered state can be
treated as an eligible configuration by this API.
The same quarantine policy applies to owned decoding reads during save. A save
that newly discovers corruption stops with a conflict after preserving it;
it cannot turn a missing-to-corrupt-to-quarantined transition into a successful
old expectation. Callers should inspect a fresh recovery snapshot before
choosing a subsequent explicit repair save. Revisions record current content
and recovery presence; an older matching recovery expectation is not invalidated
by quarantine history. Valid mismatched documents remain untouched at their
original path.

Accept only a local file directory URL with the import reader's authority,
query, fragment and encoded-NUL restrictions. Open the directory without
following its final symlink, and perform state/lock/temporary/recovery operations
relative to that descriptor. Refuse final symlinks and nonregular state or lock
files; recovery must be a directory. Existing ancestors and filesystem
authorization remain the caller's responsibility. This is no path sandbox.
Cooperating writers must use the retained lock protocol. An external writer
ignoring it can race the final check, so this is no general filesystem CAS.

Acceptance uses actual private directories: all-family production save and
fresh reload, private permissions, disable/reset and explicit caller eligibility,
unchanged originals and canaries, stale same-size/same-time and presence changes,
wrong-store expectations, an open-old-inode atomic replacement witness, a
deterministic pre-commit recheck, independent-store lock contention, corrupt and
oversized quarantine with repeated recovery, prior artifacts, quarantine/write
failure, and URL/nonregular/budget refusals. Public mobile controls use the same
production API. Copied stale-overwrite, recovery-as-missing and protected-guard
bypass variants must fail their named controls. Ordered syncs are source-backed;
these tests do not certify interruption at every syscall or power-loss recovery.

This slice supplies owned-file persistence and recovery metadata only. Installed
state paths, application reload/recovery UI, runtime activation and eligibility,
recognition revision allocation, capture/dispatch integration and device storage
or data-protection certification remain pending. Original Task 3 and the Mission
stay open; no corruption outcome may silently enable Standard or custom capture.

### Bounded pure selected-tap sequence recognition

Before this slice, typed tap identities could survive configuration inspection,
editing, binding resolution and owned-file persistence, but shared executable
recognition covered only directional strokes. This slice adds the missing pure
tap sequence decision. It neither claims native touch delivery nor chooses pad
ownership, enables configuration, resolves actions, or dispatches them.

One recognizer freezes one selected `GestureTap`, its first-down sample,
platform/surface and `InvocationContext`. Its caller supplies finite positive
movement slop, double-tap interval, hold threshold and maximum duration; the
maximum duration cannot exceed the existing ten-second capture ceiling. These
are explicit logical-unit/second parameters, with no calibrated defaults. The
recognizer stores only constant-size phase, timestamps and the original point;
it owns no timer, event queue, view, mutable configuration, or action handler.

All coordinate-bearing events measure Euclidean distance from the original
first down, including the second down and release. Distance equal to slop is
allowed; distance greater than slop permanently cancels with `tapSlopExceeded`
and never becomes a stroke. Every active move, down, release and caller-delivered
clock advance revalidates the frozen context. Nonfinite coordinates, nonfinite
or negative timestamps, and backwards time reject the sequence. At elapsed time
equal to or greater than maximum duration, timeout wins over recognition.

The selected modes remain independent:

- Single tap recognizes only on its first release before the whole-sequence
  maximum duration. Passing the separate hold threshold does not change it
  into a hold or silently shorten its allowed duration.
- Double tap's first release produces no candidate. A second down must arrive
  strictly before the double-tap interval measured from that first release;
  equality expires the sequence. Both contacts remain within the original
  slop. Only the second release can recognize, before the whole-sequence
  maximum duration. The interval admits the second down; it does not impose a
  separate second-contact release deadline. Repeated first-release callbacks
  do not restart the interval or stand in for a second down.
- Long press exposes a read-only preview when a delivered event or clock
  advance reaches the hold threshold inclusively, while capture remains valid.
  It recognizes only on a release at or after that threshold and before the
  whole-sequence maximum duration; an earlier release returns empty. A hold
  threshold at or beyond maximum duration cannot recognize, because timeout
  has priority. No mode substitutes for another.

The public state and phase explain pending capture without producing an action.
Event methods return the existing `GestureRelease` only for a terminal result;
successful candidates remain release-only. A clock advance can deliver an
expired double tap's cancellation without requiring a later up. The first
terminal cause persists, is emitted at most once, and later callbacks cannot
restart the sequence. A repeated release while waiting for a second down still
checks context, input validity, movement and expiry, but otherwise does nothing.
An additional down while a contact is already held cancels as additional touch.
Explicit external cancellation uses the existing context/platform reasons.

Acceptance uses the production pure state machine: slop equality and radial
crossing in all quadrants; original-origin second contact; strict double-down
boundary under both clock/down callback orders; repeated releases; selected
single/double holds beyond the unrelated hold threshold; inclusive hold
preview, early release and release-only candidates; whole-sequence ceiling;
every context field and nil origin on every active event; invalid numbers and
backwards time; persistent rejection/cancellation and exactly-once delivery;
and long high-rate streams without growing storage. Negative variants must
fail named boundary/origin/exact-once controls. Public-module mobile fixtures
exercise the same decisions, without asserting device arbitration, defaults,
UI feedback, capture activation or dispatch. Mobile adapter/settings work and
the overall Mission remain open.

The 2026-10-06 logical verification ran 143 XCTest methods in a byte-identical
private shared-module copy (137 pure controls plus six public mobile controls),
without skips or failures. Three compiled single-cause variants then failed the
named production-API assertions: recognizing from the hold clock (two methods),
recognizing double tap on the first release (two methods), and omitting the
original-origin slop guard (three methods). The same selected methods passed
against the unchanged production bytes, and the full 143-method copy passed
again. Actual `make ios-test` also passed all 121 Mac-host logic methods, including
the six new mobile tap cases. These results certify the delivered-event state
contract; they do not certify simulator/device touch delivery, automatic timeout
scheduling, gesture arbitration, UI activation or action dispatch. The normal
full menubar/snapshot commit gate remains mandatory before source acceptance.

The five-file source was accepted as `e7ae7862bb354e478da9c32f96dc47aaf73bba4a` after the
normal enforced secret, workbench and full menubar/snapshot commit gates passed
(392.147 seconds for the complete commit). Immediate workbench land passed in
7.638 seconds. Installer hooks were explicitly dry-run; this is source
acceptance, without an installed-runtime claim. Only the new bounded selected-tap
Task 15 closes; original binding/application, mobile adapter and interaction
acceptance tasks remain open.

### Bounded pure directional drag-sequence guards

The existing directional recognizer already owns the stroke geometry. Its
`append(_:)` accepts a sample without a current context, and it has no
clock-only delivery method. Consequently, an adapter which checks context
only at release cannot remember an intervening context loss followed by a
restored context; capture timeout also cannot be delivered without a sample
or release. This bounded slice supplies those sequence guards as a Foundation
composition wrapper. It does not add a gesture family, replace the geometry,
or close native capture and runtime activation work.

`GestureDragSequenceRecognizer` freezes the existing recognition configuration,
origin, platform, surface and invocation context. It delegates every valid
coordinate sample to `DirectionalGestureRecognizer`: the square threshold,
dominant-axis decision, horizontal diagonal tie, accepted-anchor updates,
repeat collapse, four-segment limit and bounded visual ring remain unchanged.
The wrapper is selected Draw recognition and returns only the existing
`.stroke` input or `.empty`; it never substitutes a tap, hold or discrete swipe.
The caller chooses Draw versus Tap before construction and still owns native
eligibility, input arbitration and action resolution.

Every active move, release and caller-delivered clock advance requires the
current context. Context loss takes priority over invalid delivered input,
and permanently cancels capture even if the old context later returns.
Otherwise nonfinite coordinates, nonfinite or negative time, and backwards
time reject capture. Invalid origin coordinates or time remain the first
rejection and cannot be replaced by a later cancellation. The first terminal
result is returned immediately once; cancelled/rejected public state retains
that cause. All terminal paths drop the inner recognizer, clearing directions
and visual feedback. Later events cannot resurrect the sequence.

Clock advances establish the same monotonic time floor as coordinate events.
They never fabricate or append a point, move the geometry anchor, or change
visual-ring contents. Delivered elapsed time equal to or greater than the
configured maximum cancels with timeout, including when no up arrives. The
existing finite positive maximum and ten-second ceiling apply. No timer or
automatic clock scheduling is owned here. Only a valid release before the
ceiling can return a recognized stroke or empty result; moves and clocks can
return cancellation/rejection but never a recognized candidate.

Acceptance compares the wrapper with the unchanged production geometry for
threshold boundaries, corners/ties, collapsed repeats, dense delivery, visual
eviction and segment overflow. Independent controls deliver a changed context
then restore it before release, expire a lost-up sequence through a clock,
assert clock-inert directions/ring contents, and deliver an event below a
previous clock's time floor. Every context field, nil origin, invalid numbers,
first-cause retention, release-only recognition and exactly-once terminal
delivery are covered. Public-module mobile controls use logical iOS/iPadOS
shortcut-pad fixtures and explicit caller eligibility. Compiled omission
variants must fail their named context/clock/monotonic or release controls,
followed by unchanged-source GREEN controls before an evidence claim.

This is a shared prerequisite for the original desktop routing, mobile adapter
and interaction tasks. Those tasks, original binding/application Task 3, and
the Mission remain open. It supplies no installed capture, native mouse/touch
delivery, input-mode UI, menu fallback, timer scheduling, device calibration,
platform accessibility arbitration or action dispatch.

Accepted source `7c155369fc995c3d363f18c00600e5360db1deaf` contains the wrapper
(`bf9cd0a1`), eighteen pure test methods (`686f3265`), six public mobile methods
(`978c72c4`) and this linked design (`c14d33b8` at source acceptance). Exact copied
inputs passed 199 Foundation/public-mobile methods with zero failures or skips
before and after the controls (16.923 and 14.068 seconds). Three compiled private
omissions delivered genuine assertion failures: context checking, 36 assertions
in two cases; clock validation, seven in one; clock watermark, fourteen in one.
The same unchanged-source selections passed after each omission. All copied and
repository hashes matched and all owned process groups closed; final receipt
`fb742791` retains the complete chain.

Actual `make ios-test` passed 127 methods with zero failures or skips in 15.671
seconds. This is Mac-host public logic, without device input certification. The
normal enforced secret, workbench and full menubar/snapshot commit hooks passed
in 380.686 seconds; successful hooks suppress individual native/image counts,
which are not inferred. Immediate normal workbench land passed in 7.080 seconds,
with installer hooks in dry-run mode. Root and independent source, helper and
raw-runtime reviews found no blocker. A nonblocking mobile threshold 24-versus-18
falsifier was suggested after freeze and was not added: exact configuration
forwarding is source-backed, without separate custom-threshold or calibration
evidence. Only bounded Task 16 closes; the Mission and original application,
desktop routing, mobile adapter and interaction tasks remain open.

### Bounded desktop binding-file manager

Trigger and evidence: after the shared codec, editor, reader, store and sequence
slices, desktop application sources still do not consume `GestureContract`.
The existing `keyboard` Settings destination provides shortcuts only. Stored
binding documents therefore have no application review or explicit editing
caller. This is an integration gap found by source inspection, rather than a
reproduced regression in the existing shortcuts UI.

This slice adds local binding-file review, import, explicit save, disable/reset
and reload under that stable destination, displayed as Input. Existing shortcut
preferences and deep links keep their identifiers and behavior. It reuses the
accepted shared APIs without changing their schema, core recognition, storage
mechanisms, activation or dispatch. The page visibly states: **Saved bindings do
not yet enable gesture capture or run actions.** It adds no capture toggle or
promise of device support.

The owned location is `ThemeStore.supportDir/gestures/bindings.json`.
`supportDir` resolves a path; it does not create it. Opening, searching or moving
between Settings sections performs bounded read-only inspection through the
existing file reader. Construction and inspection must not create a directory,
lock or quarantine. An absent main file does not prove that recovery archives
are absent or authorize default initialization.

Load for editing, Create and Recover are explicit owned-state actions. Only
those actions may establish a private missing owned directory or invoke the
store's lock/quarantine behavior, with visible explanation. Existing shared-root
contents and permissions remain unchanged. Creation may establish a missing
selected support root only under its already existing real parent, followed by
the `gestures` child. It creates no other ancestor and does not chmod an existing
path. Symlinked path components, non-directory components and unavailable
authorization refuse visibly rather than being silently repaired. Directory
checks precede inspection as well as explicit operations because the reader's
final-file `O_NOFOLLOW` does not protect an ancestor symlink. These checks do not
claim a general sandbox against concurrent uncooperating path replacement.

Imported documents are read through the shared reader and their source remains
untouched. The manager retains the imported or edited draft separately from the
owned-file snapshot. A decoded current-schema document is not proof of
editability: raw duplicate members, inert entries and future documents retain
the accepted editor/store refusal rules. Protected documents remain inspectable
and exportable without rewriting them. Export creates a new file exclusively; it
refuses the owned main file and the selected import source, including slash and
case spelling aliases. A private filesystem control on the current volume
confirmed that those alternate spellings address the same inode while raw path
strings differ. The conservative case comparison also refuses case-distinct
names on a case-sensitive volume; it is not a general filesystem identity or
concurrent path-replacement guarantee. Actual editor or save validation supplies
the decision; the UI cannot weaken it by checking only a version or entry list.

Save uses the exact loaded revision. A conflicting external edit leaves the
pending draft intact and requires explicit reload/review instead of overwrite.
Search and section navigation must not recreate the model or replace its dirty
document and revision. Revisions remain content/directory expectations, without
runtime binding-revision allocation or ABA-history guarantees. Recovery is an
explicit reviewed replacement preserving all retained archives, rather than
automatic restoration or seeding defaults. A save conflict may already have
quarantined newly corrupt data. Post-rename durability uncertainty is presented
as possibly committed, with reload before retry; it must not promise rollback.

Acceptance criteria written before implementation:

- Real filesystem controls prove inspection leaves absent, valid and corrupt
  fixture trees unchanged, including entries, bytes, modes and modification
  times. Explicit creation preserves shared-root canaries and permissions;
  symlink/non-directory/authorization refusals do not repair the fixture.
- Actual reader/editor/store paths prove save and fresh reload, disable/reset,
  protected future/inert/raw-duplicate refusal, archive-preserving recovery and
  external same-length/same-time revision conflicts. Refusal retains the draft.
- Actual Settings navigation and search preserve pending edits and the loaded
  revision. Hosted controls invoke the real Save button and inspect the owned
  file. A private compiled omission of only its save hook must fail that control,
  followed by exact restoration and GREEN; model-only calls cannot prove wiring.
- New normal/narrow/protected/recovery renders use the actual Settings assembly
  with explicit private support/model fixtures. Existing Settings snapshots that
  mount Input must also be isolated, rather than reading real gesture metadata.
  The expected-image guard requires the new renders and visual inspection checks
  readability, disabled/refusal states and the no-capture statement.
- Focused native controls, a fresh combined full native/snapshot gate and normal
  mandatory hooks must pass on frozen inputs before source acceptance. Initial
  failures, omissions, skips and unavailable coverage remain reported.

The seven-path partition comprises Settings, two new model/view sources, one
combined test file, snapshot source/guard and this linked design. No Go, shared
core/store, mobile, chat, header or lifecycle change is included. The intended
effect is an explicit application caller for the already verified local file
contract; usability and performance improvements are unmeasured. Original
binding/application Task 3, feedback/settings Task 5 and the whole Mission stay
open until their full activation and interaction deliverables are met. This
subsection began as a planned slice; the acceptance record below grades its
delivered local-file scope.

Initial validation retained a compiled negative: all 16 methods ran, with 15
failed and one passed, no skips, 129 reported failures including 12 unexpected
errors. Save and navigation controls stopped before their actions because their
private fixtures were refused as symlinked ancestors. A separate bounded
Foundation/POSIX probe confirmed the mechanism: Foundation's
`resolvingSymlinksInPath()` still returned an anchor with symlinked `var`, while
POSIX `realpath` returned an anchor without a symlink component and explicit
file URLs retained that path. The correction is limited to existing trusted
temporary parents in test and snapshot setup, before appending fixture names.
Production paths remain unnormalized and the ancestor-symlink refusal remains
intact. This negative proves neither Save wiring nor a production path defect;
fresh controls and acceptance gates are still required after correction.

The corrected-fixture run passed 15 methods and failed one immediate native
state assertion, with no unexpected errors or skips. Save persistence and
actual navigation/search reached their controls and passed. The protected
model refused writes, but its newly constructed native Save button appeared
enabled. Explicit constructor initialization was an insufficient hypothesis:
a fresh run still passed 15 and failed that same immediate assertion. Neither
negative is reported as a persistence failure or a sufficient cause.

A private copied caller then recorded bounded setter metadata while retaining
the same ordinary assertion failure. The native control was false after both
construction and updates, then later setters made it true while the inherited
SwiftUI enabled environment remained true. No raw stack symbols, user document
content or synthetic input was emitted. In a paired private candidate, adding
only `.disabled(!model.canSave)` made that same unchanged control pass; its
environment and final native state were both false. This supports aligning the
SwiftUI environment with the native control for this hosted initial state,
without identifying a particular private SDK symbol. The caller keeps native
constructor/update initialization and now supplies that environment condition.
The immediate disabled assertion remains, with explicit pre-mount model
refusal delivery. Normal uninstrumented controls and all acceptance gates were prerequisites.
Their actual results are recorded below; no diagnostic subclass or trace is
included in the product.

Accepted bounded Task 17 source `2cdb4e3ac6c8428028cfad60a1430cae87ac0b9a` supplies the local file caller.
Final actual focused controls deliver all 16 named methods with no failures or
skips. The v4 full suite records 2,409 passed, 32 named skips and no failures;
v5 changes only two visible punctuation clauses and passes fresh mandatory
native hooks on its exact frozen bytes. Successful hook output suppresses SDK
totals, so no final-hook case or image count is inferred. Normal commit and
immediate workbench land passed with installation suppressed. Retained renders
validate 265 PNGs and all 108 guarded files; root and independent UI review
inspect the four new states. The narrow viewport shows only the start of the
second binding, and existing palette controls wrap heavily; static images do
not prove scrolling or whole-page narrow polish.

Private uninstrumented v4 controls pass all 16 methods. Removing only the
native Save hook compiles and fails six persistence assertions; exact
restoration passes the same hosted control. V5 preserves all that logic and
changes two labels only. A separate final-v5 invocation used a filename-like
filter and delivered zero tests despite a successful build: that run is
invalid acceptance evidence and remains retained. The private parser now
refuses that zero-case log, and the corrected existing class prefix runs all
16 unchanged assertions. Initial fixture/state failures and the refuted
constructor-only hypothesis above remain part of the causal record.

Only the new bounded local-file task closes. Original Tasks 3 and 5 and the
Mission remain open. No activation, capture, dispatch, device, crash-durability
fault injection, general filesystem-identity or concurrent path-replacement
claim is added. Mission 615 and all unlanded Mission 667 source remain separate.

## Implementation slices and acceptance

The original task groups below define the full deliverables. Bounded Foundation
completions do not close native capture, settings or interaction acceptance.
Desktop and mobile are separate deliverables; desktop completion alone is not
Mission completion.

1. **Source-backed design.** Audit Pathem and both Commandem surfaces;
   specify shared contract, mobile scope, fallback, privacy, and gates.
2. **Shared contract and bounded recognizer.** Foundation-only types and
   recognition tests for all directions, coordinate normalization, jitter,
   diagonal ties, repeats, fifth segment, timeout, visual-ring eviction,
   high-rate delivery, cancellation and invalid input. No platform UI dependency.
3. **Bindings and persistence.** Test actual runtime loading and reload for
   every family, not only an in-memory map. Cover disable/reset, corruption,
   unknown entries, unsupported entries, occupied/overlapping inputs,
   desktop-to-mobile import/re-export without activation, and revisions
   changed during capture.
4. **Desktop routing and pane-aware dispatch.** Prove one action in each
   origin pane/window, native menus for click/unbound/disabled, immediate
   native handling at excluded origins, explicit no-menu origins, and zero
   actions/menus for rejection or cancellation.
   Include an inactive secondary pane and mid-capture project/session change.
5. **Feedback and desktop settings.** Exercise record/replace/cancel/reset,
   both binding registries' shortcut hints, Input deep links, narrow layouts,
   Reduce Motion, appearance variants, and a non-hit-testing bounded trail.
6. **Extra buttons and trackpad capability.** Prove delivered events on
   supported hardware; ensure no accidental primary-click or scrolling
   takeover. Retain explicit unsupported states where probes do not pass.
7. **Mobile adapters and settings.** Share contract tests; exercise touch
   strokes/custom taps in the pad, default-off migration, unsupported actions,
   pointer capability handling, scrolling and system-edge arbitration.
   Prove mode exclusivity, tap/hold movement cancellation, hold release,
   lone first-tap expiry, and one action per sequence under repeated callbacks.
   Prove root actions work without a selected project and match native
   navigation's chat-streaming/disappearance behavior.
8. **Interaction and accessibility proof.** Script real desktop capture,
   fallback and settings, plus iOS simulator/device input where supported.
   Check VoiceOver/Switch Control/keyboard alternatives, both panes, large
   text, and long captures. A static snapshot or Mac-hosted iOS logic test
   alone does not prove native input arbitration. Record unavailable device
   coverage, and do not advertise unverified hardware support.
9. **Guides and completion evidence.** Document enabling, bindings, practice,
   scope/exclusions, recovery, privacy and platform support. Run the required
   Go/native gates for changed runtime surfaces and record exact results.

Before choosing final defaults, prototype the menu/scroll arbitration and
practice area. Acceptance requires zero unintended actions in scripted
native-input controls, correct origin targeting, bounded capture, and
successful persistence reload. Performance measurements compare input
responsiveness and transcript render counts with capture off/on on the same
fixture, reporting machine load rather than inventing a latency improvement.

## Causal result and confidence

**Mechanism established by inspection:** gesture collection and dispatch
must retain input ownership and pane identity; Pathem's void item callback
and missing override loader cannot prove universal fallback/configurability.
Commandem's primary-only command routing cannot prove secondary-pane intent.

**Change:** this design specifies shared pure contracts, platform-owned
capture, explicit outcomes, bounded buffers, pane-aware invocation, and
end-to-end binding/arbitration gates. It corrects the prior draft's claims.

**Intended effect:** faster optional navigation without breaking native
interaction or bypassing normal action policy. This effect is unmeasured.
Source behavior is supported by the pinned audits; thresholds, ergonomics,
device support, accessibility and performance remain implementation gates.
