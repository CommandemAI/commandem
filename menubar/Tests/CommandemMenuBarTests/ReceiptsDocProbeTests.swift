import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Run Reports rows-vs-document probe (review item 6, Mission m-3e8cf49c).
///
/// The pane's scrolled region is an eager VStack of composed ReceiptRows; a real
/// 30-day window is ~101 receipts and the pane census ran on 12. CLAUDE.md's
/// rule says a scrolled region renders as a document, so this measures whether
/// that is worth doing HERE before anything is converted (the RoadmapDocProbe
/// pattern: fixed step count x fixed delta, interleaved reps, knob validated
/// before timing is read). The document arm is an APPROXIMATION of a converted
/// pane (one Text, one attributed line per receipt, no per-row Links); a real
/// conversion would carry link runs and cost a little more. All rows are
/// RunPaneFixture rows, not the owner's receipts.
@MainActor
final class ReceiptsDocProbeTests: XCTestCase {
    private struct RowsArm: View {
        let receipts: [ReceiptJSON]
        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(receipts.reversed()) { r in ReceiptRow(receipt: r).equatable() }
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

    private static func doc(_ receipts: [ReceiptJSON]) -> AttributedString {
        var out = AttributedString()
        for r in receipts.reversed() {
            var head = AttributedString("\(r.project)  \(receiptDisplayLabel(r))  \(r.costLabel)  \(r.durationLabel)  \(r.timestamp)\n")
            head.font = .caption
            var task = AttributedString("provider=\(r.agent ?? "?") model=\(r.model ?? "?")\n\(r.task)\n\n")
            task.font = .caption2
            out += head; out += task
        }
        return out
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat) -> (total: TimeInterval, moved: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 650, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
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

    private func probe(rows n: Int) {
        let receipts = RunPaneFixture.makeReceipts(count: n)
        let text = Self.doc(receipts)
        let steps = 120, delta: CGFloat = 40
        var rowT: [TimeInterval] = [], docT: [TimeInterval] = []
        var rowMoved: CGFloat = 0, docMoved: CGFloat = 0
        for _ in 0..<5 {
            let r = scrollPass(RowsArm(receipts: receipts), steps: steps, delta: delta)
            rowT.append(r.total); rowMoved = r.moved
            let d = scrollPass(DocArm(text: text), steps: steps, delta: delta)
            docT.append(d.total); docMoved = d.moved
        }
        let match = docMoved / max(1, rowMoved)
        let valid = rowMoved > CGFloat(steps) * delta * 0.5 && docMoved > CGFloat(steps) * delta * 0.5
        print("receipts-doc-probe[\(n)]: rows scrolled=\(Int(rowMoved))px doc scrolled=\(Int(docMoved))px match=\(String(format: "%.2f", match)) -> knob \(valid ? "VALID" : "INVALID")")
        let rm = rowT.sorted()[2], dm = docT.sorted()[2]
        print("receipts-doc-probe[\(n)]: ROWS layout-total median=\(us(rm))us reps=\(rowT.sorted().map(us))")
        print("receipts-doc-probe[\(n)]: DOC  layout-total median=\(us(dm))us reps=\(docT.sorted().map(us))")
        if valid, rm > 0 {
            print("receipts-doc-probe[\(n)]: DELTA doc vs rows = \(Int(((rm - dm) / rm * 100).rounded()))% (positive = doc cheaper), \(String(format: "%.1f", Double(us(rm)) / Double(max(1, us(dm)))))x")
        }
        XCTAssertLessThan(rowT.min()!, 30.0, "rows scroll pass ran away at \(n)")
    }

    func testReceiptRowsVersusDocumentAt100() { probe(rows: 100) }
    func testReceiptRowsVersusDocumentAt300() { probe(rows: 300) }
}
