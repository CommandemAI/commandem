# Chat tab redesign

The owner authorized this design on 2026-11-03 through the coordinator. The land cutoff is 2026-11-04T20:00Z; hold unqualified slices until after the demo. Qualify and deliver the three slices separately: agent icons and short labels; context menus; then Rename connected to permanent named mailboxes. Do not relaunch the owner's app as part of delivery.

This document records the privately adopted slice-one candidate begun on source base `47d53ab31af6efd8810f846fc9ab53a7807c8058`, its retained failed samples, independently accepted 101-method development matching, and the later safe no-focus RED/matching results below. Full clean-source qualification, assembled capture, installation and release remain pending. Further source changes require the current frozen run to close and independent review of the exact result and proposed bytes.

## Trigger and observed mechanisms

The owner compared Chrome's icon plus a short “Instagram” label with Commandem's chat tabs. The supplied screenshots show captions such as “Claude…pus 5.5”, “Cod…Sol” and “Local qwe…coder:30b”. The current tab menu has Move Left, Move Right, Move to Other Pane and Close.

The untreated nine-method fixture reproduced four failed methods and five assertions, with five healthy methods passing, no unexpected failures, exact source and natural process-group closure. A model-aware `Item.displayTitle` replaced an explicit custom title and made a lone automatic tab display its model. The native chip signature omitted agent identity, so changing only the agent retained the old chip and agent; idle chats had no agent mark. The healthy controls retained file-reader bypass, Unicode raw title/graphemes, model/effort detail invalidation, noncontiguous IDs/order, busy status and file identity.

The first cold setup attempt reached the 1800-second bound before any test method started. Its literal native result was -15 with an owned-group SIGTERM, and it remains an instrument-invalid timeout. It is neither semantic RED nor a passing gate. The separate bounded nine-method validation later returned literal native exit 1 with the four failed methods/five assertions described above. Original failures, signals, raw streams and exact source bindings remain preserved; no claim about a cache cause or general performance follows from the two runs. Evidence is retained under `codex-chat-tab-redesign-20261103/baseline9-native-r1/` and `baseline9-native-r2/`, with source and result review in `independent-checker-r1/`.

## Slice one: candidate icons and short labels

Every chat tab receives a small reusable agent mark for Claude, Codex, Gemini, Antigravity, Local, Grok and ACP adapters, with finite monogram fallbacks. SwiftUI and AppKit share the fixed `AgentIcon` catalog. Vendor identity and the accent working indicator remain separate; busy state must not replace or tint the vendor mark as its only indication. A reserved status slot keeps the idle/busy layout stable. File tabs keep their document mark and filename behavior.

The normal caption is a short custom name when explicitly supplied; otherwise production uses the agent label. Duplicate automatic agent names use a minimal unique observed model token or a display ordinal, without changing tab IDs, order or home namespace. Raw model and requested-effort evidence remains in help/accessibility detail. The candidate hover also includes account and requested mode, explicitly labeled as requested configuration rather than a provider's effective permission. Legacy callers that do not supply mode show “Requested mode: Unknown (not provided)”. The full raw requested value remains snapshot/admission data; only its display value is bounded to 96 UTF-8 bytes, with an ellipsis inside that budget and no replacement scalar introduced by a cut boundary. Capture and async load carry that same value, and request identity includes it so a mode-only change rejects an older completion through the existing after-await equality fence. These are implemented candidate mechanisms. All twelve requested-mode methods passed in the accepted 101-method development sample, including raw-value, Unicode cutoff and identity-fence controls; that evidence does not prove actual assembled hover delivery or full clean-source qualification.

Custom and automatic provenance is explicit. Direct `Item` callers and legacy factory callers without a `name` closure preserve their supplied custom title and legacy caption budget, even when model metadata exists. Production `CommandemWindow` explicitly supplies `.automatic`. A nonblank `.custom` input supplies the raw full title and only its visible caption is normalized/bounded; a blank explicit custom input follows the documented automatic fallback. Files bypass all chat-name/model/effort/agent readers. There is no new title preference or named-mailbox store in this slice.

The resolver groups automatic agents and token counts once, then assigns captions in supplied order. Shared ordinal cursors avoid repeated sibling scans and truncated-prefix collision rescans. Model token inspection is physically bounded before parsing. This is a source-level mechanism and proposed work-counter control, not a measured latency or scale result. Caption text and icon identity never become routing keys.

### Global icons-only preference

The exact new preference is `commandem.chatTabIconsOnly`, a global Boolean. Its default is false and an unset key is false; no migration or copied value from another setting is needed. Appearance Reset includes this exact key and returns it to the unset/default-false behavior. It is independent of the existing detail-tab setting `commandem.tabBarIconsOnly`; resetting or toggling one does not redefine the other's semantics.

