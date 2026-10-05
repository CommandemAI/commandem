# Design: chat style presets (including a VS Code style)

## Trigger
Owner: "chat preferences like different styles... maybe we could support an
option for the vs code style if people want that."

## Current state (confirmed by inspection)
`ChatAppearancePrefs` (`ChatPrefs.swift:236-439`) already exposes ~10
independent keys: `chatBubbleColor`, `chatFontDesign`, `chatFontSize`
(80-150%), `chatAnimationSpeed`, `chatShowSender`, `chatShowTimestamp`,
`chatShowThinking`, `chatFoldSteps`, `chatBubbleRadius` (2-24),
`chatInlineActions`, `chatThinkingIcon`, plus a hidden
`commandem.longUserBubbleStyle` (pills/block/document) and a hidden
`commandem.chatList` flag for a "VS Code shape" virtualized list
(`ChatListView.swift:319`, no UI toggle today).

Users currently configure each knob separately. There is no single
"style" choice and no exposed way to reach the VS Code shape.

## Design
Do NOT build the VS Code look by switching to the hidden `chatList`
renderer — it renders a `ForEach` of composed rows, which the render
doctrine (CLAUDE.md, "a scrolled region renders as a document") forbids
for a scrolled transcript at this project's measured cost (229x). The VS
Code *look* (flat, no bubble fill, left-aligned, sender labels, monospace
option) is achievable as a set of values on the EXISTING document
renderer, not a different code path.

Add a `ChatStylePreset` enum applied as one action that sets the existing
keys as a bundle, not a new rendering mode:
- **Bubbles** (current default): `chatBubbleColor` on, `chatBubbleRadius`
  ~16, `longUserBubbleStyle = .pills`.
- **VS Code**: `chatBubbleColor` off (flat), `chatBubbleRadius` 0,
  `chatShowSender` on, `longUserBubbleStyle = .document`,
  `chatFontDesign = .monospaced`.
- **Compact**: current values but `chatFontSize` ~85%,
  `chatAnimationSpeed` fast, `chatFoldSteps` more aggressive.

