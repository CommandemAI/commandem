import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Scale probe for the Plan Missions list (Mission m-8ec6871c), in the
/// RoadmapDocProbeTests pattern: the REAL Plan view with 1,000 fixture Missions
/// (the owner's Commandem roadmap holds 982), the new document list vs the
/// existing Table, a fixed scroll step count x delta so both arms get the same
/// scroll work, knob validated before any timing is read, interleaved reps.
@MainActor
final class PlanMissionsScaleProbeTests: XCTestCase {
    private func fixture(_ n: Int = 1_000) -> [CommandemRoadmapBoard.Mission] {
        let statuses = ["now", "next", "later", "done"]
        // Roughly the owner's mix: a few now, more next/later, most done.
        func status(_ i: Int) -> String {
            switch i % 25 { case 0...1: return "now"; case 2...6: return "next"
            case 7...9: return "later"; default: return "done" }
        }
        _ = statuses
        return (0..<n).map { i in
            CommandemRoadmapBoard.Mission(
                project: String(format: "Project-%02d", i % 40),
                workingDir: String(format: "/tmp/Project-%02d", i % 40),
                missionID: String(format: "m-%08x", i + 1), index: i + 1,
                title: "Mission \(i + 1): a title of the length this roadmap really carries, recording the change",
                status: status(i), note: "decision history for mission \(i + 1)", issue: nil,
                tasksDone: i % 4, tasksTotal: 4, due: nil, priority: i % 5, estimate: "M")
        }
    }

    private func clips(_ root: NSView) -> [NSClipView] {
        var out: [NSClipView] = []
        func walk(_ v: NSView) { if let c = v as? NSClipView { out.append(c) }; v.subviews.forEach(walk) }
        walk(root); return out
    }

    /// The scroller that holds the LIST: the clip whose document is tallest.
    private func listClip(_ root: NSView) -> NSClipView? {
        clips(root).max { ($0.documentView?.frame.height ?? 0) < ($1.documentView?.frame.height ?? 0) }
    }

    private func mount(mode: String, cards: [CommandemRoadmapBoard.Mission])
        -> (NSHostingView<AnyView>, NSWindow) {
        let model = CommandemModel()
        let hosting = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: model, previewCards: cards, previewPlanMode: mode)
                .frame(width: 1160, height: 700)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1160, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        return (hosting, win)
    }

    private struct Result { var mount: TimeInterval; var scroll: TimeInterval; var moved: CGFloat; var docHeight: CGFloat }

    private func run(mode: String, cards: [CommandemRoadmapBoard.Mission], steps: Int, delta: CGFloat) -> Result {
        let t0 = Date()
        let (hosting, win) = mount(mode: mode, cards: cards)
        defer { win.contentView = nil }
        for _ in 0..<12 {   // let the preview task publish + the first layouts settle
            hosting.layoutSubtreeIfNeeded()
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
        }
        hosting.layoutSubtreeIfNeeded(); hosting.displayIfNeeded()
        let mountTime = Date().timeIntervalSince(t0)
        guard let cv = listClip(hosting) else { return Result(mount: mountTime, scroll: 0, moved: 0, docHeight: 0) }
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: max(0, before + delta * dir)))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            hosting.displayIfNeeded()
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return Result(mount: mountTime, scroll: total, moved: moved, docHeight: cv.documentView?.frame.height ?? 0)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }
    private func med(_ a: [TimeInterval]) -> TimeInterval { a.sorted()[a.count / 2] }

    func testThousandMissionsListVersusTable() throws {
        let cards = fixture()
        let defaults = UserDefaults.standard
        let steps = 120, delta: CGFloat = 40
        // Warm both once (first-ever layout pays one-time framework costs).
        defaults.set(true, forKey: "commandem.plan.showDone")
        _ = run(mode: "Missions", cards: cards, steps: 4, delta: delta)
        _ = run(mode: "Table", cards: cards, steps: 4, delta: delta)

        var table: [Result] = [], list: [Result] = []
        for _ in 0..<5 {   // interleaved
            list.append(run(mode: "Missions", cards: cards, steps: steps, delta: delta))
            table.append(run(mode: "Table", cards: cards, steps: steps, delta: delta))
        }
        defaults.removeObject(forKey: "commandem.plan.showDone")
        // Open-only (the default: Done hidden), for the calm view's real default cost.
        var open: [Result] = []
        for _ in 0..<5 { open.append(run(mode: "Missions", cards: cards, steps: steps, delta: delta)) }

        // ---- KNOB VALIDATION before any timing is read ----
        let want = CGFloat(steps) * delta * 0.5
        let valid = (list + table + open).allSatisfy { $0.moved > want }
        print("plan-missions-probe: matched scroll list=\(Int(list.last!.moved))px table=\(Int(table.last!.moved))px "
              + "open=\(Int(open.last!.moved))px -> knob \(valid ? "VALID" : "INVALID")")
        print("plan-missions-probe: document heights list=\(Int(list.last!.docHeight)) table=\(Int(table.last!.docHeight)) open=\(Int(open.last!.docHeight))")
        let lm = med(list.map(\.scroll)), tm = med(table.map(\.scroll)), om = med(open.map(\.scroll))
        print("plan-missions-probe: 1000 Missions, scroll layout+display total (\(steps) steps) "
              + "MISSIONS-LIST all=\(us(lm))us open-only=\(us(om))us TABLE=\(us(tm))us")
        print("plan-missions-probe: first mount+layout MISSIONS-LIST=\(us(med(list.map(\.mount))))us "
              + "open-only=\(us(med(open.map(\.mount))))us TABLE=\(us(med(table.map(\.mount))))us")
        print("plan-missions-probe: reps list=\(list.map { us($0.scroll) }.sorted()) table=\(table.map { us($0.scroll) }.sorted())")
        if valid, tm > 0 {
            print("plan-missions-probe: scroll DELTA list vs table = \(String(format: "%.1f", Double(us(tm)) / Double(max(1, us(lm)))))x (>1 = list cheaper)")
        }

        // Document build cost (once per content change, memoized otherwise).
        let counts = PlanMissionsDoc.counts(cards)
        let rows = PlanMissionsDoc.visible(cards, showDone: true)
        var builds: [TimeInterval] = []
        for _ in 0..<7 {
            let t = Date()
            _ = PlanMissionsDoc.build(rows, selectedID: rows[500].id, counts: counts)
            builds.append(Date().timeIntervalSince(t))
        }
        var keys: [TimeInterval] = []
        for _ in 0..<7 {
            let t = Date()
            _ = PlanMissionsDoc.key(rows, selectedID: rows[500].id, showDone: true, counts: counts)
            keys.append(Date().timeIntervalSince(t))
        }
        print("plan-missions-probe: build 1000-line document median=\(us(med(builds)))us; memo key median=\(us(med(keys)))us")

        XCTAssertTrue(valid, "the knob must move both arms before timings mean anything")
        XCTAssertLessThan(lm, 5.0, "list scroll pass ran away")
    }
}
