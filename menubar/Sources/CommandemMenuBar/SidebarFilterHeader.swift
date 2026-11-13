import SwiftUI

// The sidebar's top row: the All / Needs you / Active (N) filter and its three icon buttons.
//
// Trigger (owner report 2026-11-13, "we still have this issue with buttons"): in a ~225 pt
// sidebar the segmented control started flush against the window edge and the icons were
// squeezed against it. Mechanism: the old row was an HStack with a 6 pt spacer, a Picker that
// takes whatever width is proposed, and three fixed-size icons, inside a 38 pt-high frame. Nothing
// in it ever asked "does this fit?", so a narrower sidebar or a wider "Active (123)" label
// simply squeezed the picker and overflowed the column. No earlier attempt touched this row:
// 0e8fcbbb7 only moved it into the sidebar, c57d86a4f fixed the title-bar height (verified at one
// window width), b81816761 fixed the update banner. Fix: a Layout that measures the picker and the
// icon group and either puts them in one row with real insets, or stacks them in two rows when
// one row cannot fit. Nothing is shrunk below its intrinsic width and no label is truncated.

struct SidebarFilterOption<S: Hashable> {
    let value: S
    let label: String
    let id: String
}

/// Pure placement, so tests can state the rules without a window.
enum SidebarFilterPlacement {
    static let inset: CGFloat = 10
    static let gap: CGFloat = 8
    static let rowGap: CGFloat = 4
    static let vPad: CGFloat = 5

    struct Result: Equatable {
        var picker: CGRect
        var trailing: CGRect
        var size: CGSize
        var stacked: Bool
    }

    static func place(width: CGFloat, picker: CGSize, trailing: CGSize) -> Result {
        let avail = max(0, width - 2 * inset)
        if picker.width + gap + trailing.width <= avail {
            let h = max(picker.height, trailing.height)
            return Result(
                picker: CGRect(x: inset, y: vPad + (h - picker.height) / 2, width: picker.width, height: picker.height),
                trailing: CGRect(x: width - inset - trailing.width, y: vPad + (h - trailing.height) / 2,
                                 width: trailing.width, height: trailing.height),
                size: CGSize(width: width, height: h + 2 * vPad), stacked: false)
        }
        // Two rows. The picker keeps its intrinsic width unless even that exceeds the row.
        let pw = min(picker.width, avail)
        let h2 = picker.height + rowGap + trailing.height
        return Result(
            picker: CGRect(x: inset, y: vPad, width: pw, height: picker.height),
            trailing: CGRect(x: width - inset - trailing.width, y: vPad + picker.height + rowGap,
                             width: trailing.width, height: trailing.height),
            size: CGSize(width: width, height: h2 + 2 * vPad), stacked: true)
    }
}

struct SidebarFilterLayout: Layout {
    /// Test hook: receives [picker, trailing] frames from every placement. nil in production.
    nonisolated(unsafe) static var placementProbe: (([CGRect], Bool) -> Void)?

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard subviews.count == 2 else { return .zero }
        let w = proposal.width ?? 320
        let r = SidebarFilterPlacement.place(width: w,
                                             picker: subviews[0].sizeThatFits(ProposedViewSize(width: max(0, w - 2 * SidebarFilterPlacement.inset), height: nil)),
                                             trailing: subviews[1].sizeThatFits(.unspecified))
        return CGSize(width: w, height: r.size.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard subviews.count == 2 else { return }
        let r = SidebarFilterPlacement.place(width: bounds.width,
                                             picker: subviews[0].sizeThatFits(ProposedViewSize(width: max(0, bounds.width - 2 * SidebarFilterPlacement.inset), height: nil)),
                                             trailing: subviews[1].sizeThatFits(.unspecified))
        subviews[0].place(at: CGPoint(x: bounds.minX + r.picker.minX, y: bounds.minY + r.picker.minY),
                          proposal: ProposedViewSize(width: r.picker.width, height: r.picker.height))
        subviews[1].place(at: CGPoint(x: bounds.minX + r.trailing.minX, y: bounds.minY + r.trailing.minY),
                          proposal: ProposedViewSize(width: r.trailing.width, height: r.trailing.height))
        Self.placementProbe?([r.picker.offsetBy(dx: bounds.minX, dy: bounds.minY),
                              r.trailing.offsetBy(dx: bounds.minX, dy: bounds.minY)], r.stacked)
    }
}

struct SidebarFilterHeader<S: Hashable, Trailing: View>: View {
    @Binding var selection: S
    let options: [SidebarFilterOption<S>]
    @ViewBuilder var trailing: () -> Trailing

    private func choices() -> some View {
        ForEach(options.indices, id: \.self) { i in
            Text(options[i].label).tag(options[i].value)
                .accessibilityIdentifier(options[i].id)
        }
    }

    /// Three tiers, widest that fits wins (ViewThatFits is given the row width by the layout):
    /// the normal segmented control; the same control at small size; a pop-up showing the current
    /// choice. The segmented control cannot shrink below its intrinsic width (measured: 267 pt, 291 pt
    /// with a three-digit count), which is wider than the 258 pt sidebar minimum, so squeezing it
    /// was never possible: it overflowed. A pop-up always fits and never truncates.
    private var picker: some View {
        ViewThatFits(in: .horizontal) {
            Picker("Sidebar filter", selection: $selection) { choices() }
                .pickerStyle(.segmented).labelsHidden()
            Picker("Sidebar filter", selection: $selection) { choices() }
                .pickerStyle(.segmented).labelsHidden().controlSize(.small)
            Picker("Sidebar filter", selection: $selection) { choices() }
                .pickerStyle(.menu).labelsHidden().fixedSize()
        }
        .accessibilityIdentifier("commandcenter.sidebar.filter")
    }

    var body: some View {
        SidebarFilterLayout {
            picker
            HStack(spacing: Space.sm) { trailing() }.fixedSize()
        }
    }
}

/// Snapshot and test host: the real header with the real three icon buttons' sizes and a
/// sidebar-colored backdrop, at a fixed column width.
struct SidebarFilterHeaderPreview: View {
    enum Choice: Hashable { case all, attention, active }
    let width: CGFloat
    let activeCount: Int
    @State private var choice: Choice = .all
    var body: some View {
        SidebarFilterHeader(selection: $choice, options: [
            SidebarFilterOption(value: Choice.all, label: "All", id: "p.all"),
            SidebarFilterOption(value: Choice.attention, label: "Needs you", id: "p.attention"),
            SidebarFilterOption(value: Choice.active, label: "Active (\(activeCount))", id: "p.active"),
        ]) {
            Image(systemName: "rectangle.3.group")
            Image(systemName: "folder")
            Image(systemName: "slider.horizontal.3")
        }
        .buttonStyle(.borderless).font(.body)
        .frame(width: width)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}
