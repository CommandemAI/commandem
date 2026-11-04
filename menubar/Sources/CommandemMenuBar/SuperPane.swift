import SwiftUI

// WorkPane: working views that open as an elevated SUPER-PANE over the main
// window's detail area, the same presentation Home / Settings / Inbox use
// (sidebar stays, slide-down entrance via Motion.animation, Esc / the x close).
// The enum starts EMPTY: each conversion adds its case.
//
// WHY ONE ENUM: CommandemWindow.body sits at the Swift release type-check
// ceiling, so a converted view must not add a @State, a modifier or an
// overlay to it. One optional `workPane` state, one `if let` inside the
// EXISTING overlay closure and one switch (`workPaneBody`) serve every
// converted view, and "only one pane up at a time" holds by construction.
//
// RULE for leaving a pane: opening any other super-pane (Home, Settings, Week,
// Inbox, another work pane) closes it; selecting a project (sidebar, palette,
// a row inside the pane that navigates) closes it, like Home; Esc / the x close
// it. Unmounting cancels the view's `.task` polls.
//
// RECIPE to convert a view:
//   1. Add a case below with its title, SF Symbol and the existing
//      pendingWindowCommand string (keep it so saved shortcuts keep working).
//   2. In the view, take `paneHost: WorkPaneHost? = nil` (NOT an onClose
//      closure: see WorkPaneHost) and `private var inPane: Bool { paneHost != nil }`.
//      Where it called dismiss(), call `paneHost.close()` when inPane. When
//      inPane hide the view's own Done button and own title (the chrome owns
//      both) and replace any fixed `.frame(minWidth:idealWidth:...)` with
//      maxWidth/maxHeight .infinity.
//   3. The main window can be ~650pt wide beside the sidebar: wrap wide
//      content (toolbar rows, multi-column bodies) in
//      `.paneHorizontallyScrollable(minWidth:enabled: inPane)` so it scrolls
//      instead of pushing the pane past the window edge.
//   4. Keep polls in `.task` (cancelled when the pane unmounts), assign @State
//      only on change, reset per-view state in `.onDisappear`; no Timer or
//      Task outliving the view.
//   5. In CommandemWindow.swift: delete the `.sheet(isPresented:)` and its
//      `@State`; point every entry point (palette, onX callbacks) at
//      `openWorkPane(.case)`; the pendingWindowCommand route is automatic
//      through `WorkPane.forCommand`. Add the case to `workPaneBody`.
//   6. Nested sheets in the view attach to the main window; the pane stays
//      mounted beneath them.
//   7. Do NOT put an accessibilityIdentifier on a container: on a plain stack
//      it propagates to (and hides) the children's own identifiers, which the
//      live harness looks up. SuperPaneChrome's close button is
//      "workpane.close".
//   8. MEASURE IDLE RENDER RATE with RenderWatch before shipping: a list of
//      composed rows (e.g. a 1,500-row table) mounted in the main window must
//      sit near zero renders/s when nothing changes (see WorkPaneHost).
//   9. Snapshot case: render the view inside `SuperPaneChrome` at ~650x560 and
//      at a wide size. LiveSnapshot step: set
//      `model.pendingWindowCommand = case.command`, settle, capture, then
//      `pendingWindowCommand = WorkPane.closeCommand`.
//  10. Extend WorkPaneRoutingTests with the new case's entry points.
enum WorkPane: String, CaseIterable, Identifiable {
    // Cases are added by conversions, e.g.
    //   case monitor
    // with a matching arm in title, icon and command below.
    case _placeholderNeverPresented

    var id: String { rawValue }

    var title: String {
        switch self {
        case ._placeholderNeverPresented: return ""
        }
    }

    var icon: String {
        switch self {
        case ._placeholderNeverPresented: return "questionmark"
        }
    }

    /// The `model.pendingWindowCommand` string that opens this pane.
    var command: String {
        switch self {
        case ._placeholderNeverPresented: return "workPane:placeholder"
        }
    }

    static let closeCommand = "closeWorkPane"

    /// Every real pane; the compile-only placeholder is never routable.
    static var presentable: [WorkPane] { allCases.filter { $0 != ._placeholderNeverPresented } }

    static func forCommand(_ command: String) -> WorkPane? {
        presentable.first { $0.command == command }
    }

    /// What a project selection does while a pane is up: leave it, like Home.
    static func shouldDismiss(onSelection selection: String?, current: WorkPane?) -> Bool {
        selection != nil && current != nil
    }
}

/// Stable close handle handed to a pane's view INSTEAD of an `onClose` closure.
/// A closure property is never equal to its previous value, so every
/// CommandemWindow body evaluation (it re-evaluates about once a second) would
/// force the pane view's body, and with it every row, to re-render. A
/// reference that is the same instance each time compares equal, so SwiftUI
/// can skip the body. (Measured on the Plan pane prototype with the closure:
/// 45-47 PlanTableRow renders/s steady while idle; the reference variant is
/// the intended fix but its post-fix measurement was not obtained.)
@MainActor
final class WorkPaneHost {
    var close: () -> Void = {}
}

/// Header + surface shared by every work pane: Home's chrome (title row, x
/// close bound to Esc, hairline + shadow at the sidebar seam, slide-down).
struct SuperPaneChrome<Content: View>: View {
    let title: String
    let icon: String
    let onClose: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: icon).foregroundStyle(Color.accentColor)
                Text(title).font(.headline)
                Spacer()
                Button(action: onClose) {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
                }
                .buttonStyle(.borderless)
                .keyboardShortcut(.cancelAction)
                .accessibilityIdentifier("workpane.close")
                .help("Close \(title) (Esc)")
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
            Divider()
            content()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .themedSurface(.surface, fallback: .regularMaterial)
        .overlay(alignment: .leading) {
            Rectangle().fill(.black.opacity(0.12)).frame(width: 0.5)
        }
        .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
        .transition(.move(edge: .top).combined(with: .opacity))
        // No container-level accessibilityIdentifier: see the recipe, item 7.
    }
}

extension View {
    /// Scrolls `self` horizontally when the available width is below
    /// `minWidth` and fills the width otherwise (Spacers still expand), so a
    /// wide toolbar or multi-column body never pushes a pane past the window
    /// edge. With `enabled == false` it is a no-op (sheet / embedded use).
    @ViewBuilder
    func paneHorizontallyScrollable(minWidth: CGFloat, enabled: Bool = true,
                                    showsIndicators: Bool = true) -> some View {
        if enabled {
            ScrollView(.horizontal, showsIndicators: showsIndicators) {
                self.containerRelativeFrame(.horizontal, alignment: .leading) { width, _ in
                    max(width, minWidth)
                }
            }
        } else {
            self
        }
    }
}
