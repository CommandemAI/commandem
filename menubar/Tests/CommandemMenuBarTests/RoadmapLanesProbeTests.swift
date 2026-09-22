import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Is the in-pane board safe to open?
///
/// It was shipped on an argument rather than a measurement: "lanes are a
/// BOUNDED grid of small cards, not a scrolled region, so composed SwiftUI is
/// correct here". The bound is real (open lanes plus a capped Done), but the
/// grid still lives INSIDE the roadmap pane's ScrollView, which makes it a
/// stack of composed rows in a scrolled region — the exact shape this app has
/// wedged on twice. An argument is not evidence, and the owner asked the
/// direct question, so this measures it.
///
/// Scale is the owner's real roadmap: 207 missions, which opens 52 cards
/// (7 now + 31 next + 6 later + 8 of 163 done).
final class RoadmapLanesProbeTests: XCTestCase {

    private static let nowCount = 7, nextCount = 31, laterCount = 6, doneCount = 163

    private func realWorldMissions() -> [RoadmapMission] {
        var out: [RoadmapMission] = []
        func add(_ status: String, _ n: Int) {
            for i in 0..<n {
                out.append(RoadmapMission(
                    title: "Mission \(status) \(i): a realistic roadmap title of the length these actually run to",
                    status: status, note: nil, campaign: nil,
                    tasks: i % 3 == 0 ? [RoadmapTask(title: "a", done: true, state: nil),
                                         RoadmapTask(title: "b", done: false, state: nil)] : nil))
            }
        }
        add("now", Self.nowCount); add("next", Self.nextCount)
        add("later", Self.laterCount); add("done", Self.doneCount)
        return out
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    /// Same shape as RoadmapDocProbeTests: fixed steps x fixed delta with
    /// direction flipping, so both arms do the SAME scroll work regardless of
    /// content height.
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

    /// The board's scroll cost against the DOCUMENT the list view renders --
    /// the measured-safe path (40.5x cheaper than the rows it replaced). The
    /// board does not have to match it; it has to not be in the wedge class.
    func testBoardScrollCostAgainstTheDocument() throws {
        // Wall-clock SwiftUI/AppKit ratios diagnose the field composition but
        // are not deterministic unit behavior. Run them deliberately rather
        // than wedging every commit when machine load or an SDK changes.
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the roadmap-lanes timing probe")
        let missions = realWorldMissions()
        let order = Array(missions.indices.filter { missions[$0].status != "done" })
        let steps = 60, delta: CGFloat = 40

        var board: [TimeInterval] = [], doc: [TimeInterval] = []
        var boardMoved: CGFloat = 0, docMoved: CGFloat = 0
        // Interleaved reps: a sequential A-then-B split lets machine load drift
        // map onto the arm boundary, which is how this session already threw
        // away a day of soak numbers.
        for _ in 0..<3 {
            let b = scrollPass(ScrollView { RoadmapLanes(missions: missions).padding(8) },
                               steps: steps, delta: delta)
            board.append(b.total); boardMoved += b.moved
            let d = scrollPass(ScrollView {
                Text(RoadmapView.openDocText(missions, order: order)).padding(8)
            }, steps: steps, delta: delta)
            doc.append(d.total); docMoved += d.moved
        }
        let b = board.min() ?? 0, d = doc.min() ?? 0
        // NORMALIZE BY DISTANCE. The board is taller, so it scrolls further
        // under the same step count, and a raw time ratio silently credits it
        // with that extra travel. Matched work is the whole reason this
        // campaign's probes validate their knob before reading a timing --
        // cost per POINT scrolled is the comparable number.
        let bPer = boardMoved > 0 ? b / Double(boardMoved) : 0
        let dPer = docMoved > 0 ? d / Double(docMoved) : 0
        let ratio = dPer > 0 ? bPer / dPer : 0
        print("layout-probe-lanes: board=\(us(b))us/\(Int(boardMoved))pt doc=\(us(d))us/\(Int(docMoved))pt "
              + "ratio=\(String(format: "%.1f", ratio))x-per-point "
              + "raw=\(String(format: "%.1f", d > 0 ? b / d : 0))x "
              + "cards=\(Self.nowCount + Self.nextCount + Self.laterCount + RoadmapLanes.doneCap)")

        // The gate is deliberately generous: the board is a different SHAPE
        // (cards you click) and is allowed to cost more than one Text. What it
        // may not be is the 40x class the row list was -- that is the wedge.
        XCTAssertLessThan(ratio, 12.0,
                          "the board scrolls in the wedge class (\(String(format: "%.1f", ratio))x the "
                          + "document). The row list it resembles measured 40.5x and froze the pane; "
                          + "if the board is anywhere near that it must become a document too.")
    }

    /// The bound the board's safety argument rests on: whatever the roadmap's
    /// size, the card count is governed by OPEN missions plus a capped Done. A
    /// roadmap with 163 done missions must not render 163 cards.
    func testCardCountIsBoundedByOpenWorkNotRoadmapSize() {
        let missions = realWorldMissions()
        let done = missions.filter { RoadmapLanes.laneOf($0.status) == "done" }
        XCTAssertEqual(done.count, Self.doneCount)
        XCTAssertEqual(RoadmapLanes.visibleDone(done).count, RoadmapLanes.doneCap,
                       "Done must stay capped -- it is the lane that grows without bound")
        let rendered = Self.nowCount + Self.nextCount + Self.laterCount + RoadmapLanes.doneCap
        XCTAssertLessThan(rendered, 100,
                          "the board's whole safety argument is that it is bounded; \(rendered) cards "
                          + "is the number that argument has to hold for")
    }
}
