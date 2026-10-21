import SwiftUI

/// Composer redesign (Mission: composer glass-dock + two-tier strip): the
/// top strip's narrow-width PRIORITY COLLAPSE. Replaces the old
/// `ViewThatFits` two-row fallback (`chatContextHeader`'s prior doc comment
/// measured a real ~720pt split-pane overflow into mid-word wrapping before
/// the fallback kicked in) with a principled, single-threshold collapse:
/// below `compactThreshold` every pill in the strip truncates its label
/// further (the design notes' "truncation by priority" form -- every pill
/// has the SAME priority here, since the control-count reduction already
/// cut the strip to its essential set; there is no lower-priority item left
/// to drop first). Pure + unit-tested so the threshold is a measured
/// choice, not a guess re-derived from a screenshot.
enum ComposerStripMetrics {
    /// Below this width (points), the strip renders its compact (icon-
    /// only) labels. Chosen so the full-label strip -- now a handful of
    /// short pills, not the old seven-plus-trailing-telemetry row -- fits
    /// comfortably at the real ~720pt split-pane width this project already
    /// measured, with headroom below it for a narrower secondary pane to
    /// still read cleanly rather than clip or wrap.
    static let compactThreshold: CGFloat = 560

    static func isCompact(width: CGFloat) -> Bool { width < compactThreshold }

    /// Coordinator review (round 2, 2026-10-20): icon-only collapse alone
    /// was not enough -- the owner-visible complaint was a chip "cut off at
    /// the edge," which icon-only shrinks but a sufficiently narrow pane
    /// can still exceed. Below this width, the strip's one generic
    /// always-optional chip (Loadout; Privacy/Profile/Workbench/Session
    /// are each already conditional on actually mattering, so collapsing
    /// THEM further would bury something the user specifically needs to
    /// see) folds WHOLE into a trailing "…" overflow menu instead of
    /// rendering inline -- never a partially-visible chip. Chosen with
    /// real headroom under the essential-only width: the always-shown
    /// provider pill + telemetry glyph, both icon-only (~34pt each), plus
    /// strip padding/spacer (~22pt) leaves comfortable room for Loadout's
    /// own icon-only form (~34pt) down to a narrow pane; below this
    /// threshold even that no longer reliably fits.
    static let loadoutOverflowThreshold: CGFloat = 140

    static func showsLoadoutInline(width: CGFloat) -> Bool { width >= loadoutOverflowThreshold }

    /// The icon-only chip width estimate every threshold above is derived
    /// from (icon + padding + inter-chip spacing), and the strip's own
    /// horizontal padding + the Spacer before the telemetry glyph. Exposed
    /// so a test can prove -- by arithmetic, not by rendering -- that the
    /// WORST CASE always-present width (provider pill + telemetry glyph +
    /// exactly one of {Loadout inline, the "…" overflow trigger} -- the
    /// overflow decision never ADDS a chip, it only swaps one fixed-size
    /// chip for another) fits comfortably inside a real narrow pane.
    static let essentialChipWidth: CGFloat = 34
    static let stripChromeWidth: CGFloat = 22

    static func worstCaseAlwaysVisibleWidth() -> CGFloat {
        // provider pill + telemetry glyph + (Loadout OR the overflow "…"
        // trigger, always exactly one).
        stripChromeWidth + essentialChipWidth * 3
    }

    /// A fixed height for the strip's GeometryReader (which otherwise
    /// greedily fills BOTH dimensions). Sized for the icon-only chip's
    /// tallest realistic form (Large density); Compact/Regular render
    /// with a little extra breathing room rather than needing a second
    /// measurement pass.
    static let stripHeight: CGFloat = 40
}

// A prior revision of this file measured width via `.background` +
// PreferenceKey + `@State` round-tripped back into the view (a
// `measuringWidth` modifier + `ComposerStripWidthKey`). That approach was
// replaced (coordinator review round 2, 2026-10-20): every real pill
// carries `.fixedSize()`, so a GeometryReader attached to the already-laid-
// -out HStack reported the PILLS' OWN wider-than-offered intrinsic width,
// never the space the pane actually offered -- `compact` could never
// trigger at a narrow pane. `chatContextHeader` now wraps its content
// directly in a `GeometryReader` (which, unlike a `.background`
// decoration, is itself a flexible view that accepts whatever width its
// PARENT proposes), reading `geo.size.width` synchronously in the SAME
// body evaluation that builds the pills -- no state round-trip, no
// render-pass timing to get right.
