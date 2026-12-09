import AppKit
import Observation
import SwiftUI

// Pane maximize controls (owner decision 2026-12-08).
//
// Trigger: with two panes side by side there was no way to give one the whole
// window short of closing the other. Mechanism: DraggableSplit only knew a
// fraction. Change: a pure layout state machine (PaneLayoutState), a debounced
// per-window persistence object, and small hover/strip views that
// DraggableSplit folds into its existing three-child tree (so no pane is
// re-homed and no chat tears down).

/// One of the two slots of a DraggableSplit.
enum PaneSlot: String, Equatable {
    case first, second

    var other: PaneSlot { self == .first ? .second : .first }

    /// The slot a pane marker id (`primary|P`, `second|P`, `companion|P`) lives in.
    init?(markerID: String) {
        switch markerID.split(separator: "|", maxSplits: 1).first {
        case "primary": self = .first
        case "second", "companion": self = .second
        default: return nil
        }
    }
}

/// The maximize state machine. Pure value type: every owner gesture is one
/// method, so the tests drive the same entry points the views call.
struct PaneLayoutState: Equatable {
    var maximized: PaneSlot?

    var isMaximized: Bool { maximized != nil }

    mutating func maximize(_ slot: PaneSlot) { maximized = slot }

    /// Restore button on the folded edge strip, or on the maximized pane.
    mutating func restore() { maximized = nil }

    /// Double-click on the divider restores both panes; a no-op when neither is
    /// maximized (a plain double-click must not change a normal split).
    mutating func dividerDoubleClick() { maximized = nil }

    /// The hover button: maximizes the slot, or restores when it already is.
    mutating func toggleButton(_ slot: PaneSlot) {
        maximized = maximized == slot ? nil : slot
    }

    /// Cmd-Shift-Return: toggles the focused pane. Maximized -> restore (any
    /// focus), otherwise maximize the focused pane.
    mutating func toggleShortcut(focused: PaneSlot) {
        maximized = maximized == nil ? focused : nil
    }

    var raw: String { maximized?.rawValue ?? "" }

    init(maximized: PaneSlot? = nil) { self.maximized = maximized }
    init(raw: String) { self.maximized = PaneSlot(rawValue: raw) }
}

extension PaneSplitGeometry {
    /// Width (or height) of the folded pane's edge strip.
    static let stripThickness: CGFloat = 26

    /// First-pane size when `maximized` is set: the maximized slot takes all
    /// but the strip. `available` is the extent without the divider.
    static func maximizedFirstSize(available: CGFloat, maximized: PaneSlot) -> CGFloat {
        let strip = min(stripThickness, max(0, available))
        return maximized == .first ? max(0, available - strip) : strip
    }
}

/// Writes the maximized state without a preference write per toggle: toggles
/// only mark the value dirty and arm one debounce timer; the write happens
/// when the timer settles, on `flush()` (window close, app quit), and never
/// when the value equals what was last written.
@MainActor
final class PaneLayoutPersistence {
    static let defaultsKey = "commandem.paneMaximized"

    private let write: (String) -> Void
    private let delay: TimeInterval
    private var pending: String?
    private var lastWritten: String
    private var timer: DispatchWorkItem?

    init(initial: String, delay: TimeInterval = 1.0, write: @escaping (String) -> Void) {
        self.lastWritten = initial
        self.delay = delay
        self.write = write
    }

    func schedule(_ raw: String) {
        pending = raw
        timer?.cancel()
        let item = DispatchWorkItem { [weak self] in
            MainActor.assumeIsolated { self?.flush() }
        }
        timer = item
        DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: item)
    }

    func flush() {
        timer?.cancel()
        timer = nil
        guard let value = pending else { return }
        pending = nil
        guard value != lastWritten else { return }
        lastWritten = value
        write(value)
    }
}

/// The per-window model DraggableSplit reads. `focused` is deliberately
/// unobserved: hover updates it constantly and only the shortcut reads it.
@MainActor @Observable
final class PaneLayoutModel {
    private(set) var state: PaneLayoutState
    @ObservationIgnored var focused: PaneSlot = .first
    @ObservationIgnored private let persistence: PaneLayoutPersistence
    @ObservationIgnored private var quitObserver: NSObjectProtocol?

    init(defaults: UserDefaults = TestPrefsOverride.defaults, debounce: TimeInterval = 1.0,
         observeQuit: Bool = true) {
        let key = PaneLayoutPersistence.defaultsKey
        let initial = defaults.string(forKey: key) ?? ""
        state = PaneLayoutState(raw: initial)
        persistence = PaneLayoutPersistence(initial: initial, delay: debounce) { raw in
            defaults.set(raw, forKey: key)
        }
        if observeQuit {
            quitObserver = NotificationCenter.default.addObserver(
                forName: NSApplication.willTerminateNotification, object: nil, queue: .main
            ) { [weak self] _ in MainActor.assumeIsolated { self?.flush() } }
        }
    }

