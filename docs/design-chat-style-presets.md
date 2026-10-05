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
