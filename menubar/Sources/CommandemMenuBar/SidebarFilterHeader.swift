import AppKit
import SwiftUI

// The sidebar's top row: the All / Waiting / Active (N) filter and its icon buttons.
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
// minimum falls back to a pop-up. Only the filter changes fitting tier; the trailing controls keep
// one persistent structural owner while the sidebar resizes.

struct SidebarFilterOption<S: Hashable> {
    let value: S
    let label: String
    let id: String
    /// Visual text for the tightest tier; the VoiceOver label stays `label`.
    var shortLabel: String? = nil
    /// Full words with compact count punctuation; used before abbreviating words.
    var compactLabel: String? = nil
    /// Count is separate from visual text; label remains the full accessibility label.
    var count: Int? = nil
    /// SF Symbol for the icon tiers. nil keeps the text-only tiers (the "All" segment).
    var icon: String? = nil
    /// The one word shown beside the icon when the row is wide; icon and count only when narrow.
    var word: String? = nil
}

/// How much of an iconed segment is drawn. `.classic` is the text-only tiers; the other two apply
/// only to options that carry an `icon`. The header tries them widest first and takes the first
/// that fits, so a word is never truncated and never overlaps a neighbor.
enum SidebarFilterDetail { case classic, iconWordCount, iconCount }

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
    // Below this content width even the popup plus the two hit targets cannot fit.
    static let minimumVisibleContentWidth: CGFloat = 160
}

private struct SidebarFilterHeaderVisibleKey: EnvironmentKey {
    static let defaultValue = true
}

extension EnvironmentValues {
    var sidebarFilterHeaderVisible: Bool {
        get { self[SidebarFilterHeaderVisibleKey.self] }
        set { self[SidebarFilterHeaderVisibleKey.self] = newValue }
    }
}

/// Test seam: when `sink` is set, the header's pieces report their frames (window coordinates).
/// nil in production, where the probe view does nothing.
enum SidebarFilterProbe {
    nonisolated(unsafe) static var sink: ((String, CGRect) -> Void)?
    /// Passive same-Text-value receipt; tests must correlate the selected native frame.
    nonisolated(unsafe) static var captionSink: ((String, String, CGRect) -> Void)?
}

private struct FrameProbe: NSViewRepresentable {
    let name: String
    var optionID: String? = nil
    var caption: String? = nil
    @Environment(\.sidebarFilterHeaderVisible) private var visible
    func makeNSView(context: Context) -> NSView { ProbeView(name: name, visible: visible, optionID: optionID, caption: caption) }
    func updateNSView(_ nsView: NSView, context: Context) {
        guard let probe = nsView as? ProbeView else { return }
        probe.visible = visible
        probe.optionID = optionID; probe.caption = caption
        probe.needsLayout = true
    }
    private final class ProbeView: NSView {
        let name: String
        var visible: Bool
        var optionID: String?, caption: String?
        init(name: String, visible: Bool, optionID: String?, caption: String?) {
            self.name = name; self.visible = visible; self.optionID = optionID; self.caption = caption
            super.init(frame: .zero)
        }
        required init?(coder: NSCoder) { fatalError() }
        override func layout() {
            super.layout()
            guard SidebarFilterProbe.sink != nil || SidebarFilterProbe.captionSink != nil else { return }
            let frame = visible ? convert(bounds, to: nil) : .zero
            SidebarFilterProbe.sink?(name, frame)
            if visible, window != nil, frame.width > 0, frame.height > 0,
               let optionID, let caption {
                SidebarFilterProbe.captionSink?(optionID, caption, frame)
            }
        }
    }
}

extension View {
    fileprivate func probed(_ name: String, optionID: String? = nil, caption: String? = nil) -> some View {
        background(FrameProbe(name: name, optionID: optionID, caption: caption))
    }
}

/// The compact segmented control. `padding` is each segment's horizontal padding.
struct CompactSegmentedFilter<S: Hashable>: View {
    @Binding var selection: S
    let options: [SidebarFilterOption<S>]
    let padding: CGFloat
    let short: Bool
    var compact = false
    var detail: SidebarFilterDetail = .classic

