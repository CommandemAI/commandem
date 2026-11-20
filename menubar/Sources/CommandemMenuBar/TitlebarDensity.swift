import SwiftUI

// Title-bar density: how much of the accessory row's three groups is shown at
// the current window and sidebar width.
//
// Trigger: a live capture at 1080pt showed the Home icon drawn over the photo
// and split icons. Evidence: the left group is right-aligned to the sidebar
// edge (about 304pt) while the center group is centered on the WINDOW and is
// about 520pt wide, so its left edge (about 275pt) sat inside the left group.
// Mechanism: TitlebarBarAccessory.layout() placed each group independently and
// never checked them against each other. Change: placement is now solved by
// TitlebarPlacement.solve, which walks the density levels from fullest to most
// compact and takes the first one where no group touches another. The levels
// drop things in priority order: tighter spacing, a narrower search pill, an
// icon-only search pill, then the split and image buttons (still reachable
// from the palette and Cmd-\), then the stage shortcuts (still in the overflow
// menu and the palette).

/// Ordered fullest to most compact. Raw values are the walk order.
enum TitlebarDensity: Int, CaseIterable, Comparable {
    case full, tight, narrowPill, iconPill, noPaneButtons, noStageButtons

    static func < (a: Self, b: Self) -> Bool { a.rawValue < b.rawValue }

    var leadingSpacing: CGFloat { self >= .tight ? 8 : 14 }
    var centerSpacing: CGFloat { self >= .tight ? 6 : 10 }
    /// nil means the search pill collapses to a single magnifier icon.
    var pillWidth: CGFloat? {
        switch self {
        case .full, .tight: 320
        case .narrowPill: 190
        default: nil
        }
    }
    var showsPaneButtons: Bool { self < .noPaneButtons }
    var showsStageButtons: Bool { self < .noStageButtons }
}

private struct TitlebarDensityKey: EnvironmentKey {
    static let defaultValue: TitlebarDensity = .full
}

extension EnvironmentValues {
    var titlebarDensity: TitlebarDensity {
        get { self[TitlebarDensityKey.self] }
        set { self[TitlebarDensityKey.self] = newValue }
    }
}

/// Injects the chosen density into one hosted group.
struct TitlebarDensityScope<Content: View>: View {
    var density: TitlebarDensity
    var content: Content
    var body: some View { content.environment(\.titlebarDensity, density) }
}

/// The leading or center HStack, with the spacing the density asks for.
struct TitlebarDensityStack<Content: View>: View {
    enum Kind { case leading, center }
    @Environment(\.titlebarDensity) private var density
    var kind: Kind
    @ViewBuilder var content: () -> Content
    var body: some View {
        HStack(spacing: kind == .leading ? density.leadingSpacing : density.centerSpacing) {
            content()
        }
    }
}

/// Split, image and sidebar toggle. Extracted from CommandemWindow so the
/// geometry test measures the real buttons, and so the window body does not
/// grow (type-check ceiling).
struct TitlebarLeadingCluster: View {
    @Environment(\.titlebarDensity) private var density
    var sidebarCollapsed: Bool
    var secondPaneShowing: Bool
    var paneSplitVertical: Bool
    var splitDisabled: Bool
    var toggleSecondPane: () -> Void
    var openImage: () -> Void
    var toggleSidebar: () -> Void

    var body: some View {
        TitlebarDensityStack(kind: .leading) {
            // The 58pt compact rail has room for one title-bar control. Pane
            // actions remain available through Cmd-\\ and the palette.
            if !sidebarCollapsed && density.showsPaneButtons {
                Button { toggleSecondPane() } label: {
                    Image(systemName: secondPaneShowing
                          ? "rectangle"
                          : (paneSplitVertical ? "rectangle.split.1x2" : "rectangle.split.2x1"))
                }
                .help(secondPaneShowing
                      ? "Close the second pane"
                      : "Split: open the current project with its own toolbar")
                .disabled(splitDisabled)
                Button { openImage() } label: { Image(systemName: "photo") }
                    .help("Open an image in the second pane (preview / analyze)")
            }
            Button { toggleSidebar() } label: { Image(systemName: "sidebar.left") }
                .help(sidebarCollapsed
                      ? "Show current sidebar (names and status)"
                      : "Use condensed sidebar (icons only)")
        }
        .buttonStyle(.borderless).font(.body).foregroundStyle(.secondary)
    }
}

/// One placement of the three groups, in container x (window x minus inset).
struct TitlebarPlacement: Equatable {
    var density: TitlebarDensity
    var leftX: CGFloat
    var centerX: CGFloat
    var rightX: CGFloat

    static let gap: CGFloat = 8
    static let sidebarInnerMargin: CGFloat = 14
    static let rightMargin: CGFloat = 14
    static let leftMargin: CGFloat = 6

    /// leftWidth and centerWidth are the measured natural widths at a density.
    static func solve(windowWidth w: CGFloat, inset: CGFloat, sidebarEdge: CGFloat,
                      rightWidth: CGFloat,
                      leftWidth: (TitlebarDensity) -> CGFloat,
                      centerWidth: (TitlebarDensity) -> CGFloat) -> TitlebarPlacement {
        let rightX = (w - rightMargin - inset) - rightWidth
        func place(_ d: TitlebarDensity) -> TitlebarPlacement {
            let lw = leftWidth(d), cw = centerWidth(d)
            let leftX = max(leftMargin, (sidebarEdge - sidebarInnerMargin - inset) - lw)
            let centerX = (w / 2 - inset) - cw / 2
            return TitlebarPlacement(density: d, leftX: leftX, centerX: centerX, rightX: rightX)
        }
        for d in TitlebarDensity.allCases {
            let p = place(d)
            let leftEnd = p.leftX + leftWidth(d)
            if leftEnd + gap <= p.centerX, p.centerX + centerWidth(d) + gap <= rightX { return p }
        }
        // Nothing fits even at the most compact level: slide the center group
        // off-center rather than draw it over a neighbor.
        var p = place(.noStageButtons)
        let leftEnd = p.leftX + leftWidth(p.density)
        p.centerX = max(leftEnd + gap, min(p.centerX, rightX - gap - centerWidth(p.density)))
        return p
    }
}
