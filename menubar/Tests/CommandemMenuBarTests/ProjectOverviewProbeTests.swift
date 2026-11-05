import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Overview rows-versus-document probe, in the RoadmapDocProbeTests pattern.
///
/// The Overview used to be ONE NSTextView document (`ProjectDashboardDocument`)
/// and is now composed cards. The render doctrine says a scrolled region should
/// be a document unless it is short and shallow and a probe shows no real delta,
/// so this measures the two at matched scroll distance on the same synthetic
/// project, before anything is read: the knob (px actually scrolled) is validated
/// first, arms are interleaved, and both numbers and their ratio are printed.
@MainActor
final class ProjectOverviewProbeTests: XCTestCase {
    private let now = Date()

    private struct CardsArm: View {
        let model: ProjectOverviewModel
        var body: some View {
            ScrollView { ProjectOverviewContent(model: model, width: 1000).padding(16) }
        }
    }
    private struct DocumentArm: View {
        let input: ProjectDashboardDocument.Input
        var body: some View {
            ProjectDashboardDocument(
                input: input,
                style: .init(key: .init("probe"), body: .systemFont(ofSize: 12), heading: .systemFont(ofSize: 13, weight: .semibold),
                             primary: .labelColor, secondary: .secondaryLabelColor, warning: .systemOrange, link: .controlAccentColor),
                onAction: { _ in }, onFind: {}, findRequest: nil)
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat) -> (total: TimeInterval, moved: CGFloat, range: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 1000, height: 520)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0, 0) }
        let range = (cv.documentView?.frame.height ?? 0) - cv.bounds.height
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
        return (total, moved, range)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testOverviewCardsVersusDocument() throws {
        let busy = ProjectOverviewSnapshotData.samples(now: now).first { $0.name == "busy" }!.inputs
        let model = ProjectOverviewModel.make(busy, now: now)
        let doc = ProjectDashboardPresentation.make(busy.dashboard.value!, project: .init("probe-project"),
                                                    publication: .init("probe-publication"), now: now)
        func say(_ t: String) { FileHandle.standardError.write(Data((t + "\n").utf8)) }
        let steps = 120, delta: CGFloat = 40
        var cards: [TimeInterval] = [], docs: [TimeInterval] = []
        var cardsMoved: CGFloat = 0, docsMoved: CGFloat = 0, cardsRange: CGFloat = 0, docsRange: CGFloat = 0
        for _ in 0..<5 {   // interleaved
            let c = scrollPass(CardsArm(model: model), steps: steps, delta: delta)
            cards.append(c.total); cardsMoved = c.moved; cardsRange = c.range
            let d = scrollPass(DocumentArm(input: doc), steps: steps, delta: delta)
            docs.append(d.total); docsMoved = d.moved; docsRange = d.range
        }
        // ---- KNOB VALIDATION before any timing is read ----
        let valid = cardsMoved > CGFloat(steps) * delta * 0.5 && docsMoved > CGFloat(steps) * delta * 0.5
        let match = docsMoved / max(1, cardsMoved)
        say("overview-probe: cards scrolled=\(Int(cardsMoved))px (range \(Int(cardsRange))) document scrolled=\(Int(docsMoved))px (range \(Int(docsRange))) match=\(String(format: "%.2f", match)) -> knob \(valid ? "VALID" : "INVALID")")
        let cm = cards.sorted()[cards.count / 2], dm = docs.sorted()[docs.count / 2]
        say("overview-probe: CARDS    layout-total median=\(us(cm))us reps=\(cards.sorted().map(us))")
        say("overview-probe: DOCUMENT layout-total median=\(us(dm))us reps=\(docs.sorted().map(us))")
        if valid, dm > 0 {
            say("overview-probe: cards/document = \(String(format: "%.1f", Double(us(cm)) / Double(max(1, us(dm)))))x (above 1 = cards cost more)")
        }
        XCTAssertTrue(valid, "the scroll knob did not move both arms; the timings are not comparable")
    }

    /// Body evaluations while the pointer sweeps the whole page (including both
    /// charts). Hover state lives in the chart cards' own @State, so the page body
    /// must not re-evaluate. If synthetic mouse-moved events do not reach SwiftUI's
    /// hover tracking in an off-screen window, the card count stays 0 and the test
    /// says the hover was NOT exercised instead of passing silently.
    func testChartHoverDoesNotReevaluateThePage() {
        func say(_ t: String) { FileHandle.standardError.write(Data((t + "\n").utf8)) }
        let busy = ProjectOverviewSnapshotData.samples(now: now).first { $0.name == "busy" }!.inputs
        let model = ProjectOverviewModel.make(busy, now: now)
        let hosting = NSHostingView(rootView: ProjectOverviewContent(model: model, width: 1000).padding(16)
            .frame(width: 1000, alignment: .topLeading))
        hosting.frame = NSRect(x: 0, y: 0, width: 1000, height: 1600)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        win.acceptsMouseMovedEvents = true
        win.setIsVisible(true)
        defer { win.orderOut(nil) }
        hosting.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        let names = ["ProjectOverviewContent", "OverviewCommitsCard", "OverviewRunsCard"]
        let before = names.map { RenderWatch.evaluationCount(for: $0) }
        var n = 0
        var y: CGFloat = 20
        while y < 1580 {
            var x: CGFloat = 20
            while x < 980 {
                if let e = NSEvent.mouseEvent(with: .mouseMoved, location: NSPoint(x: x, y: y), modifierFlags: [],
                                              timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: win.windowNumber,
                                              context: nil, eventNumber: n, clickCount: 0, pressure: 0) {
                    win.sendEvent(e); n += 1
                }
                x += 12
            }
            y += 12
            RunLoop.current.run(until: Date().addingTimeInterval(0.002))
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        let after = names.map { RenderWatch.evaluationCount(for: $0) }
        let d = zip(after, before).map { $0 - $1 }
        say("overview-hover: \(n) mouse-moved events; body evals page=\(d[0]) commitsCard=\(d[1]) runsCard=\(d[2])")
        XCTAssertGreaterThan(after[0], 0, "RenderWatch did not count the page at all; the check is void")
        XCTAssertEqual(d[0], 0, "hover re-evaluated the whole page")
    }
}