    var body: some View {
        HStack(spacing: 0) {
            ForEach(options.indices, id: \.self) { i in
                let o = options[i]
                let on = o.value == selection
                let caption = o.count != nil
                    ? (short ? (o.shortLabel ?? o.compactLabel ?? o.label) : (o.compactLabel ?? o.label))
                    : (compact ? (o.compactLabel ?? o.label) : (short ? (o.shortLabel ?? o.label) : o.label))
                let iconed = detail != .classic && o.icon != nil
                Button { selection = o.value } label: {
                    HStack(spacing: 3) {
                        if iconed, let icon = o.icon {
                            Image(systemName: icon)
                                .font(.system(size: 11, weight: on ? .semibold : .regular))
                                .fixedSize()
                            if detail == .iconWordCount {
                                Text(o.word ?? caption)
                                    .font(.system(size: 12, weight: on ? .semibold : .regular))
                                    .lineLimit(1).fixedSize()
                            }
                        } else {
                            Text(caption)
                                .font(.system(size: 12, weight: on ? .semibold : .regular))
                                .lineLimit(1).fixedSize()
                        }
                        if let count = o.count, count > 0 {
                            ProjectUnreadBadge(count: count, density: .expanded, maximum: nil)
                                .fixedSize()
                                .probed("count.\(i)", optionID: o.id + ".count", caption: String(count))
                        }
                    }
                        .padding(.horizontal, padding)
                        .frame(height: 22)
                        .background { if on { RoundedRectangle(cornerRadius: 5).fill(Color.primary.opacity(0.18)) } }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(o.label)
                .accessibilityLabel(o.label)
                .accessibilityAddTraits(on ? [.isButton, .isSelected] : [.isButton])
                .accessibilityIdentifier(o.id)
                .probed("segment.\(i)", optionID: o.id,
                        caption: iconed ? "[\(o.icon ?? "")]" + (detail == .iconWordCount ? " \(o.word ?? caption)" : "") : caption)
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

    /// Only the filter changes identity between fitting tiers. The actual Workspaces button
    /// stays in one structural location so an open popover and pending selection keep their owner.
    private var fittingFilter: some View {
        ViewThatFits(in: .horizontal) {
            if options.contains(where: { $0.icon != nil }) {
                // Wide: icon, word and count. Narrow: icon and count. Widest first; the first that
                // fits wins, so nothing is ever truncated or overlapped.
                CompactSegmentedFilter(selection: $selection, options: options, padding: 8, short: false, detail: .iconWordCount)
                CompactSegmentedFilter(selection: $selection, options: options, padding: 4, short: false, detail: .iconWordCount)
                CompactSegmentedFilter(selection: $selection, options: options, padding: 8, short: false, detail: .iconCount)
                CompactSegmentedFilter(selection: $selection, options: options, padding: 4, short: false, detail: .iconCount)
            }
            CompactSegmentedFilter(selection: $selection, options: options, padding: 8, short: false)
            CompactSegmentedFilter(selection: $selection, options: options, padding: 5, short: false)
            CompactSegmentedFilter(selection: $selection, options: options, padding: 2, short: false, compact: true)
            if options.contains(where: { $0.count != nil }) {
                // Capsules already carry their own padding. At the minimum width,
                // tighten the extra segment inset before shortening any words.
                CompactSegmentedFilter(selection: $selection, options: options, padding: 1, short: false, compact: true)
                CompactSegmentedFilter(selection: $selection, options: options, padding: 2, short: true)
            }
            CompactSegmentedFilter(selection: $selection, options: options, padding: 4, short: true)
            Picker("Sidebar filter", selection: $selection) {
                ForEach(options.indices, id: \.self) { i in
                    Text(options[i].label).tag(options[i].value).accessibilityIdentifier(options[i].id)
                }
            }
            .pickerStyle(.menu).labelsHidden().fixedSize()
            .accessibilityIdentifier("commandcenter.sidebar.filter")
            .probed("filter")
        }
    }

    private var row: some View {
        // The icons stay next to the filter at every sidebar width; the free
        // space goes after the group, not between the filter and the icons
        // (owner report 2026-11-18: a wider sidebar pushed the icons away).
        HStack(spacing: SidebarFilterMetrics.filterGap) {
            fittingFilter
            HStack(spacing: SidebarFilterMetrics.iconGap) { trailing() }
                .fixedSize()
                .probed("trailing")
            Spacer(minLength: 0)
        }
    }

    var body: some View {
        // A fitting candidate can disappear while retaining its State. Keeping the row outside
        // every fitter prevents that provisional disappearance from cancelling workspace work.
        GeometryReader { geometry in
            let visible = geometry.size.width >= SidebarFilterMetrics.minimumVisibleContentWidth
            row
                .environment(\.sidebarFilterHeaderVisible, visible)
                .frame(width: geometry.size.width, height: SidebarFilterMetrics.iconHit, alignment: .leading)
                .opacity(visible ? 1 : 0)
                .disabled(!visible)
                .allowsHitTesting(visible)
                .accessibilityHidden(!visible)
                .clipped()
        }
        .frame(height: SidebarFilterMetrics.iconHit)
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
            SidebarFilterOption(value: Choice.attention, label: "Waiting on you (\(activeCount))", id: "p.attention",
                                shortLabel: "Waiting", compactLabel: "Waiting", count: activeCount,
                                icon: BucketLabel.attention.icon, word: BucketLabel.attention.short),
            SidebarFilterOption(value: Choice.active, label: "Active (\(activeCount))", id: "p.active",
                                shortLabel: "Active", compactLabel: "Active", count: activeCount,
                                icon: BucketLabel.active.icon, word: BucketLabel.active.short),
        ]) {
            Button {} label: { Image(systemName: "rectangle.3.group") }
                .accessibilityLabel("Workspaces").sidebarIconHit().probed("workspaces")
            Menu { Button("Browse files") {} } label: { Image(systemName: "slider.horizontal.3") }
                .menuStyle(.borderlessButton).fixedSize()
                .accessibilityLabel("Sidebar options").sidebarIconHit().probed("options")
        }
        .buttonStyle(.borderless).font(.body)
        .frame(width: width)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}