The runtime reader is confined to the leaf `ChatTabBarHost`, which passes a value through the native container, structural signature, planner call and chip. The Settings toggle is an explicit user-action writer; render passes and fixtures do not write it. Snapshot/native fixtures supply mode explicitly instead of changing owner defaults. Chat captions hide visually in icons-only mode, while the agent mark, separate status, full accessibility/hover and existing close action remain. File captions stay visible.

The compact 50-point floor applies only to an all-chat icons-only strip. Mixed or file-containing strips retain the existing 72-point ordinary and 96-point selected floors, even while chat captions hide. File name width and close targets remain independently checked. The existing planner source is unchanged. Selection-only and callback-only updates retain chip identity and avoid new image lookup; structural agent/caption/mode changes still rebuild under the existing lifecycle, with no claim to preserve an active drag through such a change.

## Later slice two: relevant context menus

The owner's requested menu is:

- Rename… and Reset Name.
- Copy Session ID. Copy @name is implemented in the private discoverability unit below.
- Duplicate Tab with the same agent/model/settings and a new chat; New Tab With Same Agent.
- Change Model using the existing picker data.
- Pin Tab only if a real pin capability exists; otherwise disclose its absence.
- Existing Move Left, Move Right and Move to Other Pane.
- Close, Close Other Tabs and Close Tabs to the Right, preserving busy confirmation and draft/file admission.

These entries are future slices, not delivered by the icon/label candidate. The owner's per-chat auto-scroll override with “Use default” in transcript/tab menus, and separate content-free bug-trace/soak conviction, are also queued for later work; slice one makes no auto-scroll change. Extend the existing shared action descriptors so native menus and accessibility actions call the same owner callbacks. Menu construction is eager: it must not start providers, invoke a CLI per row, enumerate models/resources, mutate settings or implement lifecycle policy. Missing owner capabilities cannot be manufactured by a menu descriptor. Batch close requires a real confirmation owner; looping the current single `pendingTabClose` slot would not preserve multiple busy targets.

## Later slice three: Rename and permanent @name

The owner requires a custom tab name to correspond to its permanent @name. The existing Go `commandem announce name set` binds a valid slug to the exact project/full preference key identified by a unique observed lane address; it is create-only and refuses another tab's existing name. It does not currently normalize a free-form title, reset/remove a name, atomically replace a name/title, choose a primary alias among several names for one tab, or bind an unstarted/offline unnamed tab by durable identity. A provider session ID is separate from the lane address and is not required once the unique observed ledger row exists.

DEFAULT has a private, unshipped Go suggestion checkpoint that reuses the existing canonical normalizer and global collision suffixes. A suggestion is not a reservation or binding, and that checkpoint adds no title persistence, Rename UI or Reset semantics. Slice one adopts none of it. Slice three needs the exact reviewed Go-owned lifecycle and passive snapshot seams before those menu actions can be enabled; Swift must not invent slug/collision/reset policy or create a second preference store. Keep original Unicode display text separate from its canonical handle, prove input delivery, and disclose transport limitations rather than infer byte identity from requested arguments.

## Validation and remaining acceptance

The original failed samples remain literal. The cold setup timed out before any test started and used an owned-group SIGTERM; it is instrument-invalid. The separate untreated nine-method sample had four failed methods/five assertions and five healthy methods. Subsequent development outcomes are:

| Sample | Actual result and scope |
| --- | --- |
| Original tab/cleanup 17 | Native 1: 16 passed, one failed on eight registered live/soak cleanup-attempt assertions. The fake launcher never executes AppleEvents. |
| First broader 101 | Native 1: 96 passed, five failed, nine assertions. Four notification-attempt assertions, three new wrong nil-quota assumptions and two physical-frame geometry assertions remain preserved. |
| Geometry diagnostic two | Native 1: exactly the two original assertions retained. Four actual view records and healthy unhidden controls supported a fixture coordinate correction; product geometry was unchanged. |
| Changed matching 101 | Native 0 after 66.451 seconds: all same 101 methods passed, zero skips/assertions. Independent review accepted only bounded development matching, with exact source and natural process closure. |
| Safe focus six | Native 1: two capture methods failed on six registered counter assertions; two ordinary-window and two pure live-fixture controls passed. Independent review accepted the targeted semantic RED. |
| Changed matching seven | Native 0 after 104.294 seconds: seven methods passed with no assertions; source/external/HEAD/status guards held, both original groups were absent, and no timeout or signal was used. This is fake/pure development evidence. |
| First ordinary source-commit hook | Git 1: the focused Swift hook ran 738 methods, with 719 passing, 18 skipped and one failing. The sole assertion identified literal selected-agent copy in `AgentIcon.swift`; seven other ordinary hooks passed. The original source remained exact, no commit object was created, and the original group closed naturally. |

