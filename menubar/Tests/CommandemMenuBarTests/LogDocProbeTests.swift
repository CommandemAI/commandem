import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// LOG pane rows-vs-document probe.
///
/// FIELD EVIDENCE: "it just froze while i was scrolling a log and doing nothing
/// else" (owner, 2026-08-16). `LogPaneView` rendered its tail as a per-LINE
/// `ForEach` of up to 2000 monospaced `Text`s inside a `LazyVStack` inside a
/// `ScrollView`, live-appended under --follow.
///
/// The class was already measured twice (chat 229x, roadmap 40.5x), so this
/// probe is not asking WHETHER a document is cheaper -- it is refusing to
/// convert a pane on a class argument alone. The rule's own exception says a
/// short, shallow list needs no conversion; the number below is what says this
/// one is not that.
///
/// KNOB VALIDATION RUNS BEFORE ANY TIMING IS READ. Two sweeps in this campaign
/// died having measured a knob that moved nothing, so if either arm did not
/// actually scroll, the delta is not printed as a result.
@MainActor
final class LogDocProbeTests: XCTestCase {

    /// The pane's own default (`lineCount = 200`), not a stress figure -- the
    /// point is that the DEFAULT view is over the line.
    private static let lineCount = 200

    private static func lines(_ n: Int) -> [String] {
        (0..<n).map {
            "2026-08-18T16:0\($0 % 9):\(String(format: "%02d", $0 % 60))Z  worker[\($0 % 7)]  "
            + "handled request id=\($0) in \(($0 * 37) % 900)ms status=ok bytes=\(($0 * 811) % 90000)"
        }
    }

    /// The shipped-until-now shape: one Text per line.
    private struct RowsArm: View {
        let src: [String]
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(src.enumerated()), id: \.offset) { _, ln in
                        Text(ln.isEmpty ? " " : ln)
                            .font(.system(.caption, design: .monospaced))
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(8)
            }
        }
    }

    /// The conversion: the same bytes through ONE Text.
    private struct DocArm: View {
        let src: [String]
        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Text(LogPaneView.logDocText(src).text)
                        .font(.system(.caption, design: .monospaced))
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(8)
            }
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    /// Fixed step count x fixed delta, direction flipping at the ends, so both
    /// arms receive the SAME scroll work regardless of document height.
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

    func testLogRowsVersusDocument() throws {
        let src = Self.lines(Self.lineCount)
        let steps = 120, delta: CGFloat = 40
        var rows: [TimeInterval] = [], docs: [TimeInterval] = []
        var rowsMoved: CGFloat = 0, docsMoved: CGFloat = 0
        for _ in 0..<5 {   // interleaved, so machine drift hits both arms
            let r = scrollPass(RowsArm(src: src), steps: steps, delta: delta)
            rows.append(r.total); rowsMoved = r.moved
            let d = scrollPass(DocArm(src: src), steps: steps, delta: delta)
            docs.append(d.total); docsMoved = d.moved
        }
        let ratio = docsMoved / max(1, rowsMoved)
        let valid = rowsMoved > CGFloat(steps) * delta * 0.5
            && docsMoved > CGFloat(steps) * delta * 0.5
        print("log-doc-probe: rows scrolled=\(Int(rowsMoved))px doc scrolled=\(Int(docsMoved))px "
              + "match=\(String(format: "%.2f", ratio)) -> knob \(valid ? "VALID" : "INVALID")")

        let rm = rows.sorted()[rows.count / 2], dm = docs.sorted()[docs.count / 2]
        print("log-doc-probe: \(Self.lineCount) LINE ROWS  layout-total median=\(us(rm))us reps=\(rows.sorted().map(us))")
        print("log-doc-probe: same lines ONE DOC layout-total median=\(us(dm))us reps=\(docs.sorted().map(us))")
        if valid, rm > 0 {
            print("log-doc-probe: DELTA doc vs rows = \(Int(((rm - dm) / rm * 100).rounded()))% "
                  + "(positive = doc cheaper), \(String(format: "%.1f", Double(us(rm)) / Double(max(1, us(dm)))))x")
        }
        XCTAssertLessThan(rows.min()!, 30.0, "rows scroll pass ran away")
    }
}
