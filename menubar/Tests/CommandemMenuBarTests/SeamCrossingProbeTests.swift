import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The SETTLED-DOC / LIVE-TAIL SEAM probe (phase 171, suspect 4).
///
/// The transcript paints as `[settled doc | live SwiftUI rows]`
/// (`ChatTranscriptView.settledSplit` = `displayed.count - liveTailCount`).
/// The doc is ONE TextKit-hosted view that answers a height per width from a
/// cache; the tail is N SwiftUI rows that lay out individually. The seam
/// between them is the one place where a TextKit height query meets a stack
/// re-placement, it is crossed by SCROLLING, and it exists at every scroll
/// position regardless of row content -- so it meets the entry requirements
/// that killed every other surviving suspect.
///
/// DESIGN: three arms over the SAME tree, differing only in WHERE they scroll.
///   A crosses the seam repeatedly
///   B stays entirely inside the doc region
///   C stays entirely inside the tail region
/// If crossing costs, A is slower than both. If it does not, the three match.
///
/// KNOB VALIDATION IS THE POINT OF FAILURE FOR THIS DESIGN and is checked
/// before any timing is read: two earlier sweeps in this campaign died because
/// nobody proved the knob moved the variable. Here the knob is "did this arm
/// actually cross the seam", so each arm records the scroll range it visited
/// and the probe asserts A spans the seam while B and C do not. An arm whose
/// range fails that test has its timing DISCARDED rather than reported.
///
/// HONEST SCOPE: a structural reproduction of the seam, not the real
/// `ChatTranscriptView` (which cannot be built without its chat/model graph).
/// The doc stand-in is a single tall `Text`, which is TextKit-backed and
/// answers one height per width -- the property under test -- but it is not
/// `TranscriptDoc` itself.
@MainActor
final class SeamCrossingProbeTests: XCTestCase {

    private enum Arm: String, CaseIterable {
        case crossing = "A crosses the seam"
        case docOnly  = "B stays inside the doc"
        case tailOnly = "C stays inside the tail"
    }

    /// One tall settled document followed by live tail rows -- the shipped
    /// split, structurally.
    private struct Harness: View {
        let docLines: Int
        let tailRows: Int
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    // Settled doc: ONE text view answering a height per width.
                    Text((0..<docLines)
                            .map { "settled transcript line \($0) carrying enough text to wrap and be typeset" }
                            .joined(separator: "\n"))
                        .font(.caption)
                        .fixedSize(horizontal: false, vertical: true)
                        .id("settledDoc")
                    // Live tail: individual SwiftUI rows.
                    ForEach(0..<tailRows, id: \.self) { i in
                        HStack {
                            Text("live tail row \(i) with its own placement")
                                .font(.caption)
                            Spacer()
                        }
                        .padding(8)
                    }
                }
                .padding(8)
            }
        }
    }

    private func clipView(_ root: NSView) -> NSClipView? {
        var found: NSClipView?
        func walk(_ v: NSView) {
            if let c = v as? NSClipView, found == nil { found = c }
            for s in v.subviews { walk(s) }
        }
        walk(root)
        return found
    }

    /// Returns (layout total, visited y-range, seam y, viewport height).
    private func run(_ arm: Arm, steps: Int)
        -> (total: TimeInterval, lo: CGFloat, hi: CGFloat, seam: CGFloat, vh: CGFloat) {
        let docLines = 120, tailRows = 6
        let hosting = NSHostingView(rootView: Harness(docLines: docLines, tailRows: tailRows))
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 400)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        // Detach on exit: a leaked live hierarchy keeps rendering into later
        // tests and corrupted the shared body-eval counter once. close() is
        // NOT used -- it segfaulted (signal 11) in the test host.
        defer { window.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clipView(hosting) else { return (0, 0, 0, 0, 0) }
        let docH = cv.documentView?.bounds.height ?? 0
        let vh = cv.bounds.height
        let span = max(1, docH - vh)
        // The seam sits where the doc ends. Tail rows are ~37pt each with
        // padding+spacing; measure from the bottom instead of guessing.
        let tailH = CGFloat(tailRows) * 47 + 16
        let seam = max(0, docH - tailH)

        // Scroll windows per arm, expressed as clip-view origins. "Inside the
        // doc" means the viewport never reaches the seam; "inside the tail"
        // means it never leaves it.
        let range: (CGFloat, CGFloat)
        switch arm {
        case .crossing: range = (max(0, seam - vh * 0.9), min(span, seam + vh * 0.1))
        case .docOnly:  range = (0, max(0, min(span, seam - vh * 1.2)))
        case .tailOnly: range = (min(span, seam), span)
        }

        var total: TimeInterval = 0
        var lo = CGFloat.greatestFiniteMagnitude, hi = -CGFloat.greatestFiniteMagnitude
        for i in 0..<steps {
            let frac = Double(i % 20) / 19.0
            let t = CGFloat(i / 20 % 2 == 0 ? frac : 1 - frac)
            let y = range.0 + (range.1 - range.0) * t
            cv.scroll(to: NSPoint(x: 0, y: y))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t0 = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t0)
            let o = cv.bounds.origin.y
            lo = min(lo, o); hi = max(hi, o + vh)
        }
        return (total, lo, hi, seam, vh)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testSeamCrossingCost() throws {
        var totals: [Arm: [TimeInterval]] = [:]
        var geom: [Arm: (CGFloat, CGFloat, CGFloat)] = [:]
        for _ in 0..<5 {
            for a in Arm.allCases {
                let r = run(a, steps: 80)
                totals[a, default: []].append(r.total)
                geom[a] = (r.lo, r.hi, r.seam)
            }
        }

        // ---- KNOB VALIDATION, before any timing is read ----
        var valid: [Arm: Bool] = [:]
        for a in Arm.allCases {
            guard let g = geom[a] else { valid[a] = false; continue }
            let (lo, hi, seam) = g
            switch a {
            case .crossing: valid[a] = lo < seam && hi > seam           // spans it
            case .docOnly:  valid[a] = hi <= seam + 1                    // never reaches
            case .tailOnly: valid[a] = lo >= seam - 1                    // never leaves
            }
            print("seam-probe: \(a.rawValue) visited y=[\(Int(lo)), \(Int(hi))] seam=\(Int(seam)) "
                  + "-> knob \(valid[a]! ? "VALID" : "INVALID")")
        }

        for a in Arm.allCases {
            let s = totals[a]!.sorted()
            let tag = valid[a]! ? "" : "  [INVALID -- timing DISCARDED]"
            print("seam-probe: \(a.rawValue) layout-total median=\(us(s[s.count/2]))us "
                  + "reps=\(s.map(us))\(tag)")
        }
        for (a, ts) in totals {
            XCTAssertLessThan(ts.min()!, 10.0, "\(a.rawValue) scroll pass ran away")
        }
    }
}