    deinit { if let quitObserver { NotificationCenter.default.removeObserver(quitObserver) } }

    func maximize(_ slot: PaneSlot) { apply { $0.maximize(slot) } }
    func restore() { apply { $0.restore() } }
    func dividerDoubleClick() { apply { $0.dividerDoubleClick() } }
    func toggleButton(_ slot: PaneSlot) { apply { $0.toggleButton(slot) } }
    func toggleShortcut() { let f = focused; apply { $0.toggleShortcut(focused: f) } }

    /// Window close / quit: write whatever is still pending.
    func flush() { persistence.flush() }

    private func apply(_ change: (inout PaneLayoutState) -> Void) {
        var next = state
        change(&next)
        guard next != state else { return }
        state = next
        persistence.schedule(next.raw)
    }
}

// MARK: - Views

/// Reports pointer enter/exit for its bounds without taking clicks or changing
/// the pane's responder chain.
private struct PaneHoverTracker: NSViewRepresentable {
    var onChange: (Bool) -> Void

    func makeNSView(context: Context) -> TrackerView {
        let v = TrackerView()
        v.onChange = onChange
        return v
    }

    func updateNSView(_ v: TrackerView, context: Context) { v.onChange = onChange }

    final class TrackerView: NSView {
        var onChange: (Bool) -> Void = { _ in }
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            trackingAreas.forEach(removeTrackingArea)
            addTrackingArea(NSTrackingArea(rect: .zero,
                options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
                owner: self, userInfo: nil))
        }
        override func mouseEntered(with event: NSEvent) { onChange(true) }
        override func mouseExited(with event: NSEvent) { onChange(false) }
    }
}

/// Where the hover button sits. It used to float at the pane's top-trailing
/// corner and covered the chat header's right-side controls and the checks
/// icons (owner, 2026-12-08). It now has a reserved spot on the trailing edge,
/// vertically centered: the top band holds pane headers and the bottom band
/// holds the composer, so neither is ever covered.
enum PaneMaximizePlacement {
    static let side: CGFloat = 24
    static let margin: CGFloat = 6

    /// The button's frame inside a pane of `paneSize`, in top-left coordinates.
    static func buttonRect(in paneSize: CGSize) -> CGRect {
        CGRect(x: paneSize.width - margin - side, y: (paneSize.height - side) / 2,
               width: side, height: side)
    }

    /// The previous placement, kept so a test can show it overlapped a header.
    static func legacyTopTrailingRect(in paneSize: CGSize) -> CGRect {
        CGRect(x: paneSize.width - margin - side, y: margin, width: side, height: side)
    }
}

/// Hover maximize / restore button for one pane. Its own @State keeps pointer
/// movement out of DraggableSplit's body.
struct PaneMaximizeOverlay: View {
    let slot: PaneSlot
    let layout: PaneLayoutModel
    @State private var hovering = false

    var body: some View {
        let isMax = layout.state.maximized == slot
        ZStack(alignment: .trailing) {
            PaneHoverTracker { inside in
                hovering = inside
                if inside { layout.focused = slot }
            }
            if hovering {
                Button { layout.toggleButton(slot) } label: {
                    Image(systemName: isMax ? "arrow.down.right.and.arrow.up.left"
                                            : "arrow.up.left.and.arrow.down.right")
                        .font(.system(size: 11, weight: .semibold))
                        .frame(width: PaneMaximizePlacement.side, height: PaneMaximizePlacement.side)
                        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 6))
                }
                .buttonStyle(.plain)
                .help(isMax ? "Restore panes" : "Maximize pane")
                .accessibilityLabel(isMax ? "Restore panes" : "Maximize pane")
                .padding(PaneMaximizePlacement.margin)
            }
        }
    }
}

/// The folded pane's thin edge strip with its restore button.
struct PaneEdgeStrip: View {
    let layout: PaneLayoutModel
    let vertical: Bool   // true when the split stacks top/bottom

    var body: some View {
        Button { layout.restore() } label: {
            Image(systemName: "arrow.down.right.and.arrow.up.left")
                .font(.system(size: 10, weight: .semibold))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .buttonStyle(.plain)
        .background(Color.secondary.opacity(0.12))
        .help("Restore panes")
        .accessibilityLabel("Restore panes")
    }
}

/// What DraggableSplit adds around one pane: the hover button, or, when the
/// pane is folded, its content hidden behind the edge strip. The pane view
/// itself stays in the same tree position either way.
struct PaneSlotChrome: ViewModifier {
    let slot: PaneSlot
    let layout: PaneLayoutModel?
    let single: Bool
    let folded: Bool
    let vertical: Bool

    func body(content: Content) -> some View {
        content
            .opacity(folded ? 0 : 1)
            .allowsHitTesting(!folded)
            .accessibilityHidden(folded)
            .overlay {
                if let layout, !single {
                    if folded { PaneEdgeStrip(layout: layout, vertical: vertical) }
                    else { PaneMaximizeOverlay(slot: slot, layout: layout) }
                }
            }
    }
}
