---
mission_id: m-ed49b27a
---

# Reversible theme browsing in the live workspace

## Trigger and existing behavior

The owner approved a floating picker with swatches, arrow cycling in the current workspace, and Keep/Cancel. Before this unit, Settings and View > Theme invoked `theme use` for every choice. The source evidence is recorded in `codex-theme-picker-20261018/BASELINE.json`; the prior UI did not have a temporary selection transaction.

## Mechanism and change

`ThemePreviewSession` owns a token and ordered asynchronous read requests. `ThemeStore.current` first honors the existing verification seam, then an explicitly present preview containing an optional palette, then the durable palette. An explicit nil palette means the existing appearance/accent preferences, not necessarily the system appearance. Neither those preferences nor `.active` changes while browsing. Existing `theme ls` may materialize missing built-in catalog files; that is not a selection change.

A memory-only `ThemePreviewRevision` feeds `ThemeGeneration`, which combines the existing persisted invalidation generation with the temporary revision. The app root, existing isolated-host signatures, composer, native tab bars, editor and terminal retain their normal rendering paths. No workspace/project/session selection is changed by the picker. The existing isolated-host redraw boundary remains in place; mounted native identity, text selection and reading position are acceptance criteria rather than assumed consequences of SwiftUI state.

A late palette read cannot win after a later selection, cancellation or replacement owner. Keep is the only preview action that invokes `theme use`, with success/error handled explicitly. Cancel removes the preview and re-reads the durable selection, preserving any newer independent selection. An independent menu/import change invalidates the lease; a pending Keep rejects competing in-process writers. All lock-holding subprocess calls have a finite deadline. The UI refuses close, Cancel and selection while a Keep is in progress: dropping a Swift task cannot undo a launched CLI write. A reported save failure keeps the picker available for retry/cancel; it does not claim a file was written.

The key-but-not-main floating panel is a separate host, so the workspace remains visible and its view identity is not deliberately replaced to create a preview. Its event monitor accepts only unmodified left/right, Return and Escape addressed to that exact panel. Other windows and modified shortcuts retain normal routing. Closing removes the monitor and observation; focus returns only to the original live owner and not while that owner is closing. Keep refreshes the entry point's theme catalog/checkmark.

## Evidence and acceptance

Criteria are frozen in the durable evidence directory's PREREGISTRATION.md. Tests distinguish real production CLI adapters from controller fakes and mounted interaction. Required controls cover explicit nil versus no preview, cancellation, late replies, failed persistence, duplicate Keep, replaced ownership, malformed catalogs and retry, same isolated native composer identity/draft/selection/scroll, local key routing and real accessibility actions. A two-image owned-window sample precedes the expanded visual matrix. Static Snapshot case `26b-theme-picker` uses the real picker view with a synthetic catalog and performs no CLI writes.

This document does not claim a passing gate before the corresponding receipt exists. Runtime permission failures or non-WindowServer fallback captures cannot prove live visual delivery. Physical x64, provider calls, browser permissions, the Roadmap news proposal and Dock priority policy are outside this unit. Final measured results will be recorded after native acceptance and normal integration.

## Identity and foreground regression controls

The first mounted comparison convicted the conditional foreground/surface helper branches: nil-to-authored palettes replaced the existing native composer and scroll controls. Keeping the style modifier structure fixed preserves those controls. A hierarchical-primary fallback preserved inherited styles in pure rendering but changed native material text; an optional foreground color then failed the exact inherited-blue control. Both rejected trials and the original failures remain in the durable evidence.

The exact-raster candidate hypothesis subsequently failed on an inherited gradient: whole-environment restoration alone changed 224 RGB channels by at most 3 RGB8 in the fixed 168×48 sample, while original/original was exact. Contextual `ForegroundStyle` without restoration was separately rejected for much larger nil-inheritance differences. Earlier exact successes and later failures remain recorded; they are not regraded.

A prospective native visual contract is documented before the new candidate and its sample in `NATIVE_VISUAL_CONTRACT_AMENDMENT_PREREGISTRATION.md`. The original feature requirement is visible parity with retained workspace state, not byte-identical synthetic rendering. The new supported pure-renderer prerequisite keeps all solids and authored palettes exact; only nil inherited gradients may have maximum 3 RGB8 and at most 241 changed channels out of the fixed 24,192. This measurement-informed allowance is a bounded raster difference, not a proven rounding mechanism or perceptual-invisibility claim. The original exact assertion remains available through `COMMANDEM_THEME_RENDERER_EXACT_DIAGNOSTIC=1` and its genuine failures stay failed. Separate amplitude/fraction/context mutants and real wrong-red rendering must validate the amended instrument.

The one new candidate passes the palette as a stored modifier input, applies optional foreground color, and restores the inherited environment only for nil. Candidate acceptance remains open. Native semantic/material comparisons retain their original maximum 3 RGB8 threshold with no fraction allowance. A profile-aware test raster normalizes captured PNGs into sRGB after an independent known-color calibration; original/original spatial controls must pass before product comparisons. Same-host actual foreground/background repaint, native editor/transcript identity, draft, selection and scroll remain independent mandatory checks. No byte-equivalence, vibrancy, performance, final suite, integration or installation claim is made before their own receipts exist.

## Duplicate project hover information

The owner reported a native tooltip appearing alongside the sidebar project card. Both full and compact rows still attached their old project-information `.help`, and the full row also attached passive terminal/unread badge help. The four capability-based replacements suppress those native help modifiers when `cardModel` is supplied, preserving the exact legacy strings on reused rows without a card. Existing row accessibility labels/hints, hover lifecycle callbacks, and action-button help remain intact. The predicate is card capability, not palette or hover phase. Source review plus the existing 11 row-layout and 34 card-projection checks passed; this does not claim a card necessarily appeared after an asynchronous failure.
