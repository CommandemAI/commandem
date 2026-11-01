import CoreGraphics

/// Browser-tab-style width allocation for the chat tab strip
/// (ChatTabBarAppKit.swift), split out as a PURE function so the
/// fit/compress/overflow decision is unit-testable without mounting any
/// AppKit view.
///
/// Trigger (owner report, 2026-10-31 screenshot): `ChatTabBarRepresentable
/// .sizeThatFits` returned `nsView.fittingSize`, so every chip always
/// rendered at its full intrinsic title width inside a SwiftUI
/// `ScrollView(.horizontal)`. With five chats the strip simply ran off the
/// right edge -- the trailing "+" button (itself an arranged subview of the
/// SAME NSStackView being scrolled) was cut in half with no fade or
/// overflow affordance, because nothing ever asked the chips to get
/// smaller. This type is the fix's math: given each chip's own natural
/// (unconstrained) width and the width actually available, decide whether
/// chips fit as-is, must shrink evenly toward a floor, or -- even at the
/// floor -- still don't fit (so the caller scrolls + shows an overflow
/// affordance instead of clipping).
enum ChatTabWidthPlan {
    /// Default per-chip minimum width: enough for a short truncated title
    /// with no icon and a close button, same floor Pathem's own tab strip
    /// uses for "still legible, not a sliver".
    static let defaultMinWidth: CGFloat = 72
    /// The SELECTED chip's minimum -- a touch larger than `defaultMinWidth`
    /// so its close button and a readable title survive compression even
    /// when every other chip is squeezed to the floor.
    static let defaultSelectedMinWidth: CGFloat = 96

    struct Result: Equatable {
        /// One width per input chip, same order. Always `>= minWidth` (or
        /// `>= selectedMinWidth` for the selected chip). A short chip may
        /// grow to its readable minimum; longer chips never grow beyond
        /// their natural width.
        let widths: [CGFloat]
        /// True when even minimum widths don't fit `availableWidth` -- the
        /// caller must scroll (and show the overflow menu / edge fade)
        /// rather than compress further.
        let overflowing: Bool
    }

    /// `availableWidth` is the space for CHIPS ONLY. The "+" button (and any
    /// overflow chevron) are reserved by the CALLER before this is invoked --
    /// this function never sees that space and so can never allocate it to a
    /// chip, which is how "+" stays always-visible regardless of chip count.
    static func plan(naturalWidths: [CGFloat], selectedIndex: Int?, availableWidth: CGFloat,
                      minWidth: CGFloat = defaultMinWidth,
                      selectedMinWidth: CGFloat = defaultSelectedMinWidth,
                      spacing: CGFloat) -> Result {
        let n = naturalWidths.count
        guard n > 0 else { return Result(widths: [], overflowing: false) }
        let availableWidth = max(0, availableWidth)
        let totalSpacing = spacing * CGFloat(max(0, n - 1))
        let floors = (0..<n).map { $0 == selectedIndex ? max(minWidth, selectedMinWidth) : minWidth }
        // Short titles can measure below the readable minimum. Use that
        // minimum as their target too, so the fit/compress totals account
        // for the same widths that will actually be allocated.
        let targetWidths = zip(naturalWidths, floors).map { natural, floor in max(natural, floor) }
        let naturalTotal = targetWidths.reduce(0, +) + totalSpacing

        // Fits: every chip at its natural width or readable minimum.
        if naturalTotal <= availableWidth {
            return Result(widths: targetWidths, overflowing: false)
        }

        let floorTotal = floors.reduce(0, +) + totalSpacing
        // Overflow: even every chip at its floor doesn't fit -- the strip
        // must scroll. Chips still take their floor width (never thinner),
        // so a scrolled chip stays a real, readable tab rather than a sliver.
        if floorTotal > availableWidth {
            return Result(widths: floors, overflowing: true)
        }

        // Compress: shrink each chip's own slack (natural - floor)
        // proportionally to its share of total slack, so every chip stays
        // >= its floor and the chips sum to exactly `availableWidth` --
        // the "all tabs shrink evenly" behavior.
        let totalSlack = zip(targetWidths, floors).reduce(CGFloat(0)) { $0 + ($1.0 - $1.1) }
        guard totalSlack > 0 else { return Result(widths: floors, overflowing: false) }
        let excess = naturalTotal - availableWidth
        let shrinkRatio = min(1, excess / totalSlack)
        let widths = zip(targetWidths, floors).map { target, floor in
            target - (target - floor) * shrinkRatio
        }
        return Result(widths: widths, overflowing: false)
    }
}
