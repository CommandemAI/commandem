# Design: chat auto-scroll preference

## Trigger
Owner: "automatically scroll chat to the newest message if people want that
too" — implying some people may not want it. Auto-follow-while-at-bottom
already exists in both chat renderers; there is no way to turn it off.

## Current behavior (confirmed by inspection)
- Default renderer (`ChatTranscriptViews.swift`): an `atBottom` sentinel with
  a 0.25s debounce follows new messages only while already at the bottom
  (`:1389-1444`, `:1687-1716`); a "Latest" capsule appears otherwise
  (`:1204`, `:1793-1810`).
- AppKit document renderer (`AppKitTranscript.swift`): a 24pt-slack
  bottom check (`:196-202`), a chevron jump button driven by
  `chatJumpToken` (`CommandemChatPane.swift:843-867`).
- No `autoScroll`/`followBottom` key exists in `ChatAppearancePrefs`
  (`ChatPrefs.swift:236-439`).

## Design
Add one `@AppStorage("commandem.chatAutoScroll")` enum,
`.always | .atBottomOnly (default) | .never`, next to the other
`ChatAppearancePrefs` keys. Both renderers already gate following on a
single boolean-ish check (`atBottom` / the slack check) — thread the pref
through that same check:
- `.always`: always scroll to the new message, ignoring the `atBottom`
  gate (still debounced the same way, to avoid fighting a user who is
  actively scrolling).
- `.atBottomOnly`: current behavior, unchanged (becomes the explicit
  default rather than the only option).
- `.never`: never auto-follow; the "Latest"/chevron jump control becomes
  the only way to catch up, and it must still appear (don't let `.never`
  also hide the affordance to catch up).

Surface as a picker in Settings ▸ Appearance ▸ Conversation appearance,
next to the existing `chatShowTimestamp` etc. toggles
(`SettingsWindow.swift:501-580`).

## Scope boundary
Does not touch the render-doctrine constraint (CLAUDE.md: "a scrolled
region renders as a document, never as a stack of composed rows") — this
changes WHEN the existing scroll-to-bottom call fires, not how the
transcript lays out.

## Tasks
1. Add the `ChatAutoScrollMode` enum + `@AppStorage` key to `ChatPrefs.swift`.
2. Gate the follow logic in `ChatTranscriptViews.swift` on the pref.
3. Gate the follow logic in `AppKitTranscript.swift` on the pref (both
   renderers must agree, per the project's contract-resilience doctrine).
4. Add the Settings picker.
5. Confirm the jump-to-latest control still appears under `.never`.
6. `make live-snapshots` (window-level scroll behavior; off-screen harness
   can't see it) with all 3 modes scripted.
