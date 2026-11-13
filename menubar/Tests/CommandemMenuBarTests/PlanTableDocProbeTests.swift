import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Matched-scroll probe (design-review 18, slice P4): the Table as one document
/// against the composed rows it replaced (`PlanTableLine` in a LazyVStack, the
/// old `tableView`), same cards, same scroll distance. Gated like the other
/// probes (COMMANDEM_PROBES=1) because timings are only evidence on a quiet
/// machine. The knob (the achieved scroll distance) is validated before any
/// timing is read.
@MainActor
final class PlanTableDocProbeTests: XCTestCase {
    private func cards(_ n: Int) -> [CommandemRoadmapBoard.Mission] {
        (0..<n).map { i in
            var m = CommandemRoadmapBoard.Mission(
                project: "Project-\(i % 9)", workingDir: "/tmp/p", missionID: String(format: "m-%08x", i + 1),
                index: i + 1, title: "Mission number \(i + 1) with a realistic title", status: ["now", "next", "later"][i % 3],
                note: nil, issue: nil, tasksDone: i % 4, tasksTotal: 4, due: nil, priority: i % 5, estimate: "M")
            m.gateReadiness = i % 7 == 0 ? "failed" : nil
            return m
        }
    }

    private func scrollView(in root: NSView) -> NSScrollView? {
        var best: NSScrollView?
        var pending = [root]
        while let v = pending.popLast() {
            if let s = v as? NSScrollView, (best == nil || (s.documentView?.frame.height ?? 0) > (best?.documentView?.frame.height ?? 0)) { best = s }
            pending.append(contentsOf: v.subviews)
        }
        return best
    }

    private func run<V: View>(_ view: V, distance: CGFloat) throws -> (us: Double, achieved: CGFloat) {
        let hosting = NSHostingView(rootView: AnyView(view.frame(width: 1100, height: 700)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        for _ in 0..<8 { hosting.layoutSubtreeIfNeeded(); RunLoop.current.run(until: Date().addingTimeInterval(0.03)) }
        let scroll = try XCTUnwrap(scrollView(in: hosting), "no scroll view mounted")
        let steps = 60, step = distance / CGFloat(steps)
        let t0 = CFAbsoluteTimeGetCurrent()
        for i in 1...steps {
            scroll.contentView.scroll(to: NSPoint(x: 0, y: step * CGFloat(i)))
            scroll.reflectScrolledClipView(scroll.contentView)
            hosting.layoutSubtreeIfNeeded()
            hosting.displayIfNeeded()
        }
        let total = CFAbsoluteTimeGetCurrent() - t0
        return (total / Double(steps) * 1e6, scroll.contentView.bounds.origin.y)
    }

    func testMatchedScrollDocumentVersusComposedRows() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the Table matched-scroll probe")
        let all = cards(1_005)
        let distance: CGFloat = 2_400
        var docs: [Double] = [], rows: [Double] = []
        for _ in 0..<5 {  // interleaved, never batched
            let d = try run(RoadmapBoardView(model: CommandemModel(), previewCards: all, previewPlanMode: "Table"),
                            distance: distance)
            XCTAssertEqual(d.achieved, distance, accuracy: 1, "knob: the document arm scrolled the matched distance")
            docs.append(d.us)
            let actions = PlanRowActions()
            let r = try run(ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(all) { c in
                        PlanTableLine(card: c, selected: false, operationSelected: false, commentCount: nil,
                                      actions: actions, showSteps: false).equatable()
                    }
                }
            }, distance: distance)
            XCTAssertEqual(r.achieved, distance, accuracy: 1, "knob: the rows arm scrolled the matched distance")
            rows.append(r.us)
        }
        let md = docs.sorted()[docs.count / 2], mr = rows.sorted()[rows.count / 2]
        print("plan-table-probe: document=\(Int(md))us/step rows=\(Int(mr))us/step ratio=\(String(format: "%.1f", mr / max(md, 1)))x "
              + "docs=\(docs.map { Int($0) }) rows=\(rows.map { Int($0) })")
        XCTAssertGreaterThan(md, 0)
    }
}
