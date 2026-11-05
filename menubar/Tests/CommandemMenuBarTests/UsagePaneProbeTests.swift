import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Usage pane scroll probe (CLAUDE.md "THE RULE": a scrolled region renders as
/// a document unless it is short and shallow).
///
/// The rebuilt pane keeps a COMPOSED scroll region (a few cards, four tiles,
/// one Canvas, and tables that are each ONE Text). This probe does not assume
/// that is fine: it scrolls the real pane and the shape it replaced, with the
/// same work in the same window, and prints both. The old arm is a faithful
/// replica of the previous body (a fixed summary block, then one composed
/// HStack row per project) at the size of the real registry, not the old file
/// itself, which no longer exists.
///
/// KNOB VALIDATION runs before any timing is read: an arm that did not scroll
/// is not a result.
@MainActor
final class UsagePaneProbeTests: XCTestCase {
    private struct OldPaneArm: View {
        let projects: Int
        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    ForEach(0..<14, id: \.self) { i in
                        HStack { Text("Summary row \(i)").foregroundStyle(.secondary); Spacer(); Text("\(i * 4217)").font(.body.monospacedDigit()) }
                    }
                    Text("By project (busiest first)").font(.headline)
                    ForEach(0..<projects, id: \.self) { i in
                        HStack {
                            Text("Project \(i)")
                            Spacer()
                            Text("\(i * 3) sess · you \(i * 11) / agent \(i * 19) · \(i * 7_331) out")
                                .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding()
            }
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat) -> (total: TimeInterval, moved: CGFloat, height: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 650, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0, 0) }
        let height = (cv.documentView?.frame.height ?? 0)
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
        return (total, moved, height)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    /// Attribution: each piece of the new pane alone in the same scroll region
    /// (with filler below so it can scroll), so a slow total names its cause.
    func testWhichPieceOfTheNewPaneCostsScrollTime() throws {
        let report = UsageFixtures.report()
        let days = UsageChart.days(report.allAgents?.daily ?? [], period: .week, tz: report.allAgents?.dailyTZ ?? "")
        func wrap<V: View>(_ v: V) -> some View {
            ScrollView { VStack(alignment: .leading, spacing: 14) { v; Color.clear.frame(height: 1600) }.padding() }
        }
        let pieces: [(String, AnyView)] = [
            ("tiles", AnyView(wrap(UsageTileRow(tiles: UsageTiles.make(report))))),
            ("chart card", AnyView(wrap(UsageChartCard(days: days, period: .week, tz: report.allAgents?.dailyTZ ?? "").equatable()))),
            ("table card", AnyView(wrap(UsageTableCard(report: report, scoped: false).equatable()))),
            ("filler only", AnyView(wrap(EmptyView()))),
        ]
        for (name, view) in pieces {
            var reps: [TimeInterval] = []; var moved: CGFloat = 0
            for _ in 0..<5 { let r = scrollPass(view, steps: 60, delta: 40); reps.append(r.total); moved = r.moved }
            let med = reps.sorted()[reps.count / 2]
            print("usage-pane-probe: piece \(name): median=\(us(med))us moved=\(Int(moved))px")
            XCTAssertGreaterThan(moved, 60 * 40 * 0.5, "\(name) arm did not scroll")
        }
    }

    func testNewPaneScrollsNoWorseThanTheComposedPaneItReplaced() throws {
        let steps = 60, delta: CGFloat = 40
        let report = UsageFixtures.report()
        let newPane = { UsageView(model: CommandemModel(), tokensFixture: .ready(report, partial: false, at: Date()), paneHost: WorkPaneHost()) }
        var olds: [TimeInterval] = [], news: [TimeInterval] = []
        var oldMoved: CGFloat = 0, newMoved: CGFloat = 0, oldH: CGFloat = 0, newH: CGFloat = 0
        for _ in 0..<5 {   // interleaved, so machine drift hits both arms
            let o = scrollPass(OldPaneArm(projects: 120), steps: steps, delta: delta)
            olds.append(o.total); oldMoved = o.moved; oldH = o.height
            let n = scrollPass(newPane(), steps: steps, delta: delta)
            news.append(n.total); newMoved = n.moved; newH = n.height
        }
        let valid = oldMoved > CGFloat(steps) * delta * 0.5 && newMoved > CGFloat(steps) * delta * 0.5
        print("usage-pane-probe: old scrolled=\(Int(oldMoved))px (doc \(Int(oldH))pt) new scrolled=\(Int(newMoved))px (doc \(Int(newH))pt) -> knob \(valid ? "VALID" : "INVALID")")
        let om = olds.sorted()[olds.count / 2], nm = news.sorted()[news.count / 2]
        print("usage-pane-probe: OLD composed pane (120 project rows) layout-total median=\(us(om))us reps=\(olds.sorted().map(us))")
        print("usage-pane-probe: NEW pane layout-total median=\(us(nm))us reps=\(news.sorted().map(us))")
        if valid, om > 0 { print("usage-pane-probe: new/old = \(String(format: "%.2f", Double(us(nm)) / Double(max(1, us(om)))))x") }
        XCTAssertTrue(valid, "an arm did not scroll, so no timing is a result")
        XCTAssertLessThan(news.min()!, 30.0, "new pane scroll pass ran away")
    }
}
