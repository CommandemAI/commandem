import SwiftUI

// The Admiral panel's three sizes and two dock sides (Missions m-dba62cfd and
// the 2026-11-27 owner decision): STRIP (today's side pane, about 400pt, full
// height; the default), PANE (about half the work area) and WHOLE AREA (the
// detail column, sidebar kept). The tiny mini strip is gone: a saved "mini"
// (or the old "pane", which was today's side pane) reads as Strip. The panel
// docks on the right (today's default) or the left. Pure parts first so tests
// pin the cycle, Escape, layout and persistence; the views below are kept in
// their own types, outside CommandemWindow (its body is at the type-check
// ceiling).

enum AdmiralPanelSize: String, CaseIterable, Equatable {
    /// Today's side pane, renamed. Stored value "strip".
    case strip
    /// About half the work area. Stored value "half" (never "pane": an old
    /// saved "pane" meant the strip, and a stored word must not change meaning).
    case half
    /// The whole detail column.
    case wide

    /// Reads a stored value, migrating the retired sizes: "mini" and the old
    /// "pane" (today's side pane) both read as Strip. nil for anything else.
    static func stored(_ raw: String?) -> AdmiralPanelSize? {
        switch raw {
        case "strip", "mini", "pane": return .strip
        case "half": return .half
        case "wide": return .wide
        default: return nil
        }
    }

    /// Cycle order for the size control and the shortcut: strip, pane, whole area, strip.
    var next: AdmiralPanelSize {
        switch self {
        case .strip: return .half
        case .half: return .wide
        case .wide: return .strip
        }
    }

    /// One size down for Escape: whole area to pane, pane to strip; the strip
    /// has nothing below it and closes.
    var smaller: AdmiralPanelSize? {
        switch self {
        case .wide: return .half
        case .half: return .strip
        case .strip: return nil
        }
    }

    var title: String {
        switch self {
        case .strip: return "Strip"
        case .half: return "Pane"
        case .wide: return "Whole area"
        }
    }

    var systemImage: String {
        switch self {
        case .strip: return "rectangle.rightthird.inset.filled"
        case .half: return "rectangle.righthalf.inset.filled"
        case .wide: return "rectangle.inset.filled"
        }
    }
}

/// Which edge of the work area the panel docks to.
enum AdmiralPanelSide: String, CaseIterable, Equatable {
    case right, left

    static func stored(_ raw: String?) -> AdmiralPanelSide? { raw.flatMap(AdmiralPanelSide.init(rawValue:)) }

    var title: String { self == .right ? "Dock right" : "Dock left" }
    /// The option name inside the layout menu's "Dock side" section.
    var shortTitle: String { self == .right ? "Right" : "Left" }
    /// Hide arrow: points toward the docked edge, into the bar (the drawer slides off that way).
    var hideSystemImage: String { self == .right ? "arrow.right.to.line" : "arrow.left.to.line" }
    /// Sidebar glyphs: the arrows read as "slide away", and these differ from the three size glyphs.
    var systemImage: String { self == .right ? "sidebar.right" : "sidebar.left" }
    /// The edge the panel's content faces away from (where its edge line draws).
    var innerEdge: Edge.Set { self == .right ? .leading : .trailing }
    var alignment: Alignment { self == .right ? .trailing : .leading }
    var innerAlignment: Alignment { self == .right ? .leading : .trailing }
    var moveEdge: Edge { self == .right ? .trailing : .leading }
    /// +1 when dragging the inner edge toward the panel's own side makes it narrower.
    var dragSign: Double { self == .right ? -1 : 1 }
    var shadowX: CGFloat { self == .right ? -2 : 2 }
}

/// The remembered defaults: the last size and side the owner chose in ANY
/// window. A window with no saved choice of its own (its scene id did not
/// survive a relaunch, or it is new) opens with these, and the Settings
/// pickers write them. Written only when a choice changes.
enum AdmiralPanelPrefs {
    static let lastSizeKey = "commandem.admiralPanel.last.size"
    static let lastSideKey = "commandem.admiralPanel.last.side"
    /// Posted (object: nothing) when Settings changes a default, so open panels adopt it.
    static let defaultsChanged = Notification.Name("commandem.admiralPanel.defaultsChanged")
}

