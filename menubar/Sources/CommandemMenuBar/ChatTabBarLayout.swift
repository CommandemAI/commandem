import AppKit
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
    /// Width a chip spends on everything but its caption: leading pad 8,
    /// agent icon 14, gap 6, gap before the close button 4, close button 16,
    /// trailing pad 6.
    static let chipChromeWidth: CGFloat = 54
    /// Characters of caption a tab must always show before it overflows
    /// instead of shrinking (owner report 2026-11-25: tabs squeezed to (owner request)).
    static let readableCaptionCharacters = 11

    /// The minimum chip width, measured from the caption font the chip draws
    /// with (12pt system) over a wide-ish sample of `readableCaptionCharacters`
    /// characters, plus the chip chrome. Pure over the font, so a test can
    /// pin it; the result is about 120pt at the default font.
    static func readableMinWidth(font: NSFont = .systemFont(ofSize: 12),
                                 characters: Int = readableCaptionCharacters) -> CGFloat {
        let sample = String(repeating: "n", count: max(1, characters))
        let text = (sample as NSString).size(withAttributes: [.font: font]).width
        return ceil(chipChromeWidth + text)
    }

    /// Per-chip minimum width: a caption of `readableCaptionCharacters`
    /// characters stays readable. Below this, tabs overflow (scroll and the
    /// tab-search list) instead of shrinking further.
    static let defaultMinWidth: CGFloat = readableMinWidth()
    /// The SELECTED chip's minimum, a little wider so its caption survives
    /// when every other chip is at the floor.
    static let defaultSelectedMinWidth: CGFloat = defaultMinWidth + 16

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
