import AppKit
import SwiftUI

// The sidebar's top row: the All / Needs you / Active (N) filter and its icon buttons.
//
// Trigger (owner report 2026-11-13, "we still have this issue with buttons"; capture
// /tmp/owner-shots/sidebar-top.png): at the sidebar's real minimum width (258 pt; the capture is a
// downscale) the three icon buttons after the filter ran past the sidebar's right edge and the last
// one sat on the divider beside "Inbox". Mechanism: the old row was a spacer, a Picker that takes
// any proposed width (the system segmented control cannot go below about 267 pt) and three fixed
// icons, so nothing asked whether the row fits. An earlier fix here (db7a5703a) stacked the icons
// on a second row and collapsed the filter to a pop-up, which hid "Needs you" and the Active count.
//
// Rules now, at 258 pt and wider: ONE row; all three filter segments visible, including
// "Active (128)"; the icon buttons inside the trailing inset, each with a 24 pt hit frame. The
// filter is a compact segmented control of its own that tightens its segment padding, then shortens
// "Active (128)" to "Active 128" (the full text stays the VoiceOver label), and only below the
// minimum falls back to a pop-up. Fitting is decided by ViewThatFits over whole rows, so no
// measurement is repeated or cached by hand.

struct SidebarFilterOption<S: Hashable> {
    let value: S
    let label: String
    let id: String
    /// Visual text for the tightest tier; the VoiceOver label stays `label`.
    var shortLabel: String? = nil
}

extension View {
    /// Every sidebar header icon button gets the same 24 pt hit frame.
    func sidebarIconHit() -> some View {
        frame(width: SidebarFilterMetrics.iconHit, height: SidebarFilterMetrics.iconHit)
            .contentShape(Rectangle())
    }
}

enum SidebarFilterMetrics {
    static let inset: CGFloat = 10
    static let iconHit: CGFloat = 24
    static let iconGap: CGFloat = 4
    static let filterGap: CGFloat = 6
    static let vPad: CGFloat = 5
}

/// Test seam: when `sink` is set, the header's pieces report their frames (window coordinates).
/// nil in production, where the probe view does nothing.
enum SidebarFilterProbe {
    nonisolated(unsafe) static var sink: ((String, CGRect) -> Void)?
}

private struct FrameProbe: NSViewRepresentable {
    let name: String
    func makeNSView(context: Context) -> NSView { ProbeView(name: name) }
    func updateNSView(_ nsView: NSView, context: Context) {}
    private final class ProbeView: NSView {
        let name: String
        init(name: String) { self.name = name; super.init(frame: .zero) }
        required init?(coder: NSCoder) { fatalError() }
        override func layout() {
            super.layout()
            guard let sink = SidebarFilterProbe.sink else { return }
            sink(name, convert(bounds, to: nil))
        }
    }
}

extension View {
    fileprivate func probed(_ name: String) -> some View { background(FrameProbe(name: name)) }
}

/// The compact segmented control. `padding` is each segment's horizontal padding.
struct CompactSegmentedFilter<S: Hashable>: View {
    @Binding var selection: S
    let options: [SidebarFilterOption<S>]
    let padding: CGFloat
    let short: Bool

    var body: some View {
        HStack(spacing: 0) {
            ForEach(options.indices, id: \.self) { i in
                let o = options[i]
                let on = o.value == selection
                Button { selection = o.value } label: {
                    Text(short ? (o.shortLabel ?? o.label) : o.label)
                        .font(.system(size: 12, weight: on ? .semibold : .regular))
                        .lineLimit(1).fixedSize()
                        .padding(.horizontal, padding)
                        .frame(height: 22)
                        .background { if on { RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.18)) } }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(o.label)
                .accessibilityAddTraits(on ? [.isButton, .isSelected] : [.isButton])
                .accessibilityIdentifier(o.id)
            }
        }
        .padding(1)
        .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.07)))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Sidebar filter")
        .accessibilityIdentifier("commandcenter.sidebar.filter")
        .probed("filter")
    }
}

struct SidebarFilterHeader<S: Hashable, Trailing: View>: View {
    @Binding var selection: S
    let options: [SidebarFilterOption<S>]
    @ViewBuilder var trailing: () -> Trailing

    private func row<F: View>(_ filter: F) -> some View {
        HStack(spacing: SidebarFilterMetrics.filterGap) {
            filter
            Spacer(minLength: 0)
            HStack(spacing: SidebarFilterMetrics.iconGap) { trailing() }
                .fixedSize()
                .probed("trailing")
        }
    }

    /// Widest that fits wins: regular padding, tight padding, the short Active label, and only when
    /// even that cannot fit (below the 258 pt minimum) a pop-up that shows the current choice.
    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(CompactSegmentedFilter(selection: $selection, options: options, padding: 8, short: false))
            row(CompactSegmentedFilter(selection: $selection, options: options, padding: 5, short: false))
            row(CompactSegmentedFilter(selection: $selection, options: options, padding: 4, short: true))
            row(Picker("Sidebar filter", selection: $selection) {
                ForEach(options.indices, id: \.self) { i in
                    Text(options[i].label).tag(options[i].value).accessibilityIdentifier(options[i].id)
                }
            }
            .pickerStyle(.menu).labelsHidden().fixedSize()
            .accessibilityIdentifier("commandcenter.sidebar.filter")
            .probed("filter"))
            // Nothing fits (the 58 pt collapsed width): show no header rather than a clipped one.
            Color.clear.frame(height: SidebarFilterMetrics.iconHit)
        }
        // Overflow (only below the minimum width) runs off the trailing edge, never off the leading one.
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, SidebarFilterMetrics.inset)
        .padding(.vertical, SidebarFilterMetrics.vPad)
    }
}

/// Snapshot and test host: the real header with the same Button / Menu kinds and the same 24 pt hit
/// frame the real sidebar uses, on a sidebar-colored backdrop, at a fixed column width.
struct SidebarFilterHeaderPreview: View {
    enum Choice: Hashable { case all, attention, active }
    let width: CGFloat
    let activeCount: Int
    @State private var choice: Choice = .all
    var body: some View {
        SidebarFilterHeader(selection: $choice, options: [
            SidebarFilterOption(value: Choice.all, label: "All", id: "p.all"),
            SidebarFilterOption(value: Choice.attention, label: "Needs you", id: "p.attention"),
            SidebarFilterOption(value: Choice.active, label: "Active (\(activeCount))", id: "p.active",
                                shortLabel: "Active \(activeCount)"),
        ]) {
            Button {} label: { Image(systemName: "rectangle.3.group") }
                .accessibilityLabel("Workspaces").sidebarIconHit()
            Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                .menuStyle(.borderlessButton).fixedSize()
                .accessibilityLabel("Sidebar options").sidebarIconHit()
        }
        .buttonStyle(.borderless).font(.body)
        .frame(width: width)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}