/// What each size lays out. Pure: width of the panel and which regions show.
struct AdmiralPanelLayout: Equatable {
    static let wideSideWidth: Double = 340
    /// Below this the wide layout stacks the side column under the chat.
    static let wideSideBySideMinimum: Double = 700
    /// The pane size's share of the work area.
    static let halfShare: Double = 0.5

    /// nil means "fill the work area".
    let width: Double?
    let showsChat: Bool
    let showsSteps: Bool
    let showsEscalations: Bool
    let sideBySide: Bool
    let resizable: Bool

    static func make(size: AdmiralPanelSize, paneWidth: Double, containerWidth: Double) -> AdmiralPanelLayout {
        switch size {
        case .strip:
            return AdmiralPanelLayout(width: min(AdmiralPanelState.maxWidth, max(AdmiralPanelState.minWidth, paneWidth)),
                                      showsChat: true, showsSteps: true, showsEscalations: true,
                                      sideBySide: false, resizable: true)
        case .half:
            let w = min(max(AdmiralPanelState.minWidth, (containerWidth * halfShare).rounded()), max(AdmiralPanelState.minWidth, containerWidth))
            return AdmiralPanelLayout(width: w, showsChat: true, showsSteps: true, showsEscalations: true,
                                      sideBySide: false, resizable: false)
        case .wide:
            return AdmiralPanelLayout(width: nil, showsChat: true, showsSteps: true, showsEscalations: true,
                                      sideBySide: containerWidth >= wideSideBySideMinimum, resizable: false)
        }
    }
}

/// The three-way size control in the panel header, plus the dock side.
struct AdmiralSizeControl: View {
    let size: AdmiralPanelSize
    let setSize: (AdmiralPanelSize) -> Void
    var side: AdmiralPanelSide = .right
    var setSide: (AdmiralPanelSide) -> Void = { _ in }
    /// Pop out into its own window (nil hides the button and the menu item).
    var popOut: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 2) {
            // One menu: the size choices with a check on the current one, then the dock side.
            Menu {
                Section("Size") {
                    ForEach(AdmiralPanelSize.allCases, id: \.self) { s in
                        Button { setSize(s) } label: { menuCheck(s.title, selected: s == size) }
                            .accessibilityLabel(s.title)
                            .accessibilityIdentifier("admiral.panel.size.\(s.rawValue)")
                    }
                }
                Section("Dock side") {
                    ForEach(AdmiralPanelSide.allCases, id: \.self) { d in
                        Button { setSide(d) } label: { menuCheck(d.shortTitle, selected: d == side) }
                            .accessibilityIdentifier("admiral.panel.side.\(d.rawValue)")
                    }
                }
                if let popOut {
                    Divider()
                    Button("Pop out", action: popOut).accessibilityIdentifier("admiral.panel.popout.menu")
                }
            } label: { Image(systemName: size.systemImage) }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                .foregroundStyle(Color.accentColor)
                .accessibilityLabel("Panel layout")
                .accessibilityIdentifier("admiral.panel.layout.menu")
                .probeLayoutFrame("admiral.panel.layout.menu")
                .help("Panel layout: \(size.title), \(side.title). Cmd-Option-. cycles the size")
            if let popOut { PopOutButton(kind: .admiral, action: popOut) }
        }
        .accessibilityIdentifier("admiral.panel.size")
    }
}

/// The panel's leading edge line. A bare Divider in an overlay has no stack
/// axis and drew a horizontal rule through the middle of the panel.
struct AdmiralEdgeLine: View {
    @Environment(\.displayScale) private var displayScale
    var body: some View {
        // The Admiral's edge is the theme accent, so the panel reads as the
        // Admiral's own surface in every theme.
        // One crisp hairline: a single device pixel wide, low-opacity accent, no glow.
        Rectangle().fill(Color.accentColor.opacity(0.35)).frame(width: 1 / max(1, displayScale)).frame(maxHeight: .infinity)
            .accessibilityHidden(true)
    }
}
