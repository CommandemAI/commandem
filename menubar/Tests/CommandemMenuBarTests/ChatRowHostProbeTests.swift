import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// THE MIDDLE LEVER: virtualized rows that are each their own layout root.
///
/// WHY THIS EXISTS. The owner asked the right question -- "VS Code handles chat
/// sessions without this; it's open source, can't we look at how?" VS Code's
/// chat is a DOM list behind its own list widget: it MEASURES each row once,
/// CACHES the height, and ABSOLUTELY POSITIONS a small window of rows. Nothing
/// re-measures on scroll, and rows keep their full per-message controls. Our
/// two shipped shapes are the endpoints of that idea and neither is it:
///
///   SwiftUI `ScrollView`+`LazyVStack` -- rows negotiate with the stack, the
///     stack re-queries alignment guides, and the scroll view re-runs it per
///     tick (the measured 229x-slower shape, and the pane the field wedges on).
///   One TextKit document -- fast, but a document cannot hold a per-message
///     action bar, tool expanders, or approval cards.
///
/// The untried middle: each row hosted in its OWN `NSHostingView` inside an
/// AppKit scroll view, positioned by us. A hosting view is a layout ROOT, so a
/// row's size is negotiated only within itself and never with its siblings --
/// which is precisely the cross-row negotiation the wedge samples are made of
/// (942 `explicitAlignment` frames, ~150 `StackLayout.placeChildren`). Rows
/// stay REAL SwiftUI `ChatMessageRow`s, so every affordance survives.
///
/// This probe answers, before any of it is built, whether that structure is
/// actually cheaper -- matched scroll distance, knob validated first.
@MainActor
final class ChatRowHostProbeTests: XCTestCase {

    private static let rowCount = 40

    private static func messages(_ n: Int) -> [CommandemChat.ChatMessage] {
        (0..<n).map { i in
            let heavy = i % 4 == 0
            var t = "turn \(i): "
            if heavy {
                t += "what changed and why\n\n"
                for b in 0..<6 { t += "- bullet \(b) with a clause that wraps at a normal pane width\n" }
                t += "\n```swift\nlet x = compute(\(i))\n```\n"
            } else {
                t += "a shorter reply of the length most turns actually are."
            }
            return CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant", text: t)
        }
    }

    private static func row(_ m: CommandemChat.ChatMessage) -> ChatMessageRow {
        ChatMessageRow(message: m, bubbleColorName: "Blue", fontDesignName: "System",
                       fontSizeName: "100", densityName: "regular", busy: false,
                       toolExpanded: false, userIndex: nil, canRegenerate: false,
                       actions: ChatMessageRowTests.actions(tag: "rowhost"))
    }

