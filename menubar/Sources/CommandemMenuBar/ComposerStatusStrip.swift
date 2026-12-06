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

    // Four always-present triggers: icon Loadout, slash, provider and
    // telemetry. The weekly leaf has its own explicit bound; unsupported
    // providers may omit it. This budget includes it even when unknown.
    static let essentialChipWidth: CGFloat = 44
    static let weeklyMeterWidth: CGFloat = 76
    static let stripChromeWidth: CGFloat = 38

    static func worstCaseAlwaysVisibleWidth() -> CGFloat {
        stripChromeWidth + essentialChipWidth * 4 + weeklyMeterWidth
    }

    /// Owner report 2026-12-06: at a narrow pane the strip showed "Context
    /// 91%" and hid the account Weekly usage, because the Weekly meter was
    /// gated on `!compact`. Usage outranks context: the Weekly meter is
    /// always offered, and when it is on screen at a compact width the
    /// context readout yields to the glyph's dot (context stays in its hover
    /// and popover).
    static func weeklyMeterShown(compact: Bool) -> Bool { true }

    static func contextLabelYields(compact: Bool, weeklyAvailable: Bool) -> Bool { compact && weeklyAvailable }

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