Applying a preset is a one-shot write to the underlying keys (like
`WorkMode`'s Duplicate/Save pattern, `WorkModes.swift:555-556`), not a
new persisted "current preset" state — so a user who tweaks one slider
afterward isn't fighting a preset that keeps re-asserting itself. Show a
"Custom" label once any key diverges from all three presets' exact values.

## Tasks
1. Define `ChatStylePreset` with its 3 member value-bundles.
2. "Apply" buttons/segmented control in Settings ▸ Appearance ▸
   Conversation appearance, above the existing individual toggles.
3. Diff-against-presets logic for the "Custom" label.
4. `make snapshots` for all 3 presets (off-screen is sufficient here —
   this is per-pane appearance, not window-level structure).
5. Verify `commandem.chatList` stays hidden/removed if unused after this
   (don't leave a second half-built renderer nobody reaches).

## Implementation evidence (2026-10-05)
Inspection corrected the draft's assumed defaults: bubble color is a named
choice, default radius is 14, long user messages default to `block`, step
folding is already on, and zoom choices are 80/90/100/.../150. Bubbles therefore
preserves Blue/System/100/Normal/14/block and the current default toggles;
Compact uses the supported 90% choice and Fast, with step folding on.

VS Code adds an explicit `None (flat)` color and an honored zero radius.
The current document renderer keeps its message decoration attributes for
hover/action targeting, but uses label-colored, leading-aligned, full-width
text and skips clear fills before gradient blending. Monospaced prose already
uses the document's font design. This is an appearance bundle, with the
existing text document and its action links preserved.

Long-message style is read when constructing the document style and included
in its fragment cache key and decorations. This replaces the prior launch-only
global, allowing a one-shot style change to take effect immediately. No preset
selection is persisted or reasserted. Exact comparison of the twelve bundled
appearance keys detects Custom; background, provider, scroll behavior and the
hidden `commandem.chatList` flag are outside the bundle.

## Verification and claim boundaries (2026-10-05)
Original-source controls compiled against the previous document renderer and
produced eight semantic failures: `None` still painted/aligned as Blue,
assistant text retained the bubble inset, and long-message cache keys/style
stayed launch-only. The final focused suite passes all eleven tests, including
each bundled key's Custom detection and preservation of unrelated preferences.

A review identified a separate delivery seam: rebuilding a Style in a unit
test does not prove a mounted view observes a preference edit. A native
NSHostingView/NSWindow control mounted both AppKitTranscriptView and
TranscriptDocView, then changed only the long-message key. Both initially
failed to change Block's right alignment to Document's natural alignment,
while retaining the same NSTextView. Direct leaf `@AppStorage` bindings fix
that measured cause. The unchanged control now passes Block → Document →
Block with the same native views; no transcript lifecycle changes were needed.

The actual native painter has a Blue positive control and a flat treatment.
The first padding-pixel sample was above the bubble and failed its positive
control; it is retained as an invalid instrument result. A corrected sample
passes on the final painter. Applying the same corrected coordinate to retained
original PNGs finds Blue and None identical, while final None is white. This
is post-hoc instrument calibration, not a rerun of the corrected original
test. The eight original semantic failures remain independent RED evidence.

The first preset snapshot fixture produced empty transcripts because it used
the native renderer's zero-message default window budget. Setting its explicit
budget to the fixture message count corrected the instrument. The subsequent
`make snapshots` produced 230 images; inspected preset images contain short
and long user markdown/code, folded tool steps and assistant prose. Bubbles
retains its fills, VS Code is readable/flat/monospaced in dark and light modes,
Compact uses smaller text, and the Custom/Settings controls fit.

Settings reads all twelve bound `@AppStorage` values to compute the current
label. Its assembled Apply → Custom interaction and the integrated installed
artifact remain a separate required check; the off-screen Settings image is
not evidence of that interaction. Mission 659 remains `now` until those
integration checks complete.

## Mounted Settings action acceptance (2026-10-05)

The remaining interaction check now drives the production Bubbles, VS Code
and Compact buttons in a private fixture window. A test-only background
witness records each real button frame without intercepting input; the
fixture sends mouse-down/up events to that window. It neither calls the
apply helper in place of clicking nor creates a replacement action.
Starting from a nonmatching radius makes an inert Bubbles click fail;
each subsequent distinct style must deliver all twelve exact values.
An independent sender-key edit must then produce Custom. Settings presses
have their own counter, separate from transcript Latest presses.

Run the bounded check with:

```sh
COMMANDEM_AUTOSCROLL_CONTROLS=find \
COMMANDEM_AUTOSCROLL_SETTINGS_ACCEPTANCE=1 \
scripts/verify-chat-autoscroll.sh
```

The final receipt `/tmp/commandem-autoscroll.q9ELRm/captures/autoscroll-verification.json`
passes all three actions, the nonmatching starting control and independent
edit, with three Settings presses and zero Latest presses. The four
captured Settings screens were visually inspected: each style name and
selected button update correctly; the independent edit shows Custom.
These are actual mounted actions plus image review, rather than an
accessibility-label assertion or a claim of full auto-scroll coverage.
The find controls also pass in both renderers; fallback three-mode and
queued-callback acceptance remain open under Mission 658.

The initial accessibility traversal could not observe the SwiftUI label
although its capture visibly showed Custom. That invalid instrument result
is retained at `/tmp/commandem-autoscroll.O4hein`; it does not establish a
product defect. The final frame witness is enabled only when all existing
isolated live-fixture gates and the explicit Settings-acceptance flag hold.
Private support/home directories, throwaway defaults and provider suppression
keep this check away from real projects, accounts and sessions.

## Integrated delivery (2026-10-05)

Installed release build 3131 from `75d6b07f227e10b1a61f33c03343cd72380cb1b9`
after the normal native commit gates passed. The installed executable, plist
and complete bundle match the built artifact; source metadata is exact.
Deep strict certificate-backed signing, a stable unchanged TCC requirement
and the ARM64 architecture/helper audit pass. The installed Go CLI checksum
and version are unchanged from the immediate pre-install baseline.
The app's native helpers were refreshed through the canonical installer;
no forced app relaunch, experiment controller or model call was used.

The privacy-safe receipt is `/tmp/commandem-ux-oct5-installed-verification.json`.
Mission 659 is complete. This does not close Mission 658's fallback-follow
acceptance or Mission 663's unmeasured comparative timing.
