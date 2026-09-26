---
mission_id: m-89a34eb7
---
# Mission 276 — Observable window preferences

Status: implemented and verified 2026-09-26

## Trigger and evidence

Mission 20 proved that KVO does not observe Commandem's flat dotted defaults
keys. SwiftUI's `@AppStorage` therefore falls back to the global
`UserDefaults.didChangeNotification`. `CommandemWindowView`, the app's most
expensive view, still owns 22 direct wrappers. A write to an unrelated key can
invalidate that window even though no window preference changed. The earlier
chat bookmark incident measured the practical effect: coalescing one hot
defaults writer roughly halved window-body evaluations, while leaving the
structural exposure intact.

## Scope

Replace the direct wrappers owned by `CommandemWindowView` with one
`@Observable` reference. It:

- seeds each value once from `UserDefaults`;
- persists direct property changes under the existing keys and defaults;
- listens to the global notification for changes made by Settings or another
  process, but assigns only properties whose stored value actually changed;
- preserves the existing call sites through narrow forwarding properties;
- keeps scene state, leaf-local wrappers, Settings controls, storage keys, and
  default values unchanged.

This Mission does not convert all 223 `@AppStorage` uses in the app. Settings
and isolated leaves have different invalidation costs and need their own
measurement before a broader migration.

## Verification

1. An unrelated defaults write changes no observed window preference.
2. An external write to a tracked key updates only that property.
3. A property write persists under the compatibility key.
4. Default values match the removed wrappers, including true and nonzero
   defaults.
5. The main window declaration contains zero direct `@AppStorage` wrappers.
6. Focused preference/window tests, the full Swift suite, and the release build
   pass.

## Claim boundary

This removes one known global invalidation path. It does not claim that every
window render or historical stall was caused by preferences; render telemetry
remains the authority for any performance claim.
