import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// ROADMAP rows-vs-document probe (mission 171).
///
/// FIELD EVIDENCE THIS TESTS. On 2026-08-17 the owner scrolled both panes on
/// the SAME build (`COMMANDEM_APPKIT_CHAT` default OFF, so both were pure
/// SwiftUI) and reported: *"the roadmap froze while scrolling it but the chat
/// pane didn't."* The log agrees -- 08:35:00Z STALL -> 08:35:05Z HANG 5.5s
/// `pane=detail:Roadmap`, ax total 87, `ourTotal=0ms`. The variable is not
/// AppKit-vs-SwiftUI; it is WHAT SITS IN THE SCROLLED REGION:
///
///   chat scrolled region:    one TextKit `TranscriptDoc` + ~6 SwiftUI rows  -> survived
///   roadmap scrolled region: `doneDocText` for 130 done missions, but FIFTY
///                            interactive SwiftUI rows (18 now + 26 next +
///                            6 later), each with header, status control,
///                            note and task checklist                        -> wedged
///
/// The proposed change follows the precedent ALREADY IN THIS FILE:
/// `doneDocText` renders 130 done missions through ONE `Text`. Extend it so the
/// non-interactive parts of now/next/later render through the document too,
/// keeping a live SwiftUI row only for the mission being edited (`editDone` is
/// the established interaction precedent in this exact view).
///
/// This probe measures whether that is worth doing, matched-scroll, before any
/// of it is written.
@MainActor
final class RoadmapDocProbeTests: XCTestCase {

    private static let interactiveRows = 50   // the owner's real census

    /// A faithful reproduction of `RoadmapView.missionRow`'s ARCHITECTURE:
    /// VStack(header, taskList) + two paddings + a ZStack background carrying
    /// three shapes. Depth x rows is the cost this pane's own comments name.
    private struct RowsArm: View {
        let n: Int
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(0..<n, id: \.self) { i in
                        VStack(alignment: .leading, spacing: 6) {
                            // header: number + title + status control
                            HStack(spacing: 6) {
                                Text("#\(i + 1)").font(.caption2).foregroundStyle(.secondary)
                                Text("Phase \(i): a title of the length this roadmap actually carries, "
                                     + "recording what shipped and the honest remainder left behind")
                                    .font(.callout).lineLimit(2)
                                Spacer()
                                Text(i % 3 == 0 ? "now" : (i % 3 == 1 ? "next" : "later"))
                                    .font(.caption2)
                                    .padding(.horizontal, 6).padding(.vertical, 2)
                                    .background(Capsule().fill(Color.secondary.opacity(0.15)))
                            }
                            // note
                            Text("decision history: what the sample showed, which mechanism was "
                                 + "confirmed, and what was traded away to get there")
                                .font(.caption).foregroundStyle(.secondary)
                            // task checklist
                            VStack(alignment: .leading, spacing: 3) {
                                ForEach(0..<4, id: \.self) { t in
                                    HStack(spacing: 5) {
                                        Image(systemName: t % 2 == 0 ? "checkmark.square" : "square")
                                            .font(.caption2)
                                        Text("task \(t) for phase \(i)").font(.caption2)
                                        Spacer()
                                    }
                                }
                            }
                        }
                        .padding(8)
                        .padding(.leading, 3)
                        .background {
                            ZStack(alignment: .leading) {
                                RoundedRectangle(cornerRadius: 6).fill(Color.blue.opacity(0.07))
                                RoundedRectangle(cornerRadius: 6)
                                    .strokeBorder(Color.blue.opacity(0.20), lineWidth: 1)
                                RoundedRectangle(cornerRadius: 1.5).fill(Color.blue)
                                    .frame(width: 3).padding(.vertical, 1)
                            }
                        }
                    }
                }
                .padding(8)
            }
        }
    }

    /// The proposed shape: the same missions as ONE document, following
    /// `doneDocText`'s existing pattern, plus ONE live row for the mission being
    /// edited (the `editDone` precedent).
    private struct DocArm: View {
        let n: Int
        private var doc: AttributedString {
            var out = AttributedString()
            for i in 0..<n {
                if i > 0 { out += AttributedString("\n") }
                var num = AttributedString("#\(i + 1)  ")
                num.foregroundColor = .secondary
                out += num
                out += AttributedString("Phase \(i): a title of the length this roadmap actually "
                                        + "carries, recording what shipped and the honest remainder "
                                        + "left behind\n")
                var note = AttributedString("    decision history: what the sample showed, which "
                                            + "mechanism was confirmed, and what was traded away\n")
                note.foregroundColor = .secondary
                out += note
                for t in 0..<4 {
                    var task = AttributedString("    \(t % 2 == 0 ? "☑" : "☐") task \(t)\n")
                    task.foregroundColor = .secondary
                    out += task
                }
            }
            return out
        }
        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    Text(doc).font(.caption)
                        .fixedSize(horizontal: false, vertical: true)
                    // The ONE live row: the mission currently being edited.
                    HStack(spacing: 6) {
                        Text("#1").font(.caption2)
                        Text("editing this phase").font(.callout)
                        Spacer()
                    }
                    .padding(8)
                    .background(RoundedRectangle(cornerRadius: 6).fill(Color.blue.opacity(0.07)))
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
    /// arms receive the SAME scroll work regardless of document height -- the
    /// correctness fix that the 11x AppKit confound forced.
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

    func testRoadmapRowsVersusDocument() throws {
        let n = Self.interactiveRows
        let steps = 120, delta: CGFloat = 40
        var rows: [TimeInterval] = [], docs: [TimeInterval] = []
        var rowsMoved: CGFloat = 0, docsMoved: CGFloat = 0
        for _ in 0..<5 {   // interleaved
            let r = scrollPass(RowsArm(n: n), steps: steps, delta: delta)
            rows.append(r.total); rowsMoved = r.moved
            let d = scrollPass(DocArm(n: n), steps: steps, delta: delta)
            docs.append(d.total); docsMoved = d.moved
        }
        // ---- KNOB VALIDATION before any timing is read ----
        let ratio = docsMoved / max(1, rowsMoved)
        let valid = rowsMoved > CGFloat(steps) * delta * 0.5
            && docsMoved > CGFloat(steps) * delta * 0.5
        print("roadmap-doc-probe: rows scrolled=\(Int(rowsMoved))px doc scrolled=\(Int(docsMoved))px "
              + "match=\(String(format: "%.2f", ratio)) -> knob \(valid ? "VALID" : "INVALID")")

        let rm = rows.sorted()[rows.count / 2], dm = docs.sorted()[docs.count / 2]
        print("roadmap-doc-probe: \(n) INTERACTIVE ROWS layout-total median=\(us(rm))us reps=\(rows.sorted().map(us))")
        print("roadmap-doc-probe: \(n) phases as ONE DOC  layout-total median=\(us(dm))us reps=\(docs.sorted().map(us))")
        if valid, rm > 0 {
            print("roadmap-doc-probe: DELTA doc vs rows = \(Int(((rm - dm) / rm * 100).rounded()))% "
                  + "(positive = doc cheaper), \(String(format: "%.1f", Double(us(rm)) / Double(max(1, us(dm)))))x")
        }
        XCTAssertLessThan(rows.min()!, 30.0, "rows scroll pass ran away")
    }
}