    /// ARM A -- what ships today.
    private struct SwiftUIArm: View {
        let msgs: [CommandemChat.ChatMessage]
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(msgs) { m in ChatRowHostProbeTests.row(m).equatable() }
                }
                .padding(8)
            }
        }
    }

    /// ARM B -- VS Code's ACTUAL shape, corrected after the first run.
    ///
    /// The first version of this arm hosted ALL rows and came back 17% WORSE,
    /// which is the right answer to the wrong question: per-row hosting without
    /// WINDOWING is not what VS Code does. Its list keeps only the visible rows
    /// realized, backed by a height cache, and reconciles that window on scroll.
    /// So this arm measures heights ONCE at mount (outside the timed loop, the
    /// cache VS Code builds), then during scrolling realizes only the rows that
    /// intersect the viewport and tears down the rest.
    private struct RowHostArm: NSViewRepresentable {
        let msgs: [CommandemChat.ChatMessage]
        let width: CGFloat

        func makeNSView(context: Context) -> NSScrollView {
            let scroll = NSScrollView()
            scroll.hasVerticalScroller = true
            scroll.drawsBackground = false
            let doc = VirtualizingDoc()
            doc.rows = msgs
            doc.rowWidth = width - 16
            doc.measureAll()
            doc.frame = NSRect(x: 0, y: 0, width: width, height: doc.contentHeight)
            scroll.documentView = doc
            return scroll
        }
        func updateNSView(_ v: NSScrollView, context: Context) {}
    }

    /// The list widget, minimal but honest: height cache + a realized window.
    private final class VirtualizingDoc: NSView {
        var rows: [CommandemChat.ChatMessage] = []
        var rowWidth: CGFloat = 700
        private var heights: [CGFloat] = []
        private var offsets: [CGFloat] = []
        private var live: [Int: NSHostingView<ChatMessageRow>] = [:]
        private(set) var contentHeight: CGFloat = 0
        override var isFlipped: Bool { true }

        /// Measured once, like the list widget's height cache. A real
        /// implementation estimates and corrects; measuring up front is the
        /// conservative version (it can only make the mount slower, never the
        /// scroll).
        func measureAll() {
            var y: CGFloat = 8
            heights.removeAll(); offsets.removeAll()
            for m in rows {
                let probe = NSHostingView(rootView: ChatRowHostProbeTests.row(m))
                probe.frame.size.width = rowWidth
                let h = probe.fittingSize.height
                offsets.append(y); heights.append(h)
                y += h + 8
            }
            contentHeight = y
        }

        override func layout() {
            super.layout()
            guard let clip = enclosingScrollView?.contentView else { return }
            let vis = clip.documentVisibleRect.insetBy(dx: 0, dy: -200)  // small overscan
            var wanted = Set<Int>()
            for i in rows.indices where offsets[i] + heights[i] >= vis.minY && offsets[i] <= vis.maxY {
                wanted.insert(i)
            }
            for (i, v) in live where !wanted.contains(i) {
                v.removeFromSuperview(); live[i] = nil
            }
            for i in wanted where live[i] == nil {
                let host = NSHostingView(rootView: ChatRowHostProbeTests.row(rows[i]))
                host.frame = NSRect(x: 8, y: offsets[i], width: rowWidth, height: heights[i])
                addSubview(host)
                live[i] = host
            }
        }
    }

    private final class FlippedView: NSView {
        override var isFlipped: Bool { true }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0) }
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: before + delta * dir))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return (total, moved)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testPerRowHostingVersusLazyVStack() {
        let msgs = Self.messages(Self.rowCount)
        let steps = 120, delta: CGFloat = 40
        var sw: [TimeInterval] = [], host: [TimeInterval] = []
        var swMoved: CGFloat = 0, hostMoved: CGFloat = 0
        for _ in 0..<5 {
            let a = scrollPass(SwiftUIArm(msgs: msgs), steps: steps, delta: delta)
            sw.append(a.total); swMoved = a.moved
            let b = scrollPass(RowHostArm(msgs: msgs, width: 744), steps: steps, delta: delta)
            host.append(b.total); hostMoved = b.moved
        }
        let ratio = hostMoved / max(1, swMoved)
        let valid = swMoved > CGFloat(steps) * delta * 0.5
            && hostMoved > CGFloat(steps) * delta * 0.5
        print("rowhost-probe: swiftui scrolled=\(Int(swMoved))px hosted scrolled=\(Int(hostMoved))px "
              + "match=\(String(format: "%.2f", ratio)) -> knob \(valid ? "VALID" : "INVALID")")
        let sm = sw.sorted()[sw.count / 2], hm = host.sorted()[host.count / 2]
        print("rowhost-probe: \(Self.rowCount) rows in a LazyVStack   median=\(us(sm))us reps=\(sw.sorted().map(us))")
        print("rowhost-probe: \(Self.rowCount) rows, one host EACH    median=\(us(hm))us reps=\(host.sorted().map(us))")
        if valid, sm > 0 {
            print("rowhost-probe: DELTA hosted vs lazy = \(Int(((sm - hm) / sm * 100).rounded()))% "
                  + "(positive = hosted cheaper), \(String(format: "%.1f", Double(us(sm)) / Double(max(1, us(hm)))))x")
        }
        XCTAssertLessThan(sw.min()!, 30.0, "swiftui scroll pass ran away")
    }
}