The geometry diagnostic measured hidden alignment width 0, physical frame width 4, and two-point left/right alignment insets, versus alignment width 35/frame width 39 for both unhidden controls. Roundtrip rectangles matched and layouts were not ambiguous. Only the two fixture comparisons changed to actual text-field alignment coordinates. The constraint records omit item identities and do not reconstruct an entire constraint graph. Three new requested-mode nil-quota assertions were separately corrected to the existing missing-Codex-report unavailable presentation and before/after metadata equality; no quota policy changed. Narrow cleanup and notification entry guards then passed all original nine tab, eight cleanup, thirteen authorization, twelve requested-mode and five geometry methods in the matching 101.

The safe focus sample showed the existing injected owner ignored capture intent: it still prepared foreground policy, raised the hidden window and activated, instead of using the nonactivating show effect. All effects were counters and every window was owned and hidden. The candidate treatment now returns before prepare/raise/activate for capture presentation, using the show callback for an existing window or the existing cold-open callback. Its Debug-only public selection requires the existing saved-views fixture plus presence of the capture marker; present empty/invalid markers cannot fall back to foreground activation before the harness refuses them. Ordinary default behavior is retained. The seven matching methods cover those four opposed effect tests, two pure fixture-copy/mode tests and the absent/empty/normal/icons-only/invalid marker policy table.

These samples do not prove actual owner focus invariance or assembled hover behavior. `orderFront` avoids an explicit key-window request, while the unchanged SwiftUI cold `openWindow` route may choose key/main behavior. Existing launch/global-hotkey ownership is unchanged; no new observer or scene framework was added. The private assembled capture must establish its own preservation facts. A private support root alone proves neither owner isolation nor permission to run a capture.

Raw negatives and matching evidence remain under `codex-chat-tab-redesign-20261103/`, with independent reviews separate in `independent-checker-r1/`. The failed broad run, the geometry diagnostic, accepted 101 matching, safe focus six and matching seven each retain their own raw streams and literal process receipts. No later pass overwrites an earlier failure.

The ordinary hook rejection exposed a canonical-label integration error that the earlier focused samples did not include. The six known icon display names duplicated provider labels, and the repository-wide `AgentCopyGuardTests/testNoHardcodedAgentCopy` correctly rejected the literal selected-agent name. The proposed narrow correction routes those six finite enum cases through the existing pure `ChatAgentPrefs.label(rawValue)` formatter; ACP and unknown labels, image geometry, permissions, settings and test assertions remain unchanged. That formatter only handles the fixed raw-value string and capitalizes its first character; it performs no preference, filesystem, network or provider read. The correction is source-prepared and its passing hook result is not yet claimed. The original Git exit 1, 738 method outcomes and unchanged-source facts remain preserved. The outer foreground supervisor result was lost during a tool interruption and remains unknown; the later original-group absence does not invent that exit.

Create the normal source commit, adopt the current released base and perform the reviewed mechanical documentation repin before final clean-source qualification. Run fresh full Go/docs/native/Release gates under the approved FIFO and process runner; reuse no Overview result. Static captures must cover normal/compact marks, duplicate agents and mixed file/chat overflow. The app's own reviewed private live route must capture the assembled window, including Overview, and record actual observations without owner relaunch. Disclose a native-menu capture gap if no supported route exists. Normal install, canonical verify-install and a separate ordinary immutable push are still required for delivery. Comparison mode needs its authorized exact-base disposition and retains every failed native result.

## Permanent-name discoverability (private post-talk unit)

The owner explicitly prioritized this on 2026-11-09: show the existing durable
handle in the hover and offer Copy @name. The existing passive
`announce name ls --json` directory is the only authority. Match the exact
project/full retained tab namespace bytes, including moved/offline tabs; never
infer a name from the visible title, provider, current selection or session.
All aliases are shown in sorted order (first four in the hover with a disclosed
remainder); Copy includes every alias on separate lines. Successful empty and
failed lookup remain distinct. No primary alias, new binding, Rename or Reset
policy is introduced.

The hover collects immutable metadata after dwell; shared demand-only reads
coalesce and cache for ten seconds. Explicit Copy refreshes after activation,
not during native menu/AX construction. Construction-time exact target and CLI
source bytes, current native owner, mount, capability generation and post-await
identity must all still match. File tabs and missing owner identity omit Copy;
unbound/unavailable results report why without changing clipboard content.
Copy leaves selection, drafts, close policy, names and provider activity alone.

Untreated controls found three missing capabilities with four healthy controls;
55 matching reader/native-menu/AX/hover controls pass. The render guard first
refused valid scratch paths because Foundation canonicalized `/private/tmp` to
`/tmp` while reporting its own temporary directory. The corrected test compares
consistently canonicalized roots with ownership/mode/descendant checks intact;
six light/dark static cards and two flat controls pass and were inspected. This
is private focused evidence, not installed-owner behavior or final qualification.
The parent menu/Rename/Reset delivery tasks remain open. Private evidence:
`name-ui-prep-r1/` under the post-talk work root.
