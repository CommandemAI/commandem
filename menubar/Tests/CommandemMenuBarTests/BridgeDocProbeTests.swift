import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Bridge and Review rows-versus-document probes (build order 18, slice B2).
///
/// Matched-scroll pattern from ReceiptsDocProbeTests / RoadmapDocProbeTests:
/// fixed step count x fixed delta, interleaved reps, and the knob (did both arms
/// scroll the same distance) validated BEFORE any timing is read. The rows arms
/// are TODAY's composed rows (AgentRunRow for the agent-runs list, BranchRowCard
/// for branch review); the document arms are the real BridgeDoc / ReviewDoc
/// output in one Text. Fixture data only. Numbers print; they are a measurement
/// to read, not a pass criterion, and a single run is not evidence.
@MainActor
final class BridgeDocProbeTests: XCTestCase {
    private struct RunRowsArm: View {
        let runs: [AgentRunJSON]
        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(runs) { r in AgentRunRow(run: r, live: r.isInFlight, onKill: {}).equatable() }
                }.padding()
            }
        }
    }
    private struct BranchRowsArm: View {
        let rows: [BranchReviewView.BranchRow]
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    ForEach(rows) { r in BranchReviewView.BranchRowCard(row: r, busy: false, gloss: nil, diff: nil).equatable() }
                }.padding()
            }
        }
    }
    private struct DocArm: View {
        let text: AttributedString
        var body: some View {
            ScrollView {
                Text(text).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding()
            }
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat) -> (total: TimeInterval, moved: CGFloat, content: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 650, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0, 0) }
        // NSClipView.scroll(to:) is NOT clamped to the content, so `moved` alone cannot tell a
        // real scroll from scrolling past the end of a short document. The document height is
        // the honest bound and the validity gate below reads it.
        let content = cv.documentView?.frame.height ?? 0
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
        return (total, moved, content)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    private func probe<R: View, D: View>(_ label: String, rowsArm: @autoclosure () -> R, docArm: @autoclosure () -> D) {
        let steps = 60, delta: CGFloat = 40
        var rowT: [TimeInterval] = [], docT: [TimeInterval] = []
        var rowMoved: CGFloat = 0, docMoved: CGFloat = 0, rowContent: CGFloat = 0, docContent: CGFloat = 0
        for _ in 0..<5 {
            let r = scrollPass(rowsArm(), steps: steps, delta: delta)
            rowT.append(r.total); rowMoved = r.moved; rowContent = r.content
            let d = scrollPass(docArm(), steps: steps, delta: delta)
            docT.append(d.total); docMoved = d.moved; docContent = d.content
        }
        let match = docMoved / max(1, rowMoved)
        // Valid only when BOTH documents are taller than the scrolled extent plus the viewport.
        let extent = CGFloat(steps) * delta + 560
        let valid = rowContent >= extent && docContent >= extent && match > 0.7 && match < 1.4
        print("\(label): rows scrolled=\(Int(rowMoved))px (content \(Int(rowContent))px) doc scrolled=\(Int(docMoved))px (content \(Int(docContent))px) match=\(String(format: "%.2f", match)) -> knob \(valid ? "VALID" : "INVALID, needs content >= \(Int(extent))px in both")")
        let rm = rowT.sorted()[2], dm = docT.sorted()[2]
        print("\(label): ROWS layout-total median=\(us(rm))us reps=\(rowT.sorted().map(us))")
        print("\(label): DOC  layout-total median=\(us(dm))us reps=\(docT.sorted().map(us))")
        if valid, rm > 0 {
            print("\(label): DELTA doc vs rows = \(Int(((rm - dm) / rm * 100).rounded()))% (positive = doc cheaper), \(String(format: "%.1f", Double(us(rm)) / Double(max(1, us(dm)))))x")
        }
        XCTAssertTrue(valid, "\(label): knob invalid, so no timing from this probe may be read")
        XCTAssertLessThan(rowT.min()!, 30.0, "rows scroll pass ran away")
    }

    func testAgentRunRowsVersusBridgeDocumentAt100() {
        let input = BridgeFixtures.scaled(runs: 100)
        let plan = BridgePlan.plan(input: input, scope: .all)
        let doc = BridgeDoc.build(plan: plan, now: BridgeFixtures.now, expanded: [.running, .queued])
        probe("bridge-doc-probe[100]", rowsArm: RunRowsArm(runs: input.runs), docArm: DocArm(text: doc.text))
    }

    func testAgentRunRowsVersusBridgeDocumentAt300() {
        let input = BridgeFixtures.scaled(runs: 300)
        let plan = BridgePlan.plan(input: input, scope: .all)
        let doc = BridgeDoc.build(plan: plan, now: BridgeFixtures.now, expanded: [.running, .queued])
        probe("bridge-doc-probe[300]", rowsArm: RunRowsArm(runs: input.runs), docArm: DocArm(text: doc.text))
    }

    func testBranchRowsVersusReviewDocumentAt100() {
        let input = BridgeFixtures.scaledReview(receipts: 100)
        let rows = input.receipts.map {
            BranchReviewView.BranchRow(project: $0.project, dir: "/tmp/x", branch: $0.branch ?? "", diffStat: $0.diff_stat ?? "", reason: $0.reason)
        }
        let doc = ReviewDoc.build(sections: ReviewPlan.plan(input: input, scope: .all, now: BridgeFixtures.now),
                                  now: BridgeFixtures.now, expanded: [.toDecide])
        probe("review-doc-probe[100]", rowsArm: BranchRowsArm(rows: rows), docArm: DocArm(text: doc.text))
    }

    /// The control that must be able to fail: a one-line document has almost no height, so
    /// the validity gate must read it as too short (the clip origin still "moves", which is
    /// exactly why `moved` alone is not a knob).
    func testKnobControlAShortDocumentIsTooShort() {
        let r = scrollPass(DocArm(text: AttributedString("short")), steps: 60, delta: 40)
        XCTAssertLessThan(r.content, CGFloat(60) * 40 + 560, "a one-line document cannot satisfy the matched-scroll knob")
    }
}
