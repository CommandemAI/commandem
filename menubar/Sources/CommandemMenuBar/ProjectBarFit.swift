import AppKit
import CoreGraphics
import SwiftUI

/// The width decision for the per-project toolbar (docs/design-toolbar-restructure.md,
/// FINAL v4). The bar renders once per open pane, so in a split it can be much
/// narrower than the window. Seven labelled buttons must never clip, overlap or
/// wrap, so the bar steps down through three modes and uses the widest that fits:
///
/// 1. `.full`: every button labelled.
/// 2. `.selectedLabel`: only the lit button keeps its label, the rest are icons.
/// 3. `.iconsOnly`: icons for all (tooltips and accessibility labels unchanged).
///
/// PURE: it works on measured widths, so the same function answers SwiftUI's
/// sizing question and decides how the chips are drawn, and a test can show the
/// fallback engage without a window.
enum ProjectBarFit {
    enum Mode: Equatable { case full, selectedLabel, iconsOnly }

    struct Chip: Equatable {
        /// The chip's width with its label.
        let labelled: CGFloat
        /// The chip's width as an icon alone.
        let iconOnly: CGFloat
        let selected: Bool
    }

    static func width(_ chips: [Chip], mode: Mode, spacing: CGFloat, insets: CGFloat) -> CGFloat {
        guard !chips.isEmpty else { return 0 }
        let sum = chips.reduce(CGFloat(0)) { acc, chip in
            switch mode {
            case .full: return acc + chip.labelled
            case .selectedLabel: return acc + (chip.selected ? chip.labelled : chip.iconOnly)
            case .iconsOnly: return acc + chip.iconOnly
            }
        }
        return sum + spacing * CGFloat(chips.count - 1) + insets
    }

    /// The widest mode that fits `available`. nil, infinite or NaN means
    /// unconstrained (full). If even icons do not fit, icons-only is returned:
    /// that is the floor, and the caller gives the bar layout priority so the
    /// title truncates before the buttons are squeezed.
    static func mode(chips: [Chip], spacing: CGFloat, insets: CGFloat, available: CGFloat?) -> Mode {
        guard let available, available.isFinite else { return .full }
        for mode in [Mode.full, .selectedLabel] where width(chips, mode: mode, spacing: spacing, insets: insets) <= available + 0.5 {
            return mode
        }
        return .iconsOnly
    }
}

extension ProjectBarFit {
    /// The most header width a project NAME may demand before the bar gives up
    /// labels (icons only) rather than squeeze it to "Ayes...".
    static let nameReserveCap: CGFloat = 96
    static let nameReserveFloor: CGFloat = 48

    /// The width reserved for the project name in the detail header: its own
    /// measured width (title2, bold) when short, capped so a very long name
    /// truncates once, instead of pushing the buttons to icons forever. The
    /// header HStack subtracts this and the other header controls' minimum
    /// widths from what the bar is proposed, so `mode` sees only what is left.
    static func nameReserve(for name: String) -> CGFloat {
        let font = NSFont.systemFont(ofSize: NSFont.preferredFont(forTextStyle: .title2).pointSize, weight: .bold)
        let width = ceil((name as NSString).size(withAttributes: [.font: font]).width) + 2
        return min(nameReserveCap, max(nameReserveFloor, width))
    }
}

extension View {
    /// Reserve a sensible minimum for the project name in the detail header
    /// (see `ProjectBarFit.nameReserve`).
    func projectTitleReserve(_ name: String) -> some View {
        frame(minWidth: ProjectBarFit.nameReserve(for: name), alignment: .leading)
    }
}
