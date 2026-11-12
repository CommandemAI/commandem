import AppKit
import SwiftUI

/// Keep NavigationSplitView as the window root. Insets belong inside its
/// columns; wrapping the split shifts macOS's native titlebar material over
/// the project controls, and an outer split inset can cover those controls.
struct DemoWorkspaceDisclosure: View {
    enum Part { case whole, sidebar, detail }
    let part: Part
    #if DEBUG
    static let comparison = ProcessInfo.processInfo.environment["COMMANDEM_HARBOR_LAYOUT_COMPARISON"]
    #endif
    static var inColumns: Bool {
        guard SeededDemoWorkspace.active else { return false }
        #if DEBUG
        return comparison == nil || comparison == "production"
        #else
        return true
        #endif
    }
    var body: some View {
        HStack {
            if part != .detail {
                Label("Harbor · Demo workspace", systemImage: "theatermasks")
                    .font(.callout.weight(.semibold))
            }
            Spacer(minLength: 0)
            if part != .sidebar {
                Text(SeededDemoWorkspace.context?.simulation == nil
                    ? "Fictional projects · Real local planning and Git · Providers disabled"
                    : "Simulated agents · no provider usage")
                    .font(part == .whole ? .caption : .callout)
            }
        }
        .lineLimit(1)
        .padding(.horizontal, 14).padding(.vertical, 7)
        .background(Color.accentColor.opacity(0.12))
        #if DEBUG
        .background(HarborDisclosureFrameReader())
        #endif
    }
}
#if DEBUG
private final class HarborDisclosureRegionView: NSView {}
private struct HarborDisclosureFrameReader: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { HarborDisclosureRegionView() }
    func updateNSView(_ nsView: NSView, context: Context) {}
}
#endif
